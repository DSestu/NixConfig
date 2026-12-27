package state

import (
	"slices"
)

// Glance is what the integrator does now, what comes next and what is stuck. It is worked out
// from recorded facts. It holds kinds, ids and start times; the page makes the sentences.
type Glance struct {
	Now     Now     `json:"now"`
	Next    *Next   `json:"next"`
	Blocked []Block `json:"blocked"` // one per topic, those waiting for the user first
}

// Now is the integrator's current state.
type Now struct {
	Kind   string         `json:"kind"`   // stopped, you, command, thinking, soon or idle
	Reason string         `json:"reason"` // stopped: t3, missing or settled. idle: you, blocked, working or nothing
	Doing  *Doing         `json:"doing"`
	News   map[string]int `json:"news"`  // what it is about to be told, by kind
	Count  int            `json:"count"` // agents at work, when idle
}

// Next is the step that follows for a topic.
type Next struct {
	Action string `json:"action"` // merge, test, land or wait
	Topic  string `json:"topic"`
	Agent  string `json:"agent"` // whom it waits for
}

// Block is why a topic cannot go on.
type Block struct {
	Kind  string   `json:"kind"` // hold, you, conflict, failed, uncommitted, after or pr
	Topic string   `json:"topic"`
	Agent string   `json:"agent"`
	After string   `json:"after"`
	Files []string `json:"files"`
}

// Look works out the glance. news is what waits to be told to the integrator agent.
func Look(s Snapshot, doing map[int]Doing, news map[string]int) Glance {
	byID := map[string]Agent{}
	var self *Agent
	working := 0
	for i, a := range s.Agents {
		byID[a.ID] = a
		if a.Integrator {
			self = &s.Agents[i]
		} else if a.Busy() {
			working++
		}
	}
	var current *Doing
	for _, d := range doing {
		// Newest first, but a command that waits for its turn says less than one that runs.
		if q := d.Step == "queue"; current == nil || (current.Step == "queue") && !q || q == (current.Step == "queue") && d.At.After(current.At) {
			current = &d
		}
	}

	g := Glance{Blocked: []Block{}}
	best := -1
	for _, t := range s.Plan.Topics {
		run := s.Runs[t.ID]
		members := []Agent{}
		for _, id := range t.Members {
			if a, ok := byID[id]; ok && !a.Settled {
				members = append(members, a)
			}
		}
		if run.State == "merged" || len(members) == 0 {
			continue
		}
		var now string
		if current != nil && current.Topic == t.ID {
			now = current.Command
		}
		if b, ok := blocked(s, t, run, members, now); ok {
			g.Blocked = append(g.Blocked, b)
			continue
		}
		if next, rank := step(s, t, run, members, now); rank > best {
			g.Next, best = next, rank
		}
	}
	slices.SortStableFunc(g.Blocked, func(a, b Block) int { return forUser(b) - forUser(a) })

	n := &g.Now
	switch {
	case s.T3Error != "" || s.T3SeenAt == nil:
		n.Kind, n.Reason = "stopped", "t3"
	case self == nil:
		n.Kind, n.Reason = "stopped", "missing"
	case self.Settled:
		n.Kind, n.Reason = "stopped", "settled"
	case self.NeedsYou:
		n.Kind = "you"
	case current != nil:
		n.Kind, n.Doing = "command", current
	case self.Busy():
		n.Kind = "thinking"
	case len(news) > 0:
		n.Kind, n.News = "soon", news
	default:
		n.Kind, n.Count = "idle", working
		switch {
		case self.Asks != "":
			n.Reason = "you"
		case len(g.Blocked) > 0:
			n.Reason = "blocked"
		case working > 0:
			n.Reason = "working"
		default:
			n.Reason = "nothing"
		}
	}
	return g
}

func forUser(b Block) int {
	if b.Kind == "you" || b.Kind == "hold" {
		return 1
	}
	return 0
}

func blocked(s Snapshot, t Topic, run Run, members []Agent, now string) (Block, bool) {
	b := Block{Topic: t.ID, Files: []string{}}
	if s.Controls.Holds[t.ID] {
		b.Kind = "hold"
		return b, true
	}
	for _, d := range s.Plan.Decisions {
		if d.Topic == t.ID && !slices.ContainsFunc(s.Controls.Requests, func(r Request) bool { return r.Decision == d.ID }) {
			b.Kind = "you"
			return b, true
		}
	}
	for _, a := range members {
		if a.NeedsYou || a.Asks != "" {
			b.Kind, b.Agent = "you", a.ID
			return b, true
		}
	}
	if now != "" {
		return b, false
	}
	if run.Conflict != nil {
		b.Kind, b.Files = "conflict", append(b.Files, run.Conflict.Files...)
		return b, true
	}
	if run.Test != nil && !run.Test.OK {
		b.Kind = "failed"
		return b, true
	}
	for _, a := range members {
		if w := own(a); w != nil && !a.Busy() && slices.ContainsFunc(w.Files, uncommitted) {
			b.Kind, b.Agent = "uncommitted", a.ID
			return b, true
		}
	}
	if t.After != "" && s.Runs[t.After].State != "merged" {
		b.Kind, b.After = "after", t.After
		return b, true
	}
	if run.State == "open" {
		b.Kind = "pr"
		return b, true
	}
	return b, false
}

// step is what comes next for a topic that is not blocked, and how close to landing that is.
func step(s Snapshot, t Topic, run Run, members []Agent, now string) (*Next, int) {
	merged := s.Links[t.ID].Merged
	n := &Next{Topic: t.ID}
	in := 0
	for _, a := range members {
		w := own(a)
		if slices.Contains(merged, a.ID) {
			in++
		} else if w != nil && w.Ahead > 0 && !a.Busy() {
			n.Action = "merge"
		}
		if n.Agent == "" && a.Busy() {
			n.Agent = a.ID
		}
	}
	switch {
	case now == "land" || now == "blame":
		return nil, -1
	case now == "test":
		n.Action = "land"
	case now == "merge" || now == "sync":
		n.Action = "test"
		if n.Agent != "" {
			n.Action = "wait"
		}
	case n.Action == "merge":
	case n.Agent != "" || in < len(members):
		n.Action = "wait"
	// shortcut: a result from before the last merge counts until the next run, compare trees if that misleads.
	case run.Test == nil:
		n.Action = "test"
	default:
		n.Action = "land"
	}
	if n.Action != "wait" {
		n.Agent = ""
	} else if n.Agent == "" {
		return nil, -1 // nobody works on it and there is nothing to merge
	}
	return n, slices.Index([]string{"wait", "merge", "test", "land"}, n.Action)
}
