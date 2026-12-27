package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	wt "github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/state"
)

// Left is a worktree that stays although its work has landed.
type Left struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// Cleaned is the outcome of Clean.
type Cleaned struct {
	Removed  []string `json:"removed"`
	Branches []string `json:"branches"` // deleted, "origin/" for the remote ones
	Kept     []Left   `json:"kept"`
}

// Clean removes the worktrees whose work has landed and whose threads are settled, then the
// branches of landed work. It never forces a worktree away.
func (e *Env) Clean(ctx context.Context) (Cleaned, error) {
	res := Cleaned{Removed: []string{}, Branches: []string{}, Kept: []Left{}}
	if e.Snap.T3Error != "" || e.Snap.T3SeenAt == nil {
		return res, errors.New("T3 Code is not answering, so nobody knows which threads are settled")
	}
	all, err := wt.List(ctx, e.Root)
	if err != nil {
		return res, err
	}
	ref := wt.DefaultRef(ctx, e.Root)
	if ref == "" {
		return res, errors.New("no main branch to compare with")
	}
	target, err := e.target(ctx, state.Topic{Target: wt.BranchName(ref)})
	if err != nil {
		return res, err
	}
	gone := map[string]string{} // branches of removed worktrees, with their commit
	for i, w := range all {
		if i == 0 || w.Error != "" || w.Path == e.Root { // the main checkout, or already gone
			continue
		}
		landed, err := ancestor(ctx, e.Root, w.Head, target)
		if err != nil {
			return res, err
		}
		ours := false // is known to be done, not just new and still empty
		for _, r := range e.Runs {
			if r.State != "merged" || r.Tip == "" {
				continue
			}
			if in, err := ancestor(ctx, e.Root, w.Head, r.Tip); err == nil && in && !landed {
				landed, ours = true, true
			}
			ours = ours || w.Path == r.Path
		}
		why := ""
		for _, a := range e.Snap.Agents {
			if a.Worktree == nil || a.Worktree.Path != w.Path {
				continue
			}
			ours = true
			if !a.Settled {
				why = fmt.Sprintf("the thread %q is not settled", a.Title)
			}
		}
		if !landed || !ours {
			continue
		}
		for id := range e.Plan.Guests {
			// T3 may not have answered for the other project.
			if e.Plan.Worktrees[id] == w.Path && !slices.ContainsFunc(e.Snap.Agents, func(a state.Agent) bool { return a.ID == id }) {
				why = "an agent of another repo works in it, and T3 Code does not say how it is"
			}
		}
		if why == "" {
			why, err = e.inUse(ctx, w.Path)
			if err != nil {
				return res, err
			}
		}
		if why == "" {
			if _, err := git(ctx, e.Root, "worktree", "remove", w.Path); err != nil {
				why = err.Error()
			}
		}
		if why != "" {
			res.Kept = append(res.Kept, Left{w.Path, why})
			continue
		}
		res.Removed = append(res.Removed, w.Path)
		if w.Branch != "" {
			gone[w.Branch] = w.Head
		}
		e.event("cleaned", "", "", "Removed the worktree of "+w.Branch+", its work has landed")
	}
	return res, e.cleanBranches(ctx, target, gone, &res)
}

// cleanBranches deletes the branches the integrator landed. A branch that is merely part of
// the target is somebody else's: it stays, unless its worktree was just removed.
func (e *Env) cleanBranches(ctx context.Context, target string, gone map[string]string, res *Cleaned) error {
	all, err := wt.List(ctx, e.Root)
	if err != nil {
		return err
	}
	used := map[string]bool{strings.TrimPrefix(strings.TrimPrefix(target, "refs/heads/"), "refs/remotes/origin/"): true}
	for _, w := range all {
		used[w.Branch] = true
	}
	// One call for all branches: a repo can have hundreds, and Git may be slow.
	list := []string{"for-each-ref", "--format=%(objectname) %(refname)", "--no-merged=" + target}
	for _, r := range e.Runs {
		if r.State != "merged" || r.Tip == "" || !exists(ctx, e.Root, r.Tip) { // the commits of an old landing may be gone
			continue
		}
		list = append(list, "--merged="+r.Tip)
		if r.Branch != "" {
			gone[r.Branch] = r.Tip
		}
	}
	if len(list) > 3 {
		refs, err := git(ctx, e.Root, append(list, "refs/heads")...)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(refs, "\n") {
			if head, ref, ok := strings.Cut(line, " "); ok {
				gone[strings.TrimPrefix(ref, "refs/heads/")] = head
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(gone)) {
		if used[name] {
			continue
		}
		if head, err := git(ctx, e.Root, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err != nil || head != gone[name] {
			continue // already gone, or it has newer commits
		}
		// -D because a squash merge never looks merged to Git. The commits are in the PR.
		if _, err := git(ctx, e.Root, "branch", "-D", "--", name); err != nil {
			return err
		}
		res.Branches = append(res.Branches, name)
	}
	if owner, _, _ := strings.Cut(e.Name, "/"); owner != MergeOwner {
		return nil // elsewhere the forge or a person cleans up
	}
	remote, err := git(ctx, e.Root, "ls-remote", "--heads", "origin", "refs/heads/"+prefix+"*")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(remote, "\n") {
		head, ref, _ := strings.Cut(line, "\t")
		for _, r := range e.Runs {
			if r.State != "merged" || r.Tip != head || ref != "refs/heads/"+r.Branch || !strings.HasPrefix(r.Branch, prefix) {
				continue
			}
			// The lease makes the server refuse when somebody pushed meanwhile.
			if _, err := git(ctx, e.Root, "push", "--quiet", "--force-with-lease="+ref+":"+head, "origin", ":"+ref); err != nil {
				return err
			}
			res.Branches = append(res.Branches, "origin/"+r.Branch)
			break
		}
	}
	return nil
}

// inUse says what would be lost or broken without the worktree, or "".
func (e *Env) inUse(ctx context.Context, path string) (string, error) {
	out, err := git(ctx, path, "--no-optional-locks", "status", "--porcelain", "-z", "--ignored")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\x00") {
		file, ignored := strings.CutPrefix(line, "!! ")
		switch {
		case line == "":
		case !ignored:
			return "it has work that is not committed", nil
		// shortcut: ignored folders (node_modules, .venv, dist) count as rebuildable, list them if one ever holds data.
		case strings.HasSuffix(file, "/"):
		default:
			// Git removes ignored files without a word: a local .env may exist only here.
			if info, err := os.Lstat(filepath.Join(path, file)); err != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			here, err := os.ReadFile(filepath.Join(path, file))
			there, err2 := os.ReadFile(filepath.Join(e.Root, file))
			if err != nil || err2 != nil || !bytes.Equal(here, there) {
				return "its ignored file " + file + " differs from the main checkout", nil
			}
		}
	}
	procs, err := filepath.Glob("/proc/[0-9]*/cwd")
	if err != nil {
		return "", err
	}
	for _, p := range procs {
		if dir, err := os.Readlink(p); err == nil && (dir == path || strings.HasPrefix(dir, path+"/")) {
			name, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "comm"))
			return fmt.Sprintf("%s (process %s) still runs in it", strings.TrimSpace(string(name)), filepath.Base(filepath.Dir(p))), nil
		}
	}
	return "", nil
}
