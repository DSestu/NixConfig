package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

const keepResults = 100

// ready returns a topic's run when its worktree is clean and without a pending merge.
func (e *Env) ready(ctx context.Context, id string) (state.Topic, state.Run, error) {
	t, err := e.topic(id)
	if err != nil {
		return t, state.Run{}, err
	}
	r := e.Runs[id]
	if r.Path == "" {
		return t, r, fmt.Errorf("topic %q has no integration branch yet: run integrator merge %s", id, id)
	}
	if r.State == "merged" {
		return t, r, fmt.Errorf("topic %q has already landed", id)
	}
	ok, err := clean(ctx, r.Path)
	if err == nil && (!ok || exists(ctx, r.Path, "MERGE_HEAD")) {
		err = fmt.Errorf("%s has work that is not committed", r.Path)
	}
	return t, r, err
}

func readResults(dir string) (map[string]state.Test, error) {
	m := map[string]state.Test{}
	b, err := os.ReadFile(filepath.Join(dir, "tests.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

// Test runs the full suite on a topic, unless this exact code already has a result.
// Only one heavy run happens at a time on this machine, whatever the repo.
func (e *Env) Test(ctx context.Context, id string, again bool) (res state.Test, cached bool, err error) {
	_, r, err := e.ready(ctx, id)
	if err != nil {
		return res, false, err
	}
	set, err := state.ReadSettings(e.Dir)
	if err != nil {
		return res, false, err
	}
	if set.Test == "" {
		return res, false, errors.New("no test command yet: confirm one with the user, then run integrator settings")
	}
	step, done := e.doing("test", id, "queue")
	defer done()
	unlock, err := state.LockWait(ctx, filepath.Join(filepath.Dir(e.Dir), "heavy.lock"))
	if err != nil {
		return res, false, err
	}
	defer unlock()
	step("")
	tree, err := git(ctx, r.Path, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return res, false, err
	}
	results, err := readResults(e.Dir)
	if err != nil {
		return res, false, err
	}
	key := tree + " " + set.Test
	if old, ok := results[key]; ok && !again {
		return old, true, state.EditRun(e.Dir, id, func(r *state.Run) { r.Test = &old })
	}
	logs := filepath.Join(e.Dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return res, false, err
	}
	start := time.Now()
	res = state.Test{Tree: tree, Command: set.Test, At: start, Log: filepath.Join(logs, fmt.Sprintf("%s-%d.log", id, start.Unix()))}
	if err := state.EditRun(e.Dir, id, func(r *state.Run) { r.Testing = &start }); err != nil {
		return res, false, err
	}
	e.event("testing", id, "", "Tests started on "+r.Branch)
	// Only shows progress. After a kill it stays until the next run; the page ignores old ones.
	defer func() { _ = state.EditRun(e.Dir, id, func(r *state.Run) { r.Testing = nil }) }()
	res.OK, err = shell(ctx, r.Path, set.Test, res.Log)
	if err != nil {
		return res, false, err
	}
	res.Seconds = int(time.Since(start).Seconds())
	// A run that edits the code proves nothing about the commit.
	if _, _, err := e.ready(ctx, id); err != nil {
		return res, false, fmt.Errorf("the test command changed the worktree: %w", err)
	}
	if now, err := git(ctx, r.Path, "rev-parse", "HEAD^{tree}"); err != nil || now != tree {
		return res, false, errors.Join(err, errors.New("the branch moved during the tests: run them again"))
	}
	if len(results) >= keepResults {
		clear(results)
	}
	results[key] = res
	if err := state.WriteJSON(filepath.Join(e.Dir, "tests.json"), results); err != nil {
		return res, false, err
	}
	text := "Tests failed on " + r.Branch
	if res.OK {
		text = "Tests passed on " + r.Branch
	}
	e.event("tested", id, "", text)
	return res, false, state.EditRun(e.Dir, id, func(r *state.Run) { r.Test = &res })
}

// shell runs a command line the user confirmed. A failing command is not an error.
func shell(ctx context.Context, dir, line, log string) (bool, error) {
	f, err := os.OpenFile(log, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return false, err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, "bash", "-c", line)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, f, f
	// Test runners start children: stop the whole group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if c := exit.ExitCode(); c == 126 || c == 127 {
			return false, fmt.Errorf("the command could not start (exit %d), see %s", c, log)
		}
		return false, nil
	}
	return err == nil, err
}

// Blame is the merge after which a command stopped passing.
type Blame struct {
	Commit string `json:"commit"` // "" when it passes on no step
	Step   string `json:"step"`
	Log    string `json:"log"`
}

// Blame reruns a command, normally only the failed tests, on each merge step of a topic.
func (e *Env) Blame(ctx context.Context, id, line string) (Blame, error) {
	_, r, err := e.ready(ctx, id)
	if err != nil {
		return Blame{}, err
	}
	out, err := git(ctx, r.Path, "rev-list", "--first-parent", r.Base+"..HEAD")
	if err != nil {
		return Blame{}, err
	}
	step, done := e.doing("blame", id, "queue")
	defer done()
	unlock, err := state.LockWait(ctx, filepath.Join(filepath.Dir(e.Dir), "heavy.lock"))
	if err != nil {
		return Blame{}, err
	}
	defer unlock()
	step("")
	if err := os.MkdirAll(filepath.Join(e.Dir, "logs"), 0o700); err != nil {
		return Blame{}, err
	}
	scratch := filepath.Join(Trees(e.Dir), ".blame-"+id)
	if _, err := git(ctx, e.Root, "worktree", "add", "--quiet", "--force", "--detach", scratch, r.Base); err != nil {
		return Blame{}, err
	}
	// Made here and holding only test output, so it may go whatever is in it.
	defer git(context.WithoutCancel(ctx), e.Root, "worktree", "remove", "--force", scratch)
	// Backwards from the tip: at the start, a test that came with the topic does not exist yet.
	var bad Blame
	for i, commit := range append(strings.Fields(out), r.Base) {
		if _, err := git(ctx, scratch, "checkout", "--quiet", "--force", "--detach", commit); err != nil {
			return Blame{}, err
		}
		log := filepath.Join(e.Dir, "logs", fmt.Sprintf("%s-blame-%d.log", id, i))
		ok, err := shell(ctx, scratch, line, log)
		if err != nil {
			return Blame{}, err
		}
		if ok && i == 0 {
			return Blame{}, errors.New("the command passes on the finished branch: the failure is not stable, or the command is not the failing one")
		}
		if ok {
			return bad, nil
		}
		step, err := git(ctx, scratch, "log", "-1", "--format=%s")
		if err != nil {
			return Blame{}, err
		}
		bad = Blame{commit, step, log}
	}
	return Blame{Step: "passes on no step: it was broken before this topic, or it is a new test that never passed", Log: bad.Log}, nil
}
