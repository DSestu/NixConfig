package state

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// RunInfo is what a running watcher says about itself, in run.json.
type RunInfo struct {
	PID       int       `json:"pid"`
	Repo      string    `json:"repo"` // owner/name
	Root      string    `json:"root"`
	URL       string    `json:"url"` // of the shared page
	Thread    string    `json:"thread"`
	Share     bool      `json:"tailscale"` // wants the page on the tailnet
	StartedAt time.Time `json:"startedAt"`
}

// Peer is a repo with a watcher that runs, or that crashed not long ago.
type Peer struct {
	Dir   string
	Run   RunInfo
	Alive bool
}

const (
	forget    = 12 * time.Hour   // after this, a crashed watcher is not news any more
	viewedFor = 15 * time.Second // the page renews its mark more often than that
)

// ReadRun returns what the watcher of dir says about itself.
func ReadRun(dir string) (RunInfo, error) {
	var info RunInfo
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(b, &info)
}

// Locked reports whether a watcher holds the lock of dir. The kernel drops it on any exit.
func Locked(dir string) (bool, error) {
	f, err := os.Open(filepath.Join(dir, "lock"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	// Shared, so that two probes never see each other as a watcher.
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

// Peers lists the watched repos by name. A watcher removes run.json when it stops, so a file
// without a lock is a crash.
func Peers() ([]Peer, error) {
	base, err := Base()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(base, "*", "run.json"))
	if err != nil {
		return nil, err
	}
	var out []Peer
	for _, f := range files {
		p := Peer{Dir: filepath.Dir(f)}
		if p.Run, err = ReadRun(p.Dir); err != nil || p.Run.Repo == "" {
			continue // it stopped just now, or is of a version without a shared page
		}
		if p.Alive, err = Locked(p.Dir); err != nil {
			return nil, err
		}
		if !p.Alive {
			if st, err := os.Stat(filepath.Join(p.Dir, "state.json")); err != nil || time.Since(st.ModTime()) > forget {
				continue
			}
		}
		out = append(out, p)
	}
	name := func(p Peer) string { return strings.ToLower(p.Run.Repo[strings.LastIndex(p.Run.Repo, "/")+1:]) }
	slices.SortFunc(out, func(a, b Peer) int { return cmp.Or(cmp.Compare(name(a), name(b)), cmp.Compare(a.Run.Repo, b.Run.Repo)) })
	return out, nil
}

// ReadSnapshot returns the last snapshot stored in dir. Arrays and maps are never nil.
func ReadSnapshot(dir string) (Snapshot, error) {
	s := NewSnapshot("", "", "")
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return s, errors.New("no state yet: run integrator start, or try again in a few seconds")
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

// MarkViewed tells all watchers that somebody looks at the page.
func MarkViewed() error {
	base, err := Base()
	if err != nil {
		return err
	}
	path, now := filepath.Join(base, "viewed"), time.Now()
	if err := os.Chtimes(path, now, now); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, nil, 0o600)
}

// Viewed reports whether somebody looks at the page.
func Viewed() bool {
	base, err := Base()
	if err != nil {
		return false
	}
	st, err := os.Stat(filepath.Join(base, "viewed"))
	return err == nil && time.Since(st.ModTime()) < viewedFor
}
