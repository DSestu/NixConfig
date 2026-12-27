package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// watched stores a repo with topics as its watcher and commands would.
func watched(t *testing.T, repo string, runs map[string]Run, topics ...Topic) string {
	t.Helper()
	owner, name, _ := strings.Cut(repo, "/")
	dir, err := Dir(owner, name)
	if err != nil {
		t.Fatal(err)
	}
	plan := EmptyPlan()
	plan.Topics = topics
	s := NewSnapshot(repo, "/"+name, "main")
	s.Plan = plan
	s.Agents = []Agent{{ID: name + "-agent", ThreadID: name + "-agent", Title: "Agent"}, {ID: "me", ThreadID: "me", Integrator: true}, {ID: "old", ThreadID: "old", Settled: true}, {ID: "worktree:/x"}}
	for file, v := range map[string]any{"plan.json": plan, "runs.json": runs, "state.json": s, "run.json": RunInfo{Repo: repo, Root: "/" + name}} {
		if err := WriteJSON(filepath.Join(dir, file), v); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLinks(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	watched(t, "o/dags", map[string]Run{"done": {State: "merged", Title: "Done"}, "pr": {State: "open", PR: "https://x/1", Branch: "b"}, "on-pr": {State: "merged", Title: "On PR", Into: "b"}, "on-lost": {State: "merged", Title: "Lost", Into: "c"}},
		Topic{ID: "table", Title: "Table"}, Topic{ID: "pr", Title: "PR"},
		Topic{ID: "back", After: "o/bi:report"}, Topic{ID: "chain", After: "back"})

	for ref, want := range map[string]string{
		"o/dags:table": "Table ", "o/dags:pr": "PR open", "o/dags:done": "Done merged", "o/dags:on-pr": "On PR open", "o/dags:on-lost": "Lost open", "o/dags:nope": "nope gone", "o/none:x": "x gone",
	} {
		if l, err := ReadLinked(ref); err != nil || l.Title+" "+l.State != want {
			t.Errorf("%s: %+v %v", ref, l, err)
		}
	}
	base, _ := Base()
	if _, err := os.Stat(filepath.Join(base, "o-none")); err == nil {
		t.Error("looking created a repo")
	}

	for after, want := range map[string]string{
		"o/dags:table": "", "o/dags:done": "", "": "", "other": "",
		"o/dags:nope": "unknown topic", "o/dags:back": "waits for itself", "o/dags:chain": "waits for itself",
		"o/bi:other": "only its id", "../o:x": "unknown topic", "o/../x:y": "owner/repo",
	} {
		// "report" waits through a second topic of its own repo.
		topics := []Topic{{ID: "last", After: after}, {ID: "report", After: "last"}, {ID: "other"}}
		err := CheckLinks("o/bi", nil, topics)
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("after %q: %v", after, err)
		}
		if err := CheckLinks("o/bi", topics, topics); err != nil {
			t.Errorf("a link that was there blocks other changes: %v", err)
		}
	}
	if err := checkTopics([]Topic{{ID: "a", Title: "A", Target: "main", Members: []string{"1"}, After: "x:y"}}, map[string]bool{"1": true}); err == nil {
		t.Error("a malformed link was accepted")
	}
}

func TestPeersAndOthers(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for repo, on := range map[string]bool{"z/Alpha": true, "a/beta": true, "a/crashed": false, "a/longago": false} {
		dir := watched(t, repo, nil, Topic{ID: "x", Title: "X"})
		if on {
			unlock, err := Lock(filepath.Join(dir, "lock"))
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
		}
		if repo == "a/longago" {
			old := time.Now().Add(-2 * forget)
			os.Chtimes(filepath.Join(dir, "state.json"), old, old)
		}
	}
	peers, err := Peers()
	got := ""
	for _, p := range peers {
		got += p.Run.Repo + " "
		if p.Alive == (p.Run.Repo == "a/crashed") {
			t.Errorf("%+v", p)
		}
	}
	if err != nil || got != "z/Alpha a/beta a/crashed " {
		t.Errorf("%s %v", got, err)
	}
	others, err := Others("z/Alpha")
	if err != nil || len(others) != 1 || others[0].Repo != "a/beta" || len(others[0].Topics) != 1 || len(others[0].Agents) != 1 || others[0].Agents[0].ID != "beta-agent" {
		t.Errorf("%+v %v", others, err)
	}
	if Viewed() {
		t.Error("viewed by nobody")
	}
	for range 2 {
		if err := MarkViewed(); err != nil || !Viewed() {
			t.Error("not viewed", err)
		}
	}
}
