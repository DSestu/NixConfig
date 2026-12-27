package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

// Step is one merge into the integration branch.
type Step struct {
	What  string `json:"what"` // agent id, topic id or target branch
	State string `json:"state"`
}

// Merged is the outcome of Merge. With a Conflict, resolve and commit in Path, then merge again.
type Merged struct {
	Topic       string          `json:"topic"`
	Branch      string          `json:"branch"`
	Path        string          `json:"path"`
	Steps       []Step          `json:"steps"`
	Conflict    *state.Conflict `json:"conflict"`
	Uncommitted []string        `json:"uncommitted"` // members whose latest edits are not in yet
}

// Merge brings a topic's integration branch up to date: the topic it builds on, the target,
// then each member in order. It can be repeated at any time.
func (e *Env) Merge(ctx context.Context, id string) (Merged, error) {
	t, err := e.topic(id)
	if err != nil {
		return Merged{}, err
	}
	branch, err := branchOf(t)
	if err != nil {
		return Merged{}, err
	}
	res := Merged{Topic: id, Branch: branch, Path: filepath.Join(Trees(e.Dir), id), Steps: []Step{}, Uncommitted: []string{}}
	if e.Runs[id].State == "merged" {
		return res, fmt.Errorf("topic %q has already landed: plan new work as a new topic", id)
	}
	unlock, err := state.Lock(filepath.Join(e.Dir, "topic-"+id+".lock"))
	if err != nil {
		return res, err
	}
	defer unlock()
	_, done := e.doing("merge", id, "")
	defer done()
	target, err := e.target(ctx, t)
	if err != nil {
		return res, err
	}
	if err := e.open(ctx, t, branch, res.Path, target); err != nil {
		return res, err
	}
	if exists(ctx, res.Path, "MERGE_HEAD") {
		files, err := unmerged(ctx, res.Path)
		if err != nil {
			return res, err
		}
		if len(files) == 0 {
			return res, fmt.Errorf("a resolved merge is not committed yet in %s", res.Path)
		}
		if old := e.Runs[id].Conflict; old != nil {
			res.Conflict = &state.Conflict{With: old.With, Files: files}
		} else {
			res.Conflict = &state.Conflict{Files: files}
		}
		return res, nil
	}
	if ok, err := clean(ctx, res.Path); err != nil || !ok {
		return res, errors.Join(err, fmt.Errorf("%s has changes that are not committed", res.Path))
	}

	merge := func(what, commit, label string) (bool, error) {
		done, err := ancestor(ctx, res.Path, commit, "HEAD")
		if err != nil {
			return false, err
		}
		if done {
			res.Steps = append(res.Steps, Step{what, "already in"})
			return true, nil
		}
		_, err = git(ctx, res.Path, "merge", "--no-ff", "--no-edit", "-m", "Merge "+label+" into "+branch, commit)
		if err == nil {
			res.Steps = append(res.Steps, Step{what, "merged"})
			agent := ""
			if strings.HasPrefix(label, "work") {
				agent = what
			}
			e.event("merged", id, agent, "Merged "+label+" into "+branch)
			return true, nil
		}
		files, ferr := unmerged(ctx, res.Path)
		if ferr != nil || len(files) == 0 {
			_, abort := git(ctx, res.Path, "merge", "--abort")
			_ = abort // there may be no merge to abort
			return false, errors.Join(err, ferr)
		}
		res.Steps = append(res.Steps, Step{what, "conflict"})
		res.Conflict = &state.Conflict{With: what, Files: files}
		e.event("merge_conflict", id, "", fmt.Sprintf("Merging %s into %s needs a resolution", label, branch))
		return false, nil
	}
	finish := func(err error) (Merged, error) {
		return res, errors.Join(err, state.EditRun(e.Dir, id, func(r *state.Run) { r.Conflict = res.Conflict }))
	}

	if t.After != "" && !state.Remote(t.After) { // another repo has nothing to merge here
		if ok, err := e.after(ctx, t, res.Path, merge); !ok || err != nil {
			return finish(err)
		}
	}
	if ok, err := merge(t.Target, target, t.Target); !ok || err != nil {
		return finish(err)
	}
	if err := e.moved(t); err != nil {
		return finish(err)
	}
	for _, m := range t.Members {
		a, err := e.agent(m)
		if err != nil {
			return finish(err)
		}
		head, err := git(ctx, a.Worktree.Path, "rev-parse", "HEAD")
		if err != nil {
			return finish(err)
		}
		if ok, err := clean(ctx, a.Worktree.Path); err != nil {
			return finish(err)
		} else if !ok {
			res.Uncommitted = append(res.Uncommitted, m)
		}
		if err := state.EditRun(e.Dir, id, func(r *state.Run) {
			if !slices.Contains(r.Took, m) {
				r.Took = append(r.Took, m)
			}
		}); err != nil {
			return finish(err)
		}
		label := "work"
		if a.Worktree.Branch != "" {
			label = "work from " + a.Worktree.Branch
		}
		if ok, err := merge(m, head, label); !ok || err != nil {
			return finish(err)
		}
	}
	return finish(nil)
}

// moved refuses a branch that holds work of an agent that has since left the topic: Git has
// no clean way to take a merge out again.
func (e *Env) moved(t state.Topic) error {
	for _, m := range e.Runs[t.ID].Took {
		if !slices.Contains(t.Members, m) {
			return fmt.Errorf("the branch of topic %q still holds the work of agent %q, which left the topic: plan the topic again under a new id", t.ID, m)
		}
	}
	return nil
}

// open creates the branch and its worktree when they do not exist yet.
func (e *Env) open(ctx context.Context, t state.Topic, branch, path, target string) error {
	if _, err := os.Stat(path); err == nil {
		on, err := git(ctx, path, "symbolic-ref", "--short", "HEAD")
		if err == nil && on != branch {
			err = fmt.Errorf("%s is on %q instead of %q", path, on, branch)
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if exists(ctx, e.Root, "refs/heads/"+branch) {
		if _, err := git(ctx, e.Root, "worktree", "add", "--quiet", path, branch); err != nil {
			return err
		}
	} else if _, err := git(ctx, e.Root, "worktree", "add", "--quiet", "--no-track", "-b", branch, path, target); err != nil {
		return err
	}
	base, err := git(ctx, path, "merge-base", target, "HEAD")
	if err != nil {
		return err
	}
	return state.EditRun(e.Dir, t.ID, func(r *state.Run) {
		r.Branch, r.Path = branch, path
		if r.Base == "" {
			r.Base = base
		}
	})
}

// after brings in the topic this one builds on. Once that topic was squash-merged, its commits
// and the squash hold the same lines twice, which Git reports as conflicts. So take in the
// target as it was just before, then record the squash as merged: it adds nothing new.
func (e *Env) after(ctx context.Context, t state.Topic, path string, merge func(what, commit, label string) (bool, error)) (bool, error) {
	first := e.Runs[t.After]
	if first.Branch == "" {
		return false, fmt.Errorf("topic %q builds on %q: merge that one first", t.ID, t.After)
	}
	if first.State != "merged" {
		return merge(t.After, "refs/heads/"+first.Branch, first.Branch)
	}
	if done, err := ancestor(ctx, path, first.Squash, "HEAD"); done || err != nil {
		return done, err
	}
	if in, err := ancestor(ctx, path, first.Tip, "HEAD"); err != nil {
		return false, err
	} else if !in {
		// Never built on it before: the target already has everything.
		return true, nil
	}
	if ok, err := merge(t.After, first.Squash+"^", "the target before "+t.After); !ok || err != nil {
		return ok, err
	}
	same, err := git(ctx, path, "merge-tree", "--write-tree", first.Squash+"^", first.Tip)
	if err != nil && exitCode(err) != 1 {
		return false, err
	}
	landed, err := git(ctx, path, "rev-parse", first.Squash+"^{tree}")
	if err != nil {
		return false, err
	}
	if same != landed {
		return true, nil // changed while landing: merge the target the normal way
	}
	_, err = git(ctx, path, "merge", "--quiet", "--no-edit", "-s", "ours", "-m", "Record "+t.After+" as landed", first.Squash)
	return err == nil, err
}

func unmerged(ctx context.Context, path string) ([]string, error) {
	out, err := git(ctx, path, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}
