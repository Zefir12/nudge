package gitstacks

import (
	"context"
	"errors"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// maxScanList bounds each list a scan answers (branches, tags, compose files, env files).
const maxScanList = 1000

// composePatterns and envPatterns match a file's base name as a compose file or env file.
var (
	composePatterns = []string{"compose.y*ml", "compose-*.y*ml", "compose.*.y*ml", "docker-compose*.y*ml"}
	envPatterns     = []string{".env*", "*.env", "*.env.example"}
)

// Scan is what a repository offers a git stack form: its refs, and the compose and env
// files at the head of one ref.
type Scan struct {
	// Commit is the head of Ref, the ref scanned (the default branch when none was asked).
	Commit, Ref string
	// DefaultBranch is the remote's default branch, empty if it has none.
	DefaultBranch string
	Branches      []string
	Tags          []string
	ComposeFiles  []string
	EnvFiles      []string
	// Truncated says a list was cut at maxScanList.
	Truncated bool
}

// Scan tries in as stack's source (stack may not exist yet) without saving anything, lists
// the repository's branches and tags, and walks the tree at the head of in.Ref for files
// named like compose and env files.
func (s *Service) Scan(ctx context.Context, env int64, stack string, in Input) (Scan, error) {
	src, err := s.Prepare(ctx, env, stack, in)
	if err != nil {
		return Scan{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	auth, err := s.auth(src)
	if err != nil {
		return Scan{}, err
	}
	byName, err := listRefs(ctx, src, auth)
	if err != nil {
		return Scan{}, err
	}
	ref, _, err := resolveIn(byName, src.Ref)
	if err != nil {
		return Scan{}, err
	}
	res := Scan{Ref: ref.Short(), Branches: []string{}, Tags: []string{}, ComposeFiles: []string{}, EnvFiles: []string{}}
	if head, ok := byName[plumbing.HEAD]; ok && head.Type() == plumbing.SymbolicReference && head.Target().IsBranch() {
		res.DefaultBranch = head.Target().Short()
	}
	for name := range byName {
		switch {
		case name.IsBranch():
			res.Branches = append(res.Branches, name.Short())
		case name.IsTag() && !isPeeled(name):
			res.Tags = append(res.Tags, name.Short())
		}
	}
	slices.Sort(res.Branches)
	slices.Sort(res.Tags)
	res.Branches, res.Truncated = bound(res.Branches, res.Truncated)
	res.Tags, res.Truncated = bound(res.Tags, res.Truncated)

	commit, done, err := s.clone(ctx, src, auth, ref)
	if err != nil {
		return Scan{}, err
	}
	defer done()
	res.Commit = commit.Hash.String()
	if err := walkFiles(ctx, commit, &res); err != nil {
		return Scan{}, err
	}
	return res, nil
}

// isPeeled says name is the "^{}" entry ls-remote adds for an annotated tag's commit.
func isPeeled(name plumbing.ReferenceName) bool {
	return strings.HasSuffix(name.String(), "^{}")
}

// bound cuts list at maxScanList, noting it in truncated.
func bound(list []string, truncated bool) ([]string, bool) {
	if len(list) > maxScanList {
		return list[:maxScanList], true
	}
	return list, truncated
}

// walkFiles adds the commit's regular files named like compose or env files to res, in
// tree order.
func walkFiles(ctx context.Context, commit *object.Commit, res *Scan) error {
	tree, err := commit.Tree()
	if err != nil {
		return fetchError(err)
	}
	w := object.NewTreeWalker(tree, true, nil)
	defer w.Close()
	for {
		if err := ctx.Err(); err != nil {
			return fetchError(err)
		}
		name, entry, err := w.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fetchError(err)
		}
		if entry.Mode != filemode.Regular && entry.Mode != filemode.Executable && entry.Mode != filemode.Deprecated {
			continue
		}
		base := path.Base(name)
		switch {
		case matchAny(composePatterns, base):
			if len(res.ComposeFiles) == maxScanList {
				res.Truncated = true
				continue
			}
			res.ComposeFiles = append(res.ComposeFiles, name)
		case matchAny(envPatterns, base):
			if len(res.EnvFiles) == maxScanList {
				res.Truncated = true
				continue
			}
			res.EnvFiles = append(res.EnvFiles, name)
		}
	}
}

func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}
