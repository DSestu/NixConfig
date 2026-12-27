package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

func TestActions(t *testing.T) {
	kicks := 0
	s := state.NewSnapshot("o/r", "/r", "main")
	s.Agents = []state.Agent{{ID: "a"}, {ID: "me", Integrator: true}}
	s.Plan.Topics = []state.Topic{{ID: "one"}, {ID: "two"}}
	s.Plan.Decisions = []state.Decision{{ID: "q", Options: []string{"Yes", "No"}}}
	base := newBase(t)
	dir, other, dead := base.add(s, 11, true), base.add(state.NewSnapshot("o/other", "", ""), 12, true), base.add(state.NewSnapshot("o/dead", "", ""), 13, false)
	hub := &Hub{Kick: func(pid int) {
		if pid != 11 {
			t.Errorf("woke %d", pid)
		}
		kicks++
	}}
	hub.Refresh()
	h := Handler(hub, Actions{Token: "secret"})
	post := func(token, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/action", strings.NewReader(strings.Replace(body, "{", `{"repo":"o/r",`, 1)))
		if token != "" {
			req.Header.Set("X-Integrator-Token", token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, c := range []struct {
		token, body string
		want        int
	}{
		{"", `{"kind":"pause","agent":"a"}`, 403},
		{"wrong", `{"kind":"pause","agent":"a"}`, 403},
		{"secret", `{"kind":"pause","agent":"gone"}`, 409},
		{"secret", `{"kind":"pause","agent":"me"}`, 409},
		{"secret", `{"kind":"hold","topic":"gone"}`, 409},
		{"secret", `{"kind":"decide","decision":"q","option":"Maybe"}`, 409},
		{"secret", `{"kind":"delete","agent":"a"}`, 409},
		{"secret", `{"kind":"pause","shell":"x"}`, 400},
		{"secret", `{"repo":"o/other","kind":"hold","topic":"one"}`, 409},
		{"secret", `{"repo":"o/dead","kind":"pause","agent":"a"}`, 409},
		{"secret", `{"repo":"../o-r","kind":"pause","agent":"a"}`, 409},
		{"secret", `{"repo":"","kind":"pause","agent":"a"}`, 409},
	} {
		if got := post(c.token, c.body); got != c.want {
			t.Errorf("%s: %d, want %d", c.body, got, c.want)
		}
	}
	if kicks != 0 {
		t.Fatal("a refused click did something")
	}
	for _, body := range []string{
		`{"kind":"pause","agent":"a"}`, `{"kind":"resume","agent":"a"}`,
		`{"kind":"move","agent":"a","topic":"one"}`, `{"kind":"move","agent":"a","topic":"two"}`,
		`{"kind":"hold","topic":"one"}`, `{"kind":"hold","topic":"two"}`, `{"kind":"release","topic":"two"}`,
		`{"kind":"approve_splits","topic":"one","on":true}`,
		`{"kind":"decide","decision":"q","option":"No"}`,
	} {
		if got := post("secret", body); got != 204 {
			t.Errorf("%s: %d", body, got)
		}
	}
	c, err := state.ReadControls(dir)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, r := range c.Requests {
		kinds = append(kinds, r.Kind+":"+r.Topic)
	}
	if got := strings.Join(kinds, " "); got != "resume: move:two hold:one release:two approve_splits:one decide:" {
		t.Errorf("a later click must replace the earlier one: %s", got)
	}
	if !c.Holds["one"] || c.Holds["two"] || c.Pins["a"] != "two" || !c.ApproveSplits["one"] || kicks != 9 {
		t.Errorf("%+v, %d kicks", c, kicks)
	}
	for _, d := range []string{other, dead} {
		if _, err := os.Stat(filepath.Join(d, "controls.json")); err == nil {
			t.Errorf("a click reached %s", d)
		}
	}
	// It counts on the page before the watcher has looked again.
	if r, _ := hub.find("o/r"); !r.snap.Controls.Holds["one"] {
		t.Error("the page has to wait for the next refresh")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), `content="secret"`) {
		t.Error("the page did not get its token")
	}

	// Development: edits show without a rebuild.
	h = Handler(hub, Actions{Token: "secret", Page: dir})
	for _, text := range []string{"one {{token}}", "two {{token}}"} {
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if want := strings.Replace(text, "{{token}}", "secret", 1); rec.Body.String() != want {
			t.Errorf("got %q, want %q", rec.Body.String(), want)
		}
	}
}
