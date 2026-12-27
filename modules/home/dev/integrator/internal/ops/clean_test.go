package ops

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

func TestClean(t *testing.T) {
	f := setup(t, "DSestu/r", "landed", "open", "dirty", "env", "server", "unlanded", "more", "guest", "empty", "question")
	f.write("repo/.git/info/exclude", ".env\ncache/\n")
	members := []string{"landed", "open", "dirty", "env", "server", "more", "guest"}
	f.Plan.Topics = []state.Topic{f.topic("one", members...)}
	for _, a := range append(members, "unlanded") {
		f.commit(a, a, a)
	}
	f.merge("one")
	f.test("one", "true")
	if _, err := f.fresh().Land(ctx, "one", "Title"); err != nil {
		t.Fatal(err)
	}
	f.commit("more", "later", "x")                // went on after the landing
	f.git("repo", "branch", "backup/old", "main") // not the integrator's, though it is in main
	if f.git("repo", "ls-remote", "origin", "refs/heads/integration/one") == "" {
		t.Fatal("nothing to clean on the remote")
	}
	f.write("dirty/new", "x")
	f.write("env/.env", "SECRET=1")
	f.write("landed/.env", "same")
	f.write("repo/.env", "same")
	f.write("landed/cache/x", "x")
	server := exec.Command("sleep", "60")
	server.Dir = filepath.Join(f.tmp, "server")
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Process.Kill(); _ = server.Wait() }()

	_, err := f.fresh().Clean(ctx)
	refused(t, err, "not answering")
	now := time.Now()
	f.Snap.T3SeenAt = &now
	kept := f.Snap.Agents[:0]
	for _, a := range f.Snap.Agents {
		a.Settled = a.ID != "open"
		if a.ID == "guest" { // at home in another repo, which T3 did not list
			f.Plan.Guests, f.Plan.Worktrees = map[string]string{"guest": "/elsewhere"}, map[string]string{"guest": a.Worktree.Path}
		} else if a.ID != "empty" { // a worktree no thread claims, without any work yet
			kept = append(kept, a)
		}
	}
	f.Snap.Agents = kept
	res, err := f.fresh().Clean(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range res.Removed {
		names = append(names, filepath.Base(p))
		if _, err := os.Stat(p); err == nil {
			t.Error("still there: " + p)
		}
	}
	if got := strings.Join(names, " "); got != "landed question one" && got != "one landed question" {
		t.Errorf("removed %q", got)
	}
	why := map[string]string{"open": "not settled", "dirty": "not committed", "env": ".env differs", "server": "still runs", "guest": "another repo"}
	for _, k := range res.Kept {
		name := filepath.Base(k.Path)
		if want := why[name]; want == "" || !strings.Contains(k.Why, want) {
			t.Errorf("kept %+v", k)
		}
		delete(why, name)
	}
	if len(why) != 0 {
		t.Errorf("not reported: %v", why)
	}
	for _, a := range []string{"unlanded", "more", "empty", "dirty", "env"} {
		if _, err := os.Stat(filepath.Join(f.tmp, a)); err != nil {
			t.Error(err)
		}
	}
	branches := f.git("repo", "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if got, want := strings.Fields(branches), "backup/old main work/dirty work/empty work/env work/guest work/more work/open work/server work/unlanded"; strings.Join(got, " ") != want {
		t.Errorf("branches left:\n got %v\nwant %s", got, want)
	}
	if out := f.git("repo", "ls-remote", "--heads", "origin"); strings.Contains(out, "integration") || !strings.Contains(out, "main") {
		t.Errorf("remote: %s", out)
	}
	// A worktree that is gone already leaves its branch behind.
	f.git("repo", "worktree", "remove", "--force", filepath.Join(f.tmp, "env"))
	if res, err = f.fresh().Clean(ctx); err != nil || strings.Join(res.Branches, " ") != "work/env" {
		t.Errorf("%v %+v", err, res)
	}
}
