package git

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

func sh(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newRepo(t *testing.T) string {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.test",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.test",
	} {
		t.Setenv(k, v)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "main repo")
	os.Mkdir(root, 0o700)
	sh(t, root, "init", "-q", "-b", "main")
	sh(t, root, "config", "commit.gpgsign", "false")
	for _, f := range []string{"keep", "gone", "old name", "staged-gone", "moved"} {
		write(t, root, f, "content of "+f+"\nmore\nlines\n")
	}
	sh(t, root, "add", ".")
	sh(t, root, "commit", "-qm", "init")
	return root
}

func TestScan(t *testing.T) {
	root := newRepo(t)
	wt := filepath.Join(filepath.Dir(root), "work tree with spaces")
	det := filepath.Join(filepath.Dir(root), "detached")
	sh(t, root, "worktree", "add", "-q", "-b", "feature", wt)
	sh(t, root, "worktree", "add", "-q", "--detach", det)

	write(t, root, "on-main", "x")
	sh(t, root, "add", "on-main")
	sh(t, root, "commit", "-qm", "main moves on")

	write(t, wt, "committed", "x")
	sh(t, wt, "mv", "moved", "moved-committed")
	sh(t, wt, "add", ".")
	sh(t, wt, "commit", "-qm", "work")
	write(t, wt, "committed", "edited again")
	write(t, wt, "keep", "modified")
	write(t, wt, "untracked file", "new")
	write(t, wt, "staged", "new")
	sh(t, wt, "add", "staged")
	sh(t, wt, "mv", "old name", "new name")
	sh(t, wt, "rm", "-q", "staged-gone")
	os.Remove(filepath.Join(wt, "gone"))

	list, err := List(ctx, wt)
	if err != nil || len(list) != 3 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list[0].Path != root {
		t.Errorf("first is %q, want the main checkout", list[0].Path)
	}
	ref := DefaultRef(ctx, root)
	if ref != "refs/heads/main" {
		t.Fatalf("default ref %q", ref)
	}

	// Stale stat data is what would make git rewrite the index.
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(wt, "moved-committed"), later, later)
	index := filepath.Join(root, ".git", "worktrees", "work tree with spaces", "index")
	read := func() ([]byte, time.Time) {
		b, err := os.ReadFile(index)
		if err != nil {
			// git sanitises the directory name of a path with spaces.
			m, _ := filepath.Glob(filepath.Join(root, ".git", "worktrees", "work*", "index"))
			if len(m) != 1 {
				t.Fatal(err)
			}
			index = m[0]
			b, err = os.ReadFile(index)
		}
		st, err := os.Stat(index)
		if err != nil {
			t.Fatal(err)
		}
		return b, st.ModTime()
	}
	before, beforeTime := read()

	byPath := map[string]Worktree{}
	for _, w := range list {
		byPath[w.Path] = Scan(ctx, w, ref)
	}

	after, afterTime := read()
	if !bytes.Equal(before, after) || !beforeTime.Equal(afterTime) {
		t.Error("scan changed the index")
	}

	got := byPath[wt]
	if got.Error != "" || got.Branch != "feature" || got.Ahead != 1 || got.Behind != 1 {
		t.Errorf("%+v", got)
	}
	want := []File{
		{"committed", "A", true},
		{"gone", "D", true},
		{"keep", "M", true},
		{"moved-committed", "R", false},
		{"new name", "R", true},
		{"staged", "A", true},
		{"staged-gone", "D", true},
		{"untracked file", "?", true},
	}
	if !slices.Equal(got.Files, want) {
		t.Errorf("files:\n got %v\nwant %v", got.Files, want)
	}
	if d := byPath[det]; !d.Detached || d.Branch != "" || d.Error != "" || d.Files == nil {
		t.Errorf("detached: %+v", d)
	}
}

func TestMissingWorktree(t *testing.T) {
	root := newRepo(t)
	wt := filepath.Join(filepath.Dir(root), "doomed")
	sh(t, root, "worktree", "add", "-q", "-b", "doomed", wt)
	os.RemoveAll(wt)
	list, err := List(ctx, root)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if w := Scan(ctx, list[1], "refs/heads/main"); w.Error == "" {
		t.Error("no error for a missing worktree")
	}
}

func TestDefaultRefPrefersOriginHead(t *testing.T) {
	root := newRepo(t)
	sh(t, root, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	sh(t, root, "update-ref", "refs/remotes/origin/main", "HEAD")
	if got := DefaultRef(ctx, root); got != "refs/remotes/origin/main" {
		t.Errorf("without origin/HEAD: %q", got)
	}
	sh(t, root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := DefaultRef(ctx, root); BranchName(got) != "trunk" {
		t.Errorf("with origin/HEAD: %q", got)
	}
}

func TestRepo(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/o/r.git":      "o/r",
		"https://github.com/o/r":          "o/r",
		"git@github.com:o/r.git":          "o/r",
		"ssh://git@github.com:22/o/r.git": "o/r",
		"/srv/git/r.git":                  "",
		"git@github.com:../..":            "",
	} {
		o, n, ok := parseRemote(in)
		if got := strings.Trim(o+"/"+n, "/"); got != want || ok != (want != "") {
			t.Errorf("%s: %q %v", in, got, ok)
		}
	}
	root := newRepo(t)
	if o, n := Repo(ctx, root); o != "local" || n != "main repo" {
		t.Errorf("fallback: %s/%s", o, n)
	}
}
