package runners

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// VMShares names the host directories that a VM can write (its shares) and
// the few commands under them that may still be run on the host: the host
// must not run what a VM can rewrite, and the accepted exceptions should stay
// visible. All paths are absolute and clean. It comes from "vm_shares" in the
// runners file; if that is missing, nothing is checked.
type VMShares struct {
	Dirs  []string
	Allow []string // exact paths of accepted commands in Dirs
}

// newVMShares makes the paths of fs absolute; home is what ~ stands for.
func newVMShares(fs fileVMShares, home string) (VMShares, error) {
	abs := func(field string, paths []string) ([]string, error) {
		var out []string
		for _, p := range paths {
			p = expand(p, home)
			if !filepath.IsAbs(p) {
				return nil, fmt.Errorf("vm_shares: %s: %q is neither an absolute path nor starts with ~/", field, p)
			}
			out = append(out, filepath.Clean(p))
		}
		return out, nil
	}
	dirs, err := abs("dirs", fs.Dirs)
	if err != nil {
		return VMShares{}, err
	}
	allow, err := abs("allow", fs.Allow)
	if err != nil {
		return VMShares{}, err
	}
	return VMShares{Dirs: dirs, Allow: allow}, nil
}

// Warnings lists every argument of a runner's start, stop or connect command,
// and of a host runner's claude command, that is a path inside one of the
// directories in c.VMShares and not on its allow list, as messages for the
// log. An ssh runner's claude command runs there, not on the host, so it isn't
// checked.
func (c *Config) Warnings() []string {
	var out []string
	for _, r := range c.runners {
		var claude []string
		if r.Type == TypeHost {
			claude = r.Claude
		}
		for _, cmd := range []struct {
			name string
			args []string
		}{{"start", r.Start}, {"stop", r.Stop}, {"connect", r.Connect}, {"claude", claude}} {
			for _, a := range cmd.args {
				p := pathOf(a)
				if p == "" || slices.Contains(c.VMShares.Allow, p) {
					continue
				}
				for _, s := range c.VMShares.Dirs {
					if p == s || strings.HasPrefix(p, s+string(filepath.Separator)) {
						out = append(out, fmt.Sprintf("runner %q: %s runs %s, which is inside the share %s that a VM can write; the host should not run files from it", r.Name, cmd.name, p, s))
						break
					}
				}
			}
		}
	}
	return out
}

// pathOf returns the absolute path in an argument, either the argument
// itself or the value of an option such as -oFile=/x, cleaned. It returns ""
// if there is none.
func pathOf(arg string) string {
	if filepath.IsAbs(arg) {
		return filepath.Clean(arg)
	}
	if _, v, ok := strings.Cut(arg, "="); ok && filepath.IsAbs(v) {
		return filepath.Clean(v)
	}
	return ""
}
