// Package web serves the live page.
package web

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

//go:embed page
var files embed.FS

// Keeps idle connections open, and notices viewers that left.
const heartbeat = 20 * time.Second

// Source provides snapshots.
type Source interface {
	Current() state.Snapshot
	Subscribe() (<-chan state.Snapshot, func())
}

// Handler serves the page, GET /api/state, GET /api/events and POST /api/action.
func Handler(src Source, act Actions) http.Handler {
	page, err := fs.Sub(files, "page")
	if err != nil {
		panic(err) // the directory is embedded at build time
	}
	if act.Page != "" {
		page = os.DirFS(act.Page)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(page))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		index, err := fs.ReadFile(page, "index.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(bytes.Replace(index, []byte("{{token}}"), []byte(act.Token), 1))
	})
	mux.HandleFunc("POST /api/action", func(w http.ResponseWriter, req *http.Request) { act.serve(w, req, src.Current()) })
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(src.Current())
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, req *http.Request) { stream(w, req, src) })
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN") // no clicks through another site's frame
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store") // embedded files carry no date, so a rebuild must not look unchanged
		mux.ServeHTTP(w, req)
	})
}

func stream(w http.ResponseWriter, req *http.Request, src Source) {
	w.Header().Set("Content-Type", "text/event-stream")
	out := http.NewResponseController(w)
	updates, cancel := src.Subscribe()
	defer cancel()
	if out.Flush() != nil {
		return
	}
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	for {
		var err error
		select {
		case <-req.Context().Done():
			return
		case <-beat.C:
			_, err = fmt.Fprint(w, ": alive\n\n")
		case s := <-updates:
			var b []byte
			if b, err = json.Marshal(s); err == nil {
				_, err = fmt.Fprintf(w, "data: %s\n\n", b)
			}
		}
		if err != nil || out.Flush() != nil {
			return
		}
	}
}
