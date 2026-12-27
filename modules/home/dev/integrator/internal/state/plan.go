package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Plan is what the integrator agent decided. The program stores and shows it, nothing more.
type Plan struct {
	Topics    []Topic            `json:"topics"`
	Summaries map[string]Summary `json:"summaries"` // by agent id
	Subagents []Subagent         `json:"subagents"`
	UpdatedAt *time.Time         `json:"updatedAt"` // null until the first plan
}

// Topic is one future PR. Members are agent ids, in merge order.
type Topic struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Members []string `json:"members"`
	Branch  string   `json:"branch"` // integration branch, "" when one worktree goes straight to its PR
	Target  string   `json:"target"`
	After   string   `json:"after"` // topic that has to land first, or ""
	Why     string   `json:"why"`
}

// Summary says in one line what an agent is building and how far it is.
type Summary struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Subagent is a thread started by another agent. Only the agent's T3 tool can list them.
type Subagent struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId"`
	Title    string `json:"title"`
	Status   string `json:"status"`
}

// EmptyPlan is a plan before the agent wrote one.
func EmptyPlan() Plan {
	return Plan{Topics: []Topic{}, Summaries: map[string]Summary{}, Subagents: []Subagent{}}
}

type patch struct {
	Topics    *[]Topic           `json:"topics"`
	Summaries map[string]*string `json:"summaries"`
	Subagents *[]Subagent        `json:"subagents"`
}

// Apply changes p by a JSON patch: topics and subagents replace the whole list, summaries
// merge by agent and null removes one. Errors are worded for the agent that wrote the patch.
func (p Plan) Apply(in io.Reader, s Snapshot, now time.Time) (Plan, error) {
	var c patch
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return p, fmt.Errorf("patch: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return p, errors.New("patch: more than one JSON value")
	}
	known := map[string]bool{}
	for _, a := range s.Agents {
		known[a.ID] = true
	}
	// Bring back a decoded null list as an empty one.
	if c.Topics != nil {
		p.Topics = append([]Topic{}, *c.Topics...)
		if err := checkTopics(p.Topics, known); err != nil {
			return p, err
		}
	}
	if c.Subagents != nil {
		p.Subagents = append([]Subagent{}, *c.Subagents...)
		for _, a := range p.Subagents {
			if a.ID == "" || !known[a.ParentID] {
				return p, fmt.Errorf("subagent %q: needs an id and the id of a listed agent as parentId", a.ID)
			}
			if err := short("subagent "+a.ID, a.Title, a.Status); err != nil {
				return p, err
			}
		}
	}
	summaries := map[string]Summary{}
	for id, old := range p.Summaries {
		if known[id] {
			summaries[id] = old
		}
	}
	for id, text := range c.Summaries {
		if text == nil {
			delete(summaries, id)
			continue
		}
		if !known[id] {
			return p, fmt.Errorf("summary for unknown agent %q", id)
		}
		if err := short("summary of "+id, *text); err != nil {
			return p, err
		}
		summaries[id] = Summary{*text, now}
	}
	p.Summaries = summaries
	p.UpdatedAt = &now
	return p, nil
}

var slug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func checkTopics(topics []Topic, known map[string]bool) error {
	owner, after := map[string]string{}, map[string]string{}
	for i, t := range topics {
		if !slug.MatchString(t.ID) {
			return fmt.Errorf("topic id %q: use lowercase words joined by dashes", t.ID)
		}
		if _, dup := after[t.ID]; dup {
			return fmt.Errorf("topic %q is listed twice", t.ID)
		}
		after[t.ID] = t.After
		if t.Title == "" || t.Target == "" || len(t.Members) == 0 {
			return fmt.Errorf("topic %q: title, target and members are required", t.ID)
		}
		if len(t.Members) > 1 && t.Branch == "" {
			return fmt.Errorf("topic %q: several members need an integration branch", t.ID)
		}
		if err := short("topic "+t.ID, t.Title, t.Branch, t.Target, t.Why); err != nil {
			return err
		}
		for _, m := range t.Members {
			if !known[m] {
				return fmt.Errorf("topic %q: unknown agent %q", t.ID, m)
			}
			if owner[m] != "" {
				return fmt.Errorf("agent %q is in %q and %q", m, owner[m], t.ID)
			}
			owner[m] = t.ID
		}
		topics[i].Members = slices.Clone(t.Members)
	}
	for id := range after {
		steps := 0
		for next := after[id]; next != ""; next = after[next] {
			if _, ok := after[next]; !ok {
				return fmt.Errorf("topic %q comes after unknown topic %q", id, next)
			}
			if steps++; steps > len(after) {
				return fmt.Errorf("topic %q waits for itself", id)
			}
		}
	}
	return nil
}

func short(what string, texts ...string) error {
	for _, s := range texts {
		if utf8.RuneCountInString(s) > 240 || strings.ContainsAny(s, "\n\r") {
			return fmt.Errorf("%s: keep each text on one line, 240 characters at most", what)
		}
	}
	return nil
}

// ReadPlan loads a stored plan, or an empty one.
func ReadPlan(path string) (Plan, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return EmptyPlan(), nil
	}
	if err != nil {
		return EmptyPlan(), err
	}
	p := EmptyPlan()
	if err := json.NewDecoder(bytes.NewReader(b)).Decode(&p); err != nil {
		return EmptyPlan(), fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// Brief is the snapshot cut down to what planning needs: nothing finished, no long texts.
func Brief(s Snapshot) any {
	type agent struct {
		ID       string   `json:"id"`
		Title    string   `json:"title"`
		Status   string   `json:"status"`
		NeedsYou bool     `json:"needsYou,omitempty"`
		Activity string   `json:"activity,omitempty"`
		Path     string   `json:"path,omitempty"`
		Branch   string   `json:"branch,omitempty"`
		Shared   bool     `json:"sharedCheckout,omitempty"`
		Ahead    int      `json:"ahead,omitempty"`
		Behind   int      `json:"behind,omitempty"`
		Files    []string `json:"files,omitempty"`
		More     int      `json:"moreFiles,omitempty"`
		Error    string   `json:"error,omitempty"`
	}
	agents := []agent{}
	for _, a := range s.Agents {
		if a.Integrator || !a.Open() {
			continue
		}
		b := agent{ID: a.ID, Title: a.Title, Status: a.Status, NeedsYou: a.NeedsYou, Activity: a.Activity, Shared: a.SharedCheckout}
		if w := a.Worktree; w != nil {
			b.Path, b.Branch, b.Error = w.Path, w.Branch, w.Error
			// The main checkout's changes belong to nobody in particular.
			if !a.SharedCheckout {
				b.Ahead, b.Behind = w.Ahead, w.Behind
				for _, f := range w.Files[:min(len(w.Files), 40)] {
					b.Files = append(b.Files, f.Path)
				}
				b.More = len(w.Files) - len(b.Files)
			}
		}
		agents = append(agents, b)
	}
	return map[string]any{
		"repo": s.Repo, "root": s.Root, "defaultBranch": s.DefaultBranch, "t3Error": s.T3Error,
		"agents": agents, "overlaps": s.Overlaps, "plan": s.Plan,
	}
}
