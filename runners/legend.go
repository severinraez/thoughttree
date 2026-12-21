package runners

import "errors"

// IdeaRunner is a runner as an idea's agent bar shows it in its legend: its
// configuration, the idea's choice and the runner's state.
type IdeaRunner struct {
	Name        string
	Description string
	// Color is the runner's colour; the zero Color if it is not configured.
	Color Color
	// Host is set for runners on this machine, which are always up.
	Host bool
	// Configured is false for a runner that runners.json no longer lists,
	// which the idea still allows or one of its agents still runs on.
	Configured bool
	// Allowed and Default say whether the idea allows the runner, and
	// whether it is its default.
	Allowed, Default bool
	// Status is the state of the runner's connection; StateNone for
	// runners on this machine.
	Status Status
	// Stopping is set while the user's Stop runner runs its stop command.
	Stopping bool
	// Stoppable is set for runners the user can stop: those whose
	// executor can.
	Stoppable bool
	// Running is how many agents, of all ideas, are running on the runner
	// now: the ones Stop runner would end.
	Running int
}

// ErrNoSuchRunner is returned when asked to stop a runner that cannot be
// stopped: one on this machine, or one that is not configured or has no executor.
var ErrNoSuchRunner = errors.New("no such runner")
