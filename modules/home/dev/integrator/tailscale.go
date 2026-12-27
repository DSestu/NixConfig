package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// tailnet is how the page is reached from other devices. The zero value means not at all.
type tailnet struct{ host, login, url string }

// guard decides who may read the page, which shows what agents wrote.
//
// Refusing unknown host names stops a web page from reaching it by DNS rebinding. Remote
// requests come through `tailscale serve`, which sets Tailscale-User-Login itself and drops
// a value sent by the visitor (https://tailscale.com/kb/1312/serve#identity-headers).
// Visitors from Funnel and tagged devices have none, so they are refused as well.
func guard(port int, shared func() tailnet, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		net := shared()
		switch {
		case req.Host == fmt.Sprintf("127.0.0.1:%d", port), req.Host == fmt.Sprintf("localhost:%d", port):
			// The visitor writes the Host header, so a remote one can claim to be local.
			// `tailscale serve` marks what it forwards.
			if req.Header.Get("X-Forwarded-For") != "" || req.Header.Get("Tailscale-User-Login") != "" {
				http.Error(w, "forbidden host", http.StatusForbidden)
				return
			}
		case net.host != "" && strings.EqualFold(req.Host, net.host):
			if login := req.Header.Get("Tailscale-User-Login"); net.login == "" || !strings.EqualFold(login, net.login) {
				http.Error(w, "only the owner of this machine can open this page", http.StatusForbidden)
				return
			}
		default:
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, req)
	})
}

func parseStatus(b []byte, port int) (tailnet, error) {
	var s struct {
		BackendState string
		Self         struct {
			DNSName string
			UserID  int64
		}
		User map[string]struct{ LoginName string }
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return tailnet{}, fmt.Errorf("tailscale status: %w", err)
	}
	name := strings.TrimSuffix(s.Self.DNSName, ".")
	login := s.User[fmt.Sprint(s.Self.UserID)].LoginName
	if s.BackendState != "Running" || name == "" {
		return tailnet{}, errors.New("Tailscale is not connected")
	}
	if !strings.Contains(login, "@") {
		return tailnet{}, errors.New("this machine has no owner account (tagged device?), so visitors cannot be checked")
	}
	host := fmt.Sprintf("%s:%d", name, port)
	return tailnet{host, login, "https://" + host}, nil
}

// shareOnTailnet runs `tailscale serve` in the foreground: the route exists only while that
// process lives, other routes are untouched, and nothing stays exposed after a crash.
func shareOnTailnet(ctx context.Context, port int) (tailnet, error) {
	quick, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	b, err := exec.CommandContext(quick, "tailscale", "status", "--json").Output()
	if err != nil {
		return tailnet{}, fmt.Errorf("tailscale status: %w", err)
	}
	net, err := parseStatus(b, port)
	if err != nil {
		return tailnet{}, err
	}
	var output bytes.Buffer
	cmd := exec.CommandContext(ctx, "tailscale", "serve", fmt.Sprintf("--https=%d", port), fmt.Sprintf("http://127.0.0.1:%d", port))
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	started, ended := make(chan error, 1), make(chan error, 1)
	go func() {
		// Pdeathsig fires when the thread that started the child ends, so keep that thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := cmd.Start(); err != nil {
			started <- err
			return
		}
		started <- nil
		err := cmd.Wait()
		if ctx.Err() == nil {
			log.Printf("tailscale serve ended: %v", err)
		}
		ended <- err
	}()
	if err := <-started; err != nil {
		return tailnet{}, err
	}
	// It fails at once when the port is taken or serving is not allowed.
	select {
	case err := <-ended:
		return tailnet{}, fmt.Errorf("tailscale serve: %v: %s", err, strings.TrimSpace(output.String()))
	case <-time.After(1500 * time.Millisecond):
		return net, nil
	}
}
