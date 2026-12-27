// Command integrator watches the agents working on a repo.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/state"
	"github.com/DSestu/NixConfig/integrator/internal/t3"
	"github.com/DSestu/NixConfig/integrator/internal/watch"
	"github.com/DSestu/NixConfig/integrator/internal/web"
)

const usage = `usage: integrator <command> [--repo path]
  start [--port n]   watch the repo and serve the page (foreground)
  status [--json]    exit 0 if active, 1 if not
  state              print the current snapshot
  stop               stop the running watcher`

var errInactive = errors.New("not running")

func main() {
	err := run(os.Args[1:], os.Stdout)
	if errors.Is(err, errInactive) {
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "integrator:", err)
		os.Exit(2)
	}
}

type runInfo struct {
	PID       int       `json:"pid"`
	URL       string    `json:"url"`
	StartedAt time.Time `json:"startedAt"`
}

type repo struct{ root, name, dir string }

// open resolves path to the main checkout, even from a linked worktree.
func open(ctx context.Context, path string) (repo, error) {
	list, err := git.List(ctx, path)
	if err != nil {
		return repo{}, fmt.Errorf("%s: %w", path, err)
	}
	if len(list) == 0 {
		return repo{}, fmt.Errorf("%s: no checkout (bare repo?)", path)
	}
	root := list[0].Path
	owner, name := git.Repo(ctx, root)
	dir, err := state.Dir(owner, name)
	return repo{root, owner + "/" + name, dir}, err
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	cmd := args[0]
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	path := flags.String("repo", ".", "repository `path`")
	var port *int
	var asJSON *bool
	switch cmd {
	case "start":
		port = flags.Int("port", 4780, "port on 127.0.0.1")
	case "status":
		asJSON = flags.Bool("json", false, "print JSON")
	case "state", "stop":
	default:
		return errors.New(usage)
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return errors.New(usage)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	r, err := open(ctx, *path)
	if err != nil {
		return err
	}
	switch cmd {
	case "start":
		return start(ctx, r, *port, out)
	case "status":
		return status(r, *asJSON, out)
	case "state":
		b, err := os.ReadFile(filepath.Join(r.dir, "state.json"))
		if errors.Is(err, fs.ErrNotExist) {
			return errors.New("no state yet: run integrator start")
		}
		if err != nil {
			return err
		}
		_, err = out.Write(b)
		return err
	}
	return stop(r, out)
}

// locked reports whether a watcher holds the lock. The kernel drops it on any exit.
func locked(dir string) (bool, error) {
	f, err := os.Open(filepath.Join(dir, "lock"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	// Shared, so that two probes never see each other as a watcher.
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

// lock takes the exclusive lock. Go opens files close-on-exec, so children do not keep it.
func lock(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	// A status probe holds it for an instant, so try for a moment.
	for range 20 {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return f, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	f.Close()
	return nil, err
}

func readRun(dir string) (runInfo, error) {
	var info runInfo
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(b, &info)
}

func start(ctx context.Context, r repo, port int, out io.Writer) error {
	f, err := lock(r.dir)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		info, _ := readRun(r.dir)
		return fmt.Errorf("already running for %s %s", r.name, info.URL)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	// A crashed run leaves a pid that stop must never signal.
	runFile := filepath.Join(r.dir, "run.json")
	if err := os.Remove(runFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("cannot listen on port %d, pick another with --port: %w", port, err)
	}
	defer ln.Close()

	ref := git.DefaultRef(ctx, r.root)
	w, err := watch.New(watch.Config{
		Repo: r.name, Root: r.root, DefaultRef: ref, StateDir: r.dir,
		T3:        t3.Client{Run: t3.Exec},
		Worktrees: func(ctx context.Context) ([]git.Worktree, error) { return git.List(ctx, r.root) },
		Scan:      func(ctx context.Context, wt git.Worktree) git.Worktree { return git.Scan(ctx, wt, ref) },
		Now:       time.Now,
	})
	if err != nil {
		return err
	}
	// Never leave another run's snapshot to pass for this one's.
	if err := os.Remove(filepath.Join(r.dir, "state.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	addr := ln.Addr().(*net.TCPAddr)
	url := fmt.Sprintf("http://127.0.0.1:%d", addr.Port)
	srv := &http.Server{
		Handler:           localOnly(addr.Port, web.Handler(w)),
		ReadHeaderTimeout: 5 * time.Second,
		// Ends streaming requests on shutdown, which would otherwise wait for them.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	if err := state.WriteJSON(runFile, runInfo{os.Getpid(), url, time.Now()}); err != nil {
		return err
	}
	defer os.Remove(runFile)
	fmt.Fprintf(out, "integrator: watching %s at %s\n", r.name, url)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case <-ctx.Done():
		err = nil
	case err = <-served:
		cancel()
	}
	shut, stopShut := context.WithTimeout(context.Background(), 2*time.Second)
	defer stopShut()
	if srv.Shutdown(shut) != nil {
		srv.Close()
	}
	<-done
	log.Print("stopped")
	return err
}

// localOnly refuses other host names, so a web page cannot reach the API by DNS rebinding.
func localOnly(port int, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Host != fmt.Sprintf("127.0.0.1:%d", port) && req.Host != fmt.Sprintf("localhost:%d", port) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, req)
	})
}

func status(r repo, asJSON bool, out io.Writer) error {
	active, err := locked(r.dir)
	if err != nil {
		return err
	}
	var info runInfo
	if active {
		info, _ = readRun(r.dir) // empty while it is still starting
	}
	switch {
	case asJSON:
		v := map[string]any{"active": active, "repo": r.name}
		if active {
			v["url"], v["pid"], v["startedAt"] = info.URL, info.PID, info.StartedAt
		}
		if err := json.NewEncoder(out).Encode(v); err != nil {
			return err
		}
	case active:
		fmt.Fprintf(out, "active: %s %s\n", r.name, info.URL)
	default:
		fmt.Fprintf(out, "inactive: %s\n", r.name)
	}
	if !active {
		return errInactive
	}
	return nil
}

func stop(r repo, out io.Writer) error {
	active, err := locked(r.dir)
	if err != nil {
		return err
	}
	if !active {
		fmt.Fprintln(out, "not running")
		return nil
	}
	info, err := readRun(r.dir)
	if err != nil || info.PID <= 1 {
		return errors.New("running, but its pid is not recorded yet: try again")
	}
	if err := syscall.Kill(info.PID, syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop pid %d: %w", info.PID, err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if active, err = locked(r.dir); err != nil || !active {
			if err == nil {
				fmt.Fprintln(out, "stopped")
			}
			return err
		}
	}
	return fmt.Errorf("pid %d is still running after 5s", info.PID)
}
