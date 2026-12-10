package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/severinraez/thoughttree/agents"
)

// Starter creates and resumes agent sessions. The app uses the agents
// package through it; tests replace it with a fake.
type Starter interface {
	// New starts a session with its first prompt and returns it with the
	// text answer and the exchange's usage. On error the session may be
	// non-nil if it was created anyway (for example when ctx was
	// cancelled); it can then be resumed.
	New(ctx context.Context, cfg agents.Config, prompt string) (Session, string, agents.Usage, error)
	// Resume returns the session with the given ID without running it.
	Resume(cfg agents.Config, id string) Session
	// Exists reports whether the session with the given ID can be resumed. A
	// session that was stopped right after its start cannot.
	Exists(cfg agents.Config, id string) bool
}

// Session is one agent session. It handles one Send at a time.
type Session interface {
	// ID returns the session ID.
	ID() string
	// Send posts a prompt and returns the text answer and the exchange's
	// usage. Cancelling ctx interrupts the turn; the session stays.
	Send(ctx context.Context, prompt string) (string, agents.Usage, error)
}

// ClaudeStarter is the Starter that runs claude through the agents package.
type ClaudeStarter struct{}

// New implements Starter.
func (ClaudeStarter) New(ctx context.Context, cfg agents.Config, prompt string) (Session, string, agents.Usage, error) {
	s, raw, u, err := agents.New(ctx, cfg, prompt, nil)
	var sess Session
	if s != nil {
		sess = claudeSession{s}
	}
	if err != nil {
		return sess, "", u, err
	}
	text, err := decodeText(raw)
	return sess, text, u, err
}

// Resume implements Starter.
func (ClaudeStarter) Resume(cfg agents.Config, id string) Session {
	return claudeSession{agents.Resume(cfg, id)}
}

// Exists implements Starter.
func (ClaudeStarter) Exists(cfg agents.Config, id string) bool {
	return agents.SessionExists(cfg.Dir, id)
}

// claudeSession adapts *agents.Session to Session.
type claudeSession struct{ s *agents.Session }

func (c claudeSession) ID() string { return c.s.ID() }

func (c claudeSession) Send(ctx context.Context, prompt string) (string, agents.Usage, error) {
	raw, u, err := c.s.Send(ctx, prompt, nil)
	if err != nil {
		return "", u, err
	}
	text, err := decodeText(raw)
	return text, u, err
}

// decodeText unmarshals an answer given without a schema, which is a JSON
// string.
func decodeText(raw json.RawMessage) (string, error) {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", fmt.Errorf("decode answer: %w", err)
	}
	return text, nil
}
