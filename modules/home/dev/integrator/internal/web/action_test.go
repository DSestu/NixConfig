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

type fixed struct{ s state.Snapshot }

func (f fixed) Current() state.Snapshot { return f.s }
func (f fixed) Subscribe() (<-chan state.Snapshot, func()) {
	return make(chan state.Snapshot), func() {}
}

func TestActions(t *testing.T) {
	dir, kicks := t.TempDir(), 0
	s := state.Snapshot{Agents: []state.Agent{{ID: "a"}, {ID: "me", Integrator: true}}, Plan: state.EmptyPlan()}
	s.Plan.Topics = []state.Topic{{ID: "one"}, {ID: "two"}}
	s.Plan.Decisions = []state.Decision{{ID: "q", Options: []string{"Yes", "No"}}}
	h := Handler(fixed{s}, Actions{Dir: dir, Token: "secret", Kick: func() { kicks++ }})
	post := func(token, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/action", strings.NewReader(body))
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
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), `content="secret"`) {
		t.Error("the page did not get its token")
	}

	// Development: edits show without a rebuild.
	h = Handler(fixed{s}, Actions{Token: "secret", Page: dir})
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
