package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// The limits are read when somebody starts watching an idea and then every
// minute, but not while nobody watches.
func TestLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex // guards reads and fail
		reads := 0
		var fail error
		a, _ := newApp(t, Options{ReadLimits: func(context.Context) (agents.Limits, error) {
			mu.Lock()
			defer mu.Unlock()
			reads++
			return agents.Limits{FiveHour: &agents.Limit{Percent: float64(reads)}}, fail
		}})
		defer a.Close()
		check := func(when string, wantReads int, wantPercent float64) {
			t.Helper()
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if reads != wantReads {
				t.Errorf("%s: %d reads, want %d", when, reads, wantReads)
			}
			got := 0.0
			if l := a.Limits().FiveHour; l != nil {
				got = l.Percent
			}
			if got != wantPercent {
				t.Errorf("%s: %v%%, want %v%%", when, got, wantPercent)
			}
		}

		time.Sleep(5 * time.Minute)
		check("unwatched", 0, 0)

		changed, cancel := a.Subscribe("i1")
		check("watched", 1, 1)
		select {
		case <-changed:
		default:
			t.Error("no change published")
		}
		_, cancel2 := a.Subscribe("i2")
		check("watched by another right after", 1, 1)

		time.Sleep(limitsEvery)
		check("a minute later", 2, 2)

		mu.Lock()
		fail = errors.New("offline")
		mu.Unlock()
		select {
		case <-changed:
		default:
		}
		time.Sleep(limitsEvery)
		check("after a failure", 3, 2)
		select {
		case <-changed: // the graph of the token rate depends on it
		default:
			t.Error("no change published after a failure")
		}
		time.Sleep(limitsMaxAge)
		check("after failing for long", 13, 0)

		cancel()
		cancel2()
		time.Sleep(5 * time.Minute)
		check("unwatched again", 13, 0)
	})
}
