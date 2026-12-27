package state

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Controls is what the user decided on the page. The agent obeys it and cannot change it,
// except for marking requests as done.
type Controls struct {
	Holds         map[string]bool   `json:"holds"`         // topics nothing may happen to
	ApproveSplits map[string]bool   `json:"approveSplits"` // topics that need a yes before a split
	Pins          map[string]string `json:"pins"`          // agent id to topic id, "" for a topic of its own
	Requests      []Request         `json:"requests"`      // what the agent still has to act on
}

// Request is one click on the page.
type Request struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"` // pause, resume, move, decide, hold, release, approve_splits
	Agent    string    `json:"agent,omitempty"`
	Topic    string    `json:"topic,omitempty"`
	Decision string    `json:"decision,omitempty"`
	Option   string    `json:"option,omitempty"`
	On       bool      `json:"on,omitempty"`
	At       time.Time `json:"at"`
}

// Run is what happened to a topic's integration branch. Commands write it, not the agent.
type Run struct {
	Branch   string    `json:"branch"`
	Path     string    `json:"path"`
	Base     string    `json:"base"` // commit the branch started from
	Conflict *Conflict `json:"conflict"`
	Test     *Test     `json:"test"` // latest full run
	// Testing is when the full run in progress started.
	Testing  *time.Time `json:"testing"`
	PR       string     `json:"pr"`
	State    string     `json:"state"` // "", "open" or "merged"
	Title    string     `json:"title"` // the topic's title when it landed: it may leave the plan
	LandedAt *time.Time `json:"landedAt"`
	Tip      string     `json:"tip"`    // last commit of the branch when it landed
	Into     string     `json:"into"`   // the branch it was merged into, when that is not its target
	Squash   string     `json:"squash"` // the commit it became on the target
	Took     []string   `json:"took"`   // members whose work went into the branch
	// Sync holds when each member was last asked to take in the branch.
	Sync map[string]time.Time `json:"sync"`
}

// Conflict is a merge that waits for a resolution in Run.Path.
type Conflict struct {
	With  string   `json:"with"` // agent id, topic id or target branch
	Files []string `json:"files"`
}

// Test is one full test run on an exact tree.
type Test struct {
	Tree    string    `json:"tree"`
	Command string    `json:"command"`
	OK      bool      `json:"ok"`
	Seconds int       `json:"seconds"`
	Log     string    `json:"log"`
	At      time.Time `json:"at"`
}

// Settings are confirmed once per repo by the user.
type Settings struct {
	Test  string `json:"test"`  // full suite, run in the integration worktree
	Quick string `json:"quick"` // what worker agents may run themselves, in words
	// Told holds the agents that got the policy since this start.
	Told []string `json:"told"`
}

// Lock takes an exclusive lock on path until the returned function is called.
func Lock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// LockWait is Lock for long waits: it gives up when ctx ends.
func LockWait(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// ReadJSON fills v from path, and leaves it alone when there is no such file.
func ReadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func edit[T any](dir, name string, read func(string) (T, error), change func(*T) error) error {
	unlock, err := Lock(filepath.Join(dir, name+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	v, err := read(dir)
	if err != nil {
		return err
	}
	if err := change(&v); err != nil {
		return err
	}
	return WriteJSON(filepath.Join(dir, name), v)
}

// ReadControls returns the stored controls; maps and lists are never nil.
func ReadControls(dir string) (Controls, error) {
	c := Controls{}
	err := ReadJSON(filepath.Join(dir, "controls.json"), &c)
	if c.Holds == nil {
		c.Holds = map[string]bool{}
	}
	if c.ApproveSplits == nil {
		c.ApproveSplits = map[string]bool{}
	}
	if c.Pins == nil {
		c.Pins = map[string]string{}
	}
	if c.Requests == nil {
		c.Requests = []Request{}
	}
	return c, err
}

// EditControls changes the controls under a lock.
func EditControls(dir string, change func(*Controls) error) error {
	return edit(dir, "controls.json", ReadControls, change)
}

// ReadRuns returns the runs by topic id.
func ReadRuns(dir string) (map[string]Run, error) {
	runs := map[string]Run{}
	err := ReadJSON(filepath.Join(dir, "runs.json"), &runs)
	return runs, err
}

// EditRun changes one topic's run under a lock.
func EditRun(dir, topic string, change func(*Run)) error {
	return edit(dir, "runs.json", ReadRuns, func(runs *map[string]Run) error {
		r := (*runs)[topic]
		if r.Sync == nil {
			r.Sync = map[string]time.Time{}
		}
		change(&r)
		(*runs)[topic] = r
		return nil
	})
}

// Doing is a command that is running now.
type Doing struct {
	Command string    `json:"command"` // merge, sync, test, blame or land
	Topic   string    `json:"topic"`
	Step    string    `json:"step"` // "queue" while it waits for its turn; for land push, checks or merge
	At      time.Time `json:"at"`
}

// ReadDoing returns the running commands by process id, without those of processes that are gone.
func ReadDoing(dir string) (map[int]Doing, error) {
	m := map[int]Doing{}
	err := ReadJSON(filepath.Join(dir, "doing.json"), &m)
	for pid := range m {
		// shortcut: a killed command stays while another process has its id, store the start time if that happens.
		if syscall.Kill(pid, 0) != nil {
			delete(m, pid)
		}
	}
	return m, err
}

// EditDoing changes the running commands under a lock.
func EditDoing(dir string, change func(map[int]Doing)) error {
	return edit(dir, "doing.json", ReadDoing, func(m *map[int]Doing) error { change(*m); return nil })
}

// EditSettings changes the settings under a lock.
func EditSettings(dir string, change func(*Settings) error) error {
	return edit(dir, "settings.json", ReadSettings, change)
}

// ReadSettings returns the repo's settings, empty when never confirmed.
func ReadSettings(dir string) (Settings, error) {
	var s Settings
	err := ReadJSON(filepath.Join(dir, "settings.json"), &s)
	return s, err
}
