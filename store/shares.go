package store

import (
	"maps"
	"slices"
)

// Shares says which inputs will share a new memo that is not there yet: it
// holds, by an input's ID, the input whose memo it will share.
type Shares map[string]string

// SharesOf returns the shares in the messages the agents still have to work on.
// The user says it by adding to an input. The control agent may decide otherwise
// when it passes the input on to a subagent.
func SharesOf(agents []AgentRecord) Shares {
	user, control := Shares{}, Shares{}
	for _, a := range agents {
		by := control
		if a.Role == RoleControl {
			by = user
		}
		for _, m := range a.OpenMessages() {
			for _, id := range m.Inputs {
				if m.ResultOf != id && (m.ResultOf != "" || by[id] == "") {
					by[id] = m.ResultOf // "" if it was passed on for a memo of its own
				}
			}
		}
	}
	maps.Copy(user, control)
	maps.DeleteFunc(user, func(_, of string) bool { return of == "" })
	return user
}

// Chain returns the input, the one whose memo it will share, the one whose memo
// that will share, and so on.
func (s Shares) Chain(inputID string) []string {
	var chain []string
	for id := inputID; id != "" && !slices.Contains(chain, id); id = s[id] {
		chain = append(chain, id)
	}
	return chain
}
