package app

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// RunnerExecutor runs agents on an ssh runner: it starts claude
// there and reads its transcripts there (agents.Executor), and it brings the
// runner up. One serves every agent on the runner.
type RunnerExecutor interface {
	agents.Executor
	// Connect starts the runner if it is not connected and returns once it
	// is, or with the error that kept it from starting. Cancelling ctx
	// stops the wait, not the start.
	Connect(ctx context.Context) error
	// CheckMCP checks, from the runner's machine, that an agent there with the
	// given token can reach the MCP server at url. The error says why not.
	CheckMCP(ctx context.Context, url, token string) error
}

// ErrRunnerNotAllowed is returned for a runner the idea does not allow, or
// that is not configured, or for runner settings that break the rules. It is
// store.ErrRunnerNotAllowed, so that the web UI can tell it apart.
var ErrRunnerNotAllowed = store.ErrRunnerNotAllowed

// RunnerConfig returns the runner configuration: without a runners.json,
// only host.
func (a *App) RunnerConfig() *runners.Config { return a.runnersCfg() }

// runnersCfg returns the runner configuration; without one, only host.
func (a *App) runnersCfg() *runners.Config {
	if a.opts.Runners == nil {
		return runners.Default()
	}
	return a.opts.Runners
}

// multiRunner reports whether runners other than host are configured. If not,
// nothing about runners reaches the agents, as before runners existed.
func (a *App) multiRunner() bool {
	return len(a.runnersCfg().Runners()) > 1
}

// IdeaRunners returns the runners an idea's subagents may run on now, in the
// order of the configuration (host first), and the default. Allowed runners
// that are not configured are left out; the default is empty if it is one of
// them.
func (a *App) IdeaRunners(ideaID string) (allowed []string, def string, err error) {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return nil, "", err
	}
	allowed, def = a.usableRunners(idea.Runners)
	return allowed, def, nil
}

func (a *App) usableRunners(r store.IdeaRunners) (allowed []string, def string) {
	names := r.AllowedOrHost()
	for _, run := range a.runnersCfg().Runners() {
		if slices.Contains(names, run.Name) {
			allowed = append(allowed, run.Name)
		}
	}
	if d := r.DefaultOrHost(); slices.Contains(allowed, d) {
		def = d
	}
	return allowed, def
}

// checkRunner returns the runner name if the idea allows it and it is
// configured; an empty name means the idea's default.
func (a *App) checkRunner(ideaID, name string) (string, error) {
	allowed, def, err := a.IdeaRunners(ideaID)
	if err != nil {
		return "", err
	}
	if name == "" {
		if def == "" {
			return "", fmt.Errorf("%w: the idea's default runner is not configured; pass runner, one of: %s", ErrRunnerNotAllowed, strings.Join(allowed, ", "))
		}
		return def, nil
	}
	if !slices.Contains(allowed, name) {
		return "", fmt.Errorf("%w: runner %q is not one of the runners this idea allows: %s", ErrRunnerNotAllowed, name, strings.Join(allowed, ", "))
	}
	return name, nil
}

// inputRunner checks the runner the user chose for an input on memo (nil for
// the idea) and returns what the input stores: the chosen runner if it
// differs from the memo's runner, or for the idea from its default, and empty
// otherwise.
func (a *App) inputRunner(ideaID string, memo *store.Memo, chosen string) (string, error) {
	if chosen == "" {
		return "", nil
	}
	if _, err := a.checkRunner(ideaID, chosen); err != nil {
		return "", err
	}
	base := ""
	if memo != nil {
		base = store.RunnerOrHost(memo.Runner)
	} else if _, def, err := a.IdeaRunners(ideaID); err == nil {
		base = def
	}
	if chosen == base {
		return "", nil
	}
	return chosen, nil
}

// callerRunner is the runner of the agent behind c, as stored: memos carry
// the runner of the agent that wrote them. Control agents run on host.
func (a *App) callerRunner(c Caller) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ag, err := a.lookupLocked(c.IdeaID, c.AgentID); err == nil && ag.rec.Role == store.RoleSubagent {
		return ag.rec.Runner
	}
	return ""
}

// storedRunner is how a runner name is stored: empty for host.
func storedRunner(name string) string {
	if name == store.HostRunner {
		return ""
	}
	return name
}

// runnerOf returns the configured runner an agent record runs on; ok is
// false if it is not configured (any longer).
func (a *App) runnerOf(rec store.AgentRecord) (*runners.Runner, bool) {
	return a.runnersCfg().Get(store.RunnerOrHost(rec.Runner))
}

// onHost reports whether an agent runs on this machine: a control agent, or
// one on the runner host or another runner of type host.
func (a *App) onHost(rec store.AgentRecord) bool {
	if rec.Role == store.RoleControl {
		return true
	}
	r, ok := a.runnerOf(rec)
	return ok && r.Type == runners.TypeHost
}

// executorOf returns the executor of an agent's runner, or nil if it runs on
// this machine.
func (a *App) executorOf(rec store.AgentRecord) (RunnerExecutor, error) {
	name := store.RunnerOrHost(rec.Runner)
	if a.onHost(rec) {
		return nil, nil
	}
	if _, ok := a.runnerOf(rec); !ok {
		return nil, fmt.Errorf("runner %s is not configured in runners.json", name)
	}
	ex := a.opts.Executors[name]
	if ex == nil {
		return nil, fmt.Errorf("runner %s cannot be started: the app has no executor for it", name)
	}
	return ex, nil
}

// waitForRunner brings up ag's runner before a turn and checks that the agent
// will reach the app from there, marking ag as waiting meanwhile. The error
// wraps agents.ErrNoTools if it won't. It is called without a.mu held.
func (a *App) waitForRunner(ctx context.Context, ag *agent, ex RunnerExecutor) error {
	a.mu.Lock()
	ag.waiting = true
	name := store.RunnerOrHost(ag.rec.Runner)
	url, token := a.agentMCPURL(ag.rec), ag.token
	a.events.publish(ag.rec.IdeaID)
	a.mu.Unlock()
	err := ex.Connect(ctx)
	if err == nil {
		if err = ex.CheckMCP(ctx, url, token); err != nil {
			err = fmt.Errorf("runner %s: claude was not started, because it would have no memo tools: %w: %w", name, agents.ErrNoTools, err)
		}
	}
	a.mu.Lock()
	ag.waiting = false
	a.events.publish(ag.rec.IdeaID)
	a.mu.Unlock()
	if err != nil && ctx.Err() == nil && !strings.Contains(err.Error(), "runner "+name) {
		return fmt.Errorf("runner %s did not start: %w", name, err)
	}
	return err
}

// RunnersChanged tells every idea's pages that a runner's state changed, for
// the executors' change callbacks.
func (a *App) RunnersChanged() { a.events.publishAll() }

// RunnerStatuser is a RunnerExecutor that can report its runner's state for
// the UI. Executors that cannot are shown without a state.
type RunnerStatuser interface {
	RunnerStatus() runners.Status
}

// RunnerStatus returns the state of a configured runner for the UI. Host
// runners and runners without an executor that reports one have StateNone.
func (a *App) RunnerStatus(name string) runners.Status {
	if s, ok := a.opts.Executors[name].(RunnerStatuser); ok {
		return s.RunnerStatus()
	}
	return runners.Status{}
}

// agentMCPURL is the MCP server's URL as an agent reaches it from the machine
// it runs on.
func (a *App) agentMCPURL(rec store.AgentRecord) string {
	if r, ok := a.runnerOf(rec); ok && rec.Role == store.RoleSubagent && r.Type == runners.TypeSSH {
		return remoteMCPURL(a.opts.MCPURL)
	}
	return a.opts.MCPURL
}

// remoteMCPURL is the MCP URL for agents on an ssh runner: the runner's
// connection forwards 127.0.0.1:<port> there to the app's port, on IPv4 only,
// so "localhost" would not do (curl and others try ::1 first).
func remoteMCPURL(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	p.Host = net.JoinHostPort("127.0.0.1", p.Port())
	return p.String()
}

// SetIdeaRunners sets the runners an idea's subagents may run on and the
// default, for the user. At least one must be allowed, every one must be
// configured unless the idea allowed it already (a runner removed from
// runners.json stays until the user unticks it), and the default must be an
// allowed, configured runner. The control agent is told with its next
// prompt. Errors wrap ErrRunnerNotAllowed.
func (a *App) SetIdeaRunners(ideaID string, allowed []string, def string) error {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return err
	}
	r, err := a.cleanIdeaRunners(idea.Runners.AllowedOrHost(), allowed, def)
	if err != nil {
		return err
	}
	changed, err := a.st.SetIdeaRunners(ideaID, r)
	if err != nil || !changed {
		return err
	}
	if err := a.st.NoteSettingChange(ideaID, store.SettingRunners); err != nil {
		log.Printf("app: note runners change of idea %s: %v", ideaID, err)
	}
	a.events.publish(ideaID)
	return nil
}

// cleanIdeaRunners checks runner settings by the rules of SetIdeaRunners,
// where before are the runners the idea allowed so far, and returns them as
// stored: without duplicates, and zero for host alone.
func (a *App) cleanIdeaRunners(before, allowed []string, def string) (store.IdeaRunners, error) {
	if len(allowed) == 0 {
		return store.IdeaRunners{}, fmt.Errorf("%w: allow at least one runner", ErrRunnerNotAllowed)
	}
	cfg := a.runnersCfg()
	var clean []string
	for _, n := range allowed {
		if slices.Contains(clean, n) {
			continue
		}
		if _, ok := cfg.Get(n); !ok && !slices.Contains(before, n) {
			return store.IdeaRunners{}, fmt.Errorf("%w: runner %q is not configured", ErrRunnerNotAllowed, n)
		}
		clean = append(clean, n)
	}
	if _, ok := cfg.Get(def); !ok || !slices.Contains(clean, def) {
		return store.IdeaRunners{}, fmt.Errorf("%w: the default runner %q must be allowed and configured", ErrRunnerNotAllowed, def)
	}
	if slices.Equal(clean, []string{store.HostRunner}) && def == store.HostRunner {
		return store.IdeaRunners{}, nil // the same, and leaves idea.json as it was
	}
	return store.IdeaRunners{Allowed: clean, Default: def}, nil
}

// SetIdeaInstructions sets the user's instructions for the idea's control
// agent, Markdown. The control agent is told with its next prompt.
func (a *App) SetIdeaInstructions(ideaID, md string) error {
	changed, err := a.st.SetIdeaInstructions(ideaID, strings.TrimSpace(md))
	if err != nil || !changed {
		return err
	}
	if err := a.st.NoteSettingChange(ideaID, store.SettingInstructions); err != nil {
		log.Printf("app: note instructions change of idea %s: %v", ideaID, err)
	}
	a.events.publish(ideaID)
	return nil
}

// runnersSection is the Runners section of the control agent's prompt for
// the idea, empty if only host is configured.
func (a *App) runnersSection(idea store.Idea) string {
	if !a.multiRunner() {
		return ""
	}
	allowed, def := a.usableRunners(idea.Runners)
	return strings.TrimSpace(a.runnersCfg().PromptSection(allowed, def))
}

// ideaSettingsLocked is what a control agent's first prompt in a new session
// starts with: the runners it can choose from and the user's instructions for
// the idea. Empty if there are none. The settings count as told from now on.
func (a *App) ideaSettingsLocked(ideaID string) string {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		log.Printf("app: idea settings: %v", err)
		return ""
	}
	if _, err := a.st.TakeSettingChanges(ideaID); err != nil {
		log.Printf("app: idea settings: %v", err)
	}
	var parts []string
	if s := a.runnersSection(idea); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(idea.Instructions); s != "" {
		parts = append(parts, "## Instructions for this idea\n\n"+s)
	}
	if len(parts) == 0 {
		return ""
	}
	return "[idea settings]\n" + strings.Join(parts, "\n\n")
}

// settingsNoteLocked tells a control agent which idea settings the user
// changed since a control agent of the idea was last told, to be put after a
// message. Empty if none. They count as told from now on.
func (a *App) settingsNoteLocked(ideaID string) string {
	changed, err := a.st.TakeSettingChanges(ideaID)
	if err != nil {
		log.Printf("app: settings changes: %v", err)
		return ""
	}
	if len(changed) == 0 {
		return ""
	}
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		log.Printf("app: settings changes: %v", err)
		return ""
	}
	note := "\n\n[note from the app: idea settings]"
	if slices.Contains(changed, store.SettingRunners) {
		allowed, def := a.usableRunners(idea.Runners)
		note += fmt.Sprintf("\nThe user changed the allowed runners: %s", strings.Join(allowed, ", "))
		if def != "" {
			note += fmt.Sprintf(" (default %s)", def)
		}
		note += ". Agents on a runner that is no longer allowed cannot be continued with send_to_agent."
		if s := a.runnersSection(idea); s != "" {
			note += "\n\n" + s
		}
	}
	if slices.Contains(changed, store.SettingInstructions) {
		if s := strings.TrimSpace(idea.Instructions); s != "" {
			note += "\nThe user changed this idea's instructions. They now read:\n\n## Instructions for this idea\n\n" + s
		} else {
			note += "\nThe user removed this idea's instructions."
		}
	}
	return note
}

// MultiRunner reports whether runners other than host are configured.
// Without them, agents hear nothing about runners.
func (a *App) MultiRunner() bool { return a.multiRunner() }
