package watch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/state"
)

func TestWake(t *testing.T) {
	f := newFake(1)
	f.rows = append(f.rows, map[string]any{"threadId": "me", "status": "idle", "updatedAt": "1"})
	w := f.watcher(t, t.TempDir())
	w.cfg.Thread = "me"
	self := f.rows[1]
	pass := func(d time.Duration) {
		f.now = f.now.Add(d)
		w.Tick(ctx)
	}
	f.text = "Shall I?" // its own closing question must not keep it asleep
	pass(0)
	pass(time.Hour)
	if a := w.Current().Agents[1]; a.Asks == "" || a.NeedsYou {
		t.Fatalf("question not seen: %+v", a)
	}
	if len(f.sent) != 0 {
		t.Fatalf("woken for what was there at the start: %v", f.sent)
	}

	f.overlaps = []git.Overlap{{A: "/r", B: "/w/a", Conflict: true, Files: []string{"x"}}, {A: "/w/a", B: "/w/bad", Files: []string{"y"}}}
	pass(time.Second)
	if len(f.sent) != 0 {
		t.Error("did not gather events first")
	}
	// Answering a question or piling up turns would be worse than waiting.
	for _, state := range []map[string]any{{"status": "running"}, {"status": "waiting", "waitingForInput": true}, {"status": "idle", "settled": true}} {
		self["settled"], self["waitingForInput"] = false, false
		for k, v := range state {
			self[k] = v
		}
		pass(gather)
		if len(f.sent) != 0 {
			t.Fatalf("woken while %v", state)
		}
	}
	// Waiting for its own background work is no reason to hold news back.
	self["status"], self["settled"], self["waitingForInput"] = "waiting", false, false
	pass(time.Second)
	if len(f.sent) != 1 || !strings.HasPrefix(f.sent[0], "me: ") || !strings.Contains(f.sent[0], "program: 1 new conflict(s). ") {
		t.Fatalf("sent %v", f.sent)
	}
	pass(time.Hour)
	if len(f.sent) != 1 {
		t.Errorf("woken twice for the same news: %v", f.sent)
	}
	// The same conflict coming back is news, but not within the gap.
	keep := f.overlaps
	f.overlaps = []git.Overlap{}
	pass(time.Second)
	f.overlaps = keep
	pass(time.Second)
	pass(gather)
	if len(f.sent) != 2 {
		t.Errorf("a returning conflict: %v", f.sent)
	}
	f.overlaps = []git.Overlap{}
	pass(time.Second)
	f.overlaps = keep
	pass(time.Second)
	pass(gather)
	if len(f.sent) != 2 {
		t.Errorf("woken again within the gap: %v", f.sent)
	}
}

func TestWakeForWorkNobodyLands(t *testing.T) {
	f := newFake(1)
	f.rows[0]["status"], f.rows[0]["updatedAt"] = "completed", f.now.Format(time.RFC3339)
	f.rows = append(f.rows, map[string]any{"threadId": "me", "status": "idle", "updatedAt": "1"})
	dir := t.TempDir()
	w := f.watcher(t, dir)
	w.cfg.Thread, w.cfg.Worktrees = "me", nil
	w.worktrees = []git.Worktree{{Path: "/r"}, {Path: "/w/a", Head: "h", Ahead: 1}}
	pass := func(d time.Duration, want int) {
		t.Helper()
		f.now = f.now.Add(d)
		w.readThreads(ctx)
		w.publish(ctx)
		if len(f.sent) != want {
			t.Fatalf("want %d messages: %v", want, f.sent)
		}
	}
	pass(0, 0)
	pass(late, 0)
	landing := func(m map[int]state.Doing) { m[os.Getpid()] = state.Doing{Command: "test", Topic: "x"} }
	if err := state.EditDoing(dir, landing); err != nil {
		t.Fatal(err)
	}
	pass(time.Minute, 0) // the end of the landing wakes it
	if err := state.EditDoing(dir, func(m map[int]state.Doing) { clear(m) }); err != nil {
		t.Fatal(err)
	}
	pass(time.Second, 0)
	pass(gather, 1)
	if !strings.Contains(f.sent[0], "1 finished agent(s) whose work nobody lands") {
		t.Fatal(f.sent)
	}
	pass(wakeGap, 1)
	for want := 2; want <= nudges; want++ {
		pass(nudge, want-1)
		pass(gather, want)
	}
	pass(nudge, nudges)
	pass(time.Hour, nudges) // enough
}

func TestWakeForAgentsAndClicks(t *testing.T) {
	f := newFake(1)
	f.rows = append(f.rows, map[string]any{"threadId": "me", "status": "idle", "updatedAt": "1"})
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	plan := state.EmptyPlan()
	plan.Topics = []state.Topic{{ID: "one", Title: "One", Members: []string{"0"}, Target: "main"}}
	must(state.WriteJSON(filepath.Join(dir, "plan.json"), plan))
	must(state.EditRun(dir, "one", func(r *state.Run) { r.Branch, r.Sync["0"] = "integration/one", f.now }))
	click := func(id string) {
		must(state.EditControls(dir, func(c *state.Controls) error {
			c.Requests = append(c.Requests, state.Request{ID: id, Kind: "pause", Agent: "0"})
			return nil
		}))
	}
	click("before") // a click from before a restart must not get lost
	w := f.watcher(t, dir)
	w.cfg.Thread = "me"
	told := func(n int, want string) {
		t.Helper()
		if len(f.sent) != n || n > 0 && !strings.Contains(f.sent[n-1], want) {
			t.Fatalf("want %d messages, last with %q: %v", n, want, f.sent)
		}
	}
	w.Tick(ctx)
	told(1, "1 request(s) from the user")

	f.now = f.now.Add(Interval)
	click("after")
	w.Tick(ctx)
	told(2, "1 request(s)") // at once, inside the gap

	f.now = f.now.Add(late + wakeGap)
	w.Tick(ctx)
	f.now = f.now.Add(gather)
	w.Tick(ctx)
	told(3, "did not take in")

	f.rows[0]["status"] = "idle"
	f.now = f.now.Add(wakeGap)
	w.Tick(ctx)
	f.now = f.now.Add(gather)
	w.Tick(ctx)
	told(4, "1 finished agent(s)")
	f.rows[0]["status"] = "running"
	f.now = f.now.Add(wakeGap)
	w.Tick(ctx)
	f.now = f.now.Add(gather)
	w.Tick(ctx)
	told(5, "1 working agent(s) that do not know the test rules")
	f.now = f.now.Add(time.Hour)
	w.Tick(ctx)
	told(5, "")
}

func TestLinks(t *testing.T) {
	f := newFake(1)
	dir := t.TempDir()
	plan := state.EmptyPlan()
	plan.Topics = []state.Topic{{ID: "one", Title: "One", Members: []string{"0"}, Target: "main"}}
	if err := errors.Join(state.WriteJSON(filepath.Join(dir, "plan.json"), plan),
		state.EditRun(dir, "one", func(r *state.Run) { r.Branch = "integration/one" })); err != nil {
		t.Fatal(err)
	}
	w := f.watcher(t, dir)
	w.cfg.Worktrees = nil
	w.worktrees = []git.Worktree{{Path: "/r"}, {Path: "/w/a", Head: "h"}}
	w.readThreads(ctx)
	w.publish(ctx)
	if l := w.Current().Links["one"]; len(l.Merged)+len(l.Synced) != 0 {
		t.Errorf("nothing is merged yet: %+v", l)
	}
	f.inside, w.worktrees[1].Head = "h2", "h2"
	w.publish(ctx)
	if l := w.Current().Links["one"]; len(l.Merged) != 1 || len(l.Synced) != 0 {
		t.Errorf("merged but not taken in: %+v", l)
	}
}

func TestPredictCandidates(t *testing.T) {
	f := newFake(1)
	w := f.watcher(t, t.TempDir())
	w.cfg.Worktrees = nil
	w.worktrees = []git.Worktree{
		{Path: "/r", Head: "1", Files: []git.File{{Path: "x"}}},
		{Path: "/w/a", Head: "1", Files: []git.File{{Path: "x"}}},
		{Path: "/w/clean", Head: "1"},
		{Path: "/w/bad", Head: "1", Error: "broken", Files: []git.File{{Path: "x"}}},
	}
	w.readThreads(ctx)
	w.publish(ctx)
	if len(f.candidates) != 1 || f.candidates[0].Path != "/w/a" {
		t.Errorf("compared %+v", f.candidates)
	}
	f.rows[0]["settled"] = true
	w.readThreads(ctx)
	w.publish(ctx)
	if len(f.candidates) != 0 {
		t.Errorf("compared a settled agent's work: %+v", f.candidates)
	}
}
