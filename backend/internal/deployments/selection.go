package deployments

import (
	"errors"
	"fmt"
)

// Selection names targets directly or through groups. All is exclusive.
type Selection struct {
	Targets []string `json:"targets"`
	Groups  []string `json:"groups"`
	All     bool     `json:"all"`
}

// Resolve returns unique names in deployment order. Callers must authorize
// every resolved target against the same configuration before starting work.
func (s Selection) Resolve(targets []string, groups map[string][]string) ([]string, error) {
	selected := make(map[string]bool, len(targets))
	for _, name := range targets {
		if _, exists := selected[name]; exists || !ValidName(name) {
			return nil, fmt.Errorf("invalid or duplicate target %q", name)
		}
		selected[name] = false
	}
	for group, members := range groups {
		if !ValidName(group) || len(members) == 0 {
			return nil, fmt.Errorf("invalid or empty group %q", group)
		}
		for _, name := range members {
			if _, ok := selected[name]; !ok {
				return nil, fmt.Errorf("group %q references unknown target %q", group, name)
			}
		}
	}

	explicit := len(s.Targets)+len(s.Groups) > 0
	if s.All && explicit {
		return nil, errors.New("all cannot be combined with targets or groups")
	}
	if len(targets) == 0 || (!explicit && !s.All && len(targets) != 1) {
		return nil, errors.New("select at least one deployment target")
	}
	for _, name := range s.Targets {
		if _, ok := selected[name]; !ok {
			return nil, fmt.Errorf("unknown target %q", name)
		}
		selected[name] = true
	}
	for _, group := range s.Groups {
		members, ok := groups[group]
		if !ok {
			return nil, fmt.Errorf("unknown group %q", group)
		}
		for _, name := range members {
			selected[name] = true
		}
	}

	var result []string
	for _, name := range targets {
		if !explicit || selected[name] {
			result = append(result, name)
		}
	}
	return result, nil
}
