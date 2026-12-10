package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Usage is the token usage and cost of one exchange or of a whole session.
// The token fields add up all API calls: an exchange in which claude uses
// tools makes several calls, and each call reads the whole context again.
type Usage struct {
	InputTokens              int
	OutputTokens             int
	CacheCreationInputTokens int
	CacheReadInputTokens     int
	CostUSD                  float64

	// context is the context size of the last API call, when known. See
	// Context.
	context int
}

// Context returns the size of the session's context: the input tokens of
// the last API call (input + cache creation + cache read). When that is not
// known, for example for a Usage built by hand, it returns the sum of the
// input fields, which is the same for an exchange of one API call.
func (u Usage) Context() int {
	if u.context > 0 {
		return u.context
	}
	return u.input()
}

// Total returns all tokens processed: the input fields plus output tokens,
// over all API calls.
func (u Usage) Total() int {
	return u.input() + u.OutputTokens
}

func (u Usage) input() int {
	return u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
}

// add adds the tokens of r to u and makes r the last API call.
func (u *Usage) add(r rawUsage) {
	u.InputTokens += r.InputTokens
	u.OutputTokens += r.OutputTokens
	u.CacheCreationInputTokens += r.CacheCreationInputTokens
	u.CacheReadInputTokens += r.CacheReadInputTokens
	u.context = r.context()
}

// TranscriptPath returns the path of the transcript claude keeps for the
// session with the given ID, started in dir (empty means the current
// directory): <config dir>/projects/<dir with every character other than
// a letter or digit replaced by "-">/<id>.jsonl. The config dir is
// $CLAUDE_CONFIG_DIR, or ~/.claude.
func TranscriptPath(dir, sessionID string) (string, error) {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\`) || sessionID == "." || sessionID == ".." {
		return "", fmt.Errorf("agents: invalid session ID %q", sessionID)
	}
	projects, err := projectsDir()
	if err != nil {
		return "", err
	}
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("agents: %w", err)
	}
	// claude names the folder after its working directory as the OS
	// reports it, with symlinks resolved.
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	name := encodeDir(abs)
	file := sessionID + ".jsonl"
	path := filepath.Join(projects, name, file)

	// claude shortens long names and appends a hash. Find the folder by
	// its prefix rather than recompute the hash.
	const maxName = 200
	if len(name) > maxName {
		if _, err := os.Stat(path); err != nil {
			matches, _ := filepath.Glob(filepath.Join(projects, globEscape(name[:maxName])+"-*", file))
			if len(matches) > 0 {
				return matches[0], nil
			}
		}
	}
	return path, nil
}

// SessionExists reports whether claude has stored a conversation for the
// session with the given ID, started in dir. If claude was stopped right
// after it started, there is none: the transcript is missing or has no message
// yet, and claude refuses to resume it.
func SessionExists(dir, sessionID string) bool {
	path, err := TranscriptPath(dir, sessionID)
	if err != nil {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	br := bufio.NewReader(f)
	for {
		line, err := br.ReadBytes('\n')
		var l transcriptLine
		if json.Unmarshal(line, &l) == nil && l.Type == "user" {
			return true
		}
		if err != nil {
			return false
		}
	}
}

func projectsDir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "projects"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("agents: %w", err)
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

// encodeDir turns a directory path into the folder name claude uses.
func encodeDir(dir string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, dir)
}

func globEscape(s string) string {
	r := strings.NewReplacer(`*`, `\*`, `?`, `\?`, `[`, `\[`, `\`, `\\`)
	return r.Replace(s)
}

// TranscriptUsage returns the token usage of the whole session with the
// given ID, started in dir, by reading its transcript (see TranscriptPath).
// It sums message.usage over the assistant messages, counting each
// message.id once; claude writes one line per content block, each with the
// message's usage. CostUSD is the session's cumulative cost as claude last
// recorded it. A forked session's transcript starts with a copy of the
// original's messages, so they are counted too. Reading the transcript does
// not change the session.
func TranscriptUsage(dir, sessionID string) (Usage, error) {
	path, err := TranscriptPath(dir, sessionID)
	if err != nil {
		return Usage{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Usage{}, fmt.Errorf("agents: transcript: %w", err)
	}
	defer f.Close()
	u, err := transcriptUsage(f)
	if err != nil {
		return Usage{}, fmt.Errorf("agents: transcript %s: %w", path, err)
	}
	return u, nil
}

// transcriptLine holds the parts of a transcript line that TranscriptUsage
// needs.
type transcriptLine struct {
	Type    string `json:"type"`
	Message struct {
		ID    string    `json:"id"`
		Usage *rawUsage `json:"usage"`
	} `json:"message"`
	TotalCostUSD float64 `json:"totalCostUSD"`
}

func transcriptUsage(r io.Reader) (Usage, error) {
	// Lines can be megabytes long (tool results, prompt snapshots), so
	// read them whole instead of using a bufio.Scanner with a size limit.
	br := bufio.NewReader(r)
	seen := map[string]rawUsage{}
	var order []string
	var cost float64
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 && (bytes.Contains(line, []byte(`"usage"`)) || bytes.Contains(line, []byte(`"cost-state"`))) {
			var l transcriptLine
			if json.Unmarshal(line, &l) == nil {
				switch {
				case l.Type == "assistant" && l.Message.ID != "" && l.Message.Usage != nil:
					if _, ok := seen[l.Message.ID]; !ok {
						order = append(order, l.Message.ID)
					}
					seen[l.Message.ID] = *l.Message.Usage
				case l.Type == "cost-state":
					cost = l.TotalCostUSD
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Usage{}, err
		}
	}
	u := Usage{CostUSD: cost}
	for _, id := range order {
		u.add(seen[id])
	}
	return u, nil
}
