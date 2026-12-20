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

// The limits are asked for when somebody starts watching an idea and then
// when the last reading is five minutes old, but not while nobody watches. A
// session's report counts as a reading. A failure keeps the last reading.
func TestLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex // guards reads and fail
		reads := 0
		var fail error
		a, _ := newApp(t, Options{ReadLimits: func(context.Context) (agents.Limits, error) {
			mu.Lock()
			defer mu.Unlock()
			reads++
			return agents.Limits{
				FiveHour: &agents.Limit{Percent: float64(reads)},
				Models:   []agents.ModelLimit{{Model: "Fable", Limit: agents.Limit{Percent: float64(reads)}}},
			}, fail
		}})
		defer a.Close()
		check := func(when string, wantReads int, wantPercent float64, wantAge time.Duration) {
			t.Helper()
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if reads != wantReads {
				t.Errorf("%s: %d reads, want %d", when, reads, wantReads)
			}
			l, at := a.Limits()
			got := 0.0
			if l.FiveHour != nil {
				got = l.FiveHour.Percent
			}
			if got != wantPercent {
				t.Errorf("%s: %v%%, want %v%%", when, got, wantPercent)
			}
			if wantAge >= 0 && time.Since(at) != wantAge {
				t.Errorf("%s: read %v ago, want %v", when, time.Since(at), wantAge)
			}
		}
		published := func(when string, changed <-chan struct{}) {
			t.Helper()
			select {
			case <-changed:
			default:
				t.Errorf("%s: no change published", when)
			}
		}

		time.Sleep(5 * time.Minute)
		check("unwatched", 0, 0, -1)

		changed, cancel := a.Subscribe("i1")
		check("watched", 1, 1, 0)
		published("watched", changed)
		_, cancel2 := a.Subscribe("i2")
		check("watched by another right after", 1, 1, 0)

		time.Sleep(limitsTick)
		check("a minute later", 1, 1, time.Minute)
		published("a minute later", changed) // the reading has grown older

		time.Sleep(limitsPollAfter - limitsTick)
		check("five minutes later", 2, 2, 0)

		// While sessions report, there is no need to ask, but for the
		// models' limits now and then.
		for range limitsModelsAfter / limitsTick {
			a.sessionLimits(agents.Limits{FiveHour: &agents.Limit{Percent: 50}})
			time.Sleep(limitsTick)
		}
		check("while sessions report", 3, 3, 0)
		a.sessionLimits(agents.Limits{FiveHour: &agents.Limit{Percent: 50}})
		if l, _ := a.Limits(); len(l.Models) != 1 || l.Models[0].Percent != 3 {
			t.Errorf("a session's report lost the models' limits: %+v", l.Models)
		}

		mu.Lock()
		fail = errors.New("429")
		mu.Unlock()
		time.Sleep(limitsPollAfter)
		check("after a failure", 4, 50, limitsPollAfter)
		time.Sleep(limitsTick)
		check("a minute after a failure", 4, 50, limitsPollAfter+limitsTick)
		time.Sleep(time.Hour)
		check("after failing for long", 16, 50, time.Hour+limitsPollAfter+limitsTick)

		cancel()
		cancel2()
		time.Sleep(time.Hour)
		check("unwatched again", 16, 50, -1)
	})
}
