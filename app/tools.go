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
	ToolCreateMemo  = "create_memo"
	ToolUpdateMemo  = "update_memo"
	ToolEditMemo    = "edit_memo"
	ToolAddImage    = "add_image"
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

// GetIdea returns the caller's idea and its memos, without the archived ones
// unless archived is true.
func (a *App) GetIdea(c Caller, archived bool) (store.Idea, []store.Memo, error) {
	idea, err := a.st.Idea(c.IdeaID)
	if err != nil {
		return store.Idea{}, nil, err
	}
	memos, err := a.st.Memos(c.IdeaID)
	if err != nil {
		return store.Idea{}, nil, err
	}
	return idea, withoutArchived(memos, archived), nil
}

// GetMemo returns a memo of the caller's idea, archived or not.
func (a *App) GetMemo(c Caller, memoID string) (store.Memo, error) {
	return a.st.Memo(c.IdeaID, memoID)
}

// GetImage returns an image of the caller's idea.
func (a *App) GetImage(c Caller, name string) (store.Image, error) {
	return a.st.Image(c.IdeaID, name)
}

// SearchMemos returns the memos of the caller's idea whose title or content
// contains query, ignoring case, without the archived ones unless archived is
// true.
func (a *App) SearchMemos(c Caller, query string, archived bool) ([]store.Memo, error) {
	memos, err := a.st.SearchMemos(c.IdeaID, query)
	if err != nil {
		return nil, err
	}
	return withoutArchived(memos, archived), nil
}

// CreateMemo creates a memo linked to the memos in linkTo and places it on
// the canvas: as near to the memos it links to as there is room, or at the
// first free place from the top left without any (see layout.Place). A
// subagent must give a report, which reaches the control agent when its turn
// ends; the control agent's report is ignored.
func (a *App) CreateMemo(c Caller, title, content string, linkTo []string, r MemoReport) (store.Memo, error) {
	if err := checkReport(c, r); err != nil {
		return store.Memo{}, err
	}
	if err := a.checkWriter(c); err != nil {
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
	m := store.Memo{Title: title, Content: content, Status: r.Status}
	if r.Questions != nil {
		m.Questions = strings.TrimSpace(*r.Questions)
	}
	for _, id := range linkTo {
		i := slices.IndexFunc(memos, func(m store.Memo) bool { return m.ID == id })
		if i < 0 {
			return store.Memo{}, fmt.Errorf("link_to: memo %s: %w", id, store.ErrNotFound)
		}
		if memos[i].Archived() {
			return store.Memo{}, fmt.Errorf("link_to: %w", errArchived(id))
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
	a.noteActivity(c, m, store.ActivityCreated)
	a.events.publish(c.IdeaID)
	a.recordChange(c, m, true, linkTo, r)
	return m, nil
}

// place puts a memo on the canvas, below the first of the linked memos that
// has a position. Archived memos do not take up room. The caller holds
// a.layoutMu.
func (a *App) place(ideaID, memoID string, links []string) error {
	l, err := a.st.Layout(ideaID)
	if err != nil {
		return err
	}
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		return err
	}
	for _, m := range memos {
		if m.Archived() {
			delete(l, m.ID)
		}
	}
	return a.st.SetPosition(ideaID, memoID, layout.Place(l, links...))
}

// UpdateMemo changes a memo's title and/or content; nil leaves a field
// unchanged. version is the memo's version the change is based on: if the
// memo has changed since, UpdateMemo changes nothing and returns an error
// wrapping store.ErrConflict. It returns the updated memo. The report is as
// for CreateMemo.
func (a *App) UpdateMemo(c Caller, memoID string, version int, title, content *string, r MemoReport) (store.Memo, error) {
	return a.writeMemo(c, memoID, version, r, func(m *store.Memo) error {
		if content != nil {
			m.Content = *content
		}
		return setTitle(m, title)
	})
}

// Replacement replaces the text Old in a memo's content by New. Old must
// occur exactly once; an empty Old appends New to the content.
type Replacement struct {
	Old, New string
}

// EditMemo changes parts of a memo's content by replacing text, in the given
// order, and its title unless title is nil. If a replacement does not fit,
// nothing is changed. It needs no version: it applies the replacements to the
// memo as it is now, so that a change by the user in between does not refuse
// it unless it touched the replaced text. The report is as for CreateMemo.
func (a *App) EditMemo(c Caller, memoID string, title *string, edits []Replacement, r MemoReport) (store.Memo, error) {
	return a.writeMemo(c, memoID, anyVersion, r, func(m *store.Memo) error {
		content, err := replace(m.Content, edits)
		if err != nil {
			return err
		}
		m.Content = content
		return setTitle(m, title)
	})
}

// anyVersion tells writeMemo to change the memo as it is now.
const anyVersion = -1

// writeMemoTries is how often writeMemo tries a change at anyVersion when the
// memo keeps changing in between.
const writeMemoTries = 3

// writeMemo changes a memo by change, and sets the status and questions from
// the report: a status, if given, and questions unless they are nil. version
// is as for UpdateMemo, or anyVersion.
func (a *App) writeMemo(c Caller, memoID string, version int, r MemoReport, change func(*store.Memo) error) (store.Memo, error) {
	if err := checkReport(c, r); err != nil {
		return store.Memo{}, err
	}
	if err := a.checkWriter(c); err != nil {
		return store.Memo{}, err
	}
	for try := 1; ; try++ {
		m, err := a.st.Memo(c.IdeaID, memoID)
		if err != nil {
			return store.Memo{}, err
		}
		if m.Archived() {
			return store.Memo{}, errArchived(m.ID)
		}
		old := m
		if version != anyVersion {
			m.Version = version // the store compares it with the stored version
		}
		if err := change(&m); err != nil {
			return store.Memo{}, err
		}
		if r.Status != "" {
			m.Status = r.Status
		}
		if r.Questions != nil {
			m.Questions = strings.TrimSpace(*r.Questions)
		}
		m, err = a.st.UpdateMemo(c.IdeaID, m)
		if errors.Is(err, store.ErrConflict) && version == anyVersion && try < writeMemoTries {
			continue // changed since we read it: apply the change to the new state
		}
		if err != nil {
			return store.Memo{}, err
		}
		if m.ContentVersion != old.ContentVersion {
			a.markUnread(c.IdeaID, m, false)
			a.noteActivity(c, m, store.ActivityUpdated)
		}
		a.events.publish(c.IdeaID)
		a.recordChange(c, m, false, nil, r)
		return m, nil
	}
}

// setTitle sets a memo's title unless title is nil.
func setTitle(m *store.Memo, title *string) error {
	if title == nil {
		return nil
	}
	if strings.TrimSpace(*title) == "" {
		return errors.New("title is empty")
	}
	m.Title = *title
	return nil
}

// replace applies the replacements to content in order. An error says which
// replacement did not fit and how to fix it.
func replace(content string, edits []Replacement) (string, error) {
	for i, e := range edits {
		if e.Old == "" {
			if strings.TrimSpace(content) == "" {
				content = e.New
			} else {
				content = strings.TrimRight(content, "\n") + "\n\n" + e.New
			}
			continue
		}
		switch n := strings.Count(content, e.Old); n {
		case 1:
			content = strings.Replace(content, e.Old, e.New, 1)
		case 0:
			return "", fmt.Errorf("edit %d: old text not found in the memo's content (after the edits before it). Nothing was changed. Read the memo with get_memo and copy the text exactly, including Markdown", i+1)
		default:
			return "", fmt.Errorf("edit %d: old text occurs %d times in the memo's content. Nothing was changed. Include more of the surrounding text, so that it occurs once", i+1, n)
		}
	}
	return content, nil
}

// LinkMemos links two memos of the caller's idea.
func (a *App) LinkMemos(c Caller, x, y string) error {
	if err := requireControl(c); err != nil {
		return err
	}
	if x == y {
		return errors.New("cannot link a memo to itself")
	}
	for _, id := range []string{x, y} {
		m, err := a.st.Memo(c.IdeaID, id)
		if err != nil {
			return err
		}
		if m.Archived() {
			return errArchived(id)
		}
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
	Inputs []string // IDs of user inputs to pass on verbatim
	Note   string   // the control agent's text; the whole prompt if there are no inputs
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
	if strings.TrimSpace(s.Task) == "" {
		return "", errors.New("task is required")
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
	prompt, err := a.delegation(c.IdeaID, s.Inputs, s.Note)
	if err != nil {
		return "", err
	}
	if s.MemoID != "" {
		m, err := a.st.Memo(c.IdeaID, s.MemoID)
		if err != nil {
			return "", fmt.Errorf("memo_id: %w", err)
		}
		if m.Archived() {
			return "", fmt.Errorf("memo_id: %w", errArchived(m.ID))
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
// its session: the user inputs with the given IDs, verbatim, and the control
// agent's note. It returns at once; the answer is queued to the control
// agent. Starting an agent that is not running counts against the limit. An
// agent whose tools are unknown is refused: it would run without the tools its
// task needs.
func (a *App) SendToAgent(c Caller, agentID string, inputs []string, note string) error {
	if err := requireControl(c); err != nil {
		return err
	}
	text, err := a.delegation(c.IdeaID, inputs, note)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("there is no agent %s: list_agents shows the agents there are. The user may have pruned it; then start a new agent with spawn_agent and give it what it needs", agentID)
	}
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
// turn and drops its queued messages. It returns the memos the subagent
// changed in the turn; they are not reported again.
func (a *App) CancelSubagent(c Caller, agentID string) ([]store.MemoChange, error) {
	if err := requireControl(c); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, agentID)
	if err != nil {
		return nil, err
	}
	if ag.rec.Role != store.RoleSubagent {
		return nil, fmt.Errorf("agent %s is not a subagent", agentID)
	}
	if ag.rec.Status == store.StatusSuspended {
		return nil, errSuspended(agentID)
	}
	if !a.cancelLocked(ag) {
		return nil, fmt.Errorf("agent %s is not running (status %s)", agentID, ag.rec.Status)
	}
	changes := takeChangesLocked(ag)
	a.saveLocked(ag)
	return changes, nil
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
