package watch

import (
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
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
	pass(0)
	pass(time.Hour)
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
	self["status"], self["settled"], self["waitingForInput"] = "idle", false, false
	pass(time.Second)
	if len(f.sent) != 1 || !strings.HasPrefix(f.sent[0], "me: ") || !strings.Contains(f.sent[0], "0 new worktree(s), 1 new conflict(s)") {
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
