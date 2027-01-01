package store

import "slices"

// Shares says which inputs will share a new memo with another one that is not
// there yet: by an input's ID, that of the input whose memo it is.
type Shares map[string]string

// SharesOf returns what the messages say that the agents are not done with. What
// the control agent said when it passed an input on counts more than what the
// user wrote it on.
func SharesOf(agents []AgentRecord) Shares {
	s := Shares{}
	add := func(control, joins bool) {
		for _, a := range agents {
			if (a.Role == RoleControl) != control {
				continue
			}
			for _, m := range a.OpenMessages() {
				if (m.ResultOf != "") != joins {
					continue
				}
				for _, id := range m.Inputs {
					if !joins {
						delete(s, id)
					} else if id != m.ResultOf {
						s[id] = m.ResultOf
					}
				}
			}
		}
	}
	add(true, true)
	add(false, false)
	add(false, true)
	return s
}

// Chain returns the input and those whose memo it will share, the one it joined
// directly first.
func (s Shares) Chain(inputID string) []string {
	chain := []string{inputID}
	for {
		next, ok := s[chain[len(chain)-1]]
		if !ok || slices.Contains(chain, next) { // should they go in a circle
			return chain
		}
		chain = append(chain, next)
	}
}
