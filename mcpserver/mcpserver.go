// Package mcpserver serves thoughttree's MCP server over HTTP. Every agent
// connects to it with its own bearer token; the token decides the agent, its
// idea, and which tools it sees. The tools call the app. The user's own CLI
// sessions connect with a key instead, see cli.go.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// callerKey is the key of the app.Caller in auth.TokenInfo.Extra.
const callerKey = "caller"

// Handler returns the HTTP handler of the MCP server (streamable HTTP).
// Requests without a known bearer token get 401. Subagents get a server
// with only the query tools and the memo tools, so they do not even see the
// control tools. So do the user's CLI sessions.
//
// It serves /mcp and, below it, /mcp/files/{code}, where agents send and
// fetch files with a one-time code instead of their token.
func Handler(a *app.App) http.Handler {
	control := &controlServers{a: a, ideas: map[string]*ideaServer{}}
	subagent := newServer(a, store.RoleSubagent)
	cli := newCLIServer(a)
	docs := map[string][]store.ToolDoc{store.RoleSubagent: toolDocs(subagent), store.RoleControl: controlDocs(a)}
	a.SetToolDocs(func(role string) []store.ToolDoc { return docs[role] })
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		c, ok := callerFrom(auth.TokenInfoFromContext(r.Context()))
		if !ok {
			return nil
		}
		switch c.Role {
		case store.RoleControl:
			return control.get(c.IdeaID)
		case store.RoleCLI:
			return cli
		}
		return subagent
	}, nil)
	verify := func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		c, ok := a.Authenticate(token)
		if !ok {
			return nil, fmt.Errorf("unknown token: %w", auth.ErrInvalidToken)
		}
		return &auth.TokenInfo{UserID: userID(c), Extra: map[string]any{callerKey: c}}, nil
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(h))
	mux.HandleFunc("GET /mcp/files/{code}", download(a))
	mux.HandleFunc("PUT /mcp/files/{code}", upload(a))
	return mux
}

// toolUseKey is where claude puts its ID of a tool call into the request's
// _meta. claude's docs don't mention it; without it, a helper's changes to
// memos count as its agent's.
const toolUseKey = "claudecode/toolUseId"

func callerFrom(ti *auth.TokenInfo) (app.Caller, bool) {
	if ti == nil {
		return app.Caller{}, false
	}
	c, ok := ti.Extra[callerKey].(app.Caller)
	return c, ok
}

// caller returns the agent that made a tool call.
func caller(req *mcp.CallToolRequest) (app.Caller, error) {
	if req.Extra != nil {
		if c, ok := callerFrom(req.Extra.TokenInfo); ok {
			if req.Params != nil {
				c.ToolUse, _ = req.Params.Meta[toolUseKey].(string)
			}
			return c, nil
		}
	}
	return app.Caller{}, errors.New("unauthenticated")
}

// newServer returns an MCP server with the tools of the role.
func newServer(a *app.App, role string) *mcp.Server {
	instructions := "thoughttree holds the idea you work on: a graph of linked memos. Use these tools to read and change it."
	if role == store.RoleControl {
		instructions = "thoughttree holds the idea you coordinate: a graph of linked memos. Use these tools to read and change it, and to delegate work to subagents."
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "thoughttree", Version: "v1"}, &mcp.ServerOptions{Instructions: instructions})
	addQueryTools(s, a)
	if role == store.RoleControl {
		addControlTools(s, a)
	} else {
		addSubagentTools(s, a)
	}
	s.AddReceivingMiddleware(showSchema(s))
	return s
}

// controlServers holds a control agent server per idea: spawn_agent's runner
// parameter lists the runners the idea allows. The servers are made when a
// control agent of the idea first connects, and spawn_agent is replaced when
// the idea's runners have changed since. A control
// agent that is resumed still sees the old choices, as claude keeps the tools
// a session started with: the app tells it of the change in a note.
type controlServers struct {
	a     *app.App
	mu    sync.Mutex
	ideas map[string]*ideaServer
}

type ideaServer struct {
	s       *mcp.Server
	runners string // the runner choices spawn_agent was added with
}

func (cs *controlServers) get(ideaID string) *mcp.Server {
	var allowed []string
	var def, key string
	if cs.a.MultiRunner() {
		var err error
		if allowed, def, err = cs.a.IdeaRunners(ideaID); err == nil {
			key = strings.Join(allowed, ",") + "|" + def
		}
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	is := cs.ideas[ideaID]
	if is == nil {
		is = &ideaServer{s: newServer(cs.a, store.RoleControl)}
		addSpawnTool(is.s, cs.a, allowed, def)
		is.runners = key
		cs.ideas[ideaID] = is
	} else if is.runners != key {
		addSpawnTool(is.s, cs.a, allowed, def)
		is.runners = key
	}
	return is.s
}

// tool wraps a handler that needs the caller.
func tool[In, Out any](f func(c app.Caller, in In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(_ context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		c, err := caller(req)
		if err != nil {
			var zero Out
			return nil, zero, err
		}
		out, err := f(c, in)
		return nil, out, err
	}
}

// okTool wraps a handler without output; it answers with a short text.
func okTool[In any](f func(c app.Caller, in In) (string, error)) mcp.ToolHandlerFor[In, any] {
	return func(_ context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		c, err := caller(req)
		if err != nil {
			return nil, nil, err
		}
		text, err := f(c, in)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	}
}
