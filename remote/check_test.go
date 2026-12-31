package remote

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// roundTripper answers requests without a network.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The runner makes the check: the app gets its outcome over the connection.
func TestCheckMCP(t *testing.T) {
	const url, token = "http://127.0.0.1:8080/mcp", "secret"
	down := errors.New("connect: connection refused")
	for _, tt := range []struct {
		name   string
		fails  int // so many requests get no answer
		status int
		body   string
		want   string // in the error; empty: it works
		tries  int
	}{
		{"works", 0, 200, `{"result":{"serverInfo":{}}}`, "", 1},
		{"one connection dropped", 1, 200, `{"result":{"serverInfo":{}}}`, "", 2},
		{"down", 9, 200, "", "connection refused", 3},
		{"unknown token", 0, 401, "", "refused the agent's token", 1},
		{"bad gateway", 0, 502, "", "502", 3},
		{"something else", 0, 200, "<html>hello", "is not an MCP server", 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tries, ended := 0, 0
			oldTransport, oldPause := checkTransport, checkPause
			t.Cleanup(func() { checkTransport, checkPause = oldTransport, oldPause })
			checkPause = time.Millisecond
			checkTransport = roundTripper(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != url || r.Header.Get("Authorization") != "Bearer "+token {
					t.Errorf("request to %s with %q", r.URL, r.Header.Get("Authorization"))
				}
				if r.Method == http.MethodDelete {
					if r.Header.Get("Mcp-Session-Id") == "s1" {
						ended++
					}
					return httptest.NewRecorder().Result(), nil
				}
				tries++
				if tries <= tt.fails {
					return nil, down
				}
				w := httptest.NewRecorder()
				w.Header().Set("Mcp-Session-Id", "s1")
				w.WriteHeader(tt.status)
				w.WriteString(tt.body)
				return w.Result(), nil
			})
			c, _ := connect(t, nil, 0)
			err := c.CheckMCP(context.Background(), url, token)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if tries != tt.tries {
				t.Errorf("%d tries, want %d", tries, tt.tries)
			}
			if tt.want == "" && ended != 1 {
				t.Errorf("ended the session %d times", ended)
			}
			if c.running() != 0 {
				t.Error("the check is still registered")
			}
		})
	}
}
