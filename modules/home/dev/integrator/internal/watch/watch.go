// Package watch refreshes the snapshot.
package watch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/state"
	"github.com/DSestu/NixConfig/integrator/internal/t3"
)

const (
	// Each t3 call costs about 0.4 s of CPU, so refresh slowly unless someone looks.
	Interval     = 8 * time.Second
	idleInterval = 30 * time.Second
	detailEvery  = time.Minute // a running thread changes all the time
	scanEvery    = 30 * time.Second
	parallel     = 4
	messages     = 10 // enough to reach the latest assistant message
)

// Config is what the watcher reads from and writes to.
type Config struct {
	Repo, Root, DefaultRef, StateDir string
	Thread                           string // the integrator agent's own thread, "" if none

	T3        t3.Client
	Worktrees func(ctx context.Context) ([]git.Worktree, error)
	Scan      func(ctx context.Context, w git.Worktree) git.Worktree
	Predict   func(ctx context.Context, w []git.Worktree) ([]git.Overlap, error)
	Tip       func(ctx context.Context, branch string) string
	Ancestor  func(ctx context.Context, a, b string) (bool, error)
	Now       func() time.Time
}

type cached struct {
	listed      t3.Thread // as listed when shown
	shownAt     time.Time
	detail      t3.Detail
	lastMessage string
}

// Watcher holds the current snapshot.
type Watcher struct {
	cfg Config

	// Owned by Tick.
	threads   []t3.Thread
	details   map[string]cached
	worktrees []git.Worktree
	scans     map[string]git.Worktree
	seenAt    *time.Time
	t3Error   string
	seeded    bool
	published []byte
	contained map[string]bool // answers of Ancestor, which never change
	waker     waker

	mu      sync.Mutex
	current state.Snapshot
	subs    map[chan state.Snapshot]bool
	kick    chan struct{} // wakes Run when the first viewer arrives
}

// New loads the stored history and returns a watcher with an empty snapshot.
func New(cfg Config) (*Watcher, error) {
	history, err := state.ReadHistory(filepath.Join(cfg.StateDir, "events.jsonl"))
	if err != nil {
		return nil, err
	}
	return &Watcher{
		cfg: cfg, details: map[string]cached{}, contained: map[string]bool{}, scans: map[string]git.Worktree{},
		subs: map[chan state.Snapshot]bool{}, kick: make(chan struct{}, 1),
		current: state.Snapshot{
			Repo: cfg.Repo, Root: cfg.Root, DefaultBranch: git.BranchName(cfg.DefaultRef),
			Agents: []state.Agent{}, History: history, Overlaps: []git.Overlap{}, Plan: state.EmptyPlan(),
			Runs: map[string]state.Run{}, Links: map[string]state.Link{}, Glance: state.Glance{Also: []state.Doing{}, Blocked: []state.Block{}, Ready: []string{}},
		},
	}, nil
}

// Run ticks until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		w.Tick(ctx)
		wait := idleInterval
		if w.watched() {
			wait = Interval
		}
		select {
		case <-ctx.Done():
			return
		case <-w.kick:
		case <-time.After(wait):
		}
	}
}

func (w *Watcher) watched() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.subs) > 0
}

// Tick refreshes once. It must not be called concurrently.
func (w *Watcher) Tick(ctx context.Context) {
	w.readThreads(ctx)
	w.readWorktrees(ctx)
	// Commands killed by a shutdown are not news.
	if ctx.Err() == nil {
		w.publish(ctx)
	}
}

// Clicked shows what the user just decided at once, because a full refresh can take
// many seconds, and then starts one.
func (w *Watcher) Clicked() {
	w.mu.Lock()
	c, err := state.ReadControls(w.cfg.StateDir)
	if err != nil {
		log.Print(err)
	} else if !w.current.GeneratedAt.IsZero() {
		next := w.current
		next.Controls = c
		w.send(next)
	}
	w.mu.Unlock()
	w.Kick()
}

// Kick makes Run refresh now.
func (w *Watcher) Kick() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

func each[T any](items []T, f func(T)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, parallel)
	for _, item := range items {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			f(item)
		})
	}
	wg.Wait()
}

func (w *Watcher) readThreads(ctx context.Context) {
	threads, err := w.cfg.T3.List(ctx, w.cfg.Root)
	if err != nil {
		w.t3Error = err.Error()
		return
	}
	now := w.cfg.Now()
	w.threads, w.t3Error, w.seenAt = threads, "", &now

	watched, orphans, lookups := w.watched(), w.orphans(), 0
	var stale []t3.Thread
	listed := map[string]bool{}
	for _, t := range threads {
		listed[t.ThreadID] = true
		c, ok := w.details[t.ThreadID]
		switch {
		case t.Settled:
			// Settled threads only matter to name a worktree nobody else claims.
			if !ok && orphans && lookups < parallel {
				lookups++
				stale = append(stale, t)
			}
		// A short turn can end between two looks: only the time tells.
		case !ok, c.listed.Status != t.Status, c.listed.WaitingForInput != t.WaitingForInput,
			c.listed.UpdatedAt != t.UpdatedAt && !(state.Agent{Status: t.Status}).Busy(),
			watched && c.listed.UpdatedAt != t.UpdatedAt && now.Sub(c.shownAt) >= detailEvery:
			stale = append(stale, t)
		}
	}
	for id := range w.details {
		if !listed[id] {
			delete(w.details, id)
		}
	}
	var mu sync.Mutex
	each(stale, func(t t3.Thread) {
		d, err := w.cfg.T3.Show(ctx, t.ThreadID, messages)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("thread %s: %v", t.ThreadID, err) // retried next tick
			}
			return
		}
		last := ""
		for _, m := range slices.Backward(d.Messages) {
			if m.Role == "assistant" && m.Text != "" {
				last = m.Text
				break
			}
		}
		d.Messages = nil
		mu.Lock()
		defer mu.Unlock()
		if last == "" {
			last = w.details[t.ThreadID].lastMessage
		}
		w.details[t.ThreadID] = cached{t, now, d, last}
	})
}

// orphans reports whether a linked worktree has no known thread.
func (w *Watcher) orphans() bool {
	claimed := map[string]bool{}
	for _, c := range w.details {
		claimed[real(c.detail.WorktreePath)] = true
	}
	for i, wt := range w.worktrees {
		if i > 0 && !claimed[wt.Path] {
			return true
		}
	}
	return false
}

// real resolves symlinks so that T3 and Git paths compare equal.
func real(path string) string {
	if path == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return filepath.Clean(path)
}

func (w *Watcher) joinInput() []state.Thread {
	out := []state.Thread{}
	for _, t := range w.threads {
		c, ok := w.details[t.ThreadID]
		c.detail.WorktreePath = real(c.detail.WorktreePath)
		out = append(out, state.Thread{Thread: t, Shown: ok, Detail: c.detail, LastMessage: c.lastMessage})
	}
	return out
}

func (w *Watcher) readWorktrees(ctx context.Context) {
	list, err := w.cfg.Worktrees(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("worktrees: %v", err)
		}
		return
	}
	// The main checkout is only shown, so only scanned, when a thread works there.
	mainUsed := false
	for _, t := range w.joinInput() {
		if t.Shown && (t.Detail.WorktreePath == "" || len(list) > 0 && t.Detail.WorktreePath == list[0].Path) {
			mainUsed = true
		}
	}
	now := w.cfg.Now()
	var due []git.Worktree
	for i, wt := range list {
		if i == 0 && !mainUsed {
			continue
		}
		if old, ok := w.scans[wt.Path]; !ok || now.Sub(old.ScannedAt) >= scanEvery {
			due = append(due, wt)
		}
	}
	var mu sync.Mutex
	each(due, func(wt git.Worktree) {
		got := w.cfg.Scan(ctx, wt)
		got.ScannedAt = now
		mu.Lock()
		defer mu.Unlock()
		w.scans[wt.Path] = got
	})

	paths := map[string]bool{}
	for i, wt := range list {
		paths[wt.Path] = true
		// Branch and HEAD state come from the cheap list, on every tick.
		if s, ok := w.scans[wt.Path]; ok {
			s.Head, s.Branch, s.Detached = wt.Head, wt.Branch, wt.Detached
			list[i] = s
		}
	}
	for p := range w.scans {
		if !paths[p] {
			delete(w.scans, p)
		}
	}
	w.worktrees = list
}

// predict compares the worktrees that hold unlanded work of an agent that is not settled.
func (w *Watcher) predict(ctx context.Context, next *state.Snapshot) {
	live := map[string]bool{}
	for _, a := range next.Agents {
		if a.Worktree != nil && !a.Settled {
			live[a.Worktree.Path] = true
		}
	}
	var candidates []git.Worktree
	for _, wt := range w.worktrees {
		if live[wt.Path] && wt.Error == "" && wt.Head != "" && len(wt.Files) > 0 {
			candidates = append(candidates, wt)
		}
	}
	overlaps, err := w.cfg.Predict(ctx, candidates)
	next.PredictError = ""
	if err != nil {
		next.PredictError = err.Error()
	}
	if overlaps != nil {
		next.Overlaps = overlaps
	}
}

// readRuns loads what the user and the commands stored, and checks it against Git.
func (w *Watcher) readRuns(ctx context.Context, next *state.Snapshot) {
	var err1, err2, err3 error
	next.Controls, err1 = state.ReadControls(w.cfg.StateDir)
	next.Runs, err2 = state.ReadRuns(w.cfg.StateDir)
	next.Settings, err3 = state.ReadSettings(w.cfg.StateDir)
	if err := errors.Join(err1, err2, err3); err != nil {
		log.Print(err)
	}
	next.Links = map[string]state.Link{}
	heads := map[string]string{}
	for _, a := range next.Agents {
		if a.Worktree != nil && !a.SharedCheckout {
			heads[a.ID] = a.Worktree.Head
		}
	}
	for _, t := range next.Plan.Topics {
		r, ok := next.Runs[t.ID]
		if !ok || r.State == "merged" {
			continue
		}
		tip := w.cfg.Tip(ctx, r.Branch)
		if tip == "" {
			continue
		}
		l := state.Link{Merged: []string{}, Synced: []string{}}
		for _, m := range t.Members {
			if heads[m] == "" {
				continue
			}
			if w.contains(ctx, tip, heads[m]) {
				l.Merged = append(l.Merged, m)
			}
			if w.contains(ctx, heads[m], tip) {
				l.Synced = append(l.Synced, m)
			}
		}
		next.Links[t.ID] = l
	}
}

func (w *Watcher) contains(ctx context.Context, whole, part string) bool {
	key := part + " " + whole
	if v, ok := w.contained[key]; ok {
		return v
	}
	v, err := w.cfg.Ancestor(ctx, part, whole)
	if err != nil {
		return false // asked again next time
	}
	if len(w.contained) > 5000 {
		clear(w.contained)
	}
	w.contained[key] = v
	return v
}

func (w *Watcher) publish(ctx context.Context) {
	prev := w.Current()
	next := prev
	next.GeneratedAt = time.Time{}
	next.T3SeenAt, next.T3Error = w.seenAt, w.t3Error
	if plan, err := state.ReadPlan(filepath.Join(w.cfg.StateDir, "plan.json")); err != nil {
		log.Print(err)
	} else {
		next.Plan = plan
	}
	next.Agents = state.Join(w.joinInput(), w.worktrees, next.Plan.Worktrees)
	for i := range next.Agents {
		next.Agents[i].Integrator = w.cfg.Thread != "" && next.Agents[i].ThreadID == w.cfg.Thread
	}
	w.predict(ctx, &next)
	w.readRuns(ctx, &next)
	if ctx.Err() != nil {
		return
	}
	doing, err := state.ReadDoing(w.cfg.StateDir)
	if err != nil {
		log.Print(err)
	}
	defer func() { w.wake(ctx, w.Current(), doing) }()
	next.Glance = state.Look(next, doing, maps.Clone(w.waker.news))

	same, err := json.Marshal(next)
	if err != nil {
		log.Print(err)
		return
	}
	if bytes.Equal(same, w.published) {
		return
	}
	next.GeneratedAt = w.cfg.Now()
	// Commands add to the history as well.
	if history, err := state.ReadHistory(filepath.Join(w.cfg.StateDir, "events.jsonl")); err == nil {
		prev.History = history
	}
	var events []state.Event
	if w.seeded {
		events = state.Diff(prev, next)
	}
	next.History = state.Prepend(prev.History, events)
	w.seeded = true
	// The comparison must include the history it just gained.
	c := next
	c.GeneratedAt = time.Time{}
	w.published, _ = json.Marshal(c)

	if err := state.AppendEvents(filepath.Join(w.cfg.StateDir, "events.jsonl"), events); err != nil {
		log.Print(err)
	}
	if err := state.WriteJSON(filepath.Join(w.cfg.StateDir, "state.json"), next); err != nil {
		log.Print(err)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	// A click since readRuns must not disappear from the page again.
	if c, err := state.ReadControls(w.cfg.StateDir); err == nil {
		next.Controls = c
	}
	w.send(next)
}

// send makes next the current snapshot. The caller holds w.mu.
func (w *Watcher) send(next state.Snapshot) {
	w.current = next
	for ch := range w.subs {
		// Latest value wins: drop what the subscriber has not read.
		select {
		case <-ch:
		default:
		}
		ch <- next
	}
}

// Current returns the last published snapshot. Do not modify it.
func (w *Watcher) Current() state.Snapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.current
}

// Subscribe delivers the current snapshot, if any, then each new one.
// The channel is never closed; call cancel when done.
func (w *Watcher) Subscribe() (<-chan state.Snapshot, func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ch := make(chan state.Snapshot, 1)
	if !w.current.GeneratedAt.IsZero() {
		ch <- w.current
	}
	w.subs[ch] = true
	if len(w.subs) == 1 {
		w.Kick()
	}
	return ch, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.subs, ch)
	}
}
