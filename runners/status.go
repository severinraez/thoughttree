package runners

// State is where a runner is in its lifecycle, as the UI shows it.
type State string

const (
	// StateNone is a runner without a lifecycle: one on this machine,
	// which is always there, or a runner the app has no executor for.
	StateNone State = ""
	// StateStopped: not connected. The next spawn starts it.
	StateStopped State = "stopped"
	// StateStarting: its start or connect command is running.
	StateStarting State = "starting"
	// StateConnected: it is up and takes spawns.
	StateConnected State = "connected"
	// StateError: the last start or connect failed (see Status.Err).
	StateError State = "error"
)

// Status is a snapshot of a runner's state for the UI. The app gets it from
// the runner's executor; this package only names it, so that the app and
// the web UI share it without depending on how runners are reached.
type Status struct {
	State State
	// Err is why the last start or connect failed, or why the last
	// connection ended; empty if neither.
	Err string
	// Version and ClaudeVersion are what the runner reported when it
	// connected: its own build and claude --version. Empty unless connected.
	Version       string
	ClaudeVersion string
}
