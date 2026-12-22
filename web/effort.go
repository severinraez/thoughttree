package web

import (
	"net/http"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// effortView is a choice of the effort level: the levels and the current one.
type effortView struct {
	Name   string // of the form field
	Level  string
	Levels []effortLevel
}

// effortLevel is one level with what it is for, in a few words.
type effortLevel struct{ Name, Hint string }

var effortHints = map[string]string{
	"low":    "quick, simple work",
	"medium": "clear, everyday work",
	"high":   "when details and checks matter",
	"xhigh":  "deeper thinking, more tokens",
	"max":    "hardest problems; may overthink",
}

func newEffortView(name, level string) effortView {
	v := effortView{Name: name, Level: level}
	for _, l := range agents.EffortLevels {
		v.Levels = append(v.Levels, effortLevel{Name: l, Hint: effortHints[l]})
	}
	return v
}

// checkEffort answers 400 and returns false if level is not an effort level.
func checkEffort(w http.ResponseWriter, level string) bool {
	if slices.Contains(agents.EffortLevels, level) {
		return true
	}
	http.Error(w, "The effort must be one of "+strings.Join(agents.EffortLevels, ", ")+".", http.StatusBadRequest)
	return false
}

// setEffort sets the effort level of the idea's agents of a role: the field
// "role" is store.RoleControl or store.RoleSubagent, and "effort" the level.
func (s *server) setEffort(w http.ResponseWriter, r *http.Request) {
	role, level := r.FormValue("role"), r.FormValue("effort")
	if role != store.RoleControl && role != store.RoleSubagent {
		http.Error(w, "The form does not say which agents the effort is for.", http.StatusBadRequest)
		return
	}
	if !checkEffort(w, level) {
		return
	}
	if err := s.b.SetIdeaEffort(r.PathValue("id"), role, level); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setAgentEffort sets the effort level of an agent to the field "effort", or
// back to the idea's if that is empty.
func (s *server) setAgentEffort(w http.ResponseWriter, r *http.Request) {
	level := r.FormValue("effort")
	if level != "" && !checkEffort(w, level) {
		return
	}
	s.onAgent(func(ideaID, agentID string) error { return s.b.SetAgentEffort(ideaID, agentID, level) })(w, r)
}
