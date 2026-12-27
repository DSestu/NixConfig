package web

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

const (
	poll  = 500 * time.Millisecond // only looks at file times
	renew = 5 * time.Second
)

// Hub knows all watched repos from what their watchers store.
type Hub struct {
	Kick func(pid int) // makes a watcher refresh; nil sends SIGUSR1

	mu      sync.Mutex
	repos   []*repo // by name
	version int     // counts changes, so that each viewer gets only what is new to it
	subs    map[chan struct{}]bool
	marked  time.Time
}

type repo struct {
	peer    state.Peer
	stamp   string // of the files it was read from
	snap    state.Snapshot
	body    json.RawMessage
	version int
}

// update is one message to the page. Changed holds what is new, Repos all that are watched.
type update struct {
	Repos   []string          `json:"repos"`
	Changed []json.RawMessage `json:"changed"`
}

func stamp(p state.Peer) string {
	s := fmt.Sprint(p.Alive, p.Run.PID)
	for _, name := range []string{"state.json", "controls.json"} {
		if st, err := os.Stat(filepath.Join(p.Dir, name)); err == nil {
			s += fmt.Sprint(" ", st.ModTime().UnixNano(), st.Size())
		}
	}
	return s
}

// Refresh reads what changed since the last time and tells the viewers.
func (h *Hub) Refresh() {
	h.mu.Lock()
	defer h.mu.Unlock()
	peers, err := state.Peers()
	if err != nil {
		log.Print(err)
		return
	}
	changed := false
	next := []*repo{}
	for _, p := range peers {
		var r *repo
		if i := slices.IndexFunc(h.repos, func(o *repo) bool { return o.peer.Run.Repo == p.Run.Repo }); i >= 0 {
			r = h.repos[i]
		}
		mark := stamp(p)
		if r != nil && r.stamp == mark {
			next = append(next, r)
			continue
		}
		if _, err := os.Stat(filepath.Join(p.Dir, "state.json")); err != nil {
			// It has just started. Keep what is on the page until it has looked around.
			if r != nil {
				r.peer = p
				next = append(next, r)
			}
			continue
		}
		snap, err := state.ReadSnapshot(p.Dir)
		if err == nil {
			// A click counts at once; the watcher itself needs many seconds for a full refresh.
			snap.Controls, err = state.ReadControls(p.Dir)
		}
		if err != nil {
			log.Printf("%s: %v", p.Run.Repo, err)
			snap, p.Alive = state.NewSnapshot(p.Run.Repo, p.Run.Root, ""), false
		}
		body, err := json.Marshal(struct {
			Alive    bool           `json:"alive"`
			Snapshot state.Snapshot `json:"snapshot"`
		}{p.Alive, snap})
		if err != nil {
			log.Printf("%s: %v", p.Run.Repo, err)
			continue
		}
		h.version++
		changed = true
		next = append(next, &repo{p, mark, snap, body, h.version})
	}
	changed = changed || len(next) != len(h.repos)
	h.repos = next
	if changed {
		h.tell()
	}
}

// tell wakes the viewers. The caller holds h.mu.
func (h *Hub) tell() {
	for ch := range h.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// since returns what a viewer that has seen everything up to version misses.
func (h *Hub) since(version int) (update, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	u := update{[]string{}, []json.RawMessage{}}
	for _, r := range h.repos {
		u.Repos = append(u.Repos, r.snap.Repo)
		if r.version > version {
			u.Changed = append(u.Changed, r.body)
		}
	}
	return u, h.version
}

// subscribe returns a channel that says when to call since again.
func (h *Hub) subscribe() (<-chan struct{}, func()) {
	h.Refresh()
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := make(chan struct{}, 1)
	ch <- struct{}{}
	if h.subs == nil {
		h.subs = map[chan struct{}]bool{}
	}
	h.subs[ch] = true
	if len(h.subs) == 1 {
		// They looked around slowly while nobody watched.
		h.mark()
		for _, r := range h.repos {
			h.kick(r.peer)
		}
	}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, ch)
	}
}

func (h *Hub) mark() {
	h.marked = time.Now()
	if err := state.MarkViewed(); err != nil {
		log.Print(err)
	}
}

func (h *Hub) kick(p state.Peer) {
	switch {
	case !p.Alive || p.Run.PID <= 1:
	case h.Kick != nil:
		h.Kick(p.Run.PID)
	default:
		_ = syscall.Kill(p.Run.PID, syscall.SIGUSR1)
	}
}

// Run keeps the viewers up to date until done is closed.
func (h *Hub) Run(done <-chan struct{}) {
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		h.mu.Lock()
		watched := len(h.subs) > 0
		if watched && time.Since(h.marked) > renew {
			h.mark()
		}
		h.mu.Unlock()
		if watched {
			h.Refresh()
		}
	}
}

// find returns a repo whose watcher runs. A name only ever selects from the list.
func (h *Hub) find(name string) (repo, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.repos {
		if r.snap.Repo == name && r.peer.Alive {
			return *r, true
		}
	}
	return repo{}, false
}
