package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// How the runner checks the MCP server. It tries more than once, since a
// tunnel may drop a single connection. Variables, so that tests can shorten
// them.
var (
	checkTries   = 3
	checkPause   = time.Second
	checkTimeout = 10 * time.Second // for one try
)

// checkTransport carries the runner's checks. A variable for the tests too, as
// they can't open ports everywhere.
var checkTransport http.RoundTripper = &http.Transport{DisableKeepAlives: true}

// checkAnswerTimeout is how long the app waits for the runner's answer, which
// takes longer than all its tries.
const checkAnswerTimeout = 45 * time.Second

// initialize is the first request of an MCP client, as claude sends it.
const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"thoughttree-runner","version":"1"}}}`

// errRefused is an answer that another try won't change.
var errRefused = errors.New("refused")

// checkMCP checks from this machine that the MCP server at url answers an
// agent with the given token, by opening an MCP session and ending it again.
func checkMCP(ctx context.Context, url, token string) error {
	var err error
	for try := range checkTries {
		if try > 0 {
			select {
			case <-time.After(checkPause):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err = openMCP(ctx, url, token); err == nil || errors.Is(err, errRefused) {
			return err
		}
	}
	return err
}

func openMCP(ctx context.Context, url, token string) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	client := &http.Client{Transport: checkTransport}
	do := func(method, session string, body io.Reader) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, url, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		return client.Do(req)
	}
	res, err := do(http.MethodPost, "", strings.NewReader(initialize))
	if err != nil {
		return err // names the method and the URL
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("%s: %w the agent's token (%s)", url, errRefused, res.Status)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, res.Status)
	}
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%s: reading the answer: %w", url, err)
	}
	if !bytes.Contains(answer, []byte(`"serverInfo"`)) {
		return fmt.Errorf("%s is not an MCP server: it answered %q", url, truncate(string(answer), 100))
	}
	if session := res.Header.Get("Mcp-Session-Id"); session != "" {
		// Best effort: a session left behind does no harm.
		if end, err := do(http.MethodDelete, session, nil); err == nil {
			end.Body.Close()
		}
	}
	return nil
}

// CheckMCP asks the runner whether an agent there, with the given token, can
// reach the MCP server at url. The error says why not.
func (c *Conn) CheckMCP(ctx context.Context, url, token string) error {
	if err := c.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, checkAnswerTimeout)
	defer cancel()
	id, cl := c.start("c")
	defer c.forget(id)
	if err := c.send(msg{Type: typeCheck, ID: id, URL: url, Token: token}); err != nil {
		return fmt.Errorf("%w: %v", ErrLost, err)
	}
	select {
	case <-cl.signal:
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return fmt.Errorf("the runner did not say whether it reaches %s: %w", url, ctx.Err())
	}
	for _, m := range cl.take() {
		if m.Error != "" {
			return errors.New(m.Error)
		}
	}
	return nil
}

// CheckMCP is Conn.CheckMCP. It brings the runner up if needed.
func (e *Executor) CheckMCP(ctx context.Context, url, token string) error {
	c, err := e.Connect(ctx)
	if err != nil {
		return err
	}
	return c.CheckMCP(ctx, url, token)
}
