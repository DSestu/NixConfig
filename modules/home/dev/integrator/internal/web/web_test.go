package web

import (
	"bufio"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

type source struct {
	ch   chan state.Snapshot
	left chan struct{}
}

func (s source) Current() state.Snapshot { return state.Snapshot{Repo: "o/r"} }
func (s source) Subscribe() (<-chan state.Snapshot, func()) {
	return s.ch, func() { close(s.left) }
}

func TestPage(t *testing.T) {
	h := Handler(source{}, Actions{Token: "secret"})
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

func TestEvents(t *testing.T) {
	src := source{make(chan state.Snapshot, 1), make(chan struct{})}
	srv := httptest.NewServer(Handler(src, Actions{}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	src.ch <- state.Snapshot{Repo: "line\nbreak"}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var got state.Snapshot
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &got); err != nil || got.Repo != "line\nbreak" {
		t.Errorf("got %q: %v", line, err)
	}
	cancel()
	select {
	case <-src.left:
	case <-time.After(5 * time.Second):
		t.Error("still subscribed after the viewer left")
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
