package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
	"time"
)

// memExec is an in-memory Executor. It records what it is asked to run and
// answers with a canned stream instead of running anything.
type memExec struct {
	procs   []Proc
	stdins  []string
	out     string // printed to Stdout
	block   bool   // wait for ctx before printing out
	exists  map[string]bool
	cost    float64
	costErr error
	asked   []string // "exists dir id" and "cost dir id"
}

func (m *memExec) Run(ctx context.Context, p Proc) error {
	m.procs = append(m.procs, p)
	b, err := io.ReadAll(p.Stdin)
	if err != nil {
		return err
	}
	m.stdins = append(m.stdins, string(b))
	if m.block {
		<-ctx.Done()
	}
	_, err = io.WriteString(p.Stdout, m.out)
	return err
}

func (m *memExec) SessionExists(dir, id string) bool {
	m.asked = append(m.asked, "exists "+dir+" "+id)
	return m.exists[id]
}

func (m *memExec) SessionCost(dir, id string) (float64, error) {
	m.asked = append(m.asked, "cost "+dir+" "+id)
	return m.cost, m.costErr
}

func resultLine(subtype, id string, isError bool, cost float64) string {
	return fmt.Sprintf(`{"type":"result","subtype":%q,"is_error":%t,"session_id":%q,"result":"hi back","total_cost_usd":%g}`+"\n",
		subtype, isError, id, cost)
}

func TestExecutorRuns(t *testing.T) {
	m := &memExec{out: `{"type":"system","subtype":"init","session_id":"s1"}` + "\n" + resultLine("success", "s1", false, 0.25)}
	cfg := Config{Command: []string{"/abs/claude", "--flag"}, Dir: "/work", Env: []string{"A=b"}, Exec: m, Model: "sonnet"}
	s, answer, u, err := New(context.Background(), cfg, "hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID() != "s1" || string(answer) != `"hi back"` || !near(u.CostUSD, 0.25) {
		t.Errorf("got %v %s %+v", s.ID(), answer, u)
	}
	if len(m.procs) != 1 {
		t.Fatalf("%d procs, want 1", len(m.procs))
	}
	p := m.procs[0]
	want := append([]string{"/abs/claude", "--flag"}, cfg.args(nil)...)
	if !slices.Equal(p.Argv, want) {
		t.Errorf("argv = %q\nwant %q", p.Argv, want)
	}
	if p.Dir != "/work" || !slices.Equal(p.Env, []string{"A=b"}) || m.stdins[0] != "hello" {
		t.Errorf("dir %q, env %q, stdin %q", p.Dir, p.Env, m.stdins[0])
	}
}

// After Resume, Send asks the executor for the session's cost, not the local
// transcript.
func TestExecutorSessionCost(t *testing.T) {
	m := &memExec{out: resultLine("success", "s1", false, 1.0), cost: 0.75}
	cfg := Config{Dir: "/work", Exec: m}
	_, u, err := Resume(cfg, "s1").Send(context.Background(), "more", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !near(u.CostUSD, 0.25) {
		t.Errorf("cost = %v, want 0.25", u.CostUSD)
	}
	if !slices.Equal(m.asked, []string{"cost /work s1"}) {
		t.Errorf("asked %q", m.asked)
	}
	if want := []string{"--resume", "s1"}; !slices.Equal(m.procs[0].Argv[len(m.procs[0].Argv)-2:], want) {
		t.Errorf("argv = %q, want it to end in %q", m.procs[0].Argv, want)
	}

	// If the cost can't be read, the exchange costs the cumulative cost.
	m = &memExec{out: resultLine("success", "s1", false, 1.0), costErr: errors.New("gone")}
	_, u, _ = Resume(Config{Exec: m}, "s1").Send(context.Background(), "more", nil)
	if !near(u.CostUSD, 1.0) {
		t.Errorf("cost = %v, want 1.0", u.CostUSD)
	}
}

func TestExecutorSessionExists(t *testing.T) {
	m := &memExec{exists: map[string]bool{"s1": true}}
	cfg := Config{Dir: "/work", Exec: m}
	if !cfg.SessionExists("s1") || cfg.SessionExists("s2") {
		t.Error("SessionExists does not follow the executor")
	}
	if !slices.Equal(m.asked, []string{"exists /work s1", "exists /work s2"}) {
		t.Errorf("asked %q", m.asked)
	}
}

// Cancelling ctx reaches the executor, and the result it then prints is kept,
// as with claude's answer to SIGINT.
func TestExecutorCancel(t *testing.T) {
	m := &memExec{out: resultLine("error_during_execution", "s1", true, 0.1), block: true}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s, _, _, err := New(ctx, Config{Exec: m}, "hi", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if s == nil || s.ID() != "s1" {
		t.Errorf("session = %v, want s1 kept", s)
	}
}

// interruptExec prints out and says that it interrupted the process itself.
type interruptExec struct{ memExec }

func (m *interruptExec) Run(ctx context.Context, p Proc) error {
	m.memExec.Run(ctx, p)
	return fmt.Errorf("machine gone (%w)", ErrInterrupted)
}

func TestExecutorInterrupts(t *testing.T) {
	m := &interruptExec{memExec{out: resultLine("error_during_execution", "s1", true, 0.25)}}
	s, _, u, err := New(context.Background(), Config{Exec: m}, "hello", nil)
	if err == nil || err.Error() != "agents: claude failed: machine gone (interrupted)" {
		t.Errorf("err = %v", err)
	}
	if s == nil || s.ID() != "s1" || u.CostUSD != 0.25 {
		t.Errorf("session %v, usage %+v, want both kept", s, u)
	}
	// An answer that was complete by then counts.
	m.out = resultLine("success", "s1", false, 0.25)
	if _, answer, _, err := New(context.Background(), Config{Exec: m}, "hello", nil); err != nil || string(answer) != `"hi back"` {
		t.Errorf("answer %s, err %v", answer, err)
	}
}
