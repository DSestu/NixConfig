package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

// Time for a forge to register checks on a new commit before "none" is believed.
var checksDelay = 20 * time.Second

// Landed is the outcome of Land.
type Landed struct {
	PR     string   `json:"pr"`
	State  string   `json:"state"` // "open" or "merged"
	Next   string   `json:"next"`
	Remove []string `json:"canRemove"` // worktrees and branches the user may delete
	Kept   []string `json:"notLanded"` // agents with work that is not in the PR
}

// checkLand lists everything that must hold before a topic leaves this machine.
func (e *Env) checkLand(ctx context.Context, t state.Topic, r state.Run, tip string) error {
	target, err := e.target(ctx, t)
	if err != nil {
		return err
	}
	if ok, err := ancestor(ctx, r.Path, target, tip); err != nil || !ok {
		return errors.Join(err, fmt.Errorf("%s does not have the latest %s: run merge and test again", r.Branch, t.Target))
	}
	if err := e.moved(t); err != nil {
		return err
	}
	for _, m := range t.Members {
		a, err := e.agent(m)
		if err != nil {
			return err
		}
		if a.Busy() || a.NeedsYou {
			return fmt.Errorf("agent %q has not finished", a.Title)
		}
		if ok, err := clean(ctx, a.Worktree.Path); err != nil || !ok {
			return errors.Join(err, fmt.Errorf("agent %q has work that is not committed", a.Title))
		}
		head, err := git(ctx, a.Worktree.Path, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		if ok, err := ancestor(ctx, r.Path, head, tip); err != nil || !ok {
			return errors.Join(err, fmt.Errorf("the latest work of agent %q is not merged: run merge and test again", a.Title))
		}
	}
	set, err := state.ReadSettings(e.Dir)
	if err != nil {
		return err
	}
	tree, err := git(ctx, r.Path, "rev-parse", tip+"^{tree}")
	if err != nil {
		return err
	}
	if set.Test == "" || r.Test == nil || !r.Test.OK || r.Test.Tree != tree || r.Test.Command != set.Test {
		return errors.New("the full tests have not passed on exactly this code: run integrator test")
	}
	return nil
}

type pull struct {
	URL         string
	BaseRefName string
	HeadRefOid  string
	State       string
	MergeCommit *struct{ OID string }
}

func (e *Env) pull(ctx context.Context, path, ref string) (pull, error) {
	var p pull
	out, err := run(ctx, path, "gh", "pr", "view", ref, "-R", e.Name, "--json", "url,state,mergeCommit,baseRefName,headRefOid")
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal([]byte(out), &p)
}

// Land pushes a topic and opens its PR. In the user's own repos it then waits for the checks
// and squash-merges; everywhere else it stops at the open PR.
func (e *Env) Land(ctx context.Context, id, title string) (Landed, error) {
	if _, err := e.topic(id); err != nil { // also makes id safe as a file name
		return Landed{}, err
	}
	unlock, err := state.Lock(filepath.Join(e.Dir, "topic-"+id+".lock"))
	if err != nil {
		return Landed{}, err
	}
	defer unlock()
	if e.Runs, err = state.ReadRuns(e.Dir); err != nil { // may have changed while waiting
		return Landed{}, err
	}
	t, r, err := e.ready(ctx, id)
	if err != nil {
		return Landed{}, err
	}
	if r.State == "open" {
		// A person may have merged it since.
		if p, err := e.pull(ctx, r.Path, r.PR); err != nil {
			return Landed{}, err
		} else if p.State == "MERGED" {
			return e.landed(ctx, t, r, p)
		}
	}
	// Everything below is about this one commit, whatever is added meanwhile.
	tip, err := git(ctx, r.Path, "rev-parse", "HEAD")
	if err != nil {
		return Landed{}, err
	}
	if err := e.checkLand(ctx, t, r, tip); err != nil {
		return Landed{}, err
	}
	owner, _, _ := strings.Cut(e.Name, "/")
	mine := owner == MergeOwner
	base := t.Target
	if first := e.Runs[t.After]; t.After != "" && first.State != "merged" {
		if mine || first.PR == "" {
			return Landed{}, fmt.Errorf("topic %q must land first", t.After)
		}
		base = first.Branch // a stacked PR
	}
	step, done := e.doing("land", id, "push")
	defer done()
	if _, err := git(ctx, r.Path, "push", "--quiet", "origin", tip+":refs/heads/"+r.Branch); err != nil {
		return Landed{}, err
	}
	p, err := e.pull(ctx, r.Path, r.Branch)
	if err != nil || p.State != "OPEN" {
		if title == "" {
			return Landed{}, errors.New("a new PR needs --title, in the style of this repo")
		}
		if _, err := run(ctx, r.Path, "gh", "pr", "create", "-R", e.Name, "--base", base, "--head", r.Branch, "--title", title, "--body", ""); err != nil {
			return Landed{}, err
		}
		if p, err = e.pull(ctx, r.Path, r.Branch); err != nil {
			return Landed{}, err
		}
		e.event("pr", t.ID, "", "Opened "+p.URL)
	} else if p.BaseRefName != base {
		if _, err := run(ctx, r.Path, "gh", "pr", "edit", p.URL, "--base", base); err != nil {
			return Landed{}, err
		}
	}
	if err := state.EditRun(e.Dir, id, func(r *state.Run) { r.PR, r.State, r.Tip = p.URL, "open", tip }); err != nil {
		return Landed{}, err
	}
	// The remote's owner is not proof enough: the PR itself must be in the user's repo.
	if mine && !strings.HasPrefix(p.URL, "https://github.com/"+MergeOwner+"/") {
		return Landed{PR: p.URL, State: "open"}, errors.New("not merged: this PR is not in a repo of " + MergeOwner)
	}
	if !mine {
		return Landed{PR: p.URL, State: "open", Next: "Not your own repo: a person merges this PR.", Remove: []string{}, Kept: []string{}}, nil
	}

	step("checks")
	if err := waitChecks(ctx, r.Path, p.URL); err != nil {
		return Landed{PR: p.URL, State: "open"}, err
	}
	// The user may have put the topic on hold while the checks ran.
	if c, err := state.ReadControls(e.Dir); err != nil || c.Holds[id] {
		return Landed{PR: p.URL, State: "open"}, errors.Join(err, errors.New("not merged: the topic is on hold"))
	}
	step("merge")
	if _, err := run(ctx, r.Path, "gh", "pr", "merge", p.URL, "--squash", "--match-head-commit", tip); err != nil {
		return Landed{PR: p.URL, State: "open"}, err
	}
	if p, err = e.pull(ctx, r.Path, p.URL); err != nil {
		return Landed{PR: p.URL, State: "open"}, err
	}
	if p.State != "MERGED" {
		return Landed{PR: p.URL, State: "open", Next: "GitHub has queued the merge: run land again later."}, nil
	}
	return e.landed(ctx, t, r, p)
}

func (e *Env) landed(ctx context.Context, t state.Topic, r state.Run, p pull) (Landed, error) {
	if p.MergeCommit == nil {
		return Landed{PR: p.URL, State: "merged"}, errors.New("GitHub does not say which commit the PR became: run land again")
	}
	if _, err := e.target(ctx, t); err != nil { // so that the squash commit exists here
		return Landed{PR: p.URL, State: "merged"}, err
	}
	now := time.Now()
	err := state.EditRun(e.Dir, t.ID, func(r *state.Run) {
		r.State, r.Squash, r.Tip = "merged", p.MergeCommit.OID, p.HeadRefOid
		r.Title, r.LandedAt = t.Title, &now
	})
	e.event("landed", t.ID, "", "“"+t.Title+"” landed on "+t.Target)
	res := Landed{PR: p.URL, State: "merged", Next: "Settle the finished threads, then run integrator clean.", Remove: []string{}, Kept: []string{}}
	// Only what is wholly in the PR may be offered for removal: work goes on while checks run.
	landed := func(path string) bool {
		head, err1 := git(ctx, path, "rev-parse", "HEAD")
		tidy, err2 := clean(ctx, path)
		if err1 != nil || err2 != nil || !tidy {
			return false
		}
		in, err := ancestor(ctx, path, head, p.HeadRefOid)
		return err == nil && in
	}
	if landed(r.Path) {
		res.Remove = append(res.Remove, r.Path, r.Branch)
	}
	for _, m := range t.Members {
		if a, err := e.agent(m); err == nil {
			if a.Busy() || !landed(a.Worktree.Path) {
				res.Kept = append(res.Kept, m)
				continue
			}
			res.Remove = append(res.Remove, a.Worktree.Path)
			if a.Worktree.Branch != "" {
				res.Remove = append(res.Remove, a.Worktree.Branch)
			}
		}
	}
	return res, err
}

// waitChecks returns nil when every check passed, or when the repo has none.
func waitChecks(ctx context.Context, dir, url string) error {
	for try := 0; ; try++ {
		out, err := run(ctx, dir, "gh", "pr", "checks", url, "--json", "name,bucket")
		var e *cmdError
		if errors.As(err, &e) && strings.Contains(e.out, "no checks reported") {
			if try > 0 {
				return nil
			}
		} else {
			// gh exits with a code for failed and pending checks but still prints them.
			var checks []struct{ Name, Bucket string }
			if json.Unmarshal([]byte(out), &checks) != nil {
				return errors.Join(err, errors.New("could not read the checks"))
			}
			pending := false
			for _, c := range checks {
				switch c.Bucket {
				case "fail", "cancel":
					return fmt.Errorf("check %q failed on %s", c.Name, url)
				case "pending":
					pending = true
				}
			}
			if !pending && try > 0 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(checksDelay):
		}
	}
}
