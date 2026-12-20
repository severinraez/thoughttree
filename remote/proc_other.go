//go:build !linux

package remote

import (
	"context"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// runGroup runs p as agents.Local does. Only on Linux does it get a process
// group of its own that is interrupted as a whole.
func runGroup(ctx context.Context, p agents.Proc, _ time.Duration) error {
	return agents.Local{}.Run(ctx, p)
}
