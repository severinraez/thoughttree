package web

import (
	"cmp"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// maxInstructionsSize is how large the instructions form may be.
const maxInstructionsSize = 1 << 20

// settingsView is the settings page of an idea: its title, the runners its
// subagents may run on, how thoroughly its agents think, and the user's instructions for its control agent.
type settingsView struct {
	IdeaID string
	Title  string
	// Runners lists the configured runners, host first, then any runner the
	// idea allows that is no longer configured. Empty if only host is
	// configured and the idea names no other.
	Runners []runnerSetting
	// Instructions is the idea's instructions, rendered, for the editor to
	// start with.
	Instructions template.HTML
	// Cards are the user's instructions for subagents, those for all runners
	// first, and NewCard is the form for more.
	Cards   []instructionsCard
	NewCard instructionsCard
	// The effort levels of the subagents and of the control agent.
	SubagentEffort, ControlEffort effortView
	// CLIKeys are the keys for the user's CLI sessions, the latest first.
	CLIKeys []cliKeyView
	// QuickReplies are the quick replies, which all ideas share.
	QuickReplies []string
	// Wallpapers are the images to show behind the memos of all ideas.
	Wallpapers store.Wallpapers
}

// runnerSetting is one runner in the settings.
type runnerSetting struct {
	Name        string
	Description string
	UseFor      string
	Color       runners.Color // zero if not configured
	Configured  bool
	Allowed     bool
	Default     bool
	Host        bool
	State       runners.State
	Err         string // why its last start failed or its connection ended
	Versions    string // what it reported when it connected, for the tooltip
}

// instructionsCard is a text for the subagents on some runners in the
// settings: how it is shown, and what its form starts with.
type instructionsCard struct {
	IdeaID string
	ID     string // empty for the form for a new one
	Text   template.HTML
	All    bool
	// Pick says whether the card shows its runners: not if there is only host.
	Pick bool
	// Runners are the configured runners, and any other the text is for.
	Runners []cardRunner
}

// cardRunner is a runner in an instructionsCard.
type cardRunner struct {
	Name       string
	Color      runners.Color
	Configured bool
	On         bool // the text names it
}

// newInstructionsCards returns the cards of the idea's instructions for
// subagents, and the form for a new one.
func newInstructionsCards(idea store.Idea, cfg *runners.Config) (cards []instructionsCard, add instructionsCard) {
	ins := idea.SortedSubagentInstructions()
	pick := len(cfg.Runners()) > 1 || slices.ContainsFunc(ins, func(in store.SubagentInstructions) bool { return !in.All })
	card := func(in store.SubagentInstructions) instructionsCard {
		c := instructionsCard{IdeaID: idea.ID, ID: in.ID, Text: render(in.Text, cfg.FileLinkTransform), All: in.All, Pick: pick}
		for _, r := range cfg.Runners() {
			c.Runners = append(c.Runners, cardRunner{Name: r.Name, Color: r.Color, Configured: true, On: slices.Contains(in.Runners, r.Name)})
		}
		for _, name := range in.Runners {
			if _, ok := cfg.Get(name); !ok {
				c.Runners = append(c.Runners, cardRunner{Name: name, Color: unconfigured, On: true})
			}
		}
		return c
	}
	for _, in := range ins {
		cards = append(cards, card(in))
	}
	return cards, card(store.SubagentInstructions{All: true})
}

// newSettingsView returns the settings page of idea.
func newSettingsView(idea store.Idea, effort store.IdeaEffort, cfg *runners.Config, status func(string) runners.Status) settingsView {
	v := settingsView{
		IdeaID:         idea.ID,
		Title:          idea.Title,
		Instructions:   render(idea.Instructions, cfg.FileLinkTransform),
		SubagentEffort: newEffortView(store.RoleSubagent, effort.Subagent),
		ControlEffort:  newEffortView(store.RoleControl, effort.Control),
	}
	v.Cards, v.NewCard = newInstructionsCards(idea, cfg)
	allowed := idea.Runners.AllowedOrHost()
	def := idea.Runners.DefaultOrHost()
	for _, r := range cfg.Runners() {
		st := status(r.Name)
		s := runnerSetting{
			Name:        r.Name,
			Description: r.Description,
			UseFor:      r.UseFor,
			Color:       r.Color,
			Configured:  true,
			Allowed:     slices.Contains(allowed, r.Name),
			Default:     r.Name == def,
			Host:        r.Type == runners.TypeHost,
			State:       st.State,
			Err:         st.Err,
		}
		if st.Version != "" || st.ClaudeVersion != "" {
			s.Versions = "runner " + cmp.Or(st.Version, "?") + ", claude " + cmp.Or(st.ClaudeVersion, "?")
		}
		v.Runners = append(v.Runners, s)
	}
	for _, name := range allowed {
		if _, ok := cfg.Get(name); !ok {
			v.Runners = append(v.Runners, runnerSetting{Name: name, Allowed: true, Default: name == def})
		}
	}
	if len(v.Runners) == 1 {
		v.Runners = nil // only host: nothing to choose
	}
	return v
}

// newIdeaRunner is a runner on the new-idea page.
type newIdeaRunner struct {
	Name    string
	Color   runners.Color
	Allowed bool // what runners.json gives new ideas
	Default bool
}

// newIdeaRunners returns the runners a new idea can allow, prefilled from
// runners.json; none if only host is configured.
func newIdeaRunners(cfg *runners.Config) []newIdeaRunner {
	rs := cfg.Runners()
	if len(rs) < 2 {
		return nil
	}
	var cs []newIdeaRunner
	for _, r := range rs {
		cs = append(cs, newIdeaRunner{
			Name:    r.Name,
			Color:   r.Color,
			Allowed: slices.Contains(cfg.NewIdea.Allowed, r.Name),
			Default: r.Name == cfg.NewIdea.Default,
		})
	}
	return cs
}

// formRunners reads the runners chosen in a form: the fields "allowed", one
// per runner, and "default". ok is false if the form has no runner choice,
// marked by the field "runners".
func formRunners(r *http.Request) (rs store.IdeaRunners, ok bool) {
	if r.FormValue("runners") == "" {
		return store.IdeaRunners{}, false
	}
	return store.IdeaRunners{Allowed: r.Form["allowed"], Default: r.FormValue("default")}, true
}

// renameIdea gives the idea the title in the field "title".
func (s *server) renameIdea(w http.ResponseWriter, r *http.Request) {
	if err := s.b.RenameIdea(r.PathValue("id"), r.FormValue("title")); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(r.PathValue("id")), http.StatusSeeOther)
}

// setRunners sets the runners an idea allows and its default, from the
// fields "allowed", one per runner, and "default". The rules (at least one allowed, the default
// among them, only configured runners added) are the app's; breaking one
// answers 400 with the reason.
func (s *server) setRunners(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	if err := s.b.SetIdeaRunners(r.PathValue("id"), r.Form["allowed"], r.FormValue("default")); err != nil {
		s.failRunners(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setInstructions stores the idea's instructions, the Markdown in the field
// "text"; empty removes them.
func (s *server) setInstructions(w http.ResponseWriter, r *http.Request) {
	text, ok := formInstructions(w, r)
	if !ok {
		return
	}
	if err := s.b.SetIdeaInstructions(r.PathValue("id"), text); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// formInstructions reads the form of an instructions editor and returns its
// text. If it can't be read, it answers the request, and ok is false.
func formInstructions(w http.ResponseWriter, r *http.Request) (text string, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxInstructionsSize)
	if err := r.ParseMultipartForm(maxInstructionsSize); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		http.Error(w, "The instructions could not be read: are they too long?", http.StatusBadRequest)
		return "", false
	}
	return strings.ReplaceAll(r.FormValue("text"), "\r\n", "\n"), true
}

// setSubagentInstructions stores the instructions for subagents that the path
// names, or new ones: the Markdown in the field "text", for all runners if the
// field "all" is set, or else for those in the fields "runners".
func (s *server) setSubagentInstructions(w http.ResponseWriter, r *http.Request) {
	text, ok := formInstructions(w, r)
	if !ok {
		return
	}
	in := store.SubagentInstructions{ID: r.PathValue("card"), All: r.FormValue("all") != "", Runners: r.Form["runners"], Text: text}
	if err := s.b.SetSubagentInstructions(r.PathValue("id"), in); err != nil {
		s.failRunners(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteSubagentInstructions(w http.ResponseWriter, r *http.Request) {
	if err := s.b.DeleteSubagentInstructions(r.PathValue("id"), r.PathValue("card")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setQuickReplies stores the quick replies of all ideas, one per line in the
// field "replies"; empty removes them.
func (s *server) setQuickReplies(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxInstructionsSize)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The quick replies could not be read: are they too long?", http.StatusBadRequest)
		return
	}
	if err := s.b.SetQuickReplies(strings.Split(r.FormValue("replies"), "\n")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// failRunners answers an error of runner settings with 400 and the reason as
// a sentence, and any other error as fail does. Unlike fail's answer for a
// refused runner, which is about a message not sent, it says nothing more.
func (s *server) failRunners(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrRunnerNotAllowed) {
		http.Error(w, runnerMessage(err), http.StatusBadRequest)
		return
	}
	s.fail(w, err)
}

// runnerMessage turns an error of runner settings into a sentence for the
// user: the reason after "runner not allowed: ", capitalised.
func runnerMessage(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, store.ErrRunnerNotAllowed.Error()+": "); i >= 0 {
		msg = msg[i+len(store.ErrRunnerNotAllowed.Error())+2:]
	}
	r, n := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(r)) + msg[n:]
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}
