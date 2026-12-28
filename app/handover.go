package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// Handovers: an agent writes the state it needs to continue its work into a
// handover memo, an agent memo of kind store.KindHandover. A subagent then
// continues in a fresh session under the same ID; a control agent hands over
// to a new control agent. Several agents may share one handover memo, with a
// shared part and a "## State: <agent>" section each.

// controlState is the name of the control agents' State section.
const controlState = "control agent"

// handoverTemplate is the content of a new handover memo, with a State section
// for who.
func handoverTemplate(who string) string {
	return `## Goal

## Decisions and why

## Dead ends

## Open questions

## Key files and commits

` + stateHeading(who) + "\n"
}

func stateHeading(who string) string { return "## State: " + who }

// stateName is the name of ag's State section.
func stateName(ag *agent) string {
	if ag.rec.Role == store.RoleControl {
		return controlState
	}
	return ag.rec.ID
}

// sectionBounds returns where the section under the line heading starts (at
// the heading) and ends (before the next heading of level 2 or higher, or at
// the end). ok is false if there is no such heading.
func sectionBounds(content, heading string) (start, end int, ok bool) {
	lines := strings.SplitAfter(content, "\n")
	pos := 0
	start = -1
	for _, line := range lines {
		t := strings.TrimRight(line, "\r\n")
		switch {
		case start < 0 && strings.TrimSpace(t) == heading:
			start = pos
		case start >= 0 && (strings.HasPrefix(t, "## ") || strings.HasPrefix(t, "# ")):
			return start, pos, true
		}
		pos += len(line)
	}
	if start < 0 {
		return 0, 0, false
	}
	return start, len(content), true
}

// setSection returns content with the section under heading replaced by
// text, or with the section appended if there is none.
func setSection(content, heading, text string) string {
	section := heading + "\n\n" + strings.TrimSpace(text) + "\n"
	start, end, ok := sectionBounds(content, heading)
	if !ok {
		if strings.TrimSpace(content) == "" {
			return section
		}
		return strings.TrimRight(content, "\n") + "\n\n" + section
	}
	rest := content[end:]
	if rest != "" {
		section += "\n"
	}
	return content[:start] + section + rest
}

// addSection returns content with an empty section under heading appended,
// unless it has one.
func addSection(content, heading string) string {
	if _, _, ok := sectionBounds(content, heading); ok {
		return content
	}
	return strings.TrimRight(content, "\n") + "\n\n" + heading + "\n"
}

// changeMemo changes a memo for the app, as it is now. It does not mark the
// memo unread nor report it: it is for agent memos.
func (a *App) changeMemo(ideaID, memoID string, change func(*store.Memo)) (store.Memo, error) {
	for try := 1; ; try++ {
		m, err := a.st.Memo(ideaID, memoID)
		if err != nil {
			return store.Memo{}, err
		}
		change(&m)
		m, err = a.st.UpdateMemo(ideaID, m)
		if errors.Is(err, store.ErrConflict) && try < writeMemoTries {
			continue
		}
		if err == nil {
			a.events.publish(ideaID)
		}
		return m, err
	}
}

// liveAgentMemo returns the memo with the given ID if it is an agent memo of
// the kind (any kind if kind is "") that is not archived.
func (a *App) liveAgentMemo(ideaID, memoID, kind string) (store.Memo, bool) {
	if memoID == "" {
		return store.Memo{}, false
	}
	m, err := a.st.Memo(ideaID, memoID)
	if err != nil || m.Archived() || !m.AgentMemo() || kind != "" && m.Kind != kind {
		return store.Memo{}, false
	}
	return m, true
}

// handoverMemoLocked returns ag's handover memo, creating it if ag has none or
// it was archived. A subagent's is titled after its task memo and linked to
// it; the control agents share one per idea, referenced by the idea.
func (a *App) handoverMemoLocked(ag *agent) (store.Memo, error) {
	rec := &ag.rec
	if rec.Role == store.RoleControl {
		idea, err := a.st.Idea(rec.IdeaID)
		if err != nil {
			return store.Memo{}, err
		}
		if m, ok := a.liveAgentMemo(rec.IdeaID, idea.ControlHandover, store.KindHandover); ok {
			if !slices.Contains(rec.AgentMemos, m.ID) {
				rec.AgentMemos = append([]string{m.ID}, rec.AgentMemos...)
			}
			return m, nil
		}
		m, err := a.createMemo(rec.IdeaID, store.Memo{Title: "control agent", Kind: store.KindHandover, Content: handoverTemplate(controlState)}, nil, nil)
		if err != nil {
			return store.Memo{}, err
		}
		if err := a.st.SetControlHandover(rec.IdeaID, m.ID); err != nil {
			return store.Memo{}, err
		}
		rec.AgentMemos = append([]string{m.ID}, rec.AgentMemos...)
		return m, nil
	}
	if len(rec.AgentMemos) > 0 {
		if m, ok := a.liveAgentMemo(rec.IdeaID, rec.AgentMemos[0], store.KindHandover); ok {
			return m, nil
		}
	}
	title := rec.Task
	var links []string
	if task, err := a.st.Memo(rec.IdeaID, rec.MemoID); err == nil && !task.Archived() {
		title = task.Title
		links = []string{task.ID}
	}
	m, err := a.createMemo(rec.IdeaID, store.Memo{Title: title, Kind: store.KindHandover, Content: handoverTemplate(rec.ID), Runner: rec.Runner}, links, nil)
	if err != nil {
		return store.Memo{}, err
	}
	// An archived handover memo at the front is replaced.
	if len(rec.AgentMemos) > 0 {
		if old, err := a.st.Memo(rec.IdeaID, rec.AgentMemos[0]); err == nil && old.Kind == store.KindHandover {
			rec.AgentMemos = rec.AgentMemos[1:]
		}
	}
	rec.AgentMemos = append([]string{m.ID}, rec.AgentMemos...)
	return m, nil
}

// handoverPromptLocked prepares ag's handover turn for msg: it makes sure ag
// has a handover memo, with a State section for it, notes the memo's version,
// and returns the prompt.
func (a *App) handoverPromptLocked(ag *agent, msg store.Message) (string, error) {
	m, err := a.handoverMemoLocked(ag)
	if err != nil {
		return "", err
	}
	who := stateName(ag)
	if _, _, ok := sectionBounds(m.Content, stateHeading(who)); !ok {
		if m, err = a.changeMemo(ag.rec.IdeaID, m.ID, func(m *store.Memo) { m.Content = addSection(m.Content, stateHeading(who)) }); err != nil {
			return "", err
		}
	}
	a.saveLocked(ag)
	ag.handoverMemo, ag.handoverVersion = m.ID, m.Version
	if ag.rec.Role == store.RoleControl {
		return controlHandoverPrompt(m, msg.Text, msg.HandoverFor), nil
	}
	return subagentHandoverPrompt(m, who, msg.HandoverFor), nil
}

// fallbackStateLocked writes text into ag's State section of its handover
// memo if the memo did not change during the handover turn, as when the agent
// put its handover into its answer instead.
func (a *App) fallbackStateLocked(ag *agent, text string) {
	id, version := ag.handoverMemo, ag.handoverVersion
	ag.handoverMemo, ag.handoverVersion = "", 0
	if id == "" || strings.TrimSpace(text) == "" {
		return
	}
	m, ok := a.liveAgentMemo(ag.rec.IdeaID, id, "")
	if !ok || m.Version != version {
		return
	}
	who := stateName(ag)
	if _, err := a.changeMemo(ag.rec.IdeaID, id, func(m *store.Memo) { m.Content = setSection(m.Content, stateHeading(who), text) }); err != nil {
		log.Printf("app: write the handover of agent %s into memo %s: %v", ag.rec.ID, id, err)
	}
}

// restartLocked ends a subagent's session after its handover: its next
// message starts a fresh session under the same ID, with its task, tools and
// task memo, which begins with its handover memo. The transcript marks where
// the new session begins.
func (a *App) restartLocked(ag *agent) {
	ag.sess = nil
	ag.rec.SessionID = ""
	ag.rec.Instructions = ""
	ag.rec.Context = 0
	ag.rec.Handovers++
	a.transcripts.add(source{ag.rec.IdeaID, ag.rec.ID, ""}, store.TranscriptEntry{
		Kind: store.EntrySession,
		Text: fmt.Sprintf("Session %d, after a handover", ag.rec.Handovers+1),
	})
}

// sessionStartLocked returns what a fresh session of ag begins with, before
// its message: after a handover its task, then its handover memo and a list of
// its other agent memos. It is empty if ag's session is not fresh, or ag
// works with no agent memos and never handed over.
func (a *App) sessionStartLocked(ag *agent) string {
	rec := &ag.rec
	if ag.sess != nil || rec.SessionID != "" || rec.Role != store.RoleSubagent {
		return ""
	}
	if len(rec.AgentMemos) == 0 && rec.Handovers == 0 {
		return ""
	}
	var b strings.Builder
	if rec.Handovers > 0 {
		fmt.Fprintf(&b, "[new session after a handover]\nYou are agent %s. You continue your work in a fresh session: nothing of your earlier sessions is kept but your handover memo below and the idea itself. Your instructions and tools are current; where your handover memo says otherwise, they count.", rec.ID)
		if t := strings.TrimSpace(rec.FirstPrompt); t != "" {
			fmt.Fprintf(&b, "\n\nYour original task:\n\n%s", t)
		}
	} else {
		fmt.Fprintf(&b, "[agent memos]\nYou are agent %s.", rec.ID)
	}
	var notes []store.Memo
	for i, id := range rec.AgentMemos {
		m, ok := a.liveAgentMemo(rec.IdeaID, id, "")
		if !ok {
			continue
		}
		if i == 0 && m.Kind == store.KindHandover {
			fmt.Fprintf(&b, "\n\nYour handover memo, agent memo %s %q (version %d), which you share with the agents that list it; your section is %q:\n\n%s",
				m.ID, m.DisplayTitle(), m.Version, stateHeading(rec.ID), strings.TrimSpace(m.Content))
			continue
		}
		notes = append(notes, m)
	}
	if len(notes) > 0 {
		b.WriteString("\n\nYour notes memos; read them with get_memo when you need them:")
		for _, m := range notes {
			fmt.Fprintf(&b, "\n- %s %q", m.ID, m.DisplayTitle())
		}
	}
	b.WriteString("\n\nYour next message follows.")
	return b.String()
}

// addAgentMemo adds an agent memo to the agent memos of c, if c is a subagent.
func (a *App) addAgentMemo(c Caller, memoID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	if err != nil {
		return
	}
	if !slices.Contains(ag.rec.AgentMemos, memoID) {
		ag.rec.AgentMemos = append(ag.rec.AgentMemos, memoID)
		a.saveLocked(ag)
	}
}

// AgentMemoUsers returns, by agent memo ID, the agents whose records list it,
// oldest first.
func (a *App) AgentMemoUsers(ideaID string) (map[string][]string, error) {
	recs, err := a.st.Agents(ideaID)
	if err != nil {
		return nil, err
	}
	users := map[string][]string{}
	for _, r := range recs {
		for _, id := range r.AgentMemos {
			if !slices.Contains(users[id], r.ID) {
				users[id] = append(users[id], r.ID)
			}
		}
	}
	return users, nil
}

// HandOver asks an agent for a handover, for the user. An idle agent hands
// over at once; a running one after its current turn. A subagent's new
// session starts with its next message; a control agent's successor starts
// with the next message to the idea.
func (a *App) HandOver(ideaID, agentID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return err
	}
	if err := a.checkHandoverLocked(ag); err != nil {
		return err
	}
	if ag.rec.Role == store.RoleControl {
		if ag.finishRequested {
			return nil // it is handing over already
		}
		ag.finishRequested = true
		a.enqueueLocked(ag, store.Message{Handover: true, FinishWork: true, Text: "The user asked for it."})
		return nil
	}
	if !ag.active {
		if err := a.checkLimitLocked(); err != nil {
			return err
		}
	}
	a.enqueueLocked(ag, store.Message{Handover: true})
	return nil
}

// checkHandoverLocked refuses a handover of an agent that cannot do one.
func (a *App) checkHandoverLocked(ag *agent) error {
	switch {
	case a.closed:
		return errClosed
	case a.resetting[ag.rec.IdeaID]:
		return ErrResetting
	case ag.retired:
		return fmt.Errorf("agent %s has handed over already", ag.rec.ID)
	case ag.rec.Status == store.StatusSuspended:
		return errSuspended(ag.rec.ID)
	case ag.rec.Role == store.RoleSubagent && ag.rec.Tools == nil:
		return fmt.Errorf("agent %s cannot be continued: it was started by an older version of the app", ag.rec.ID)
	case ag.rec.Role == store.RoleSubagent && ag.rec.SessionID == "" && ag.sess == nil:
		return fmt.Errorf("agent %s has no session to hand over", ag.rec.ID)
	}
	return nil
}

// controlHandoverTextLocked returns what a new control agent gets from its
// predecessor: the control agents' handover memo, or summary if there is none.
func (a *App) controlHandoverTextLocked(ideaID, summary string) (memoID, text string) {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return "", summary
	}
	m, ok := a.liveAgentMemo(ideaID, idea.ControlHandover, store.KindHandover)
	if !ok {
		return "", summary
	}
	return m.ID, m.Content
}

// subagentHandoverPrompt asks a subagent to write its handover into m, for
// request if it is not empty.
func subagentHandoverPrompt(m store.Memo, who, request string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `[handover]
Write your handover into agent memo %s %q (version %d) now: you will continue your work in a fresh session, which starts with your task, this memo, a list of your notes memos and the next message. Nothing else of this session is kept.
- Edit, don't rewrite: read the memo with get_memo, then change only what changed, with edit_memo. It is an agent memo: give status and summary as empty strings, input_ids as an empty list, and no questions.
- The shared part is for every agent working with this memo: Goal, Decisions and why, Dead ends, Open questions (as memo IDs), Key files and commits. Your own section is %q: branch or worktree, what is done, what is half done, next steps. Leave the State sections of other agents alone.
- Refer to memos, files and commits by ID or path instead of copying them.
- Do not start new work. When the memo is up to date, end your turn with a one-line remark.`, m.ID, m.DisplayTitle(), m.Version, stateHeading(who))
	if r := strings.TrimSpace(request); r != "" {
		fmt.Fprintf(&b, "\n\nThe handover is for this request, which your new session gets right after it. Write down what it needs:\n\n%s", quote(r))
	}
	return b.String()
}

// controlHandoverPrompt asks a control agent to write its handover into m,
// for the reason given, and for request if it is not empty.
func controlHandoverPrompt(m store.Memo, reason, request string) string {
	var b strings.Builder
	b.WriteString("[hand over]\nA new control agent will take over from you")
	if r := strings.TrimSpace(reason); r != "" {
		b.WriteString(": " + r)
	} else {
		b.WriteString(".")
	}
	fmt.Fprintf(&b, ` Do not start new work. Write the handover into agent memo %s %q (version %d), which your successor starts with:
- Edit, don't rewrite: read the memo with get_memo, then change only what changed, with edit_memo. It is an agent memo: give input_ids as an empty list.
- The shared part: open questions waiting for the user and which agent asked them, agents still working and what they do, decisions and why, and what comes next. Your own section is %q. Refer to memos by ID; do not repeat the idea's contents.
- Then call finish_work with a one-line summary, and end your turn.`, m.ID, m.DisplayTitle(), m.Version, stateHeading(controlState))
	if r := strings.TrimSpace(request); r != "" {
		fmt.Fprintf(&b, "\n\nThe handover is for this message from the user, which your successor gets right after it. Write down what it needs:\n\n%s", quote(r))
	}
	return b.String()
}

// quote returns text as a Markdown block quote.
func quote(text string) string {
	return "> " + strings.ReplaceAll(text, "\n", "\n> ")
}

// continueNoteLocked returns the note a new control agent of the idea starts
// with if it takes over from a predecessor, and "" if it does not.
func (a *App) continueNoteLocked(ideaID string) string {
	summary, ok := a.summaries[ideaID]
	if !ok {
		return ""
	}
	return continuePrompt(a.controlHandoverTextLocked(ideaID, summary))
}
