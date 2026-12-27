// Package git reads worktrees. Every command is read-only.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// /mnt/y is a slow filesystem, hence the generous limit.
const timeout = 30 * time.Second

// File is one changed file of a worktree. Status is A, M, D, R, T, C, U or ? (untracked).
type File struct {
	Path        string `json:"path"`
	Status      string `json:"status"`
	Uncommitted bool   `json:"uncommitted"`
}

// Worktree is one checkout of the repo.
type Worktree struct {
	Path      string    `json:"path"`
	Head      string    `json:"-"`
	Branch    string    `json:"branch"`
	Detached  bool      `json:"detached"`
	Ahead     int       `json:"ahead"`
	Behind    int       `json:"behind"`
	Files     []File    `json:"files"`
	Error     string    `json:"error"`
	ScannedAt time.Time `json:"scannedAt"`
}

func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runWith(ctx, dir, nil, "", args...)
}

// runWith adds env and stdin. Output is returned with an error too: merge-tree needs both.
func runWith(ctx context.Context, dir string, env []string, stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	// fsmonitor is a configurable command, and it can write to the index.
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, strings.NewReader(stdin), &stdout, &stderr
	cmd.WaitDelay = time.Second
	// Inherited from a hook, these would point every call at another repo.
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return k == "GIT_DIR" || k == "GIT_WORK_TREE" || k == "GIT_INDEX_FILE" || k == "GIT_COMMON_DIR" ||
			k == "GIT_OBJECT_DIRECTORY" || k == "GIT_ALTERNATE_OBJECT_DIRECTORIES"
	}), env...)
	if err := cmd.Run(); err != nil {
		if msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); msg != "" {
			err = errors.New(msg)
		}
		return stdout.Bytes(), fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.Bytes(), nil
}

// List returns the repo's worktrees, the main checkout first, without scanning them.
func List(ctx context.Context, dir string) ([]Worktree, error) {
	out, err := run(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	return parseWorktrees(string(out)), nil
}

func parseWorktrees(out string) []Worktree {
	var all []Worktree
	var w Worktree
	for _, line := range strings.Split(out, "\x00") {
		key, val, _ := strings.Cut(line, " ")
		switch key {
		case "worktree":
			w = Worktree{Path: val, Files: []File{}}
		case "HEAD":
			w.Head = val
		case "branch":
			w.Branch = strings.TrimPrefix(val, "refs/heads/")
		case "detached":
			w.Detached = true
		case "bare":
			w.Path = ""
		case "prunable":
			w.Error = "worktree is missing: " + val
		case "":
			if w.Path != "" {
				all = append(all, w)
			}
			w = Worktree{}
		}
	}
	return all
}

// DefaultRef returns the ref to compare worktrees against, or "" if none exists.
func DefaultRef(ctx context.Context, dir string) string {
	var refs []string
	if out, err := run(ctx, dir, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		refs = append(refs, strings.TrimSpace(string(out)))
	}
	refs = append(refs, "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/main", "refs/heads/master")
	for _, ref := range refs {
		if _, err := run(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}

// BranchName is the display name of a ref from DefaultRef.
func BranchName(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/origin/")
}

// Ancestor reports whether commit a is contained in b.
func Ancestor(ctx context.Context, dir, a, b string) (bool, error) {
	_, err := run(ctx, dir, "merge-base", "--is-ancestor", a, b)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// Tip returns the commit of a local branch, or "" when there is none.
func Tip(ctx context.Context, dir, branch string) string {
	out, err := run(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Scan fills in ahead, behind and changed files. A failure lands in Error.
func Scan(ctx context.Context, w Worktree, defaultRef string) Worktree {
	w.Files = []File{}
	if w.Error != "" {
		return w
	}
	if err := scan(ctx, &w, defaultRef); err != nil {
		w.Error = err.Error()
	}
	return w
}

func scan(ctx context.Context, w *Worktree, ref string) error {
	// An unborn branch has no HEAD commit: only uncommitted files exist.
	_, headErr := run(ctx, w.Path, "rev-parse", "--verify", "--quiet", "HEAD")
	files := map[string]File{}
	if ref != "" && headErr == nil {
		out, err := run(ctx, w.Path, "rev-list", "--left-right", "--count", ref+"...HEAD")
		if err != nil {
			return err
		}
		if f := strings.Fields(string(out)); len(f) == 2 {
			w.Behind, _ = strconv.Atoi(f[0])
			w.Ahead, _ = strconv.Atoi(f[1])
		}
		// Three dots: changes since the merge base.
		out, err = run(ctx, w.Path, "diff", "--name-status", "-z", "-M", "--no-ext-diff", ref+"...HEAD", "--")
		if err != nil {
			return err
		}
		parseDiff(string(out), files)
	}
	out, err := run(ctx, w.Path, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return err
	}
	parseStatus(string(out), files)
	for _, f := range files {
		w.Files = append(w.Files, f)
	}
	slices.SortFunc(w.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return nil
}

// parseDiff reads `diff --name-status -z`: status, path, and a second path for renames.
func parseDiff(out string, files map[string]File) {
	f := strings.Split(out, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		if f[i] == "" {
			break
		}
		status := f[i][:1]
		if (status == "R" || status == "C") && i+2 < len(f) {
			i++
		}
		files[f[i+1]] = File{Path: f[i+1], Status: status}
	}
}

// parseStatus reads `status --porcelain=v1 -z` over the committed changes.
func parseStatus(out string, files map[string]File) {
	f := strings.Split(out, "\x00")
	for i := 0; i < len(f); i++ {
		if len(f[i]) < 4 {
			continue
		}
		x, y, path := f[i][0], f[i][1], f[i][3:]
		var s string
		switch {
		case x == '?':
			s = "?"
		case x == 'U' || y == 'U' || (x == y && (x == 'A' || x == 'D')):
			s = "U"
		case y == 'D' || x == 'D':
			s = "D"
		case x == 'R' || y == 'R':
			s = "R"
		case x == 'C' || y == 'C':
			s = "C"
		case x == 'A' || y == 'A':
			s = "A"
		case y != ' ':
			s = string(y)
		default:
			s = string(x)
		}
		// A new file stays new when edited or renamed again.
		added := files[path].Status == "A"
		if (x == 'R' || y == 'R' || x == 'C' || y == 'C') && i+1 < len(f) {
			i++
			if x == 'R' || y == 'R' {
				added = added || files[f[i]].Status == "A"
				delete(files, f[i])
			}
		}
		if added && (s == "M" || s == "R") {
			s = "A"
		}
		files[path] = File{Path: path, Status: s, Uncommitted: true}
	}
}

// Repo returns owner and name from the origin URL, else "local" and the directory name.
func Repo(ctx context.Context, root string) (owner, name string) {
	if out, err := run(ctx, root, "remote", "get-url", "origin"); err == nil {
		if o, n, ok := parseRemote(strings.TrimSpace(string(out))); ok {
			return o, n
		}
	}
	return "local", filepath.Base(root)
}

func parseRemote(s string) (owner, name string, ok bool) {
	var path string
	if u, err := url.Parse(s); err == nil && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "ssh" || u.Scheme == "git") {
		path = u.Path
	} else if host, p, found := strings.Cut(s, ":"); found && !strings.Contains(host, "/") && !strings.HasPrefix(p, "//") {
		path = p // scp form: git@host:owner/repo
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if len(parts) < 2 {
		return "", "", false
	}
	owner, name = parts[len(parts)-2], parts[len(parts)-1]
	// Both end up in a directory name.
	for _, p := range []string{owner, name} {
		if p == "" || p == "." || p == ".." {
			return "", "", false
		}
	}
	return owner, name, true
}
