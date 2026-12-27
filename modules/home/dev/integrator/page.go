package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
	"github.com/DSestu/NixConfig/integrator/internal/web"
)

// All integrators try to serve the page, and the one that holds the lock does. The kernel
// drops the lock when that program ends, however it ends, and the next one takes over.

const (
	takeover   = time.Second     // between two tries to become the server
	shareRetry = 5 * time.Second // the route of a server that just ended can linger
)

// served is page.json: who serves the page, and its address on the tailnet.
type served struct {
	PID     int    `json:"pid"`
	URL     string `json:"url"`
	Tailnet string `json:"tailnetUrl"` // "" when not shared
}

// page is the right to serve, with its open port.
type page struct {
	base string
	lock *os.File
	ln   net.Listener
	next bool // took over from another integrator
}

// claimPage returns nil without an error when another integrator serves the page.
func claimPage(base string, port int) (*page, error) {
	f, err := lock(filepath.Join(base, fmt.Sprintf("page-%d.lock", port)))
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("cannot listen on port %d, pick another with --port: %w", port, err)
	}
	return &page{base, f, ln, false}, nil
}

func (p *page) url() string { return fmt.Sprintf("http://127.0.0.1:%d", p.port()) }
func (p *page) port() int   { return p.ln.Addr().(*net.TCPAddr).Port }

// waitPage tries until this program may serve the page, or returns nil when ctx ends.
func waitPage(ctx context.Context, base string, port int) *page {
	said := ""
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(takeover):
		}
		p, err := claimPage(base, port)
		if p != nil {
			p.next = true
			return p
		}
		if err != nil && err.Error() != said {
			said = err.Error()
			log.Print(said)
		}
	}
}

// token returns the secret of the page. It outlives the program that serves it, so that open
// pages still work after a takeover, and is made anew when nobody else is running.
func (p *page) token() (string, error) {
	path, keep := filepath.Join(p.base, "token"), p.next
	peers, err := state.Peers()
	if err != nil {
		return "", err
	}
	for _, x := range peers {
		keep = keep || x.Alive && x.Run.PID != os.Getpid()
	}
	if keep {
		b, err := os.ReadFile(path)
		if t := strings.TrimSpace(string(b)); err == nil && t != "" {
			return t, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	t := web.NewToken()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return t, os.WriteFile(path, []byte(t+"\n"), 0o600)
}

// serve shows all repos until ctx ends.
func (p *page) serve(ctx context.Context) error {
	defer p.lock.Close()
	defer p.ln.Close()
	secret, err := p.token()
	if err != nil {
		return err
	}
	record := filepath.Join(p.base, "page.json")
	if err := state.WriteJSON(record, served{os.Getpid(), p.url(), ""}); err != nil {
		return err
	}
	defer os.Remove(record)
	log.Print("serving the page at ", p.url())

	hub := &web.Hub{}
	go hub.Run(ctx.Done())
	var remote atomic.Pointer[tailnet]
	remote.Store(&tailnet{})
	go p.share(ctx, func(t tailnet) {
		remote.Store(&t)
		if err := state.WriteJSON(record, served{os.Getpid(), p.url(), t.url}); err != nil {
			log.Print(err)
		}
	})
	srv := &http.Server{
		Handler:           guard(p.port(), func() tailnet { return *remote.Load() }, web.Handler(hub, web.Actions{Token: secret, Page: devPage()})),
		ReadHeaderTimeout: 5 * time.Second,
		// Ends streaming requests on shutdown, which would otherwise wait for them.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	ended := make(chan error, 1)
	go func() { ended <- srv.Serve(p.ln) }()
	select {
	case <-ctx.Done():
	case err := <-ended:
		return err
	}
	shut, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	if srv.Shutdown(shut) != nil {
		srv.Close()
	}
	return nil
}

// share keeps the page on the tailnet for as long as a running integrator asks for that.
func (p *page) share(ctx context.Context, set func(tailnet)) {
	stop, said := func() {}, ""
	defer func() { stop() }()
	on := false
	for {
		want := false
		if peers, err := state.Peers(); err == nil {
			for _, x := range peers {
				want = want || x.Alive && x.Run.Share
			}
		} else {
			want = on
		}
		switch {
		case want && !on:
			sub, cancel := context.WithCancel(ctx)
			t, err := shareOnTailnet(sub, p.port())
			if err != nil {
				cancel()
				// The local page is worth having even when sharing fails.
				if said != err.Error() {
					said = err.Error()
					log.Print("not shared over Tailscale: ", said)
				}
				break
			}
			stop, on, said = cancel, true, ""
			set(t)
		case !want && on:
			stop()
			on = false
			set(tailnet{})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(shareRetry):
		}
	}
}

// tailnetURL is the shared address of the page at url, or "".
func tailnetURL(url string) string {
	base, err := state.Base()
	if err != nil {
		return ""
	}
	var s served
	if err := state.ReadJSON(filepath.Join(base, "page.json"), &s); err != nil || s.URL != url || syscall.Kill(s.PID, 0) != nil {
		return ""
	}
	return s.Tailnet
}
