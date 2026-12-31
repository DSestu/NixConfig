// Package web serves the live page.
package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed page
var files embed.FS

// Keeps idle connections open, and notices viewers that left.
const heartbeat = 20 * time.Second

// Handler serves the page, GET /api/state, GET /api/events and POST /api/action.
func Handler(h *Hub, act Actions) http.Handler {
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
	mux.HandleFunc("POST /api/action", func(w http.ResponseWriter, req *http.Request) { act.serve(w, req, h) })
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		h.Refresh()
		all, _ := h.since(0)
		out := io.Writer(w)
		// Several MB, which T3 on another computer polls over Tailscale.
		if strings.Contains(req.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			zip, _ := gzip.NewWriterLevel(w, gzip.BestSpeed) // fails only on an unknown level
			defer zip.Close()
			out = zip
		}
		_ = json.NewEncoder(out).Encode(all)
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, req *http.Request) { stream(w, req, h) })
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		head := w.Header()
		head.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'")
		head.Set("X-Content-Type-Options", "nosniff")
		head.Set("X-Frame-Options", "SAMEORIGIN") // no clicks through another site's frame
		head.Set("Referrer-Policy", "no-referrer")
		head.Set("Cache-Control", "no-store") // embedded files carry no date, so a rebuild must not look unchanged
		mux.ServeHTTP(w, req)
	})
}

func stream(w http.ResponseWriter, req *http.Request, h *Hub) {
	w.Header().Set("Content-Type", "text/event-stream")
	out := http.NewResponseController(w)
	news, cancel := h.subscribe()
	defer cancel()
	// Another integrator may take over the page within a second or two.
	if _, err := fmt.Fprint(w, "retry: 1000\n\n"); err != nil || out.Flush() != nil {
		return
	}
	seen := 0
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	for {
		var err error
		select {
		case <-req.Context().Done():
			return
		case <-beat.C:
			_, err = fmt.Fprint(w, ": alive\n\n")
		case <-news:
			var u update
			var b []byte
			u, seen = h.since(seen)
			if b, err = json.Marshal(u); err == nil {
				_, err = fmt.Fprintf(w, "data: %s\n\n", b)
			}
		}
		if err != nil || out.Flush() != nil {
			return
		}
	}
}
