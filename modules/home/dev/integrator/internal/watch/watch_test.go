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
	viewed           bool
	repos            int
	away             map[string][]map[string]any // threads of other projects
	merged           bool
	asked            int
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
		if home := args[len(args)-1]; home != "/r" {
			return json.Marshal(f.away[home])
		}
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
		Merged:   func(context.Context, state.Linked) (bool, error) { f.asked++; return f.merged, nil },
		Viewed:   func() bool { return f.viewed },
		Repos:    func() int { return f.repos },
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
	f.viewed = true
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
	f.viewed = false
	f.now = f.now.Add(detailEvery)
	f.tick(w)
	if f.shows["0"] != 1 {
		t.Errorf("read with nobody looking: %v", f.shows)
	}
	f.viewed = true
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

func TestInterval(t *testing.T) {
	f := newFake(1)
	w := f.watcher(t, t.TempDir())
	f.tick(w)
	for _, c := range []struct {
		viewed bool
		repos  int
		status string
		want   time.Duration
	}{
		{false, 1, "running", idleInterval},
		{true, 1, "completed", Interval},
		{true, 2, "completed", idleInterval},
		{true, 2, "running", Interval},
		{true, 4, "running", 12 * time.Second},
		{true, 9, "running", 14 * time.Second},
	} {
		f.viewed, f.repos, f.rows[0]["status"] = c.viewed, c.repos, c.status
		f.tick(w)
		if got := w.interval(); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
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
	f.tick(w)
	got := w.Current()
	if got.Glance.Now.Kind != "command" || got.Glance.Now.Doing.Command != "test" {
		t.Errorf("%+v", got.Glance)
	}
	stored := func() os.FileInfo {
		info, err := os.Stat(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	before := stored()
	w.Tick(ctx) // at the same time, because the clock is part of a snapshot
	if !os.SameFile(before, stored()) {
		t.Error("a command that just goes on is no news")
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

func TestPublishOnChange(t *testing.T) {
	f := newFake(1)
	f.down = errors.New("refused")
	w := f.watcher(t, t.TempDir())
	f.tick(w)
	before := w.Current().GeneratedAt
	f.tick(w)
	if !w.Current().GeneratedAt.Equal(before) {
		t.Error("published without a change")
	}
	f.down = nil
	f.rows[0]["status"] = "failed"
	f.tick(w)
	if got := w.Current(); got.Agents[0].Status != "failed" || got.GeneratedAt.Equal(before) {
		t.Errorf("stale value: %+v", got.Agents[0])
	}
}

func TestGuest(t *testing.T) {
	f, dir := newFake(1), t.TempDir()
	f.away = map[string][]map[string]any{"/dags": {{"threadId": "far", "title": "Far", "status": "running", "waitingForInput": true}, {"threadId": "other"}}}
	plan := state.EmptyPlan()
	plan.Guests["far"], plan.Worktrees["far"] = "/dags", "/w/bad"
	store := func() {
		if err := state.WriteJSON(filepath.Join(dir, "plan.json"), plan); err != nil {
			t.Fatal(err)
		}
	}
	store()
	w := f.watcher(t, dir)
	f.tick(w)
	a := w.Current().Agents
	if len(a) != 2 || a[1].ID != "far" || !a[1].Guest || a[0].Guest || !a[1].Busy() || !a[1].NeedsYou || a[1].Worktree.Path != "/w/bad" {
		t.Fatalf("%+v", a)
	}
	plan.Worktrees["far"] = "/w/removed"
	store()
	f.tick(w)
	for _, a := range w.Current().Agents {
		if a.ID == "far" {
			t.Errorf("still here without its worktree: %+v", a)
		}
	}
}

func TestLinkedTopic(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f, dir := newFake(1), t.TempDir()
	f.rows[0]["status"] = "completed"
	f.rows = append(f.rows, map[string]any{"threadId": "me", "status": "idle", "updatedAt": "1"})
	far, err := state.Dir("o", "dags")
	if err != nil {
		t.Fatal(err)
	}
	run := func(r *state.Run) { r.State, r.PR = "open", "https://github.com/o/dags/pull/1" }
	plan := state.EmptyPlan()
	plan.Topics = []state.Topic{{ID: "report", Title: "Report", Members: []string{"0"}, After: "o/dags:table"}}
	if err := errors.Join(state.EditRun(far, "table", run), state.WriteJSON(filepath.Join(dir, "plan.json"), plan)); err != nil {
		t.Fatal(err)
	}
	w := f.watcher(t, dir)
	w.cfg.Thread = "me"
	pass := func(d time.Duration, state string, asked int) {
		t.Helper()
		f.now = f.now.Add(d)
		w.Tick(ctx)
		if l := w.Current().Linked["o/dags:table"]; l.State != state || f.asked != asked {
			t.Fatalf("%+v, asked %d", l, f.asked)
		}
	}
	pass(0, "open", 1)
	f.merged = true
	pass(time.Minute, "open", 1) // GitHub is not asked all the time
	pass(askEvery, "merged", 2)
	pass(gather, "merged", 2) // nor again once it is known
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "1 topic(s) of another repo that landed") {
		t.Errorf("sent %v", f.sent)
	}
}
