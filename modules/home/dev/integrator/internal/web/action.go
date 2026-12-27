package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

// Actions guards the clicks. Token is given only to the page.
type Actions struct {
	Token string
	Page  string // serve the page from this directory instead of the embedded copy
}

// NewToken returns a random token.
func NewToken() string { return rand.Text() }

// serve stores one click. Another site cannot send it: it would need the token, and the
// browser asks permission for the custom header first, which is never given.
func (a Actions) serve(w http.ResponseWriter, req *http.Request, h *Hub) {
	if a.Token == "" || subtle.ConstantTimeCompare([]byte(req.Header.Get("X-Integrator-Token")), []byte(a.Token)) != 1 {
		http.Error(w, "This page is out of date. Reload it.", http.StatusForbidden)
		return
	}
	var c struct {
		Repo string `json:"repo"`
		state.Request
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		http.Error(w, "Bad request.", http.StatusBadRequest)
		return
	}
	to, ok := h.find(c.Repo)
	if !ok {
		http.Error(w, "The integrator of this repo is not running, so nothing was changed.", http.StatusConflict)
		return
	}
	r := c.Request
	r.ID, r.At = rand.Text()[:10], time.Now()
	if err := check(r, to.snap); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err := state.EditControls(to.peer.Dir, func(c *state.Controls) error { return apply(c, r) }); err != nil {
		http.Error(w, "Could not save: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h.Refresh()
	h.kick(to.peer)
	w.WriteHeader(http.StatusNoContent)
}

// check refuses clicks on things that are gone.
func check(r state.Request, s state.Snapshot) error {
	agent := slices.ContainsFunc(s.Agents, func(a state.Agent) bool { return a.ID == r.Agent && a.ID != "" && !a.Integrator })
	topic := slices.ContainsFunc(s.Plan.Topics, func(t state.Topic) bool { return t.ID == r.Topic && t.ID != "" })
	switch r.Kind {
	case "pause", "resume":
		if agent {
			return nil
		}
	case "move":
		if agent && (topic || r.Topic == "") {
			return nil
		}
	case "hold", "release", "approve_splits":
		if topic {
			return nil
		}
	case "decide":
		for _, d := range s.Plan.Decisions {
			if d.ID == r.Decision && slices.Contains(d.Options, r.Option) {
				return nil
			}
		}
	default:
		return fmt.Errorf("unknown action %q", r.Kind)
	}
	return errors.New("That has changed in the meantime. Look again.")
}

// apply makes a click count at once where the program enforces it, and leaves the rest to
// the agent. A new click replaces an older one about the same thing.
func apply(c *state.Controls, r state.Request) error {
	switch r.Kind {
	case "hold":
		c.Holds[r.Topic] = true
	case "release":
		delete(c.Holds, r.Topic)
	case "approve_splits":
		if r.On {
			c.ApproveSplits[r.Topic] = true
		} else {
			delete(c.ApproveSplits, r.Topic)
		}
	case "move":
		c.Pins[r.Agent] = r.Topic
	}
	group := map[string]string{"release": "hold", "resume": "pause"}
	same := func(kind string) string {
		if g := group[kind]; g != "" {
			return g
		}
		return kind
	}
	c.Requests = slices.DeleteFunc(c.Requests, func(o state.Request) bool {
		if same(o.Kind) != same(r.Kind) || o.Agent != r.Agent || o.Decision != r.Decision {
			return false
		}
		return r.Kind == "move" || o.Topic == r.Topic
	})
	c.Requests = append(c.Requests, r)
	return nil
}
