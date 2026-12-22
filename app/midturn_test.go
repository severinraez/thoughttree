package app

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// fakeInput records what the app passes into a turn.
type fakeInput struct {
	mu     sync.Mutex
	ids    []string
	calls  []string // the texts sent, and "stop"
	closed bool
}

func (f *fakeInput) Send(id, text string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.ids = append(f.ids, id)
	f.calls = append(f.calls, text)
	return true
}

func (f *fakeInput) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "stop")
}

func (f *fakeInput) StopHelper(id, note string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.calls = append(f.calls, "stop helper "+id, note)
	return true
}

func (f *fakeInput) want(t *testing.T, calls ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if got, want := strings.Join(f.calls, "\n--\n"), strings.Join(calls, "\n--\n"); got != want {
		t.Errorf("passed into the turn:\n%s\nwant:\n%s", got, want)
	}
}

// open gives the turn an open input, as claude's start does.
func (tr turn) open() *fakeInput {
	in := &fakeInput{}
	tr.cfg.OnInput(in)
	return in
}

// read tells the app that claude has read message i of in.
func (tr turn) read(in *fakeInput, i int) {
	in.mu.Lock()
	id := in.ids[i]
	in.mu.Unlock()
	tr.cfg.OnEvent(agents.Event{Kind: agents.EventRead, Message: id})
}

func texts(msgs []store.Message) string {
	var s []string
	for _, m := range msgs {
		s = append(s, m.Text)
	}
	return strings.Join(s, "|")
}

func send(t *testing.T, w work, text string) {
	t.Helper()
	if err := w.a.SendToAgent(w.ctl.caller(t, w.a), w.sub, nil, text, false); err != nil {
		t.Fatal(err)
	}
}

func TestMessageDuringTurn(t *testing.T) {
	w := startWork(t, Options{})
	if w.ctl.cfg.OnInput != nil {
		t.Error("the control agent's input is kept open")
	}
	send(t, w, "Sliding ones too.") // before claude has started
	in := w.job.open()
	send(t, w, "And hatches.")
	in.want(t, midTurnHeader+"\nSliding ones too.", midTurnHeader+"\nAnd hatches.")

	// Until it is read, a message waits in the queue.
	if rec := agentStatus(t, w.a, w.idea, w.sub); texts(rec.Queue) != "Sliding ones too.|And hatches." || len(rec.Read) != 0 {
		t.Errorf("before reading: %+v", rec)
	}
	w.job.read(in, 0)
	w.job.read(in, 0) // once is enough
	if rec := agentStatus(t, w.a, w.idea, w.sub); texts(rec.Queue) != "And hatches." || texts(rec.Read) != "Sliding ones too." {
		t.Errorf("after reading one: %+v", rec)
	}
	w.job.read(in, 1)
	entries, _, _, err := w.a.Transcript(w.idea, w.sub, 0)
	if err != nil || len(entries) != 3 || entries[2].Kind != store.EntryPrompt || entries[2].Text != midTurnHeader+"\nAnd hatches." {
		t.Errorf("transcript = %+v, %v", entries, err)
	}

	w.job.answer("all listed")
	rec := waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	if len(rec.Read) != 0 || len(rec.Queue) != 0 {
		t.Errorf("after the turn: %+v", rec)
	}
	w.ctl.answer("ok")
	ctl := w.f.next(t)
	wantContains(t, "report", ctl.prompt, "all listed")
	ctl.answer("ok")
	waitStatus(t, w.a, w.idea, w.control, store.StatusIdle)
	noTurn(t, w.a, w.f) // the messages do not start another turn
}

// A message that claude did not read before its turn ended starts the next
// turn, once.
func TestUnreadMessageGetsATurn(t *testing.T) {
	w := startWork(t, Options{})
	in := w.job.open()
	send(t, w, "And hatches.")
	in.mu.Lock()
	in.closed = true
	in.mu.Unlock()
	send(t, w, "Late.")
	in.want(t, midTurnHeader+"\nAnd hatches.")
	w.job.answer("doors")
	job := w.f.next(t)
	if job.prompt != "And hatches." {
		t.Errorf("next prompt = %q", job.prompt)
	}
	job.open().want(t, midTurnHeader+"\nLate.")
}

// After a crash, what the agent has read belongs to the turn that was cut
// off, and what it has not read comes after it.
func TestMessageDuringTurnAfterCrash(t *testing.T) {
	w := startWork(t, Options{})
	in := w.job.open()
	send(t, w, "Sliding ones too.")
	send(t, w, "And hatches.")
	w.job.read(in, 0)
	dir := w.crash(t)

	a, f := reopen(t, dir, Options{})
	if err := a.ResumeAgents(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	job := f.next(t)
	wantContains(t, "resumed prompt", job.prompt, "List doors.\n\n"+midTurnHeader+"\nSliding ones too.")
	if strings.Contains(job.prompt, "hatches") {
		t.Errorf("resumed prompt has the unread message:\n%s", job.prompt)
	}
	job.open().want(t, midTurnHeader+"\nAnd hatches.")
}

func TestCancelDropsPassedMessages(t *testing.T) {
	w := startWork(t, Options{})
	in := w.job.open()
	send(t, w, "And hatches.")
	if _, err := w.a.CancelSubagent(w.ctl.caller(t, w.a), w.sub); err != nil {
		t.Fatal(err)
	}
	w.job.read(in, 0) // too late
	rec := waitStatus(t, w.a, w.idea, w.sub, store.StatusCancelled)
	if len(rec.Queue)+len(rec.Read) != 0 {
		t.Errorf("record = %+v", rec)
	}
}

// Handovers have turns of their own, and messages after one wait for it.
func TestHandoverIsNotPassedIntoATurn(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	in := w.job.open()
	w.job.cfg.OnEvent(agents.Event{Kind: agents.EventSession, Session: w.job.session})
	if err := w.a.SendToAgent(c, w.sub, nil, "Now the windows.", true); err != nil {
		t.Fatal(err)
	}
	send(t, w, "And hatches.")
	if err := w.a.StopAndSend(c, w.sub, nil, "Stop."); err == nil || !strings.Contains(err.Error(), "handing over") {
		t.Errorf("StopAndSend before a handover: %v", err)
	}
	in.want(t)

	w.job.answer("doors")
	ho := w.f.next(t)
	wantContains(t, "handover prompt", ho.prompt, "[handover]")
	ho.open().want(t)
	if err := w.a.StopAndSend(c, w.sub, nil, "Stop."); err == nil {
		t.Error("StopAndSend during a handover: no error")
	}
	ho.answer("handed over")
	job := w.f.next(t)
	wantContains(t, "prompt after the handover", job.prompt, "Now the windows.")
	job.open().want(t, midTurnHeader+"\nAnd hatches.")
}

func TestStopAndSend(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	// Before claude has started, there is nothing to stop.
	if err := w.a.StopAndSend(c, w.sub, nil, "Only the front door."); err != nil {
		t.Fatal(err)
	}
	in := w.job.open()
	if err := w.a.StopAndSend(c, w.sub, nil, "Leave it."); err != nil {
		t.Fatal(err)
	}
	in.want(t, midTurnHeader+"\nOnly the front door.", "stop", midTurnHeader+"\n"+stoppedNote+"\n\nLeave it.")
	wantStatus(t, w.a, w.idea, w.sub, store.StatusRunning)
	w.job.read(in, 0)
	w.job.read(in, 1)
	w.job.answer("left")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)

	// An agent that is not working just gets the message.
	if err := w.a.StopAndSend(c, w.sub, nil, "Go on."); err != nil {
		t.Fatal(err)
	}
	if job := w.f.next(t); job.prompt != "Go on." {
		t.Errorf("prompt = %q", job.prompt)
	}
}

// The app and the agents package hold locks of their own while they call each
// other: messages, reads and answers at the same time must not block.
func TestMidTurnLocking(t *testing.T) {
	w := startWork(t, Options{})
	in := w.job.open()
	send(t, w, "first")
	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		wg.Go(func() {
			for range 50 {
				send(t, w, "more")
			}
		})
		wg.Go(func() {
			for range 50 {
				w.job.read(in, 0)
			}
		})
		wg.Wait()
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatal("blocked")
	}
}

// Send says what became of the message, and an agent's record how many it has
// not read.
func TestDelivery(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	want := func(s Send, d Delivery, unread int) {
		t.Helper()
		s.Note = "more"
		if got, err := w.a.Send(c, w.sub, s); err != nil || got != d {
			t.Errorf("Send(%+v) = %d, %v; want %d", s, got, err, d)
		}
		if got := agentStatus(t, w.a, w.idea, w.sub).Unread(); got != unread {
			t.Errorf("after Send(%+v): %d unread, want %d", s, got, unread)
		}
	}
	want(Send{}, DeliverySoon, 1)
	in := w.job.open()
	want(Send{}, DeliveryPassed, 2)
	want(Send{Stop: true}, DeliveryPassed, 3)
	for i := range 3 {
		w.job.read(in, i)
	}
	if got := agentStatus(t, w.a, w.idea, w.sub).Unread(); got != 0 {
		t.Errorf("after reading all: %d unread", got)
	}
	in.mu.Lock()
	in.closed = true
	in.mu.Unlock()
	want(Send{}, DeliveryNextTurn, 1)
	want(Send{Stop: true}, DeliveryNextTurn, 2)
	w.job.answer("doors")

	job := w.f.next(t)
	in = job.open()
	w.job = job
	w.job.read(in, 0)
	want(Send{Handover: true}, DeliveryAfterHandover, 1)
	want(Send{}, DeliveryAfterHandover, 2)
	w.job.answer("doors")
	w.f.next(t).answer("handed over")
	job = w.f.next(t)
	job.read(job.open(), 0)
	job.answer("done")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	if got, err := w.a.Send(c, w.sub, Send{Note: "more"}); err != nil || got != DeliveryStarts {
		t.Errorf("Send to an agent that is not working = %d, %v", got, err)
	}
}

// An agent that finds an input in a memo before the message with it has
// reached it can name it. One that was not sent to it stays refused.
func TestChangeForWaitingInput(t *testing.T) {
	a, f := newApp(t, Options{})
	c, _, sub, sc := passInput(t, a, f)
	var ids []string
	for _, text := range []string{"Why?", "Someone else's."} {
		in, err := a.st.AddInput(c.IdeaID, "", store.Input{Text: text})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, in.ID)
	}
	name := func(id string) error {
		_, err := a.CreateMemo(sc, "x", "", nil, MemoReport{Status: store.MemoAnswer, Summary: "s", Minor: true, Inputs: []string{id}})
		return err
	}
	if err := name(ids[0]); err == nil || !strings.Contains(err.Error(), "not given an input") {
		t.Errorf("named an input before it was sent: %v", err)
	}
	if err := a.SendToAgent(c, sc.AgentID, ids[:1], "", false); err != nil {
		t.Fatal(err)
	}
	if err := name(ids[0]); err != nil {
		t.Errorf("naming an input that waits for it: %v", err)
	}
	if err := name(ids[1]); err == nil || !strings.Contains(err.Error(), "not given an input") {
		t.Errorf("named an input that was not sent to it: %v", err)
	}
	in := sub.open()
	sub.read(in, 0)
	if err := name(ids[0]); err != nil {
		t.Errorf("naming the input after reading it: %v", err)
	}
}
