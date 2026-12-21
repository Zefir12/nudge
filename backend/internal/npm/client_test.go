package npm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestToken(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	var logins, refreshes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/":
			fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
		case "/api/tokens":
			if r.Method == http.MethodPost {
				logins.Add(1)
				fmt.Fprint(w, `{"token":"first","expires":"2026-01-01T01:00:00Z"}`)
			} else {
				refreshes.Add(1)
				if r.Header.Get("Authorization") != "Bearer first" {
					t.Error("wrong refresh bearer")
				}
				fmt.Fprint(w, `{"token":"second","expires":"2026-01-01T02:00:00Z"}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := Client{settings: Settings{URL: server.URL}, now: func() time.Time { return now }}
	for _, step := range []struct {
		minutes int
		want    string
	}{{0, "first"}, {5, "first"}, {59, "second"}} {
		now = base.Add(time.Duration(step.minutes) * time.Minute)
		if got, err := c.Token(t.Context()); err != nil || got != step.want {
			t.Fatalf("minute %d: %v", step.minutes, err)
		}
	}
	// Simulate an expired cached token and a fresh login.
	c.session.Expires = now
	if _, err := c.Token(t.Context()); err != nil {
		t.Fatal(err)
	}
	if logins.Load() != 2 || refreshes.Load() != 1 {
		t.Fatal("unexpected session calls")
	}
}

func TestConnectionErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"version", 200, `{"status":"OK","version":{"major":2,"minor":16,"revision":1}}`, ErrVersion},
		{"malformed", 200, "sensitive", ErrConnection},
		{"upstream", 500, "sensitive", ErrConnection},
		{"redirect", 307, "sensitive", ErrConnection},
		{"timeout", 0, "", ErrTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/" {
					t.Error("unexpected follow-up request")
				}
				if tc.status == 0 {
					<-r.Context().Done()
					return
				}
				w.Header().Set("Location", "/other")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			c := Client{settings: Settings{URL: srv.URL}, now: time.Now}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			_, err := c.Token(ctx)
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "sensitive") {
				t.Errorf("unexpected error %v", err)
			}
		})
	}
}
