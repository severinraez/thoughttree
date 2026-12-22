package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// Helpers are claude's own subagents, which run inside an agent's session. The
// app gives subagents the tools for them (config), but does not start them: it
// follows them in what claude prints, and stores them under their agent. They
// call the app's tools with their agent's token, so the app tells their
// changes to memos apart by the ID of the tool call (asHelper).

// Built-in tools that subagents get if their runner allows it, on top of the
// SubagentTools they were given.
const (
	toolAgent = "Agent"
	toolSkill = "Skill"
)

// helperPrompt is the line added to the system prompt of an agent that can
// start helpers.
const helperPrompt = `- Helpers you start with the Agent tool have your thoughttree tools, but not these instructions. Decide for each one whether it writes memos or only reports to you, and tell it. If it writes, also tell it which memo to create or change, which memo to link to and which input IDs to name. The app counts its changes as yours, so check them. Once your helpers are done, list_helper_changes shows which memos each of them changed.`

// skillPrompt is the line added to the system prompt of an agent that can use
// skills.
const skillPrompt = `- These instructions come before any skill. If a skill wants to ask the user something or wait for approval, put the question into the memo's questions and end your turn. Leave out steps that need tools you don't have.`

// stoppedHelperNote tells an agent that the user stopped one of its helpers.
// claude itself only says "[Request interrupted by user for tool use]", after
// which agents stopped working altogether.
func stoppedHelperNote(task string) string {
	return fmt.Sprintf("[note from the app]\nThe user stopped your helper %q. That is about this helper only: go on with your task. What the helper was doing may be half done.", task)
}

// addHelperTools sets what an agent on runner r may do with helpers and
// skills. r is nil if the runner is not configured.
func addHelperTools(cfg *agents.Config, r *runners.Runner) {
	if r == nil {
		r, _ = runners.Default().Get(runners.HostName)
	}
	cfg.Tools = slices.Clone(cfg.Tools)
	if r.Helpers() {
		cfg.Tools = append(cfg.Tools, toolAgent)
		cfg.AppendSystemPrompt += "\n" + helperPrompt
	}
	if r.Skills {
		cfg.Tools = append(cfg.Tools, toolSkill)
		cfg.AppendSystemPrompt += "\n" + skillPrompt
	}
	// A skill can start helpers without the Agent tool. claude takes no 0 for
	// the limits, so those are then its own.
	cfg.ReportHelpers = r.Helpers() || r.Skills
	cfg.MaxHelpers, cfg.MaxHelperDepth = r.MaxHelpers, r.MaxHelperDepth
}

// restoreHelpers loads the helpers of an agent. Those that were running when
// the previous process ended are gone.
func (a *App) restoreHelpers(ag *agent) error {
	recs, err := a.st.Helpers(ag.rec.IdeaID, ag.rec.ID)
	if err != nil {
		return err
	}
	for i := range recs {
		ag.helpers = append(ag.helpers, &recs[i])
	}
	a.endHelpersLocked(ag)
	return nil
}

func (ag *agent) helper(id string) *store.HelperRecord {
	for _, h := range ag.helpers {
		if h.ID == id {
			return h
		}
	}
	return nil
}

// runningHelpers returns how many helpers of ag are running.
func (ag *agent) runningHelpers() int {
	n := 0
	for _, h := range ag.helpers {
		if h.Status == store.StatusRunning {
			n++
		}
	}
	return n
}

// helperEvent notes something that a helper of ag did, or that it started or
// ended.
func (a *App) helperEvent(ag *agent, e agents.Event) {
	if e.Kind == agents.EventCall {
		a.addCall(ag.rec.IdeaID, *e.Call)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	src := source{ag.rec.IdeaID, ag.rec.ID, e.Helper}
	h := ag.helper(e.Helper)
	if e.Kind == agents.EventHelper && e.About.Status == agents.HelperRunning {
		if h == nil {
			h = &store.HelperRecord{ID: e.Helper, AgentID: ag.rec.ID, ToolID: e.About.ToolID, Task: oneLine(e.About.Task), Type: e.About.Type}
			if h.Task == "" {
				h.Task = "Helper"
			}
			ag.helpers = append(ag.helpers, h)
		}
		h.Status, h.Ended = store.StatusRunning, time.Time{}
		a.saveHelperLocked(ag, h)
		if e.About.Prompt != "" {
			a.transcripts.add(src, store.TranscriptEntry{Kind: store.EntryPrompt, Text: e.About.Prompt})
		}
		a.events.publish(ag.rec.IdeaID)
		return
	}
	if h == nil {
		return // cannot happen: its start comes first
	}
	switch e.Kind {
	case agents.EventHelper:
		status := string(e.About.Status) // the same words as in the store
		reason := ""
		switch {
		case status != store.StatusStopped:
		case ag.stopped[h.ID]:
			reason = "Stopped by you"
		default:
			reason = "Stopped"
		}
		a.endHelperLocked(ag, h, status, reason)
	case agents.EventModel:
		if h.UsedModel != e.Model {
			h.UsedModel = e.Model
			a.saveHelperLocked(ag, h)
		}
	case agents.EventContext:
		a.transcripts.step(src, e.Context, h.Context)
		h.Context = e.Context
		a.saveHelperLocked(ag, h)
	default:
		if e.Kind == agents.EventToolUse {
			h.ToolCalls++ // saved with the next step, or at its end
		}
		a.transcripts.event(src, e)
	}
}

// endHelperLocked notes that a helper has ended; reason, if any, goes to the
// end of its transcript.
func (a *App) endHelperLocked(ag *agent, h *store.HelperRecord, status, reason string) {
	h.Status, h.Ended = status, time.Now().UTC()
	a.saveHelperLocked(ag, h)
	delete(ag.stopped, h.ID)
	if reason != "" {
		a.transcripts.add(source{ag.rec.IdeaID, ag.rec.ID, h.ID}, store.TranscriptEntry{Kind: store.EntryError, Text: reason})
	}
	a.events.publish(ag.rec.IdeaID)
}

// endHelpersLocked notes that the helpers of ag that are still running ended
// with the claude process they ran in.
func (a *App) endHelpersLocked(ag *agent) {
	for _, h := range ag.helpers {
		if h.Status == store.StatusRunning {
			a.endHelperLocked(ag, h, store.StatusStopped, "Stopped, as its agent's turn ended")
		}
	}
}

// saveHelperLocked stores a helper. Like for agents, a failure is logged.
func (a *App) saveHelperLocked(ag *agent, h *store.HelperRecord) {
	rec, err := a.st.SaveHelper(ag.rec.IdeaID, *h)
	if err != nil {
		log.Printf("app: save helper %s of agent %s: %v", h.ID, ag.rec.ID, err)
		return
	}
	*h = rec
	a.transcripts.events.publish(key(ag.rec.IdeaID, ag.rec.ID))
}

// Helpers returns the helpers of an agent, the oldest first.
func (a *App) Helpers(ideaID, agentID string) ([]store.HelperRecord, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return nil, err
	}
	recs := make([]store.HelperRecord, len(ag.helpers))
	for i, h := range ag.helpers {
		recs[i] = *h
	}
	return recs, nil
}

// StopHelper stops a helper for the user. Its agent goes on and is told.
// Stopping one that is not running does nothing.
func (a *App) StopHelper(ideaID, agentID, helperID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return err
	}
	h := ag.helper(helperID)
	if h == nil {
		return fmt.Errorf("app: helper %s: %w", helperID, store.ErrNotFound)
	}
	if h.Status != store.StatusRunning || ag.stopped[h.ID] {
		return nil
	}
	if ag.input == nil || !ag.input.StopHelper(h.ID, stoppedHelperNote(h.Task)) {
		return errors.New("app: stop helper: its agent's turn is ending, and the helper ends with it")
	}
	if ag.stopped == nil {
		ag.stopped = make(map[string]bool)
	}
	ag.stopped[h.ID] = true
	return nil
}

// ListHelperChanges returns the caller's helpers with the memos each of them
// changed, the oldest first.
func (a *App) ListHelperChanges(c Caller) ([]store.HelperRecord, error) {
	return a.Helpers(c.IdeaID, c.AgentID)
}

// recordHelperChangeLocked notes a change to a memo by a helper of ag.
func (a *App) recordHelperChangeLocked(ag *agent, helperID string, ch store.MemoChange) {
	if h := ag.helper(helperID); h != nil {
		h.Changes = addChange(h.Changes, ch)
		a.saveHelperLocked(ag, h)
	}
}

// helperWait is how long a tool call waits for claude's output to say who
// made it: the call and the output come over different connections. A
// variable, so that tests can shorten it.
var helperWait = 2 * time.Second

// asHelper returns c with Helper set if a helper of the agent made the call.
// If that cannot be told, the call counts as the agent's.
func (a *App) asHelper(c Caller) Caller {
	if c.Role != store.RoleSubagent || c.ToolUse == "" {
		return c
	}
	a.mu.Lock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	running := err == nil && ag.runningHelpers() > 0
	a.mu.Unlock()
	if !running {
		return c
	}
	helper, ok := ag.toolUses.find(c.ToolUse, helperWait)
	if !ok {
		log.Printf("app: agent %s: cannot tell who made tool call %s; it counts as the agent's", c.AgentID, c.ToolUse)
	}
	if helper == "" {
		return c
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if h := ag.helper(helper); h != nil {
		c.Helper, c.HelperTask = h.ID, h.Task
	}
	return c
}

// toolUses knows who made the tool calls of a turn.
type toolUses struct {
	mu      sync.Mutex
	helpers map[string]string // tool use ID → helper ID, "" for the agent itself
	changed chan struct{}     // closed when a call is added, if somebody waits
}

func (u *toolUses) reset() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.helpers = make(map[string]string)
}

func (u *toolUses) add(id, helper string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.helpers == nil {
		u.helpers = make(map[string]string)
	}
	u.helpers[id] = helper
	if u.changed != nil {
		close(u.changed)
		u.changed = nil
	}
}

// find returns the helper that made a call. It waits up to d for the call to
// be added.
func (u *toolUses) find(id string, d time.Duration) (helper string, ok bool) {
	timeout := time.After(d)
	for {
		u.mu.Lock()
		helper, ok = u.helpers[id]
		if !ok && u.changed == nil {
			u.changed = make(chan struct{})
		}
		changed := u.changed
		u.mu.Unlock()
		if ok {
			return helper, true
		}
		select {
		case <-changed:
		case <-timeout:
			return "", false
		}
	}
}
