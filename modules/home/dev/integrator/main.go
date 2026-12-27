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
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/git"
	"github.com/DSestu/NixConfig/integrator/internal/ops"
	"github.com/DSestu/NixConfig/integrator/internal/state"
	"github.com/DSestu/NixConfig/integrator/internal/t3"
	"github.com/DSestu/NixConfig/integrator/internal/watch"
	"github.com/DSestu/NixConfig/integrator/internal/web"
)

const usage = `usage: integrator <command> [--repo path]
  start [--port n] [--thread id] [--tailscale]
                     watch the repo and serve the page (foreground); wake the
                     integrator thread on news; share the page with your own
                     Tailscale devices
  status [--json]    exit 0 if active, 1 if not
  state [--brief]    print the current snapshot, or only what planning needs
  update < patch     store topics, summaries, subagents, decisions (JSON)
  settings [--test cmd] [--quick text]
                     show or store what the user confirmed for this repo
  policy [--told ids]
                     print the message that tells an agent how to test, and
                     record who got it (comma-separated agent ids)
  merge <topic>      bring a topic's integration branch up to date
  sync <topic>       print the messages asking its agents to take the branch in
  test <topic> [--again]
                     run the full tests, once per version of the code
  blame <topic> --cmd <failed tests>
                     find the merge that broke them
  land <topic> [--title t]
                     push and open the PR; squash-merge in your own repos
  clean              remove the worktrees of settled threads whose work has
                     landed, and the branches of landed work
  stop               stop the running watcher`

var errInactive = errors.New("not running")

// devDir is this directory's path in a build made by dev.sh, else empty.
var devDir string

// useDev replaces an installed program by the build dev.sh linked, so that everything that
// calls integrator runs it. Without a link it returns.
func useDev() {
	base, err := state.Base()
	if err != nil {
		return
	}
	dev := filepath.Join(base, "dev")
	if _, err := os.Stat(dev); err != nil {
		return
	}
	err = syscall.Exec(dev, os.Args, os.Environ())
	fmt.Fprintln(os.Stderr, "integrator: using the installed version:", err)
}

func main() {
	if devDir == "" {
		useDev()
	}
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
	Tailnet   string    `json:"tailnetUrl"` // "" when not shared
	Thread    string    `json:"thread"`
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
	var asJSON, brief, share *bool
	var thread, test, quick, line, title, told *string
	var again *bool
	topic := ""
	rest := args[1:]
	switch cmd {
	case "start":
		port = flags.Int("port", 4780, "port on 127.0.0.1")
		thread = flags.String("thread", "", "T3 thread `id` of the integrator agent, woken on news")
		share = flags.Bool("tailscale", false, "also serve to your own devices over Tailscale")
	case "status":
		asJSON = flags.Bool("json", false, "print JSON")
	case "state":
		brief = flags.Bool("brief", false, "only what planning needs")
	case "settings":
		test = flags.String("test", "", "full test `command`")
		quick = flags.String("quick", "", "what agents may run themselves")
	case "merge", "sync", "test", "blame", "land":
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			return fmt.Errorf("usage: integrator %s <topic>", cmd)
		}
		topic, rest = rest[0], rest[1:]
		switch cmd {
		case "test":
			again = flags.Bool("again", false, "run even if this code has a result")
		case "blame":
			line = flags.String("cmd", "", "`command` that runs only the failed tests")
		case "land":
			title = flags.String("title", "", "title for a new PR")
		}
	case "policy":
		told = flags.String("told", "", "comma-separated `ids` of the agents that got the message")
	case "update", "stop", "clean":
	default:
		return errors.New(usage)
	}
	if err := flags.Parse(rest); errors.Is(err, flag.ErrHelp) {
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
		return start(ctx, r, *port, *thread, *share, out)
	case "status":
		return status(r, *asJSON, out)
	case "state":
		s, err := readState(r.dir)
		if err != nil {
			return err
		}
		var v any = s
		if *brief {
			v = state.Brief(s)
		}
		return json.NewEncoder(out).Encode(v)
	case "update":
		return update(r, os.Stdin, out)
	case "stop":
		return stop(r, out)
	case "settings":
		return settings(r, *test, *quick, out)
	case "policy":
		return policy(r, *told, out)
	}

	s, err := active(r)
	if err != nil {
		return err
	}
	e, err := ops.Load(r.root, r.name, r.dir, s)
	if err != nil {
		return err
	}
	defer kick(r)
	var res any
	switch cmd {
	case "merge":
		res, err = e.Merge(ctx, topic)
	case "sync":
		res, err = e.Sync(ctx, topic)
	case "test":
		var t state.Test
		var cached bool
		t, cached, err = e.Test(ctx, topic, *again)
		res = map[string]any{"ok": t.OK, "cached": cached, "seconds": t.Seconds, "log": t.Log}
	case "blame":
		if *line == "" {
			return errors.New("--cmd is required: the command that runs only the failed tests")
		}
		res, err = e.Blame(ctx, topic, *line)
	case "land":
		res, err = e.Land(ctx, topic, *title)
	case "clean":
		res, err = e.Clean(ctx)
	}
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

// active returns the current snapshot, which only a running watcher keeps true.
func active(r repo) (state.Snapshot, error) {
	on, err := locked(r.dir)
	if err != nil {
		return state.Snapshot{}, err
	}
	if !on {
		return state.Snapshot{}, errors.New("not running: run integrator start first")
	}
	return readState(r.dir)
}

// kick has the watcher show a change at once; else it shows at the next refresh.
func kick(r repo) {
	if info, err := readRun(r.dir); err == nil && info.PID > 1 {
		_ = syscall.Kill(info.PID, syscall.SIGUSR1)
	}
}

func policy(r repo, told string, out io.Writer) error {
	if told != "" {
		defer kick(r)
		return state.EditSettings(r.dir, func(s *state.Settings) error {
			for _, id := range strings.Split(told, ",") {
				if id = strings.TrimSpace(id); id != "" && !slices.Contains(s.Told, id) {
					s.Told = append(s.Told, id)
				}
			}
			return nil
		})
	}
	s, err := state.ReadSettings(r.dir)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, ops.Policy(s))
	return err
}

func settings(r repo, test, quick string, out io.Writer) error {
	if test != "" || quick != "" {
		if err := state.EditSettings(r.dir, func(s *state.Settings) error {
			if test != "" {
				s.Test = test
			}
			if quick != "" {
				s.Quick = quick
			}
			return nil
		}); err != nil {
			return err
		}
	}
	s, err := state.ReadSettings(r.dir)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(s)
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

func readState(dir string) (state.Snapshot, error) {
	var s state.Snapshot
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return s, errors.New("no state yet: run integrator start, or try again in a few seconds")
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

// update stores the agent's plan and has the watcher show it at once.
// shortcut: two updates at the same time can lose one, lock when more than one agent plans.
func update(r repo, in io.Reader, out io.Writer) error {
	s, err := active(r)
	if err != nil {
		return err
	}
	// The snapshot can be older than the user's last click.
	if s.Controls, err = state.ReadControls(r.dir); err != nil {
		return err
	}
	path := filepath.Join(r.dir, "plan.json")
	plan, err := state.ReadPlan(path)
	if err != nil {
		return err
	}
	plan, done, err := plan.Apply(in, s, time.Now())
	if err != nil {
		return err
	}
	if err := state.WriteJSON(path, plan); err != nil {
		return err
	}
	if len(done) > 0 {
		err := state.EditControls(r.dir, func(c *state.Controls) error {
			c.Requests = slices.DeleteFunc(c.Requests, func(q state.Request) bool { return slices.Contains(done, q.ID) })
			return nil
		})
		if err != nil {
			return err
		}
	}
	kick(r)
	fmt.Fprintf(out, "plan stored: %d topic(s), %d summary(ies), %d subagent(s)\n", len(plan.Topics), len(plan.Summaries), len(plan.Subagents))
	return nil
}

func readRun(dir string) (runInfo, error) {
	var info runInfo
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(b, &info)
}

func start(ctx context.Context, r repo, port int, thread string, share bool, out io.Writer) error {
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

	// Between two runs the agents went back to their usual rules.
	if err := state.EditSettings(r.dir, func(s *state.Settings) error { s.Told = nil; return nil }); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("cannot listen on port %d, pick another with --port: %w", port, err)
	}
	defer ln.Close()

	ref := git.DefaultRef(ctx, r.root)
	predictor, err := git.NewPredictor(r.root, filepath.Join(r.dir, "predict"))
	if err != nil {
		return err
	}
	defer predictor.Reset() // it holds copies of uncommitted files
	w, err := watch.New(watch.Config{
		Repo: r.name, Root: r.root, DefaultRef: ref, StateDir: r.dir, Thread: thread,
		Predict: predictor.Predict,
		T3:      t3.Client{Run: t3.Exec},
		Worktrees: func(ctx context.Context) ([]git.Worktree, error) {
			list, err := git.List(ctx, r.root)
			// The integrator's own worktrees are not somebody's work.
			own := ops.Trees(r.dir) + string(filepath.Separator)
			return slices.DeleteFunc(list, func(w git.Worktree) bool { return strings.HasPrefix(w.Path, own) }), err
		},
		Tip:      func(ctx context.Context, branch string) string { return git.Tip(ctx, r.root, branch) },
		Ancestor: func(ctx context.Context, a, b string) (bool, error) { return git.Ancestor(ctx, r.root, a, b) },
		Scan:     func(ctx context.Context, wt git.Worktree) git.Worktree { return git.Scan(ctx, wt, ref) },
		Now:      time.Now,
	})
	if err != nil {
		return err
	}
	// Never leave another run's snapshot to pass for this one's.
	if err := os.Remove(filepath.Join(r.dir, "state.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	addr := ln.Addr().(*net.TCPAddr)
	var remote tailnet
	if share {
		// The local page is worth having even when sharing fails.
		if remote, err = shareOnTailnet(ctx, addr.Port); err != nil {
			fmt.Fprintln(out, "integrator: not shared over Tailscale:", err)
		}
	}
	url := fmt.Sprintf("http://127.0.0.1:%d", addr.Port)
	srv := &http.Server{
		Handler:           guard(addr.Port, remote, web.Handler(w, web.Actions{Dir: r.dir, Token: web.NewToken(), Kick: w.Clicked, Page: devPage()})),
		ReadHeaderTimeout: 5 * time.Second,
		// Ends streaming requests on shutdown, which would otherwise wait for them.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	if err := state.WriteJSON(runFile, runInfo{os.Getpid(), url, remote.url, thread, time.Now()}); err != nil {
		return err
	}
	defer os.Remove(runFile)
	fmt.Fprintf(out, "integrator: watching %s at %s\n", r.name, url)
	if remote.url != "" {
		fmt.Fprintln(out, "integrator: your devices:", remote.url)
	}

	kicks := make(chan os.Signal, 1)
	signal.Notify(kicks, syscall.SIGUSR1)
	defer signal.Stop(kicks)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-kicks:
				w.Kick()
			}
		}
	}()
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
			v["tailnetUrl"], v["thread"] = info.Tailnet, info.Thread
		}
		if err := json.NewEncoder(out).Encode(v); err != nil {
			return err
		}
	case active:
		fmt.Fprintf(out, "active: %s %s %s\n", r.name, info.URL, info.Tailnet)
	default:
		fmt.Fprintf(out, "inactive: %s\n", r.name)
	}
	if devDir != "" && !asJSON {
		fmt.Fprintf(out, "development build, skill: %s\n", filepath.Join(devDir, "../claude-files/skills/sestu-integrator/SKILL.md"))
	}
	if !active {
		return errInactive
	}
	return nil
}

func devPage() string {
	if devDir == "" {
		return ""
	}
	return filepath.Join(devDir, "internal/web/page")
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
