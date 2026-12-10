package app

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

const (
	// limitsEvery is how often the usage limits are read while somebody
	// watches an idea.
	limitsEvery = time.Minute
	// limitsMaxAge is how long a reading is shown when no newer one can be
	// had.
	limitsMaxAge = 10 * time.Minute
	// limitsTimeout bounds one reading. It normally takes about a second.
	limitsTimeout = 30 * time.Second
)

// limits holds the last reading of the usage limits.
type limits struct {
	wake chan struct{} // somebody started watching

	mu   sync.Mutex
	last agents.Limits
	at   time.Time // when last was read
}

// Limits returns the usage limits of the user's account. They are empty if
// there are none or no recent reading.
func (a *App) Limits() agents.Limits {
	a.limits.mu.Lock()
	defer a.limits.mu.Unlock()
	if time.Since(a.limits.at) > limitsMaxAge {
		return agents.Limits{}
	}
	return a.limits.last
}

// wakeLimits has the limits read soon if the last reading is old.
func (a *App) wakeLimits() {
	select {
	case a.limits.wake <- struct{}{}:
	default:
	}
}

// watchLimits reads the limits every limitsEvery as long as somebody watches
// an idea, until the app is closed.
func (a *App) watchLimits() {
	defer a.wg.Done()
	tick := time.NewTicker(limitsEvery)
	defer tick.Stop()
	var tried time.Time
	failing := false
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.limits.wake:
			if time.Since(tried) < limitsEvery {
				continue
			}
		case <-tick.C:
			if !a.events.watched() {
				continue
			}
		}
		tried = time.Now()
		tick.Reset(limitsEvery)
		ctx, cancel := context.WithTimeout(a.ctx, limitsTimeout)
		l, err := a.opts.ReadLimits(ctx)
		cancel()
		if err != nil {
			if !failing && a.ctx.Err() == nil {
				log.Printf("app: usage limits: %v", err) // once, not every minute
			}
			failing = true
		} else {
			failing = false
			a.limits.mu.Lock()
			a.limits.last, a.limits.at = l, time.Now()
			a.limits.mu.Unlock()
		}
		// After a failure too: the last reading may have become too old. This
		// also moves the graph of the token rate on while no agent works.
		a.events.publishAll()
	}
}
