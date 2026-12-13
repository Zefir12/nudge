package gitstacks_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/gitstacks"
	"git.zefirlabs.net/zefir/nudge/backend/internal/gitstacks/gitstackstest"
)

func TestScan(t *testing.T) {
	t.Parallel()
	repo := gitstackstest.New(t)
	repo.Commit(map[string]string{
		"compose.yaml":            composeText,
		"deploy/compose.prod.yml": composeText,
		"deploy/compose-dev.yaml": composeText,
		"old/docker-compose.yml":  composeText,
		"deploy/.env.example":     "A=\n",
		"deploy/app.env":          "A=1\n",
		"deploy/app.env.example":  "A=\n",
		"README.md":               "hi",
		"composer.yaml":           "not compose",
		"deploy/compose.yaml.bak": "not compose",
		"src/environment.go":      "package x",
	})
	repo.Tag("v1", true)
	repo.Branch("staging")
	repo.Commit(map[string]string{"staging/compose.yaml": composeText})
	// HEAD follows the checked-out branch: staging is the default.
	f := newFixture(t)
	tests := []struct {
		ref, wantRef string
		compose, env []string
	}{
		{"main", "main", []string{"compose.yaml", "deploy/compose-dev.yaml", "deploy/compose.prod.yml", "old/docker-compose.yml"},
			[]string{"deploy/.env.example", "deploy/app.env", "deploy/app.env.example"}},
		{"", "staging", []string{"compose.yaml", "deploy/compose-dev.yaml", "deploy/compose.prod.yml", "old/docker-compose.yml", "staging/compose.yaml"},
			[]string{"deploy/.env.example", "deploy/app.env", "deploy/app.env.example"}},
	}
	for _, tt := range tests {
		t.Run("ref "+tt.ref, func(t *testing.T) {
			sc, err := f.svc.Scan(context.Background(), f.env, "", gitstacks.Input{RepoURL: repo.URL, Ref: tt.ref, ComposePath: "compose.yaml"})
			if err != nil {
				t.Fatal(err)
			}
			if sc.Ref != tt.wantRef || sc.DefaultBranch != "staging" || sc.Commit == "" || sc.Truncated {
				t.Fatalf("scan = %+v", sc)
			}
			if !slices.Equal(sc.Branches, []string{"main", "staging"}) || !slices.Equal(sc.Tags, []string{"v1"}) {
				t.Fatalf("refs = %v %v", sc.Branches, sc.Tags)
			}
			if !slices.Equal(sc.ComposeFiles, tt.compose) || !slices.Equal(sc.EnvFiles, tt.env) {
				t.Fatalf("files = %v %v", sc.ComposeFiles, sc.EnvFiles)
			}
		})
	}
	if _, err := f.svc.Scan(context.Background(), f.env, "", gitstacks.Input{RepoURL: repo.URL, Ref: "nope", ComposePath: "compose.yaml"}); err == nil {
		t.Fatal("scan of a missing ref worked")
	}
	left, err := filepath.Glob(filepath.Join(f.temp, ".*"))
	if err != nil || len(left) != 0 {
		t.Fatalf("left behind: %v, %v", left, err)
	}
}
