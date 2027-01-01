// Package web serves thoughttree's web UI: server-rendered HTML templates and
// static files, both embedded in the binary. It talks to the rest of the app
// only through the Backend interface.
package web

//go:generate ../scripts/tailwindcss -i input.css -o static/app.css --minify
//go:generate ../scripts/tsc --project tsconfig.json

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Backend is what the web UI needs from the app. *app.App satisfies it.
type Backend interface {
	Ideas() ([]store.Idea, error)
	Idea(id string) (store.Idea, error)
	// CanvasMemos returns all memos, with the user memos.
	CanvasMemos(ideaID string) ([]store.Memo, error)
	UserMemo(ideaID, memoID string) (store.UserMemo, error)
	FreePlace(ideaID string, p store.Position) (store.Position, error)      // for a new memo, near p
	CreateUserMemo(ideaID string, p store.Position) (store.UserMemo, error) // near p
	// SaveUserMemo returns an error wrapping store.ErrConflict if version is
	// no longer the memo's.
	SaveUserMemo(ideaID, memoID string, version int, title, content string) (store.UserMemo, error)
	AddUpload(ideaID string, f store.Attachment) (url string, err error) // an image if it has no name
	Layout(ideaID string) (store.Layout, error)
	Unread(ideaID string) (store.Unread, error)         // the agents' changes the user has not seen
	Activities(ideaID string) ([]store.Activity, error) // what agents did to memos, the oldest first
	Reads(ideaID string) ([]store.MemoRead, error)      // which agents opened which memos, the oldest first
	InputProgress(ideaID string) ([]store.InputProgress, error)
	Agents(ideaID string) ([]store.AgentRecord, error)
	ContextBudget(role string) int      // in tokens
	Limits() (agents.Limits, time.Time) // of the user's account, empty if there are none, and when they were read; zero if never
	Calls(ideaID string) []agents.Call  // the model calls of all agents that ended in the last hour
	// IdeaRunners returns the runners the idea's subagents may run on, in
	// the configuration's order, and the default; empty if it is not
	// configured.
	IdeaRunners(ideaID string) (allowed []string, def string, err error)
	RunnerConfig() *runners.Config // the configured runners; host only without a runners.json
	// StartIdeaWithRunners creates an idea and sends the text, which is
	// Markdown, to a new control agent. The text refers to the files that
	// come with it by their keys in files, which the app replaces by the
	// files' URLs. The idea allows the runners in r, by the rules of
	// SetIdeaRunners; a zero r means what runners.json gives new ideas.
	StartIdeaWithRunners(text string, files map[string]store.Attachment, r store.IdeaRunners) (store.Idea, error)
	// RunnerStatus returns a configured runner's state; host has none.
	RunnerStatus(name string) runners.Status
	// SetIdeaRunners sets the runners an idea's subagents may run on and
	// the default. At least one must be allowed, the default among them, and
	// only configured runners may be added. Errors for broken rules wrap
	// store.ErrRunnerNotAllowed.
	SetIdeaRunners(ideaID string, allowed []string, def string) error
	// RenameIdea gives an idea another title. An empty one returns
	// store.ErrIdeaTitle.
	RenameIdea(ideaID, title string) error
	// SetIdeaInstructions sets the user's instructions for the idea's
	// control agent, Markdown; empty removes them.
	SetIdeaInstructions(ideaID, md string) error
	// SetSubagentInstructions replaces the user's instructions for
	// subagents with in's ID, or adds them if it has none. They need a text
	// (store.ErrNoInstructions) and at least one runner, or All; broken
	// rules about runners wrap store.ErrRunnerNotAllowed.
	SetSubagentInstructions(ideaID string, in store.SubagentInstructions) error
	DeleteSubagentInstructions(ideaID, id string) error
	// QuickReplies returns the texts the user can send on a memo with a
	// click; they are the same for all ideas. SetQuickReplies sets them, and
	// leaves out empty ones and repetitions.
	QuickReplies() ([]string, error)
	SetQuickReplies(replies []string) error
	// Wallpapers returns the images to show behind the memos, and the choice
	// among them; they are the same for all ideas. AddWallpaper adds one, with
	// the name of the user's file, and chooses it. It returns
	// store.ErrWallpaperType or store.ErrWallpaperSize if it refuses the
	// image. SetWallpaper chooses one, "" for the dots, and how much it is
	// brightened or, if negative, darkened, in percent. RepeatWallpaper sets whether one is repeated at its
	// own size or fills the window.
	Wallpapers() (store.Wallpapers, error)
	AddWallpaper(title string, data []byte) error
	SetWallpaper(name string, brightness int) error
	RepeatWallpaper(name string, on bool) error
	DeleteWallpaper(name string) error
	WallpaperImage(name string) (store.Image, error)
	// IdeaEffort returns the effort levels of the idea's control agent and of
	// its subagents for which none was chosen.
	IdeaEffort(ideaID string) (store.IdeaEffort, error)
	// SetIdeaEffort sets one of them, by the agents' role. It applies from
	// each agent's next turn.
	SetIdeaEffort(ideaID, role, level string) error
	// SetAgentEffort sets the level of one agent; empty means the idea's. For
	// a control agent, it sets the idea's.
	SetAgentEffort(ideaID, agentID, level string) error
	// InputWith sends a message on a memo, or on the idea if memoID is "",
	// with the user's choices: "Hand over first" (on the idea, the control
	// agent hands over to a new one for it first; on a memo, it is asked to
	// have the agent that continues on it hand over first) and the runner.
	// Text and images are as for StartIdeaWithRunners. A runner the idea does not allow
	// gives an error that wraps store.ErrRunnerNotAllowed.
	InputWith(ideaID, memoID, target, text string, files map[string]store.Attachment, o store.InputOptions) error
	Image(ideaID, name string) (store.Image, error)
	File(ideaID, name string) ([]byte, error)
	FileInfo(ideaID, name string) (store.FileInfo, error)
	CancelAgent(ideaID, agentID string) error
	// HandOver asks an agent to write its handover memo: an idle one at
	// once, a running one after its current turn. A subagent then continues
	// in a fresh session; a control agent hands over to a new one.
	HandOver(ideaID, agentID string) error
	// CLISessions returns the user's own CLI sessions that are connected to
	// the idea, or were and touched a memo, the oldest first.
	CLISessions(ideaID string) ([]store.CLISession, error)
	RenameCLISession(ideaID, id, name string) error // "" for the name of its key
	RemoveCLISession(ideaID, id string) error       // a closed one; id "" for all closed ones
	// AddCLIKey makes a key for CLI sessions and returns the command, with
	// the key in it, that connects a directory.
	AddCLIKey(ideaID, name string) (command string, err error)
	RenameCLIKey(ideaID, keyID, name string) error // its sessions go by it
	RevokeCLIKey(ideaID, keyID string) error       // closes the sessions that use it
	// ResetAgents starts a reset of the idea's agents: those working finish
	// their turn, then all are archived and the next input starts a new
	// control agent. The idea takes no input meanwhile.
	ResetAgents(ideaID string) error
	// Resetting reports whether the idea's agents are being reset, and how
	// many agents (working or suspended) the reset waits for.
	Resetting(ideaID string) (waiting int, ok bool)
	// PruneAgents drops the idea's idle agents at once: those with nothing to
	// do, except the last control agent. The control agent is told.
	PruneAgents(ideaID string) error
	// PruneAgent drops one idle agent of the idea at once, as PruneAgents does.
	PruneAgent(ideaID, agentID string) error
	// Prunable returns the IDs of the agents PruneAgents would drop.
	Prunable(ideaID string) []string
	// ForceCancelAgent ends an agent at once during a reset, telling nobody.
	ForceCancelAgent(ideaID, agentID string) error
	ResumeAgents(ideaID, agentID string) error  // agentID "" for all suspended agents that can be resumed
	LeaveStopped(ideaID, agentID string) error  // agentID "" for all suspended agents
	CannotResume(ideaID, agentID string) string // why a suspended agent cannot be resumed now; "" if it can
	MoveMemo(ideaID, memoID string, p store.Position) error
	ResizeMemo(ideaID, memoID string, size store.Size) error
	SeeMemo(ideaID, memoID string, version int) error
	ArchiveMemo(ideaID, memoID string) error   // it cannot be changed until it is unarchived
	UnarchiveMemo(ideaID, memoID string) error // back on the canvas, placed like a new memo
	Link(ideaID, a, b string) error            // the user links two memos; told to the control agent later
	Unlink(ideaID, a, b string) error          // the user removes a link; told to the control agent later
	Bookmarks(ideaID string) ([]string, error) // the memos the user bookmarked
	BookmarkMemo(ideaID, memoID string, on bool) error
	Looks(ideaID string) ([]string, error) // the memos the user marked as "have a look"
	MarkLook(ideaID, memoID string, on bool) error
	Highlights(ideaID string) (store.Highlights, error) // what the user highlighted in the memos
	ChangeHighlights(ideaID, memoID string, add *store.Highlight, remove []string) error
	DeleteFile(ideaID, name string) error // the user deletes an attached file; told to the control agent later
	// ResetLayout drops all sizes and places all memos automatically: groups
	// with bookmarked ones first, then the last updated. heights has the heights
	// of the cards without a set size, by memo ID, as far as they are known.
	// columns is how many columns of cards fit into the window; 0 if unknown.
	// With keepSizes the memos keep their sizes, and the order of those linked
	// to each other. It returns the layout before, or nil if that was the same.
	ResetLayout(ideaID string, keepSizes bool, columns int, heights map[string]int) (before store.Layout, err error)
	// SetLayout goes back to a layout that ResetLayout returned. Memos that are
	// not in it are placed like new ones.
	SetLayout(ideaID string, l store.Layout) error
	Subscribe(ideaID string) (events <-chan struct{}, cancel func())
	// Transcript returns what happened in the agent's session from offset on,
	// the entry being written (nil if none) and the offset to continue from.
	Transcript(ideaID, agentID string, offset int64) (entries []store.TranscriptEntry, partial *store.TranscriptEntry, next int64, err error)
	// SubscribeTranscript tells of changes to the agent's transcript, its
	// helpers and their transcripts, and its commands in the background.
	SubscribeTranscript(ideaID, agentID string) (events <-chan struct{}, cancel func())
	// BackgroundCommands returns the commands an agent has running in the
	// background, the oldest first, without its helpers.
	BackgroundCommands(ideaID, agentID string) ([]agents.Task, error)
	// Helpers returns the helpers of an agent, which it started inside its
	// session, the oldest first.
	Helpers(ideaID, agentID string) ([]store.HelperRecord, error)
	// HelperTranscript is Transcript for a helper; no entry is ever half written.
	HelperTranscript(ideaID, agentID, helperID string, offset int64) (entries []store.TranscriptEntry, next int64, err error)
	// StopHelper stops a helper; its agent goes on and is told.
	StopHelper(ideaID, agentID, helperID string) error
	// IdeaRunnerStates returns the runners the idea's agent bar lists in
	// its legend, with their state; none if only host is configured.
	IdeaRunnerStates(ideaID string) ([]runners.IdeaRunner, error)
	// StopRunner ends the connection to a runner, failing the agents
	// running on it, and runs its stop command; it returns once that is
	// done. runners.ErrNoSuchRunner for host or an unknown runner.
	StopRunner(name string) error
}

// heartbeat is how often the event stream sends a comment to keep the
// connection open through proxies.
const heartbeat = 25 * time.Second

// server holds what the handlers share.
type server struct {
	b    Backend
	tmpl *template.Template
	now  func() time.Time
}

// An Option changes how Handler serves the web UI.
type Option func(*options)

type options struct {
	label string
}

// WithLabel marks every page with label, in the browser tab's title and in
// the header, so that a test instance can be told apart from the real one.
// An empty label leaves the pages unmarked.
func WithLabel(label string) Option {
	return func(o *options) { o.label = label }
}

// Handler returns the web UI's HTTP handler, which serves these routes:
//
//	GET  /                                 redirect to the newest idea, or to the new-idea page
//	GET  /ideas/new                        the new-idea page
//	POST /ideas                            start an idea (form field "text", and files: see readMessage;
//	                                       with "runners" set, the fields "allowed" and "default" too)
//	GET  /ideas/{id}                       an idea's memos and agents
//	POST /ideas/{id}/inputs                add input (form fields "memo", "target", "text", "handover", "runner", and files;
//	                                       on the idea also "adds_to", the input it adds to, or "x" and "y", where its new memo goes)
//	GET  /ideas/{id}/free-place            where a new memo near "x" and "y" (pixels on the canvas) finds room, as JSON
//	GET  /ideas/{id}/images/{name}         an image of the idea
//	GET  /ideas/{id}/files/{name}          an attached file: text is shown, others are downloaded
//	POST /ideas/{id}/files/{name}/delete   delete an attached file
//	POST /ideas/{id}/uploads               add an image or a file for a user memo (form file "image" or "file"); answers with its URL
//	POST /ideas/{id}/preview               the HTML of a Markdown text (form field "text")
//	POST /ideas/{id}/user-memos            add an empty user memo (form fields "x", "y": pixels on the canvas); answers with its ID
//	GET  /ideas/{id}/user-memos/{memo}     a user memo's version, title and content, as JSON
//	POST /ideas/{id}/user-memos/{memo}     change them (form fields with these names); 412 with the memo if it is at another version
//	GET  /ideas/{id}/memos/{memo}/markdown a memo's title and content as Markdown, to copy
//	POST /ideas/{id}/memos/{memo}/position move a memo (form fields "x", "y": pixels on the canvas)
//	POST /ideas/{id}/memos/{memo}/size     resize a memo (form fields "w", "h": pixels on the canvas)
//	POST /ideas/{id}/memos/{memo}/seen     mark a memo as seen (form field "version")
//	POST /ideas/{id}/memos/{memo}/archive  archive a memo
//	POST /ideas/{id}/memos/{memo}/unarchive  restore an archived memo
//	POST /ideas/{id}/memos/{memo}/bookmark bookmark a memo (form field "on": "true", or "false" to remove the bookmark)
//	POST /ideas/{id}/memos/{memo}/look     mark a memo as "have a look" (form field "on", as for bookmark)
//	POST /ideas/{id}/memos/{memo}/link     link a memo to another (form field "to": its ID)
//	POST /ideas/{id}/memos/{memo}/unlink   remove the link to another memo (form field "to")
//	POST /ideas/{id}/settings/title        rename the idea (form field "title")
//	POST /ideas/{id}/settings/runners      set the allowed runners (form fields "allowed", one each, and "default")
//	POST /ideas/{id}/settings/instructions set the instructions (form field "text", Markdown)
//	POST /ideas/{id}/settings/effort       set the effort of the control agent or the subagents (form fields "role", "effort")
//	GET  /wallpapers/{name}                the image of a wallpaper
//	POST /settings/wallpaper               choose the wallpaper (form fields "name", empty for the dots, and "brightness", in percent, negative to darken it)
//	POST /settings/wallpapers              add a wallpaper and choose it (form field "image")
//	POST /settings/wallpapers/{name}/repeat repeat a wallpaper, or fill the window with it (form field "repeat", "true" or "false")
//	POST /settings/wallpapers/{name}/delete delete a wallpaper
//	POST /ideas/{id}/settings/cli          make a key for CLI sessions (form field "name"); answers with the command to use it, as text
//	POST /ideas/{id}/settings/cli/{key}/rename name a key for CLI sessions (form field "name")
//	POST /ideas/{id}/settings/cli/{key}/revoke revoke a key for CLI sessions
//	GET  /ideas/{id}/cli/{session}         server-sent events with a CLI session's tooltip
//	POST /ideas/{id}/cli/{session}/rename  name a CLI session (form field "name")
//	POST /ideas/{id}/cli/{session}/remove  remove a closed CLI session
//	POST /ideas/{id}/cli/remove            remove all closed CLI sessions
//	POST /ideas/{id}/layout/reset          place all memos automatically, dropping their sizes unless there is a form field "keep-sizes"; answers with the layout before, as JSON
//	POST /ideas/{id}/layout                go back to such a layout (form field "layout", JSON)
//	POST /ideas/{id}/agents/{agent}/cancel cancel an agent
//	POST /ideas/{id}/agents/{agent}/force-cancel end an agent at once during a reset
//	POST /ideas/{id}/agents/{agent}/effort set an agent's effort (form field "effort", empty for the idea's)
//	POST /ideas/{id}/agents/reset          reset the idea's agents
//	POST /ideas/{id}/agents/{agent}/resume let a suspended agent continue
//	POST /ideas/{id}/agents/{agent}/leave  leave a suspended agent stopped
//	POST /ideas/{id}/suspended/resume      let all suspended agents continue
//	POST /ideas/{id}/suspended/leave       leave all suspended agents stopped
//	POST /ideas/{id}/runners/{runner}/stop stop a runner (the page asks the user first)
//	GET  /ideas/{id}/agents/{agent}/transcript server-sent events with the agent's transcript
//	GET  /ideas/{id}/agents/{agent}/helpers/{helper}/transcript the same for a helper of the agent
//	POST /ideas/{id}/agents/{agent}/helpers/{helper}/stop stop a helper
//	GET  /ideas/{id}/events                server-sent events, one "change" per update
//	GET  /static/                          stylesheet and scripts
func Handler(b Backend, opts ...Option) http.Handler {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	label := template.FuncMap{"label": func() string { return o.label }}
	s := &server{
		b:    b,
		tmpl: template.Must(template.New("").Funcs(funcs).Funcs(label).ParseFS(templateFS, "templates/*.html")),
		now:  time.Now,
	}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // cannot happen: the directory is embedded
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	// Mermaid is large and asked for with its version (see diagram.ts), so
	// browsers may keep it.
	mux.Handle("GET /static/mermaid/", http.StripPrefix("/static/", immutable(http.FileServerFS(static))))
	mux.HandleFunc("GET /{$}", s.root)
	mux.HandleFunc("GET /ideas/new", s.newIdea)
	mux.HandleFunc("POST /ideas", s.startIdea)
	mux.HandleFunc("GET /ideas/{id}", s.idea)
	mux.HandleFunc("POST /ideas/{id}/inputs", s.input)
	mux.HandleFunc("GET /ideas/{id}/free-place", s.freePlace)
	mux.HandleFunc("GET /ideas/{id}/images/{name}", s.image)
	mux.HandleFunc("GET /ideas/{id}/files/{name}", s.file)
	mux.HandleFunc("POST /ideas/{id}/files/{name}/delete", s.deleteFile)
	mux.HandleFunc("POST /ideas/{id}/uploads", s.upload)
	mux.HandleFunc("POST /ideas/{id}/preview", s.preview)
	mux.HandleFunc("POST /ideas/{id}/user-memos", s.createUserMemo)
	mux.HandleFunc("GET /ideas/{id}/user-memos/{memo}", s.userMemo)
	mux.HandleFunc("POST /ideas/{id}/user-memos/{memo}", s.saveUserMemo)
	mux.HandleFunc("GET /ideas/{id}/memos/{memo}/markdown", s.markdown)
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/position", s.move)
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/size", s.resize)
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/seen", s.see)
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/archive", s.archive)
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/unarchive", s.unarchive)
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/bookmark", s.mark(b.BookmarkMemo))
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/look", s.mark(b.MarkLook))
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/highlights", s.highlight)
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/link", s.link(b.Link))
	mux.HandleFunc("POST /ideas/{id}/memos/{memo}/unlink", s.link(b.Unlink))
	mux.HandleFunc("POST /ideas/{id}/settings/title", s.renameIdea)
	mux.HandleFunc("POST /ideas/{id}/settings/runners", s.setRunners)
	mux.HandleFunc("POST /ideas/{id}/settings/instructions", s.setInstructions)
	mux.HandleFunc("POST /ideas/{id}/settings/subagent-instructions", s.setSubagentInstructions)
	mux.HandleFunc("POST /ideas/{id}/settings/subagent-instructions/{card}", s.setSubagentInstructions)
	mux.HandleFunc("POST /ideas/{id}/settings/subagent-instructions/{card}/delete", s.deleteSubagentInstructions)
	mux.HandleFunc("POST /ideas/{id}/settings/effort", s.setEffort)
	mux.HandleFunc("POST /settings/quick-replies", s.setQuickReplies)
	mux.HandleFunc("GET /wallpapers/{name}", s.wallpaper)
	mux.HandleFunc("POST /settings/wallpaper", s.setWallpaper)
	mux.HandleFunc("POST /settings/wallpapers", s.addWallpaper)
	mux.HandleFunc("POST /settings/wallpapers/{name}/repeat", s.repeatWallpaper)
	mux.HandleFunc("POST /settings/wallpapers/{name}/delete", s.deleteWallpaper)
	mux.HandleFunc("POST /ideas/{id}/settings/cli", s.addCLIKey)
	mux.HandleFunc("POST /ideas/{id}/settings/cli/{key}/rename", s.renameCLIKey)
	mux.HandleFunc("POST /ideas/{id}/settings/cli/{key}/revoke", s.revokeCLIKey)
	mux.HandleFunc("GET /ideas/{id}/cli/{session}", s.cliSession)
	mux.HandleFunc("POST /ideas/{id}/cli/{session}/rename", s.renameCLI)
	mux.HandleFunc("POST /ideas/{id}/cli/{session}/remove", s.removeCLI)
	mux.HandleFunc("POST /ideas/{id}/cli/remove", s.removeCLI)
	mux.HandleFunc("POST /ideas/{id}/layout/reset", s.resetLayout)
	mux.HandleFunc("POST /ideas/{id}/layout", s.setLayout)
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/cancel", s.onAgent(b.CancelAgent))
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/force-cancel", s.onAgent(b.ForceCancelAgent))
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/handover", s.onAgent(b.HandOver))
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/effort", s.setAgentEffort)
	mux.HandleFunc("POST /ideas/{id}/agents/reset", s.onAgent(func(ideaID, _ string) error { return b.ResetAgents(ideaID) }))
	mux.HandleFunc("POST /ideas/{id}/agents/prune", s.onAgent(func(ideaID, _ string) error { return b.PruneAgents(ideaID) }))
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/prune", s.onAgent(b.PruneAgent))
	// Without {agent}, these are about all suspended agents.
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/resume", s.onAgent(b.ResumeAgents))
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/leave", s.onAgent(b.LeaveStopped))
	mux.HandleFunc("POST /ideas/{id}/suspended/resume", s.onAgent(b.ResumeAgents))
	mux.HandleFunc("POST /ideas/{id}/suspended/leave", s.onAgent(b.LeaveStopped))
	mux.HandleFunc("POST /ideas/{id}/runners/{runner}/stop", s.stopRunner)
	mux.HandleFunc("GET /ideas/{id}/agents/{agent}/transcript", s.transcript)
	mux.HandleFunc("GET /ideas/{id}/agents/{agent}/helpers/{helper}/transcript", s.transcript)
	mux.HandleFunc("POST /ideas/{id}/agents/{agent}/helpers/{helper}/stop", s.stopHelper)
	mux.HandleFunc("GET /ideas/{id}/events", s.events)
	// Other websites open in the user's browser can send requests here too.
	// Those that could change something are refused, since an input starts
	// agents.
	return http.NewCrossOriginProtection().Handler(mux)
}

func (s *server) root(w http.ResponseWriter, r *http.Request) {
	ideas, err := s.b.Ideas()
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(ideas) == 0 {
		http.Redirect(w, r, "/ideas/new", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, ideaURL(ideas[len(ideas)-1].ID), http.StatusSeeOther)
}

func (s *server) newIdea(w http.ResponseWriter, r *http.Request) {
	ideas, err := s.b.Ideas()
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, "new", newPage{Ideas: ideas, Runners: newIdeaRunners(s.b.RunnerConfig())})
}

func (s *server) startIdea(w http.ResponseWriter, r *http.Request) {
	m, err := readMessage(w, r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if m.text == "" {
		http.Redirect(w, r, "/ideas/new", http.StatusSeeOther)
		return
	}
	rs, _ := formRunners(r)
	idea, err := s.b.StartIdeaWithRunners(m.text, m.files, rs)
	if err != nil {
		s.failRunners(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(idea.ID), http.StatusSeeOther)
}

func (s *server) idea(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	idea, err := s.b.Idea(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	ideas, err := s.b.Ideas()
	if err != nil {
		s.fail(w, err)
		return
	}
	memos, err := s.b.CanvasMemos(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	frames, err := s.b.Layout(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	unread, err := s.b.Unread(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	agents, err := s.b.Agents(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	acts, err := s.b.Activities(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	progress, err := s.b.InputProgress(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	bookmarks, err := s.b.Bookmarks(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	looks, err := s.b.Looks(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	highlights, err := s.b.Highlights(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	now := s.now()
	p := buildIdeaPage(ideas, idea, memos, frames, unread, s.b.FileInfo, s.b.RunnerConfig().FileLinkTransform, agents, s.b.ContextBudget, now)
	p.setBookmarks(bookmarks)
	p.setLooks(looks)
	p.setHighlights(highlights)
	cli, err := s.b.CLISessions(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	p.setCLI(cli, now)
	replies := newReplies(acts, progress, memos, withCLI(agents, cli), s.b.RunnerConfig(), unread, s.b.FileInfo, now)
	p.setReplies(replies)
	p.setWorking(replies)
	p.setPlaceholders(idea, frames, replies)
	p.setStarters(idea, memos, acts, replies)
	p.hideEarlier()
	p.Updates = newUpdatesView(idea, acts, memos, replies)
	p.Archive = newArchiveView(id, memos, agents, now)
	limits, read := s.b.Limits()
	p.Limits = newLimitsView(limits, read, now)
	p.Rate = newRateView(s.b.Calls(id), now)
	p.Suspended = newSuspendedView(id, agents, s.b.CannotResume)
	p.ResetWaiting, p.Resetting = s.b.Resetting(id)
	p.Prunable = len(s.b.Prunable(id))
	allowed, def, err := s.b.IdeaRunners(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	p.setRunners(newRunnerChoices(s.b.RunnerConfig(), allowed, def))
	p.FilePlaces = filePlaces(s.b.RunnerConfig(), allowed)
	effort, err := s.b.IdeaEffort(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	p.Settings = newSettingsView(idea, effort, s.b.RunnerConfig(), s.b.RunnerStatus)
	p.Settings.CLIKeys = newCLIKeyViews(idea, cli, now)
	quick, err := s.b.QuickReplies()
	if err != nil {
		s.fail(w, err)
		return
	}
	p.setQuickReplies(quick)
	if p.Wallpapers, err = s.b.Wallpapers(); err != nil {
		s.fail(w, err)
		return
	}
	p.Settings.Wallpapers = p.Wallpapers
	if rs, err := s.b.IdeaRunnerStates(id); err != nil {
		log.Printf("web: runners of idea %s: %v", id, err)
	} else {
		p.setLegend(rs)
	}
	s.render(w, "idea", p)
}

func (s *server) input(w http.ResponseWriter, r *http.Request) {
	m, err := readMessage(w, r)
	if err != nil {
		s.fail(w, err)
		return
	}
	id := r.PathValue("id")
	memo := r.FormValue("memo")
	if m.text != "" {
		target := strings.TrimSpace(r.FormValue("target"))
		o := store.InputOptions{Handover: r.FormValue("handover") != "", Runner: r.FormValue("runner"), AddsTo: r.FormValue("adds_to")}
		if r.FormValue("x") != "" {
			p, err := canvasPosition(r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			o.At = &p
		}
		if err := s.b.InputWith(id, memo, target, m.text, m.files, o); err != nil {
			s.fail(w, err)
			return
		}
	}
	// The composer stays on the page, which the change event updates.
	w.WriteHeader(http.StatusNoContent)
}

// canvasPosition reads a place on the canvas from the form fields x and y.
func canvasPosition(r *http.Request) (store.Position, error) {
	x, errX := strconv.Atoi(r.FormValue("x"))
	y, errY := strconv.Atoi(r.FormValue("y"))
	return store.Position{X: x - canvasPadding, Y: y - canvasPadding}, errors.Join(errX, errY)
}

// freePlace answers with the place nearest to the given one that has room for a
// new memo, as JSON.
func (s *server) freePlace(w http.ResponseWriter, r *http.Request) {
	p, err := canvasPosition(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if p, err = s.b.FreePlace(r.PathValue("id"), p); err != nil {
		s.fail(w, err)
		return
	}
	sendJSON(w, http.StatusOK, store.Position{X: p.X + canvasPadding, Y: p.Y + canvasPadding})
}

// move stores where the user dropped a memo. The script calls it, so it
// answers without a page.
func (s *server) move(w http.ResponseWriter, r *http.Request) {
	x, errX := strconv.Atoi(r.FormValue("x"))
	y, errY := strconv.Atoi(r.FormValue("y"))
	if err := errors.Join(errX, errY); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p := store.Position{X: x - canvasPadding, Y: y - canvasPadding}
	if err := s.b.MoveMemo(r.PathValue("id"), r.PathValue("memo"), p); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// resize stores the size the user gave a memo. Like move, it answers without
// a page.
func (s *server) resize(w http.ResponseWriter, r *http.Request) {
	width, errW := strconv.Atoi(r.FormValue("w"))
	height, errH := strconv.Atoi(r.FormValue("h"))
	if err := errors.Join(errW, errH); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.b.ResizeMemo(r.PathValue("id"), r.PathValue("memo"), store.Size{W: width, H: height}); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// see stores that the user has seen a memo at the version the page showed.
// Like move, it answers without a page.
func (s *server) see(w http.ResponseWriter, r *http.Request) {
	version, err := strconv.Atoi(r.FormValue("version"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.b.SeeMemo(r.PathValue("id"), r.PathValue("memo"), version); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// archive archives a memo. Like move, it answers without a page: the change
// event removes the card.
func (s *server) archive(w http.ResponseWriter, r *http.Request) {
	if err := s.b.ArchiveMemo(r.PathValue("id"), r.PathValue("memo")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// markdown serves a memo as Markdown for the copy menu in memo.html: its title
// as a heading, then its content as stored, with images referred to by their
// paths.
func (s *server) markdown(w http.ResponseWriter, r *http.Request) {
	memos, err := s.b.CanvasMemos(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	i := slices.IndexFunc(memos, func(m store.Memo) bool { return m.ID == r.PathValue("memo") })
	if i < 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	m := memos[i]
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // memos change
	fmt.Fprintf(w, "# %s\n\n%s\n", m.DisplayTitle(), strings.TrimSpace(m.Content))
}

// unarchive restores an archived memo. Like move, it answers without a page:
// the change event draws the card.
func (s *server) unarchive(w http.ResponseWriter, r *http.Request) {
	if err := s.b.UnarchiveMemo(r.PathValue("id"), r.PathValue("memo")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// mark returns a handler that sets or removes a mark of a memo, its bookmark
// (with set b.BookmarkMemo) or "have a look" (b.MarkLook). Like move, it
// answers without a page.
func (s *server) mark(set func(ideaID, memoID string, on bool) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		on, err := strconv.ParseBool(r.FormValue("on"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := set(r.PathValue("id"), r.PathValue("memo"), on); err != nil {
			s.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// link returns a handler that links (with change b.Link) or unlinks (b.Unlink)
// a memo and the one in the form field "to". Like move, it answers without a
// page: the change event redraws the links.
func (s *server) link(change func(ideaID, a, b string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		to := r.FormValue("to")
		if to == "" || to == r.PathValue("memo") {
			http.Error(w, "give another memo in the field \"to\"", http.StatusBadRequest)
			return
		}
		if err := change(r.PathValue("id"), r.PathValue("memo"), to); err != nil {
			s.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// resetLayout lays out the memos anew. The field "heights" has the heights of
// the cards as a JSON object, by memo ID, and "width" how many pixels of the
// canvas the window shows side by side; both may be missing. With the field
// "keep-sizes" the memos keep their sizes. It answers with the layout before as JSON, which setLayout takes to undo the reset, or without
// content if the memos already lay like this. The change event moves the cards.
func (s *server) resetLayout(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var heights map[string]int
	if v := r.FormValue("heights"); v != "" {
		if err := json.Unmarshal([]byte(v), &heights); err != nil {
			http.Error(w, "heights: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	columns := 0
	if v := r.FormValue("width"); v != "" {
		width, err := strconv.Atoi(v)
		if err != nil {
			http.Error(w, "width: "+err.Error(), http.StatusBadRequest)
			return
		}
		columns = layout.Fit(width - 2*canvasPadding)
	}
	before, err := s.b.ResetLayout(id, r.FormValue("keep-sizes") != "", columns, heights)
	if err != nil {
		s.fail(w, err)
		return
	}
	if before == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(before); err != nil {
		log.Printf("web: send the layout before the reset: %v", err)
	}
}

// setLayout undoes a reset of the layout: the field "layout" has what
// resetLayout answered. Like move, it answers without a page.
func (s *server) setLayout(w http.ResponseWriter, r *http.Request) {
	var l store.Layout
	if err := json.Unmarshal([]byte(r.FormValue("layout")), &l); err != nil {
		http.Error(w, "layout: "+err.Error(), http.StatusBadRequest)
		return
	}
	if l == nil { // JSON null
		http.Error(w, "layout: missing", http.StatusBadRequest)
		return
	}
	if err := s.b.SetLayout(r.PathValue("id"), l); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// onAgent returns a handler that does something with the agent in the path and
// goes back to the idea.
func (s *server) onAgent(do func(ideaID, agentID string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if err := do(id, r.PathValue("agent")); err != nil {
			s.fail(w, err)
			return
		}
		http.Redirect(w, r, ideaURL(id), http.StatusSeeOther)
	}
}

// events streams a "change" event for each update of the idea, until the
// client goes away.
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.b.Idea(id); err != nil {
		s.fail(w, err)
		return
	}
	events, cancel := s.b.Subscribe(id)
	defer cancel()

	es := newEventStream(w)
	if !es.ping() { // sends the headers, so that the client knows it is connected
		return
	}

	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case _, ok := <-events:
			// EventSource ignores events without a data line.
			if !ok || !es.send("change", "", "{}") {
				return
			}
		case <-tick.C:
			if !es.ping() {
				return
			}
		}
	}
}

// execute returns the output of a named template.
func (s *server) execute(name string, data any) (string, error) {
	var buf strings.Builder
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("web: render %s: %v", name, err)
		return "", err
	}
	return buf.String(), nil
}

// render writes a page. It executes the template first, so a failing one does
// not leave a half-written page.
func (s *server) render(w http.ResponseWriter, name string, data any) {
	page, err := s.execute(name, data)
	if err != nil {
		http.Error(w, "could not render the page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, page)
}

// fail answers with 404 for missing things, 409 for archived memos, another
// 4xx for messages that cannot be taken, and 500 for anything else. The composer shows the text.
func (s *server) fail(w http.ResponseWriter, err error) {
	var bad badMessage
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, store.ErrArchived):
		http.Error(w, "This memo is archived: it cannot be changed any more.", http.StatusConflict)
	case errors.Is(err, store.ErrHighlight):
		http.Error(w, "There is no text to highlight.", http.StatusBadRequest)
	case errors.Is(err, store.ErrIdeaTitle):
		http.Error(w, "The idea needs a name.", http.StatusBadRequest)
	case errors.Is(err, store.ErrNoInstructions):
		http.Error(w, "The instructions need a text.", http.StatusBadRequest)
	case errors.Is(err, store.ErrCLIKeyName):
		http.Error(w, "The key needs a name.", http.StatusBadRequest)
	case errors.Is(err, store.ErrImageType):
		http.Error(w, "An image was not a PNG, JPEG, GIF or WebP image.", http.StatusUnsupportedMediaType)
	case errors.Is(err, store.ErrImageSize):
		http.Error(w, fmt.Sprintf("An image was larger than %d MB.", store.MaxImageSize>>20), http.StatusRequestEntityTooLarge)
	case errors.Is(err, store.ErrFileSize):
		http.Error(w, fmt.Sprintf("A file was larger than %d MB.", store.MaxFileSize>>20), http.StatusRequestEntityTooLarge)
	case errors.Is(err, store.ErrResetting):
		http.Error(w, "All agents are being pruned. Write again when that is done.", http.StatusConflict)
	case errors.Is(err, store.ErrRunnerNotAllowed):
		http.Error(w, "Not sent: "+strings.TrimPrefix(err.Error(), store.ErrRunnerNotAllowed.Error()+": ")+". Reload the page to see the runners this idea allows now.", http.StatusBadRequest)
	case errors.As(err, &bad):
		http.Error(w, bad.text, bad.status)
	default:
		log.Printf("web: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func ideaURL(id string) string { return "/ideas/" + url.PathEscape(id) }

// immutable lets browsers keep what h serves for good.
func immutable(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		h.ServeHTTP(w, r)
	})
}
