package state

import (
	"slices"
	"strings"
	"time"
)

// Glance is what the integrator does now, what comes next and what is stuck. It is worked out
// from recorded facts. It holds kinds, ids and start times; the page makes the sentences.
type Glance struct {
	Now     Now      `json:"now"`
	Next    *Next    `json:"next"`
	Also    []Doing  `json:"also"`    // other commands that run beside Now.Doing
	Blocked []Block  `json:"blocked"` // one per topic, those waiting for the user first
	Ready   []string `json:"ready"`   // agents whose finished work waits to land
}

// Now is the integrator's current state.
type Now struct {
	Kind   string         `json:"kind"`   // stopped, you, command, thinking, soon, waiting (for its background work) or idle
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
	Kind  string   `json:"kind"` // hold, you, conflict, failed, uncommitted, after, gone (what it came after) or pr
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
	all, commands := []Doing{}, map[string]string{} // by topic
	for _, d := range doing {
		all = append(all, d)
		commands[d.Topic] = d.Command
	}
	// Newest first, but a command that waits for its turn says less than one that runs.
	slices.SortFunc(all, func(a, b Doing) int {
		if q := a.Step == "queue"; q != (b.Step == "queue") {
			if q {
				return 1
			}
			return -1
		}
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return strings.Compare(a.Topic, b.Topic)
	})

	g := Glance{Also: []Doing{}, Blocked: []Block{}, Ready: []string{}}
	for _, a := range Ready(s, doing) {
		g.Ready = append(g.Ready, a.ID)
	}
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
		now := commands[t.ID]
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
	case len(all) > 0:
		n.Kind, n.Doing, g.Also = "command", &all[0], all[1:]
	case self.Busy() && self.Status != "waiting":
		n.Kind = "thinking"
	case len(news) > 0:
		n.Kind, n.News = "soon", news
	case self.Status == "waiting":
		n.Kind = "waiting"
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

// Ready lists the agents whose finished, committed work could land but is in no running
// command. Work that waits for the user is not ready.
func Ready(s Snapshot, doing map[int]Doing) []Agent {
	out := []Agent{}
	for _, a := range s.Agents {
		w := own(a)
		if w == nil || a.Integrator || a.Settled || a.Busy() || a.NeedsYou || a.Asks != "" || w.Ahead == 0 || slices.ContainsFunc(w.Files, uncommitted) {
			continue
		}
		stop := false
		for _, t := range s.Plan.Topics {
			if !slices.Contains(t.Members, a.ID) {
				continue
			}
			run := s.Runs[t.ID]
			b, stuck := blocked(s, t, run, nil, "")
			// Another repo can take days, and its landing is news by itself.
			stop = run.State != "" || stuck && (forUser(b) > 0 || Remote(b.After))
			for _, d := range doing {
				stop = stop || d.Topic == t.ID
			}
		}
		if !stop {
			out = append(out, a)
		}
	}
	return out
}

// Since is when the agent last did something; zero when T3 does not say.
func (a Agent) Since() time.Time {
	t, _ := time.Parse(time.RFC3339, a.UpdatedAt)
	return t
}

// landed reports whether nothing has to land before a topic with this "after".
func (s Snapshot) landed(after string) bool {
	if Remote(after) {
		return s.Linked[after].State == "merged"
	}
	return after == "" || s.Runs[after].State == "merged"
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
	if !s.landed(t.After) {
		b.Kind, b.After = "after", t.After
		if s.Linked[t.After].State == "gone" {
			b.Kind = "gone"
		}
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
