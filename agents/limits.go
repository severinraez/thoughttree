package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"time"
)

// Limits are the usage limits of the subscription claude is logged in with.
// They cover everything the account does, not only the sessions of this
// package. A limit the subscription does not have is nil; with an API key
// there are none at all.
type Limits struct {
	FiveHour *Limit
	SevenDay *Limit
	Models   []ModelLimit // further seven-day limits, each for one model
}

// Limit is how far a usage limit is used up.
type Limit struct {
	Percent float64   // of the limit used
	Resets  time.Time // when the use starts over at zero; zero if claude does not say
}

// ModelLimit is a limit on the use of one model.
type ModelLimit struct {
	Model string // as claude displays it, for example "Opus"
	Limit
}

// usageRequest asks claude for the session's and the account's usage. The
// skipped behaviors are statistics over all transcripts, which take long.
const usageRequest = `{"type":"control_request","request_id":"limits","request":{"subtype":"get_usage","skip_behaviors":true}}` + "\n"

// ReadLimits asks claude for the account's usage limits. It runs claude
// without a prompt, so it uses no tokens and leaves no session behind. Of cfg
// it uses only Command and Dir.
func ReadLimits(ctx context.Context, cfg Config) (Limits, error) {
	command := cfg.Command
	if len(command) == 0 {
		command = []string{"claude"}
	}
	argv := append(append([]string(nil), command[1:]...),
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--no-session-persistence", "--tools", "", "--strict-mcp-config",
		// The user's hooks are meant for sessions, and this is none.
		"--settings", `{"disableAllHooks":true}`)

	cmd := exec.CommandContext(ctx, command[0], argv...)
	cmd.Dir = cfg.Dir
	cmd.Stdin = strings.NewReader(usageRequest)
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return Limits{}, fmt.Errorf("agents: read limits: %w: %s", err, tail(stderr.String(), stdout.String()))
	}
	l, err := parseLimits(stdout.Bytes())
	if err != nil {
		return Limits{}, fmt.Errorf("agents: read limits: %w", err)
	}
	return l, nil
}

// parseLimits finds the answer to usageRequest in claude's output, one JSON
// object per line.
func parseLimits(out []byte) (Limits, error) {
	type limit struct {
		Utilization *float64   `json:"utilization"`
		ResetsAt    *time.Time `json:"resets_at"`
	}
	convert := func(l *limit) *Limit {
		if l == nil || l.Utilization == nil {
			return nil
		}
		v := &Limit{Percent: *l.Utilization}
		if l.ResetsAt != nil {
			v.Resets = *l.ResetsAt
		}
		return v
	}
	for line := range bytes.Lines(out) {
		var msg struct {
			Type     string `json:"type"`
			Response struct {
				Subtype  string `json:"subtype"`
				Error    string `json:"error"`
				Response struct {
					Available  bool `json:"rate_limits_available"`
					RateLimits *struct {
						FiveHour    *limit `json:"five_hour"`
						SevenDay    *limit `json:"seven_day"`
						ModelScoped []struct {
							DisplayName string `json:"display_name"`
							limit
						} `json:"model_scoped"`
					} `json:"rate_limits"`
				} `json:"response"`
			} `json:"response"`
		}
		var head struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &head) != nil || head.Type != "control_response" {
			continue
		}
		if err := json.Unmarshal(line, &msg); err != nil {
			return Limits{}, fmt.Errorf("decode claude's answer: %w", err)
		}
		if msg.Response.Subtype != "success" {
			return Limits{}, fmt.Errorf("claude refused: %s", msg.Response.Error)
		}
		raw := msg.Response.Response.RateLimits
		if raw == nil {
			if msg.Response.Response.Available {
				// The subscription has limits, but claude could not fetch
				// them; the usage endpoint often refuses with 429.
				return Limits{}, errors.New("claude could not fetch them")
			}
			return Limits{}, nil // no subscription
		}
		l := Limits{FiveHour: convert(raw.FiveHour), SevenDay: convert(raw.SevenDay)}
		for _, m := range raw.ModelScoped {
			if v := convert(&m.limit); v != nil {
				l.Models = append(l.Models, ModelLimit{Model: m.DisplayName, Limit: *v})
			}
		}
		return l, nil
	}
	return Limits{}, errors.New("claude did not answer")
}

// parseLimitsEvent reads the limits from a rate_limit_event line, which
// claude prints in a session for the response headers of each API call. They
// have the five-hour and the seven-day limit only, and no model's.
func parseLimitsEvent(line []byte) (Limits, bool) {
	type window struct {
		Utilization *float64 `json:"utilization"` // a fraction, not percent
		ResetsAt    int64    `json:"resetsAt"`    // in Unix seconds
	}
	var msg struct {
		Info struct {
			Windows struct {
				FiveHour *window `json:"five_hour"`
				SevenDay *window `json:"seven_day"`
			} `json:"unifiedWindows"`
		} `json:"rate_limit_info"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return Limits{}, false
	}
	convert := func(w *window) *Limit {
		if w == nil || w.Utilization == nil {
			return nil
		}
		// Rounded to hundredths of a percent: 0.29 times 100 is a little
		// less than 29, and the percentage is cut for display.
		l := &Limit{Percent: math.Round(10000**w.Utilization) / 100}
		if w.ResetsAt > 0 {
			l.Resets = time.Unix(w.ResetsAt, 0)
		}
		return l
	}
	l := Limits{FiveHour: convert(msg.Info.Windows.FiveHour), SevenDay: convert(msg.Info.Windows.SevenDay)}
	return l, l.FiveHour != nil || l.SevenDay != nil
}
