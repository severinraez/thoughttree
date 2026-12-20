package web

import (
	"fmt"
	"math"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// rateMinutes is how many minutes the graph of the token rate covers. The
// app remembers calls for as long.
const rateMinutes = 60

// rateView shows how many tokens the idea's agents put out per minute. Each
// bar stacks the control agent's output under that of the subagents.
type rateView struct {
	Now          int       // in the last 60 seconds
	Total        int       // in all minutes of the graph
	ControlTotal int       // the control agent's part of Total
	Peak         int       // in the busiest minute
	PeakAt       string    // the busiest minute, for example "19:42"
	From         string    // the first minute
	Bars         []rateBar // the minutes with output, oldest first
}

// rateBar is one minute of the graph. The graph is rateMinutes wide and 100
// high.
type rateBar struct {
	X         int // 0 for the oldest minute
	Y, Height int // Y is the top of the bar
	Tokens    int
	// Control is the control agent's part of Tokens. Its part of the bar is
	// at the bottom, from ControlY down; the subagents' is above, from Y to
	// ControlY.
	Control       int
	ControlY      int
	ControlHeight int
	At            string // for example "19:42"
	Current       bool   // the minute is not over
}

// Minutes returns how many minutes the graph covers.
func (rateView) Minutes() int { return rateMinutes }

// newRateView adds up the output of calls for each minute of the clock, so that
// a minute keeps its value once it is over and its calls have finished.
func newRateView(calls []agents.Call, now time.Time) rateView {
	// Compare wall clock times: the monotonic clock may stand still while the
	// computer sleeps.
	now = now.Round(0)
	start := now.Truncate(time.Minute).Add(-(rateMinutes - 1) * time.Minute)

	v := rateView{From: start.Format("15:04")}
	v.Now, _ = outputBetween(calls, now.Add(-time.Minute), now)
	for x := range rateMinutes {
		from := start.Add(time.Duration(x) * time.Minute)
		n, c := outputBetween(calls, from, from.Add(time.Minute))
		if n == 0 {
			continue
		}
		v.Total += n
		v.ControlTotal += c
		b := rateBar{X: x, Tokens: n, Control: c, At: from.Format("15:04"), Current: x == rateMinutes-1}
		if n > v.Peak {
			v.Peak, v.PeakAt = n, b.At
		}
		v.Bars = append(v.Bars, b)
	}
	for i := range v.Bars {
		b := &v.Bars[i]
		b.Height = max(4, 100*b.Tokens/v.Peak) // a little output shows too
		b.Y = 100 - b.Height
		if b.Control > 0 {
			b.ControlHeight = controlHeight(b.Height, b.Tokens, b.Control)
			b.ControlY = 100 - b.ControlHeight
		}
	}
	return v
}

// controlHeight returns how much of a bar of the given height the control
// agent's part takes. Each part that has output shows with at least 1.
func controlHeight(height, tokens, control int) int {
	if control == 0 {
		return 0
	}
	h := int(math.Round(float64(height) * float64(control) / float64(tokens)))
	if control < tokens {
		h = min(h, height-1)
	}
	return max(1, h)
}

// outputBetween returns how many tokens calls put out after from and up to to,
// and how many of them the control agent's calls. The output of a call is
// spread evenly over the time it took.
func outputBetween(calls []agents.Call, from, to time.Time) (all, control int) {
	sum, sumControl := 0.0, 0.0
	for _, c := range calls {
		// A call that took no time counts where it ended.
		share := 0.0
		if took := c.End.Sub(c.Start); took > 0 {
			begin, end := c.Start, c.End
			if begin.Before(from) {
				begin = from
			}
			if end.After(to) {
				end = to
			}
			share = max(0, float64(end.Sub(begin))/float64(took))
		} else if c.End.After(from) && !c.End.After(to) {
			share = 1
		}
		sum += share * float64(c.Usage.OutputTokens)
		if c.Control {
			sumControl += share * float64(c.Usage.OutputTokens)
		}
	}
	return int(math.Round(sum)), int(math.Round(sumControl))
}

// formatRate is formatTokens with one more digit for small thousands, for
// example 1234 as "1.2k".
func formatRate(n int) string {
	if n >= 1000 && n < 10_000 {
		return fmt.Sprintf("%d.%dk", n/1000, n/100%10)
	}
	return formatTokens(n)
}
