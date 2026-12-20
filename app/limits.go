package app

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

const (
	// limitsTick is how often watchLimits looks whether the limits need
	// reading, while somebody watches an idea. It also moves on how old the
	// reading looks.
	limitsTick = time.Minute
	// limitsPollAfter is how old the last reading may get before claude is
	// asked for the limits. The agents' sessions report the five-hour and
	// seven-day limits with each API call, so while agents work there is no
	// need to ask. claude's usage endpoint is rate-limited per account and
	// often refuses, so it is asked sparingly.
	limitsPollAfter = 5 * time.Minute
	// limitsModelsAfter is how old the last asked reading may get, as only
	// asking gives the limits of single models.
	limitsModelsAfter = 30 * time.Minute
	// limitsTimeout bounds one reading. It normally takes a few seconds.
	limitsTimeout = 30 * time.Second
)

// limits holds the last reading of the usage limits.
type limits struct {
	wake chan struct{} // somebody started watching

	mu     sync.Mutex
	last   agents.Limits
	at     time.Time // when last was read, from either source
	polled time.Time // when claude last answered a usage request
}

// Limits returns the last reading of the usage limits of the user's account
// and when it was taken, however long ago; the time is zero if there is none.
// The limits are empty if the account has none.
func (a *App) Limits() (agents.Limits, time.Time) {
	a.limits.mu.Lock()
	defer a.limits.mu.Unlock()
	return a.limits.last, a.limits.at
}

// sessionLimits takes the limits that an agent's session reported. They lack
// the models' limits, which are kept from the last asked reading.
func (a *App) sessionLimits(l agents.Limits) {
	a.limits.mu.Lock()
	defer a.limits.mu.Unlock()
	l.Models = a.limits.last.Models
	a.limits.last, a.limits.at = l, time.Now()
}

// limitsDue reports whether claude should be asked for the limits.
func (a *App) limitsDue() bool {
	a.limits.mu.Lock()
	defer a.limits.mu.Unlock()
	return time.Since(a.limits.at) >= limitsPollAfter || time.Since(a.limits.polled) >= limitsModelsAfter
}

// wakeLimits has the limits read soon if the last reading is old.
func (a *App) wakeLimits() {
	select {
	case a.limits.wake <- struct{}{}:
	default:
	}
}

// watchLimits reads the limits when they are due, as long as somebody
// watches an idea, until the app is closed.
func (a *App) watchLimits() {
	defer a.wg.Done()
	tick := time.NewTicker(limitsTick)
	defer tick.Stop()
	var tried time.Time
	failing := false
	for {
		ticked := false
		select {
		case <-a.ctx.Done():
			return
		case <-a.limits.wake:
		case <-tick.C:
			if !a.events.watched() {
				continue
			}
			ticked = true
		}
		read := false
		// Not again soon after a failure either: the endpoint may be
		// refusing.
		if a.limitsDue() && time.Since(tried) >= limitsPollAfter {
			tried, read = time.Now(), true
			ctx, cancel := context.WithTimeout(a.ctx, limitsTimeout)
			l, err := a.opts.ReadLimits(ctx)
			cancel()
			if err != nil {
				if !failing && a.ctx.Err() == nil {
					log.Printf("app: usage limits: %v", err) // once, not every time
				}
				failing = true
			} else {
				failing = false
				a.limits.mu.Lock()
				a.limits.last, a.limits.at, a.limits.polled = l, time.Now(), time.Now()
				a.limits.mu.Unlock()
			}
		}
		// Each minute also without a new reading: the last one has grown
		// older. This also moves the graph of the token rate on while no agent
		// works.
		if read || ticked {
			a.events.publishAll()
		}
	}
}
