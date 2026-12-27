package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/state"
	"github.com/DSestu/NixConfig/integrator/internal/t3"
)

var ctx = context.Background()

type fake struct {
	text             string // the last message of every thread
	mu               sync.Mutex
	now              time.Time
	rows             []map[string]any
	down             error
	shows, scans     map[string]int
	running, maxSeen int
	overlaps         []git.Overlap
	sent             []string
	candidates       []git.Worktree
	inside           string // the one commit the integration branch contains
}

func newFake(n int) *fake {
	f := &fake{now: time.Unix(1000, 0), shows: map[string]int{}, scans: map[string]int{}}
	for i := range n {
		f.rows = append(f.rows, map[string]any{"threadId": fmt.Sprint(i), "status": "running", "updatedAt": "1"})
	}
	return f
}

func (f *fake) run(_ context.Context, _, _ string, args ...string) ([]byte, error) {
	f.mu.Lock()
	if f.down != nil {
		defer f.mu.Unlock()
		return nil, f.down
	}
	if args[1] == "send" {
		defer f.mu.Unlock()
		f.sent = append(f.sent, args[2]+": "+args[3])
		return []byte("{}"), nil
	}
	if args[1] == "list" {
		defer f.mu.Unlock()
		return json.Marshal(f.rows)
	}
	f.shows[args[2]]++
	f.running++
	f.maxSeen = max(f.maxSeen, f.running)
	f.mu.Unlock()
	time.Sleep(5 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running--
	text := f.text
	if text == "" {
		text = "working"
	}
	return fmt.Appendf(nil, `{"thread":{"worktreePath":"/w/a"},"messages":[{"role":"assistant","text":%q},{"role":"user","text":"go"}]}`, text), nil
}

func (f *fake) watcher(t *testing.T, dir string) *Watcher {
	w, err := New(Config{
		Repo: "o/r", Root: "/r", StateDir: dir, DefaultRef: "refs/heads/main",
		T3:       t3.Client{Run: f.run},
		Now:      func() time.Time { return f.now },
		Tip:      func(context.Context, string) string { return "tip" },
		Ancestor: func(_ context.Context, a, b string) (bool, error) { return a == f.inside && b == "tip", nil },
		Predict: func(_ context.Context, w []git.Worktree) ([]git.Overlap, error) {
			f.candidates = w
			return f.overlaps, nil
		},
		Worktrees: func(context.Context) ([]git.Worktree, error) {
			return []git.Worktree{{Path: "/r"}, {Path: "/w/a"}, {Path: "/w/bad"}}, nil
		},
		Scan: func(_ context.Context, wt git.Worktree) git.Worktree {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.scans[wt.Path]++
			wt.Files = []git.File{{Path: fmt.Sprint(f.scans[wt.Path])}}
			if wt.Path == "/w/bad" {
				wt.Error = "broken"
			}
			return wt
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (f *fake) tick(w *Watcher) { f.now = f.now.Add(Interval); w.Tick(ctx) }

func TestLimits(t *testing.T) {
	f := newFake(10)
	f.rows = append(f.rows, map[string]any{"threadId": "done", "settled": true})
	w := f.watcher(t, t.TempDir())
	_, leave := w.Subscribe()
	f.tick(w)
	if len(f.shows) != 10 || f.shows["0"] != 1 || f.maxSeen > 4 || f.maxSeen < 2 {
		t.Errorf("shows %v, parallel %d", f.shows, f.maxSeen)
	}
	// /w/bad has no known thread, so the settled one is looked up, once.
	f.rows[0]["updatedAt"] = "2"
	f.tick(w)
	f.tick(w)
	if f.shows["done"] != 1 || f.shows["0"] != 1 {
		t.Errorf("settled lookup, or a busy thread reread too soon: %v", f.shows)
	}
	// A status change is read at once.
	f.rows[1]["status"] = "waiting"
	f.tick(w)
	if f.shows["1"] != 2 || f.shows["0"] != 1 {
		t.Errorf("after a status change: %v", f.shows)
	}
	if f.scans["/w/a"] != 1 {
		t.Errorf("scanned again within 30s: %v", f.scans)
	}
	f.tick(w)
	if f.scans["/w/a"] != 2 {
		t.Errorf("after 30s: %v", f.scans)
	}
	// After a minute a busy thread is read again, but only for a viewer.
	leave()
	f.now = f.now.Add(detailEvery)
	f.tick(w)
	if f.shows["0"] != 1 {
		t.Errorf("read with nobody looking: %v", f.shows)
	}
	_, leave = w.Subscribe()
	defer leave()
	f.tick(w)
	if f.shows["0"] != 2 {
		t.Errorf("not read for a viewer: %v", f.shows)
	}
	s := w.Current()
	if s.Agents[0].Activity != "working" || len(s.History) != 0 {
		t.Errorf("activity %q, history %v", s.Agents[0].Activity, s.History)
	}
	bad := s.Agents[len(s.Agents)-1]
	if bad.ID != "worktree:/w/bad" || bad.Worktree.Error != "broken" || s.Agents[0].Worktree.Error != "" {
		t.Errorf("bad worktree: %+v", bad)
	}
}

func TestT3Down(t *testing.T) {
	f := newFake(1)
	dir := t.TempDir()
	w := f.watcher(t, dir)
	f.tick(w)
	before := w.Current()
	f.down = errors.New("refused")
	for range 6 {
		f.tick(w)
	}
	s := w.Current()
	if !strings.Contains(s.T3Error, "refused") || !s.T3SeenAt.Equal(*before.T3SeenAt) || len(s.Agents) != len(before.Agents) || s.Agents[0].Activity != "working" {
		t.Errorf("%+v", s)
	}
	if f.scans["/w/a"] != 2 || s.Agents[0].Worktree.Files[0].Path != "2" {
		t.Errorf("git did not update: %v", f.scans)
	}
	f.down = nil
	f.tick(w)
	h := w.Current().History
	if len(h) != 2 || h[0].Kind != "t3_up" || h[1].Kind != "t3_down" {
		t.Errorf("history %+v", h)
	}
	// A restart keeps the history and adds nothing to it.
	again := f.watcher(t, dir)
	f.tick(again)
	if got := again.Current().History; len(got) != 2 {
		t.Errorf("restart: %+v", got)
	}
}

func TestClicked(t *testing.T) {
	f, dir := newFake(1), t.TempDir()
	w := f.watcher(t, dir)
	ch, cancel := w.Subscribe()
	defer cancel()
	f.tick(w)
	<-ch
	click := func(c *state.Controls) error { c.Holds["one"] = true; return nil }
	if err := state.EditControls(dir, click); err != nil {
		t.Fatal(err)
	}
	w.Clicked() // no tick in between
	select {
	case got := <-ch:
		if !got.Controls.Holds["one"] || len(got.Agents) == 0 {
			t.Errorf("snapshot after a click: %+v", got)
		}
	default:
		t.Error("the page has to wait for the next refresh")
	}
}

// A turn can begin and end between two looks, so its closing question must not wait a minute.
func TestShortTurn(t *testing.T) {
	f := newFake(1)
	f.rows[0]["status"] = "completed"
	w := f.watcher(t, t.TempDir())
	f.tick(w)
	f.rows[0]["updatedAt"], f.text = "2", "Shall I?"
	f.tick(w)
	f.tick(w)
	if a := w.Current().Agents[0]; a.Asks != "Shall I?" || f.shows["0"] != 2 {
		t.Errorf("%q after %d reads", a.Asks, f.shows["0"])
	}
}

func TestGlance(t *testing.T) {
	f, dir := newFake(1), t.TempDir()
	w := f.watcher(t, dir)
	w.cfg.Thread = "0"
	if err := state.EditDoing(dir, func(m map[int]state.Doing) { m[os.Getpid()] = state.Doing{Command: "test", At: f.now} }); err != nil {
		t.Fatal(err)
	}
	ch, cancel := w.Subscribe()
	defer cancel()
	f.tick(w)
	if got := <-ch; got.Glance.Now.Kind != "command" || got.Glance.Now.Doing.Command != "test" {
		t.Errorf("%+v", got.Glance)
	}
	w.Tick(ctx) // at the same time, because the clock is part of a snapshot
	select {
	case got := <-ch:
		t.Errorf("a command that just goes on is no news: %+v", got.Glance)
	default:
	}
}

func TestClaimedWorktree(t *testing.T) {
	f, dir := newFake(1), t.TempDir()
	plan := state.EmptyPlan()
	plan.Worktrees["0"] = "/w/bad"
	if err := state.WriteJSON(filepath.Join(dir, "plan.json"), plan); err != nil {
		t.Fatal(err)
	}
	w := f.watcher(t, dir)
	f.tick(w)
	if a := w.Current().Agents; len(a) != 2 || a[0].Worktree.Path != "/w/bad" || a[1].ID != "worktree:/w/a" {
		t.Errorf("%+v", a)
	}
}

func TestPublishOnChangeAndSlowSubscriber(t *testing.T) {
	f := newFake(1)
	f.down = errors.New("refused")
	w := f.watcher(t, t.TempDir())
	ch, cancel := w.Subscribe()
	defer cancel()
	f.tick(w)
	<-ch
	f.tick(w)
	select {
	case <-ch:
		t.Error("published without a change")
	default:
	}
	f.down = nil
	f.tick(w) // nobody reads these: the loop must not block
	f.rows[0]["status"] = "failed"
	f.tick(w)
	if got := <-ch; got.Agents[0].Status != "failed" {
		t.Errorf("stale value: %+v", got.Agents[0])
	}
	late, cancelLate := w.Subscribe()
	defer cancelLate()
	if got := <-late; got.Agents[0].Status != "failed" {
		t.Error("new subscriber got no current snapshot")
	}
}
