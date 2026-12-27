// Package ops changes branches on behalf of the integrator agent. It works only on
// integration/* branches, in worktrees of its own, and never forces or resets. Only Clean deletes.
package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

// MergeOwner is the only account whose repos may be merged into without a person.
const MergeOwner = "DSestu"

const prefix = "integration/"

// Env is the repo the commands work on.
type Env struct {
	Root, Name string // main checkout, and owner/name
	Dir        string // state directory
	Snap       state.Snapshot
	Plan       state.Plan
	Controls   state.Controls
	Runs       map[string]state.Run
}

// Trees is where the integration worktrees live.
func Trees(dir string) string { return filepath.Join(dir, "trees") }

// Load reads everything the commands need to decide.
func Load(root, name, dir string, snap state.Snapshot) (*Env, error) {
	e := &Env{Root: root, Name: name, Dir: dir, Snap: snap}
	var err1, err2, err3 error
	e.Plan, err1 = state.ReadPlan(filepath.Join(dir, "plan.json"))
	e.Controls, err2 = state.ReadControls(dir)
	e.Runs, err3 = state.ReadRuns(dir)
	return e, errors.Join(err1, err2, err3)
}

func (e *Env) topic(id string) (state.Topic, error) {
	for _, t := range e.Plan.Topics {
		if t.ID == id {
			if e.Controls.Holds[id] {
				return t, fmt.Errorf("topic %q is on hold: the user must release it on the page", id)
			}
			// A click counts before the agent has planned again.
			for a, to := range e.Controls.Pins {
				listed := slices.ContainsFunc(e.Snap.Agents, func(x state.Agent) bool { return x.ID == a })
				if in := slices.Contains(t.Members, a); listed && (in && to != id && (to != "" || len(t.Members) > 1) || !in && to == id) {
					return t, fmt.Errorf("the user moved agent %q: store a plan that follows it first", a)
				}
			}
			return t, nil
		}
	}
	return state.Topic{}, fmt.Errorf("no topic %q in the plan", id)
}

func (e *Env) agent(id string) (state.Agent, error) {
	for _, a := range e.Snap.Agents {
		if a.ID == id {
			// The snapshot can be older than the plan: never merge the worktree T3 knows instead.
			if own := e.Plan.Worktrees[id]; own != "" && (a.Worktree == nil || a.Worktree.Path != own) {
				return a, fmt.Errorf("agent %q: its worktree %s is not in the last refresh: try again in a few seconds, or correct \"worktrees\" in the plan if it is gone", id, own)
			}
			if a.Worktree == nil || a.SharedCheckout {
				return a, fmt.Errorf("agent %q has no worktree of its own", id)
			}
			return a, nil
		}
	}
	return state.Agent{}, fmt.Errorf("agent %q is not listed any more", id)
}

func (e *Env) event(kind, topic, agent, text string) {
	title := ""
	for _, a := range e.Snap.Agents {
		if a.ID == agent {
			title = a.Title
		}
	}
	// The history is a courtesy: the work itself is recorded in Git and in the run.
	_ = state.AppendEvents(filepath.Join(e.Dir, "events.jsonl"), []state.Event{{At: time.Now(), Kind: kind, Topic: topic, AgentID: agent, Title: title, Text: text}})
}

// doing records what this process does for the page, until done is called. Like the history,
// it is a courtesy: a failure must not stop the work.
func (e *Env) doing(command, topic, first string) (step func(string), done func()) {
	d := state.Doing{Command: command, Topic: topic, At: time.Now()}
	step = func(name string) {
		d.Step = name
		_ = state.EditDoing(e.Dir, func(m map[int]state.Doing) { m[os.Getpid()] = d })
	}
	step(first)
	return step, func() {
		_ = state.EditDoing(e.Dir, func(m map[int]state.Doing) { delete(m, os.Getpid()) })
	}
}

// branchOf is the topic's integration branch, also for a topic with a single worktree.
func branchOf(t state.Topic) (string, error) {
	if t.Branch == "" {
		return prefix + t.ID, nil
	}
	if !strings.HasPrefix(t.Branch, prefix) {
		return "", fmt.Errorf("topic %q: branch %q must start with %s", t.ID, t.Branch, prefix)
	}
	return t.Branch, nil
}

type cmdError struct {
	name, out string
	code      int
}

func (e *cmdError) Error() string { return fmt.Sprintf("%s: %s", e.name, e.out) }

func exitCode(err error) int {
	var e *cmdError
	if errors.As(err, &e) {
		return e.code
	}
	return 0
}

// run returns trimmed stdout. Network calls get a generous limit.
func run(ctx context.Context, dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, &stderr
	cmd.WaitDelay = time.Second
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return k == "GIT_DIR" || k == "GIT_WORK_TREE" || k == "GIT_INDEX_FILE"
	}), "GIT_EDITOR=true", "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	err := cmd.Run()
	out := strings.TrimSpace(stdout.String())
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = out
		}
		if msg == "" {
			msg = err.Error()
		}
		return out, &cmdError{name + " " + args[0], msg, cmd.ProcessState.ExitCode()}
	}
	return out, nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	return run(ctx, dir, "git", args...)
}

func exists(ctx context.Context, dir, ref string) bool {
	_, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

func ancestor(ctx context.Context, dir, a, b string) (bool, error) {
	_, err := git(ctx, dir, "merge-base", "--is-ancestor", a, b)
	if exitCode(err) == 1 {
		return false, nil
	}
	return err == nil, err
}

func clean(ctx context.Context, dir string) (bool, error) {
	out, err := git(ctx, dir, "--no-optional-locks", "status", "--porcelain")
	return out == "", err
}

// target refreshes and returns the ref a topic lands on.
func (e *Env) target(ctx context.Context, t state.Topic) (string, error) {
	if strings.HasPrefix(t.Target, "-") {
		return "", fmt.Errorf("bad target %q", t.Target)
	}
	if _, err := git(ctx, e.Root, "remote", "get-url", "origin"); err != nil {
		return "refs/heads/" + t.Target, nil // a repo without a remote
	}
	if _, err := git(ctx, e.Root, "fetch", "--quiet", "origin", "refs/heads/"+t.Target+":refs/remotes/origin/"+t.Target); err != nil {
		return "", err
	}
	return "refs/remotes/origin/" + t.Target, nil
}
