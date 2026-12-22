package app

import (
	"slices"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// A subagent that is working gets the control agent's messages during its
// turn. A message stays in the agent's queue until claude has read it, so that
// one it did not get to read is given to it in its next turn; then it is kept
// in the record's Read until the turn ends.

// midTurnHeader heads a message that an agent gets during its turn. The
// subagents' system prompt announces it.
const midTurnHeader = "[message from the control agent]"

// stoppedNote follows the header if the agent's work was stopped for the
// message. claude's own note about it says that the user rejected the tool
// call and wants the agent to wait.
const stoppedNote = `The user wanted your work interrupted for this message. Commands and helpers that were running, also in the background, were stopped and may have left things half done: check before you rely on them. Ignore the note that a tool use was rejected and that you should wait: go on as this message says.`

// setInput gives ag's running turn its input, when claude is about to start.
func (a *App) setInput(ag *agent, in agents.Input) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag.input, ag.sent = in, make(map[string]bool)
	for i := range ag.rec.Queue {
		ag.rec.Queue[i].Stop = false // nothing runs yet, and the turn's own message must get through
	}
	a.deliverLocked(ag)
}

// deliverLocked passes ag's queued messages into its running turn, up to the
// first one that needs a turn of its own. It does nothing if no turn is
// running that takes messages.
func (a *App) deliverLocked(ag *agent) {
	if ag.input == nil || ag.rec.Current == nil || ag.rec.Current.Handover || ag.cancelled {
		return
	}
	passed := false
	for i := range ag.rec.Queue {
		m := &ag.rec.Queue[i]
		if ownTurn(*m) {
			break
		}
		if ag.sent[m.ID] {
			continue
		}
		if m.ID == "" {
			m.ID = agents.NewMessageID()
		}
		text := midTurnHeader + "\n" + m.Text
		if m.Stop {
			ag.input.Stop()
			text = midTurnHeader + "\n" + stoppedNote + "\n\n" + m.Text
		}
		if !ag.input.Send(m.ID, text) {
			break // the turn is ending
		}
		ag.sent[m.ID] = true
		passed = true
	}
	if passed {
		a.saveLocked(ag)
	}
}

// Delivery says what became of a message sent to a subagent.
type Delivery int

const (
	// DeliveryStarts: the agent was not working and starts on the message.
	DeliveryStarts Delivery = iota
	// DeliveryPassed: the message was passed into the agent's running turn.
	// The agent has not read it yet; until then it counts as unread.
	DeliveryPassed
	// DeliverySoon: the agent's turn is only starting, and the message will be
	// passed into it.
	DeliverySoon
	// DeliveryAfterHandover: the agent gets the message after its handover.
	DeliveryAfterHandover
	// DeliveryNextTurn: the running turn takes no more messages, so the agent
	// gets the message in its next one. If the message asked to stop what the
	// agent is running, nothing was stopped.
	DeliveryNextTurn
)

// deliveryLocked returns what became of the message queued for ag last.
// worked is whether ag was working before it was queued.
func (ag *agent) deliveryLocked(worked bool) Delivery {
	m := ag.rec.Queue[len(ag.rec.Queue)-1]
	switch {
	case ag.input != nil && ag.sent[m.ID]:
		return DeliveryPassed
	case ag.handingOver():
		return DeliveryAfterHandover
	case !worked:
		return DeliveryStarts
	case ag.input == nil && !ag.cancelled:
		return DeliverySoon
	default:
		return DeliveryNextTurn
	}
}

// ownTurn reports whether a queued message needs a turn of its own.
func ownTurn(m store.Message) bool { return m.Handover || m.FinishWork || m.CutOff }

// handingOver reports whether ag is writing its handover, or will before it
// gets a message that is queued now.
func (ag *agent) handingOver() bool {
	return ag.rec.Current != nil && ag.rec.Current.Handover || slices.ContainsFunc(ag.rec.Queue, ownTurn)
}

// messageRead notes that ag has read the message with the given ID during its
// turn.
func (a *App) messageRead(ag *agent, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(ag.rec.Queue, func(m store.Message) bool { return m.ID == id })
	if i < 0 || ag.rec.Current == nil {
		return // cancelled meanwhile
	}
	m := ag.rec.Queue[i]
	ag.rec.Queue = slices.Delete(slices.Clone(ag.rec.Queue), i, i+1)
	ag.rec.Read = append(ag.rec.Read, m)
	gaveInputs(ag, m)
	a.transcripts.add(source{ag.rec.IdeaID, ag.rec.ID, ""}, store.TranscriptEntry{Kind: store.EntryPrompt, Text: midTurnHeader + "\n" + m.Text})
	a.saveLocked(ag)
}
