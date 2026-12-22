package apptemplate

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"testing"
)

type example struct {
	Name, Template string
	Input          struct {
		Name   string
		Shares []Share
		Used   map[string]string
	}
	Changes Changes
}

func testdata(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// plain is v as JSON data, for comparing with what the web test wrote.
func plainJSON(t *testing.T, v any) any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func composeValue(t *testing.T, compose string) any {
	t.Helper()
	root, err := parse(compose)
	if err != nil {
		t.Fatal(err)
	}
	return plainJSON(t, value(root))
}

// The server fills in a template like the browser: testdata/expected.json
// comes from template.ts (web/tests/template-parity.test.mjs).
func TestTemplatesAreFilledLikeInTheBrowser(t *testing.T) {
	var cases []example
	if err := json.Unmarshal([]byte(testdata(t, "cases.json")), &cases); err != nil {
		t.Fatal(err)
	}
	var expected map[string]map[string]any
	if err := json.Unmarshal([]byte(testdata(t, "expected.json")), &expected); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 || len(cases) != len(expected) {
		t.Fatalf("%d cases, %d expected", len(cases), len(expected))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			in := Input{Compose: testdata(t, c.Template), Timezone: "Europe/Berlin", UID: 1001, GID: 100, AppData: "/mnt/Data/appdata",
				Shares: c.Input.Shares, Used: c.Input.Used, Secret: func(name string) string { return "generated-" + name }}
			form, err := Read(in, c.Input.Name)
			if err != nil {
				t.Fatal(err)
			}
			if err := Apply(form, c.Changes, []Share{{"Docs", "/mnt/Data/Docs"}}); err != nil {
				t.Fatal(err)
			}
			compose, env, err := Build(in.Compose, form)
			if err != nil {
				t.Fatal(err)
			}
			for name, got := range map[string]any{"form": plainJSON(t, form), "problems": plainJSON(t, Check(form, []string{"other"}, in.Used)),
				"compose": composeValue(t, compose), "env": plainJSON(t, env)} {
				if want := expected[c.Name][name]; !reflect.DeepEqual(got, want) {
					g, _ := json.MarshalIndent(got, "", " ")
					w, _ := json.MarshalIndent(want, "", " ")
					t.Errorf("%s\n got %s\nwant %s", name, g, w)
				}
			}
		})
	}
}

func TestGeneratedSecrets(t *testing.T) {
	a, b := GenerateSecret(""), GenerateSecret("")
	if !regexp.MustCompile(`^[A-HJ-NP-Za-km-z2-9]{32}$`).MatchString(a) || a == b {
		t.Fatalf("%q %q", a, b)
	}
}
