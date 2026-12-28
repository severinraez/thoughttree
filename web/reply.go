package web

import (
	"html/template"
	"slices"
	"time"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// Replies: what became of a user's input. The agents name the inputs a change
// to a memo is for and say what changed (store.Activity); the app records when
// the work on an input ended (store.InputProgress). The reply is shown in the
// input's box, in its memo and in the updates sidebar.

// replyView is the reply to an input.
type replyView struct {
	Lines   []replyLine
	None    bool        // the agents finished without changing a memo
	Stopped bool        // the agent was cancelled or failed
	Working []agentChip // the agents that have the input now
	Agents  []agentChip // those that worked on it, and those that do now

	// When says how the work ended and when, for example "answered 5 min
	// ago", and Time is that in full; both empty while it goes on.
	Done, When, Time string
}

// Any reports whether there is anything to show.
func (r replyView) Any() bool {
	return len(r.Lines) > 0 || r.None || r.Stopped || len(r.Working) > 0
}

// replyLine is a change to a memo: what the agent says about it, empty for a
// minor one, and where it is.
type replyLine struct {
	Note   string
	Memo   memoRef // with the chapter, if it is still there
	Here   bool    // the line is shown in the memo itself, or below its chip
	Jump   bool    // it is not in the memo's card, so a click has to go there first
	Unread bool    // the user has not seen the memo since; set in the sidebar only
}

// replies makes the replies to an idea's inputs.
type replies struct {
	acts   map[string][]store.Activity // by input, the oldest first
	ends   map[string]store.InputProgress
	of     map[string]string    // the input whose new memo an input that is worked on will share
	sent   map[string]bool      // the inputs whose progress is recorded
	latest map[string]time.Time // when a memo last changed
	refs   textRefs
	memos  []store.Memo
	agents []store.AgentRecord
	byID   map[string]store.AgentRecord
	cfg    *runners.Config // names the agents' runners
	unread store.Unread
	now    time.Time
}

func newReplies(acts []store.Activity, progress []store.InputProgress, memos []store.Memo, agents []store.AgentRecord, cfg *runners.Config, unread store.Unread, files fileInfo, now time.Time) replies {
	r := replies{
		acts: map[string][]store.Activity{}, ends: map[string]store.InputProgress{}, sent: map[string]bool{}, of: map[string]string{}, latest: map[string]time.Time{},
		refs: textRefs{refsOf(memos), files, cfg.FileLinkTransform}, memos: memos, agents: agents, byID: map[string]store.AgentRecord{}, cfg: cfg, unread: unread, now: now,
	}
	for _, a := range agents {
		r.byID[a.ID] = a
		for _, m := range a.OpenMessages() {
			for _, id := range m.Inputs {
				if m.ResultOf != "" && m.ResultOf != id {
					r.of[id] = m.ResultOf
				}
			}
		}
	}
	for _, a := range acts {
		if _, ok := r.refs.memos[a.MemoID]; !ok {
			continue
		}
		r.latest[a.MemoID] = a.Time
		for _, id := range a.Inputs {
			r.acts[id] = append(r.acts[id], a)
		}
	}
	for _, p := range progress {
		r.sent[p.InputID] = true
		if p.Kind != store.InputSent {
			r.ends[p.InputID] = p
		}
	}
	return r
}

// to returns the reply to an input, as shown in the memo here ("" for the
// sidebar), and when something last happened for it, zero if nothing did.
func (r replies) to(inputID, here string) (v replyView, last time.Time) {
	acts := r.acts[inputID]
	for _, n := range notesOf(acts) {
		l := replyLine{Note: n.note, Memo: r.refs.memos[n.memoID], Here: n.memoID == here}
		if _, ok := l.Memo.chapters.name(n.chapter); ok {
			l.Memo.Chapter = n.chapter
		}
		v.Lines = append(v.Lines, l)
	}
	if here == "" {
		r.markUnread(acts, v.Lines)
	}

	add := func(by run, running bool) {
		if slices.ContainsFunc(v.Agents, func(c agentChip) bool { return c.ID == by.agentID }) {
			return
		}
		c := chipOf(by, r.byID, r.cfg)
		c.Running = running
		v.Agents = append(v.Agents, c)
		if running {
			v.Working = append(v.Working, c)
		}
	}
	working := r.working(inputID)
	pending := slices.ContainsFunc(r.agents, func(a store.AgentRecord) bool { return a.Has(inputID) }) && !r.background(inputID) // also with a suspended agent
	for _, a := range working {
		add(run{agentID: a.ID, role: a.Role}, true)
	}
	for _, a := range acts {
		add(run{agentID: a.AgentID, role: a.Role, task: a.Task, runner: a.Runner}, false)
		last = a.Time
	}
	end, ended := r.ends[inputID]
	if ended && len(acts) == 0 {
		add(run{agentID: end.AgentID, role: end.Role, task: end.Task, runner: end.Runner}, false)
	}
	if ended && end.Time.After(last) {
		last = end.Time
	}
	if pending || last.IsZero() {
		return v, last
	}
	switch {
	case end.Kind == store.InputStopped:
		v.Stopped, v.Done = true, "stopped"
	case len(v.Lines) == 0:
		v.None, v.Done = true, "finished"
	default:
		v.Done = "answered"
	}
	v.When, v.Time = ago(r.now, last), fullTime(last)
	return v, last
}

// shared returns the first of the inputs that will share a new memo with the
// given one, or the input itself.
func (r replies) shared(inputID string) string {
	for range len(r.of) { // at most, should they go in a circle
		next, ok := r.of[inputID]
		if !ok {
			break
		}
		inputID = next
	}
	return inputID
}

// createdFor returns the memo that was created for an input, "" if none was.
func (r replies) createdFor(inputID string) string {
	memo := ""
	for _, a := range r.acts[inputID] {
		if a.Kind == store.ActivityCreated {
			memo = a.MemoID
		}
	}
	return memo
}

// background reports whether an agent that has the input now got it only as
// background to another one, such as an earlier decision: the work on it had
// ended before, or it is from before that was recorded. One that the control
// agent was done with without any change to a memo doesn't count: it may pass
// it on late, for example once fewer agents are running.
func (r replies) background(inputID string) bool {
	if !r.sent[inputID] {
		return true
	}
	end := r.ends[inputID]
	return end.Kind == store.InputFinished && (end.Role != store.RoleControl || len(r.acts[inputID]) > 0)
}

// working returns the agents that have the input and are at work. Once the
// control agent has passed it on, it is no longer named.
func (r replies) working(inputID string) []store.AgentRecord {
	if r.background(inputID) {
		return nil
	}
	var subs, control []store.AgentRecord
	for _, a := range r.agents {
		switch {
		case a.Status != store.StatusRunning || !a.Has(inputID):
		case a.Role == store.RoleControl:
			control = append(control, a)
		default:
			subs = append(subs, a)
		}
	}
	if len(subs) > 0 {
		return subs
	}
	return control
}

// markUnread marks the last line of each memo that the user has not seen, if
// its latest change is among acts.
func (r replies) markUnread(acts []store.Activity, lines []replyLine) {
	marked := map[string]bool{}
	for i := len(lines) - 1; i >= 0; i-- {
		m := lines[i].Memo
		if _, ok := r.unread[m.ID]; !ok || m.Archived || marked[m.ID] {
			continue
		}
		marked[m.ID] = true
		lines[i].Unread = slices.ContainsFunc(acts, func(a store.Activity) bool { return a.MemoID == m.ID && a.Time.Equal(r.latest[m.ID]) })
	}
}

// memoNote is a note on a memo, or on the chapter with the slug.
type memoNote struct {
	memoID, chapter, note string
	turn                  time.Time
	agentID               string // and its helper, if one made the change
}

// notesOf returns what the agents said about the changes in acts, which are
// the oldest first. A later note on the same chapter in the same turn replaces
// the earlier one. A memo with only minor changes has one empty note, so that
// no change goes unseen.
func notesOf(acts []store.Activity) []memoNote {
	var out []memoNote
	put := func(n memoNote) {
		i := slices.IndexFunc(out, func(o memoNote) bool {
			return o.memoID == n.memoID && (o.note == "" || n.note == "" || o.chapter == n.chapter && o.agentID == n.agentID && o.turn.Equal(n.turn))
		})
		switch {
		case i < 0:
			out = append(out, n)
		case n.note != "":
			out[i] = n
		}
	}
	for _, a := range acts {
		notes := a.Notes
		if a.Kind == store.ActivityArchived {
			notes = []store.ChangeNote{{Note: "Archived"}}
		}
		if len(notes) == 0 {
			notes = []store.ChangeNote{{}}
		}
		for _, n := range notes {
			put(memoNote{memoID: a.MemoID, chapter: n.Chapter, note: n.Note, turn: a.Turn, agentID: a.AgentID + "/" + a.Helper})
		}
	}
	return out
}

// setReplies adds the replies to the inputs of the memos.
func (p *ideaPage) setReplies(r replies) {
	for i := range p.Memos {
		m := &p.Memos[i]
		for j := range m.Inputs {
			m.Inputs[j].Reply, _ = r.to(m.Inputs[j].ID, m.ID)
		}
	}
}

// setWorking marks the memos that an agent is at work on: those with an input
// that a running agent has and is not done with, and those that the control agent
// said the result goes into. An agent that has no such memo, but for example one on the idea, is at work on the memo it was
// started for, if there is one.
func (p *ideaPage) setWorking(r replies) {
	on := map[string]string{} // the memo by input
	for _, m := range r.memos {
		for _, in := range m.Inputs {
			on[in.ID] = m.ID
		}
	}
	working := map[string]bool{}
	for _, a := range r.agents {
		if a.Status != store.StatusRunning {
			continue
		}
		found := false
		for _, id := range a.OpenInputs() {
			if memo := on[id]; memo != "" && !r.background(id) {
				working[memo], found = true, true
			}
		}
		for _, msg := range a.OpenMessages() {
			memo := msg.ResultMemo
			if msg.ResultOf != "" {
				memo = r.createdFor(r.shared(msg.ResultOf))
			}
			if memo != "" {
				working[memo], found = true, true
			}
		}
		if !found && a.MemoID != "" {
			working[a.MemoID] = true
		}
	}
	for i := range p.Memos {
		m := &p.Memos[i]
		m.Working = working[m.ID] && m.Kind == ""
	}
}

// A memo with more than maxInputs inputs, those that started it included, shows
// only the latestInputs last ones at first. The gap between the two is there so
// that never just one is hidden.
const (
	maxInputs    = 4
	latestInputs = 3
)

// hideEarlier marks the earlier inputs of memos that have many, except those
// that an agent is working on. The ones that started the memo come first. It
// needs the starters and the replies.
func (p *ideaPage) hideEarlier() {
	for i := range p.Memos {
		m := &p.Memos[i]
		var all []*inputView
		for j := range m.Starters {
			all = append(all, &m.Starters[j].inputView)
		}
		for j := range m.Inputs {
			all = append(all, &m.Inputs[j])
		}
		if len(all) <= maxInputs {
			continue
		}
		for _, in := range all[:len(all)-latestInputs] {
			if len(in.Reply.Working) == 0 {
				in.Earlier = true
				m.Earlier++
			}
		}
	}
}

// setStarters adds to the memos the inputs they were created for, which the
// agent named when it created them. Memos from before that was recorded have
// none.
func (p *ideaPage) setStarters(idea store.Idea, memos []store.Memo, acts []store.Activity, r replies) {
	type placed struct {
		in store.Input
		on string // the memo's ID, empty for the idea
	}
	inputs := map[string]placed{}
	for _, in := range idea.Inputs {
		inputs[in.ID] = placed{in, ""}
	}
	for _, m := range memos {
		for _, in := range m.Inputs {
			inputs[in.ID] = placed{in, m.ID}
		}
	}
	created := map[string][]string{} // the inputs by the memo created for them
	for _, a := range acts {
		if a.Kind == store.ActivityCreated {
			created[a.MemoID] = a.Inputs
		}
	}
	for i := range p.Memos {
		m := &p.Memos[i]
		for _, id := range created[m.ID] {
			in, ok := inputs[id]
			if !ok {
				continue
			}
			s := starterView{inputView: inputViews([]store.Input{in.in}, r.now, r.refs)[0]}
			if in.on != "" {
				ref := r.refs.memos[in.on]
				s.On = &ref
			}
			m.Starters = append(m.Starters, s)
		}
	}
}

// inputRow is an input in the updates sidebar.
type inputRow struct {
	On         *memoRef // nil for the idea
	Target     string
	Text       template.HTML
	When, Time string
	Reply      replyView
}

// inputRows returns the idea's inputs on it and on its memos as rows of the
// sidebar, those for which something happened last first, at most limit.
func inputRows(idea store.Idea, memos []store.Memo, r replies, limit int) []updatesRow {
	type placed struct {
		in    store.Input
		on    string
		reply replyView
		at    time.Time
	}
	var all []placed
	add := func(ins []store.Input, on string) {
		for _, in := range ins {
			v, at := r.to(in.ID, "")
			if in.Time.After(at) {
				at = in.Time
			}
			all = append(all, placed{in, on, v, at})
		}
	}
	add(idea.Inputs, "")
	for _, m := range memos {
		add(m.Inputs, m.ID)
	}
	slices.SortStableFunc(all, func(a, b placed) int { return b.at.Compare(a.at) })
	var rows []updatesRow
	for _, p := range all[:min(limit, len(all))] {
		row := inputRow{Target: p.in.Target, Text: renderMarkdownRefs(p.in.Text, r.refs), When: ago(r.now, p.in.Time), Time: fullTime(p.in.Time), Reply: p.reply}
		if p.on != "" {
			ref := r.refs.memos[p.on]
			row.On = &ref
		}
		rows = append(rows, updatesRow{Kind: rowInput, Input: &row, at: p.at})
	}
	return rows
}

// fullTime formats a time for a tooltip.
func fullTime(t time.Time) string { return t.Local().Format("Mon Jan 2, 2006 15:04:05") }
