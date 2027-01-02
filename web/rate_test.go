package web

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

func TestRateView(t *testing.T) {
	now := time.Date(2026, 12, 10, 18, 50, 30, 0, time.FixedZone("CET", 3600))
	// call ended so long before now and took so long.
	call := func(ago, took time.Duration, output int) agents.Call {
		end := now.Add(-ago)
		return agents.Call{Start: end.Add(-took), End: end, Usage: agents.Usage{InputTokens: 9999, CacheReadInputTokens: 9999, OutputTokens: output}}
	}
	control := func(c agents.Call) agents.Call { c.Control = true; return c }
	for _, tt := range []struct {
		name  string
		calls []agents.Call
		want  rateView
	}{
		{"none", nil, rateView{}},
		{"within the running minute", []agents.Call{call(5*time.Second, 10*time.Second, 100)},
			rateView{Now: 100, Total: 100, Peak: 100, PeakAt: "18:50", Bars: []rateBar{{X: 59, Y: 0, Height: 100, Tokens: 100, At: "18:50", Current: true}}}},
		{"over three minutes", []agents.Call{call(0, 2*time.Minute, 400)}, // 18:48:30 to 18:50:30
			rateView{Now: 200, Total: 400, Peak: 200, PeakAt: "18:49", Bars: []rateBar{
				{X: 57, Y: 50, Height: 50, Tokens: 100, At: "18:48"}, {X: 58, Y: 0, Height: 100, Tokens: 200, At: "18:49"}, {X: 59, Y: 50, Height: 50, Tokens: 100, At: "18:50", Current: true}}}},
		{"two agents at once, and a little", []agents.Call{
			call(10*time.Minute, 20*time.Second, 600), call(10*time.Minute, 10*time.Second, 400), call(2*time.Minute, 0, 1)},
			rateView{Total: 1001, Peak: 1000, PeakAt: "18:40", Bars: []rateBar{
				{X: 49, Y: 0, Height: 100, Tokens: 1000, At: "18:40"}, {X: 57, Y: 96, Height: 4, Tokens: 1, At: "18:48"}}}},
		{"reaching in from before the graph, and before it", []agents.Call{
			call(59*time.Minute, time.Minute, 100), call(60*time.Minute, time.Minute, 100)}, // from 17:50:30 and 17:49:30
			rateView{Total: 50, Peak: 50, PeakAt: "17:51", Bars: []rateBar{{X: 0, Y: 0, Height: 100, Tokens: 50, At: "17:51"}}}},
		{"control agent and subagents", []agents.Call{
			control(call(10*time.Minute, 10*time.Second, 300)), call(10*time.Minute, 20*time.Second, 700),
			control(call(5*time.Minute, 0, 500)), call(5*time.Minute, 0, 1), control(call(2*time.Minute, 0, 1))},
			rateView{Total: 1502, ControlTotal: 801, Peak: 1000, PeakAt: "18:40", Bars: []rateBar{
				{X: 49, Y: 0, Height: 100, Tokens: 1000, Control: 300, ControlY: 70, ControlHeight: 30, At: "18:40"},
				{X: 54, Y: 50, Height: 50, Tokens: 501, Control: 500, ControlY: 51, ControlHeight: 49, At: "18:45"}, // the subagents' 1 shows
				{X: 57, Y: 96, Height: 4, Tokens: 1, Control: 1, ControlY: 96, ControlHeight: 4, At: "18:48"}}}},
	} {
		tt.want.From = "17:51"
		if got := newRateView(tt.calls, now); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\n%+v\nwant:\n%+v", tt.name, got, tt.want)
		}
	}
}

func TestFormatRate(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1.0k", 1234: "1.2k", 9999: "9.9k", 12_345: "12k", 1_200_000: "1.2M"} {
		if got := formatRate(n); got != want {
			t.Errorf("formatRate(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestRateInSessionBar(t *testing.T) {
	b := houseBackend()
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	if !strings.Contains(body, `aria-label="Output tokens per minute: 0 in the last 60 seconds"`) {
		t.Error("no graph before the first call")
	}

	now := time.Now()
	b.limits = agents.Limits{FiveHour: &agents.Limit{Percent: 10}}
	b.calls = []agents.Call{
		{Start: now.Add(-10 * time.Second), End: now, Usage: agents.Usage{OutputTokens: 1234}},
		{Start: now.Add(-20 * time.Minute), End: now.Add(-20 * time.Minute), Usage: agents.Usage{OutputTokens: 500}, Control: true},
		{Start: now.Add(-20 * time.Minute), End: now.Add(-20 * time.Minute), Usage: agents.Usage{OutputTokens: 5000}},
	}
	body = get(t, Handler(b), "/ideas/i1").Body.String()
	before, body, _ := strings.Cut(body, `id="rate"`)
	body, _, _ = strings.Cut(body, `id="canvas-tools"`)
	if !strings.Contains(before, `id="limits"`) {
		t.Error("the limits are not before the graph")
	}
	for _, want := range []string{
		"Output tokens per minute: 1.2k in the last 60 seconds", "output tok/min",
		`y="0" width="0.67" height="100" class="fill-(--rate-others)"`, `class="fill-(--rate-others) opacity-50"`, ": 5.5k tokens", "All 60 minutes", "6.7k",
		`class="fill-(--rate-control)"`, ", 500 of them by the control agent</title>", "by the control agent</dt><dd class=\"text-right\">500</dd>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("graph lacks %q", want)
		}
	}
}
