package watch

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

const (
	gather  = time.Minute     // events this close together make one message
	wakeGap = 3 * time.Minute // a conflict can come and go while an agent types
)

// waker tells the integrator agent when there is something new to plan.
type waker struct {
	seen    map[string]bool // what the agent was told, or found when it started
	since   time.Time       // first unannounced event, zero if none
	last    time.Time
	workers int
	clashes int
}

func planned(s state.Snapshot) map[string]bool {
	keys := map[string]bool{}
	for _, a := range s.Agents {
		if a.Worktree != nil && !a.SharedCheckout && !a.Integrator && a.Open() {
			keys["worktree:"+a.Worktree.Path] = true
		}
	}
	for _, o := range s.Overlaps {
		if o.Conflict {
			keys["conflict:"+o.A+"\x00"+o.B] = true
		}
	}
	return keys
}

// wake sends at most one message for all the news since the last one. The text holds no
// thread or branch names: those are written by other agents.
func (w *Watcher) wake(ctx context.Context, s state.Snapshot) {
	if w.cfg.Thread == "" || s.T3SeenAt == nil || s.T3Error != "" {
		return
	}
	k, now, keys := &w.waker, w.cfg.Now(), planned(s)
	if k.seen == nil {
		k.seen = keys // the agent plans what is there when it starts the program
		return
	}
	for key := range keys {
		if k.seen[key] {
			continue
		}
		if k.since.IsZero() {
			k.since = now
		}
		if strings.HasPrefix(key, "conflict:") {
			k.clashes++
		} else {
			k.workers++
		}
	}
	k.seen = keys
	if k.since.IsZero() || now.Sub(k.since) < gather || now.Sub(k.last) < wakeGap {
		return
	}
	var self *state.Agent
	for i := range s.Agents {
		if s.Agents[i].Integrator {
			self = &s.Agents[i]
		}
	}
	// A thread with an open question would take the message as its answer; a busy one would
	// queue a turn per message; a settled one was closed by the user. The news is kept.
	if self == nil || self.Settled || self.NeedsYou || self.Busy() {
		return
	}
	k.last = now // also after a failure, so a broken T3 is not hammered
	msg := fmt.Sprintf("Automatic message from the integrator program: %d new worktree(s), %d new conflict(s). "+
		"Follow \"When woken\" in the sestu-integrator skill.", k.workers, k.clashes)
	if err := w.cfg.T3.Send(ctx, w.cfg.Thread, msg); err != nil {
		log.Printf("wake: %v", err)
		return
	}
	k.since, k.workers, k.clashes = time.Time{}, 0, 0
}
