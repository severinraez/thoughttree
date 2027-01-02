package web

import (
	"fmt"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// limitsStale is how old a reading of the limits may be before it is shown as
// outdated. The app reads them at least every five minutes while it can.
const limitsStale = 10 * time.Minute

// limitsView shows the account's usage limits.
type limitsView struct {
	Lines []limitView // in the session bar
	All   []limitView // in the details
	Stale bool        // the reading is outdated: no newer one could be had
	Age   string      // how long ago it was taken, for example "12 min"; set if Stale
	Read  string      // when it was taken, for example "at 14:02"; set if Stale
}

// limitView shows how much of a usage limit is used, in percent.
type limitView struct {
	gauge
	Name    string // for example "5-hour limit"
	Short   string // beside the line, for example "5h"
	Resets  string // when the use starts over, for example "at 21:40"; empty if unknown
	Elapsed int    // how much of the limit's time has passed, in percent
}

// Reached reports whether the limit is used up.
func (l limitView) Reached() bool { return l.Used >= l.Budget }

// newLimitsView returns the view of l, read at the given time.
func newLimitsView(l agents.Limits, at, now time.Time) limitsView {
	const day = 24 * time.Hour
	var v limitsView
	if age := now.Sub(at); !at.IsZero() && age >= limitsStale {
		v.Stale = true
		switch {
		case age < time.Hour:
			v.Age = fmt.Sprintf("%d min", int(age/time.Minute))
		case age < 2*day:
			v.Age = fmt.Sprintf("%d h", int(age/time.Hour))
		default:
			v.Age = fmt.Sprintf("%d days", int(age/day))
		}
		v.Read = timeOfDay(at, now)
	}
	if l.FiveHour != nil {
		v.Lines = append(v.Lines, newLimitView("5-hour limit", "5h", 5*time.Hour, *l.FiveHour, now))
	}
	if l.SevenDay != nil {
		v.Lines = append(v.Lines, newLimitView("Weekly limit", "7d", 7*day, *l.SevenDay, now))
	}
	v.All = append(v.All, v.Lines...)
	for _, m := range l.Models {
		v.All = append(v.All, newLimitView("Weekly limit, "+m.Model, "", 7*day, m.Limit, now))
	}
	return v
}

// newLimitView returns the view of a limit that applies to a window of time.
func newLimitView(name, short string, window time.Duration, l agents.Limit, now time.Time) limitView {
	// The percentage is cut, not rounded, so that 100 means used up.
	v := limitView{gauge: gauge{Used: int(l.Percent), Budget: 100}, Name: name, Short: short}
	if l.Resets.IsZero() {
		return v
	}
	v.Elapsed = min(100, max(0, int(100*(window-l.Resets.Sub(now))/window)))
	// A time of day rather than the time left, which would go stale.
	// claude's times are a few milliseconds off the minute.
	v.Resets = timeOfDay(l.Resets.Round(time.Minute), now)
	return v
}

// timeOfDay says when t is, for example "at 21:40" today and "Mon at 06:50"
// on another day.
func timeOfDay(t, now time.Time) string {
	t = t.In(now.Location())
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("at 15:04")
	}
	return t.Format("Mon at 15:04")
}
