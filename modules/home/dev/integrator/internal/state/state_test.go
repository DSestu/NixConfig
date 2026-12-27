package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/t3"
)

var wts = []git.Worktree{{Path: "/r", Files: []git.File{}}, {Path: "/w/a", Branch: "a", Files: []git.File{}}}

func thread(id, path string) Thread {
	return Thread{Thread: t3.Thread{ThreadID: id, Title: id, Status: "running"}, Shown: true, Detail: t3.Detail{WorktreePath: path}}
}

func TestJoin(t *testing.T) {
	unshown := thread("new", "")
	unshown.Shown = false
	for _, tc := range []struct {
		name    string
		threads []Thread
		trees   []git.Worktree
		claims  map[string]string
		want    string // id:worktree path:shared
	}{
		{"thread without worktree uses the main checkout", []Thread{thread("t", "")}, wts[:1], nil, "t:/r:true"},
		{"worktree without thread", nil, wts, nil, "worktree:/w/a:/w/a:false"},
		{"two threads in one worktree", []Thread{thread("t", "/w/a"), thread("u", "/w/a")}, wts, nil, "t:/w/a:false u:/w/a:false"},
		{"unknown worktree", []Thread{thread("t", "/gone")}, wts[:1], nil, "t::false"},
		{"never shown", []Thread{unshown}, wts[:1], nil, "new::false"},
		{"works in a worktree it made itself", []Thread{thread("t", "")}, wts, map[string]string{"t": "/w/a"}, "t:/w/a:false"},
		{"that worktree is gone", []Thread{thread("t", "")}, wts[:1], map[string]string{"t": "/w/a"}, "t:/r:true"},
		{"nothing", nil, nil, nil, ""},
	} {
		var got []string
		agents := Join(tc.threads, tc.trees, tc.claims)
		for _, a := range agents {
			path := ""
			if a.Worktree != nil {
				path = a.Worktree.Path
			}
			got = append(got, fmt.Sprintf("%s:%s:%v", a.ID, path, a.SharedCheckout))
		}
		if s := strings.Join(got, " "); s != tc.want || agents == nil {
			t.Errorf("%s: %q, want %q", tc.name, s, tc.want)
		}
	}
}

func TestNeedsYou(t *testing.T) {
	for _, tc := range []struct {
		waiting, settled, archived bool
		pending                    int
		status, want               string
	}{
		{waiting: true, want: "input"},
		{pending: 1, want: "request"},
		{status: "failed", want: "failed"},
		{status: "completed"},
		{waiting: true, settled: true},
		{status: "failed", archived: true},
	} {
		th := thread("t", "")
		th.WaitingForInput, th.Settled, th.Status = tc.waiting, tc.settled, tc.status
		th.Detail.PendingRequestCount, th.Detail.Archived = tc.pending, tc.archived
		a := Join([]Thread{th}, wts, nil)[0]
		if a.NeedsReason != tc.want || a.NeedsYou != (tc.want != "") {
			t.Errorf("%+v: %q %v", tc, a.NeedsReason, a.NeedsYou)
		}
	}
}

func TestAsksIsNotNeedsYou(t *testing.T) {
	for _, tc := range []struct {
		status, message  string
		waiting, settled bool
		want             string
		needs            bool
	}{
		{status: "completed", message: "Shall I?", want: "Shall I?"},
		{status: "idle", message: "Shall I?", want: "Shall I?"},
		{status: "running", message: "Shall I?"},
		{status: "waiting", message: "Shall I?"}, // for its own background work
		{status: "completed", message: "Shall I?", settled: true},
		{status: "waiting", message: "One.\n\nPick a colour below", waiting: true, want: "Pick a colour below", needs: true},
		{status: "completed", message: strings.Repeat("Long. ", 900) + "Shall I?", want: "Shall I?"},
	} {
		th := thread("t", "")
		th.Status, th.LastMessage, th.WaitingForInput, th.Settled = tc.status, tc.message, tc.waiting, tc.settled
		if a := Join([]Thread{th}, wts, nil)[0]; a.Asks != tc.want || a.NeedsYou != tc.needs {
			t.Errorf("%+v: %q %v", tc, a.Asks, a.NeedsYou)
		}
	}
}

func TestActivity(t *testing.T) {
	for in, want := range map[string]string{
		"\n\n## Done now\nmore":  "Done now",
		"- [x] **Tests pass**":   "Tests pass**",
		"```\n\n---\n> quoted":   "quoted",
		"1. first":               "first",
		"-5 degrees":             "-5 degrees",
		strings.Repeat("é", 300): strings.Repeat("é", 200),
		"":                       "",
	} {
		if got := activity(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDiff(t *testing.T) {
	seen := time.Unix(1, 0)
	snap := func(threads ...Thread) Snapshot {
		return Snapshot{Root: "/r", T3SeenAt: &seen, Agents: Join(threads, wts, nil)}
	}
	kinds := func(a, b Snapshot) string {
		var k []string
		for _, e := range Diff(a, b) {
			k = append(k, e.Kind)
		}
		return strings.Join(k, ",")
	}
	failed := thread("t", "/w/a")
	failed.Status = "failed"
	a, b := snap(thread("t", "/w/a")), snap(failed, thread("u", ""))
	if got := kinds(a, b); got != "needs_you,agent_added" {
		t.Errorf("change: %s", got)
	}
	question := thread("t", "/w/a")
	question.Status, question.LastMessage = "completed", "Shall I?"
	if got := kinds(a, snap(question)) + " " + kinds(snap(question), snap(question)); got != "status,needs_you " {
		t.Errorf("question: %q", got)
	}
	settled := thread("t", "/w/a")
	settled.Settled = true
	if got := kinds(a, snap(settled)) + kinds(snap(settled), snap(settled)); got != "status" {
		t.Errorf("settled: %s", got)
	}
	// The thread disappears; its worktree stays.
	if got := kinds(a, snap()); got != "agent_removed" {
		t.Errorf("disappears: %s", got)
	}
	down := a
	down.T3Error = "x"
	if got := kinds(a, down) + " " + kinds(down, a); got != "t3_down t3_up" {
		t.Errorf("t3: %s", got)
	}
	noTree := Snapshot{Root: "/r", T3SeenAt: &seen}
	if got := kinds(noTree, snap()) + " " + kinds(snap(), noTree); got != "worktree_added worktree_removed" {
		t.Errorf("worktrees: %s", got)
	}
	// T3 was never seen: its threads are not news.
	first := a
	first.T3SeenAt = nil
	if got := kinds(first, b); got != "" {
		t.Errorf("seed: %s", got)
	}
}

func TestFiles(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir, err := Dir("o", "r")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "events.jsonl")
	var events []Event
	for i := range 150 {
		events = append(events, Event{Kind: "status", Text: fmt.Sprint(i)})
	}
	if err := AppendEvents(path, events); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"kind":"cut off`)
	f.Close()
	if err := AppendEvents(path, []Event{{Kind: "status", Text: "last"}}); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHistory(path)
	if err != nil || len(h) != MaxHistory || h[0].Text != "last" || h[1].Text != "149" {
		t.Fatalf("%d %v %+v", len(h), err, h[:2])
	}

	snap := filepath.Join(dir, "state.json")
	if err := WriteJSON(snap, Snapshot{Agents: []Agent{}, History: Prepend(nil, nil)}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(snap)
	if !json.Valid(b) || !strings.Contains(string(b), `"agents":[],"history":[]`) {
		t.Errorf("%s", b)
	}
	for p, want := range map[string]os.FileMode{dir: 0o700, snap: 0o600, path: 0o600} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %v %v", p, st.Mode(), err)
		}
	}
	if m, _ := filepath.Glob(snap + ".tmp-*"); len(m) != 0 {
		t.Errorf("left %v", m)
	}
}

func TestProgress(t *testing.T) {
	for _, c := range [][3]string{
		{"idle", "running", "Started working"},
		{"queued", "running", ""},
		{"running", "waiting", ""},
		{"running", "completed", "Finished its turn"},
		{"running", "interrupted", "Was interrupted"},
		{"running", "failed", ""},
		{"completed", "idle", ""},
	} {
		if got := progress(c[0], c[1]); got != c[2] {
			t.Errorf("%s to %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
