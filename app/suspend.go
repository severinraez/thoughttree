package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// Agents with unfinished work when the app stops are suspended. After the
// restart they wait until the user resumes them or leaves them stopped.

// suspendLocked marks ag suspended and puts the message it was working on
// back in front of its queue, together with those it has read since. The caller
// saves ag.
func suspendLocked(ag *agent) {
	if m := ag.rec.Current; m != nil {
		cut := *m
		cut.CutOff = true
		cut.Inputs = slices.Clone(m.Inputs)
		for _, r := range ag.rec.Read {
			cut.Text += "\n\n" + midTurnHeader + "\n" + r.Text
			cut.Inputs = append(cut.Inputs, r.Inputs...)
		}
		ag.rec.Queue = append([]store.Message{cut}, ag.rec.Queue...)
		ag.rec.Current, ag.rec.Read = nil, nil
	}
	ag.rec.Status = store.StatusSuspended
}

// restoreSuspendedLocked prepares an agent that had unfinished work when the
// previous process ended, also if that process crashed.
func (a *App) restoreSuspendedLocked(ag *agent) {
	crashed := ag.rec.Status == store.StatusRunning
	suspendLocked(ag)
	// Only on this machine: asking a remote runner would start it (a VM, say) while
	// the app starts, and an unreachable one would answer "no". If the
	// session is gone there, resuming it fails and the agent shows that.
	lost := a.onHost(ag.rec) && ag.rec.SessionID != "" && ag.rec.Tokens == 0 && !a.starter.Exists(ag.cfg, ag.rec.SessionID)
	if lost {
		// Stopped before its first turn got anywhere: start over.
		ag.rec.SessionID = ""
		ag.rec.Instructions = ""
	}
	if crashed && len(ag.rec.Queue) == 0 && ag.rec.SessionID != "" {
		// A record from before messages were stored.
		ag.rec.Queue = []store.Message{{CutOff: true}}
	}
	ag.finishRequested = slices.ContainsFunc(ag.rec.Queue, func(m store.Message) bool { return m.FinishWork })
	if crashed || lost {
		a.saveLocked(ag)
	}
}

// adoptLocked gives the idea's control agent the messages a retired one did
// not hand over because the app died.
func (a *App) adoptLocked(ideaID string, msgs []store.Message) error {
	msgs = slices.DeleteFunc(msgs, func(m store.Message) bool { return m.FinishWork })
	ctl := a.control[ideaID]
	if ctl == nil && len(msgs) > 0 {
		var err error
		ctl, err = a.newAgentLocked(store.AgentRecord{
			IdeaID: ideaID, Role: store.RoleControl, Task: "control", Note: a.continueNoteLocked(ideaID),
		})
		if err != nil {
			return err
		}
		a.control[ideaID] = ctl
	}
	if len(msgs) > 0 {
		ctl.rec.Queue = append(msgs, ctl.rec.Queue...)
		ctl.rec.Status = store.StatusSuspended
		a.saveLocked(ctl)
	}
	for _, ag := range a.agents {
		if ag.rec.IdeaID == ideaID && ag.retired && len(ag.rec.Queue) > 0 {
			ag.rec.Queue = nil
			a.saveLocked(ag)
		}
	}
	return nil
}

// suspendedLocked returns the idea's suspended agents, the control agent first
// and then the oldest first. With an agent ID, it returns only that agent, or
// none if it is not suspended.
func (a *App) suspendedLocked(ideaID, agentID string) ([]*agent, error) {
	var ags []*agent
	if agentID != "" {
		ag, err := a.lookupLocked(ideaID, agentID)
		if err != nil {
			return nil, err
		}
		ags = []*agent{ag}
	} else {
		for _, ag := range a.agents {
			if ag.rec.IdeaID == ideaID {
				ags = append(ags, ag)
			}
		}
	}
	ags = slices.DeleteFunc(ags, func(ag *agent) bool { return ag.rec.Status != store.StatusSuspended })
	slices.SortFunc(ags, func(x, y *agent) int {
		if cx, cy := x.rec.Role == store.RoleControl, y.rec.Role == store.RoleControl; cx != cy {
			if cx {
				return -1
			}
			return 1
		}
		return cmp.Or(x.rec.Created.Compare(y.rec.Created), strings.Compare(x.rec.ID, y.rec.ID))
	})
	return ags, nil
}

// ResumeAgents lets a suspended agent of the idea continue, or all of them if
// agentID is "". Those that cannot (see CannotResume) stay suspended. An agent
// that is not suspended is left alone.
func (a *App) ResumeAgents(ideaID, agentID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ags, err := a.suspendedLocked(ideaID, agentID)
	if err != nil {
		return err
	}
	for _, ag := range ags {
		if a.cannotResumeLocked(ag) == "" {
			a.startLocked(ag)
		}
	}
	return nil
}

// CannotResume says why a suspended agent cannot be resumed at the moment. It
// returns "" if it can.
func (a *App) CannotResume(ideaID, agentID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return "It does not exist."
	}
	return a.cannotResumeLocked(ag)
}

func (a *App) cannotResumeLocked(ag *agent) string {
	switch {
	case a.closed:
		return "The app is being stopped."
	case len(ag.rec.Queue) == 0:
		return "What it was working on was not saved."
	case ag.rec.Role == store.RoleControl:
		return ""
	case ag.rec.Tools == nil:
		return "An older version of the app started it and did not save its tools."
	case a.checkLimitLocked() != nil:
		return fmt.Sprintf("%d subagents are running, which is the limit. It can be resumed when one of them is done.", a.opts.MaxSubagents)
	}
	return ""
}

// LeaveStopped ends the suspension of an agent of the idea, or of all of them
// if agentID is "", without letting them continue. Their sessions are kept.
//
// A subagent becomes cancelled, and the control agent is told at once. The
// control agent becomes idle and keeps the messages it has not seen for its
// next turn. If it is suspended or was left stopped itself, being told does not
// start it.
func (a *App) LeaveStopped(ideaID, agentID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ags, err := a.suspendedLocked(ideaID, agentID)
	if err != nil {
		return err
	}
	defer a.finishResetLocked(ideaID)
	var subs []*agent
	var told []string
	for _, ag := range ags {
		had := ag.rec.OpenInputs()
		defer func() { a.settleLocked(ag, had, store.InputStopped) }() // once all are left
		if ag.rec.Role == store.RoleSubagent {
			subs = append(subs, ag)
			// Indented, under its list item.
			changes := strings.ReplaceAll(DescribeChanges(ag.rec.Changes), "\n", "\n  ")
			told = append(told, describeSuspended(ag.rec)+"\n  "+changes)
		}
		leaveLocked(ag)
		if ag.rec.Role == store.RoleControl {
			a.saveLocked(ag)
		}
	}
	if len(subs) == 0 {
		return nil
	}
	// As in endTurnLocked, the control agent first.
	text := leftStoppedPrompt(told)
	if ctl := a.control[ideaID]; ctl != nil && leftStopped(ctl) {
		ctl.rec.Queue = append(ctl.rec.Queue, store.Message{Text: text})
		a.saveLocked(ctl)
	} else if err := a.toControlLocked(ideaID, text); err != nil {
		return err
	}
	for _, ag := range subs {
		a.saveLocked(ag)
	}
	return nil
}

// leaveLocked ends the suspension of ag. What ag will not get as a message any
// more goes into its note, in case it is continued later.
func leaveLocked(ag *agent) {
	rec := &ag.rec
	var dropped []store.Message
	if rec.Role == store.RoleSubagent {
		dropped, rec.Queue = rec.Queue, nil
		rec.Status = store.StatusCancelled
		rec.Changes = nil // the control agent is told of them
	} else {
		if len(rec.Queue) > 0 && rec.Queue[0].CutOff {
			dropped, rec.Queue = rec.Queue[:1:1], rec.Queue[1:]
		}
		rec.Status = store.StatusIdle
	}
	// Asked for again if it is still needed.
	finishWork := func(m store.Message) bool { return m.FinishWork }
	rec.Queue = slices.DeleteFunc(rec.Queue, finishWork)
	ag.finishRequested = false
	if len(dropped) > 0 {
		note := leftNote(slices.DeleteFunc(slices.Clone(dropped), finishWork))
		if rec.Note != "" {
			note = rec.Note + "\n\n" + note
		}
		rec.Note = note
	}
}

// leftStopped reports whether the user left the control agent stopped and it
// has not worked since: otherwise an idle one has neither messages nor a note.
func leftStopped(ctl *agent) bool {
	return ctl.rec.Status == store.StatusIdle && (len(ctl.rec.Queue) > 0 || ctl.rec.Note != "")
}

// describeSuspended describes a suspended subagent to the control agent.
func describeSuspended(rec store.AgentRecord) string {
	s := fmt.Sprintf("- agent %s, task %q", rec.ID, rec.Task)
	if working, waiting := rec.Unfinished(); working && waiting > 0 {
		s += fmt.Sprintf(": was cut off while working, and %d of your messages had not reached it", waiting)
	} else if working {
		s += ": was cut off while working"
	} else if waiting > 0 {
		s += fmt.Sprintf(": had not started on %d of your messages", waiting)
	}
	if rec.Tools == nil {
		s += ". It cannot be continued, as its tools are not known"
	}
	return s
}

// suspendedNoteLocked tells a control agent which subagents are suspended, to
// be put after a message. It is empty if there are none or ctl knows.
func (a *App) suspendedNoteLocked(ctl *agent) string {
	ags, err := a.suspendedLocked(ctl.rec.IdeaID, "")
	if err != nil {
		return ""
	}
	var ids, lines []string
	for _, ag := range ags {
		if ag.rec.Role == store.RoleSubagent {
			ids = append(ids, ag.rec.ID)
			lines = append(lines, describeSuspended(ag.rec))
		}
	}
	told := strings.Join(ids, " ")
	if told == ctl.toldSuspended {
		return ""
	}
	ctl.toldSuspended = told
	if len(lines) == 0 {
		return ""
	}
	return `

[note from the app: suspended agents]
The app was stopped before these agents were done. The user is being asked whether they continue:
` + strings.Join(lines, "\n") + `
That choice is the user's. Do not wait for these agents, message them or start others in their place. If the user resumes one, its result reaches you as usual; if not, you are told.`
}

// notRejected corrects what claude notes in a conversation when it is
// interrupted: that the user rejected the running tool call and wants the agent
// to stop and wait.
const notRejected = " If your last tool call is marked as rejected or interrupted by the user, that was only the app being stopped: the user did not object to it."

// resumePrompt gives an agent the message again that it was working on when
// the app stopped. known reports whether its conversation was kept.
func resumePrompt(text string, known bool) string {
	var b strings.Builder
	b.WriteString("[continue after a restart of the app]\n")
	if known {
		b.WriteString("The app was stopped while you were working, which cut you off. The user now wants you to continue." + notRejected)
	} else {
		b.WriteString("The app was stopped right after you had started on the message below, and that conversation was not saved. The user now wants you to do the work.")
	}
	b.WriteString(" Commands and helpers that were running have ended. Some of the work may be done already, or half done: check what is there before you repeat anything, then finish it.")
	if text != "" {
		b.WriteString(" This is the message you were working on:\n\n" + text)
	}
	return b.String()
}

// leftNote reminds an agent that the user left stopped of what it did not
// finish. It is put before its next message.
func leftNote(msgs []store.Message) string {
	var b strings.Builder
	b.WriteString("[left stopped after a restart of the app]\nThe app was stopped before you were done, and the user chose not to let you continue. Work may be half done. Take it up again only if the message at the end asks for it." + notRejected)
	for _, m := range msgs {
		if m.Text != "" {
			b.WriteString("\n\nNot finished:\n" + m.Text)
		}
	}
	b.WriteString("\n\nThe message for you now:")
	return b.String()
}

// leftStoppedPrompt tells the control agent which subagents the user left
// stopped.
func leftStoppedPrompt(agents []string) string {
	return `[agents left stopped by the user]
The app was stopped before these agents were done. The user was asked whether they should continue and chose to leave these, and only these, stopped:
` + strings.Join(agents, "\n") + `
No result will come from them. Do not continue them or start others in their place unless the user asks for it; send_to_agent can then continue an agent where it was cut off. If nothing else is to do, end your turn.`
}
