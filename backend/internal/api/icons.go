package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
	"git.zefirlabs.net/zefir/nudge/backend/internal/icons"
	"git.zefirlabs.net/zefir/nudge/backend/internal/stacks"
)

// iconPolicy is the Content-Security-Policy an icon is served with: opened on its own, an
// SVG is a document, so it gets no scripts, no loads and a sandbox. The UI shows icons
// through <img>, where none of that runs anyway.
const iconPolicy = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; sandbox"

func (s *server) iconsReady(w http.ResponseWriter) bool {
	if s.icons == nil {
		s.writeError(w, http.StatusServiceUnavailable, "icons are not available")
		return false
	}
	return true
}

// stackIconHashes returns the icon hash of each of env's stacks that has one.
func (s *server) stackIconHashes(ctx context.Context, env int64) (map[string]string, error) {
	if s.icons == nil {
		return nil, nil
	}
	return s.icons.StackHashes(ctx, env)
}

// addDeploymentIcons sets the icon hashes of out, the answers for list: the deployment's
// and its stack's.
func (s *server) addDeploymentIcons(ctx context.Context, list []deployments.Deployment, out []deploymentJSON) error {
	if s.icons == nil {
		return nil
	}
	own, err := s.icons.DeploymentHashes(ctx)
	if err != nil {
		return err
	}
	stackIcons := map[int64]map[string]string{}
	for i, d := range list {
		byStack, ok := stackIcons[d.Environment]
		if !ok {
			if byStack, err = s.icons.StackHashes(ctx, d.Environment); err != nil {
				return err
			}
			stackIcons[d.Environment] = byStack
		}
		out[i].Icon, out[i].StackIcon = own[d.ID], byStack[d.Stack]
	}
	return nil
}

// readIcon reads an icon upload: the raw bytes of a PNG or an SVG as the body, at most
// icons.MaxSize. What it is comes from the bytes, not the Content-Type.
func (s *server) readIcon(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, icons.MaxSize))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		s.writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the icon is larger than %d KiB", icons.MaxSize>>10))
		return nil, false
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "the icon couldn't be read")
		return nil, false
	}
	return data, true
}

// iconSet answers a set icon {"icon": hash}, or why it was refused.
func (s *server) iconSet(w http.ResponseWriter, ic icons.Icon, err error) {
	var invalid *icons.InvalidError
	if errors.As(err, &invalid) {
		s.writeError(w, http.StatusBadRequest, invalid.Error())
		return
	}
	if err != nil {
		s.internalError(w, "set icon", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"icon": ic.Hash})
}

// serveIcon writes an icon with its hash as the ETag (304 if the client has it).
func (s *server) serveIcon(w http.ResponseWriter, r *http.Request, ic icons.Icon, err error) {
	if errors.Is(err, icons.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "no icon is set")
		return
	}
	if err != nil {
		s.internalError(w, "get icon", err)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", iconPolicy)
	h.Set("Cache-Control", "private, no-cache")
	etag := `"` + ic.Hash + `"`
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", ic.ContentType)
	_, _ = w.Write(ic.Data)
}

// stackForIcon resolves the stack an icon route names: its environment ID and name.
func (s *server) stackForIcon(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	if !s.iconsReady(w) {
		return 0, "", false
	}
	name, ok := s.stackName(w, r)
	if !ok {
		return 0, "", false
	}
	auditTarget(r, name)
	env, _, ok := s.environment(w, r)
	if !ok {
		return 0, "", false
	}
	if _, err := s.stackDir(env.ID).Read(name); errors.Is(err, stacks.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "stack not found")
		return 0, "", false
	} else if err != nil {
		s.internalError(w, "read stack", err)
		return 0, "", false
	}
	return env.ID, name, true
}

// getStackIcon answers a stack's icon, 404 if none is set.
func (s *server) getStackIcon(w http.ResponseWriter, r *http.Request) {
	env, name, ok := s.stackForIcon(w, r)
	if !ok {
		return
	}
	ic, err := s.icons.Stack(r.Context(), env, name)
	s.serveIcon(w, r, ic, err)
}

// setStackIcon sets a stack's icon from the body (readIcon).
func (s *server) setStackIcon(w http.ResponseWriter, r *http.Request) {
	env, name, ok := s.stackForIcon(w, r)
	if !ok {
		return
	}
	data, ok := s.readIcon(w, r)
	if !ok {
		return
	}
	ic, err := s.icons.SetStack(r.Context(), env, name, data)
	s.iconSet(w, ic, err)
}

// removeStackIcon removes a stack's icon, so the UI shows the default one.
func (s *server) removeStackIcon(w http.ResponseWriter, r *http.Request) {
	env, name, ok := s.stackForIcon(w, r)
	if !ok {
		return
	}
	if err := s.icons.RemoveStack(r.Context(), env, name); err != nil {
		s.internalError(w, "remove stack icon", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getDeploymentIcon answers a deployment's icon to anyone who may view it.
func (s *server) getDeploymentIcon(w http.ResponseWriter, r *http.Request) {
	if !s.iconsReady(w) {
		return
	}
	d, ok := s.authorizeDeployment(w, r, deployments.ActionView)
	if !ok {
		return
	}
	ic, err := s.icons.Deployment(r.Context(), d.ID)
	s.serveIcon(w, r, ic, err)
}

// getDeploymentStackIcon answers the icon of a deployment's stack to anyone who may view
// the deployment, as the stack's own route is for admins.
func (s *server) getDeploymentStackIcon(w http.ResponseWriter, r *http.Request) {
	if !s.iconsReady(w) {
		return
	}
	d, ok := s.authorizeDeployment(w, r, deployments.ActionView)
	if !ok {
		return
	}
	ic, err := s.icons.Stack(r.Context(), d.Environment, d.Stack)
	s.serveIcon(w, r, ic, err)
}

// setDeploymentIcon sets a deployment's icon from the body (readIcon); it takes the
// right to edit the deployment.
func (s *server) setDeploymentIcon(w http.ResponseWriter, r *http.Request) {
	if !s.iconsReady(w) {
		return
	}
	d, ok := s.authorizeDeployment(w, r, deployments.ActionEdit)
	if !ok {
		return
	}
	data, ok := s.readIcon(w, r)
	if !ok {
		return
	}
	ic, err := s.icons.SetDeployment(r.Context(), d.ID, data)
	s.iconSet(w, ic, err)
}

// removeDeploymentIcon removes a deployment's icon; it takes the right to edit it.
func (s *server) removeDeploymentIcon(w http.ResponseWriter, r *http.Request) {
	if !s.iconsReady(w) {
		return
	}
	d, ok := s.authorizeDeployment(w, r, deployments.ActionEdit)
	if !ok {
		return
	}
	if err := s.icons.RemoveDeployment(r.Context(), d.ID); err != nil {
		s.internalError(w, "remove deployment icon", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
