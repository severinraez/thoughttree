package web

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

func TestLimitView(t *testing.T) {
	now := time.Date(2026, 12, 10, 18, 50, 0, 0, time.FixedZone("CET", 3600))
	week := 7 * 24 * time.Hour
	for _, tt := range []struct {
		name    string
		window  time.Duration
		limit   agents.Limit
		want    limitView
		near    bool
		reached bool
	}{
		{"today", 5 * time.Hour, agents.Limit{Percent: 20, Resets: time.Date(2026, 12, 10, 20, 40, 0, 4784000, time.UTC)},
			limitView{gauge: gauge{20, 100}, Resets: "at 21:40", Elapsed: 43}, false, false},
		{"another day", week, agents.Limit{Percent: 80, Resets: now.Add(week / 2)},
			limitView{gauge: gauge{80, 100}, Resets: "Mon at 06:50", Elapsed: 50}, true, false},
		{"almost used up", week, agents.Limit{Percent: 99.9}, limitView{gauge: gauge{99, 100}}, true, false},
		{"used up", week, agents.Limit{Percent: 100}, limitView{gauge: gauge{100, 100}}, true, true},
		{"reset since it was read", 5 * time.Hour, agents.Limit{Percent: 5, Resets: now.Add(-time.Minute)},
			limitView{gauge: gauge{5, 100}, Resets: "at 18:49", Elapsed: 100}, false, false},
	} {
		got := newLimitView("", "", tt.window, tt.limit, now)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
		}
		if got.Near() != tt.near || got.Reached() != tt.reached {
			t.Errorf("%s: near %v, reached %v", tt.name, got.Near(), got.Reached())
		}
	}
}

func TestLimitsInSessionBar(t *testing.T) {
	b := houseBackend()
	if body := get(t, Handler(b), "/ideas/i1").Body.String(); strings.Contains(body, `id="limits"`) {
		t.Error("limits shown though there are none")
	}

	b.limits = agents.Limits{
		FiveHour: &agents.Limit{Percent: 100},
		SevenDay: &agents.Limit{Percent: 38},
		Models:   []agents.ModelLimit{{Model: "Fable", Limit: agents.Limit{Percent: 85}}},
	}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	_, body, _ = strings.Cut(body, `id="limits"`)
	body, _, _ = strings.Cut(body, "<form")
	for _, want := range []string{
		`stroke-dasharray="270 360" class="stroke-red-500"`,   // 5h: 100%
		`stroke-dasharray="102 360" class="stroke-stone-500"`, // 7d: 38%
		"5-hour limit", "Weekly limit, Fable", "85% used",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("limits lack %q", want)
		}
	}
	if n := strings.Count(body, "<svg"); n != 2 {
		t.Errorf("%d rings, want 2", n)
	}
}
