package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Bigger untracked files are build output or data, too slow to hash and never merged by hand.
const maxUntracked = 5 << 20

// Snapshots kept before the private object store is emptied.
const maxSnapshots = 200

// Overlap is how the work in two worktrees combines. Pairs that share nothing are not reported.
type Overlap struct {
	A        string   `json:"a"` // worktree paths, A < B
	B        string   `json:"b"`
	Conflict bool     `json:"conflict"` // false: both change these files, but they merge cleanly
	Files    []string `json:"files"`
}

type snapshot struct{ print, head, tree string }

type pair struct{ a, b string }

// Predictor compares worktrees, uncommitted work included. It copies each index and writes
// objects to its own store, so neither a worktree nor the repo changes.
type Predictor struct {
	root, dir string
	snaps     map[string]snapshot
	results   map[pair]Overlap // keyed by the two snapshots, so only changed pairs are redone
	taken     int
}

// NewPredictor uses dir as private storage and empties it.
func NewPredictor(root, dir string) (*Predictor, error) {
	p := &Predictor{root: root, dir: dir}
	return p, p.Reset()
}

// Reset empties the storage. It holds copies of uncommitted files.
func (p *Predictor) Reset() error {
	p.snaps, p.results, p.taken = map[string]snapshot{}, map[pair]Overlap{}, 0
	return errors.Join(os.RemoveAll(p.dir), os.MkdirAll(filepath.Join(p.dir, "objects"), 0o700))
}

// fingerprint changes whenever the content of w may have.
func fingerprint(w Worktree) string {
	var b strings.Builder
	b.WriteString(w.Head)
	for _, f := range w.Files {
		if !f.Uncommitted {
			continue
		}
		fmt.Fprintf(&b, "\x00%s\x00%s", f.Path, f.Status)
		if st, err := os.Lstat(filepath.Join(w.Path, f.Path)); err == nil {
			fmt.Fprintf(&b, "\x00%d %d %v", st.Size(), st.ModTime().UnixNano(), st.Mode())
		}
	}
	return b.String()
}

func (p *Predictor) env(ctx context.Context) ([]string, error) {
	out, err := run(ctx, p.root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	return []string{
		"GIT_OBJECT_DIRECTORY=" + filepath.Join(p.dir, "objects"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + filepath.Join(strings.TrimSpace(string(out)), "objects"),
	}, nil
}

// tree writes everything in w, committed or not, as one tree in the private store.
func (p *Predictor) tree(ctx context.Context, w Worktree, env []string) (string, error) {
	var untracked []string
	dirty := false
	for _, f := range w.Files {
		dirty = dirty || f.Uncommitted
		if f.Status == "?" {
			// Lstat: a link is stored as a link. Directories here are nested repos.
			if st, err := os.Lstat(filepath.Join(w.Path, f.Path)); err == nil && !st.IsDir() && st.Size() <= maxUntracked {
				untracked = append(untracked, f.Path)
			}
		}
	}
	if !dirty {
		out, err := run(ctx, w.Path, "rev-parse", w.Head+"^{tree}")
		return strings.TrimSpace(string(out)), err
	}
	out, err := run(ctx, w.Path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	index, err := os.CreateTemp(p.dir, "index-*")
	if err != nil {
		return "", err
	}
	index.Close()
	defer os.Remove(index.Name())
	defer os.Remove(index.Name() + ".lock") // left behind when git is killed
	env = append(slices.Clone(env), "GIT_INDEX_FILE="+index.Name())
	b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "index"))
	if errors.Is(err, fs.ErrNotExist) {
		os.Remove(index.Name()) // git refuses an empty index file
		_, err = runWith(ctx, w.Path, env, "", "read-tree", w.Head)
	} else if err == nil {
		err = os.WriteFile(index.Name(), b, 0o600)
	}
	if err != nil {
		return "", err
	}
	if _, err := runWith(ctx, w.Path, env, "", "add", "--update", "--", ":/"); err != nil {
		return "", err
	}
	if len(untracked) > 0 {
		if _, err := runWith(ctx, w.Path, env, strings.Join(untracked, "\x00"),
			"--literal-pathspecs", "add", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", err
		}
	}
	out, err = runWith(ctx, w.Path, env, "", "write-tree")
	return strings.TrimSpace(string(out)), err
}

// Predict reports the pairs of worktrees that touch the same work.
// A worktree that cannot be read is left out and named in the error.
func (p *Predictor) Predict(ctx context.Context, worktrees []Worktree) ([]Overlap, error) {
	if p.taken > maxSnapshots {
		if err := p.Reset(); err != nil {
			return nil, err
		}
	}
	env, err := p.env(ctx)
	if err != nil {
		return nil, err
	}
	var (
		mu    sync.Mutex
		errs  []error
		ready []Worktree
	)
	parallel(worktrees, func(w Worktree) {
		print := fingerprint(w)
		mu.Lock()
		old, ok := p.snaps[w.Path]
		mu.Unlock()
		var err error
		if !ok || old.print != print {
			old = snapshot{print: print, head: w.Head}
			old.tree, err = p.tree(ctx, w, env)
		}
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", w.Path, err))
			return
		}
		if p.snaps[w.Path] != old {
			p.snaps[w.Path] = old
			p.taken++
		}
		ready = append(ready, w)
	})
	slices.SortFunc(ready, func(a, b Worktree) int { return strings.Compare(a.Path, b.Path) })

	type job struct{ a, b Worktree }
	var jobs []job
	for i, a := range ready {
		for _, b := range ready[i+1:] {
			jobs = append(jobs, job{a, b})
		}
	}
	found := []Overlap{}
	kept := map[pair]Overlap{}
	parallel(jobs, func(j job) {
		sa, sb := p.snaps[j.a.Path], p.snaps[j.b.Path] // only read from here on
		key := pair{j.a.Path + "\x00" + sa.head + sa.tree, j.b.Path + "\x00" + sb.head + sb.tree}
		o, ok := p.results[key]
		var err error
		if !ok {
			o, err = p.compare(ctx, j.a, j.b, sa, sb, env)
		}
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			errs = append(errs, err)
			return
		}
		kept[key] = o
		if len(o.Files) > 0 {
			found = append(found, o)
		}
	})
	p.results = kept
	slices.SortFunc(found, func(x, y Overlap) int { return strings.Compare(x.A+"\x00"+x.B, y.A+"\x00"+y.B) })
	return found, errors.Join(errs...)
}

func (p *Predictor) compare(ctx context.Context, a, b Worktree, sa, sb snapshot, env []string) (Overlap, error) {
	o := Overlap{A: a.Path, B: b.Path, Files: []string{}}
	var exit *exec.ExitError
	base, err := run(ctx, p.root, "merge-base", sa.head, sb.head)
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return o, nil // unrelated histories
	}
	if err != nil {
		return o, err
	}
	out, err := runWith(ctx, p.root, env, "", "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z",
		"--merge-base="+strings.TrimSpace(string(base)), sa.tree, sb.tree)
	// Exit code 1 means conflicts; anything above is a failure.
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		o.Conflict = true
		if parts := strings.Split(string(out), "\x00"); len(parts) > 1 {
			o.Files = slices.Compact(slices.DeleteFunc(parts[1:], func(s string) bool { return s == "" }))
		}
		return o, nil
	}
	if err != nil {
		return o, err
	}
	// The same change made on both sides is not worth a warning.
	if sa.tree == sb.tree {
		return o, nil
	}
	theirs := map[string]bool{}
	for _, f := range b.Files {
		theirs[f.Path] = true
	}
	for _, f := range a.Files {
		if theirs[f.Path] {
			o.Files = append(o.Files, f.Path)
		}
	}
	return o, nil
}

func parallel[T any](items []T, f func(T)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, item := range items {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			f(item)
		})
	}
	wg.Wait()
}
