package stacks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const candidateJSON = `{"name":"%s","services":{"app":{"image":"web:2","networks":{"default":null},"environment":{"TOKEN":"$VALUE"}}},"networks":{"default":{"name":"%s_default"}}}`

func TestProvisionCandidate(t *testing.T) {
	t.Parallel()
	for _, exit := range []int{0, 1} {
		t.Run(fmt.Sprint(exit), func(t *testing.T) {
			d := NewDir(t.TempDir())
			blue := Files{Compose: "active"}
			if err := d.Create("blue", blue); err != nil {
				t.Fatal(err)
			}
			var calls int
			var draft string
			exec := func(_ context.Context, cmd Command) (int, error) {
				calls++
				project := cmd.Args[1]
				if project == "blue" || !ValidName(project) {
					t.Fatalf("unsafe project %s", project)
				}
				if calls == 1 {
					draft = cmd.Dir
					if !slices.Equal(cmd.Args[10:], []string{"--profile", "*", "config", "--format", "json"}) {
						t.Fatalf("config args %v", cmd.Args)
					}
					_, err := fmt.Fprintf(cmd.Stdout, candidateJSON, project, project)
					return 0, err
				}
				if cmd.Dir != d.Path(project) || !slices.Equal(cmd.Args[10:], []string{"up", "--detach", "--wait", "--wait-timeout", "45", "--pull", "always"}) {
					t.Fatalf("up %s %v", cmd.Dir, cmd.Args)
				}
				return exit, nil
			}
			l := NewLocal(LocalOptions{Dir: d, Exec: exec})
			c, err := l.ProvisionCandidate(t.Context(), Files{Compose: "draft"}, UpOptions{Wait: 45 * time.Second, Pull: true}, nil)
			if (err != nil) != (exit != 0) || calls != 2 || c.Service != "app" {
				t.Fatalf("candidate %+v calls %d: %v", c, calls, err)
			}
			if _, err := os.Stat(draft); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("draft remains: %v", err)
			}
			if f, err := d.Read(c.Project); err != nil || !strings.Contains(f.Compose, "$$VALUE") {
				t.Fatalf("candidate files: %v", err)
			}
			if f, err := d.Read("blue"); err != nil || f != blue {
				t.Fatalf("changed active project: %v", err)
			}
		})
	}
}

func TestCandidateIsolation(t *testing.T) {
	t.Parallel()
	valid := fmt.Sprintf(candidateJSON, "green", "green")
	for _, field := range []string{
		`"container_name":"app"`, `"ports":[{"published":"80"}]`, `"network_mode":"host"`,
		`"volumes":[{"source":"data"}]`, `"build":{}`, `"profiles":["worker"]`, `"privileged":true`,
	} {
		raw := strings.Replace(valid, `"image":`, field+`,"image":`, 1)
		if _, err := candidateService("green", []byte(raw)); err == nil {
			t.Errorf("accepted %s", field)
		}
	}
	for _, raw := range []string{
		"", "{}", valid + "{}", strings.Replace(valid, "green_default", "shared", 1),
		strings.Replace(valid, "null", `{"aliases":["blue"]}`, 1),
		strings.Replace(valid, `"app":`, `"db":{},"app":`, 1),
		strings.Replace(valid, `"name":"green_default"`, `"external":true,"name":"green_default"`, 1),
	} {
		if _, err := candidateService("green", []byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestCandidatePreflight(t *testing.T) {
	t.Parallel()
	d := NewDir(t.TempDir())
	f := Files{Compose: "active"}
	if err := d.Create("blue", f); err != nil {
		t.Fatal(err)
	}
	var calls int
	l := NewLocal(LocalOptions{Dir: d, Exec: func(_ context.Context, cmd Command) (int, error) {
		calls++
		if !slices.Contains(cmd.Args, "config") {
			t.Fatal("unexpected up")
		}
		_, err := fmt.Fprintf(cmd.Stdout, candidateJSON, "blue", "blue")
		return 0, err
	}})
	for _, wait := range []time.Duration{0, -time.Second, time.Millisecond, 31 * time.Minute} {
		if _, err := l.ProvisionCandidate(t.Context(), f, UpOptions{Wait: wait}, nil); err == nil || calls != 0 {
			t.Fatalf("accepted wait %v", wait)
		}
	}
	opts := UpOptions{Wait: time.Second}
	if c, err := l.provisionCandidate(t.Context(), "blue", "", Files{Compose: "new"}, opts, nil); !errors.Is(err, ErrExists) || c.Project != "" {
		t.Fatalf("collision %+v: %v", c, err)
	}
	if got, err := d.Read("blue"); err != nil || got != f {
		t.Fatalf("active changed: %v", err)
	}
	if c, err := l.ProvisionCandidate(t.Context(), f, opts, nil); err == nil || c.Project != "" {
		t.Fatalf("accepted wrong project %+v", c)
	}
}

func TestCandidateRenderFailure(t *testing.T) {
	t.Parallel()
	for _, fail := range []string{"exit", "limit", "empty", "canceled"} {
		t.Run(fail, func(t *testing.T) {
			d := NewDir(t.TempDir())
			l := NewLocal(LocalOptions{Dir: d, Exec: func(_ context.Context, cmd Command) (int, error) {
				if !slices.Contains(cmd.Args, "config") {
					t.Fatal("started an invalid project")
				}
				if fail == "empty" {
					return 0, nil
				}
				if fail == "canceled" {
					return 0, context.Canceled
				}
				project := cmd.Args[1]
				if _, err := fmt.Fprintf(cmd.Stdout, candidateJSON, project, project); err != nil {
					t.Fatal(err)
				}
				if fail == "limit" {
					_, err := fmt.Fprint(cmd.Stdout, strings.Repeat(" ", maxConfigOutput))
					return 0, err
				}
				return 1, nil
			}})
			c, err := l.ProvisionCandidate(t.Context(), Files{Compose: "draft"}, UpOptions{Wait: time.Second}, nil)
			if err == nil || c.Project != "" {
				t.Fatalf("unexpected result %+v: %v", c, err)
			}
			if entries, err := os.ReadDir(d.root); err != nil || len(entries) != 0 {
				t.Fatalf("left draft or project %v: %v", entries, err)
			}
		})
	}
}

func TestRoutedCandidate(t *testing.T) {
	t.Parallel()
	d := NewDir(t.TempDir())
	calls := 0
	l := NewLocal(LocalOptions{Dir: d, Exec: func(_ context.Context, cmd Command) (int, error) {
		calls++
		if slices.Contains(cmd.Args, "config") {
			project := cmd.Args[1]
			_, err := fmt.Fprintf(cmd.Stdout, candidateJSON, project, project)
			return 0, err
		}
		return 0, nil
	}})
	opts := UpOptions{Wait: time.Second}
	f := Files{Compose: "draft"}
	for _, bad := range []string{"host", "none", "bridge", "../outside", "$NETWORK"} {
		if _, err := l.ProvisionRoutedCandidate(t.Context(), f, opts, bad, nil); err == nil || calls != 0 {
			t.Fatalf("accepted network %q", bad)
		}
	}
	c, err := l.ProvisionRoutedCandidate(t.Context(), f, opts, "npm_proxy", nil)
	if err != nil || c.Service != c.Project || calls != 2 {
		t.Fatalf("routed candidate %+v: %v", c, err)
	}
	saved, err := d.Read(c.Project)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Services map[string]struct {
			Image    string
			Networks map[string]json.RawMessage
		}
		Networks map[string]struct {
			External bool
			Name     string
		}
	}
	if err := json.Unmarshal([]byte(saved.Compose), &got); err != nil {
		t.Fatal(err)
	}
	app := got.Services[c.Project]
	if len(got.Services) != 1 || app.Image != "web:2" || string(app.Networks["proxy"]) != "null" ||
		string(app.Networks["default"]) != "null" || !got.Networks["proxy"].External ||
		got.Networks["proxy"].Name != "npm_proxy" || got.Networks["default"].Name != c.Project+"_default" {
		t.Fatalf("unexpected proxy config %+v", got)
	}
}
