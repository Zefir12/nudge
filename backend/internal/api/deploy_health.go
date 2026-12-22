package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/docker"
	"git.zefirlabs.net/zefir/nudge/backend/internal/probe"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

// deployKeepAlive is the pause after which a progress stream sends an empty line, so
// proxies keep a quiet stream (a long stability window) open.
const deployKeepAlive = 25 * time.Second

// deployOutput follows compose's output for the step: the first line about a container,
// network or volume ends the pulling.
func deployOutput(step func(deployments.Step)) func(stacks.Line) {
	deploying := false
	return func(l stacks.Line) {
		if deploying {
			return
		}
		t := strings.TrimSpace(l.Text)
		for _, p := range []string{"Container ", "Network ", "Volume "} {
			if strings.HasPrefix(t, p) {
				deploying = true
				step(deployments.StepDeploying)
				return
			}
		}
	}
}

// deployDeployment runs one deploy: the run's variables go into the stack's .env, the
// stack pulls and comes up (waiting for healthy services if set), then the health
// checks run. A failure puts the replaced values back, and with rollback on redeploys
// them. The images are recorded as user's updates. The outcome's error is a safe
// message naming the step; the log has the details.
func (s *server) deployDeployment(ctx context.Context, d deployments.Deployment, run deployments.Run, user string, report deployments.Report) deployments.Outcome {
	failed := func(err error) deployments.Outcome {
		s.log.Warn("deployment run", "deployment", d.Name, "run", run.ID, "err", err)
		return deployments.Outcome{Status: deployments.StatusFailed, Error: deployError(err)}
	}
	env, err := s.envs.Get(ctx, d.Environment)
	if err != nil {
		return failed(err)
	}
	c, err := s.envs.Client(env)
	if err != nil {
		return failed(err)
	}
	h := d.Health
	// Up and a rollback's up, each with its wait, then the stability window and the check.
	limit := 2*(stackTimeout+h.Wait()) + h.Stable() + probe.MaxTimeout + time.Minute
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var previous map[string]string
	var original, written string
	// A failed write or sync puts the .env back itself, before releasing the stack.
	// A stack from git gets its files from the repository first, so the deploy's
	// variables apply on top of what it holds.
	runner, pull, unlock, err := s.startStackPull(ctx, env, d.Stack, func(f stacks.Files) stacks.Files {
		original = f.Env
		f.Env, previous = deployments.SetVariables(f.Env, run.Variables)
		written = f.Env
		return f
	})
	if err != nil {
		return failed(err)
	}
	defer unlock()
	if pull != nil {
		// The .env to go back to is the one from before the pull, and what the run
		// replaced is what that held.
		original = pull.original.Env
		_, previous = deployments.SetVariables(original, run.Variables)
	}

	step := deployments.StepPulling
	setStep := func(st deployments.Step) {
		step = st
		report(deployments.Progress{Step: st})
	}
	setStep(deployments.StepPulling)
	// Compose's output is kept to say why it failed, without the .env's values.
	secrets := envSecrets(run.Variables, original, written)
	tail := &composeTail{secrets: secrets}
	follow := deployOutput(setStep)
	sr := stackRun{env: env, c: c, runner: runner, name: d.Stack, wait: h.Wait(), out: func(l stacks.Line) {
		follow(l)
		tail.add(l)
	}}
	code, changes, err := s.pullAndDeploy(ctx, sr, user)
	if errors.Is(err, stacks.ErrNoWait) {
		report(deployments.Progress{Message: "the agent is too old to wait for healthy services; deployed without waiting", Warning: true})
		sr.wait = 0
		code, changes, err = s.pullAndDeploy(ctx, sr, user)
	}
	before, after := stackImages(changes)
	out := deployments.Outcome{Status: deployments.StatusSucceeded, Previous: previous, ImageBefore: before, ImageAfter: after}

	var problem string
	switch {
	case err != nil:
		lines := s.composeOutput(tail, report)
		s.log.Warn("deployment run", "deployment", d.Name, "run", run.ID, "err", err, "compose", lines)
		problem = deployError(err)
	case code != 0:
		lines := s.composeOutput(tail, report)
		s.log.Warn("deployment run", "deployment", d.Name, "run", run.ID, "step", step, "exit_code", code, "compose", lines)
		problem = withComposeLine((&composeExit{code: code}).Error(), lines)
		if step != deployments.StepPulling {
			if p := s.serviceProblem(ctx, c, d.Stack, sr.wait > 0); p != "" {
				problem = p
			}
		}
	default:
		setStep(deployments.StepChecking)
		problem = s.checkDeployment(ctx, runner, c, d, report)
	}
	if problem == "" {
		if h.RemoveOneOffs {
			s.removeOneOffs(ctx, c, d, run, report)
		}
		s.finishGitPull(ctx, env, d.Stack, pull, true)
		if run.Binding != "" {
			out.State = s.releaseState(ctx, d, run)
		}
		report(deployments.Progress{Message: "deployed"})
		return out
	}
	out.Status, out.Error = deployments.StatusFailed, fmt.Sprintf("%s: %s", step, problem)
	report(deployments.Progress{Message: out.Error})
	// Puts back the files of a pull; what is left to undo is below.
	s.finishGitPull(ctx, env, d.Stack, pull, false)
	if len(run.Variables) == 0 && (pull == nil || !pull.changed) {
		return out
	}
	if !h.Rollback || ctx.Err() != nil {
		// The next start of the stack (from the UI, an update, a webhook) uses the
		// values that worked, not the failed ones. The stack is still claimed.
		s.restoreEnv(env, d, run, original)
		return out
	}
	setStep(deployments.StepRollingBack)
	// The rollback's output has its own tail, and no longer moves the step.
	rtail := &composeTail{secrets: secrets}
	sr.out = rtail.add
	if err := s.rollBack(ctx, sr, d, run, original, user); err != nil {
		lines := s.composeOutput(rtail, report)
		s.log.Warn("deployment run: roll back", "deployment", d.Name, "run", run.ID, "err", err, "compose", lines)
		msg := deployError(err)
		if ce := (*composeExit)(nil); errors.As(err, &ce) {
			msg = withComposeLine(msg+" on the previous values", lines)
		}
		out.Error += "; the rollback failed too: " + msg
		report(deployments.Progress{Message: "the rollback failed: " + msg})
		return out
	}
	out.Status = deployments.StatusRolledBack
	out.Error += "; rolled back to the previous values"
	report(deployments.Progress{Message: "rolled back to the previous values"})
	return out
}

// removeOneOffs removes the containers of a succeeded run's stack that finished: exited
// with 0 and not restarted by Docker (a migration, a seed). Compose creates them again
// on the next up. A failure is a warning on the run; the caller holds the stack.
func (s *server) removeOneOffs(ctx context.Context, c docker.Client, d deployments.Deployment, run deployments.Run, report deployments.Report) {
	warn := func(msg string, err error) {
		s.log.Warn("deployment run: remove one-off containers", "deployment", d.Name, "run", run.ID, "err", err)
		report(deployments.Progress{Message: msg, Warning: true})
	}
	listCtx, cancel := context.WithTimeout(ctx, dockerTimeout)
	items, err := projectContainers(listCtx, c, d.Stack)
	cancel()
	if err != nil {
		warn("couldn't list the stack's containers to remove the finished one-off ones", err)
		return
	}
	var removed []string
	for _, it := range items {
		if it.State != container.StateExited || it.Labels[stacks.ProjectLabel] != d.Stack {
			continue
		}
		name := it.ID
		if len(it.Names) > 0 {
			name = strings.TrimPrefix(it.Names[0], "/")
		}
		ok, err := s.removeOneOff(ctx, c, it.ID)
		if err != nil {
			warn("couldn't remove the finished one-off container "+name, err)
		}
		if ok {
			removed = append(removed, name)
		}
	}
	if len(removed) > 0 {
		s.log.Info("deployment run: removed one-off containers", "deployment", d.Name, "run", run.ID, "containers", removed)
		report(deployments.Progress{Message: "removed finished one-off containers: " + strings.Join(removed, ", ")})
	}
}

// removeOneOff removes container id if it is a finished one-off; ok says it was removed.
// Without Force, the daemon refuses one that started again in between.
func (s *server) removeOneOff(ctx context.Context, c docker.Client, id string) (ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()
	info, err := c.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if docker.NotFound(err) || err == nil && !finishedOneOff(info.Container) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := c.ContainerRemove(ctx, id, client.ContainerRemoveOptions{}); err != nil && !docker.NotFound(err) {
		return false, err
	}
	return true, nil
}

// finishedOneOff is a container that exited with 0 and that Docker doesn't restart.
func finishedOneOff(info container.InspectResponse) bool {
	st := info.State
	if st == nil || st.Status != container.StateExited || st.Running || st.Restarting || st.ExitCode != 0 {
		return false
	}
	return info.HostConfig == nil || info.HostConfig.RestartPolicy.IsNone()
}

// rollBack puts the .env a run replaced back and brings the stack up on it; the caller
// holds the stack.
func (s *server) rollBack(ctx context.Context, sr stackRun, d deployments.Deployment, run deployments.Run, original string, user string) error {
	s.restoreEnv(sr.env, d, run, original)
	f, err := s.stackDir(sr.env.ID).Read(d.Stack)
	if err != nil {
		return &internalFailure{msg: "read stack", err: err}
	}
	if err := sr.runner.Sync(ctx, d.Stack, f); err != nil {
		return fmt.Errorf("sync stack: %w", err)
	}
	code, _, err := s.pullAndDeploy(ctx, sr, user)
	if err != nil {
		return err
	}
	if code != 0 {
		return &composeExit{code: code}
	}
	return nil
}

// serviceProblem names the first service in trouble after a failed compose up, or ""
// (with waiting, compose fails on an unhealthy or exited service).
func (s *server) serviceProblem(ctx context.Context, c docker.Client, stack string, waited bool) string {
	if !waited {
		return ""
	}
	states, err := s.serviceStates(ctx, c, stack)
	if err != nil {
		return ""
	}
	return states.problem()
}

// composeOutput reports the last lines of a failed compose run, with lines holding a
// .env value hidden, and returns them for the log.
func (s *server) composeOutput(t *composeTail, report deployments.Report) []string {
	lines := t.kept()
	for _, l := range lines {
		report(deployments.Progress{Message: "compose: " + l})
	}
	return lines
}

// checkDeployment runs d's checks after compose up: every service's containers keep
// running for the stability window, then the HTTP checks in order. It returns what failed, or "".
func (s *server) checkDeployment(ctx context.Context, runner stacks.Runner, c docker.Client, d deployments.Deployment, report deployments.Report) string {
	h := d.Health
	if h.StableSeconds > 0 {
		report(deployments.Progress{Message: fmt.Sprintf("watching the services for %ds", h.StableSeconds)})
		start, err := s.serviceStates(ctx, c, d.Stack)
		if err != nil {
			s.log.Warn("deployment check: list containers", "deployment", d.Name, "err", err)
			return "the stack's containers could not be listed"
		}
		if p := start.problem(); p != "" {
			return p
		}
		select {
		case <-s.after(h.Stable()):
		case <-ctx.Done():
			return "the run was cancelled or timed out"
		}
		end, err := s.serviceStates(ctx, c, d.Stack)
		if err != nil {
			s.log.Warn("deployment check: list containers", "deployment", d.Name, "err", err)
			return "the stack's containers could not be listed"
		}
		if p := end.changedSince(start); p != "" {
			return p
		}
		report(deployments.Progress{Message: "the services stayed up"})
	}
	if len(h.HTTPChecks) == 0 {
		return ""
	}
	p, ok := runner.(stacks.Prober)
	if !ok {
		report(deployments.Progress{Message: "this environment can't run HTTP checks; the checks were skipped", Warning: true})
		return ""
	}
	for _, check := range h.HTTPChecks {
		problem, skipped := s.httpCheck(ctx, p, c, d, check, report)
		if problem != "" || skipped {
			return problem
		}
	}
	return ""
}

// httpCheck runs one of d's HTTP checks. It returns what failed, or "", and whether the
// agent is too old for HTTP checks (so the rest are skipped too).
func (s *server) httpCheck(ctx context.Context, p stacks.Prober, c docker.Client, d deployments.Deployment, check deployments.HTTPCheck, report deployments.Report) (string, bool) {
	svc := check.Service
	name := fmt.Sprintf("HTTP check of port %d%s", check.Port, check.Path)
	id, err := s.serviceContainer(ctx, c, d.Stack, svc)
	if err != nil {
		s.log.Warn("deployment check: list containers", "deployment", d.Name, "err", err)
		return "the stack's containers could not be listed", false
	}
	if id == "" {
		return fmt.Sprintf("service %s has no running container for the %s", svc, name), false
	}
	report(deployments.Progress{Service: svc, Message: name})
	err = p.Probe(ctx, d.Stack, check.Request(id))
	var fe *probe.FailedError
	switch {
	case err == nil:
		report(deployments.Progress{Service: svc, Message: name + " passed"})
		return "", false
	case errors.Is(err, stacks.ErrNoProbe):
		report(deployments.Progress{Service: svc, Message: "the agent is too old for HTTP checks; the checks were skipped", Warning: true})
		return "", true
	case errors.As(err, &fe):
		return fmt.Sprintf("service %s: %s: %s", svc, name, fe.Msg), false
	case errors.Is(err, probe.ErrNoSelf):
		return fmt.Sprintf("service %s: %s: %s", svc, name, probe.ErrNoSelf.Error()), false
	default:
		s.log.Warn("deployment check: http", "deployment", d.Name, "service", svc, "port", check.Port, "err", err)
		return fmt.Sprintf("service %s: the %s could not run (see the server log)", svc, name), false
	}
}

// serviceContainer returns the ID of a running container of stack's service svc, or "".
func (s *server) serviceContainer(ctx context.Context, c docker.Client, stack, svc string) (string, error) {
	lctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()
	items, err := projectContainers(lctx, c, stack)
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if it.Labels[stacks.ServiceLabel] == svc && it.State == container.StateRunning {
			return it.ID, nil
		}
	}
	return "", nil
}

// containerState is what the stability window compares of a container.
type containerState struct {
	service   string
	state     container.ContainerState
	exitCode  int
	restarts  int
	unhealthy bool
}

// serviceStates are a stack's containers by ID.
type serviceStates map[string]containerState

// serviceStates inspects every container of stack.
func (s *server) serviceStates(ctx context.Context, c docker.Client, stack string) (serviceStates, error) {
	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()
	items, err := projectContainers(ctx, c, stack)
	if err != nil {
		return nil, err
	}
	out := serviceStates{}
	for _, it := range items {
		info, err := c.ContainerInspect(ctx, it.ID, client.ContainerInspectOptions{})
		if docker.NotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		st := containerState{service: it.Labels[stacks.ServiceLabel], state: it.State, restarts: info.Container.RestartCount}
		if cs := info.Container.State; cs != nil {
			st.state, st.exitCode = cs.Status, cs.ExitCode
			st.unhealthy = cs.Health != nil && cs.Health.Status == container.Unhealthy
		}
		out[it.ID] = st
	}
	return out, nil
}

// problem names the first service (by name) with a container that isn't up: exited
// with an error, restarting, dead or unhealthy. A container that exited with 0 is a
// one-off job that finished.
func (ss serviceStates) problem() string {
	for _, id := range ss.byService() {
		st := ss[id]
		switch {
		case st.unhealthy:
			return fmt.Sprintf("service %s: a container is unhealthy", st.service)
		case st.state == container.StateRunning:
		case st.state == container.StateExited && st.exitCode == 0:
		case st.state == container.StateExited:
			return fmt.Sprintf("service %s: a container exited with code %d", st.service, st.exitCode)
		default:
			return fmt.Sprintf("service %s: a container is %s", st.service, st.state)
		}
	}
	return ""
}

// changedSince names the first service whose running containers stopped, went away or
// restarted since start, or that has a problem now.
func (ss serviceStates) changedSince(start serviceStates) string {
	for _, id := range start.byService() {
		was := start[id]
		if was.state != container.StateRunning {
			continue
		}
		now, ok := ss[id]
		switch {
		case !ok:
			return fmt.Sprintf("service %s: a container went away during the stability window", was.service)
		case now.restarts > was.restarts:
			return fmt.Sprintf("service %s: a container restarted during the stability window", was.service)
		}
	}
	return ss.problem()
}

// byService lists the container IDs by service name, then ID, so messages are stable.
func (ss serviceStates) byService() []string {
	ids := make([]string, 0, len(ss))
	for id := range ss {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		if c := strings.Compare(ss[a].service, ss[b].service); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return ids
}

// deployEvent is a line of a deploy's progress stream: progress, then the final line
// with the run's status.
type deployEvent struct {
	Step    string `json:"step,omitempty"`
	Service string `json:"service,omitempty"`
	Message string `json:"message,omitempty"`
	Warning bool   `json:"warning,omitempty"`
	// Status, Run and Error are on the final line only.
	Status   string   `json:"status,omitempty"`
	Run      int64    `json:"run,omitempty"`
	Error    string   `json:"error,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// streamDeploy answers a deploy with ?stream=1: the run's progress as JSON lines until it
// ends, then a line with its status. The answer is 200 once streaming starts; CI reads
// the last line. Leaving early doesn't stop the run.
func (s *server) streamDeploy(w http.ResponseWriter, r *http.Request, c deployCaller, ticket deployments.Ticket) {
	progress, stop := s.deployments.Follow(ticket)
	defer stop()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	send := func(ev deployEvent) bool {
		return enc.Encode(ev) == nil && rc.Flush() == nil
	}
	send(deployEvent{Run: ticket.RunID, Message: "queued"})
	for open := true; open; {
		select {
		case p, ok := <-progress:
			if !ok {
				open = false
				break
			}
			if !send(deployEvent{Step: string(p.Step), Service: p.Service, Message: p.Message, Warning: p.Warning}) {
				return
			}
		case <-s.after(deployKeepAlive):
			if !send(deployEvent{}) {
				return
			}
		case <-r.Context().Done():
			return
		case <-s.done.Done():
			send(deployEvent{Run: ticket.RunID, Error: "nudge is shutting down; the run's result is in the deployment's runs"})
			return
		}
	}
	run, err := s.deployments.Run(context.WithoutCancel(r.Context()), c.d.ID, ticket.RunID)
	if err != nil {
		s.log.Error("deployment run", "deployment", c.d.Name, "run", ticket.RunID, "err", err)
		send(deployEvent{Run: ticket.RunID, Error: "the run's result could not be read"})
		return
	}
	send(deployEvent{Status: string(run.Status), Run: run.ID, Step: string(run.Step), Error: run.Error, Warnings: run.Warnings})
}
