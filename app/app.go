// Package app is thoughttree's orchestrator. It owns the agent sessions and
// their mailboxes, enforces the limits, writes the prompts, rotates control
// agents, and publishes change events. It changes ideas only through the
// store, when agents ask it to through tool calls or the user gives input.
package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// Defaults for Options fields left zero.
const (
	DefaultModel             = "opus"
	DefaultEffort            = "medium"
	DefaultMaxSubagents      = 10
	DefaultRotateAt          = 250_000
	DefaultWarmHandoverAfter = 55 * time.Minute
	DefaultWarmHandoverMin   = 50_000
)

// SubagentCompactAt is the context size, in tokens, near which claude compacts
// a subagent's conversation. The control agent is replaced at
// Options.RotateAt instead.
const SubagentCompactAt = 400_000

// SubagentTools are the built-in tools a subagent may be given.
var SubagentTools = []string{"WebSearch", "WebFetch", "Read", "Glob", "Grep", "Write", "Edit", "Bash"}

// SubagentModels are the models the control agent may choose from for a
// subagent. They are claude's aliases, which stand for the latest version of
// each that the claude running the agent knows.
var SubagentModels = []string{"opus", "sonnet", "haiku"}

// MCP tool names as Claude sees them.
const (
	mcpServerName  = "thoughttree"
	mcpToolPrefix  = "mcp__" + mcpServerName + "__"
	controlAllowed = mcpToolPrefix + "*"
)

// queryTools are the MCP tools every agent may use.
var queryTools = []string{
	mcpToolPrefix + ToolGetIdea,
	mcpToolPrefix + ToolGetMemo,
	mcpToolPrefix + ToolSearchMemos,
	mcpToolPrefix + ToolGetImage,
}

// subagentMCPTools are the MCP tools a subagent may use: the query tools,
// creating, updating and editing memos, and moving images and files.
var subagentMCPTools = append(slices.Clone(queryTools),
	mcpToolPrefix+ToolCreateMemo,
	mcpToolPrefix+ToolUpdateMemo,
	mcpToolPrefix+ToolEditMemo,
	mcpToolPrefix+ToolAddImage,
	mcpToolPrefix+ToolAddFile,
	mcpToolPrefix+ToolGetFile,
	mcpToolPrefix+ToolLinkMemos,
	mcpToolPrefix+ToolListHelperChanges,
)

// Options configure an App.
type Options struct {
	// Store holds ideas, memos and agent records. Required.
	Store *store.Store
	// WorkDir is the directory subagents work in, unless their runner has one
	// of its own.
	WorkDir string
	// Launcher is the argv prefix that runs claude for subagents, for
	// example a sandbox wrapper. Nil means plain claude. The control agent
	// always runs plain claude. It applies to the runner host unless Runners
	// gives that a claude command of its own.
	Launcher []string
	// ReadDirs are directories subagents may read but not write, as absolute
	// paths. Subagents get them as --add-dir and are told about them in
	// their system prompt; the launcher gets them in NONO_READ_DIRS so that
	// its sandbox grants them read-only. The sandbox enforces read-only.
	ReadDirs []string
	// MCPURL is the URL of the app's MCP server, given to every agent.
	MCPURL string
	// MaxSubagents is how many subagents may run at once (default 10).
	MaxSubagents int
	// RotateAt is the control agent's context size, in tokens, at which it
	// is asked to finish work (default 250000).
	RotateAt int
	// Model selects the model of the control agents, and of subagents for
	// which none was chosen (default opus). The app always names a model, so
	// claude's own setting does not apply and the app can show the model.
	Model string
	// Effort is the effort level of agents for which neither the user nor the
	// control agent chose one (default medium), one of agents.EffortLevels.
	// Like Model, it is always passed on.
	Effort string
	// Starter creates sessions; nil means ClaudeStarter.
	Starter Starter
	// ReadLimits reads the usage limits of the user's account; nil means
	// they are not shown.
	ReadLimits func(context.Context) (agents.Limits, error)
	// WarmHandoverAfter is how long a control agent may be idle before it
	// hands over while its prompt cache is still warm (default 55 minutes);
	// negative turns warm handovers off.
	WarmHandoverAfter time.Duration
	// WarmHandoverMin is the least context size, in tokens, at which a
	// control agent does a warm handover (default 50000).
	WarmHandoverMin int
	// AfterFunc runs f in its own goroutine after d and returns a function
	// that stops it; nil means time.AfterFunc. Tests replace it with a fake
	// clock.
	AfterFunc func(d time.Duration, f func()) (stop func() bool)
	// Runners are the configured runners; nil means only host.
	// ReadDirs and MCPURL apply to host runners; agents on ssh runners get the
	// runner's claude command and reach MCPURL's port on 127.0.0.1.
	Runners *runners.Config
	// Executors run the agents of each ssh runner, by runner name. An
	// agent on an ssh runner without one fails.
	Executors map[string]RunnerExecutor
}

// Caller identifies the agent behind an MCP request.
type Caller struct {
	IdeaID  string
	AgentID string
	Role    string // store.RoleControl, store.RoleSubagent or store.RoleCLI
	ToolUse string // claude's ID of the tool call; empty if it sent none
	Helper  string // the agent's helper that made the call, once asHelper has found out
	// HelperTask is what that helper does, in a few words.
	HelperTask string
	// CLIKey is the ID of the key a CLI session connected with. AgentID is
	// then the ID of the session, empty until OpenCLISession has given it one.
	CLIKey string
}

// App is the orchestrator. Its methods are safe for concurrent use.
type App struct {
	opts    Options
	st      *store.Store
	starter Starter
	events  *broker

	transcripts *transcripts
	limits      limits
	calls       calls
	transfers   transfers

	ctx    context.Context // cancelled by Close
	cancel context.CancelFunc
	wg     sync.WaitGroup // mailbox goroutines and watchLimits

	mu        sync.Mutex
	closed    bool
	agents    map[string]*agent                 // ideaID/agentID → agent
	tokens    map[string]*agent                 // bearer token → agent
	control   map[string]*agent                 // ideaID → current control agent
	summaries map[string]string                 // ideaID → summary of the last rotated-out control agent
	resetting map[string]bool                   // ideaID → the user is resetting its agents
	warm      map[string]*warmTimer             // ideaID → the timer of the control agent's warm handover
	toolDocs  func(role string) []store.ToolDoc // see SetToolDocs
	cli       cliSessions                       // the user's own CLI sessions
	stopping  map[string]bool                   // runner name → the user's Stop runner is running its stop command
	// layoutMu serializes changes to layouts. Whoever holds it must not take
	// mu; mu may be held when taking it.
	layoutMu sync.Mutex
}

// agent is the app's in-memory state of one agent. All fields are guarded
// by App.mu.
type agent struct {
	rec   store.AgentRecord // its Queue is the agent's mailbox
	token string
	cfg   agents.Config
	sess  Session

	// cfg.AppendSystemPrompt is prompt, the app's part, followed by user,
	// the user's instructions for subagents (see useInstructionsLocked).
	prompt, user string

	active     bool               // a mailbox goroutine is running for it
	cancelCall context.CancelFunc // cancels the running turn
	cancelled  bool               // the running turn was cancelled, not cut off by Close
	turn       time.Time          // when the running turn began
	waiting    bool               // the turn waits for the agent's runner to start
	input      agents.Input       // passes messages into the running turn; nil if it takes none
	sent       map[string]bool    // IDs of the messages passed into the running turn

	helpers  []*store.HelperRecord // the oldest first
	stopped  map[string]bool       // IDs of running helpers that the user stopped
	toolUses toolUses              // who made the running turn's tool calls; has its own lock

	doing  doing  // what the running turn is doing; has its own lock
	giving string // ID of the instructions the running turn gives it; "" if it knows them

	finishRequested bool   // control: "finish work" was queued
	retired         bool   // control: finished work; a successor takes over
	toldSuspended   string // control: the suspended subagents it was told about

	// The handover memo of the handover turn running, and its version at the
	// start of the turn: if it is unchanged at the end, the app writes the
	// agent's answer into its State section.
	handoverMemo    string
	handoverVersion int
}

// New returns an App using opts. Agents that a previous process left with
// unfinished work are suspended until the user resumes them or leaves them
// stopped.
func New(opts Options) (*App, error) {
	if opts.Store == nil {
		return nil, errors.New("app: no store")
	}
	if opts.Model == "" {
		opts.Model = DefaultModel
	}
	if opts.Effort == "" {
		opts.Effort = DefaultEffort
	}
	if err := checkEffort(opts.Effort); err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	if opts.MaxSubagents <= 0 {
		opts.MaxSubagents = DefaultMaxSubagents
	}
	if opts.RotateAt <= 0 {
		opts.RotateAt = DefaultRotateAt
	}
	if opts.Starter == nil {
		opts.Starter = ClaudeStarter{}
	}
	if opts.WarmHandoverAfter == 0 {
		opts.WarmHandoverAfter = DefaultWarmHandoverAfter
	}
	if opts.WarmHandoverMin <= 0 {
		opts.WarmHandoverMin = DefaultWarmHandoverMin
	}
	if opts.AfterFunc == nil {
		opts.AfterFunc = func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{
		opts:        opts,
		st:          opts.Store,
		starter:     opts.Starter,
		events:      newBroker(),
		transcripts: newTranscripts(opts.Store),
		limits:      limits{wake: make(chan struct{}, 1)},
		ctx:         ctx,
		cancel:      cancel,
		agents:      make(map[string]*agent),
		tokens:      make(map[string]*agent),
		control:     make(map[string]*agent),
		summaries:   make(map[string]string),
		resetting:   make(map[string]bool),
		warm:        make(map[string]*warmTimer),
	}
	if err := a.restore(); err != nil {
		cancel()
		return nil, err
	}
	if opts.ReadLimits != nil {
		a.wg.Add(1)
		go a.watchLimits()
	}
	return a, nil
}

// restore loads the agent records of all ideas and places memos that have no
// position yet.
func (a *App) restore() error {
	ideas, err := a.st.Ideas()
	if err != nil {
		return fmt.Errorf("app: restore: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, idea := range ideas {
		var orphaned []store.Message // a retired control agent did not get to hand these over
		if err := a.restoreCLILocked(idea); err != nil {
			return fmt.Errorf("app: restore CLI sessions of idea %s: %w", idea.ID, err)
		}
		if err := a.restoreLayout(idea.ID); err != nil {
			return fmt.Errorf("app: restore layout of idea %s: %w", idea.ID, err)
		}
		recs, err := a.st.Agents(idea.ID)
		if err != nil {
			return fmt.Errorf("app: restore agents of idea %s: %w", idea.ID, err)
		}
		for _, rec := range recs {
			// A record must not grant more than spawning does. Nil stays
			// nil: the tools are unknown.
			rec.Tools = slices.DeleteFunc(rec.Tools, func(t string) bool {
				if slices.Contains(SubagentTools, t) {
					return false
				}
				log.Printf("app: restore agent %s: dropped tool %q, which is not allowed", rec.ID, t)
				return true
			})
			if rec.Model != "" && !slices.Contains(SubagentModels, rec.Model) {
				log.Printf("app: restore agent %s: dropped model %q, which is not allowed", rec.ID, rec.Model)
				rec.Model = ""
			}
			if rec.Effort != "" && checkEffort(rec.Effort) != nil {
				log.Printf("app: restore agent %s: dropped effort %q, which does not exist", rec.ID, rec.Effort)
				rec.Effort = ""
			}
			ag, err := a.register(rec)
			if err != nil {
				return err
			}
			if err := a.restoreHelpers(ag); err != nil {
				return fmt.Errorf("app: restore helpers of agent %s: %w", rec.ID, err)
			}
			if rec.Role == store.RoleControl {
				// Records are oldest first, so the last control agent wins.
				if rec.Status == store.StatusFinished {
					ag.retired = true
					delete(a.control, idea.ID)
					a.summaries[idea.ID] = rec.Result
					orphaned = append(orphaned, rec.Queue...)
				} else {
					a.control[idea.ID] = ag
				}
			}
			if rec.Status == store.StatusRunning || rec.Status == store.StatusSuspended {
				a.restoreSuspendedLocked(ag)
			}
		}
		if len(orphaned) > 0 {
			if err := a.adoptLocked(idea.ID, orphaned); err != nil {
				return err
			}
		}
		// Those that a crash left behind.
		a.dropPlaceholders(idea.ID, func(id string) bool { return !a.hasInputLocked(idea.ID, id) })
		if idea.Resetting {
			a.resetting[idea.ID] = true
			a.finishResetLocked(idea.ID)
		}
	}
	return nil
}

// Close cuts off all running turns and waits for the mailboxes to stop. Agents
// that have unfinished work then, or get a message later, are suspended.
func (a *App) Close() {
	a.mu.Lock()
	a.closed = true
	for id := range a.warm {
		a.stopWarmLocked(id)
	}
	running := 0
	for _, ag := range a.agents {
		if ag.rec.Status == store.StatusRunning {
			running++
		}
	}
	a.mu.Unlock()
	if running > 0 {
		log.Printf("interrupting %d running agents", running)
	}
	a.cancel()
	a.wg.Wait()
}

// Subscribe returns a channel that receives a value whenever a memo, its
// position, whether the user has seen it, an input or an agent record of the idea changes, one of its agents
// finished a model call or the usage limits were read, and a function that ends
// the subscription.
func (a *App) Subscribe(ideaID string) (<-chan struct{}, func()) {
	events, cancel := a.events.subscribe(ideaID)
	a.wakeLimits()
	return events, cancel
}

// Ideas returns all ideas, oldest first.
func (a *App) Ideas() ([]store.Idea, error) { return a.st.Ideas() }

// Idea returns the idea with the given ID.
func (a *App) Idea(id string) (store.Idea, error) { return a.st.Idea(id) }

// Memos returns the idea's memos, oldest first, without the user memos.
func (a *App) Memos(ideaID string) ([]store.Memo, error) { return a.st.Memos(ideaID) }

// Agents returns the idea's agent records, oldest first. The context size of
// a running agent is the current one, and Model is the model each agent uses,
// also when it is the default. DefaultEffort is filled in.
func (a *App) Agents(ideaID string) ([]store.AgentRecord, error) {
	recs, err := a.st.Agents(ideaID)
	if err != nil {
		return nil, err
	}
	effort, err := a.IdeaEffort(ideaID)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, rec := range recs {
		recs[i].DefaultEffort = defaultEffort(effort, rec.Role)
		recs[i].Model = a.modelOf(rec)
		if ag, ok := a.agents[key(ideaID, rec.ID)]; ok {
			recs[i].Context = ag.rec.Context
			recs[i].Waiting = ag.waiting
			recs[i].Helpers = ag.runningHelpers()
			recs[i].WaitsForBackground = rec.Status == store.StatusRunning && ag.doing.waits()
		}
	}
	return recs, nil
}

// DefaultModel returns the model of agents for which none was chosen.
func (a *App) DefaultModel() string { return a.opts.Model }

// modelOf returns the model an agent's turns run with: the one chosen for it,
// or the default.
func (a *App) modelOf(rec store.AgentRecord) string {
	if rec.Model != "" {
		return rec.Model
	}
	return a.opts.Model
}

// ContextBudget returns the context size, in tokens, up to which an agent with
// the given role works: then a control agent is replaced, and a subagent's
// conversation is compacted.
func (a *App) ContextBudget(role string) int {
	if role == store.RoleControl {
		return a.opts.RotateAt
	}
	return SubagentCompactAt
}

// Authenticate returns the agent a bearer token belongs to. For the key of a
// CLI session, it returns a Caller without an AgentID.
func (a *App) Authenticate(token string) (Caller, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, ok := a.tokens[token]
	if !ok {
		return a.cliCallerLocked(token)
	}
	return Caller{IdeaID: ag.rec.IdeaID, AgentID: ag.rec.ID, Role: ag.rec.Role}, true
}

// StartIdea creates an idea titled after text, which is Markdown, and sends
// text to a new control agent. The files, images and others, are stored with
// the idea: text refers to them by their keys in files, which become their
// URLs. A key must not occur in text otherwise.
func (a *App) StartIdea(text string, files map[string]store.Attachment) (store.Idea, error) {
	return a.StartIdeaWithRunners(text, files, store.IdeaRunners{})
}

// StartIdeaWithRunners starts an idea as StartIdea does, allowing the runners
// in r, by the rules of SetIdeaRunners. A zero r means what runners.json
// gives new ideas.
func (a *App) StartIdeaWithRunners(text string, files map[string]store.Attachment, r store.IdeaRunners) (store.Idea, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return store.Idea{}, errors.New("app: empty idea")
	}
	if err := checkAttachments(files); err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	if len(r.Allowed) == 0 && r.Default == "" {
		ni := a.runnersCfg().NewIdea
		r = store.IdeaRunners{Allowed: ni.Allowed, Default: ni.Default}
	}
	r, err := a.cleanIdeaRunners(nil, r.Allowed, r.Default)
	if err != nil {
		return store.Idea{}, err
	}
	idea, err := a.st.CreateIdea(title(text))
	if err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	if len(r.Allowed) > 0 {
		// The control agent gets them with its first prompt; no note.
		if _, err := a.st.SetIdeaRunners(idea.ID, r); err != nil {
			return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
		}
	}
	if text, err = a.addAttachments(idea.ID, text, files); err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	in, err := a.st.AddInput(idea.ID, "", store.Input{Text: text})
	if err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	if idea, err = a.st.Idea(idea.ID); err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	a.addPlaceholder(idea.ID, in)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.inputProgressLocked(idea.ID, store.InputProgress{InputID: in.ID, Kind: store.InputSent})
	if err := a.toControlMsgLocked(idea.ID, store.Message{Text: "[new idea] " + inputHeader(in, nil) + "\n" + text, Input: true, Inputs: []string{in.ID}}); err != nil {
		return idea, err
	}
	a.events.publish(idea.ID)
	return idea, nil
}

// Input stores a user input on a memo (memoID "" for the idea) and sends it
// to the idea's control agent. Target is what it is about within the memo.
// Text and files are as for StartIdea.
func (a *App) Input(ideaID, memoID, target, text string, files map[string]store.Attachment) error {
	return a.InputWith(ideaID, memoID, target, text, files, InputOptions{})
}

// InputOptions are the choices the user made with an input. Handover is
// "Hand over first" (see InputAfterHandover). Runner must be one the idea
// allows (else ErrRunnerNotAllowed); the control agent is told when it
// differs from the memo's runner, or the idea's default.
type InputOptions = store.InputOptions

// InputWith stores a user input, like Input, with the user's choices.
func (a *App) InputWith(ideaID, memoID, target, text string, files map[string]store.Attachment, o InputOptions) error {
	return a.input(ideaID, memoID, target, text, files, o)
}

// InputAfterHandover stores a user input, like Input, with "Hand over
// first". On the idea (memoID empty), the control agent hands over first: it
// writes its handover for the input, and a new control agent gets the input.
// On a memo, the message to the control agent asks it to have the agent that
// continues on the input hand over first (send_to_agent with handover).
func (a *App) InputAfterHandover(ideaID, memoID, target, text string, files map[string]store.Attachment) error {
	return a.InputWith(ideaID, memoID, target, text, files, InputOptions{Handover: true})
}

func (a *App) input(ideaID, memoID, target, text string, files map[string]store.Attachment, o InputOptions) error {
	handover := o.Handover
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("app: empty input")
	}
	if err := checkAttachments(files); err != nil {
		return fmt.Errorf("app: input: %w", err)
	}
	if _, resetting := a.Resetting(ideaID); resetting {
		return ErrResetting
	}
	joins := "" // the input whose placeholder shows this one too
	if memoID == "" && o.AddsTo != "" {
		var err error
		if memoID, joins, err = a.addsTo(ideaID, o.AddsTo); err != nil {
			return fmt.Errorf("app: input: %w", err)
		}
	}
	var memo *store.Memo
	if memoID != "" {
		m, err := a.st.Memo(ideaID, memoID)
		if err != nil {
			return fmt.Errorf("app: input: %w", err)
		}
		if m.Archived() {
			return fmt.Errorf("app: input: %w", errArchived(m.ID))
		}
		if m.AgentMemo() {
			return fmt.Errorf("app: input: memo %s is an agent memo, which takes no inputs", m.ID)
		}
		memo = &m
	} else if _, err := a.st.Idea(ideaID); err != nil {
		return fmt.Errorf("app: input: %w", err)
	}
	runner, err := a.inputRunner(ideaID, memo, o.Runner)
	if err != nil {
		return fmt.Errorf("app: input: %w", err)
	}
	text, err = a.addAttachments(ideaID, text, files)
	if err != nil {
		return fmt.Errorf("app: input: %w", err)
	}
	in := store.Input{Target: target, Text: text, Runner: runner}
	if memo == nil {
		in.At, in.AddsTo, in.LinkTo = o.At, o.AddsTo, o.LinkTo
	}
	if in, err = a.st.AddInput(ideaID, memoID, in); err != nil {
		return fmt.Errorf("app: input: %w", err)
	}
	if memo == nil && joins == "" {
		a.addPlaceholder(ideaID, in)
	}
	in = a.forAgents(ideaID, in)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events.publish(ideaID)
	a.inputProgressLocked(ideaID, store.InputProgress{InputID: in.ID, Kind: store.InputSent})
	msg := store.Message{Text: inputHeader(in, memo) + "\n" + text, Input: true, Inputs: []string{in.ID}, ResultOf: joins}
	if handover && memo != nil {
		msg.Text = inputHeader(in, memo) + "\n" + handoverFirstNote + "\n" + text
	}
	if ctl := a.control[ideaID]; handover && memo == nil && ctl != nil && !ctl.retired && !ctl.finishRequested && (ctl.rec.SessionID != "" || ctl.sess != nil) {
		ctl.finishRequested = true
		a.enqueueLocked(ctl, store.Message{Handover: true, FinishWork: true, Text: "The user asked for it, with the message below.", HandoverFor: msg.Text})
	}
	if err := a.toControlMsgLocked(ideaID, msg); err != nil {
		return err
	}
	// The user wants an answer, so this resumes a suspended control agent.
	if ctl := a.control[ideaID]; ctl.rec.Status == store.StatusSuspended && !a.closed {
		a.startLocked(ctl)
	}
	return nil
}

// CancelAgent stops an agent for the user: it interrupts the running turn
// and drops queued messages. If it was a subagent, the control agent is
// told, with the memos it changed in the turn. Cancelling an agent that is
// not running does nothing.
func (a *App) CancelAgent(ideaID, agentID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return err
	}
	if !a.cancelLocked(ag) {
		return nil
	}
	defer a.finishResetLocked(ideaID)
	if ag.rec.Role == store.RoleSubagent {
		changes := takeChangesLocked(ag)
		err := a.toControlLocked(ideaID, fmt.Sprintf("[agent %s was cancelled by the user, task %q]\n%s", ag.rec.ID, ag.rec.Task, DescribeChanges(changes)))
		a.saveLocked(ag)
		return err
	}
	return nil
}

// cancelLocked cancels ag's running turn and queue. It reports whether ag
// was running.
func (a *App) cancelLocked(ag *agent) bool {
	if !ag.rec.Cancellable() {
		return false
	}
	had := ag.rec.OpenInputs()
	ag.rec.Current, ag.rec.Read, ag.rec.Queue = nil, nil, nil
	if ag.cancelCall != nil {
		ag.cancelled = true
		ag.cancelCall()
	}
	ag.rec.Status = store.StatusCancelled
	a.settleLocked(ag, had, store.InputStopped)
	a.saveLocked(ag)
	return true
}

func key(ideaID, agentID string) string { return ideaID + "/" + agentID }

func (a *App) lookupLocked(ideaID, agentID string) (*agent, error) {
	ag, ok := a.agents[key(ideaID, agentID)]
	if !ok {
		return nil, fmt.Errorf("app: agent %s: %w", agentID, store.ErrNotFound)
	}
	return ag, nil
}

// register adds an agent for rec, which must have an ID, with a new token
// and its configuration.
func (a *App) register(rec store.AgentRecord) (*agent, error) {
	token := rand.Text()
	cfg, err := a.config(rec, token)
	if err != nil {
		return nil, err
	}
	ag := &agent{rec: rec, token: token}
	cfg.OnEvent = func(e agents.Event) {
		ag.doing.event(e, time.Now().UTC())
		if e.Kind == agents.EventToolUse {
			ag.toolUses.add(e.ToolID, e.Helper)
		}
		if e.Helper != "" {
			a.helperEvent(ag, e)
			return
		}
		switch e.Kind {
		case agents.EventContext:
			a.setContext(ag, e.Context)
		case agents.EventCall:
			c := *e.Call
			c.Control = rec.Role == store.RoleControl
			a.addCall(rec.IdeaID, c)
		case agents.EventSession:
			a.setSession(ag, e.Session)
		case agents.EventModel:
			a.setUsedModel(ag, e.Model)
		case agents.EventLimits:
			a.sessionLimits(*e.Limits)
		case agents.EventBlocked:
			a.addBlocked(ag, e)
		case agents.EventRead:
			a.messageRead(ag, e.Message)
		case agents.EventWaiting: // ag.doing has it
			a.events.publish(rec.IdeaID)
		case agents.EventTasks: // ag.doing has them
			a.transcripts.events.publish(source{rec.IdeaID, rec.ID, ""}.topic())
		default:
			a.transcripts.event(source{rec.IdeaID, rec.ID, ""}, e)
		}
	}
	if rec.Role == store.RoleSubagent {
		cfg.OnInput = func(in agents.Input) { a.setInput(ag, in) }
	}
	ag.cfg, ag.prompt = cfg, cfg.AppendSystemPrompt
	a.agents[key(rec.IdeaID, rec.ID)] = ag
	a.tokens[token] = ag
	return ag, nil
}

// config builds the session settings of an agent: rec's role, built-in tools
// (a control agent gets none) and runner. A subagent also gets the tools for
// helpers and skills if its runner allows them. A subagent on a host runner runs its
// claude command, or the launcher if it has none. A subagent on an ssh runner runs
// the runner's claude command through its executor, without the launcher and
// the read-dirs, which are the host's. If its runner is not configured (any
// longer), it gets the host settings: its turns fail before they start.
func (a *App) config(rec store.AgentRecord, token string) (agents.Config, error) {
	role, tools := rec.Role, rec.Tools
	var runner *runners.Runner // nil if it is not configured
	var remote *runners.Runner // an ssh runner
	launcher, approve := a.opts.Launcher, true
	if r, ok := a.runnerOf(rec); ok && role == store.RoleSubagent {
		runner = r
		if r.Type == runners.TypeSSH {
			remote = r
		} else if cmd := r.HostCommand(a.opts.WorkDir); cmd != nil {
			launcher = cmd
		}
		approve = r.ApproveTools
	}
	mcp, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			mcpServerName: map[string]any{
				"type":    "http",
				"url":     a.agentMCPURL(rec),
				"headers": map[string]string{"Authorization": "Bearer " + token},
			},
		},
	})
	if err != nil {
		return agents.Config{}, fmt.Errorf("app: mcp config: %w", err)
	}
	cfg := agents.Config{
		Model:     a.modelOf(rec),
		MCPConfig: string(mcp),
		// Without the app's tools, an agent can neither read nor write memos.
		RequireMCP: []string{mcpServerName},
		Dir:        a.opts.WorkDir,
	}
	if role == store.RoleControl {
		cfg.AllowedTools = []string{controlAllowed}
		cfg.AppendSystemPrompt = ControlSystemPrompt
		return cfg, nil
	}
	cfg.Command = launcher
	cfg.Tools = tools
	cfg.AutoCompact = SubagentCompactAt
	cfg.AllowedTools = slices.Clone(subagentMCPTools)
	cfg.AppendSystemPrompt = SubagentSystemPrompt
	addHelperTools(&cfg, runner)
	if approve {
		cfg.AllowedTools = append(slices.Clone(cfg.Tools), subagentMCPTools...)
	} else {
		cfg.AppendSystemPrompt += "\n" + checkedPrompt
	}
	if remote != nil {
		cfg.Command = slices.Clone(remote.Claude)
		if remote.Workdir != "" {
			cfg.Dir = remote.Workdir
		}
		if ex := a.opts.Executors[remote.Name]; ex != nil {
			cfg.Exec = ex
		}
		return cfg, nil
	}
	if len(a.opts.ReadDirs) > 0 {
		if approve {
			cfg.AddDirs = slices.Clone(a.opts.ReadDirs)
		} // Otherwise not: auto mode lets Write and Edit in these directories skip the check.
		cfg.AppendSystemPrompt += "\n" + readDirsPrompt(a.opts.ReadDirs)
		if len(cfg.Command) > 0 {
			cfg.Env = []string{"NONO_READ_DIRS=" + strings.Join(a.opts.ReadDirs, ":")}
		}
	}
	return cfg, nil
}

// setContext notes the size of ag's context during a turn, at the start of
// each step (API call), also for the transcript. The record is
// saved only when the turn ends: saving changes Updated, which orders the
// agents.
func (a *App) setContext(ag *agent, context int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.transcripts.step(source{ag.rec.IdeaID, ag.rec.ID, ""}, context, ag.rec.Context)
	if ag.rec.Context == context {
		return
	}
	ag.rec.Context = context
	a.events.publish(ag.rec.IdeaID)
}

// setSession notes the ID of ag's session as soon as claude reports it, so that
// the session can be resumed if the app dies during the first turn.
func (a *App) setSession(ag *agent, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ag.rec.SessionID == id {
		return
	}
	ag.rec.SessionID = id
	ag.gaveInstructions()
	a.saveLocked(ag)
}

// setUsedModel notes the ID of the model that answers ag. It rarely changes
// between the calls of a session.
func (a *App) setUsedModel(ag *agent, model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ag.rec.UsedModel == model {
		return
	}
	ag.rec.UsedModel = model
	a.saveLocked(ag)
}

// saveLocked stores ag's record and publishes the change. A failed save is
// logged: the in-memory state stays authoritative for this process.
func (a *App) saveLocked(ag *agent) {
	rec, err := a.st.SaveAgent(ag.rec)
	if err != nil {
		log.Printf("app: save agent %s: %v", ag.rec.ID, err)
	} else {
		ag.rec = rec
	}
	a.events.publish(ag.rec.IdeaID)
}

// newAgentLocked creates, stores and registers an agent.
func (a *App) newAgentLocked(rec store.AgentRecord) (*agent, error) {
	rec.Status = store.StatusIdle
	rec, err := a.st.SaveAgent(rec)
	if err != nil {
		return nil, fmt.Errorf("app: create agent: %w", err)
	}
	ag, err := a.register(rec)
	if err != nil {
		return nil, err
	}
	a.events.publish(rec.IdeaID)
	return ag, nil
}

// toControlLocked queues a message to the idea's control agent, creating
// one if there is none. A suspended one does not start.
func (a *App) toControlLocked(ideaID, text string) error {
	return a.toControlMsgLocked(ideaID, store.Message{Text: text})
}

// toControlMsgLocked is toControlLocked for a message with flags.
func (a *App) toControlMsgLocked(ideaID string, msg store.Message) error {
	ag := a.control[ideaID]
	if ag == nil || ag.retired {
		var err error
		rec := store.AgentRecord{IdeaID: ideaID, Role: store.RoleControl, Task: "control"}
		rec.Note = a.continueNoteLocked(ideaID)
		if ag, err = a.newAgentLocked(rec); err != nil {
			return err
		}
		a.control[ideaID] = ag
	}
	a.enqueueLocked(ag, msg)
	return nil
}

// enqueueLocked adds msg to ag's mailbox and has ag work on it, unless ag is
// suspended or the app is closed: then the message waits. A subagent that is
// working gets it during its turn (see deliverLocked).
func (a *App) enqueueLocked(ag *agent, msg store.Message) {
	// A handover for a request comes in order, before the request; others
	// come right after the current turn.
	if msg.FinishWork && msg.HandoverFor == "" || msg.Handover && msg.HandoverFor == "" {
		ag.rec.Queue = append([]store.Message{msg}, ag.rec.Queue...)
	} else {
		ag.rec.Queue = append(ag.rec.Queue, msg)
	}
	switch {
	case ag.rec.Status == store.StatusSuspended:
		a.saveLocked(ag)
	case a.closed:
		if !ag.active { // otherwise the mailbox does it when it stops
			ag.rec.Status = store.StatusSuspended
		}
		a.saveLocked(ag)
	default:
		a.startLocked(ag)
		a.deliverLocked(ag)
	}
}

// startLocked marks ag running and starts the mailbox goroutine if it is not
// running. The app must not be closed.
func (a *App) startLocked(ag *agent) {
	ag.rec.Status = store.StatusRunning
	a.saveLocked(ag)
	if !ag.active {
		ag.active = true
		a.wg.Add(1)
		go a.mailbox(ag)
	}
}

// mailbox delivers ag's queued messages one turn at a time and returns when
// the queue is empty or the app is closed. What is left then suspends ag.
func (a *App) mailbox(ag *agent) {
	defer a.wg.Done()
	// The lock is released only during a turn, so between two turns nobody
	// sees an agent that has queued messages but is not marked running.
	a.mu.Lock()
	defer a.mu.Unlock()
	for {
		if len(ag.rec.Queue) == 0 || ag.retired || a.closed {
			ag.active = false
			if len(ag.rec.Queue) > 0 && !ag.retired && ag.rec.Status != store.StatusSuspended {
				ag.rec.Status = store.StatusSuspended
				a.saveLocked(ag)
			}
			if ag.rec.Role == store.RoleSubagent && len(a.runningSubagentsLocked()) == a.opts.MaxSubagents-1 {
				a.events.publishAll() // suspended agents can be resumed again, in any idea
			}
			a.finishResetLocked(ag.rec.IdeaID)
			return
		}
		msg := ag.rec.Queue[0]
		ag.rec.Queue = ag.rec.Queue[1:]
		msg = a.handOverIfStaleLocked(ag, msg)
		ag.rec.Current = &msg
		ag.turn = time.Now().UTC()
		ag.doing.start(ag.turn)
		ag.toolUses.reset()
		gaveInputs(ag, msg)
		ctx, cancel := context.WithCancel(a.ctx)
		ag.cancelCall, ag.cancelled = cancel, false
		ag.rec.Status = store.StatusRunning
		ag.rec.Error = ""
		ag.rec.Blocked = nil
		a.saveLocked(ag)
		a.useEffortLocked(ag)
		a.useInstructionsLocked(ag)
		if ag.sess == nil && ag.rec.SessionID != "" {
			ag.sess = a.starter.Resume(ag.cfg, ag.rec.SessionID)
		}
		sess, cfg, prompt := ag.sess, ag.cfg, a.promptLocked(ag, msg)
		ideaID, agentID := ag.rec.IdeaID, ag.rec.ID
		ex, err := a.executorOf(ag.rec)
		a.mu.Unlock()

		a.transcripts.add(source{ideaID, agentID, ""}, store.TranscriptEntry{Kind: store.EntryPrompt, Text: prompt})
		var answer string
		var u agents.Usage
		if err == nil && ex != nil {
			err = a.waitForRunner(ctx, ag, ex)
		}
		switch {
		case err != nil:
		case sess == nil:
			sess, answer, u, err = a.starter.New(ctx, cfg, prompt)
		default:
			answer, u, err = sess.Send(ctx, prompt)
		}
		interrupted := ctx.Err() != nil
		cancel()
		a.transcripts.endTurn(source{ideaID, agentID, ""}, err, interrupted)

		a.mu.Lock()
		ag.cancelCall = nil
		ag.input, ag.sent = nil, nil
		a.endHelpersLocked(ag)
		a.endTurnLocked(ag, msg, sess, answer, u, err, interrupted)
	}
}

// promptLocked returns the prompt that gives msg to ag.
func (a *App) promptLocked(ag *agent, msg store.Message) string {
	prompt := msg.Text
	if msg.Handover {
		p, err := a.handoverPromptLocked(ag, msg)
		if err != nil {
			log.Printf("app: handover memo of agent %s: %v", ag.rec.ID, err)
			p = fmt.Sprintf("[handover]\nThe app could not prepare your handover memo (%v). Put your handover into your answer instead: what you need to continue your work in a fresh session.", err)
			if ag.rec.Role == store.RoleControl {
				p += " Then call finish_work with it as the summary."
			}
		}
		prompt = p
	}
	if msg.CutOff {
		prompt = resumePrompt(prompt, ag.rec.SessionID != "")
	}
	if start := a.sessionStartLocked(ag); start != "" {
		prompt = start + "\n\n" + prompt
	}
	if note := a.giveInstructionsLocked(ag); note != "" {
		prompt = note + "\n\n" + prompt
	}
	if ag.rec.Note != "" {
		prompt = ag.rec.Note + "\n\n" + prompt
	}
	freshControl := ag.rec.Role == store.RoleControl && ag.sess == nil && ag.rec.SessionID == ""
	if freshControl {
		if s := a.ideaSettingsLocked(ag.rec.IdeaID); s != "" {
			prompt = s + "\n\n" + prompt
		}
	}
	if ag.rec.Role == store.RoleControl {
		prompt += a.suspendedNoteLocked(ag)
		if a.resetting[ag.rec.IdeaID] {
			prompt += resettingNote
		}
		// One that is retiring would only pass it on in its summary.
		if !msg.FinishWork {
			prompt += a.archivedNoteLocked(ag.rec.IdeaID)
			prompt += a.linksNoteLocked(ag.rec.IdeaID)
			prompt += a.deletedFilesNoteLocked(ag.rec.IdeaID)
			prompt += a.prunedNoteLocked(ag.rec.IdeaID)
			prompt += a.cliNoteLocked(ag.rec.IdeaID)
			if !freshControl { // a fresh one got the settings in full
				prompt += a.settingsNoteLocked(ag.rec.IdeaID)
			}
		}
	}
	return prompt
}

// endTurnLocked records the outcome of a turn and passes it on.
func (a *App) endTurnLocked(ag *agent, msg store.Message, sess Session, answer string, u agents.Usage, err error, interrupted bool) {
	rec := &ag.rec
	if err == nil || sess != nil && !ag.hasSession() {
		// A session that was cut off in its first turn knows them too.
		ag.gaveInstructions()
	}
	if sess != nil {
		ag.sess = sess
		rec.SessionID = sess.ID()
	}
	if c := u.Context(); c > 0 {
		rec.Context = c
	}
	rec.Tokens += u.Total()
	rec.CostUSD += u.CostUSD
	isControl := rec.Role == store.RoleControl

	if err != nil && interrupted && !ag.cancelled && !ag.retired {
		// The app is closing.
		suspendLocked(ag)
		a.saveLocked(ag)
		return
	}
	had := slices.Clone(msg.Inputs)
	for _, m := range rec.Read {
		had = append(had, m.Inputs...)
	}
	rec.Current, rec.Read = nil, nil
	if sess != nil {
		rec.Note = ""
	}
	var report string // for the control agent
	switch {
	case ag.retired:
		// finish_work was called during the turn.
		rec.Status = store.StatusFinished
	case err != nil && interrupted:
		rec.Status = store.StatusCancelled
		// Whoever cancelled it was told of its changes then. These came in
		// after that.
		if changes := takeChangesLocked(ag); len(changes) > 0 {
			report = fmt.Sprintf("[agent %s, task %q, changed memos after it was cancelled]\n%s", rec.ID, rec.Task, DescribeChanges(changes))
		}
	case err != nil:
		rec.Status = store.StatusFailed
		rec.Error = err.Error()
		log.Printf("app: agent %s of idea %s failed: %v", rec.ID, rec.IdeaID, err)
		report = fmt.Sprintf("[agent %s failed, task %q]\n%s", rec.ID, rec.Task, err)
		if errors.Is(err, agents.ErrNoTools) {
			report += "\n" + noToolsNote
		}
		if !isControl {
			report += "\n" + DescribeChanges(takeChangesLocked(ag)) + describeBlocked(rec.Blocked)
		}
	case msg.Handover && !isControl:
		// A subagent's handover: it continues in a fresh session.
		a.fallbackStateLocked(ag, answer)
		a.restartLocked(ag)
		rec.Status = store.StatusFinished
	default:
		rec.Result = answer
		if isControl {
			rec.Status = store.StatusIdle
		} else {
			rec.Status = store.StatusFinished
		}
		report = fmt.Sprintf("[result from agent %s, task %q]\n", rec.ID, rec.Task)
		if !isControl {
			report += DescribeChanges(takeChangesLocked(ag)) + describeBlocked(rec.Blocked) + "\n\n"
		}
		report += answer
	}
	outcome := store.InputFinished
	if rec.Status == store.StatusCancelled || rec.Status == store.StatusFailed {
		outcome = store.InputStopped
	}
	a.settleLocked(ag, had, outcome)
	if len(rec.Queue) > 0 && !ag.retired {
		rec.Status = store.StatusRunning // until the mailbox is empty
	}

	if !isControl {
		// Before ag is saved: if the app dies in between, the control agent
		// hears of it twice rather than not at all.
		if report != "" {
			if err := a.toControlLocked(rec.IdeaID, report); err != nil {
				log.Printf("app: tell control agent: %v", err)
			}
		}
		a.saveLocked(ag)
		return
	}
	a.saveLocked(ag)
	if ag.retired || a.closed {
		return
	}
	if msg.FinishWork {
		// It did not call finish_work: its answer, if any, is the summary.
		a.retireLocked(ag, answer)
		return
	}
	// No rotation during a reset: this agent is about to end anyway.
	if rec.Context >= a.opts.RotateAt && !ag.finishRequested && !a.resetting[rec.IdeaID] {
		ag.finishRequested = true
		a.enqueueLocked(ag, store.Message{Handover: true, FinishWork: true, Text: rotateReason})
		return
	}
	a.armWarmLocked(ag)
}

// retireLocked marks a control agent finished and hands its queued
// messages to a new control agent, which starts with the summary.
func (a *App) retireLocked(ag *agent, summary string) {
	ideaID := ag.rec.IdeaID
	if ag.handoverMemo == "" {
		// It hands over without having been asked: make sure the summary
		// reaches the memo.
		if m, err := a.handoverMemoLocked(ag); err != nil {
			log.Printf("app: handover memo of control agent %s: %v", ag.rec.ID, err)
		} else {
			ag.handoverMemo, ag.handoverVersion = m.ID, m.Version
		}
	}
	a.fallbackStateLocked(ag, summary)
	a.stopWarmLocked(ideaID)
	ag.retired = true
	ag.rec.Status = store.StatusFinished
	ag.rec.Result = summary
	ag.rec.Current, ag.rec.Read = nil, nil
	a.saveLocked(ag) // with the queue, which restore hands over if the app dies here
	a.summaries[ideaID] = summary
	if a.control[ideaID] == ag {
		delete(a.control, ideaID)
	}
	queued := ag.rec.Queue
	if len(queued) == 0 {
		return
	}
	for _, m := range queued {
		if m.FinishWork {
			continue
		}
		if err := a.toControlMsgLocked(ideaID, store.Message{Text: m.Text, Inputs: m.Inputs}); err != nil {
			log.Printf("app: hand over to new control agent: %v", err)
		}
	}
	ag.rec.Queue = nil
	a.saveLocked(ag)
}
