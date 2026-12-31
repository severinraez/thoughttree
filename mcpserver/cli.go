package mcpserver

import (
	"context"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/app"
	"github.com/severinraez/thoughttree/store"
)

// The user's own CLI sessions connect with a key instead of an agent's token.
// All sessions with a key share it, so what tells them apart is their MCP
// session: the first message after the handshake makes it known to the app
// (App.OpenCLISession), and the end of the MCP session closes it.

// cliKeepAlive is how often the server pings a CLI session. One that was
// killed says no goodbye; it counts as closed after two pings without an
// answer.
const cliKeepAlive = 20 * time.Second

const cliInstructions = "thoughttree holds an idea of the user: a graph of linked memos that its own agents and the user work on. These tools let you read and change it from this session. " +
	"Use them when the user refers to thoughttree, the idea or its memos. Start with get_idea or search_memos. The user sees in thoughttree which memos you opened and changed."

// cliSessions are the CLI sessions connected to a server.
type cliSessions struct {
	a   *app.App
	mu  sync.Mutex
	ids map[*mcp.ServerSession]app.Caller // with the ID the app gave the session
}

// newCLIServer returns the MCP server of the CLI sessions of all ideas.
func newCLIServer(a *app.App) *mcp.Server {
	cs := &cliSessions{a: a, ids: map[*mcp.ServerSession]app.Caller{}}
	s := mcp.NewServer(&mcp.Implementation{Name: "thoughttree", Version: "v1"}, &mcp.ServerOptions{
		Instructions: cliInstructions, KeepAlive: cliKeepAlive, KeepAliveFailureThreshold: 2,
	})
	addQueryTools(s, a)
	addCLITools(s, a)
	addFileTools(s, a)
	s.AddReceivingMiddleware(showSchema(s), cs.middleware)
	return s
}

// middleware makes a session known to the app once it is connected, and puts
// its ID into the caller of its tool calls.
func (cs *cliSessions) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != "notifications/initialized" && method != "tools/call" {
			return next(ctx, method, req)
		}
		ss, _ := req.GetSession().(*mcp.ServerSession)
		extra := req.GetExtra()
		if ss == nil || extra == nil {
			return next(ctx, method, req) // a tool then finds no caller
		}
		c, ok := callerFrom(extra.TokenInfo)
		if !ok {
			return next(ctx, method, req)
		}
		c, err := cs.open(ss, c)
		if err != nil {
			return nil, err
		}
		if method == "tools/call" {
			cs.a.UseCLISession(c)
			extra.TokenInfo = &auth.TokenInfo{UserID: extra.TokenInfo.UserID, Extra: map[string]any{callerKey: c}}
		}
		return next(ctx, method, req)
	}
}

// open returns the caller with the session's ID, and tells the app of the
// session the first time.
func (cs *cliSessions) open(ss *mcp.ServerSession, c app.Caller) (app.Caller, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if known, ok := cs.ids[ss]; ok {
		return known, nil
	}
	client := ""
	if p := ss.InitializeParams(); p != nil && p.ClientInfo != nil {
		client = strings.TrimSpace(p.ClientInfo.Name + " " + p.ClientInfo.Version)
	}
	c, err := cs.a.OpenCLISession(c, client, func() { ss.Close() })
	if err != nil {
		return c, err
	}
	cs.ids[ss] = c
	go func() {
		_ = ss.Wait() // how it ended does not matter
		cs.mu.Lock()
		delete(cs.ids, ss)
		cs.mu.Unlock()
		cs.a.EndCLISession(c)
	}()
	go cs.askDir(ss, c)
	return c, nil
}

// askDir asks a session for the directory it runs in. The question goes over
// a stream that the client opens after the handshake, so it may take a few
// tries.
func (cs *cliSessions) askDir(ss *mcp.ServerSession, c app.Caller) {
	var err error
	for try := range 6 {
		time.Sleep(time.Duration(try) * 300 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var res *mcp.ListRootsResult
		res, err = ss.ListRoots(ctx, nil)
		cancel()
		if err != nil {
			continue
		}
		for _, r := range res.Roots {
			if u, err := url.Parse(r.URI); err == nil && u.Scheme == "file" && u.Path != "" {
				cs.a.SetCLIDir(c, u.Path)
				return
			}
		}
		return // it names none
	}
	log.Printf("mcpserver: CLI session %s: cannot tell its directory: %v", c.AgentID, err)
}

// The memo tools of a CLI session. Its user writes in the CLI, so there is
// often no input to name, and nobody to report to.
type cliCreateMemoInput struct {
	Title     string   `json:"title" jsonschema:"short title"`
	Content   string   `json:"content,omitempty" jsonschema:"concise Markdown"`
	File      string   `json:"content_file,omitempty" jsonschema:"path of a Markdown file on the machine you run on, best absolute, whose text becomes the content, instead of content: for a text that is in a file already, so that you need not type it. You get a command to run"`
	LinkTo    []string `json:"link_to,omitempty" jsonschema:"IDs of memos to link the new memo to; the first is its parent on the canvas"`
	Status    string   `json:"status,omitempty" jsonschema:"what the memo is, if it holds a result: answer, built or waiting for user. The app shows it at the top of the memo"`
	Questions []string `json:"questions,omitempty" jsonschema:"questions for the user, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. What the user answers there goes to thoughttree's own agents, not to you: ask in this session what you need to know yourself"`
	InputIDs  []string `json:"input_ids,omitempty" jsonschema:"IDs of the user's inputs in thoughttree that this is for, as get_memo and get_idea list them; the user sees the change with them. Leave it out if the user asked for it in this session"`
	Changes   []change `json:"changes,omitempty" jsonschema:"required, unless minor is true: what the memo holds, for the user: usually one entry without heading"`
	Minor     bool     `json:"minor,omitempty" jsonschema:"true if it needs no note for the user. Otherwise give changes"`
}

type cliChange struct {
	Status    string   `json:"status,omitempty" jsonschema:"what the memo is now: answer, built or waiting for user; omit to keep it"`
	Questions []string `json:"questions,omitempty" jsonschema:"questions for the user, each as an entry of its own: Markdown, without a number, with its options if it has some. The app numbers them and shows them at the top of the memo, each with a button to reply to it. What the user answers there goes to thoughttree's own agents, not to you. The list replaces the memo's questions. Omit it to keep them; give an empty list to remove them once they are answered"`
	InputIDs  []string `json:"input_ids,omitempty" jsonschema:"IDs of the user's inputs in thoughttree that the change is for, as get_memo and get_idea list them; the user sees the change with them. Leave it out if the user asked for it in this session"`
	Changes   []change `json:"changes,omitempty" jsonschema:"required, unless minor is true: what changed, for the user: an entry for each chapter that matters to them, or one without heading for the whole memo."`
	Minor     bool     `json:"minor,omitempty" jsonschema:"true if the change needs no note for the user: fixing a typo or your own last edit. Otherwise give changes"`
}

func (c cliChange) report() app.MemoReport {
	return report(app.MemoReport{Status: c.Status, Questions: c.Questions}, c.InputIDs, c.Changes, c.Minor)
}

type cliUpdateMemoInput struct {
	MemoID  string  `json:"memo_id" jsonschema:"the memo to change"`
	Version int     `json:"version" jsonschema:"the memo's version your change is based on, as returned by get_memo, create_memo or update_memo"`
	Title   *string `json:"title,omitempty" jsonschema:"new title; omit to keep it"`
	Content *string `json:"content,omitempty" jsonschema:"new Markdown content, replacing the old; omit to keep it"`
	File    string  `json:"content_file,omitempty" jsonschema:"path of a Markdown file on the machine you run on, best absolute, whose text becomes the content, instead of content: for a text that is in a file already, so that you need not type it. You get a command to run"`
	cliChange
}

type cliEditMemoInput struct {
	MemoID string        `json:"memo_id" jsonschema:"the memo to change"`
	Edits  []replacement `json:"edits,omitempty" jsonschema:"replacements in the memo's content, applied in this order, each to the result of the ones before"`
	Tables []tableEdit   `json:"tables,omitempty" jsonschema:"changes to tables by the names of their rows and columns, made in this order after edits"`
	Title  *string       `json:"title,omitempty" jsonschema:"new title; omit to keep it"`
	cliChange
}

const cliChangeDoc = " Say in changes, in a few words, what changed in which chapter: the user sees it in thoughttree. " +
	"For a change that needs no note, such as fixing a typo, set minor instead of changes. A call with neither is refused."

func addCLITools(s *mcp.Server, a *app.App) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolCreateMemo,
		Description: createMemoDoc + createFileDoc + cliChangeDoc,
	}, tool(func(c app.Caller, in cliCreateMemoInput) (createMemoOutput, error) {
		r := report(app.MemoReport{Status: in.Status, Questions: in.Questions}, in.InputIDs, in.Changes, in.Minor)
		if in.File != "" {
			return createFromFile(a, c, in.Title, in.Content, in.File, "", in.LinkTo, r)
		}
		if in.Content == "" {
			return createMemoOutput{}, errNoContent
		}
		m, err := a.CreateMemo(c, in.Title, in.Content, in.LinkTo, r)
		if err != nil {
			return createMemoOutput{}, err
		}
		return createMemoOutput{MemoID: m.ID, Version: m.Version, Warning: a.LinkWarning(c, m)}, nil
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolUpdateMemo,
		Description: updateMemoDoc + updateFileDoc + cliChangeDoc,
	}, tool(func(c app.Caller, in cliUpdateMemoInput) (updateMemoOutput, error) {
		if in.File != "" {
			return updateFromFile(a, c, in.MemoID, in.Version, in.Title, in.Content, in.File, in.report())
		}
		return updateMemo(a, c, in.MemoID, in.Version, in.Title, in.Content, in.report())
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name:        app.ToolEditMemo,
		Description: editMemoDoc + cliChangeDoc,
	}, tool(func(c app.Caller, in cliEditMemoInput) (updateMemoOutput, error) {
		return editMemo(a, c, in.MemoID, in.Title, in.Edits, in.Tables, in.report())
	}))
}

// userID ties an MCP session to the agent, or the key, that opened it.
func userID(c app.Caller) string {
	if c.Role == store.RoleCLI {
		return c.IdeaID + "/cli/" + c.CLIKey
	}
	return c.IdeaID + "/" + c.AgentID
}
