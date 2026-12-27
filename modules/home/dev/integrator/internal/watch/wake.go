package watch

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

const (
	gather  = time.Minute      // events this close together make one message
	wakeGap = 3 * time.Minute  // a conflict can come and go while an agent types
	late    = 10 * time.Minute // after this, a worker did not follow a request to take in a branch
	nudge   = 30 * time.Minute // between reminders of finished work that nobody lands
	nudges  = 3                // then the integrator has its reasons
)

// kinds of news, in the order they are told.
var kinds = []struct{ key, text string }{
	{"request", "%d request(s) from the user"},
	{"worktree", "%d new worktree(s)"},
	{"untold", "%d working agent(s) that do not know the test rules"},
	{"conflict", "%d new conflict(s)"},
	{"finished", "%d finished agent(s)"},
	{"late", "%d agent(s) that did not take in their branch"},
	{"linked", "%d topic(s) of another repo that landed"},
	{"gone", "%d topic(s) of another repo that are gone, though a topic here waits for them"},
	{"stuck", "%d finished agent(s) whose work nobody lands"},
}

// waker tells the integrator agent when there is something to do.
type waker struct {
	seen  map[string]bool // what the agent was told, or found when it started
	busy  map[string]bool // agents that were in a turn
	news  map[string]int  // by kind, not told yet
	since time.Time       // first unannounced event, zero if none
	last  time.Time
}

func facts(s state.Snapshot, now time.Time) map[string]bool {
	keys := map[string]bool{}
	for _, a := range s.Agents {
		if a.Worktree != nil && !a.SharedCheckout && !a.Integrator && a.Open() {
			keys["worktree:"+a.Worktree.Path] = true
			if a.Busy() && !slices.Contains(s.Settings.Told, a.ID) {
				keys["untold:"+a.ID] = true
			}
		}
	}
	for _, o := range s.Overlaps {
		if o.Conflict {
			keys["conflict:"+o.A+"\x00"+o.B] = true
		}
	}
	for _, r := range s.Controls.Requests {
		keys["request:"+r.ID] = true
	}
	busy := map[string]bool{}
	for _, a := range s.Agents {
		busy[a.ID] = a.Busy()
	}
	for _, t := range s.Plan.Topics {
		if s.Runs[t.ID].State != "merged" {
			switch s.Linked[t.After].State {
			case "merged":
				keys["linked:"+t.ID+" "+t.After] = true
			case "gone":
				keys["gone:"+t.ID+" "+t.After] = true
			}
		}
		for agent, at := range s.Runs[t.ID].Sync {
			// Ten minutes of work, not of waiting for the user or being finished.
			if busy[agent] && slices.Contains(t.Members, agent) && now.Sub(at) > late && !slices.Contains(s.Links[t.ID].Synced, agent) {
				keys[fmt.Sprintf("late:%s %s %d", t.ID, agent, at.Unix())] = true
			}
		}
	}
	return keys
}

// wake sends at most one message for all the news since the last one. The text holds no
// thread or branch names: those are written by other agents.
func (w *Watcher) wake(ctx context.Context, s state.Snapshot, doing map[int]state.Doing) {
	if w.cfg.Thread == "" || s.T3SeenAt == nil || s.T3Error != "" {
		return
	}
	k, now := &w.waker, w.cfg.Now()
	keys, busy := facts(s, now), map[string]bool{}
	// A running landing or subagent wakes the integrator when it ends.
	if len(doing) == 0 && slices.ContainsFunc(s.Agents, func(a state.Agent) bool { return a.Integrator && !a.Busy() }) {
		for _, a := range state.Ready(s, doing) {
			if at := a.Since(); !at.IsZero() && now.Sub(at) > late {
				if n := int((now.Sub(at) - late) / nudge); n < nudges {
					keys[fmt.Sprintf("stuck:%s %s %d", a.ID, a.Worktree.Head, n)] = true
				}
			}
		}
	}
	first := k.seen == nil
	if first {
		k.news = map[string]int{}
	}
	tell := func(kind string) {
		k.news[kind]++
		if k.since.IsZero() {
			k.since = now
		}
	}
	for key := range keys {
		kind, _, _ := strings.Cut(key, ":")
		// The agent plans what is there when it starts the program, but a click from
		// before a restart must not get lost, nor work that finished meanwhile.
		if !k.seen[key] && (!first || kind == "request" || kind == "stuck" || kind == "linked") {
			tell(kind)
		}
	}
	var self *state.Agent
	for i, a := range s.Agents {
		if a.Integrator {
			self = &s.Agents[i]
			continue
		}
		busy[a.ID] = a.Busy()
		if k.busy[a.ID] && !a.Busy() && a.Worktree != nil && !a.SharedCheckout {
			tell("finished")
		}
	}
	k.seen, k.busy = keys, busy
	// The user expects an answer to a click; the rest can wait and gather.
	hurry := k.news["request"] > 0
	if k.since.IsZero() || !hurry && (now.Sub(k.since) < gather || now.Sub(k.last) < wakeGap) {
		return
	}
	// A thread with an open question would take the message as its answer; one in a turn would
	// queue a turn per message; a settled one was closed by the user. The news is kept.
	// "waiting" means that only its background work runs: a message starts a turn beside it.
	if self == nil || self.Settled || self.NeedsYou || self.Busy() && self.Status != "waiting" || now.Sub(k.last) < Interval {
		return
	}
	k.last = now // also after a failure, so a broken T3 is not hammered
	var parts []string
	for _, kind := range kinds {
		if n := k.news[kind.key]; n > 0 {
			parts = append(parts, fmt.Sprintf(kind.text, n))
		}
	}
	msg := "Automatic message from the integrator program: " + strings.Join(parts, ", ") +
		`. Follow "When woken" in the sestu-integrator skill.`
	if err := w.cfg.T3.Send(ctx, w.cfg.Thread, msg); err != nil {
		log.Printf("wake: %v", err)
		return
	}
	k.since, k.news = time.Time{}, map[string]int{}
}
