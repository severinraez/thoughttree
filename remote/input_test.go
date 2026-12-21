package remote

import (
	"context"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// Messages reach claude on the runner while it works.
func TestInputDuringTurn(t *testing.T) {
	cfg, _, _, _ := fake(t, "live", 0)
	inputs, read := make(chan agents.Input, 1), make(chan string, 1)
	cfg.OnInput = func(in agents.Input) { inputs <- in }
	cfg.OnEvent = func(e agents.Event) {
		if e.Kind == agents.EventRead {
			read <- e.Message
		}
	}
	type result struct {
		answer string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		_, answer, _, err := agents.New(context.Background(), cfg, "step", nil)
		done <- result{string(answer), err}
	}()
	id := agents.NewMessageID()
	(<-inputs).Send(id, "für später")
	select {
	case got := <-read:
		if got != id {
			t.Errorf("read %q, want %q", got, id)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the message was not read")
	}
	select {
	case r := <-done:
		if r.err != nil || r.answer != `"read: step|für später"` {
			t.Errorf("answer %s, err %v", r.answer, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the turn did not end")
	}
}
