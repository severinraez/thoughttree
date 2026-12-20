package agents

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// What claude 2.1.341 prints for a usage request, shortened.
const limitsLines = `{"type":"system","subtype":"init"}
{"type":"control_response","response":{"subtype":"success","request_id":"limits","response":{"subscription_type":"max","rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":20,"utilization_precise":19.8,"resets_at":"2026-12-10T20:40:00.004784+00:00"},"seven_day":{"utilization":38,"resets_at":"2026-12-10T21:00:00+00:00"},"seven_day_opus":null,"model_scoped":[{"display_name":"Fable","utilization":46,"resets_at":null}]},"behaviors":null}}}
`

func TestReadLimits(t *testing.T) {
	cfg, seen := fake(t, "limits")
	got, err := ReadLimits(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got.FiveHour == nil || got.SevenDay == nil || len(got.Models) != 1 {
		t.Fatalf("limits = %+v", got)
	}
	if want := time.Date(2026, 12, 10, 20, 40, 0, 4784000, time.UTC); got.FiveHour.Percent != 20 || !got.FiveHour.Resets.Equal(want) {
		t.Errorf("five hours = %+v", *got.FiveHour)
	}
	if want := time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC); got.SevenDay.Percent != 38 || !got.SevenDay.Resets.Equal(want) {
		t.Errorf("seven days = %+v", *got.SevenDay)
	}
	if m := got.Models[0]; m.Model != "Fable" || m.Percent != 46 || !m.Resets.IsZero() {
		t.Errorf("model = %+v", m)
	}

	r := seen()
	if r.Stdin != usageRequest {
		t.Errorf("stdin = %q", r.Stdin)
	}
	if r.Dir != cfg.Dir {
		t.Errorf("dir = %q, want %q", r.Dir, cfg.Dir)
	}
	if got := value(t, r.Args, "--input-format"); got != "stream-json" {
		t.Errorf("--input-format %q", got)
	}
	if !slices.Contains(r.Args, "--no-session-persistence") {
		t.Errorf("no --no-session-persistence in %q", r.Args)
	}
}

func TestReadLimitsFails(t *testing.T) {
	for mode, want := range map[string]string{
		"exit":    "unknown option",
		"garbage": "did not answer",
	} {
		cfg, _ := fake(t, mode)
		if _, err := ReadLimits(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want one with %q", mode, err, want)
		}
	}
}

func TestParseLimits(t *testing.T) {
	answer := func(s string) []byte {
		return []byte(`{"type":"control_response","response":{"subtype":"success","response":` + s + `}}`)
	}
	for name, out := range map[string][]byte{
		"API key":   answer(`{"rate_limits_available":false,"rate_limits":null}`),
		"no limits": answer(`{"rate_limits":{"five_hour":null,"seven_day":{"utilization":null,"resets_at":null}}}`),
	} {
		if l, err := parseLimits(out); err != nil || !reflect.DeepEqual(l, Limits{}) {
			t.Errorf("%s: %+v, %v", name, l, err)
		}
	}
	failed := answer(`{"subscription_type":"max","rate_limits_available":true,"rate_limits":null}`)
	if _, err := parseLimits(failed); err == nil || !strings.Contains(err.Error(), "could not fetch") {
		t.Errorf("fetch failed: error %v", err)
	}
	refused := `{"type":"control_response","response":{"subtype":"error","error":"not supported"}}`
	if _, err := parseLimits([]byte(refused)); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("refused: error %v", err)
	}
}
