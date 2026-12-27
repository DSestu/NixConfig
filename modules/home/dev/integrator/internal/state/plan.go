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
	Decisions []Decision         `json:"decisions"`
	Worktrees map[string]string  `json:"worktrees"` // by thread id, where T3 does not know the agent works elsewhere
	Guests    map[string]string  `json:"guests"`    // by thread id, the T3 project of agents at home in another repo
	UpdatedAt *time.Time         `json:"updatedAt"` // null until the first plan
}

// Topic is one future PR. Members are agent ids, in merge order.
type Topic struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Members []string `json:"members"`
	Branch  string   `json:"branch"` // integration branch, "" when one worktree goes straight to its PR
	Target  string   `json:"target"`
	After   string   `json:"after"` // topic that has to land first, "" or owner/repo:topic for one elsewhere
	Why     string   `json:"why"`
}

// Decision is a question only the user can answer, shown with one button per option.
type Decision struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	Options []string `json:"options"`
	Topic   string   `json:"topic,omitempty"` // shown in that topic's column; else above all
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
	return Plan{Topics: []Topic{}, Summaries: map[string]Summary{}, Subagents: []Subagent{}, Decisions: []Decision{}, Worktrees: map[string]string{}, Guests: map[string]string{}}
}

type patch struct {
	Topics    *[]Topic           `json:"topics"`
	Summaries map[string]*string `json:"summaries"`
	Subagents *[]Subagent        `json:"subagents"`
	Decisions *[]Decision        `json:"decisions"`
	Worktrees map[string]*string `json:"worktrees"`
	Done      []string           `json:"done"` // ids of handled requests
}

// Apply changes p by a JSON patch: topics, subagents and decisions replace the whole list, summaries
// and worktrees merge by agent and null removes one. It returns the ids of the requests the agent handled.
// Errors are worded for the agent that wrote the patch.
func (p Plan) Apply(in io.Reader, s Snapshot, now time.Time) (Plan, []string, error) {
	var c patch
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return p, nil, fmt.Errorf("patch: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return p, nil, errors.New("patch: more than one JSON value")
	}
	known, linked := map[string]bool{}, map[string]bool{}
	for _, a := range s.Agents {
		known[a.ID] = true
		if a.Worktree != nil && !a.SharedCheckout {
			linked[a.Worktree.Path] = true
		}
	}
	guests := map[string]string{}
	for id, home := range p.Guests {
		guests[id], known[id] = home, true // also while T3 does not answer
	}
	for id, path := range c.Worktrees {
		if path == nil && guests[id] != "" {
			delete(guests, id)
			delete(known, id)
		} else if path != nil && !known[id] && s.Strangers[id] != "" {
			guests[id], known[id] = s.Strangers[id], true
		}
	}
	p.Guests = guests
	claims, err := claim(p.Worktrees, c.Worktrees, known, linked)
	if err != nil {
		return p, nil, err
	}
	old, err := useThreads(p.Topics, claims)
	p.Worktrees = claims
	// Bring back a decoded null list as an empty one.
	if c.Topics == nil {
		if err != nil {
			return p, nil, err
		}
		p.Topics = old
	} else {
		if p.Topics, err = useThreads(append([]Topic{}, *c.Topics...), claims); err != nil {
			return p, nil, err
		}
		if err := errors.Join(checkHolds(old, p.Topics, s.Controls, known), checkTopics(p.Topics, known), checkPins(p.Topics, s.Controls.Pins)); err != nil {
			return p, nil, err
		}
		for _, t := range p.Topics {
			// Else a topic of another repo that waits for it would take it for landed.
			if s.Runs[t.ID].State == "merged" && !slices.ContainsFunc(old, func(o Topic) bool { return o.ID == t.ID }) {
				return p, nil, fmt.Errorf("topic %q has landed before: give new work a new id", t.ID)
			}
		}
	}
	if c.Subagents != nil {
		p.Subagents = append([]Subagent{}, *c.Subagents...)
		for _, a := range p.Subagents {
			if a.ID == "" || !known[a.ParentID] {
				return p, nil, fmt.Errorf("subagent %q: needs an id and the id of a listed agent as parentId", a.ID)
			}
			if err := short("subagent "+a.ID, a.Title, a.Status); err != nil {
				return p, nil, err
			}
		}
	}
	if c.Decisions != nil {
		p.Decisions = append([]Decision{}, *c.Decisions...)
		for _, d := range p.Decisions {
			if !slug.MatchString(d.ID) || d.Title == "" || len(d.Options) < 2 || len(d.Options) > 4 {
				return p, nil, fmt.Errorf("decision %q: needs a lowercase-dashed id, a title and 2 to 4 options", d.ID)
			}
			if err := short("decision "+d.ID, append([]string{d.Title, d.Detail}, d.Options...)...); err != nil {
				return p, nil, err
			}
		}
	}
	open := map[string]bool{}
	for _, r := range s.Controls.Requests {
		open[r.ID] = true
	}
	for _, id := range c.Done {
		if !open[id] {
			return p, nil, fmt.Errorf("no open request %q", id)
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
			return p, nil, fmt.Errorf("summary for unknown agent %q", id)
		}
		if err := short("summary of "+id, *text); err != nil {
			return p, nil, err
		}
		summaries[id] = Summary{*text, now}
	}
	p.Summaries = summaries
	p.UpdatedAt = &now
	return p, c.Done, nil
}

var slug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// claim merges the worktrees the agent found for threads into the known ones.
func claim(old map[string]string, patch map[string]*string, known, linked map[string]bool) (map[string]string, error) {
	claims, owner := map[string]string{}, map[string]string{}
	for id, path := range old {
		if _, changed := patch[id]; known[id] && !changed {
			claims[id], owner[path] = path, id
		}
	}
	for id, path := range patch {
		if path == nil {
			continue
		}
		if !known[id] || strings.HasPrefix(id, orphan) || !linked[*path] {
			return nil, fmt.Errorf("worktree of %q: needs the id of a listed thread and the path of a listed worktree, not the main checkout", id)
		}
		if owner[*path] != "" {
			return nil, fmt.Errorf("worktree %q is already the one of %q: set that to null first", *path, owner[*path])
		}
		claims[id], owner[*path] = *path, id
	}
	return claims, nil
}

// useThreads copies topics and names a claimed worktree by its thread. An agent can only be in one place.
func useThreads(topics []Topic, claims map[string]string) ([]Topic, error) {
	thread, owner := map[string]string{}, map[string]string{}
	for id, path := range claims {
		thread[orphan+path] = id
	}
	topics = slices.Clone(topics)
	var err error
	for i, t := range topics {
		members := slices.Clone(t.Members)
		for j, m := range members {
			if id := thread[m]; id != "" {
				m, members[j] = id, id
			}
			if owner[m] != "" {
				err = fmt.Errorf("agent %q is in %q and %q", m, owner[m], t.ID)
			}
			owner[m] = t.ID
		}
		topics[i].Members = members
	}
	return topics, err
}

func checkTopics(topics []Topic, known map[string]bool) error {
	after := map[string]string{}
	for i, t := range topics {
		if !slug.MatchString(t.ID) {
			return fmt.Errorf("topic id %q: use lowercase words joined by dashes", t.ID)
		}
		if _, dup := after[t.ID]; dup {
			return fmt.Errorf("topic %q is listed twice", t.ID)
		}
		after[t.ID] = t.After
		if Remote(t.After) {
			if !ref.MatchString(t.After) {
				return fmt.Errorf("topic %q: after is the id of a topic here, or owner/repo:topic-id", t.ID)
			}
			after[t.ID] = "" // CheckLinks follows it
		}
		if t.Title == "" || t.Target == "" || len(t.Members) == 0 {
			return fmt.Errorf("topic %q: title, target and members are required", t.ID)
		}
		if t.Branch == "" {
			topics[i].Branch = "integration/" + t.ID
		} else if !strings.HasPrefix(t.Branch, "integration/") {
			return fmt.Errorf("topic %q: the branch must start with integration/", t.ID)
		}
		if err := short("topic "+t.ID, t.Title, t.Branch, t.Target, t.Why); err != nil {
			return err
		}
		for _, m := range t.Members {
			if !known[m] {
				return fmt.Errorf("topic %q: unknown agent %q", t.ID, m)
			}
		}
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

// checkHolds keeps a held topic in the plan, so its work cannot land under another name.
func checkHolds(old, topics []Topic, c Controls, known map[string]bool) error {
	for _, t := range old {
		if !c.Holds[t.ID] {
			continue
		}
		i := slices.IndexFunc(topics, func(n Topic) bool { return n.ID == t.ID })
		for _, m := range t.Members {
			if to, pinned := c.Pins[m]; !known[m] || pinned && to != t.ID {
				continue // gone, or moved by the user
			}
			if i < 0 || !slices.Contains(topics[i].Members, m) {
				return fmt.Errorf("topic %q is on hold: keep it and agent %q in it until the user releases it", t.ID, m)
			}
		}
		if i >= 0 && topics[i].Target != t.Target {
			return fmt.Errorf("topic %q is on hold: its target cannot change", t.ID)
		}
	}
	return nil
}

// checkPins holds the agent to where the user put a worktree.
func checkPins(topics []Topic, pins map[string]string) error {
	for _, t := range topics {
		for _, m := range t.Members {
			want, pinned := pins[m]
			if pinned && want == "" && len(t.Members) > 1 {
				return fmt.Errorf("the user wants agent %q in a topic of its own", m)
			}
			if pinned && want != "" && want != t.ID {
				return fmt.Errorf("the user put agent %q in topic %q", m, want)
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
func Brief(s Snapshot, others []Other) any {
	type agent struct {
		ID       string   `json:"id"`
		Title    string   `json:"title"`
		Status   string   `json:"status"`
		NeedsYou bool     `json:"needsYou,omitempty"`
		Asks     string   `json:"asks,omitempty"`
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
		b := agent{ID: a.ID, Title: a.Title, Status: a.Status, NeedsYou: a.NeedsYou, Asks: a.Asks, Activity: a.Activity, Shared: a.SharedCheckout}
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
		"controls": s.Controls, "runs": s.Runs, "links": s.Links, "linked": s.Linked, "others": others, "settings": s.Settings,
	}
}
