package agents

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// short sets a duration for the rest of the test.
func short(t *testing.T, v *time.Duration, d time.Duration) {
	t.Helper()
	old := *v
	*v = d
	t.Cleanup(func() { *v = old })
}

// liveCall is a call with open input to the fake claude.
type liveCall struct {
	in   Input
	read chan string // the messages claude has read
	done chan struct{}

	answer string
	usage  Usage
	err    error
}

func startLive(t *testing.T, ctx context.Context, prompt string) *liveCall {
	t.Helper()
	cfg, _ := fake(t, "live")
	c := &liveCall{read: make(chan string, 10), done: make(chan struct{})}
	inputs, session := make(chan Input, 1), make(chan struct{}, 1)
	cfg.OnInput = func(in Input) { inputs <- in }
	cfg.OnEvent = func(e Event) {
		switch e.Kind {
		case EventRead:
			c.read <- e.Message
		case EventSession:
			session <- struct{}{}
		}
	}
	go func() {
		defer close(c.done)
		var raw json.RawMessage
		_, raw, c.usage, c.err = New(ctx, cfg, prompt, nil)
		json.Unmarshal(raw, &c.answer)
	}()
	c.in = <-inputs
	select {
	case <-session:
	case <-time.After(10 * time.Second):
		t.Fatal("the fake did not start")
	}
	return c
}

func (c *liveCall) wait(t *testing.T) {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the call did not end")
	}
}

func (c *liveCall) waitRead(t *testing.T, id string) {
	t.Helper()
	select {
	case got := <-c.read:
		if got != id {
			t.Errorf("read %q, want %q", got, id)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("message %s was not read", id)
	}
}

func TestInputEndsWithAnswer(t *testing.T) {
	c := startLive(t, context.Background(), "quick")
	c.wait(t)
	if c.err != nil || c.answer != "read: quick" {
		t.Errorf("answer %q, err %v", c.answer, c.err)
	}
	if c.in.Send(NewMessageID(), "late") {
		t.Error("Send after the call returned true")
	}
	c.in.Stop() // does nothing
}

func TestInputReadBetweenSteps(t *testing.T) {
	c := startLive(t, context.Background(), "step")
	id := NewMessageID()
	if !c.in.Send(id, "more\nlines") {
		t.Fatal("Send returned false")
	}
	c.waitRead(t, id)
	c.wait(t)
	if c.err != nil || c.answer != "read: step|more\nlines" {
		t.Errorf("answer %q, err %v", c.answer, c.err)
	}
}

// A message that waits for a command gets it moved to the background. The
// answers before and after its end are both kept.
func TestInputMovesCommand(t *testing.T) {
	short(t, &moveAfter, 50*time.Millisecond)
	short(t, &settle, 50*time.Millisecond)
	c := startLive(t, context.Background(), "command")
	id := NewMessageID()
	c.in.Send(id, "hello")
	c.waitRead(t, id)
	c.wait(t)
	want := "read: command|hello|" + movedNote + "\n\nread: the command's end"
	if c.err != nil || c.answer != want {
		t.Errorf("answer %q, err %v, want %q", c.answer, c.err, want)
	}
	if c.usage.InputTokens != 20 || c.usage.OutputTokens != 2 || !near(c.usage.CostUSD, 0.20) {
		t.Errorf("usage = %+v, want that of both answers", c.usage)
	}
	if len(c.read) > 0 {
		t.Errorf("read %q: the app's note was reported too", <-c.read)
	}
}

// Without a message, a command is left alone.
func TestInputLeavesCommand(t *testing.T) {
	short(t, &moveAfter, 10*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	c := startLive(t, ctx, "command")
	c.wait(t)
	if !errors.Is(c.err, context.DeadlineExceeded) {
		t.Errorf("answer %q, err %v, want it cut off while the command runs", c.answer, c.err)
	}
}

func TestInputStop(t *testing.T) {
	c := startLive(t, context.Background(), "command")
	id := NewMessageID()
	c.in.Stop()
	c.in.Send(id, "do this instead")
	c.waitRead(t, id)
	c.wait(t)
	if c.err != nil || c.answer != "read: do this instead" {
		t.Errorf("answer %q, err %v", c.answer, c.err)
	}
}

// While only a background command runs, the call stays open for messages.
func TestInputWhileWaiting(t *testing.T) {
	short(t, &settle, 50*time.Millisecond)
	c := startLive(t, context.Background(), "background")
	for _, text := range []string{"one", "two"} {
		id := NewMessageID()
		if !c.in.Send(id, text) {
			t.Fatal("Send returned false")
		}
		c.waitRead(t, id)
	}
	select {
	case <-c.done:
		t.Fatal("the call ended although a background command runs")
	case <-time.After(200 * time.Millisecond):
	}
	c.in.Stop()
	c.wait(t)
	if want := "read: background\n\nread: one\n\nread: two"; c.err != nil || c.answer != want {
		t.Errorf("answer %q, err %v, want %q", c.answer, c.err, want)
	}
}

// While something runs in the background, no time limit closes the input. Once
// nothing does, one applies again.
func TestInputOpenWhileBackgroundRuns(t *testing.T) {
	const (
		started = `{"tasks":[{"task_id":"t1"}]}`
		none    = `{"tasks":[]}`
	)
	timer := func(in *input) bool {
		in.mu.Lock()
		defer in.mu.Unlock()
		return in.idleFor != nil
	}
	in := newInput("go")
	defer in.close()
	in.observe("system", "background_tasks_changed", []byte(started))
	in.observe("result", "", nil)
	if timer(in) {
		t.Error("claude waits for a background command: a limit runs")
	}
	in.observe("assistant", "", []byte(`{"parent_tool_use_id":"tool1"}`))
	if timer(in) {
		t.Error("a helper works: a limit runs")
	}
	id := NewMessageID()
	if !in.Send(id, "hello") || timer(in) {
		t.Error("a message during the wait was refused, or started a limit")
	}
	in.observe("system", "background_tasks_changed", []byte(none))
	if !timer(in) {
		t.Error("the command ended with a message unread: no limit runs")
	}
	if got := in.observe("user", "", []byte(`{"isReplay":true,"uuid":"`+id+`"}`)); got != id {
		t.Errorf("read %q, want %q", got, id)
	}
	in.observe("result", "", nil)
	if !timer(in) {
		t.Error("the command has ended: no limit runs")
	}
}

func TestInputCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := startLive(t, ctx, "command")
	c.in.Send(NewMessageID(), "not read")
	cancel()
	c.wait(t)
	if !errors.Is(c.err, context.Canceled) || len(c.read) > 0 {
		t.Errorf("err %v, %d messages read", c.err, len(c.read))
	}
}

func TestNewMessageID(t *testing.T) {
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if a, b := NewMessageID(), NewMessageID(); !uuid.MatchString(a) || a == b {
		t.Errorf("IDs %q, %q", a, b)
	}
	if args := strings.Join(Config{OnInput: func(Input) {}}.args(nil), " "); !strings.Contains(args, "--input-format stream-json --replay-user-messages") {
		t.Errorf("args = %q", args)
	}
}

// A message that waits for a helper gets it moved to the background, like a
// command. The commands of helpers don't count.
func TestInputMovesHelper(t *testing.T) {
	short(t, &moveAfter, 50*time.Millisecond)
	short(t, &settle, 50*time.Millisecond)
	c := startLive(t, context.Background(), "helper")
	id := NewMessageID()
	c.in.Send(id, "hello")
	c.waitRead(t, id)
	c.wait(t)
	want := "read: helper|hello|" + movedNote + "\n\nread: the command's end"
	if c.err != nil || c.answer != want {
		t.Errorf("answer %q, err %v, want %q", c.answer, c.err, want)
	}
}

// Stopping a helper tells claude, which goes on.
func TestInputStopHelper(t *testing.T) {
	c := startLive(t, context.Background(), "helper")
	if !c.in.StopHelper("t1", "It was stopped.") {
		t.Fatal("StopHelper returned false")
	}
	c.wait(t)
	if want := "read: helper|It was stopped."; c.err != nil || c.answer != want {
		t.Errorf("answer %q, err %v, want %q", c.answer, c.err, want)
	}
	if len(c.read) > 0 {
		t.Errorf("read %q: the note was reported too", <-c.read)
	}
	if c.in.StopHelper("t1", "again") {
		t.Error("StopHelper after the call returned true")
	}
}

// Only claude itself waits for its commands, not for those of helpers.
func TestInputHelpersCommand(t *testing.T) {
	in := newInput("hi")
	defer in.close()
	in.observe("system", "task_started", []byte(`{"task_id":"t2","task_type":"local_bash","parent_task_id":"t1"}`))
	in.observe("system", "task_started", []byte(`{"task_id":"t1","task_type":"local_agent"}`))
	if len(in.foreground) != 1 {
		t.Errorf("foreground = %v", in.foreground)
	}
	// While claude waits, a helper's messages do not make it busy.
	in.observe("system", "background_tasks_changed", []byte(`{"tasks":[{"task_id":"t1"}]}`))
	in.observe("result", "", []byte(`{}`))
	in.observe("assistant", "", []byte(`{"parent_tool_use_id":"a1"}`))
	if !in.idle {
		t.Error("busy after a helper's message")
	}
}

// The parser tells when claude starts and stops waiting for the background.
func TestWaitingEvents(t *testing.T) {
	var got []bool
	in := newInput("go")
	defer in.close()
	p := &streamParser{input: in, onEvent: func(e Event) {
		if e.Kind == EventWaiting {
			got = append(got, e.Waiting)
		}
	}}
	check := func(when string, want ...bool) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: events %v, want %v", when, got, want)
		}
		got = nil
	}
	line := func(s string) { p.Write([]byte(s + "\n")) }
	line(`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"t1"},{"task_id":"t2"}]}`)
	check("while claude works")
	line(`{"type":"result","subtype":"success"}`)
	check("after the answer", true)
	line(`{"type":"assistant","parent_tool_use_id":"a1","message":{"content":[]}}`)
	check("a helper works")
	line(`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"t2"}]}`)
	line(`{"type":"system","subtype":"init"}`)
	check("one has ended, claude goes on", false)
	line(`{"type":"result","subtype":"success"}`)
	check("answered again", true)
	line(`{"type":"system","subtype":"background_tasks_changed","tasks":[]}`)
	check("the last one has ended", false)
}
