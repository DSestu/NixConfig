package state

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
)

func TestApply(t *testing.T) {
	s := Snapshot{Agents: []Agent{{ID: "1"}, {ID: "2"}, {ID: "3"}}}
	now := time.Unix(50, 0).UTC()
	good := `{"topics":[
		{"id":"pricing","title":"Pricing","members":["2","1"],"branch":"integration/pricing","target":"main","why":"same helper"},
		{"id":"docs","title":"Docs","members":["3"],"target":"main","after":"pricing"}],
		"summaries":{"1":"Splitting the helper"},"subagents":[{"id":"s","parentId":"1","title":"Tests","status":"running"}]}`
	p, _, err := EmptyPlan().Apply(strings.NewReader(good), s, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Topics) != 2 || p.Topics[0].Members[0] != "2" || p.Summaries["1"] != (Summary{"Splitting the helper", now}) || !p.UpdatedAt.Equal(now) {
		t.Errorf("%+v", p)
	}
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := WriteJSON(path, p); err != nil {
		t.Fatal(err)
	}
	if back, err := ReadPlan(path); err != nil || !reflect.DeepEqual(back, p) {
		t.Errorf("read back %+v, %v", back, err)
	}

	// Only what the patch names changes; an agent that is gone loses its summary.
	s.Agents = s.Agents[1:]
	next, _, err := p.Apply(strings.NewReader(`{"summaries":{"2":"Tests pass"}}`), s, now)
	if err != nil || len(next.Topics) != 2 || len(next.Subagents) != 1 || len(next.Summaries) != 1 || next.Summaries["2"].Text != "Tests pass" {
		t.Errorf("%+v, %v", next, err)
	}
	next, _, err = next.Apply(strings.NewReader(`{"topics":[],"summaries":{"2":null}}`), s, now)
	if err != nil || next.Topics == nil || len(next.Topics)+len(next.Summaries) != 0 {
		t.Errorf("%+v, %v", next, err)
	}
	if len(p.Summaries) != 1 {
		t.Error("the old plan was changed")
	}

	topic := func(rest string) string { return `{"topics":[{"id":"a","title":"A","target":"main",` + rest + `}]}` }
	for in, want := range map[string]string{
		`{"topic":[]}`:           "unknown field",
		`{} {}`:                  "more than one",
		topic(`"members":["9"]`): "unknown agent",
		topic(`"members":["2","3"],"branch":"main"`):             "must start with integration/",
		topic(`"members":[]`):                                    "required",
		topic(`"members":["2","2"],"branch":"integration/a"`):    "is in",
		topic(`"members":["2"],"after":"b"`):                     "unknown topic",
		topic(`"members":["2"],"after":"a"`):                     "waits for itself",
		topic(`"members":["2"],"why":"x\ny"`):                    "one line",
		`{"summaries":{"9":"x"}}`:                                "unknown agent",
		`{"summaries":{"2":"` + strings.Repeat("é", 241) + `"}}`: "240",
		`{"subagents":[{"id":"s","parentId":"9"}]}`:              "parentId",
		`{"topics":[{"id":"A b","title":"A","members":["2"]}]}`:  "lowercase",
	} {
		if _, _, err := EmptyPlan().Apply(strings.NewReader(in), s, now); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
}

func TestConflictEvents(t *testing.T) {
	s := Snapshot{Root: "/r", Agents: []Agent{{ID: "1", Title: "One", Worktree: &git.Worktree{Path: "/w/a"}}}}
	hit := s
	hit.Overlaps = []git.Overlap{{A: "/r", B: "/w/a", Conflict: true, Files: []string{"x"}}, {A: "/w/a", B: "/w/b", Files: []string{"y"}}}
	got := Diff(s, hit)
	if len(got) != 1 || got[0].Text != "The main checkout and “One” change the same lines in x" {
		t.Errorf("%+v", got)
	}
	if got = Diff(hit, s); len(got) != 1 || got[0].Kind != "conflict_gone" {
		t.Errorf("%+v", got)
	}
}

func TestBrief(t *testing.T) {
	tree := &git.Worktree{Path: "/w/a", Files: []git.File{{Path: "x"}}}
	b := Brief(Snapshot{Agents: []Agent{
		{ID: "open", Worktree: tree, LastMessage: "long"}, {ID: "settled", Settled: true, Worktree: tree},
		{ID: "idle", Status: "idle"}, {ID: "me", Status: "running", Integrator: true},
	}})
	if n := reflect.ValueOf(b.(map[string]any)["agents"]).Len(); n != 1 {
		t.Errorf("%d agents", n)
	}
}

func TestApplyKeepsHeldTopics(t *testing.T) {
	s := Snapshot{Agents: []Agent{{ID: "a"}, {ID: "b"}}}
	s.Controls = Controls{Holds: map[string]bool{"one": true}, Pins: map[string]string{}}
	p := EmptyPlan()
	p.Topics = []Topic{{ID: "one", Title: "T", Target: "main", Members: []string{"a", "gone"}}}
	renamed := `{"topics":[{"id":"two","title":"T","target":"main","members":["a"]}]}`
	if _, _, err := p.Apply(strings.NewReader(renamed), s, time.Now()); err == nil || !strings.Contains(err.Error(), "on hold") {
		t.Errorf("a held topic was planned away: %v", err)
	}
	s.Controls.Pins["a"] = "two"
	if _, _, err := p.Apply(strings.NewReader(renamed), s, time.Now()); err != nil {
		t.Errorf("the user moved it: %v", err)
	}
}

func TestApplyObeysTheUser(t *testing.T) {
	s := Snapshot{Agents: []Agent{{ID: "a"}, {ID: "b"}}}
	s.Controls = Controls{Pins: map[string]string{"a": "two", "b": ""}, Requests: []Request{{ID: "r1"}}}
	topic := func(id string, members ...string) string {
		return `{"id":"` + id + `","title":"T","target":"main","members":["` + strings.Join(members, `","`) + `"]}`
	}
	for patch, want := range map[string]string{
		`{"topics":[` + topic("one", "a") + `]}`:                           `put agent "a" in topic "two"`,
		`{"topics":[` + topic("two", "a", "b") + `]}`:                      "topic of its own",
		`{"topics":[` + topic("two", "a") + `,` + topic("one", "b") + `]}`: "",
		`{"done":["r1"]}`: "",
		`{"done":["r2"]}`: "no open request",
		`{"decisions":[{"id":"q","title":"Which?","options":["A"]}]}`:     "2 to 4 options",
		`{"decisions":[{"id":"q","title":"Which?","options":["A","B"]}]}`: "",
	} {
		_, done, err := EmptyPlan().Apply(strings.NewReader(patch), s, time.Now())
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", patch, err, want)
		}
		if strings.Contains(patch, `["r1"]`) && len(done) != 1 {
			t.Errorf("done %v", done)
		}
	}
}
