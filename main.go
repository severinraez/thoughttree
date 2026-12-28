// Command thoughttree runs the thoughttree app: the web UI, the MCP server
// the agents use, and the agents themselves.
//
// "thoughttree runner" runs the other side of a runner instead: started by
// the app on another machine (over ssh), it runs claude there for the app,
// speaking the protocol of package remote over its stdin and stdout.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/mcpserver"
	"github.com/severinraez/thoughttree/remote"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
	"github.com/severinraez/thoughttree/web"
)

func main() {
	// A subcommand comes before the flags, so it is dispatched before
	// flag.Parse.
	if len(os.Args) > 1 && os.Args[1] == "runner" {
		if err := runner(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(); err != nil {
		if errors.Is(err, errNotSetUp) {
			os.Exit(1) // setUp has said what to do
		}
		log.Fatal(err)
	}
}

// runner is "thoughttree runner": it serves the app on stdin and stdout
// until stdin ends or it gets a signal to stop. Its log goes to stderr,
// which the app logs.
func runner(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("runner takes no arguments, got %q", args)
	}
	// SIGHUP too: the ssh session may end that way.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	return remote.Serve(ctx, os.Stdin, os.Stdout, remote.ServeOptions{
		Log: log.New(os.Stderr, "runner: ", log.LstdFlags),
	})
}

func run() error {
	ideas := flag.String("ideas", "", "directory that holds the ideas, one folder per idea (required; created if missing)")
	workdir := flag.String("workdir", ".", "directory subagents work in")
	addr := flag.String("addr", "localhost:8080", "address to listen on")
	launcher := flag.String("launcher", "scripts/nagent", "program that runs claude for subagents in a sandbox, called as `launcher <workdir> <claude args...>`; empty runs plain claude with its tools approved, which is only safe if the app itself runs in a sandbox. Not used if the runners file gives the runner host a claude command")
	maxSubagents := flag.Int("max-subagents", app.DefaultMaxSubagents, "maximum number of subagents running at once")
	rotateAt := flag.Int("rotate-at", app.DefaultRotateAt, "context size in tokens at which the control agent hands over to a new one")
	warmAfter := flag.Duration("warm-handover-after", app.DefaultWarmHandoverAfter, "how long the control agent may be idle before it hands over while its prompt cache is still warm; 0 turns warm handovers off")
	warmMin := flag.Int("warm-handover-min", app.DefaultWarmHandoverMin, "least context size in tokens at which the control agent does a warm handover")
	model := flag.String("model", app.DefaultModel, "model for the control agent, and for subagents for which it chooses none")
	effort := flag.String("effort", app.DefaultEffort, "effort level of the agents, unless another one is chosen for the idea or the agent: "+strings.Join(agents.EffortLevels, ", "))
	migrateTo := flag.Int("migrate-to", -1, "migrate the ideas directory to this schema version, then exit without starting the app; -1 means don't")
	label := flag.String("label", "", "mark every page with this label and an amber header, to tell a test instance apart; empty leaves the pages unmarked")
	var readDirs []string
	flag.Func("read-dir", "directory subagents may read but not write; repeat for several (nthoughttree passes those from ~/.config/thoughttree/read-dirs)", func(v string) error {
		d, err := filepath.Abs(v)
		if err != nil {
			return err
		}
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			return fmt.Errorf("%s is not a directory", d)
		}
		readDirs = append(readDirs, d)
		return nil
	})
	runnersFile := flag.String("runners", "", "the runners file, which defines where subagents can run besides this machine; empty means ~/.config/thoughttree/runners.json. If the file is missing and -launcher is not given, the app offers to set it up")
	force := flag.Bool("force", false, "with -migrate-to: let a migration down lose data it cannot convert")
	flag.Parse()
	given := map[string]bool{} // the flags on the command line
	flag.Visit(func(f *flag.Flag) { given[f.Name] = true })

	if *ideas == "" {
		return errors.New("-ideas is required")
	}
	ideasDir, err := filepath.Abs(*ideas)
	if err != nil {
		return err
	}
	if *force && *migrateTo == -1 {
		return errors.New("-force is only used with -migrate-to")
	}
	if *migrateTo != -1 {
		return migrate(*addr, ideasDir, *migrateTo, *force)
	}
	workDir, err := filepath.Abs(*workdir)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(workDir); err != nil || !fi.IsDir() {
		return fmt.Errorf("-workdir %s is not a directory", workDir)
	}
	if within(ideasDir, workDir) {
		log.Printf("warning: the ideas directory %s lies inside the workdir %s, so subagents can change ideas directly", ideasDir, workDir)
	}

	// With -launcher, the user has already said how agents run.
	if !given["launcher"] {
		path, err := runnersPath(*runnersFile)
		if err != nil {
			return err
		}
		s := setup{path: path, workDir: workDir, workDirSet: given["workdir"], terminal: onTerminal()}
		if err := setUp(s, os.Stdin, os.Stderr); err != nil {
			return err
		}
	}

	mcpURL, err := mcpURL(*addr)
	if err != nil {
		return err
	}
	runnerCfg, err := loadRunners(*runnersFile)
	if err != nil {
		return err
	}
	command, err := launcherCommand(runnerCfg, *launcher, workDir)
	if err != nil {
		return err
	}
	// Before the app touches the ideas: if the address is taken, another
	// instance may be working on them.
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	// Agents on ssh runners come in through a port of their own, which has no
	// web UI: that has no login, and others may reach the runner's end of the
	// tunnel.
	var agentsLn net.Listener // nil without ssh runners
	if hasSSH(runnerCfg) {
		if agentsLn, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return fmt.Errorf("the port for agents on ssh runners: %w", err)
		}
		defer agentsLn.Close()
	}
	// The executors tell the app when a runner's state changes; the app
	// comes later.
	var theApp atomic.Pointer[app.App]
	executors, err := newExecutors(runnerCfg, *addr, agentsLn, func() {
		if a := theApp.Load(); a != nil {
			a.RunnersChanged()
		}
	})
	if err != nil {
		return err
	}
	st, err := store.Open(ideasDir)
	if err != nil {
		return err
	}
	a, err := app.New(app.Options{
		Store:             st,
		WorkDir:           workDir,
		ReadDirs:          readDirs,
		Launcher:          command,
		MCPURL:            mcpURL,
		MaxSubagents:      *maxSubagents,
		RotateAt:          *rotateAt,
		WarmHandoverAfter: warmHandoverAfter(*warmAfter),
		WarmHandoverMin:   *warmMin,
		Model:             *model,
		Effort:            *effort,
		ReadLimits: func(ctx context.Context) (agents.Limits, error) {
			return agents.ReadLimits(ctx, agents.Config{Dir: workDir})
		},
		Runners:   runnerCfg,
		Executors: executors,
	})
	if err != nil {
		return err
	}
	theApp.Store(a)
	defer closeRunners(executors)

	mux := http.NewServeMux()
	mcpHandler := mcpserver.Handler(a)
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/mcp/", mcpHandler)
	mux.Handle("/", web.Handler(a, web.WithLabel(*label)))
	// Requests get this context, so that cancelling it ends the event streams
	// of open pages and CLI sessions, which otherwise last until the client goes.
	reqCtx, endStreams := context.WithCancel(context.Background())
	defer endStreams()
	base := func(net.Listener) context.Context { return reqCtx }
	srv := &http.Server{Handler: mux, BaseContext: base}
	agentsSrv := &http.Server{Handler: mcpHandler, BaseContext: base} // only what is below /mcp

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 2)
	go func() { errc <- srv.Serve(ln) }()
	if agentsLn != nil {
		go func() { errc <- agentsSrv.Serve(agentsLn) }()
		log.Printf("agents on ssh runners reach the app through %s, which serves only /mcp", agentsLn.Addr())
	}
	log.Printf("ideas in %s, subagents work in %s", ideasDir, workDir)
	if len(readDirs) > 0 {
		log.Printf("subagents may also read %s", strings.Join(readDirs, ", "))
	}
	log.Printf("listening on http://%s", *addr)

	select {
	case err := <-errc:
		a.Close()
		return err
	case <-ctx.Done():
	}
	stop()
	log.Print("shutting down")
	// Stop the agents first: their claude processes may still call the MCP
	// server while they wrap up.
	a.Close()
	endStreams()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, s := range []*http.Server{srv, agentsSrv} {
		if err := s.Shutdown(shutdownCtx); err != nil {
			log.Printf("closing the connections that are still busy: %v", err)
			s.Close()
		}
	}
	return nil
}

// launcherCommand returns the command that starts claude for subagents on the
// runner host: the launcher, unless the runners file gives host a claude
// command of its own. Then the launcher is not needed and need not exist.
func launcherCommand(cfg *runners.Config, launcher, workDir string) ([]string, error) {
	if r, ok := cfg.Get(runners.HostName); ok && r.Claude != nil || launcher == "" {
		return nil, nil
	}
	path, err := filepath.Abs(launcher)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("-launcher: %w (start the app in the thoughttree repository, or give the runner host a claude command in runners.json, see docs/runners.md)", err)
	}
	return []string{path, workDir}, nil
}

// checkHostRunner checks that the claude command of a host runner exists, so
// that a mistyped sandbox is noticed at start, and logs how the runner starts
// claude: whether there is a sandbox is up to that command.
func checkHostRunner(r *runners.Runner) error {
	if r.Claude == nil {
		return nil
	}
	if _, err := exec.LookPath(r.Claude[0]); err != nil {
		return fmt.Errorf("runner %q: claude: %w", r.Name, err)
	}
	approved := "tools are not approved in advance"
	if r.ApproveTools {
		approved = "tools are approved in advance"
	}
	log.Printf("runner %s starts claude on this machine with %q; %s", r.Name, r.Claude, approved)
	return nil
}

// loadRunners reads the runners file at path, or at the default path if path
// is empty, checks the commands of the host runners, and logs what the file
// defines and the warnings about it. A default file that may not be read
// counts as missing.
func loadRunners(path string) (*runners.Config, error) {
	byDefault := path == ""
	if byDefault {
		var err error
		if path, err = runners.DefaultPath(); err != nil {
			return nil, err
		}
	}
	cfg, err := runners.Load(path)
	if byDefault && errors.Is(err, fs.ErrPermission) {
		// As in the sandbox of nthoughttree and nclaude, which keeps the file
		// out of the agents' reach and blocks ssh anyway.
		log.Printf("cannot read %s, so subagents run only on this machine (expected in the sandbox)", path)
		cfg, err = runners.Default(), nil
	}
	if err != nil {
		return nil, err
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, w := range cfg.Warnings(runners.MeltShares, home) {
			log.Printf("warning: %s", w)
		}
	}
	var names []string
	for _, r := range cfg.Runners() {
		names = append(names, r.Name)
		if r.Type == runners.TypeHost {
			if err := checkHostRunner(r); err != nil {
				return nil, err
			}
		}
	}
	if len(names) > 1 {
		log.Printf("runners from %s: %s", path, strings.Join(names, ", "))
	}
	return cfg, nil
}

func hasSSH(cfg *runners.Config) bool {
	return slices.ContainsFunc(cfg.Runners(), func(r *runners.Runner) bool { return r.Type == runners.TypeSSH })
}

// newExecutors returns the executors of cfg's ssh runners. Their connections
// forward the port of addr, the app's address, on the runner to agentsLn here;
// agentsLn may be nil if there are no ssh runners. onChange is called when a
// runner's state changes.
func newExecutors(cfg *runners.Config, addr string, agentsLn net.Listener, onChange func()) (map[string]app.RunnerExecutor, error) {
	executors := map[string]app.RunnerExecutor{}
	if !hasSSH(cfg) {
		return executors, nil
	}
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("-addr: %w", err)
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		return nil, fmt.Errorf("-addr: port %q: %w", p, err)
	}
	agentsPort := agentsLn.Addr().(*net.TCPAddr).Port
	for _, r := range cfg.Runners() {
		if r.Type != runners.TypeSSH {
			continue
		}
		opts := remote.OptionsFor(r, port, agentsPort)
		opts.Log = log.Printf
		opts.OnChange = onChange
		executors[r.Name] = runnerExecutor{remote.NewExecutor(opts)}
	}
	return executors, nil
}

// runnerExecutor adapts *remote.Executor to app.RunnerExecutor, whose
// Connect only reports whether the runner came up. Run, SessionExists,
// SessionCost and Stop are promoted from the embedded Executor; Connect here
// shadows its Connect.
type runnerExecutor struct{ *remote.Executor }

var (
	_ app.RunnerStatuser = runnerExecutor{}
	_ app.RunnerStopper  = runnerExecutor{}
)

func (r runnerExecutor) Connect(ctx context.Context) error {
	_, err := r.Executor.Connect(ctx)
	return err
}

// RunnerStatus reports the runner's state for the UI (app.RunnerStatuser).
func (r runnerExecutor) RunnerStatus() runners.Status {
	st := r.Status()
	s := runners.Status{State: runners.State(st.State), Version: st.Info.Version, ClaudeVersion: st.Info.ClaudeVersion}
	if st.Err != nil {
		s.Err = st.Err.Error()
	}
	return s
}

// closeRunners ends the runners' connections at app exit, all at the same
// time, and waits for them. Each runs its stop command if its start started
// the runner's machine.
func closeRunners(executors map[string]app.RunnerExecutor) {
	ctx, cancel := context.WithTimeout(context.Background(), remote.DefaultStopTimeout+15*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, ex := range executors {
		r, ok := ex.(runnerExecutor)
		if !ok {
			continue
		}
		wg.Go(func() {
			if err := r.Close(ctx); err != nil {
				log.Print(err)
			}
		})
	}
	wg.Wait()
}

// migrate migrates the ideas directory to schema version to. Like the app,
// it first takes addr, so that it does not change the ideas under an app
// running there.
func migrate(addr, ideasDir string, to int, force bool) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("%w (is the app running? stop it before migrating)", err)
	}
	defer ln.Close()
	if err := store.Migrate(ideasDir, to, force, log.Printf); err != nil {
		return err
	}
	log.Printf("ideas in %s are at schema version %d", ideasDir, to)
	return nil
}

// within reports whether path lies inside dir (or is dir).
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// mcpURL returns the URL agents use to reach the MCP server at addr.
func mcpURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("-addr: %w", err)
	}
	if host == "" || net.ParseIP(host) != nil && net.ParseIP(host).IsUnspecified() {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port) + "/mcp", nil
}

// warmHandoverAfter maps the flag's 0, which turns warm handovers off, to the
// negative value app.Options takes for it.
func warmHandoverAfter(d time.Duration) time.Duration {
	if d <= 0 {
		return -1
	}
	return d
}
