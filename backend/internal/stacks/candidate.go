package stacks

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// Candidate identifies the project to probe or clean up, even if up failed.
type Candidate struct {
	Project string
	Service string
}

// ProvisionCandidate starts a dedicated application-only release. The caller
// must supply a passive application and exclude edits until provisioning ends.
func (l *Local) ProvisionCandidate(ctx context.Context, f Files, opts UpOptions, out func(Line)) (Candidate, error) {
	return l.ProvisionRoutedCandidate(ctx, f, opts, "", out)
}

// ProvisionRoutedCandidate optionally adds the candidate to an existing,
// operator-selected proxy network. The application cannot choose its alias.
func (l *Local) ProvisionRoutedCandidate(ctx context.Context, f Files, opts UpOptions, network string, out func(Line)) (Candidate, error) {
	return l.StartCandidate(ctx, CandidateName(), f, opts, network, out)
}

// CandidateName reserves a random identity for the caller to journal before up.
func CandidateName() string {
	var id [16]byte
	rand.Read(id[:])
	return "nudge-release-" + hex.EncodeToString(id[:])
}

// StartCandidate creates a previously planned release exclusively.
func (l *Local) StartCandidate(ctx context.Context, project string, f Files, opts UpOptions, network string, out func(Line)) (Candidate, error) {
	if !strings.HasPrefix(project, "nudge-release-") || !ValidName(project) {
		return Candidate{}, errors.New("invalid candidate project")
	}
	if network != "" && (!ValidName(network) || network == "host" || network == "none" || network == "bridge") {
		return Candidate{}, errors.New("invalid candidate proxy network")
	}
	return l.provisionCandidate(ctx, project, network, f, opts, out)
}

func (l *Local) provisionCandidate(ctx context.Context, project, network string, f Files, opts UpOptions, out func(Line)) (Candidate, error) {
	if opts.Wait < time.Second || opts.Wait > 30*time.Minute || opts.Wait%time.Second != 0 {
		return Candidate{}, errors.New("candidate wait must be 1 to 1800 whole seconds")
	}
	if err := ctx.Err(); err != nil {
		return Candidate{}, err
	}
	// Render outside the stack list. Never publish an unvalidated project or
	// re-read the input's includes, profiles or interpolation files during up.
	if err := os.MkdirAll(l.dir.root, 0o700); err != nil {
		return Candidate{}, fmt.Errorf("prepare candidate: %w", err)
	}
	tmp, err := os.MkdirTemp(l.dir.root, ".candidate-")
	if err != nil {
		return Candidate{}, fmt.Errorf("prepare candidate: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	draft := NewDir(tmp)
	if err := draft.Create(project, f); err != nil {
		return Candidate{}, err
	}
	render := NewLocal(LocalOptions{Dir: draft, Compose: l.compose, DockerHost: l.dockerHost, Exec: l.exec})
	buf := &cappedBuffer{max: maxConfigOutput}
	cmd := render.command(project, []string{"--profile", "*", "config", "--format", "json"}, struct{ io.Writer }{buf}, io.Discard)
	code, err := l.exec(ctx, cmd)
	if err != nil {
		return Candidate{}, fmt.Errorf("render candidate: %w", err)
	}
	if code != 0 || buf.over {
		return Candidate{}, errors.New("candidate config failed or exceeded size limit")
	}
	service, err := candidateService(project, buf.Bytes())
	if err != nil {
		return Candidate{}, err
	}
	rendered := buf.String()
	if network != "" {
		rendered, err = proxyProject(project, service, network, buf.Bytes())
		if err != nil {
			return Candidate{}, err
		}
		service = project
	}
	// Compose interpolates values again when it reads the frozen JSON.
	files := Files{Compose: strings.ReplaceAll(rendered, "$", "$$")}
	if err := l.dir.Create(project, files); err != nil {
		return Candidate{}, fmt.Errorf("create candidate: %w", err)
	}
	c := Candidate{Project: project, Service: service}
	args := []string{"up", "--detach", "--wait", "--wait-timeout", strconv.Itoa(int(opts.Wait / time.Second))}
	if opts.Pull {
		args = append(args, "--pull", "always")
	}
	if out == nil {
		out = func(Line) {}
	}
	code, err = l.run(ctx, project, args, out)
	if err != nil {
		return c, fmt.Errorf("start candidate: %w", err)
	}
	if code != 0 {
		return c, fmt.Errorf("candidate up exited with code %d", code)
	}
	return c, nil
}

// Allow only a single image on the generated private network. Unknown fields
// fail closed, including volumes, published ports and namespace overrides.
func candidateService(project string, raw []byte) (string, error) {
	type network struct {
		Name string
	}
	type service struct {
		Image       string
		Networks    map[string]*struct{}
		Command     []string
		Entrypoint  []string
		Environment map[string]*string
		Expose      []string
		Healthcheck json.RawMessage
		Restart     string
		Init        bool
	}
	var config struct {
		Name     string
		Services map[string]service
		Networks map[string]network
	}
	invalid := errors.New("candidate requires one image service on its private default network")
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) || dec.Decode(&config) != nil || config.Name != project ||
		len(config.Services) != 1 || len(config.Networks) != 1 || config.Networks["default"].Name != project+"_default" {
		return "", invalid
	}
	for name, svc := range config.Services {
		_, private := svc.Networks["default"]
		if name == "" || svc.Image == "" || !private || len(svc.Networks) != 1 {
			return "", invalid
		}
		return name, nil
	}
	return "", invalid
}

// proxyProject runs only after candidateService has verified the private
// definition. Compose advertises a service name as an alias on every network,
// so adding an alias alone would still send some requests to the wrong release.
func proxyProject(project, service, network string, raw []byte) (string, error) {
	var config struct {
		Name     string                                `json:"name"`
		Services map[string]map[string]json.RawMessage `json:"services"`
		Networks map[string]any                        `json:"networks"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return "", errors.New("invalid candidate project")
	}
	app := config.Services[service]
	delete(config.Services, service)
	app["networks"] = json.RawMessage(`{"default":null,"proxy":null}`)
	config.Services[project] = app
	config.Networks["proxy"] = map[string]any{"external": true, "name": network}
	data, err := json.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("render routed candidate: %w", err)
	}
	return string(data), nil
}
