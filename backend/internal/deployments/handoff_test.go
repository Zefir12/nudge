package deployments

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHandoff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ fail, phases, end string }{
		{"", "prepare freeze transfer verify switch activate", "active"},
		{"prepare", "prepare abort", "aborted"},
		{"freeze", "prepare freeze abort", "aborted"},
		{"transfer", "prepare freeze transfer abort", "aborted"},
		{"verify", "prepare freeze transfer verify abort", "aborted"},
		{"switch", "prepare freeze transfer verify switch restore abort", "aborted"},
	} {
		t.Run(tc.end+tc.fail, func(t *testing.T) {
			dt := newDepTest(t)
			d := dt.create(t, "game")
			ctx := context.Background()
			var calls []string
			failed := errors.New("failed")
			h, err := dt.s.StartHandoff(ctx, d.ID, "blue", "green", func(_ context.Context, h Handoff) error {
				calls = append(calls, h.Phase)
				if h.Phase == tc.fail {
					return failed
				}
				return nil
			})
			if (tc.fail == "" && err != nil) || (tc.fail != "" && !errors.Is(err, failed)) ||
				h.Phase != tc.end || strings.Join(calls, " ") != tc.phases {
				t.Fatalf("%+v %v %v", h, calls, err)
			}
			if pending, err := dt.s.PendingHandoffs(ctx); err != nil || len(pending) != 0 {
				t.Fatalf("pending %v: %v", pending, err)
			}
		})
	}
}

func TestHandoffRecovery(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"activate", "restore", "abort"} {
		t.Run(phase, func(t *testing.T) {
			dt := newDepTest(t)
			d := dt.create(t, "game")
			ctx := context.Background()
			noop := func(context.Context, Handoff) error { return nil }
			h, err := dt.s.StartHandoff(ctx, d.ID, "blue", "green", func(ctx context.Context, h Handoff) error {
				if h.Phase == phase || (phase != "activate" && h.Phase == "switch") {
					if _, err := dt.s.ResumeHandoff(ctx, d.ID, h.ID, noop); !errors.Is(err, ErrHandoffBusy) {
						t.Fatalf("concurrent resume: %v", err)
					}
					return errors.New("lost reply")
				}
				return nil
			})
			if err == nil || h.Phase != phase {
				t.Fatalf("%+v: %v", h, err)
			}
			s := New(Options{DB: dt.s.db, Clock: dt.clock})
			defer s.Close()
			if _, err := s.db.ExecContext(ctx, "DELETE FROM deployments WHERE id = ?", d.ID); err == nil {
				t.Fatal("deleted pending handoff")
			}
			if _, err := s.StartHandoff(ctx, d.ID, "blue", "yellow", noop); !errors.Is(err, ErrHandoffBusy) {
				t.Fatalf("duplicate start: %v", err)
			}
			pending, err := s.PendingHandoffs(ctx)
			if err != nil || len(pending) != 1 || pending[0] != h {
				t.Fatalf("pending %v: %v", pending, err)
			}
			var calls []string
			got, err := s.ResumeHandoff(ctx, d.ID, h.ID, func(_ context.Context, h Handoff) error {
				calls = append(calls, h.Phase)
				return nil
			})
			want, end := phase, "aborted"
			switch phase {
			case "activate":
				end = "active"
			case "restore":
				want = "restore abort"
			}
			if err != nil || got.Phase != end || strings.Join(calls, " ") != want {
				t.Fatalf("%+v %v: %v", got, calls, err)
			}
		})
	}
}

func TestHandoffInterruptedTransfer(t *testing.T) {
	t.Parallel()
	dt := newDepTest(t)
	d := dt.create(t, "game")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h, err := dt.s.StartHandoff(ctx, d.ID, "blue", "green", func(_ context.Context, h Handoff) error {
		if h.Phase == "transfer" {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || h.Phase != "transfer" {
		t.Fatalf("interrupted %+v: %v", h, err)
	}
	s := New(Options{DB: dt.s.db, Clock: dt.clock})
	defer s.Close()
	var calls []string
	got, err := s.ResumeHandoff(context.Background(), d.ID, h.ID, func(_ context.Context, current Handoff) error {
		calls = append(calls, current.Phase)
		return nil
	})
	if err != nil || got.Phase != "active" || strings.Join(calls, " ") != "transfer verify switch activate" {
		t.Fatalf("%+v %v: %v", got, calls, err)
	}
}
