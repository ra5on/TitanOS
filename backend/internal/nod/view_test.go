package nod

import "testing"

// 1.72: what the remote view gets of a Nod (viewer.Personal).
func TestViewOfANod(t *testing.T) {
	m := &Manager{
		entries: map[string]Entry{
			"anna": {ID: "ab12cd34ef", Token: "token-anna", Port: 41000},
			"ben":  {ID: "ef56ab7890", Token: "token-ben", Port: 41001, Off: true},
		},
		state: map[string]*run{"anna": {state: "running"}},
		URL:   func(app string) string { return "https://" + app + ".titan.local" },
	}
	v, ok := m.View("nod-ab12cd34ef")
	if !ok || !v.Running || v.Owner != "anna" || v.Container != "titanos-nod-ab12cd34ef-server" || v.Port != ServerPort ||
		v.Host != "nod-ab12cd34ef.titan.local" || v.Bearer != "token-anna" {
		t.Fatalf("view %+v %v", v, ok)
	}
	for _, app := range []string{"nod-ef56ab7890", "nod-0000000000", "immich", "nod-../x", ""} {
		if _, ok := m.View(app); ok {
			t.Errorf("%q gave a view", app)
		}
	}
	// Not running: the owner is known, nothing else.
	m.state["anna"].state = "starting"
	if v, ok := m.View("nod-ab12cd34ef"); !ok || v.Running || v.Bearer != "" || v.Owner != "anna" {
		t.Fatalf("starting: %+v %v", v, ok)
	}
}
