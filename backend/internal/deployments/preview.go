package deployments

import (
	"slices"
)

// ReleaseRequest selects targets and supplies per-target substitutions.
type ReleaseRequest struct {
	Revision  *int64     `json:"revision"`
	Promotion *Promotion `json:"promotion"`
	Reconnect int        `json:"reconnect_seconds"`
	Skip      bool       `json:"skip_unchanged"`

	Schedule
	Selection
	Variables map[string]map[string]string `json:"variables"`
}

// Planned binds validated values to a target snapshot.
type Planned struct {
	Reconnect int
	Skip      bool
	After     []string
	Candidate string
	Target    Target
	Values    map[string]string
}

// Select snapshots group membership. A nil grant denotes an authorized user,
// never a deployment token.
func (c Configuration) Select(sel Selection, grant []string) ([]Target, error) {
	names, err := sel.Resolve(c.Names(), c.Groups)
	if err != nil {
		return nil, &InputError{Msg: err.Error()}
	}
	var targets []Target
	for _, t := range append([]Target{c.Default}, c.Targets...) {
		if slices.Contains(names, t.Name) {
			if grant != nil && !slices.Contains(grant, t.ID) {
				return nil, ErrForbidden
			}
			targets = append(targets, t)
		}
	}
	return targets, nil
}

// Plan validates every variable before returning any work.
func (c Configuration) Plan(req ReleaseRequest, grant []string) ([]Planned, error) {
	if req.Revision != nil && *req.Revision != c.Revision {
		return nil, &InputError{Msg: "target configuration changed, refresh before deploying"}
	}
	if req.Reconnect < 0 || req.Reconnect > 86400 {
		return nil, &InputError{Msg: "reconnect_seconds must be between 0 and 86400"}
	}
	targets, err := c.Select(req.Selection, grant)
	if err != nil {
		return nil, err
	}
	var plan []Planned
	found := 0
	for _, t := range targets {
		values, ok := req.Variables[t.Name]
		if req.Promotion != nil && !ok {
			return nil, &InputError{Msg: "missing image mapping for selected target"}
		}
		if ok {
			found++
		}
		if err := validVariables(Deployment{Variables: t.Variables}, values); err != nil {
			return nil, err
		}
		plan = append(plan, Planned{Target: t, Values: values, Reconnect: req.Reconnect, Skip: req.Skip})
	}
	if found != len(req.Variables) {
		return nil, &InputError{Msg: "variables supplied for unselected target"}
	}
	if err := req.order(plan); err != nil {
		return nil, err
	}
	return plan, nil
}
