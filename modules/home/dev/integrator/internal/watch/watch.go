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
	"strings"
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
	askEvery     = 5 * time.Minute // for GitHub, about a PR in another repo
	messages     = 10              // enough to reach the latest assistant message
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
	Merged    func(ctx context.Context, l state.Linked) (bool, error) // asks GitHub about its PR
	Viewed    func() bool                                             // somebody looks at the page
	Repos     func() int                                              // how many are watched, this one included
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
	contained map[string]bool      // answers of Ancestor, which never change
	merged    map[string]bool      // PRs of other repos known to be merged
	asked     map[string]time.Time // when the others were last looked at
	waker     waker

	mu      sync.Mutex
	current state.Snapshot
	kick    chan struct{} // wakes Run
}

// New loads the stored history and returns a watcher with an empty snapshot.
func New(cfg Config) (*Watcher, error) {
	history, err := state.ReadHistory(filepath.Join(cfg.StateDir, "events.jsonl"))
	if err != nil {
		return nil, err
	}
	current := state.NewSnapshot(cfg.Repo, cfg.Root, git.BranchName(cfg.DefaultRef))
	current.History = history
	return &Watcher{
		cfg: cfg, details: map[string]cached{}, contained: map[string]bool{}, merged: map[string]bool{}, asked: map[string]time.Time{}, scans: map[string]git.Worktree{},
		kick: make(chan struct{}, 1), current: current,
	}, nil
}

// Run ticks until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		w.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-w.kick:
		case <-time.After(w.interval()):
		}
	}
}

// interval is short while somebody looks and there is something to see. Every look at T3 costs
// half a second of CPU, so with more repos each looks less often, and quiet ones rarely.
func (w *Watcher) interval() time.Duration {
	if !w.cfg.Viewed() {
		return idleInterval
	}
	repos := w.cfg.Repos()
	if repos < 2 || slices.ContainsFunc(w.Current().Agents, func(a state.Agent) bool {
		return !a.Settled && (a.Busy() || a.NeedsYou || a.Asks != "")
	}) {
		return min(max(Interval, time.Duration(repos)*3*time.Second), 14*time.Second)
	}
	return idleInterval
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
	threads = append(threads, w.guests(ctx, threads)...)
	now := w.cfg.Now()
	w.threads, w.t3Error, w.seenAt = threads, "", &now

	watched, orphans, lookups := w.cfg.Viewed(), w.orphans(), 0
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

// guests returns the threads of other projects that work in this repo.
func (w *Watcher) guests(ctx context.Context, own []t3.Thread) []t3.Thread {
	plan, err := state.ReadPlan(filepath.Join(w.cfg.StateDir, "plan.json"))
	if err != nil {
		return nil // publish reports it
	}
	var out []t3.Thread
	lists := map[string][]t3.Thread{}
	for id, home := range plan.Guests {
		is := func(t t3.Thread) bool { return t.ThreadID == id }
		if slices.ContainsFunc(own, is) {
			continue
		}
		list, ok := lists[home]
		if !ok {
			if list, err = w.cfg.T3.List(ctx, home); err != nil {
				log.Printf("guests from %s: %v", home, err)
				list = w.threads
			}
			lists[home] = list
		}
		if i := slices.IndexFunc(list, is); i >= 0 {
			out = append(out, list[i])
		}
	}
	slices.SortFunc(out, func(a, b t3.Thread) int { return strings.Compare(a.ThreadID, b.ThreadID) })
	return out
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

// readLinked looks at the topics of other repos that topics here wait for. A person may have
// merged such a PR, and its own integrator need not run, so GitHub has the last word.
func (w *Watcher) readLinked(ctx context.Context, next *state.Snapshot) {
	next.Linked = map[string]state.Linked{}
	for _, t := range next.Plan.Topics {
		if !state.Remote(t.After) || next.Runs[t.ID].State == "merged" {
			continue
		}
		l, err := state.ReadLinked(t.After)
		if err != nil {
			log.Print(err)
			continue // not known to have landed
		}
		if l.State == "open" && !w.merged[l.PR] && w.cfg.Now().Sub(w.asked[l.PR]) >= askEvery {
			w.asked[l.PR] = w.cfg.Now()
			if w.merged[l.PR], err = w.cfg.Merged(ctx, l); err != nil {
				log.Printf("%s: %v", t.After, err)
			}
		}
		if l.State == "open" && w.merged[l.PR] {
			l.State = "merged"
		}
		next.Linked[t.After] = l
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
		a := &next.Agents[i]
		a.Integrator = w.cfg.Thread != "" && a.ThreadID == w.cfg.Thread
		a.Guest = a.ThreadID != "" && next.Plan.Guests[a.ThreadID] != ""
	}
	// A guest whose worktree is gone has left.
	next.Agents = slices.DeleteFunc(next.Agents, func(a state.Agent) bool {
		return a.Guest && (a.Worktree == nil || a.Worktree.Path != next.Plan.Worktrees[a.ThreadID])
	})
	w.predict(ctx, &next)
	w.readRuns(ctx, &next)
	w.readLinked(ctx, &next)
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
	w.current = next
}

// Current returns the last published snapshot. Do not modify it.
func (w *Watcher) Current() state.Snapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.current
}
