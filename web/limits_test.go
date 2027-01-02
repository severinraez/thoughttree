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
	if body := get(t, Handler(b), "/ideas/i1").Body.String(); strings.Contains(body, `id="limits`) {
		t.Error("limits shown though there are none")
	}

	b.limits = agents.Limits{
		FiveHour: &agents.Limit{Percent: 100},
		SevenDay: &agents.Limit{Percent: 38},
		Models:   []agents.ModelLimit{{Model: "Fable", Limit: agents.Limit{Percent: 85}}},
	}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	_, body, _ = strings.Cut(body, `id="limits"`)
	body, _, _ = strings.Cut(body, `id="canvas-tools"`)
	for _, want := range []string{
		`bg-red-500" style="height: 100%"`,  // 5h
		`bg-stone-500" style="height: 38%"`, // 7d
		"5-hour limit", "Weekly limit, Fable", "85% used",
		`id="rate-details"`, // in the same panel
	} {
		if !strings.Contains(body, want) {
			t.Errorf("limits lack %q", want)
		}
	}
	if n := strings.Count(body, `style="height: `); n != 2 {
		t.Errorf("%d lines, want 2", n)
	}
	if strings.Contains(body, "Outdated") {
		t.Error("a fresh reading shown as outdated")
	}

	b.limitsRead = time.Now().Add(-12*time.Minute - time.Second)
	body = get(t, Handler(b), "/ideas/i1").Body.String()
	_, body, _ = strings.Cut(body, `id="limits"`)
	body, _, _ = strings.Cut(body, "<form")
	for _, want := range []string{"opacity-40", ">12 min ago<", "Outdated: read 12 min ago, at "} {
		if !strings.Contains(body, want) {
			t.Errorf("outdated limits lack %q", want)
		}
	}
}

func TestLimitsAge(t *testing.T) {
	now := time.Date(2026, 12, 10, 18, 50, 0, 0, time.UTC)
	for age, want := range map[time.Duration]string{
		9 * time.Minute:  "",
		10 * time.Minute: "10 min",
		59 * time.Minute: "59 min",
		3 * time.Hour:    "3 h",
		47 * time.Hour:   "47 h",
		72 * time.Hour:   "3 days",
	} {
		v := newLimitsView(agents.Limits{}, now.Add(-age), now)
		if v.Age != want || v.Stale != (want != "") {
			t.Errorf("%v old: age %q, stale %v; want %q", age, v.Age, v.Stale, want)
		}
	}
	if v := newLimitsView(agents.Limits{}, time.Time{}, now); v.Stale {
		t.Error("never read: stale")
	}
}
