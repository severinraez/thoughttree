package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// toolDocs returns the tools of a server as an agent sees them, by name.
func toolDocs(s *mcp.Server) []store.ToolDoc {
	tools, err := listTools(context.Background(), s)
	if err != nil {
		panic(err) // the connection is within the process
	}
	var docs []store.ToolDoc
	for _, t := range tools {
		in, err := json.Marshal(t.InputSchema)
		if err != nil {
			panic(err) // it came as JSON
		}
		docs = append(docs, store.ToolDoc{Name: t.Name, Description: t.Description, Input: in})
	}
	slices.SortFunc(docs, func(x, y store.ToolDoc) int { return strings.Compare(x.Name, y.Name) })
	return docs
}

// controlDocs returns the tools of a control agent. It leaves out the runner
// choices of spawn_agent: they are the user's settings, not part of the app,
// and the app tells the control agent when they change.
func controlDocs(a *app.App) []store.ToolDoc {
	s := newServer(a, store.RoleControl)
	addSpawnTool(s, a, nil, "")
	return toolDocs(s)
}

// listTools asks s for its tools like a client.
func listTools(ctx context.Context, s *mcp.Server) ([]*mcp.Tool, error) {
	ct, st := mcp.NewInMemoryTransports()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		return nil, err
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "thoughttree", Version: "v1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return nil, err
	}
	defer cs.Close()
	var tools []*mcp.Tool
	for t, err := range cs.Tools(ctx, nil) {
		if err != nil {
			return nil, err
		}
		tools = append(tools, t)
	}
	return tools, nil
}

// invalidArguments starts the SDK's error for a call that does not fit the
// tool's schema.
const invalidArguments = `validating "arguments"`

// showSchema adds the tool's fields to the error for a call that does not fit
// them: an agent whose session began before an update of the app sees the old
// fields, and could only guess.
func showSchema(s *mcp.Server) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			call, ok := req.(*mcp.CallToolRequest)
			r, isCall := res.(*mcp.CallToolResult)
			if err != nil || !ok || !isCall || r == nil || !r.IsError || len(r.Content) == 0 {
				return res, err
			}
			text, ok := r.Content[0].(*mcp.TextContent)
			if !ok || !strings.HasPrefix(text.Text, invalidArguments) {
				return res, err
			}
			docs := toolDocs(s)
			i := slices.IndexFunc(docs, func(d store.ToolDoc) bool { return d.Name == call.Params.Name })
			if i < 0 {
				return res, err
			}
			r.Content = append(r.Content, &mcp.TextContent{Text: "Nothing was done. The description of the tool that you see may be out of date. These are its fields now, as a JSON schema:\n" + string(docs[i].Input)})
			return r, nil
		}
	}
}
