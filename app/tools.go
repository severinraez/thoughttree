package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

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
	ToolAddFile     = "add_file"
	ToolGetFile     = "get_file"
	ToolLinkMemos   = "link_memos"

	ToolListHelperChanges = "list_helper_changes" // subagents only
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

// GetMemo returns a memo of the caller's idea, archived or not. It does not
// count as read by the caller, see OpenMemo.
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
// the canvas: near the memos it links to, moving other groups down if they are
// in the way, or at the first free place without any (see layout.PlaceNew). A
// subagent must give a report, which reaches the control agent when its turn
// ends; the control agent's report is ignored.
func (a *App) CreateMemo(c Caller, title, content string, linkTo []string, r MemoReport) (store.Memo, error) {
	return a.CreateMemoOfKind(c, title, content, "", linkTo, r)
}

// CreateMemoOfKind is CreateMemo for a memo of the given kind: empty for a
// normal memo, or store.KindNotes for an agent memo, which takes no status
// or questions and is added to the subagent's agent memos. Only the app
// creates handover memos.
func (a *App) CreateMemoOfKind(c Caller, title, content, kind string, linkTo []string, r MemoReport) (store.Memo, error) {
	return a.createMemoBy(c, a.callerRunner(c), title, content, kind, linkTo, r)
}

// CreateMemoFromResult is CreateMemo for the control agent with the latest
// answer of the subagent agentID as the content, so that the control agent need
// not write it again. The memo carries the subagent's runner, as if the
// subagent had written it.
func (a *App) CreateMemoFromResult(c Caller, title, agentID string, linkTo []string, r MemoReport) (store.Memo, error) {
	if err := requireControl(c); err != nil {
		return store.Memo{}, err
	}
	a.mu.Lock()
	ag, err := a.lookupLocked(c.IdeaID, agentID)
	var rec store.AgentRecord
	if err == nil {
		rec = ag.rec
	}
	a.mu.Unlock()
	if err != nil {
		return store.Memo{}, fmt.Errorf("from_result: %w", err)
	}
	if rec.Role != store.RoleSubagent {
		return store.Memo{}, fmt.Errorf("from_result: agent %s is not a subagent", agentID)
	}
	if strings.TrimSpace(rec.Result) == "" {
		return store.Memo{}, fmt.Errorf("from_result: agent %s has given no result with text yet", agentID)
	}
	return a.createMemoBy(c, rec.Runner, title, rec.Result, "", linkTo, r)
}

// checkKind checks the kind an agent gives for a new memo.
func checkKind(kind string) error {
	switch kind {
	case "", store.KindNotes:
		return nil
	case store.KindHandover:
		return errors.New(`kind "handover": only the app creates handover memos, when an agent hands over. Use kind "notes" for other working notes`)
	default:
		return fmt.Errorf(`kind %q is not one of: notes, or none for a normal memo`, kind)
	}
}

// createMemoBy is CreateMemoOfKind for a memo whose text was written on runner.
func (a *App) createMemoBy(c Caller, runner, title, content, kind string, linkTo []string, r MemoReport) (store.Memo, error) {
	if err := checkKind(kind); err != nil {
		return store.Memo{}, err
	}
	if err := checkReport(c, r, kind != ""); err != nil {
		return store.Memo{}, err
	}
	if err := a.checkWriter(c); err != nil {
		return store.Memo{}, err
	}
	c = a.asHelper(c)
	if strings.TrimSpace(title) == "" {
		return store.Memo{}, errors.New("title is empty")
	}
	note, err := a.checkChange(c, r, kind != "", content)
	if err != nil {
		return store.Memo{}, err
	}
	m := store.Memo{Title: title, Content: content, Status: r.Status, Kind: kind, Runner: runner, Questions: cleanQuestions(r.Questions)}
	note.Shared = a.sharing(c.IdeaID, note.Inputs)
	m, err = a.createMemo(c.IdeaID, m, linkTo, slices.Concat(note.Inputs, note.Shared))
	if err != nil {
		return m, err
	}
	if m.AgentMemo() {
		a.addAgentMemo(c, m.ID)
		a.recordChange(c, m, true, linkTo, r)
		a.events.publish(c.IdeaID)
		return m, nil
	}
	a.markUnread(c.IdeaID, m, true)
	a.noteActivity(c, m, store.ActivityCreated, note)
	a.events.publish(c.IdeaID)
	a.recordChange(c, m, true, linkTo, r)
	return m, nil
}

// createMemo stores m as a new memo, places it and links it to the memos in
// linkTo, which must exist and not be archived. It replaces the placeholders for
// inputs, those it is created for, and links it to the memos that the user drew
// a link from for them. It takes a.layoutMu, so the
// caller may hold a.mu but not a.layoutMu.
func (a *App) createMemo(ideaID string, m store.Memo, linkTo, inputs []string) (store.Memo, error) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		return store.Memo{}, err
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
	m, err = a.st.CreateMemo(ideaID, m)
	if err != nil {
		return store.Memo{}, err
	}
	drawn, err := a.drawnLinks(ideaID, inputs)
	if err != nil {
		return m, err
	}
	links := slices.Clone(linkTo)
	for _, id := range drawn {
		if !slices.Contains(links, id) {
			links = append(links, id)
		}
	}
	if err := a.place(ideaID, m, links, inputs); err != nil {
		return m, err
	}
	for _, id := range links {
		_, err := a.st.LinkUserMemo(ideaID, m.ID, id, true)
		if errors.Is(err, store.ErrNotFound) { // neither is a user memo
			err = a.st.LinkMemos(ideaID, m.ID, id)
		}
		if err != nil {
			return m, err
		}
	}
	if len(links) > 0 {
		if m, err = a.st.Memo(ideaID, m.ID); err != nil {
			return store.Memo{}, err
		}
	}
	return m, nil
}

// drawnLinks returns the memos that the user drew a link from to where the memo
// for the inputs goes, without archived ones. An input counts for the first memo
// created for it only.
func (a *App) drawnLinks(ideaID string, inputs []string) ([]string, error) {
	found, err := a.findInputs(ideaID, inputs)
	if err != nil || !slices.ContainsFunc(found, func(in placedInput) bool { return in.LinkTo != "" }) {
		return nil, err
	}
	acts, err := a.st.Activities(ideaID)
	if err != nil {
		return nil, err
	}
	memos, err := a.st.CanvasMemos(ideaID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, in := range found {
		done := func(act store.Activity) bool { return act.Kind == store.ActivityCreated && act.For(in.ID) }
		there := func(m store.Memo) bool { return m.ID == in.LinkTo && !m.Archived() }
		if slices.ContainsFunc(memos, there) && !slices.ContainsFunc(acts, done) {
			ids = append(ids, in.LinkTo)
		}
	}
	return ids, nil
}

// place puts a new memo on the canvas, near the memos in links, which it is
// about to be linked to. Groups of memos that are in its way move down (see
// layout.PlaceNew). Without links, or where the user chose its place, it takes that
// of the placeholder for one of inputs, if there is one. The caller holds
// a.layoutMu.
func (a *App) place(ideaID string, m store.Memo, links, inputs []string) error {
	c, err := a.cards(ideaID)
	if err != nil {
		return err
	}
	p, reserved := takePlaceholders(c.layout, inputs)
	if reserved && (len(links) == 0 || a.chosePlace(ideaID, inputs)) {
		c.layout[m.ID] = store.Frame{X: p.X, Y: p.Y}
	} else {
		c.placeNew(m, links)
	}
	return a.st.SetLayout(ideaID, c.layout)
}

// chosePlace reports whether the user chose the place of the memo that one of
// the inputs leads to: by asking for it there, or by dropping its placeholder.
func (a *App) chosePlace(ideaID string, inputs []string) bool {
	found, err := a.findInputs(ideaID, inputs)
	return err == nil && slices.ContainsFunc(found, func(in placedInput) bool { return in.At != nil || in.DroppedAt != nil })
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
// occur exactly once, unless All is set: then every occurrence is replaced. An
// empty Old appends New to the content.
type Replacement struct {
	Old, New string
	All      bool
}

// EditMemo changes parts of a memo's content by replacing text, in the given
// order, and its title unless title is nil. If a replacement does not fit,
// nothing is changed. It needs no version: it applies the replacements to the
// memo as it is now, so that a change by the user in between does not refuse
// it unless it touched the replaced text. The report is as for CreateMemo.
func (a *App) EditMemo(c Caller, memoID string, title *string, edits []Replacement, r MemoReport) (store.Memo, error) {
	done, err := a.EditMemoParts(c, memoID, MemoEdit{Title: title, Edits: edits}, r)
	return done.Memo, err
}

// MemoEdit is what to change in a memo: first Edits, then Tables, each on the
// result of the ones before. A nil Title keeps the title.
type MemoEdit struct {
	Title  *string
	Edits  []Replacement
	Tables []TableEdit
}

// EditedMemo is a memo after a MemoEdit, with what changed.
type EditedMemo struct {
	Memo    store.Memo
	Changed []Passage
	More    int // how many changed passages there are besides those
	Tables  []TableChange
}

// EditMemoParts is EditMemo that can also change tables, by the names of their
// rows and columns, and returns what changed.
func (a *App) EditMemoParts(c Caller, memoID string, e MemoEdit, r MemoReport) (EditedMemo, error) {
	var done EditedMemo
	var spans []span
	m, err := a.writeMemo(c, memoID, anyVersion, r, func(m *store.Memo) error {
		content, at, err := replace(m.Content, e.Edits)
		if err != nil {
			return err
		}
		if content, at, done.Tables, err = editTables(content, e.Tables, at); err != nil {
			return err
		}
		m.Content, spans = content, at
		return setTitle(m, e.Title)
	})
	if err != nil {
		return EditedMemo{}, err
	}
	done.Memo = m
	done.Changed, done.More = passages(m.Content, spans)
	return done, nil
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
	m, err := a.st.Memo(c.IdeaID, memoID)
	if err != nil {
		return store.Memo{}, err
	}
	if c.Role == store.RoleCLI && m.AgentMemo() {
		return store.Memo{}, errors.New("this is an agent memo, the working notes of thoughttree's own agents: you may read it, but not change it")
	}
	if err := checkReport(c, r, m.AgentMemo()); err != nil {
		return store.Memo{}, err
	}
	if err := a.checkWriter(c); err != nil {
		return store.Memo{}, err
	}
	c = a.asHelper(c)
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
		note, err := a.checkChange(c, r, m.AgentMemo(), m.Content)
		if err != nil {
			return store.Memo{}, err
		}
		if r.Status != "" {
			m.Status = r.Status
		}
		if r.Questions != nil {
			m.Questions = cleanQuestions(r.Questions)
		}
		m, err = a.st.UpdateMemo(c.IdeaID, m)
		if errors.Is(err, store.ErrConflict) && version == anyVersion && try < writeMemoTries {
			continue // changed since we read it: apply the change to the new state
		}
		if err != nil {
			return store.Memo{}, err
		}
		if m.AgentMemo() {
			// Agents' working notes: no unread mark, no update, no report.
			a.recordChange(c, m, false, nil, r)
			a.events.publish(c.IdeaID)
			return m, nil
		}
		if m.ContentVersion != old.ContentVersion {
			a.markUnread(c.IdeaID, m, false)
			a.noteActivity(c, m, store.ActivityUpdated, note)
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

// replace applies the replacements to content in order, and returns the new
// texts' places in the result. An error says which replacement did not fit and
// how to fix it.
func replace(content string, edits []Replacement) (string, []span, error) {
	var spans []span
	for i, e := range edits {
		if e.Old == "" && e.All {
			return "", nil, fmt.Errorf("edit %d: replace_all needs old. Nothing was changed", i+1)
		}
		if e.Old == "" {
			if strings.TrimSpace(content) == "" {
				content = ""
			} else {
				content = strings.TrimRight(content, "\n") + "\n\n"
			}
			for i := range spans { // white space at the end may be gone
				spans[i].start, spans[i].end = min(spans[i].start, len(content)), min(spans[i].end, len(content))
			}
			spans = append(spans, span{len(content), len(content) + len(e.New)})
			content += e.New
			continue
		}
		switch n := strings.Count(content, e.Old); {
		case n == 1 || n > 1 && e.All:
			from := 0
			for range n {
				at := from + strings.Index(content[from:], e.Old)
				spans = moved(spans, span{at, at + len(e.Old)}, len(e.New))
				content = content[:at] + e.New + content[at+len(e.Old):]
				from = at + len(e.New)
			}
		case n == 0:
			return "", nil, fmt.Errorf("edit %d: old text not found in the memo's content (after the edits before it). Nothing was changed. Read the memo with get_memo and copy the text exactly, including Markdown", i+1)
		default:
			return "", nil, fmt.Errorf("edit %d: old text occurs %d times in the memo's content. Nothing was changed. Include more of the surrounding text, so that it occurs once, or set replace_all to replace all of them", i+1, n)
		}
	}
	return content, spans, nil
}

// LinkMemos links two memos of the caller's idea. A subagent may only link an
// agent memo it works with (one in its agent memos) to another memo.
func (a *App) LinkMemos(c Caller, x, y string) error {
	if x == y {
		return errors.New("cannot link a memo to itself")
	}
	own := false
	for _, id := range []string{x, y} {
		m, err := a.st.Memo(c.IdeaID, id)
		if err != nil {
			return err
		}
		if m.Archived() {
			return errArchived(id)
		}
		own = own || m.AgentMemo() && a.worksWith(c, id)
	}
	if c.Role != store.RoleControl && !own {
		return errors.New("you may only link an agent memo you work with to another memo")
	}
	if err := a.st.LinkMemos(c.IdeaID, x, y); err != nil {
		return err
	}
	a.events.publish(c.IdeaID)
	return nil
}

// worksWith reports whether memo id is among the agent memos of c.
func (a *App) worksWith(c Caller, id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	return err == nil && slices.Contains(ag.rec.AgentMemos, id)
}

// Spawn describes a subagent to start.
type Spawn struct {
	Task   string   // short label
	Inputs []string // IDs of user inputs to pass on verbatim
	Note   string   // the control agent's text; the whole prompt if there are no inputs
	Tools  []string // built-in tools, from SubagentTools
	MemoID string   // the memo it concerns, if any
	// ResultIn says where the result goes: ResultInNew, ResultInNone, the ID of
	// a memo, or the ID of an input whose memo will hold this result too. Empty
	// means that it is not known, which counts as new.
	ResultIn string
	// FromHandover is the ID of a handover memo the subagent branches off
	// from: it shares the memo, with a State section of its own.
	FromHandover string
	// AgentMemos are the IDs of further agent memos it works with, such as
	// another agent's notes.
	AgentMemos []string
	// Runner is the runner it runs on, one the idea allows; empty means the
	// idea's default. It keeps it.
	Runner string
	// Model is the model it uses, from SubagentModels; empty means
	// Options.Model. It keeps it.
	Model string
	// Effort is its effort level, from agents.EffortLevels; empty means the
	// idea's.
	Effort string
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
	if s.Model != "" && !slices.Contains(SubagentModels, s.Model) {
		return "", fmt.Errorf("model %q is not allowed; choose from %s, or leave it out for the default", s.Model, strings.Join(SubagentModels, ", "))
	}
	if s.Effort != "" {
		if err := checkEffort(s.Effort); err != nil {
			return "", err
		}
	}
	runner, err := a.checkRunner(c.IdeaID, s.Runner)
	if err != nil {
		return "", err
	}
	msg, err := a.delegation(c.IdeaID, s.Inputs, s.Note)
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
		msg.Text += fmt.Sprintf("\n\n(This task concerns memo %s %q; read it with get_memo if you need it.)", m.ID, m.DisplayTitle())
	}
	var agentMemos []string
	if s.FromHandover != "" {
		if _, ok := a.liveAgentMemo(c.IdeaID, s.FromHandover, store.KindHandover); !ok {
			return "", fmt.Errorf("from_handover: %s is not a handover memo that is not archived", s.FromHandover)
		}
		agentMemos = append(agentMemos, s.FromHandover)
	}
	for _, id := range s.AgentMemos {
		if _, ok := a.liveAgentMemo(c.IdeaID, id, ""); !ok {
			return "", fmt.Errorf("agent_memos: %s is not an agent memo that is not archived", id)
		}
		if !slices.Contains(agentMemos, id) {
			agentMemos = append(agentMemos, id)
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return "", errClosed
	}
	if a.resetting[c.IdeaID] {
		return "", errResettingTool
	}
	if err := a.setResultLocked(c.IdeaID, &msg, s.ResultIn); err != nil {
		return "", err
	}
	if err := a.checkLimitLocked(); err != nil {
		return "", err
	}
	ag, err := a.newAgentLocked(store.AgentRecord{
		IdeaID:      c.IdeaID,
		Role:        store.RoleSubagent,
		Runner:      storedRunner(runner),
		Model:       s.Model,
		Effort:      s.Effort,
		Task:        s.Task,
		MemoID:      s.MemoID,
		Tools:       tools,
		AgentMemos:  agentMemos,
		FirstPrompt: msg.Text,
	})
	if err != nil {
		return "", err
	}
	if s.FromHandover != "" {
		// Its own State section, and a link to the memo its task concerns.
		heading := stateHeading(ag.rec.ID)
		if _, err := a.changeMemo(c.IdeaID, s.FromHandover, func(m *store.Memo) { m.Content = addSection(m.Content, heading) }); err != nil {
			log.Printf("app: add the State section of agent %s to memo %s: %v", ag.rec.ID, s.FromHandover, err)
		}
		if s.MemoID != "" {
			if err := a.st.LinkMemos(c.IdeaID, s.FromHandover, s.MemoID); err != nil {
				log.Printf("app: link handover memo %s to memo %s: %v", s.FromHandover, s.MemoID, err)
			}
		}
	}
	a.enqueueLocked(ag, msg)
	a.correctPlaceholdersLocked(c, msg, s.ResultIn)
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
// agent. An agent that is working gets it during its turn (see deliverLocked).
// Starting an agent that is not running counts against the limit. An
// agent whose tools are unknown is refused: it would run without the tools its
// task needs.
//
// With handover, the agent first writes its handover for the message, and
// then gets the message in a fresh session.
func (a *App) SendToAgent(c Caller, agentID string, inputs []string, note string, handover bool) error {
	_, err := a.Send(c, agentID, Send{Inputs: inputs, Note: note, Handover: handover})
	return err
}

// StopAndSend is SendToAgent for when the user wants what the agent is doing
// stopped: its running command and its background commands are stopped, and it
// goes on with the message at once. Unlike with CancelSubagent, its other
// messages stay. An agent that is not working just gets the message.
func (a *App) StopAndSend(c Caller, agentID string, inputs []string, note string) error {
	_, err := a.Send(c, agentID, Send{Inputs: inputs, Note: note, Stop: true})
	return err
}

// Send is a message to a subagent, with what goes with it.
type Send struct {
	Inputs   []string // IDs of user inputs to pass on verbatim
	Note     string   // the control agent's text
	Handover bool     // see SendToAgent
	Stop     bool     // see StopAndSend; not together with Handover
	ResultIn string   // see Spawn.ResultIn
	// Effort is the effort level the agent has from its next turn on; empty
	// leaves it as it is. If the agent reads the message while it works, it
	// still answers it at its old level.
	Effort string
}

// Send sends s to one of the caller's subagents and returns what became of the
// message so far. If it is refused, the agent's effort level stays as it was.
func (a *App) Send(c Caller, agentID string, s Send) (Delivery, error) {
	if err := requireControl(c); err != nil {
		return 0, err
	}
	if s.Effort != "" {
		if err := checkEffort(s.Effort); err != nil {
			return 0, err
		}
	}
	msg, err := a.delegation(c.IdeaID, s.Inputs, s.Note)
	if err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, agentID)
	if errors.Is(err, store.ErrNotFound) {
		return 0, fmt.Errorf("there is no agent %s: list_agents shows the agents there are. The user may have pruned it; then start a new agent with spawn_agent and give it what it needs", agentID)
	}
	if err != nil {
		return 0, err
	}
	if ag.rec.Role != store.RoleSubagent {
		return 0, fmt.Errorf("agent %s is not a subagent", agentID)
	}
	if _, err := a.checkRunner(c.IdeaID, store.RunnerOrHost(ag.rec.Runner)); err != nil {
		return 0, fmt.Errorf("agent %s cannot be continued: it runs on runner %s, which this idea no longer allows or which is not configured. Start a new agent with spawn_agent on an allowed runner instead, and give it what it needs, such as the memos the old one wrote (%w)", agentID, store.RunnerOrHost(ag.rec.Runner), err)
	}
	if ag.rec.Tools == nil {
		return 0, fmt.Errorf("agent %s cannot be continued: it was started by an older version of the app, which did not store which built-in tools it was given. Start a new agent with spawn_agent instead, and put what it needs to know into the prompt", agentID)
	}
	if a.closed {
		return 0, errClosed
	}
	if a.resetting[c.IdeaID] {
		return 0, errResettingTool
	}
	if ag.rec.Status == store.StatusSuspended {
		return 0, errSuspended(agentID)
	}
	if !ag.active {
		if err := a.checkLimitLocked(); err != nil {
			return 0, err
		}
	}
	if s.Stop && ag.handingOver() {
		return 0, fmt.Errorf("agent %s is handing over, or will before it gets further messages, so it cannot be stopped for this one: nothing was sent. Send it without stop_running, or cancel the agent with cancel_agent if the user wants that", agentID)
	}
	if err := a.setResultLocked(c.IdeaID, &msg, s.ResultIn); err != nil {
		return 0, err
	}
	if s.Effort != "" {
		a.setEffortLocked(ag, s.Effort)
	}
	worked := ag.active
	if s.Handover && (ag.rec.SessionID != "" || ag.sess != nil) {
		a.enqueueLocked(ag, store.Message{Handover: true, HandoverFor: msg.Text})
	}
	msg.Stop = s.Stop
	a.enqueueLocked(ag, msg)
	delivery := ag.deliveryLocked(worked)
	a.correctPlaceholdersLocked(c, msg, s.ResultIn)
	return delivery, nil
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
