// Package state joins threads and worktrees into a snapshot and stores it.
package state

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/t3"
)

// MaxHistory is how many events a snapshot carries.
const MaxHistory = 100

// Snapshot is what the page shows. Arrays are never null.
type Snapshot struct {
	Repo          string     `json:"repo"`
	Root          string     `json:"root"`
	DefaultBranch string     `json:"defaultBranch"`
	GeneratedAt   time.Time  `json:"generatedAt"`
	T3SeenAt      *time.Time `json:"t3SeenAt"` // null until T3 answered once
	T3Error       string     `json:"t3Error"`
	Agents        []Agent    `json:"agents"`
	History       []Event    `json:"history"` // newest first

	Overlaps     []git.Overlap `json:"overlaps"`
	PredictError string        `json:"predictError"`
	Plan         Plan          `json:"plan"`

	Controls Controls          `json:"controls"`
	Runs     map[string]Run    `json:"runs"`   // by topic id
	Links    map[string]Link   `json:"links"`  // by topic id
	Linked   map[string]Linked `json:"linked"` // topics of other repos, by how "after" names them
	Settings Settings          `json:"settings"`
	Glance   Glance            `json:"glance"`

	// Strangers holds, by thread id, the project of agents at home in other repos.
	Strangers map[string]string `json:"-"`
}

// NewSnapshot returns a snapshot of a repo nobody has looked at yet.
func NewSnapshot(repo, root, branch string) Snapshot {
	return Snapshot{
		Repo: repo, Root: root, DefaultBranch: branch,
		Agents: []Agent{}, History: []Event{}, Overlaps: []git.Overlap{}, Plan: EmptyPlan(),
		Controls: Controls{Holds: map[string]bool{}, ApproveSplits: map[string]bool{}, Pins: map[string]string{}, Requests: []Request{}},
		Runs:     map[string]Run{}, Links: map[string]Link{}, Linked: map[string]Linked{}, Glance: Glance{Also: []Doing{}, Blocked: []Block{}, Ready: []string{}},
	}
}

// Link says, from Git, which members are in the integration branch and which have taken it in.
type Link struct {
	Merged []string `json:"merged"`
	Synced []string `json:"synced"`
}

// Agent is one thread, or one worktree without a thread.
type Agent struct {
	ID             string        `json:"id"`
	ThreadID       string        `json:"threadId"`
	Title          string        `json:"title"`
	Link           string        `json:"link"`
	Status         string        `json:"status"`
	Provider       string        `json:"provider"`
	Model          string        `json:"model"`
	NeedsYou       bool          `json:"needsYou"`
	NeedsReason    string        `json:"needsReason"`
	Asks           string        `json:"asks"` // what it wants from the user, also when T3 does not see it as waiting
	Settled        bool          `json:"settled"`
	Activity       string        `json:"activity"`
	LastMessage    string        `json:"lastMessage"`
	StartedAt      string        `json:"startedAt"`
	UpdatedAt      string        `json:"updatedAt"`
	Worktree       *git.Worktree `json:"worktree"`
	SharedCheckout bool          `json:"sharedCheckout"`
	Integrator     bool          `json:"integrator"` // the thread that runs the integrator itself
	Guest          bool          `json:"guest"`      // its thread is at home in another repo
}

var busy = []string{"preparing", "queued", "starting", "running", "waiting"}

// Busy reports whether the agent is in the middle of a turn.
func (a Agent) Busy() bool { return slices.Contains(busy, a.Status) }

// Open reports whether the agent still matters: it works, waits, or left unlanded work.
func (a Agent) Open() bool {
	if a.Settled {
		return false
	}
	w := a.Worktree
	return a.NeedsYou || a.Busy() || w != nil && !a.SharedCheckout && (len(w.Files) > 0 || w.Ahead > 0 || w.Error != "")
}

// own is the worktree that belongs to this agent alone, or nil.
func own(a Agent) *git.Worktree {
	if a.SharedCheckout {
		return nil
	}
	return a.Worktree
}

func uncommitted(f git.File) bool { return f.Uncommitted }

// Event is one line of the history.
type Event struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	AgentID string    `json:"agentId"`
	Topic   string    `json:"topic,omitempty"`
	Title   string    `json:"title"`
	Text    string    `json:"text"`
}

// Thread is a listed thread with what Show said about it, if it was ever shown.
type Thread struct {
	t3.Thread
	Shown       bool
	Detail      t3.Detail // WorktreePath must be spelled as git spells it
	LastMessage string
}

// orphan starts the id of a worktree without a thread.
const orphan = "worktree:"

// Join builds the agents. worktrees[0] is the main checkout. claims holds, by thread id, the
// worktree an agent really works in when it made one that T3 does not know.
func Join(threads []Thread, worktrees []git.Worktree, claims map[string]string) []Agent {
	byPath := map[string]*git.Worktree{}
	for i := range worktrees {
		byPath[worktrees[i].Path] = &worktrees[i]
	}
	used := map[string]bool{}
	agents := []Agent{}
	for _, t := range threads {
		a := Agent{
			ID: t.ThreadID, ThreadID: t.ThreadID, Title: t.Title, Link: t.Link,
			Status: t.Status, Provider: t.ProviderInstanceID, Model: t.Model,
			Settled: t.Settled, StartedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
			Activity: activity(t.LastMessage), LastMessage: truncate(t.LastMessage, 4000),
		}
		if !t.Settled && !t.Detail.Archived {
			switch {
			case t.WaitingForInput:
				a.NeedsReason = "input"
			case t.Detail.PendingRequestCount > 0:
				a.NeedsReason = "request"
			case t.Status == "failed":
				a.NeedsReason = "failed"
			}
			a.NeedsYou = a.NeedsReason != ""
			// NeedsYou stays what T3 knows for sure: it also stops messages to the thread.
			if waits := a.NeedsReason == "input" || a.NeedsReason == "request"; waits || t.Status == "completed" || t.Status == "idle" {
				if a.Asks = asks(t.LastMessage); a.Asks == "" && waits {
					a.Asks = lastPart(t.LastMessage)
				}
			}
		}
		// Without Show the checkout is unknown, so none is claimed.
		if t.Shown && len(worktrees) > 0 {
			path := t.Detail.WorktreePath
			if path == "" {
				path = worktrees[0].Path
			}
			if own := claims[t.ThreadID]; byPath[own] != nil {
				path = own
			}
			a.SharedCheckout = path == worktrees[0].Path
			a.Worktree = byPath[path]
			used[path] = true
		}
		agents = append(agents, a)
	}
	for i := 1; i < len(worktrees); i++ {
		if w := &worktrees[i]; !used[w.Path] {
			agents = append(agents, Agent{ID: orphan + w.Path, Worktree: w})
		}
	}
	return agents
}

var marker = regexp.MustCompile("^(\\s*(#{1,6}\\s+|>\\s*|[-*+]\\s+(\\[[ xX]\\]\\s+)?|\\d+[.)]\\s+|\\*\\*|__|~~|`+))+")

func activity(msg string) string {
	for _, line := range strings.Split(msg, "\n") {
		line = strings.TrimSpace(line)
		// Code fences and horizontal rules say nothing.
		if strings.HasPrefix(line, "```") || strings.Trim(line, "-*_ ") == "" {
			continue
		}
		if line = strings.TrimSpace(marker.ReplaceAllString(line, "")); line != "" {
			return truncate(line, 200)
		}
	}
	return ""
}

func truncate(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

// Diff lists what changed between two snapshots, oldest first.
func Diff(prev, next Snapshot) []Event {
	var events []Event
	add := func(kind, id, title, text string) {
		events = append(events, Event{At: next.GeneratedAt, Kind: kind, AgentID: id, Title: title, Text: text})
	}
	if prev.T3Error == "" && next.T3Error != "" {
		add("t3_down", "", "", "T3 Code stopped answering")
	}
	if prev.T3Error != "" && next.T3Error == "" {
		add("t3_up", "", "", "T3 Code is answering again")
	}

	oldTrees, newTrees := trees(prev), trees(next)
	for _, a := range next.Agents {
		if w := a.Worktree; w != nil && w.Path != next.Root && oldTrees[w.Path] == nil && newTrees[w.Path] != nil {
			add("worktree_added", a.ID, name(a), "Worktree added: "+filepath.Base(w.Path))
			delete(newTrees, w.Path)
		}
	}
	newTrees = trees(next)
	for _, a := range prev.Agents {
		if w := a.Worktree; w != nil && w.Path != next.Root && newTrees[w.Path] == nil && oldTrees[w.Path] != nil {
			add("worktree_removed", a.ID, name(a), "Worktree removed: "+filepath.Base(w.Path))
			delete(oldTrees, w.Path)
		}
	}

	was, is := conflicts(prev), conflicts(next)
	for key, o := range is {
		if _, old := was[key]; !old {
			add("conflict", "", "", conflictText(next, o)+" change the same lines in "+files(o.Files))
		}
	}
	for key, o := range was {
		if _, still := is[key]; !still {
			add("conflict_gone", "", "", conflictText(prev, o)+" no longer conflict")
		}
	}
	if at := next.Plan.UpdatedAt; at != nil && !reflect.DeepEqual(prev.Plan.Topics, next.Plan.Topics) {
		add("planned", "", "", "Integrator updated the planned routes")
	}

	// Before T3 first answers, every thread would look new.
	if prev.T3SeenAt == nil {
		return events
	}
	old := map[string]Agent{}
	for _, a := range prev.Agents {
		old[a.ID] = a
	}
	for _, a := range next.Agents {
		o, known := old[a.ID]
		delete(old, a.ID)
		// Worktree-only agents are covered by the worktree events.
		if a.ThreadID == "" {
			continue
		}
		if !known {
			add("agent_added", a.ID, a.Title, "New agent")
		} else if text := progress(o.Status, a.Status); text != "" {
			add("status", a.ID, a.Title, text)
		}
		if known && a.Settled && !o.Settled {
			add("status", a.ID, a.Title, "Settled")
		}
		if a.NeedsYou && a.NeedsReason != o.NeedsReason {
			add("needs_you", a.ID, a.Title, map[string]string{
				"input": "Waiting for your answer", "request": "Waiting for your approval", "failed": "The run failed",
			}[a.NeedsReason])
		} else if a.Asks != "" && !a.NeedsYou && o.Asks == "" {
			add("needs_you", a.ID, a.Title, "Asked you something")
		}
	}
	for _, a := range prev.Agents {
		if _, gone := old[a.ID]; gone && a.ThreadID != "" {
			add("agent_removed", a.ID, a.Title, "Agent is gone")
		}
	}
	return events
}

// progress words a status change, or returns "" for one nobody needs to read about.
func progress(from, to string) string {
	switch {
	case from == to, slices.Contains(busy, from) && slices.Contains(busy, to):
		return ""
	case slices.Contains(busy, to):
		return "Started working"
	case to == "failed":
		return "" // reported as needing the user
	case to == "completed" || to == "idle" && slices.Contains(busy, from):
		return "Finished its turn"
	case to == "interrupted":
		return "Was interrupted"
	case to == "cancelled":
		return "Was cancelled"
	}
	return ""
}

func conflicts(s Snapshot) map[string]git.Overlap {
	m := map[string]git.Overlap{}
	for _, o := range s.Overlaps {
		if o.Conflict {
			m[o.A+"\x00"+o.B] = o
		}
	}
	return m
}

func conflictText(s Snapshot, o git.Overlap) string {
	names := map[string]string{s.Root: "The main checkout"}
	for _, a := range s.Agents {
		if a.Worktree != nil && !a.SharedCheckout && names[a.Worktree.Path] == "" {
			names[a.Worktree.Path] = "“" + name(a) + "”"
		}
	}
	for _, p := range []string{o.A, o.B} {
		if names[p] == "" {
			names[p] = filepath.Base(p)
		}
	}
	return names[o.A] + " and " + names[o.B]
}

func files(list []string) string {
	if len(list) == 1 {
		return list[0]
	}
	return fmt.Sprintf("%d files", len(list))
}

func trees(s Snapshot) map[string]*git.Worktree {
	m := map[string]*git.Worktree{}
	for _, a := range s.Agents {
		if w := a.Worktree; w != nil && w.Path != s.Root {
			m[w.Path] = w
		}
	}
	return m
}

func name(a Agent) string {
	if a.Title != "" {
		return a.Title
	}
	if a.Worktree.Branch != "" {
		return a.Worktree.Branch
	}
	return filepath.Base(a.Worktree.Path)
}

// Prepend puts new events (oldest first) on top of history, keeping MaxHistory.
func Prepend(history, events []Event) []Event {
	out := slices.Clone(events)
	slices.Reverse(out)
	out = append(out, history...)
	if out == nil {
		return []Event{}
	}
	return out[:min(len(out), MaxHistory)]
}

// Base is the directory that holds the state of all repos.
func Base() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "integrator"), nil
}

// Dir is the state directory for a repo, created private.
func Dir(owner, repo string) (string, error) {
	base, err := Base()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, owner+"-"+repo)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, os.Chmod(dir, 0o700)
}

// WriteJSON replaces path atomically, readable by the owner only.
func WriteJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after the rename
	_, err = f.Write(append(b, '\n'))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// AppendEvents adds events to a JSON-lines file.
// shortcut: never rotated, add rotation if the file ever gets large.
func AppendEvents(path string, events []Event) error {
	if len(events) == 0 {
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	var b []byte
	// A crash can leave half a line; do not glue the next event onto it.
	if st, err := f.Stat(); err == nil && st.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, st.Size()-1); err == nil && last[0] != '\n' {
			b = append(b, '\n')
		}
	}
	for _, e := range events {
		line, err := json.Marshal(e)
		if err != nil {
			f.Close()
			return err
		}
		b = append(append(b, line...), '\n')
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}

// ReadHistory returns the last MaxHistory events, newest first. Broken lines are skipped.
func ReadHistory(path string) ([]Event, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []Event{}, nil
	}
	if err != nil {
		return []Event{}, err
	}
	defer f.Close()
	var events []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Kind != "" {
			events = append(events, e)
			if len(events) > MaxHistory {
				events = events[1:]
			}
		}
	}
	return Prepend(nil, events), sc.Err()
}
