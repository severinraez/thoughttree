package web

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// maxUpdates is how many inputs, and how many changes, the updates sidebar
// shows at most.
const maxUpdates = 100

// updatesView is the sidebar of the user's inputs, with the replies, and the
// latest changes by agents.
type updatesView struct {
	Rows []updatesRow // the latest first
}

// Kinds of updatesRow. Which ones are shown follows from the sidebar's
// checkboxes, see input.css.
const (
	rowInput  = "input"
	rowOwn    = "own"    // a change that belongs to no input
	rowLinked = "linked" // a change that is also in the reply to an input
)

// updatesRow is a row of the sidebar: an input or a change.
type updatesRow struct {
	Kind   string
	Input  *inputRow
	Change *updateView
	at     time.Time
}

// Changes reports whether there are changes by agents.
func (v updatesView) Changes() bool {
	return slices.ContainsFunc(v.Rows, func(r updatesRow) bool { return r.Change != nil })
}

// updateView is what an agent did to a memo in a row of activities: one row
// in the sidebar, or one memo in an agent's tooltip.
type updateView struct {
	Memo      memoRef // Archived if the memo is archived now
	Label     string  // what was done, for example "created" or "updated 3×"
	When      string  // when it was last done, relative to now
	Time      string  // the same, in full, for the tooltip
	Status    string  // what a subagent reported, one of store.MemoStatuses; "" if nothing
	Questions bool    // the subagent said the memo has questions for the user
	Unread    bool    // the user has not seen the memo since; set on its latest row only
	Agent     agentChip
	Notes     []replyLine // what the agent said about it; sidebar only

	inputs []string // the inputs it is for
	at     time.Time
}

// agentChip names the agent that changed a memo.
type agentChip struct {
	ID      string
	Label   string // its task, or "Control agent"
	Control bool
	CLI     bool // it is a CLI session of the user's
	Running bool
	// Dot is the background class of the dot that shows it is running: the
	// colour of its runner.
	Dot   string
	Known bool // it has a circle in the session bar, so its transcript can be shown

	// Helper is what the agent's helper does that made the change, and
	// HelperURL is where its transcript is; empty if it was the agent itself.
	Helper, HelperURL string

	// Runner is where it runs or ran. It is nil if that is not known, if only
	// host is configured, and for the control agent and CLI sessions, which
	// have no choice of runner.
	Runner *runnerLabel
}

// run is activities by one agent on one memo that are put together.
type run struct {
	memoID, agentID, role string
	helper, helperTask    string // the agent's helper that did it, if any
	task, runner          string // of the agent, as recorded then; see store.Activity
	created, archived     bool
	updates               int
	last                  time.Time // of the latest activity
	status                string    // of the latest activity that has one
	questions             bool
	acts                  []store.Activity // the latest first
}

// label says what the agent did in the run.
func (r run) label() string {
	var parts []string
	if r.created {
		parts = append(parts, "created")
	}
	switch {
	case r.updates == 1:
		parts = append(parts, "updated")
	case r.updates > 1:
		parts = append(parts, fmt.Sprintf("updated %d×", r.updates))
	}
	if r.archived {
		parts = append(parts, "archived")
	}
	return strings.Join(parts, ", ")
}

// group puts activities (the oldest first) together into runs, the latest
// first. Activities by the same agent, or helper, on the same memo are put together if
// they follow each other, or with byMemo always.
func group(acts []store.Activity, byMemo bool) []run {
	var runs []run
	index := map[string]int{} // memo ID → its run, with byMemo
	for i := len(acts) - 1; i >= 0; i-- {
		a := acts[i]
		k := -1
		if byMemo {
			if j, ok := index[a.MemoID]; ok {
				k = j
			}
		} else if n := len(runs); n > 0 && runs[n-1].memoID == a.MemoID && runs[n-1].agentID == a.AgentID && runs[n-1].helper == a.Helper && slices.Equal(runs[n-1].acts[0].Inputs, a.Inputs) {
			k = n - 1
		}
		if k < 0 {
			runs = append(runs, run{memoID: a.MemoID, agentID: a.AgentID, role: a.Role, helper: a.Helper, helperTask: a.HelperTask, task: a.Task, runner: a.Runner, last: a.Time})
			k = len(runs) - 1
			index[a.MemoID] = k
		}
		r := &runs[k]
		r.acts = append(r.acts, a)
		switch a.Kind {
		case store.ActivityCreated:
			r.created = true
		case store.ActivityUpdated:
			r.updates++
		case store.ActivityArchived:
			r.archived = true
		}
		if r.status == "" && a.Status != "" {
			r.status, r.questions = a.Status, a.Questions
		}
	}
	return runs
}

// updateViews turns runs into rows, at most limit (0 for all). A run of a
// memo that does not exist is left out. cfg names the agents' runners.
func updateViews(runs []run, memos map[string]store.Memo, agents []store.AgentRecord, cfg *runners.Config, unread store.Unread, now time.Time, limit int) []updateView {
	byID := make(map[string]store.AgentRecord, len(agents))
	for _, a := range agents {
		byID[a.ID] = a
	}
	marked := map[string]bool{}
	var vs []updateView
	for _, r := range runs {
		if limit > 0 && len(vs) == limit {
			break
		}
		m, ok := memos[r.memoID]
		if !ok {
			continue
		}
		v := updateView{
			Memo:   refTo(m),
			Label:  r.label(),
			When:   ago(now, r.last),
			Time:   fullTime(r.last),
			Status: r.status, Questions: r.questions,
			Agent: chipOf(r, byID, cfg),
			Notes: runNotes(r, m), inputs: r.acts[0].Inputs, at: r.last,
		}
		if _, ok := unread[m.ID]; ok && !m.Archived() && !marked[m.ID] {
			v.Unread, marked[m.ID] = true, true
		}
		vs = append(vs, v)
	}
	return vs
}

// runNotes returns what the agent said about the changes in r, all to m.
func runNotes(r run, m store.Memo) []replyLine {
	acts := slices.Clone(r.acts)
	slices.Reverse(acts)
	acts = slices.DeleteFunc(acts, func(a store.Activity) bool { return len(a.Notes) == 0 })
	if len(acts) == 0 {
		return nil
	}
	ref := refTo(m)
	ref.chapters = &memoChapters{content: m.Content}
	var lines []replyLine
	for _, n := range notesOf(acts) {
		l := replyLine{Note: n.note, Memo: ref, Here: true, Jump: true}
		if _, ok := ref.chapters.name(n.chapter); ok {
			l.Memo.Chapter = n.chapter
		}
		lines = append(lines, l)
	}
	return lines
}

// chipOf names the agent of a run, and its runner by cfg. The agent's record
// may be gone, after it was pruned or the agents were reset: then the run says
// what it was, unless it is from before that was recorded.
func chipOf(r run, agents map[string]store.AgentRecord, cfg *runners.Config) agentChip {
	c := agentChip{ID: r.agentID, Control: r.role == store.RoleControl, CLI: r.role == store.RoleCLI}
	a, ok := agents[r.agentID]
	switch {
	case ok && c.Control:
		c.Label = "Control agent"
	case ok:
		c.Label = a.Task
	case c.Control:
		c.Label = "Former control agent"
	case c.CLI:
		c.Label = "Former CLI session"
	case r.task != "":
		c.Label = r.task
	default:
		c.Label = "Former agent"
	}
	c.Known, c.Running = ok, ok && a.Status == store.StatusRunning
	c.Dot = "bg-sky-500"
	if len(cfg.Runners()) > 1 && !c.CLI {
		runner := r.runner
		if ok {
			runner = store.RunnerOrHost(a.Runner)
		}
		if runner != "" {
			l := newRunnerLabel(cfg, runner)
			c.Dot = l.Color.Active
			if !c.Control {
				c.Runner = &l
			}
		}
	}
	if r.helper != "" {
		c.Helper, c.Running = r.helperTask, false
		if c.Known {
			c.HelperURL = transcriptURL(a.IdeaID, a.ID, r.helper)
		}
	}
	return c
}

// newUpdatesView returns the sidebar of an idea's inputs and latest changes.
func newUpdatesView(idea store.Idea, acts []store.Activity, memos []store.Memo, r replies) updatesView {
	byID := make(map[string]store.Memo, len(memos))
	for _, m := range memos {
		byID[m.ID] = m
	}
	rows := inputRows(idea, memos, r, maxUpdates)
	known := map[string]bool{}
	for _, in := range idea.Inputs {
		known[in.ID] = true
	}
	for _, m := range memos {
		for _, in := range m.Inputs {
			known[in.ID] = true
		}
	}
	for _, c := range updateViews(group(acts, false), byID, r.agents, r.cfg, r.unread, r.now, maxUpdates) {
		kind := rowOwn
		if slices.ContainsFunc(c.inputs, func(id string) bool { return known[id] }) {
			kind = rowLinked
		}
		if len(c.Notes) == 1 { // the chip leads to the chapter itself
			c.Memo = c.Notes[0].Memo
			c.Notes[0].Memo.Chapter = ""
		}
		rows = append(rows, updatesRow{Kind: kind, Change: &c, at: c.at})
	}
	slices.SortStableFunc(rows, func(a, b updatesRow) int { return b.at.Compare(a.at) })
	return updatesView{Rows: rows}
}

// newAgentMemos returns the memos an agent has to do with, for its tooltip,
// each once: the agent memos it works with, and others it changed or read;
// the memo it was started for; those it changed, going by acts, the latest
// change first; and those it only read, going by read (the IDs in the order
// it first read them), the latest first.
func newAgentMemos(agent store.AgentRecord, acts []store.Activity, read []string, memos []store.Memo, agents []store.AgentRecord, unread store.Unread, now time.Time) []updateView {
	byID := make(map[string]store.Memo, len(memos))
	for _, m := range memos {
		byID[m.ID] = m
	}
	var own []store.Activity
	for _, a := range acts {
		if a.AgentID == agent.ID {
			own = append(own, a)
		}
	}
	changes := updateViews(group(own, true), byID, agents, runners.Default(), unread, now, 0) // the tooltip shows no chips
	changed := make(map[string]updateView, len(changes))
	for _, c := range changes {
		changed[c.Memo.ID] = c
	}

	listed := map[string]bool{}
	var notes, started, others, onlyRead []updateView
	// add puts a memo where it belongs, unless it is listed already.
	add := func(id string) {
		m, ok := byID[id]
		if !ok || listed[id] {
			return
		}
		listed[id] = true
		row, isChanged := changed[id]
		if !isChanged {
			row = updateView{Memo: refTo(m)}
			if slices.Contains(read, id) {
				row.Label = "read"
			}
		}
		switch {
		case id == agent.MemoID:
			row.Memo.Started = true
			started = append(started, row)
		case m.AgentMemo():
			notes = append(notes, row)
		case isChanged:
			others = append(others, row)
		default:
			onlyRead = append(onlyRead, row)
		}
	}
	for _, id := range agent.AgentMemos {
		add(id)
	}
	add(agent.MemoID)
	for _, c := range changes {
		add(c.Memo.ID)
	}
	for _, id := range slices.Backward(read) {
		add(id)
	}

	return slices.Concat(notes, started, others, onlyRead)
}

// readMemos returns the IDs of the memos an agent opened, or its helper if
// that is not empty, in the order it first did.
func readMemos(reads []store.MemoRead, agentID, helperID string) []string {
	var ids []string
	for _, r := range reads {
		if r.AgentID == agentID && r.Helper == helperID {
			ids = append(ids, r.MemoID)
		}
	}
	return ids
}
