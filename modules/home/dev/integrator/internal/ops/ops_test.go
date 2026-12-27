package ops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	wt "github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/state"
)

var ctx = context.Background()

// fixture is a real repo with a remote, one worktree per agent and a fake gh.
type fixture struct {
	*Env
	t   *testing.T
	tmp string
}

// The fake forge keeps one PR and squash-merges it for real into the bare remote.
const gh = `#!/usr/bin/env bash
set -e
echo "$@" >> "$FAKE/calls"
[ ! -f "$FAKE/state/repo/doing.json" ] || grep -oE '"step": ?"[a-z]*"' "$FAKE/state/repo/doing.json" | cut -d'"' -f4 >> "$FAKE/steps" || true
case "$1 $2" in
"pr view")
  [ -f "$FAKE/pr" ] || { echo "no pull requests found" >&2; exit 1; }
  c=null; [ -f "$FAKE/oid" ] && c="{\"oid\":\"$(cat "$FAKE/oid")\"}"
  base=$(cat "$FAKE/base"); head=$(git ls-remote origin "refs/heads/integration/*" | head -1 | cut -f1)
  echo "{\"url\":\"https://github.com/$(cat "$FAKE/where")/pull/1\",\"baseRefName\":\"$base\",\"headRefOid\":\"$head\",\"state\":\"$(cat "$FAKE/pr")\",\"mergeCommit\":$c}" ;;
"pr create") echo OPEN > "$FAKE/pr"; echo "$6" > "$FAKE/base"; [ -f "$FAKE/where" ] || echo "$4" > "$FAKE/where" ;;
"pr edit") echo "$5" > "$FAKE/base" ;;
"pr checks")
  [ -f "$FAKE/checks" ] || { echo "no checks reported on the branch" >&2; exit 1; }
  cat "$FAKE/checks" ;;
"pr merge")
  branch=$(git symbolic-ref --short HEAD)
  t=$(git merge-tree --write-tree origin/main "$branch")
  c=$(git commit-tree -p origin/main -m squash "$t")
  git push -q origin "$c:refs/heads/main"
  echo "$c" > "$FAKE/oid"; echo MERGED > "$FAKE/pr" ;;
esac
`

func setup(t *testing.T, name string, agents ...string) *fixture {
	tmp := t.TempDir()
	for k, v := range map[string]string{
		"HOME": tmp, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null", "FAKE": tmp,
		"GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@b", "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@b",
		"PATH": filepath.Join(tmp, "bin") + ":" + os.Getenv("PATH"),
	} {
		t.Setenv(k, v)
	}
	f := &fixture{t: t, tmp: tmp}
	bash, err := run(ctx, tmp, "bash", "-c", "command -v bash")
	if err != nil {
		t.Fatal(err)
	}
	f.write("bin/gh", strings.Replace(gh, "/usr/bin/env bash", bash, 1))
	if err := os.Chmod(filepath.Join(tmp, "bin/gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tmp, "repo")
	f.write("repo/base", "1\n2\n3\n4\n5\n")
	f.git("repo", "init", "-q", "-b", "main")
	f.git("repo", "add", "-A")
	f.git("repo", "commit", "-qm", "start")
	f.git("", "init", "-q", "--bare", "-b", "main", "remote")
	f.git("repo", "remote", "add", "origin", filepath.Join(tmp, "remote"))
	f.git("repo", "push", "-q", "origin", "main")
	f.Env = &Env{Root: root, Name: name, Dir: filepath.Join(tmp, "state", "repo"), Plan: state.EmptyPlan(), Runs: map[string]state.Run{}}
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		path := filepath.Join(tmp, a)
		f.git("repo", "worktree", "add", "-q", "-b", "work/"+a, path, "main")
		f.Snap.Agents = append(f.Snap.Agents, state.Agent{ID: a, Title: a, Status: "idle", Worktree: &wt.Worktree{Path: path, Branch: "work/" + a}})
	}
	delay := checksDelay
	checksDelay = time.Millisecond
	t.Cleanup(func() { checksDelay = delay })
	return f
}

func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	out, err := git(ctx, filepath.Join(f.tmp, dir), args...)
	if err != nil {
		f.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func (f *fixture) write(path, text string) {
	f.t.Helper()
	path = filepath.Join(f.tmp, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) commit(agent, file, text string) {
	f.t.Helper()
	f.write(agent+"/"+file, text)
	f.git(agent, "add", "-A")
	f.git(agent, "commit", "-qm", agent+" "+file)
}

func (f *fixture) topic(id string, members ...string) state.Topic {
	return state.Topic{ID: id, Title: id, Target: "main", Members: members}
}

// fresh is what a new command would read.
func (f *fixture) fresh() *fixture {
	f.t.Helper()
	var err error
	if f.Runs, err = state.ReadRuns(f.Dir); err != nil {
		f.t.Fatal(err)
	}
	if f.Controls, err = state.ReadControls(f.Dir); err != nil {
		f.t.Fatal(err)
	}
	return f
}

func (f *fixture) merge(id string) Merged {
	f.t.Helper()
	m, err := f.fresh().Merge(ctx, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return m
}

func (f *fixture) test(id, line string) (state.Test, bool) {
	f.t.Helper()
	if err := state.WriteJSON(filepath.Join(f.Dir, "settings.json"), state.Settings{Test: line}); err != nil {
		f.t.Fatal(err)
	}
	res, cached, err := f.fresh().Test(ctx, id, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return res, cached
}

func refused(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want an error with %q, got %v", want, err)
	}
}

func steps(m Merged) string {
	var s []string
	for _, x := range m.Steps {
		s = append(s, x.What+":"+x.State)
	}
	return strings.Join(s, " ")
}

func TestMergeAndResolve(t *testing.T) {
	f := setup(t, "o/r", "a", "b")
	f.Plan.Topics = []state.Topic{f.topic("one", "a", "b")}
	f.commit("a", "base", "A\n2\n3\n4\n5\n")
	f.commit("b", "base", "B\n2\n3\n4\n5\n")
	f.write("b/later", "not committed")
	before := f.git("repo", "status", "--porcelain") + f.git("a", "rev-parse", "HEAD")

	m := f.merge("one")
	if steps(m) != "main:already in a:merged b:conflict" || m.Conflict == nil || m.Conflict.With != "b" || !slices.Equal(m.Conflict.Files, []string{"base"}) {
		t.Fatalf("%+v %+v", m, m.Conflict)
	}
	if !slices.Equal(m.Uncommitted, []string{"b"}) {
		t.Errorf("uncommitted %v", m.Uncommitted)
	}
	if again := f.merge("one"); again.Conflict == nil || again.Conflict.With != "b" {
		t.Errorf("a repeat must show the same conflict: %+v", again)
	}
	_, _, err := f.fresh().Test(ctx, "one", false)
	refused(t, err, "not committed")

	if err := os.WriteFile(filepath.Join(m.Path, "base"), []byte("AB\n2\n3\n4\n5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := git(ctx, m.Path, "commit", "-qam", "resolve"); err != nil {
		t.Fatal(err)
	}
	if m = f.merge("one"); m.Conflict != nil || steps(m) != "main:already in a:already in b:already in" {
		t.Errorf("after resolving: %+v", m)
	}
	if f.fresh().Runs["one"].Conflict != nil {
		t.Error("the conflict is still recorded")
	}
	if now := f.git("repo", "status", "--porcelain") + f.git("a", "rev-parse", "HEAD"); now != before {
		t.Error("changed something outside the integration branch")
	}
	notes, err := f.fresh().Sync(ctx, "one")
	if err != nil || len(notes) != 2 || !strings.Contains(notes[0].Message, "git merge integration/one") {
		t.Errorf("%v %+v", err, notes)
	}
	if len(f.fresh().Runs["one"].Sync) != 2 {
		t.Error("did not record who was asked")
	}
}

func TestMergeRefuses(t *testing.T) {
	f := setup(t, "o/r", "a", "b")
	f.commit("a", "x", "x")
	bad := f.topic("bad", "a")
	bad.Branch = "main"
	f.Plan.Topics = []state.Topic{bad, f.topic("one", "a", "b")}
	_, err := f.Merge(ctx, "bad")
	refused(t, err, "must start with integration/")
	_, err = f.Merge(ctx, "none")
	refused(t, err, "no topic")

	f.merge("one")
	if err := state.EditControls(f.Dir, func(c *state.Controls) error { c.Holds["one"] = true; return nil }); err != nil {
		t.Fatal(err)
	}
	f.fresh()
	for name, do := range map[string]func() error{
		"merge": func() error { _, err := f.Merge(ctx, "one"); return err },
		"sync":  func() error { _, err := f.Sync(ctx, "one"); return err },
		"test":  func() error { _, _, err := f.Test(ctx, "one", false); return err },
		"land":  func() error { _, err := f.Land(ctx, "one", "t"); return err },
	} {
		if err := do(); err == nil || !strings.Contains(err.Error(), "on hold") {
			t.Errorf("%s on a held topic: %v", name, err)
		}
	}
	if err := state.EditControls(f.Dir, func(c *state.Controls) error { delete(c.Holds, "one"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := state.EditControls(f.Dir, func(c *state.Controls) error { c.Pins["b"] = "other"; return nil }); err != nil {
		t.Fatal(err)
	}
	_, err = f.fresh().Merge(ctx, "one")
	refused(t, err, "the user moved agent")
	if err := state.EditControls(f.Dir, func(c *state.Controls) error { clear(c.Pins); return nil }); err != nil {
		t.Fatal(err)
	}
	f.Plan.Topics[1].Members = []string{"b"}
	_, err = f.fresh().Merge(ctx, "one")
	refused(t, err, "left the topic")

	// The agent's own worktree is linked, but the last refresh still has T3's.
	f.Plan.Topics[1].Members = []string{"a", "b"}
	f.Plan.Worktrees["b"] = "/w/own"
	_, err = f.fresh().Merge(ctx, "one")
	refused(t, err, "not in the last refresh")
}

func TestTestOncePerCode(t *testing.T) {
	f := setup(t, "o/r", "a", "b")
	f.Plan.Topics = []state.Topic{f.topic("one", "a", "b")}
	f.commit("a", "good", "x")
	f.commit("b", "bad", "x")
	f.merge("one")

	line := `cp "` + filepath.Join(f.Dir, "runs.json") + `" "$FAKE/during"; cat "` + filepath.Join(f.Dir, "doing.json") + `" >> "$FAKE/during"; echo ran >> "$FAKE/ran"; ! test -e bad`
	res, cached := f.test("one", line)
	if res.OK || cached {
		t.Fatalf("%+v %v", res, cached)
	}
	if b, _ := os.ReadFile(filepath.Join(f.tmp, "during")); !strings.Contains(string(b), `"testing":"2`) || f.fresh().Runs["one"].Testing != nil {
		t.Errorf("the page cannot see that tests run, or sees it for ever: %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(f.tmp, "during")); !strings.Contains(string(b), `"command":"test","topic":"one","step":""`) {
		t.Errorf("no record of the running command: %s", b)
	}
	if _, cached = f.test("one", line); !cached {
		t.Error("ran twice on the same code")
	}
	if b, _ := os.ReadFile(filepath.Join(f.tmp, "ran")); string(b) != "ran\n" {
		t.Errorf("ran %q", b)
	}
	blame, err := f.fresh().Blame(ctx, "one", "! test -e bad")
	if err != nil || blame.Step != "Merge work from work/b into integration/one" {
		t.Errorf("%v %+v", err, blame)
	}
	// A test that came with the first member and broke with the second.
	if blame, err = f.Blame(ctx, "one", "test -e good && ! test -e bad"); err != nil || blame.Step != "Merge work from work/b into integration/one" {
		t.Errorf("%v %+v", err, blame)
	}
	if _, err := f.Blame(ctx, "one", "true"); err == nil {
		t.Error("blamed a step for a command that never fails")
	}
	if blame, err = f.Blame(ctx, "one", "false"); err != nil || blame.Commit != "" || !strings.Contains(blame.Step, "passes on no step") {
		t.Errorf("%v %+v", err, blame)
	}
	if out := f.git("repo", "worktree", "list"); strings.Contains(out, ".blame") {
		t.Errorf("left the scratch worktree: %s", out)
	}

	for line, want := range map[string]string{"touch new": "changed the worktree", "no-such-command": "could not start"} {
		if err := state.WriteJSON(filepath.Join(f.Dir, "settings.json"), state.Settings{Test: line}); err != nil {
			t.Fatal(err)
		}
		_, _, err := f.fresh().Test(ctx, "one", false)
		refused(t, err, want)
		if d, err := state.ReadDoing(f.Dir); err != nil || len(d) != 0 {
			t.Errorf("still running after an error: %v %v", d, err)
		}
		os.Remove(filepath.Join(f.Runs["one"].Path, "new"))
	}
}

func TestLand(t *testing.T) {
	f := setup(t, "DSestu/r", "a", "b")
	second := f.topic("two", "b")
	second.After = "one"
	f.Plan.Topics = []state.Topic{f.topic("one", "a"), second}
	f.commit("a", "base", "1\n2\n3\n4\nA\n")
	f.merge("one")
	f.commit("b", "base", "B\n2\n3\n4\n5\n")
	f.merge("two")

	_, err := f.fresh().Land(ctx, "one", "t")
	refused(t, err, "have not passed")
	f.test("one", "false")
	_, err = f.fresh().Land(ctx, "one", "t")
	refused(t, err, "have not passed")
	f.test("one", "true")

	f.Snap.Agents[0].Status = "running"
	_, err = f.fresh().Land(ctx, "one", "t")
	refused(t, err, "has not finished")
	f.Snap.Agents[0].Status = "idle"

	f.commit("a", "more", "x")
	_, err = f.fresh().Land(ctx, "one", "t")
	refused(t, err, "not merged")
	f.merge("one")
	_, err = f.fresh().Land(ctx, "one", "t")
	refused(t, err, "have not passed") // the pass was for older code
	f.test("one", "true")

	f.test("two", "true")
	_, err = f.fresh().Land(ctx, "two", "t")
	refused(t, err, "must land first")
	_, err = f.fresh().Land(ctx, "one", "")
	refused(t, err, "needs --title")

	f.write("checks", `[{"name":"ci","bucket":"fail"}]`)
	_, err = f.fresh().Land(ctx, "one", "Title")
	refused(t, err, `check "ci" failed`)
	if calls, _ := os.ReadFile(filepath.Join(f.tmp, "calls")); strings.Contains(string(calls), "pr merge") {
		t.Fatal("merged with a failed check")
	}
	f.write("checks", `[{"name":"ci","bucket":"pass"}]`)
	f.write("where", "sencrop/r") // a fork's upstream, for example
	_, err = f.fresh().Land(ctx, "one", "")
	refused(t, err, "not in a repo of DSestu")
	f.write("where", "DSestu/r")
	f.write("base", "release")
	res, err := f.fresh().Land(ctx, "one", "")
	if err != nil || res.State != "merged" || !slices.Contains(res.Remove, "work/a") {
		t.Fatalf("%v %+v", err, res)
	}
	steps, _ := os.ReadFile(filepath.Join(f.tmp, "steps"))
	if got := slices.Compact(strings.Fields(string(steps))); !strings.HasSuffix(strings.Join(got, " "), "push checks merge") {
		t.Errorf("steps %v", got)
	}
	if r := f.fresh().Runs["one"]; r.State != "merged" || r.Squash == "" || r.Tip == "" || r.Title == "" || r.LandedAt == nil {
		t.Errorf("%+v", r)
	}
	if got := f.git("remote", "show", "main:base"); got != "1\n2\n3\n4\nA" {
		t.Errorf("landed %q", got)
	}
	_, err = f.Merge(ctx, "one")
	refused(t, err, "already landed")

	// The topic built on it goes on without a false conflict from the squash.
	if m := f.merge("two"); m.Conflict != nil {
		t.Fatalf("%+v %+v", m, m.Conflict)
	}
	if b, _ := os.ReadFile(filepath.Join(f.Runs["two"].Path, "base")); string(b) != "B\n2\n3\n4\nA\n" {
		t.Errorf("combined %q", b)
	}
	f.test("two", "true")
}

func TestLandStopsAtThePRElsewhere(t *testing.T) {
	f := setup(t, "sencrop/r", "a")
	f.Plan.Topics = []state.Topic{f.topic("one", "a")}
	f.commit("a", "x", "x")
	f.merge("one")
	f.test("one", "true")
	res, err := f.fresh().Land(ctx, "one", "Title")
	if err != nil || res.State != "open" {
		t.Fatalf("%v %+v", err, res)
	}
	calls, _ := os.ReadFile(filepath.Join(f.tmp, "calls"))
	if strings.Contains(string(calls), "pr merge") || !strings.Contains(string(calls), "pr create -R sencrop/r --base main --head integration/one --title Title --body") {
		t.Errorf("calls:\n%s", calls)
	}
	// A colleague merged it, while the agent went on.
	f.write("a/more", "not in the PR")
	f.write("pr", "MERGED")
	f.write("oid", f.git("remote", "rev-parse", "main"))
	if res, err = f.fresh().Land(ctx, "one", ""); err != nil || res.State != "merged" || slices.Contains(res.Remove, "work/a") || !slices.Equal(res.Kept, []string{"a"}) {
		t.Errorf("offered unlanded work for removal: %v %+v", err, res)
	}
}

func TestPolicyNamesNoPath(t *testing.T) {
	text := Policy(state.Settings{Quick: "lint"})
	if strings.Contains(text, "/") || strings.Contains(text, "--repo") || !strings.Contains(text, "lint") {
		t.Errorf("policy:\n%s", text)
	}
}

// A topic that waits for another repo is merged and tested, but no PR of it is opened.
func TestLandLinked(t *testing.T) {
	f := setup(t, "DSestu/r", "a")
	t.Setenv("XDG_STATE_HOME", filepath.Join(f.tmp, "xdg"))
	far, err := state.Dir("o", "dags")
	if err != nil {
		t.Fatal(err)
	}
	one := f.topic("one", "a")
	one.After = "o/dags:table"
	f.Plan.Topics = []state.Topic{one}
	f.commit("a", "new", "x")
	f.merge("one")
	f.test("one", "true")
	land := func(want string) {
		t.Helper()
		_, err := f.fresh().Land(ctx, "one", "t")
		refused(t, err, want)
		if b, _ := os.ReadFile(filepath.Join(f.tmp, "calls")); strings.Contains(string(b), "create") {
			t.Fatal("opened a PR that somebody could merge")
		}
	}
	table := func(state_, pr string) {
		t.Helper()
		if err := state.EditRun(far, "table", func(r *state.Run) { r.State, r.PR = state_, pr }); err != nil {
			t.Fatal(err)
		}
	}
	land("is gone")
	table("open", "https://github.com/o/elsewhere/pull/1")
	land("is not a PR of o/dags")
	table("open", "https://github.com/o/dags/pull/1")
	land("can't tell") // the fake forge has no PR yet
	f.write("where", "o/dags")
	f.write("base", "main")
	f.write("pr", "OPEN")
	land("must land first")
	f.write("pr", "MERGED")
	for _, c := range []struct {
		base, target string
		want         bool
	}{{"main", "main", true}, {"main", "", true}, {"integration/other", "main", false}, {"integration/other", "", false}} {
		f.write("base", c.base)
		if merged, err := PRMerged(ctx, state.Linked{Repo: "o/dags", PR: "https://github.com/o/dags/pull/1", Target: c.target}); err != nil || merged != c.want {
			t.Errorf("%+v: %v %v", c, merged, err)
		}
	}
	// From here on it lands like any other. The fake forge only knows one PR, so start anew.
	table("merged", "")
	for _, name := range []string{"pr", "where", "base"} {
		os.Remove(filepath.Join(f.tmp, name))
	}
	if res, err := f.fresh().Land(ctx, "one", "t"); err != nil || res.State != "merged" {
		t.Errorf("%+v %v", res, err)
	}
}
