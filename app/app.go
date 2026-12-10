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

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// Defaults for Options fields left zero.
const (
	DefaultMaxSubagents = 4
	DefaultRotateAt     = 250_000
)

// SubagentCompactAt is the context size, in tokens, near which claude compacts
// a subagent's conversation. The control agent is replaced at
// Options.RotateAt instead.
const SubagentCompactAt = 400_000

// SubagentTools are the built-in tools a subagent may be given.
var SubagentTools = []string{"WebSearch", "WebFetch", "Read", "Glob", "Grep", "Write", "Edit", "Bash"}

// MCP tool names as Claude sees them.
const (
	mcpServerName  = "thoughttree"
	mcpToolPrefix  = "mcp__" + mcpServerName + "__"
	controlAllowed = mcpToolPrefix + "*"
)

// queryTools are the MCP tools every agent may use.
var queryTools = []string{mcpToolPrefix + ToolGetIdea, mcpToolPrefix + ToolGetMemo, mcpToolPrefix + ToolSearchMemos}

// Options configure an App.
type Options struct {
	// Store holds ideas, memos and agent records. Required.
	Store *store.Store
	// WorkDir is the directory subagents work in.
	WorkDir string
	// Launcher is the argv prefix that runs claude for subagents, for
	// example a sandbox wrapper. Nil means plain claude. The control agent
	// always runs plain claude.
	Launcher []string
	// MCPURL is the URL of the app's MCP server, given to every agent.
	MCPURL string
	// MaxSubagents is how many subagents may run at once (default 4).
	MaxSubagents int
	// RotateAt is the control agent's context size, in tokens, at which it
	// is asked to finish work (default 250000).
	RotateAt int
	// Model selects the agents' model; empty means claude's default.
	Model string
	// Starter creates sessions; nil means ClaudeStarter.
	Starter Starter
	// ReadLimits reads the usage limits of the user's account; nil means
	// they are not shown.
	ReadLimits func(context.Context) (agents.Limits, error)
}

// Caller identifies the agent behind an MCP request.
type Caller struct {
	IdeaID  string
	AgentID string
	Role    string // store.RoleControl or store.RoleSubagent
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

	ctx    context.Context // cancelled by Close
	cancel context.CancelFunc
	wg     sync.WaitGroup // mailbox goroutines and watchLimits

	mu        sync.Mutex
	closed    bool
	agents    map[string]*agent // ideaID/agentID → agent
	tokens    map[string]*agent // bearer token → agent
	control   map[string]*agent // ideaID → current control agent
	summaries map[string]string // ideaID → summary of the last rotated-out control agent
	layoutMu  sync.Mutex        // serializes changes to layouts
}

// agent is the app's in-memory state of one agent. All fields are guarded
// by App.mu.
type agent struct {
	rec    store.AgentRecord
	token  string
	cfg    agents.Config
	sess   Session
	prefix string // put before the first prompt of a new session

	queue      []message
	active     bool               // a mailbox goroutine is running for it
	cancelCall context.CancelFunc // cancels the running turn

	finishRequested bool // control: "finish work" was queued
	retired         bool // control: finished work; a successor takes over
}

type messageKind int

const (
	msgPlain messageKind = iota
	msgFinishWork
)

// message is one entry in an agent's mailbox.
type message struct {
	kind messageKind
	text string
}

// New returns an App using opts. Agent records left running by a previous
// process become idle; their sessions are resumed when they get a message.
func New(opts Options) (*App, error) {
	if opts.Store == nil {
		return nil, errors.New("app: no store")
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
		if err := a.restoreLayout(idea.ID); err != nil {
			return fmt.Errorf("app: restore layout of idea %s: %w", idea.ID, err)
		}
		recs, err := a.st.Agents(idea.ID)
		if err != nil {
			return fmt.Errorf("app: restore agents of idea %s: %w", idea.ID, err)
		}
		for _, rec := range recs {
			if rec.Status == store.StatusRunning {
				rec.Status = store.StatusIdle
				if rec, err = a.st.SaveAgent(rec); err != nil {
					return fmt.Errorf("app: restore agent %s: %w", rec.ID, err)
				}
			}
			// A record must not grant more than spawning does. Nil stays
			// nil: the tools are unknown.
			rec.Tools = slices.DeleteFunc(rec.Tools, func(t string) bool {
				if slices.Contains(SubagentTools, t) {
					return false
				}
				log.Printf("app: restore agent %s: dropped tool %q, which is not allowed", rec.ID, t)
				return true
			})
			ag, err := a.register(rec)
			if err != nil {
				return err
			}
			if rec.Role == store.RoleControl {
				// Records are oldest first, so the last control agent wins.
				if rec.Status == store.StatusFinished {
					ag.retired = true
					delete(a.control, idea.ID)
					a.summaries[idea.ID] = rec.Result
				} else {
					a.control[idea.ID] = ag
				}
			}
		}
	}
	return nil
}

// Close cancels all running turns and waits for the mailboxes to stop.
// Agents that were running become idle, so they resume after a restart.
func (a *App) Close() {
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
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

// Memos returns the idea's memos, oldest first.
func (a *App) Memos(ideaID string) ([]store.Memo, error) { return a.st.Memos(ideaID) }

// Agents returns the idea's agent records, oldest first. The context size of
// a running agent is the current one.
func (a *App) Agents(ideaID string) ([]store.AgentRecord, error) {
	recs, err := a.st.Agents(ideaID)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, rec := range recs {
		if ag, ok := a.agents[key(ideaID, rec.ID)]; ok {
			recs[i].Context = ag.rec.Context
		}
	}
	return recs, nil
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

// Authenticate returns the agent a bearer token belongs to.
func (a *App) Authenticate(token string) (Caller, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, ok := a.tokens[token]
	if !ok {
		return Caller{}, false
	}
	return Caller{IdeaID: ag.rec.IdeaID, AgentID: ag.rec.ID, Role: ag.rec.Role}, true
}

// StartIdea creates an idea titled after text and sends text to a new
// control agent.
func (a *App) StartIdea(text string) (store.Idea, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return store.Idea{}, errors.New("app: empty idea")
	}
	idea, err := a.st.CreateIdea(title(text))
	if err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	if _, err := a.st.AddInput(idea.ID, "", store.Input{Text: text}); err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	if idea, err = a.st.Idea(idea.ID); err != nil {
		return store.Idea{}, fmt.Errorf("app: start idea: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.toControlLocked(idea.ID, "[new idea; input on the idea]\n"+text); err != nil {
		return idea, err
	}
	a.events.publish(idea.ID)
	return idea, nil
}

// title makes an idea title from its first input.
func title(text string) string {
	t, _, _ := strings.Cut(text, "\n")
	t = strings.TrimSpace(t)
	if r := []rune(t); len(r) > 80 {
		t = string(r[:79]) + "…"
	}
	return t
}

// Input stores a user input on a memo (memoID "" for the idea) and sends it
// to the idea's control agent. Target is what it is about within the memo.
func (a *App) Input(ideaID, memoID, target, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("app: empty input")
	}
	header := "[input on the idea"
	if memoID != "" {
		m, err := a.st.Memo(ideaID, memoID)
		if err != nil {
			return fmt.Errorf("app: input: %w", err)
		}
		header = fmt.Sprintf("[input on memo %s %q", m.ID, m.Title)
	} else if _, err := a.st.Idea(ideaID); err != nil {
		return fmt.Errorf("app: input: %w", err)
	}
	if target != "" {
		header += fmt.Sprintf(", about %q", target)
	}
	header += "]"
	if _, err := a.st.AddInput(ideaID, memoID, store.Input{Target: target, Text: text}); err != nil {
		return fmt.Errorf("app: input: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events.publish(ideaID)
	return a.toControlLocked(ideaID, header+"\n"+text)
}

// CancelAgent stops an agent for the user: it interrupts the running turn
// and drops queued messages. If it was a subagent, the control agent is
// told. Cancelling an agent that is not running does nothing.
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
	if ag.rec.Role == store.RoleSubagent {
		return a.toControlLocked(ideaID, fmt.Sprintf("[agent %s was cancelled by the user, task %q]", ag.rec.ID, ag.rec.Task))
	}
	return nil
}

// cancelLocked cancels ag's running turn and queue. It reports whether ag
// was running.
func (a *App) cancelLocked(ag *agent) bool {
	if !ag.rec.Cancellable() {
		return false
	}
	ag.queue = nil
	if ag.cancelCall != nil {
		ag.cancelCall()
	}
	ag.rec.Status = store.StatusCancelled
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
	cfg, err := a.config(rec.Role, token, rec.Tools)
	if err != nil {
		return nil, err
	}
	ag := &agent{rec: rec, token: token}
	cfg.OnEvent = func(e agents.Event) {
		switch e.Kind {
		case agents.EventContext:
			a.setContext(ag, e.Context)
		case agents.EventCall:
			a.addCall(rec.IdeaID, *e.Call)
		default:
			a.transcripts.event(rec.IdeaID, rec.ID, e)
		}
	}
	ag.cfg = cfg
	a.agents[key(rec.IdeaID, rec.ID)] = ag
	a.tokens[token] = ag
	return ag, nil
}

// config builds the session settings of an agent. tools are a subagent's
// built-in tools; a control agent gets none.
func (a *App) config(role, token string, tools []string) (agents.Config, error) {
	mcp, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			mcpServerName: map[string]any{
				"type":    "http",
				"url":     a.opts.MCPURL,
				"headers": map[string]string{"Authorization": "Bearer " + token},
			},
		},
	})
	if err != nil {
		return agents.Config{}, fmt.Errorf("app: mcp config: %w", err)
	}
	cfg := agents.Config{
		Model:     a.opts.Model,
		MCPConfig: string(mcp),
		Dir:       a.opts.WorkDir,
	}
	if role == store.RoleControl {
		cfg.AllowedTools = []string{controlAllowed}
		cfg.AppendSystemPrompt = ControlSystemPrompt
		return cfg, nil
	}
	cfg.Command = a.opts.Launcher
	cfg.Tools = tools
	cfg.AutoCompact = SubagentCompactAt
	cfg.AllowedTools = append(slices.Clone(tools), queryTools...)
	cfg.AppendSystemPrompt = SubagentSystemPrompt
	return cfg, nil
}

// setContext notes the size of ag's context during a turn. The record is
// saved only when the turn ends: saving changes Updated, which orders the
// agents.
func (a *App) setContext(ag *agent, context int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ag.rec.Context == context {
		return
	}
	ag.rec.Context = context
	a.events.publish(ag.rec.IdeaID)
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
// one if there is none.
func (a *App) toControlLocked(ideaID, text string) error {
	ag := a.control[ideaID]
	if ag == nil || ag.retired {
		var err error
		ag, err = a.newAgentLocked(store.AgentRecord{IdeaID: ideaID, Role: store.RoleControl, Task: "control"})
		if err != nil {
			return err
		}
		if summary, ok := a.summaries[ideaID]; ok {
			ag.prefix = continuePrompt(summary)
		}
		a.control[ideaID] = ag
	}
	a.enqueueLocked(ag, message{text: text})
	return nil
}

// enqueueLocked adds msg to ag's mailbox, marks ag running, and starts the
// mailbox goroutine if it is not running.
func (a *App) enqueueLocked(ag *agent, msg message) {
	if a.closed {
		return
	}
	if msg.kind == msgFinishWork {
		ag.queue = append([]message{msg}, ag.queue...)
	} else {
		ag.queue = append(ag.queue, msg)
	}
	if ag.rec.Status != store.StatusRunning {
		ag.rec.Status = store.StatusRunning
		a.saveLocked(ag)
	}
	if !ag.active {
		ag.active = true
		a.wg.Add(1)
		go a.mailbox(ag)
	}
}

// mailbox delivers ag's queued messages one turn at a time and returns when
// the queue is empty.
func (a *App) mailbox(ag *agent) {
	defer a.wg.Done()
	// The lock is released only during a turn, so between two turns nobody
	// sees an agent that has queued messages but is not marked running.
	a.mu.Lock()
	defer a.mu.Unlock()
	for {
		if len(ag.queue) == 0 || ag.retired || a.ctx.Err() != nil {
			ag.active = false
			return
		}
		msg := ag.queue[0]
		ag.queue = ag.queue[1:]
		ctx, cancel := context.WithCancel(a.ctx)
		ag.cancelCall = cancel
		ag.rec.Status = store.StatusRunning
		ag.rec.Error = ""
		a.saveLocked(ag)
		if ag.sess == nil && ag.rec.SessionID != "" {
			ag.sess = a.starter.Resume(ag.cfg, ag.rec.SessionID)
		}
		sess, cfg, prompt := ag.sess, ag.cfg, msg.text
		ideaID, agentID := ag.rec.IdeaID, ag.rec.ID
		if sess == nil && ag.prefix != "" {
			prompt = ag.prefix + "\n\n" + prompt
		}
		a.mu.Unlock()

		a.transcripts.add(ideaID, agentID, store.TranscriptEntry{Kind: store.EntryPrompt, Text: prompt})
		var answer string
		var u agents.Usage
		var err error
		if sess == nil {
			sess, answer, u, err = a.starter.New(ctx, cfg, prompt)
		} else {
			answer, u, err = sess.Send(ctx, prompt)
		}
		interrupted := ctx.Err() != nil
		cancel()
		a.transcripts.endTurn(ideaID, agentID, err, interrupted)

		a.mu.Lock()
		ag.cancelCall = nil
		a.endTurnLocked(ag, msg, sess, answer, u, err, interrupted)
	}
}

// endTurnLocked records the outcome of a turn and passes it on.
func (a *App) endTurnLocked(ag *agent, msg message, sess Session, answer string, u agents.Usage, err error, interrupted bool) {
	rec := &ag.rec
	if sess != nil {
		ag.sess = sess
		rec.SessionID = sess.ID()
		ag.prefix = ""
	}
	if c := u.Context(); c > 0 {
		rec.Context = c
	}
	rec.Tokens += u.Total()
	rec.CostUSD += u.CostUSD
	isControl := rec.Role == store.RoleControl

	switch {
	case ag.retired:
		// finish_work was called during the turn.
		rec.Status = store.StatusFinished
	case err != nil && interrupted && a.ctx.Err() != nil:
		// The app is closing: resume after a restart.
		rec.Status = store.StatusIdle
	case err != nil && interrupted:
		rec.Status = store.StatusCancelled
	case err != nil:
		rec.Status = store.StatusFailed
		rec.Error = err.Error()
		log.Printf("app: agent %s of idea %s failed: %v", rec.ID, rec.IdeaID, err)
		if !isControl {
			a.saveLocked(ag)
			if err := a.toControlLocked(rec.IdeaID, fmt.Sprintf("[agent %s failed, task %q]\n%s", rec.ID, rec.Task, err)); err != nil {
				log.Printf("app: tell control agent: %v", err)
			}
			return
		}
	default:
		rec.Result = answer
		if isControl {
			rec.Status = store.StatusIdle
		} else {
			rec.Status = store.StatusFinished
		}
	}
	a.saveLocked(ag)

	if !isControl {
		if err == nil && !ag.retired {
			if err := a.toControlLocked(rec.IdeaID, fmt.Sprintf("[result from agent %s, task %q]\n%s", rec.ID, rec.Task, answer)); err != nil {
				log.Printf("app: tell control agent: %v", err)
			}
		}
		return
	}
	if ag.retired || a.ctx.Err() != nil {
		return
	}
	if msg.kind == msgFinishWork {
		// It did not call finish_work: its answer, if any, is the summary.
		a.retireLocked(ag, answer)
		return
	}
	if rec.Context >= a.opts.RotateAt && !ag.finishRequested {
		ag.finishRequested = true
		a.enqueueLocked(ag, message{kind: msgFinishWork, text: finishWorkPrompt})
	}
}

// retireLocked marks a control agent finished and hands its queued
// messages to a new control agent, which starts with the summary.
func (a *App) retireLocked(ag *agent, summary string) {
	ideaID := ag.rec.IdeaID
	ag.retired = true
	ag.rec.Status = store.StatusFinished
	ag.rec.Result = summary
	a.saveLocked(ag)
	a.summaries[ideaID] = summary
	if a.control[ideaID] == ag {
		delete(a.control, ideaID)
	}
	queued := ag.queue
	ag.queue = nil
	for _, m := range queued {
		if m.kind == msgFinishWork {
			continue
		}
		if err := a.toControlLocked(ideaID, m.text); err != nil {
			log.Printf("app: hand over to new control agent: %v", err)
		}
	}
}
