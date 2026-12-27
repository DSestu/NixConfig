package state

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Linked is a topic of another repo that a topic here waits for.
type Linked struct {
	Repo  string `json:"repo"`
	Topic string `json:"topic"`
	Title string `json:"title"`
	State string `json:"state"` // "", "open" (its PR), "merged" or "gone"
	PR    string `json:"pr"`

	Target string `json:"-"` // the branch its PR must reach, "" when it left the plan
}

// The parts can't hold a slash, so they never lead out of the state directory.
var ref = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+):([a-z0-9]+(?:-[a-z0-9]+)*)$`)

// Remote reports whether after names a topic of another repo, as owner/repo:topic.
func Remote(after string) bool { return strings.Contains(after, ":") }

// readTopics returns the plan and runs of any repo, watched or not.
func readTopics(owner, name string) (Plan, map[string]Run, error) {
	base, err := Base()
	if err != nil {
		return Plan{}, nil, err
	}
	dir := filepath.Join(base, owner+"-"+name)
	plan, err1 := ReadPlan(filepath.Join(dir, "plan.json"))
	runs, err2 := ReadRuns(dir)
	return plan, runs, errors.Join(err1, err2)
}

// ReadLinked looks up owner/repo:topic. A landed topic is still known when it left the plan.
func ReadLinked(after string) (Linked, error) {
	m := ref.FindStringSubmatch(after)
	if m == nil {
		return Linked{}, fmt.Errorf("%q: write a topic of another repo as owner/repo:topic-id", after)
	}
	l := Linked{Repo: m[1] + "/" + m[2], Topic: m[3]}
	plan, runs, err := readTopics(m[1], m[2])
	if err != nil {
		return l, err
	}
	run := runs[l.Topic]
	l.Title, l.State, l.PR = run.Title, run.State, run.PR
	if i := slices.IndexFunc(plan.Topics, func(t Topic) bool { return t.ID == l.Topic }); i >= 0 {
		l.Title, l.Target = plan.Topics[i].Title, plan.Topics[i].Target
	} else if l.State == "" {
		l.State = "gone"
	}
	// Merged into the branch of another PR, it lands when that one does.
	for range runs {
		if run.State != "merged" || run.Into == "" {
			break
		}
		into := run.Into
		run, l.State = Run{}, "open"
		for _, r := range runs {
			if r.Branch == into {
				run, l.State = r, r.State
			}
		}
	}
	if l.Title == "" {
		l.Title = l.Topic
	}
	return l, nil
}

// CheckLinks refuses new links to unknown topics, and topics that wait for each other in a
// circle through other repos. A link that was fine before must not block other changes.
func CheckLinks(self string, old, topics []Topic) error {
	for _, t := range topics {
		if !Remote(t.After) || slices.ContainsFunc(old, func(o Topic) bool { return o.ID == t.ID && o.After == t.After }) {
			continue
		}
		l, err := ReadLinked(t.After)
		if err != nil {
			return fmt.Errorf("topic %q: %w", t.ID, err)
		}
		if l.Repo == self {
			return fmt.Errorf("topic %q: for a topic of this repo, after is only its id", t.ID)
		}
		if l.State == "gone" {
			return fmt.Errorf("topic %q comes after unknown topic %q: \"others\" in integrator state --brief lists them", t.ID, t.After)
		}
		next := t.After
		for steps := 0; next != ""; steps++ {
			if next == self+":"+t.ID || steps > 100 {
				return fmt.Errorf("topic %q waits for itself, through %q", t.ID, t.After)
			}
			if next, err = follow(self, topics, next); err != nil {
				return err
			}
		}
	}
	return nil
}

// follow returns what the topic at waits for, with its repo, or "".
func follow(self string, topics []Topic, at string) (string, error) {
	m := ref.FindStringSubmatch(at)
	if m == nil {
		return "", nil
	}
	repo := m[1] + "/" + m[2]
	if repo != self {
		plan, runs, err := readTopics(m[1], m[2])
		if err != nil || runs[m[3]].State == "merged" {
			return "", err
		}
		topics = plan.Topics
	}
	for _, t := range topics {
		if t.ID == m[3] {
			if t.After == "" || Remote(t.After) {
				return t.After, nil
			}
			return repo + ":" + t.After, nil
		}
	}
	return "", nil
}

// Other is another watched repo, cut down to what planning needs.
type Other struct {
	Repo   string       `json:"repo"`
	Topics []OtherTopic `json:"topics"`
	Agents []OtherAgent `json:"agents"`
	Root   string       `json:"-"`
}

// OtherTopic is named owner/repo:id in "after".
type OtherTopic struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state,omitempty"`
}

// OtherAgent is a thread that works in another repo.
type OtherAgent struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Guest bool   `json:"guest,omitempty"` // at home elsewhere, perhaps here
}

// Others lists the watched repos except self.
func Others(self string) ([]Other, error) {
	peers, err := Peers()
	if err != nil {
		return nil, err
	}
	out := []Other{}
	for _, p := range peers {
		if p.Run.Repo == self || !p.Alive {
			continue
		}
		s, err := ReadSnapshot(p.Dir)
		if err != nil {
			continue // it has just started
		}
		o := Other{Repo: p.Run.Repo, Root: p.Run.Root, Topics: []OtherTopic{}, Agents: []OtherAgent{}}
		for _, t := range s.Plan.Topics {
			o.Topics = append(o.Topics, OtherTopic{t.ID, t.Title, s.Runs[t.ID].State})
		}
		for _, a := range s.Agents {
			if a.ThreadID != "" && !a.Settled && !a.Integrator {
				o.Agents = append(o.Agents, OtherAgent{a.ID, a.Title, a.Guest})
			}
		}
		out = append(out, o)
	}
	return out, nil
}
