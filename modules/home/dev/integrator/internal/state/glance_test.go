package state

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
)

func TestLook(t *testing.T) {
	seen := time.Unix(1, 0)
	// Two topics with one finished, merged and untested agent each, and an idle integrator.
	base := func() Snapshot {
		tree := func(p string) *git.Worktree { return &git.Worktree{Path: p, Ahead: 1} }
		return Snapshot{
			T3SeenAt: &seen,
			Agents: []Agent{
				{ID: "me", Integrator: true, Status: "idle"},
				{ID: "a", Status: "completed", Worktree: tree("/a")}, {ID: "b", Status: "completed", Worktree: tree("/b")},
			},
			Plan:  Plan{Topics: []Topic{{ID: "one", Members: []string{"a"}}, {ID: "two", Members: []string{"b"}}}},
			Runs:  map[string]Run{},
			Links: map[string]Link{"one": {Merged: []string{"a"}}, "two": {Merged: []string{"b"}}},
		}
	}
	doing := func(command, topic, step string, at int64) Doing {
		return Doing{command, topic, step, time.Unix(at, 0)}
	}
	for _, tc := range []struct {
		name   string
		change func(*Snapshot)
		doing  map[int]Doing
		news   map[string]int
		want   string // now, next, blocked
	}{
		{name: "idle", want: "idle nothing | test one | "},
		{name: "t3", change: func(s *Snapshot) { s.T3Error = "x" }, want: "stopped t3 | test one | "},
		{name: "no thread", change: func(s *Snapshot) { s.Agents = s.Agents[1:] }, want: "stopped missing | test one | "},
		{name: "settled", change: func(s *Snapshot) { s.Agents[0].Settled = true }, want: "stopped settled | test one | "},
		{name: "needs you", change: func(s *Snapshot) { s.Agents[0].NeedsYou = true }, doing: map[int]Doing{1: doing("test", "one", "", 1)}, want: "you | land one | "},
		{name: "command", change: func(s *Snapshot) { s.Agents[0].Status = "running" }, doing: map[int]Doing{1: doing("test", "one", "", 1)}, want: "command test one | land one | "},
		{name: "running before queued", doing: map[int]Doing{1: doing("test", "one", "", 1), 2: doing("test", "two", "queue", 2)}, want: "command test one + test two | land one | "},
		{name: "beside", doing: map[int]Doing{1: doing("land", "one", "checks", 1), 2: doing("merge", "two", "", 2)}, want: "command merge two + land one | test two | "},
		{name: "background", change: func(s *Snapshot) { s.Agents[0].Status = "waiting" }, want: "waiting | test one | "},
		{name: "news in the background", change: func(s *Snapshot) { s.Agents[0].Status = "waiting" }, news: map[string]int{"finished": 1}, want: "soon | test one | "},
		{name: "landing", doing: map[int]Doing{1: doing("land", "one", "checks", 1)}, want: "command land one | test two | "},
		{name: "thinking", change: func(s *Snapshot) { s.Agents[0].Status = "running" }, news: map[string]int{"finished": 1}, want: "thinking | test one | "},
		{name: "soon", news: map[string]int{"finished": 2}, want: "soon | test one | "},
		{name: "own question", change: func(s *Snapshot) { s.Agents[0].Asks = "Go?" }, want: "idle you | test one | "},
		{name: "no topics", change: func(s *Snapshot) { s.Plan.Topics = nil }, want: "idle nothing |  | "},
		{name: "merge", change: func(s *Snapshot) { s.Links = nil }, want: "idle nothing | merge one | "},
		{name: "furthest first", change: func(s *Snapshot) { s.Runs["two"] = Run{Test: &Test{OK: true}} }, want: "idle nothing | land two | "},
		{name: "at work", change: func(s *Snapshot) { s.Agents[1].Status, s.Agents[2].Status = "running", "waiting" }, want: "idle working | wait one a | "},
		{name: "hold", change: func(s *Snapshot) { s.Controls.Holds = map[string]bool{"one": true} }, want: "idle blocked | test two | hold one"},
		{name: "decision", change: func(s *Snapshot) { s.Plan.Decisions = []Decision{{ID: "d", Topic: "one"}} }, want: "idle blocked | test two | you one"},
		{name: "decided", change: func(s *Snapshot) {
			s.Plan.Decisions, s.Controls.Requests = []Decision{{ID: "d", Topic: "one"}}, []Request{{Decision: "d"}}
		}, want: "idle nothing | test one | "},
		{name: "user first", change: func(s *Snapshot) {
			s.Runs["one"], s.Agents[2].Asks = Run{Conflict: &Conflict{Files: []string{"f"}}}, "Go?"
		}, want: "idle blocked |  | you two b,conflict one f"},
		{name: "failed", change: func(s *Snapshot) { s.Runs["one"] = Run{Test: &Test{}} }, want: "idle blocked | test two | failed one"},
		{name: "failed, again", change: func(s *Snapshot) { s.Runs["one"] = Run{Test: &Test{}} }, doing: map[int]Doing{1: doing("test", "one", "", 1)}, want: "command test one | land one | "},
		{name: "uncommitted", change: func(s *Snapshot) { s.Agents[1].Worktree.Files = []git.File{{Path: "x", Uncommitted: true}} }, want: "idle blocked | test two | uncommitted one a"},
		{name: "after", change: func(s *Snapshot) { s.Plan.Topics[1].After = "one" }, want: "idle blocked | test one | after two one"},
		{name: "link", change: func(s *Snapshot) { s.Plan.Topics[1].After = "o/r:x" }, want: "idle blocked | test one | after two o/r:x"},
		{name: "link landed", change: func(s *Snapshot) {
			s.Plan.Topics[0].After, s.Linked = "o/r:x", map[string]Linked{"o/r:x": {State: "merged"}}
		}, want: "idle nothing | test one | "},
		{name: "link gone", change: func(s *Snapshot) {
			s.Plan.Topics[1].After, s.Linked = "o/r:x", map[string]Linked{"o/r:x": {State: "gone"}}
		}, want: "idle blocked | test one | gone two o/r:x"},
		{name: "pr", change: func(s *Snapshot) { s.Runs["one"] = Run{State: "open", Test: &Test{OK: true}} }, want: "idle blocked | test two | pr one"},
		{name: "landed", change: func(s *Snapshot) { s.Runs["one"] = Run{State: "merged"} }, want: "idle nothing | test two | "},
	} {
		s := base()
		if tc.change != nil {
			tc.change(&s)
		}
		g := Look(s, tc.doing, tc.news)
		now := g.Now.Kind + " " + g.Now.Reason
		if d := g.Now.Doing; d != nil {
			now += d.Command + " " + d.Topic
		}
		for _, d := range g.Also {
			now += " + " + d.Command + " " + d.Topic
		}
		next, stuck := "", []string{}
		if n := g.Next; n != nil {
			next = strings.TrimSpace(n.Action + " " + n.Topic + " " + n.Agent)
		}
		for _, b := range g.Blocked {
			stuck = append(stuck, strings.Join(strings.Fields(fmt.Sprint(b.Kind, " ", b.Topic, " ", b.Agent, b.After, " ", strings.Join(b.Files, " "))), " "))
		}
		if got := strings.TrimSpace(now) + " | " + next + " | " + strings.Join(stuck, ","); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

func TestReady(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Agent, *Snapshot)
		doing  map[int]Doing
		want   int
	}{
		{name: "finished", want: 1},
		{name: "no topic", change: func(_ *Agent, s *Snapshot) { s.Plan.Topics = nil }, want: 1},
		{name: "beside another", doing: map[int]Doing{1: {Topic: "x"}}, want: 1},
		{name: "landing", doing: map[int]Doing{1: {Topic: "one"}}},
		{name: "at work", change: func(a *Agent, _ *Snapshot) { a.Status = "running" }},
		{name: "asks", change: func(a *Agent, _ *Snapshot) { a.Asks = "Go?" }},
		{name: "settled", change: func(a *Agent, _ *Snapshot) { a.Settled = true }},
		{name: "main checkout", change: func(a *Agent, _ *Snapshot) { a.SharedCheckout = true }},
		{name: "nothing new", change: func(a *Agent, _ *Snapshot) { a.Worktree.Ahead = 0 }},
		{name: "uncommitted", change: func(a *Agent, _ *Snapshot) { a.Worktree.Files = []git.File{{Uncommitted: true}} }},
		{name: "landed", change: func(_ *Agent, s *Snapshot) { s.Runs["one"] = Run{State: "merged"} }},
		{name: "waits for another repo", change: func(_ *Agent, s *Snapshot) { s.Plan.Topics[0].After = "o/r:x" }},
		{name: "hold", change: func(_ *Agent, s *Snapshot) { s.Controls.Holds = map[string]bool{"one": true} }},
	} {
		s := Snapshot{Agents: []Agent{{ID: "a", Status: "completed", Worktree: &git.Worktree{Path: "/a", Ahead: 1}}}, Runs: map[string]Run{},
			Plan: Plan{Topics: []Topic{{ID: "one", Members: []string{"a"}}}}}
		if tc.change != nil {
			tc.change(&s.Agents[0], &s)
		}
		if got := Ready(s, tc.doing); len(got) != tc.want {
			t.Errorf("%s: %d ready", tc.name, len(got))
		}
	}
}

func TestDoingForgetsDeadProcesses(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	set := func(m map[int]Doing) {
		m[gone.Process.Pid], m[os.Getpid()] = Doing{Command: "test"}, Doing{Command: "land"}
	}
	got, err := ReadDoing(dir)
	if err = errors.Join(err, EditDoing(dir, set)); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if got, err = ReadDoing(dir); err != nil || len(got) != 1 || got[os.Getpid()].Command != "land" {
		t.Error(maps.Keys(got), got, err)
	}
}
