package main

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary doubles as the integrator, so it can be killed.
func TestMain(m *testing.M) {
	if os.Getenv("INTEGRATOR_HELPER") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out: " + what)
}

func TestLifecycle(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, linked := filepath.Join(tmp, "repo"), filepath.Join(tmp, "linked")
	bin := filepath.Join(tmp, "bin")
	for k, v := range map[string]string{
		"XDG_STATE_HOME": filepath.Join(tmp, "state"), "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.test",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.test",
		"PATH": bin + ":" + os.Getenv("PATH"),
	} {
		t.Setenv(k, v)
	}
	os.Mkdir(bin, 0o700)
	// A t3 that hangs: a child that outlives a killed watcher must not keep the lock.
	os.WriteFile(filepath.Join(bin, "t3"), []byte("#!/bin/sh\n: > '"+tmp+"/called'\nexec sleep 30\n"), 0o700)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", root},
		{"-C", root, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "init"},
		{"-C", root, "worktree", "add", "-q", "-b", "side", linked},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	cli := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(append(args, "--repo", linked), &out)
		return out.String(), err
	}
	if out, err := cli("status"); !errors.Is(err, errInactive) || !strings.Contains(out, "local/repo") {
		t.Fatalf("before start: %q %v", out, err)
	}

	spawn := func() *exec.Cmd {
		os.Remove(filepath.Join(tmp, "called"))
		cmd := exec.Command(os.Args[0], "start", "--repo", linked, "--port", "0")
		cmd.Env = append(os.Environ(), "INTEGRATOR_HELPER=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		eventually(t, "t3 called", func() bool { _, err := os.Stat(filepath.Join(tmp, "called")); return err == nil })
		return cmd
	}

	first := spawn()
	out, err := cli("status")
	if err != nil || !strings.Contains(out, "http://127.0.0.1:") {
		t.Fatalf("running: %q %v", out, err)
	}
	first.Process.Kill() // only the watcher: its t3 child lives on
	first.Wait()
	if _, err := cli("status"); !errors.Is(err, errInactive) {
		t.Fatalf("after kill -9: %v", err)
	}
	if out, err := cli("stop"); err != nil || out != "not running\n" {
		t.Fatalf("stop when dead: %q %v", out, err)
	}

	second := spawn()
	exited := make(chan error, 1)
	go func() { exited <- second.Wait() }()
	if _, err := cli("start", "--port", "0"); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("double start: %v", err)
	}
	if out, err := cli("stop"); err != nil || out != "stopped\n" {
		t.Fatalf("stop: %q %v", out, err)
	}
	if err := <-exited; err != nil {
		t.Errorf("unclean exit: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, err = cli("start", "--port", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	if err == nil || !strings.Contains(err.Error(), "--port") {
		t.Errorf("busy port: %v", err)
	}
}

func TestGuardLocal(t *testing.T) {
	h := guard(4780, tailnet{}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for host, want := range map[string]int{"127.0.0.1:4780": 200, "localhost:4780": 200, "evil.test:4780": 403} {
		req := httptest.NewRequest("GET", "/api/state", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: %d", host, rec.Code)
		}
	}
}
