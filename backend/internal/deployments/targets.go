package deployments

import (
	"context"
	"crypto/rand"
	"encoding/json"
)

// Target binds a deployment name to one environment and stack.
type Target struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Environment int64    `json:"environment"`
	Stack       string   `json:"stack"`
	Variables   []string `json:"variables"`
	Health      Health   `json:"health"`
}

// Configuration holds a revision of the ordered bindings and their groups.
type Configuration struct {
	Revision int64               `json:"revision"`
	Default  Target              `json:"default"`
	Targets  []Target            `json:"targets"`
	Groups   map[string][]string `json:"groups"`
}

// Names returns the original target first and then the extra targets in order.
func (c Configuration) Names() []string {
	names := []string{"default"}
	for _, t := range c.Targets {
		names = append(names, t.Name)
	}
	return names
}

// Targets loads the bindings for an already authorized deployment.
func (s *Service) Targets(ctx context.Context, d Deployment) (Configuration, error) {
	c := Configuration{Default: Target{"default", "default", d.Environment, d.Stack, d.Variables, d.Health}, Targets: []Target{}}
	rows, err := s.db.QueryContext(ctx, `SELECT d.target_revision,d.target_groups,t.config
		FROM deployments d LEFT JOIN deployment_targets t ON d.id=t.deployment_id
		WHERE d.id=? ORDER BY t.position`, d.ID)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	var groups string
	for rows.Next() {
		var raw *string
		if err := rows.Scan(&c.Revision, &groups, &raw); err != nil {
			return c, err
		}
		if raw != nil {
			var t Target
			if err := json.Unmarshal([]byte(*raw), &t); err != nil {
				return c, err
			}
			c.Targets = append(c.Targets, t)
		}
	}
	if err := rows.Err(); err != nil {
		return c, err
	}
	if groups == "" {
		return c, ErrNotFound
	}
	return c, json.Unmarshal([]byte(groups), &c.Groups)
}

// ReplaceTargets changes only additional bindings. IDs come from the server
// and survive reordering, but never a change of stack, name or environment.
func (s *Service) ReplaceTargets(ctx context.Context, d Deployment, c Configuration) error {
	old, err := s.Targets(ctx, d)
	if err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if old.Revision != c.Revision {
		return &InputError{Msg: "target configuration changed, reload before saving"}
	}
	type binding struct {
		env   int64
		stack string
	}
	seen := map[binding]bool{{d.Environment, d.Stack}: true}
	for i, t := range c.Targets {
		key := binding{t.Environment, t.Stack}
		if seen[key] {
			return &InputError{Msg: "duplicate stack binding"}
		}
		seen[key] = true
		in := Input{Name: t.Name, Environment: t.Environment, Stack: t.Stack, Variables: t.Variables, Health: t.Health}
		if err := in.validate(); err != nil {
			return err
		}
		t.Variables, t.Health, t.ID = in.Variables, in.Health, rand.Text()
		for _, prev := range old.Targets {
			if prev.Name == t.Name && prev.Environment == t.Environment && prev.Stack == t.Stack {
				t.ID = prev.ID
			}
		}
		c.Targets[i] = t
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if c.Groups == nil {
		c.Groups = map[string][]string{}
	}
	groups, err := json.Marshal(c.Groups)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE deployments SET target_groups=?,target_revision=target_revision+1,updated_at=?
		WHERE id=? AND target_revision=?`, string(groups), s.now(), d.ID, c.Revision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return &InputError{Msg: "target configuration changed, reload before saving"}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM deployment_targets WHERE deployment_id=?", d.ID); err != nil {
		return err
	}
	for i, t := range c.Targets {
		raw, err := json.Marshal(t)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO deployment_targets VALUES (?,?,?,?,?)", d.ID, i, t.Environment, t.Stack, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StackBound reports whether stack deletion would leave a dangling binding.
func (s *Service) StackBound(ctx context.Context, env int64, stack string) (bool, error) {
	var bound bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM deployment_targets WHERE environment_id=? AND stack=?
		UNION ALL SELECT 1 FROM deployments WHERE environment_id=? AND stack=?)`, env, stack, env, stack).Scan(&bound)
	return bound, err
}

// Validate bounds the configuration before opening files or acquiring stack locks.
func (c Configuration) Validate() error {
	if len(c.Targets) > 99 || len(c.Groups) > 100 || c.Targets == nil {
		return &InputError{Msg: "supply a targets array with at most 99 entries and up to 100 groups"}
	}
	if _, err := (Selection{All: true}).Resolve(c.Names(), c.Groups); err != nil {
		return &InputError{Msg: err.Error()}
	}

	for name, members := range c.Groups {
		if len(members) > 100 {
			return &InputError{Msg: "too many group members"}
		}
		for _, target := range c.Names() {
			if target == name {
				return &InputError{Msg: "group name conflicts with a target"}
			}
		}
	}
	return nil
}

// EnvironmentBound checks additional bindings before deleting any stack files.
// The caller holds the environment lock, excluding concurrent attachments.
func (s *Service) EnvironmentBound(ctx context.Context, id int64) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM deployment_targets WHERE environment_id=?)", id).Scan(&found)
	return found, err
}
