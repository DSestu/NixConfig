package git

import (
	"crypto/sha256"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// disk hashes every file under the given directories, with times.
func disk(t *testing.T, dirs ...string) string {
	t.Helper()
	h := sha256.New()
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			st, err := d.Info()
			if err != nil {
				return err
			}
			b, err := os.ReadFile(p)
			h.Write([]byte(p))
			// Git touches the date of an object it finds it already has. Nothing else may move.
			if !strings.Contains(p, "/.git/objects/") {
				h.Write([]byte(st.ModTime().String()))
			}
			h.Write(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return string(h.Sum(nil))
}

func scanAll(t *testing.T, root string) []Worktree {
	t.Helper()
	list, err := List(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	for i := range list {
		if list[i] = Scan(ctx, list[i], "refs/heads/main"); list[i].Error != "" {
			t.Fatal(list[i].Error)
		}
	}
	return list
}

func TestPredict(t *testing.T) {
	root := newRepo(t)
	dir := filepath.Dir(root)
	paths := map[string]string{}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		paths[name] = filepath.Join(dir, name+" tree")
		sh(t, root, "worktree", "add", "-q", "-b", name, paths[name])
	}
	long := strings.Repeat("line\n", 20)
	write(t, root, "shared", long)
	sh(t, root, "add", ".")
	sh(t, root, "commit", "-qm", "shared")
	for _, p := range paths {
		sh(t, p, "merge", "-q", "main")
	}
	// a and b: the same line, one side committed and the other not.
	write(t, paths["a"], "keep", "from a\n")
	sh(t, paths["a"], "commit", "-qam", "a")
	write(t, paths["b"], "keep", "from b\n")
	// a and c: the same new file, untracked in c, with a name git could take for a pattern.
	write(t, paths["a"], "new*", "a\n")
	write(t, paths["c"], "new*", "c\n")
	// b and d: one file, far apart.
	write(t, paths["b"], "shared", "top\n"+long)
	write(t, paths["d"], "shared", long+"end\n")
	// e: a file that is too big to look at.
	write(t, paths["e"], "new*", strings.Repeat("x", maxUntracked+1))

	list := scanAll(t, root)
	all := []string{root}
	for _, p := range paths {
		all = append(all, p)
	}
	before := disk(t, all...)
	p, err := NewPredictor(root, filepath.Join(t.TempDir(), "predict"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Predict(ctx, list)
	if err != nil {
		t.Fatal(err)
	}
	if disk(t, all...) != before {
		t.Error("prediction changed a worktree or the repo")
	}
	var lines []string
	for _, o := range got {
		kind := " close "
		if o.Conflict {
			kind = " conflict "
		}
		lines = append(lines, filepath.Base(o.A)[:1]+filepath.Base(o.B)[:1]+kind+strings.Join(o.Files, ","))
	}
	want := []string{"ab conflict keep", "ac conflict new*", "ae close new*", "bd close shared", "ce close new*"}
	if !slices.Equal(lines, want) {
		t.Errorf("got  %q\nwant %q", lines, want)
	}

	// Nothing changed: nothing is snapshotted again.
	taken := p.taken
	if _, err := p.Predict(ctx, list); err != nil || p.taken != taken {
		t.Errorf("snapshots %d, then %d: %v", taken, p.taken, err)
	}
	// An edit to a file already known as changed counts at once, without a new scan.
	write(t, paths["b"], "keep", "from a\n")
	got, err = p.Predict(ctx, list)
	if err != nil || len(got) == 0 || got[0].Conflict && filepath.Base(got[0].B) == "b tree" {
		t.Errorf("after the fix: %+v, %v", got, err)
	}
	// A broken worktree is reported and does not hide the others.
	broken := append(slices.Clone(list), Worktree{Path: filepath.Join(dir, "none"), Head: "0000", Files: []File{{Path: "x", Uncommitted: true}}})
	if got, err := p.Predict(ctx, broken); err == nil || len(got) == 0 {
		t.Errorf("broken worktree: %v, %v", got, err)
	}
	if err := p.Reset(); err != nil {
		t.Fatal(err)
	}
	if n, _ := filepath.Glob(filepath.Join(p.dir, "*", "*")); len(n) != 0 {
		t.Errorf("copies left behind: %v", n)
	}
}
