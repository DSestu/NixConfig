package web

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

// base is a state directory with watched repos.
type base struct {
	t   *testing.T
	dir string
}

func newBase(t *testing.T) base {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	return base{t, filepath.Join(dir, "integrator")}
}

func (b base) add(s state.Snapshot, pid int, alive bool) string {
	b.t.Helper()
	owner, name, _ := strings.Cut(s.Repo, "/")
	dir, err := state.Dir(owner, name)
	err = errors.Join(err, state.WriteJSON(filepath.Join(dir, "state.json"), s), state.WriteJSON(filepath.Join(dir, "run.json"), state.RunInfo{PID: pid, Repo: s.Repo}))
	if err == nil && alive {
		var unlock func()
		unlock, err = state.Lock(filepath.Join(dir, "lock"))
		b.t.Cleanup(unlock)
	}
	if err != nil {
		b.t.Fatal(err)
	}
	return dir
}

func TestPage(t *testing.T) {
	newBase(t)
	h := Handler(&Hub{}, Actions{Token: "secret"})
	for path, kind := range map[string]string{"/": "text/html", "/app.css": "text/css", "/app.js": "text/javascript", "/fonts/mona-sans-latin.woff2": "font/woff2", "/api/state": "application/json"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), kind) {
			t.Errorf("%s: %d %s", path, w.Code, w.Header().Get("Content-Type"))
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s: no content security policy", path)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/state", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
}

func TestStateGzip(t *testing.T) {
	newBase(t).add(state.Snapshot{Repo: "o/one"}, 1, true)
	h := Handler(&Hub{}, Actions{})
	get := func(accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/state", nil)
		req.Header.Set("Accept-Encoding", accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	plain, zipped := get(""), get("gzip, deflate, br")
	if e := plain.Header().Get("Content-Encoding"); e != "" || !strings.Contains(plain.Body.String(), `"o/one"`) {
		t.Errorf("plain: encoding %q, body %s", e, plain.Body)
	}
	if e := zipped.Header().Get("Content-Encoding"); e != "gzip" {
		t.Fatalf("zipped: encoding %q", e)
	}
	r, err := gzip.NewReader(zipped.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(r); err != nil || string(b) != plain.Body.String() {
		t.Errorf("zipped: %v, body %s", err, b)
	}
}

func TestEvents(t *testing.T) {
	b := newBase(t)
	one := state.NewSnapshot("z/one", "", "")
	b.add(one, 0, true)
	dead := b.add(state.NewSnapshot("a/two", "", ""), 0, false)
	hub := &Hub{}
	srv := httptest.NewServer(Handler(hub, Actions{}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go hub.Run(ctx.Done())
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	next := func() (repos, changed string) {
		t.Helper()
		for lines.Scan() {
			text, ok := strings.CutPrefix(lines.Text(), "data: ")
			if !ok {
				continue
			}
			var u struct {
				Repos   []string
				Changed []struct {
					Alive    bool
					Snapshot state.Snapshot
				}
			}
			if err := json.Unmarshal([]byte(text), &u); err != nil {
				t.Fatal(err)
			}
			for _, c := range u.Changed {
				changed += fmt.Sprintf("%s %v %q ", c.Snapshot.Repo, c.Alive, c.Snapshot.T3Error)
			}
			return strings.Join(u.Repos, " "), changed
		}
		t.Fatal("no message", lines.Err())
		return
	}
	if repos, changed := next(); repos != "z/one a/two" || changed != `z/one true "" a/two false "" ` {
		t.Errorf("first: %s, %s", repos, changed)
	}
	if !state.Viewed() {
		t.Error("the watchers do not know that somebody looks")
	}
	one.T3Error = "line\nbreak"
	b.add(one, 0, false) // the lock is still held
	if repos, changed := next(); repos != "z/one a/two" || changed != `z/one true "line\nbreak" ` {
		t.Errorf("only what changed: %s, %s", repos, changed)
	}
	os.Remove(filepath.Join(dead, "run.json"))
	if repos, changed := next(); repos != "z/one" || changed != "" {
		t.Errorf("stopped: %s, %s", repos, changed)
	}
	cancel()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		hub.mu.Lock()
		n := len(hub.subs)
		hub.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("still subscribed after the viewer left")
		}
	}
}

// A repo that starts again keeps its place until its watcher has looked around, and one
// whose state is broken does not take the page down.
func TestHubGaps(t *testing.T) {
	b := newBase(t)
	dir := b.add(state.NewSnapshot("o/r", "", ""), 0, true)
	h := &Hub{}
	h.Refresh()
	os.Remove(filepath.Join(dir, "state.json"))
	h.Refresh()
	if _, ok := h.find("o/r"); !ok {
		t.Error("gone while starting")
	}
	os.WriteFile(filepath.Join(dir, "state.json"), []byte("{"), 0o600)
	h.Refresh()
	if _, ok := h.find("o/r"); ok || len(h.repos) != 1 {
		t.Error("a broken state must show as stopped")
	}
}

// Agents write the text shown here, so nothing may parse it as HTML.
func TestNoHTMLSinks(t *testing.T) {
	js, err := fs.ReadFile(files, "page/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, sink := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write"} {
		if strings.Contains(string(js), sink) {
			t.Errorf("app.js uses %s", sink)
		}
	}
}
