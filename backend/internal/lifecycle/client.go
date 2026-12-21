// Package lifecycle drives the private application handoff protocol in
// docs/handoff.md. Snapshot contents never pass through Nudge.
package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/deployments"
)

// Release binds a trusted control origin and a private bearer credential to
// one release. Never use the public, switchable proxy host as this origin.
type Release struct {
	ID     string
	Origin string
	Token  string
}

func (r Release) valid() bool {
	u, err := url.Parse(r.Origin)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && r.Origin == "https://"+u.Host &&
		u.User == nil && r.ID != "" && r.Token != "" && !strings.ContainsAny(r.Token, " \t\r\n")
}

// New returns the application steps for npm.Service.WithRoute. A command
// timeout is independent of the caller's overall handoff deadline.
func New(deployment int64, source, target Release, timeout time.Duration) (deployments.HandoffStep, error) {
	c, err := NewController(deployment, source, target, timeout)
	if err != nil {
		return nil, err
	}
	return c.Step, nil
}

// NewController binds a rollout to its two release endpoints.
func NewController(deployment int64, source, target Release, timeout time.Duration) (*Controller, error) {
	return newController(deployment, source, target, timeout, &http.Transport{DisableKeepAlives: true})
}

func newController(deployment int64, source, target Release, timeout time.Duration, transport http.RoundTripper) (*Controller, error) {
	if deployment <= 0 || !source.valid() || !target.valid() || source.ID == target.ID ||
		strings.EqualFold(source.Origin, target.Origin) || source.Token == target.Token || timeout <= 0 {
		return nil, errors.New("invalid lifecycle configuration")
	}
	return &Controller{
		deployment: deployment,
		source:     source,
		target:     target,
		http: &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

// Controller handles transfer, admission and drain status for one release pair.
type Controller struct {
	deployment     int64
	source, target Release
	http           *http.Client
}

type message struct {
	ID         int64     `json:"handoff_id"`
	Deployment int64     `json:"deployment_id"`
	Source     string    `json:"source"`
	Target     string    `json:"target"`
	Release    string    `json:"release"`
	Action     string    `json:"action"`
	Snapshot   string    `json:"snapshot,omitempty"`
	State      string    `json:"state,omitempty"`
	Activity   *Activity `json:"activity,omitempty"`
}

const (
	path     = "/internal/nudge/v1/handoff/"
	maxReply = 16 << 10
)

var errReply = errors.New("unconfirmed lifecycle response")

func (c *Controller) call(ctx context.Context, h deployments.Handoff, r Release, action, snapshot string) (message, error) {
	cmd := message{ID: h.ID, Deployment: h.Deployment, Source: h.Source, Target: h.Target, Release: r.ID, Action: action, Snapshot: snapshot}
	body, err := json.Marshal(cmd)
	if err != nil {
		return message{}, errReply
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Origin+path+action, bytes.NewReader(body))
	if err != nil {
		return message{}, errReply
	}
	req.Header.Set("Authorization", "Bearer "+r.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return message{}, ctx.Err()
		}
		return message{}, errors.New("lifecycle request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return message{}, errReply
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	var reply message
	if err != nil || len(data) > maxReply || json.Unmarshal(data, &reply) != nil ||
		reply.ID != cmd.ID || reply.Deployment != cmd.Deployment || reply.Source != cmd.Source ||
		reply.Target != cmd.Target || reply.Release != cmd.Release || reply.Action != action ||
		(snapshot != "" && reply.Snapshot != snapshot) {
		return message{}, errReply
	}
	return reply, nil
}

func (c *Controller) matches(h deployments.Handoff) bool {
	return h.ID > 0 && h.Deployment == c.deployment && h.Source == c.source.ID && h.Target == c.target.ID
}

// Step runs one live transfer command for the handoff journal.
func (c *Controller) Step(ctx context.Context, h deployments.Handoff) error {
	if !c.matches(h) {
		return errors.New("unexpected lifecycle handoff")
	}
	expect := func(r Release, action, snapshot, state string) error {
		reply, err := c.call(ctx, h, r, action, snapshot)
		if err != nil {
			return err
		}
		if reply.State != state {
			return errReply
		}
		return nil
	}
	switch h.Phase {
	case "prepare":
		if err := expect(c.target, "prepare", "", "passive"); err != nil {
			return err
		}
		return expect(c.source, "prepare", "", "prepared")
	case "abort":
		if err := expect(c.target, "abort", "", "discarded"); err != nil {
			return err
		}
		return expect(c.source, "abort", "", "active")
	case "freeze", "transfer", "verify", "activate":
		// All remaining commands require a confirmed source fence.
	default:
		return errors.New("unsupported lifecycle phase")
	}

	action := "status"
	if h.Phase == "freeze" {
		action = "freeze"
	}
	source, err := c.call(ctx, h, c.source, action, "")
	if err != nil {
		return err
	}
	if source.State != "frozen" || strings.TrimSpace(source.Snapshot) == "" {
		return errReply
	}
	id := source.Snapshot
	switch h.Phase {
	case "freeze":
		return nil
	case "transfer":
		return expect(c.source, "transfer", id, "transferred")
	case "verify":
		return expect(c.target, "verify", id, "verified")
	case "activate":
		// Ask for the observed snapshot independently of what we expect.
		// Activation may already have succeeded before the reply was lost.
		target, err := c.call(ctx, h, c.target, "status", "")
		if err != nil {
			return err
		}
		if target.Snapshot != id {
			return errReply
		}
		switch target.State {
		case "active":
			return nil
		case "verified":
			return expect(c.target, "activate", id, "active")
		}
	}
	return errReply
}
