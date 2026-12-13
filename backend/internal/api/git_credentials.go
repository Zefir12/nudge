package api

import (
	"net/http"
	"time"
)

// gitCredentialResponse is one of the user's saved git credentials; its secret never
// leaves the server.
type gitCredentialResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Auth      string    `json:"auth"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

// listGitCredentials answers the tokens and keys the user saved from the git stack form.
func (s *server) listGitCredentials(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		s.writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if s.gitStacks == nil {
		s.writeJSON(w, http.StatusOK, []gitCredentialResponse{})
		return
	}
	list, err := s.gitStacks.Credentials(r.Context(), u.ID)
	if err != nil {
		s.internalError(w, "list git credentials", err)
		return
	}
	resp := make([]gitCredentialResponse, 0, len(list))
	for _, c := range list {
		resp = append(resp, gitCredentialResponse{ID: c.ID, Name: c.Name, Auth: string(c.Auth), Username: c.Username, CreatedAt: c.CreatedAt})
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// gitTestRequest is a git source to try: a stackGitRequest, plus the existing stack whose
// stored credential it may keep.
type gitTestRequest struct {
	stackGitRequest
	Stack string `json:"stack"`
}

type gitTestResponse struct {
	Commit string `json:"commit"`
}

// testStackGit tries a git source ls-remote style, with a saved or entered credential,
// before it is saved: the commit its ref points at, or why it can't be read. Nothing is
// stored.
func (s *server) testStackGit(w http.ResponseWriter, r *http.Request) {
	var req gitTestRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if s.gitStacks == nil {
		s.writeError(w, http.StatusServiceUnavailable, "git stacks are not available")
		return
	}
	env, _, ok := s.environment(w, r)
	if !ok {
		return
	}
	in := req.input(r)
	if in.ComposePath == "" {
		in.ComposePath = "compose.yaml" // not read by a test
	}
	commit, err := s.gitStacks.Try(r.Context(), env.ID, req.Stack, in)
	if err != nil {
		s.gitInputError(w, "test git source", err)
		return
	}
	s.writeJSON(w, http.StatusOK, gitTestResponse{Commit: commit})
}

// gitScanResponse is what a repository offers the git stack form's second step.
type gitScanResponse struct {
	Commit        string   `json:"commit"`
	Ref           string   `json:"ref"`
	DefaultBranch string   `json:"default_branch"`
	Branches      []string `json:"branches"`
	Tags          []string `json:"tags"`
	ComposeFiles  []string `json:"compose_files"`
	EnvFiles      []string `json:"env_files"`
	Truncated     bool     `json:"truncated"`
}

// scanStackGit lists a git source's branches and tags and the compose and env files at the
// head of its ref (the default branch if empty), for the form to offer. Nothing is stored.
func (s *server) scanStackGit(w http.ResponseWriter, r *http.Request) {
	var req gitTestRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if s.gitStacks == nil {
		s.writeError(w, http.StatusServiceUnavailable, "git stacks are not available")
		return
	}
	env, _, ok := s.environment(w, r)
	if !ok {
		return
	}
	in := req.input(r)
	if in.ComposePath == "" {
		in.ComposePath = "compose.yaml" // not read by a scan
	}
	sc, err := s.gitStacks.Scan(r.Context(), env.ID, req.Stack, in)
	if err != nil {
		s.gitInputError(w, "scan git source", err)
		return
	}
	s.writeJSON(w, http.StatusOK, gitScanResponse{
		Commit: sc.Commit, Ref: sc.Ref, DefaultBranch: sc.DefaultBranch, Branches: sc.Branches, Tags: sc.Tags,
		ComposeFiles: sc.ComposeFiles, EnvFiles: sc.EnvFiles, Truncated: sc.Truncated,
	})
}
