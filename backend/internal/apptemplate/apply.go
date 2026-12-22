package apptemplate

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Changes are what a client may choose besides the name. Folders of the
// NAS are chosen as shares by name, never as a path.
type Changes struct {
	Values []ValueChange `json:"values,omitempty"`
	Ports  []PortChange  `json:"ports,omitempty"`
	Shares []ShareChange `json:"shares,omitempty"`
}

// ValueChange sets a variable, in every service that has it.
type ValueChange struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// PortChange publishes a port of a container on another port of the NAS.
type PortChange struct {
	Container int    `json:"container"`
	Protocol  string `json:"protocol,omitempty"`
	Host      int    `json:"host"`
}

// ShareChange mounts a share where the template asks for one.
type ShareChange struct {
	Path  string `json:"path"`
	Share string `json:"share"`
}

const maxValue = 1000

// Apply writes changes into the fields; an error names the field, never a
// value.
func Apply(form *Form, changes Changes, shares []Share) error {
	seen := map[string]bool{}
	twice := func(what string) error {
		if seen[what] {
			return fmt.Errorf("%s is given twice", what)
		}
		seen[what] = true
		return nil
	}
	for _, change := range changes.Values {
		if !slices.ContainsFunc(form.Vars, func(v Var) bool { return v.Name == change.Name }) {
			return fmt.Errorf("the template has no variable %q to fill in", change.Name)
		}
		if err := twice("variable " + change.Name); err != nil {
			return err
		}
		if slices.ContainsFunc(form.Vars, func(v Var) bool { return v.Name == change.Name && v.Private() }) {
			return fmt.Errorf("%s is a secret: secrets are never set over MCP, the person enters them in the browser", change.Name)
		}
		// Compose would fill in $NAME, also from the secrets of the app.
		if len(change.Value) > maxValue || strings.Contains(change.Value, "$") || strings.ContainsFunc(change.Value, unicode.IsControl) {
			return fmt.Errorf("the value of %s is too long or contains $ or control characters", change.Name)
		}
		for i := range form.Vars {
			if form.Vars[i].Name == change.Name {
				form.Vars[i].Value = change.Value
			}
		}
	}
	for _, change := range changes.Ports {
		protocol := change.Protocol
		if protocol == "" {
			protocol = "tcp"
		}
		what := fmt.Sprintf("port %d/%s", change.Container, protocol)
		if err := twice(what); err != nil {
			return err
		}
		var at []int
		for i, p := range form.Ports {
			if p.Container == strconv.Itoa(change.Container) && p.Protocol == protocol {
				at = append(at, i)
			}
		}
		if len(at) != 1 {
			return fmt.Errorf("%s is not one published port of the template", what)
		}
		form.Ports[at[0]].Host = strconv.Itoa(change.Host)
	}
	for _, change := range changes.Shares {
		if err := twice("folder " + change.Path); err != nil {
			return err
		}
		share := slices.IndexFunc(shares, func(s Share) bool { return s.Name == change.Share })
		if share < 0 {
			return fmt.Errorf("there is no share %q this account may use", change.Share)
		}
		// Either would change what the entry in the compose file means.
		if strings.ContainsAny(shares[share].Path, ":$\"\\\n") {
			return fmt.Errorf("the folder of share %q cannot be mounted", change.Share)
		}
		found := false
		for i := range form.Paths {
			if p := &form.Paths[i]; p.Container == change.Path && p.Wanted {
				p.Host, p.Touched, found = shares[share].Path, true, true
			}
		}
		if !found {
			return fmt.Errorf("the template does not ask for a share at %q", change.Path)
		}
	}
	return nil
}
