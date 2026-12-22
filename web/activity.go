package web

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// maxUpdates is how many rows the updates sidebar shows at most.
const maxUpdates = 100

// updatesView is the sidebar of the latest changes by agents.
type updatesView struct {
	Rows []updateView // the latest first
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
}

// agentChip names the agent that changed a memo.
type agentChip struct {
	ID      string
	Label   string // its task, or "Control agent"
	Control bool
	Running bool
	Known   bool // it has a circle in the session bar, so its transcript can be shown
}

// run is activities by one agent on one memo that are put together.
type run struct {
	memoID, agentID, role string
	created, archived     bool
	updates               int
	last                  time.Time // of the latest activity
	status                string    // of the latest activity that has one
	questions             bool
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
// first. Activities by the same agent on the same memo are put together if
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
		} else if n := len(runs); n > 0 && runs[n-1].memoID == a.MemoID && runs[n-1].agentID == a.AgentID {
			k = n - 1
		}
		if k < 0 {
			runs = append(runs, run{memoID: a.MemoID, agentID: a.AgentID, role: a.Role, last: a.Time})
			k = len(runs) - 1
			index[a.MemoID] = k
		}
		r := &runs[k]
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
// memo that does not exist is left out.
func updateViews(runs []run, memos map[string]store.Memo, agents []store.AgentRecord, unread store.Unread, now time.Time, limit int) []updateView {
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
			Time:   r.last.Local().Format("Mon Jan 2, 2006 15:04:05"),
			Status: r.status, Questions: r.questions,
			Agent: chipOf(r, byID),
		}
		if _, ok := unread[m.ID]; ok && !m.Archived() && !marked[m.ID] {
			v.Unread, marked[m.ID] = true, true
		}
		vs = append(vs, v)
	}
	return vs
}

// chipOf names the agent of a run. Its record may be gone, after a reset of
// the agents.
func chipOf(r run, agents map[string]store.AgentRecord) agentChip {
	c := agentChip{ID: r.agentID, Control: r.role == store.RoleControl}
	a, ok := agents[r.agentID]
	switch {
	case ok && c.Control:
		c.Label = "Control agent"
	case ok:
		c.Label = a.Task
	case c.Control:
		c.Label = "Former control agent"
	default:
		c.Label = "Former agent"
	}
	c.Known, c.Running = ok, ok && a.Status == store.StatusRunning
	return c
}

// newUpdatesView returns the sidebar of an idea's latest changes.
func newUpdatesView(acts []store.Activity, memos []store.Memo, agents []store.AgentRecord, unread store.Unread, now time.Time) updatesView {
	byID := make(map[string]store.Memo, len(memos))
	for _, m := range memos {
		byID[m.ID] = m
	}
	return updatesView{Rows: updateViews(group(acts, false), byID, agents, unread, now, maxUpdates)}
}

// agentMemos are the memos an agent has to do with, for its tooltip. Each is
// in one group only, the first that fits.
type agentMemos struct {
	Groups []memoGroup // without empty ones
}

// memoGroup is memos of an agent under one name.
type memoGroup struct {
	Name string
	Rows []updateView
}

// newAgentMemos returns the memos of an agent, in groups: the agent memos it
// works with, and others it changed or read; the memo it was started for;
// those it changed, going by acts, the latest change first; and those it
// only read, going by read (the IDs in the order it first read them), the
// latest first.
func newAgentMemos(agent store.AgentRecord, acts []store.Activity, read []string, memos []store.Memo, agents []store.AgentRecord, unread store.Unread, now time.Time) agentMemos {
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
	changes := updateViews(group(own, true), byID, agents, unread, now, 0)
	changed := make(map[string]updateView, len(changes))
	for _, c := range changes {
		changed[c.Memo.ID] = c
	}

	listed := map[string]bool{}
	var notes, started, others, onlyRead []updateView
	// add puts a memo into the group it belongs to, unless it is in one.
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
			row.Label = "" // the group's name says it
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

	var v agentMemos
	for _, g := range []memoGroup{{"Agent memos", notes}, {"Started for", started}, {"Changed", others}, {"Read", onlyRead}} {
		if len(g.Rows) > 0 {
			v.Groups = append(v.Groups, g)
		}
	}
	return v
}

// readMemos returns the IDs of the memos the entries show an agent read with
// get_memo, which it had not read before going by seen, and adds them to seen.
func readMemos(entries []store.TranscriptEntry, seen map[string]bool) []string {
	var ids []string
	for _, e := range entries {
		if e.Kind != store.EntryToolUse || strings.TrimPrefix(e.Tool, "mcp__thoughttree__") != "get_memo" {
			continue
		}
		var in struct {
			MemoID string `json:"memo_id"`
		}
		if json.Unmarshal(e.Input, &in) != nil || in.MemoID == "" || seen[in.MemoID] {
			continue
		}
		seen[in.MemoID] = true
		ids = append(ids, in.MemoID)
	}
	return ids
}
