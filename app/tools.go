package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

// Names of the MCP tools every agent may use. The app pre-approves them for
// subagents by name, so the MCP server must register them under these names.
const (
	ToolGetIdea     = "get_idea"
	ToolGetMemo     = "get_memo"
	ToolSearchMemos = "search_memos"
	ToolGetImage    = "get_image"
)

// ErrNotControl is returned when a subagent calls a control agent's tool.
var ErrNotControl = errors.New("only the control agent may do this")

// errClosed refuses new work while the app is stopping.
var errClosed = errors.New("the app is being stopped; nothing was started")

func errSuspended(agentID string) error {
	return fmt.Errorf("agent %s is suspended: it was not done when the app was stopped, and the user has yet to choose whether it continues. Leave it as it is", agentID)
}

func requireControl(c Caller) error {
	if c.Role != store.RoleControl {
		return ErrNotControl
	}
	return nil
}

// GetIdea returns the caller's idea and its memos.
func (a *App) GetIdea(c Caller) (store.Idea, []store.Memo, error) {
	idea, err := a.st.Idea(c.IdeaID)
	if err != nil {
		return store.Idea{}, nil, err
	}
	memos, err := a.st.Memos(c.IdeaID)
	if err != nil {
		return store.Idea{}, nil, err
	}
	return idea, memos, nil
}

// GetMemo returns a memo of the caller's idea.
func (a *App) GetMemo(c Caller, memoID string) (store.Memo, error) {
	return a.st.Memo(c.IdeaID, memoID)
}

// GetImage returns an image of the caller's idea.
func (a *App) GetImage(c Caller, name string) (store.Image, error) {
	return a.st.Image(c.IdeaID, name)
}

// SearchMemos returns the memos of the caller's idea whose title or content
// contains query, ignoring case.
func (a *App) SearchMemos(c Caller, query string) ([]store.Memo, error) {
	return a.st.SearchMemos(c.IdeaID, query)
}

// CreateMemo creates a memo linked to the memos in linkTo and places it on
// the canvas: one column right of the first linked memo, or in column 0.
func (a *App) CreateMemo(c Caller, title, content string, linkTo []string) (store.Memo, error) {
	if err := requireControl(c); err != nil {
		return store.Memo{}, err
	}
	if strings.TrimSpace(title) == "" {
		return store.Memo{}, errors.New("title is empty")
	}
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	memos, err := a.st.Memos(c.IdeaID)
	if err != nil {
		return store.Memo{}, err
	}
	m := store.Memo{Title: title, Content: content}
	for _, id := range linkTo {
		if !slices.ContainsFunc(memos, func(m store.Memo) bool { return m.ID == id }) {
			return store.Memo{}, fmt.Errorf("link_to: memo %s: %w", id, store.ErrNotFound)
		}
	}
	m, err = a.st.CreateMemo(c.IdeaID, m)
	if err != nil {
		return store.Memo{}, err
	}
	a.markUnread(c.IdeaID, m, true)
	if err := a.place(c.IdeaID, m.ID, linkTo); err != nil {
		return m, err
	}
	for _, id := range linkTo {
		if err := a.st.LinkMemos(c.IdeaID, m.ID, id); err != nil {
			return m, err
		}
	}
	if len(linkTo) > 0 {
		if m, err = a.st.Memo(c.IdeaID, m.ID); err != nil {
			return store.Memo{}, err
		}
	}
	a.events.publish(c.IdeaID)
	return m, nil
}

// place puts a memo on the canvas, next to the first of the linked memos
// that has a position. The caller holds a.layoutMu.
func (a *App) place(ideaID, memoID string, links []string) error {
	l, err := a.st.Layout(ideaID)
	if err != nil {
		return err
	}
	return a.st.SetPosition(ideaID, memoID, layout.Place(l, links...))
}

// UpdateMemo changes a memo's title and/or content; nil leaves a field
// unchanged. version is the memo's version the change is based on: if the
// memo has changed since, UpdateMemo changes nothing and returns an error
// wrapping store.ErrConflict. It returns the updated memo.
func (a *App) UpdateMemo(c Caller, memoID string, version int, title, content *string) (store.Memo, error) {
	if err := requireControl(c); err != nil {
		return store.Memo{}, err
	}
	m, err := a.st.Memo(c.IdeaID, memoID)
	if err != nil {
		return store.Memo{}, err
	}
	old := m
	m.Version = version // the store compares it with the stored version
	if title != nil {
		if strings.TrimSpace(*title) == "" {
			return store.Memo{}, errors.New("title is empty")
		}
		m.Title = *title
	}
	if content != nil {
		m.Content = *content
	}
	if m, err = a.st.UpdateMemo(c.IdeaID, m); err != nil {
		return store.Memo{}, err
	}
	if m.Title != old.Title || m.Content != old.Content {
		a.markUnread(c.IdeaID, m, false)
	}
	a.events.publish(c.IdeaID)
	return m, nil
}

// LinkMemos links two memos of the caller's idea.
func (a *App) LinkMemos(c Caller, x, y string) error {
	if err := requireControl(c); err != nil {
		return err
	}
	if x == y {
		return errors.New("cannot link a memo to itself")
	}
	if err := a.st.LinkMemos(c.IdeaID, x, y); err != nil {
		return err
	}
	a.events.publish(c.IdeaID)
	return nil
}

// Spawn describes a subagent to start.
type Spawn struct {
	Task   string   // short label
	Prompt string   // the full first prompt
	Tools  []string // built-in tools, from SubagentTools
	MemoID string   // the memo it concerns, if any
}

// SpawnAgent starts a subagent and returns its ID at once. Its result is
// queued to the control agent when its turn ends. It refuses when
// MaxSubagents are running.
func (a *App) SpawnAgent(c Caller, s Spawn) (string, error) {
	if err := requireControl(c); err != nil {
		return "", err
	}
	if strings.TrimSpace(s.Task) == "" || strings.TrimSpace(s.Prompt) == "" {
		return "", errors.New("task and prompt are required")
	}
	tools := []string{} // not nil, which would mean unknown
	for _, t := range s.Tools {
		if !slices.Contains(SubagentTools, t) {
			return "", fmt.Errorf("tool %q is not allowed; choose from %s", t, strings.Join(SubagentTools, ", "))
		}
		if !slices.Contains(tools, t) {
			tools = append(tools, t)
		}
	}
	prompt := s.Prompt
	if s.MemoID != "" {
		m, err := a.st.Memo(c.IdeaID, s.MemoID)
		if err != nil {
			return "", fmt.Errorf("memo_id: %w", err)
		}
		prompt += fmt.Sprintf("\n\n(This task concerns memo %s %q; read it with get_memo if you need it.)", m.ID, m.Title)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return "", errClosed
	}
	if a.resetting[c.IdeaID] {
		return "", errResettingTool
	}
	if err := a.checkLimitLocked(); err != nil {
		return "", err
	}
	ag, err := a.newAgentLocked(store.AgentRecord{
		IdeaID: c.IdeaID,
		Role:   store.RoleSubagent,
		Task:   s.Task,
		MemoID: s.MemoID,
		Tools:  tools,
	})
	if err != nil {
		return "", err
	}
	a.enqueueLocked(ag, store.Message{Text: prompt})
	return ag.rec.ID, nil
}

// runningSubagentsLocked returns the IDs of the running subagents of all ideas.
func (a *App) runningSubagentsLocked() []string {
	var running []string
	for _, ag := range a.agents {
		if ag.rec.Role == store.RoleSubagent && ag.active {
			running = append(running, ag.rec.ID)
		}
	}
	return running
}

// checkLimitLocked refuses when MaxSubagents subagents are running.
func (a *App) checkLimitLocked() error {
	running := a.runningSubagentsLocked()
	if len(running) < a.opts.MaxSubagents {
		return nil
	}
	slices.Sort(running)
	return fmt.Errorf("limit reached: %d of %d subagents are running (%s). Wait for one of their results, which will reach you as a message, then try again; or reuse an agent that has finished with send_to_agent",
		len(running), a.opts.MaxSubagents, strings.Join(running, ", "))
}

// SendToAgent queues a message to one of the caller's subagents, continuing
// its session. It returns at once; the answer is queued to the control
// agent. Starting an agent that is not running counts against the limit. An
// agent whose tools are unknown is refused: it would run without the tools its
// task needs.
func (a *App) SendToAgent(c Caller, agentID, text string) error {
	if err := requireControl(c); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("message is empty")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, agentID)
	if err != nil {
		return err
	}
	if ag.rec.Role != store.RoleSubagent {
		return fmt.Errorf("agent %s is not a subagent", agentID)
	}
	if ag.rec.Tools == nil {
		return fmt.Errorf("agent %s cannot be continued: it was started by an older version of the app, which did not store which built-in tools it was given. Start a new agent with spawn_agent instead, and put what it needs to know into the prompt", agentID)
	}
	if a.closed {
		return errClosed
	}
	if a.resetting[c.IdeaID] {
		return errResettingTool
	}
	if ag.rec.Status == store.StatusSuspended {
		return errSuspended(agentID)
	}
	if !ag.active {
		if err := a.checkLimitLocked(); err != nil {
			return err
		}
	}
	a.enqueueLocked(ag, store.Message{Text: text})
	return nil
}

// ListAgents returns the agent records of the caller's idea.
func (a *App) ListAgents(c Caller) ([]store.AgentRecord, error) {
	if err := requireControl(c); err != nil {
		return nil, err
	}
	return a.Agents(c.IdeaID)
}

// CancelSubagent cancels one of the caller's subagents: it interrupts its
// turn and drops its queued messages.
func (a *App) CancelSubagent(c Caller, agentID string) error {
	if err := requireControl(c); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, agentID)
	if err != nil {
		return err
	}
	if ag.rec.Role != store.RoleSubagent {
		return fmt.Errorf("agent %s is not a subagent", agentID)
	}
	if ag.rec.Status == store.StatusSuspended {
		return errSuspended(agentID)
	}
	if !a.cancelLocked(ag) {
		return fmt.Errorf("agent %s is not running (status %s)", agentID, ag.rec.Status)
	}
	return nil
}

// FinishWork retires the calling control agent with a summary for its
// successor. The next message starts a new control agent.
func (a *App) FinishWork(c Caller, summary string) error {
	if err := requireControl(c); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	if err != nil {
		return err
	}
	if ag.retired {
		return errors.New("work already finished")
	}
	a.retireLocked(ag, summary)
	return nil
}
