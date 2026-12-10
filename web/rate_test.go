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
	for _, tt := range []struct {
		name  string
		calls []agents.Call
		want  rateView
	}{
		{"none", nil, rateView{}},
		{"within the running minute", []agents.Call{call(5*time.Second, 10*time.Second, 100)},
			rateView{Now: 100, Total: 100, Peak: 100, PeakAt: "18:50", Bars: []rateBar{{59, 0, 100, 100, "18:50", true}}}},
		{"over three minutes", []agents.Call{call(0, 2*time.Minute, 400)}, // 18:48:30 to 18:50:30
			rateView{Now: 200, Total: 400, Peak: 200, PeakAt: "18:49", Bars: []rateBar{
				{57, 50, 50, 100, "18:48", false}, {58, 0, 100, 200, "18:49", false}, {59, 50, 50, 100, "18:50", true}}}},
		{"two agents at once, and a little", []agents.Call{
			call(10*time.Minute, 20*time.Second, 600), call(10*time.Minute, 10*time.Second, 400), call(2*time.Minute, 0, 1)},
			rateView{Total: 1001, Peak: 1000, PeakAt: "18:40", Bars: []rateBar{
				{49, 0, 100, 1000, "18:40", false}, {57, 96, 4, 1, "18:48", false}}}},
		{"reaching in from before the graph, and before it", []agents.Call{
			call(59*time.Minute, time.Minute, 100), call(60*time.Minute, time.Minute, 100)}, // from 17:50:30 and 17:49:30
			rateView{Total: 50, Peak: 50, PeakAt: "17:51", Bars: []rateBar{{0, 0, 100, 50, "17:51", false}}}},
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
		{Start: now.Add(-20 * time.Minute), End: now.Add(-20 * time.Minute), Usage: agents.Usage{OutputTokens: 5000}},
	}
	body = get(t, Handler(b), "/ideas/i1").Body.String()
	_, body, _ = strings.Cut(body, `id="rate"`)
	body, _, ok := strings.Cut(body, `id="limits"`)
	if !ok {
		t.Error("the graph is not before the limits")
	}
	for _, want := range []string{
		"Output tokens per minute: 1.2k in the last 60 seconds", "output tok/min", "fill-sky-300",
		`y="0" width="1" height="100" class="fill-sky-500"`, ": 5.0k tokens</title>", "All 60 minutes", "6.2k",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("graph lacks %q", want)
		}
	}
}
