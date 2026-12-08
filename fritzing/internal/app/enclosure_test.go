package app

import (
	"context"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/enclosure"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// withResistor puts one resistor, R1, into a project's sketch. Its library definition is not
// needed for the hand-off's titles.
func withResistor(t *testing.T, a *App, name string) {
	t.Helper()
	src, err := a.Store.ReadFile(name, project.MainFile)
	if err != nil {
		t.Fatal(err)
	}
	inst := `<instance moduleIdRef="ResistorModuleID" modelIndex="1" path=":/resources/parts/core/resistor.fzp">` +
		`<title>R1</title><property name="resistance" value="10k"/></instance>`
	src = strings.Replace(src, "<instances>", "<instances>"+inst, 1)
	if _, err := a.Store.WriteFile(name, project.MainFile, src, "test", "resistor"); err != nil {
		t.Fatal(err)
	}
}

func TestEnclosureDecisions(t *testing.T) {
	a := newApp(t)
	if _, err := a.Store.Create("case", "", "", "test"); err != nil {
		t.Fatal(err)
	}
	withResistor(t, a, "case")

	// no decisions yet: the wiring is a default question. The app has no parts library here, so
	// R1 cannot be recognised as a small inline part: it is an object whose sizes are asked.
	h, err := a.Enclosure("case")
	if err != nil {
		t.Fatal(err)
	}
	if h.WiringSource != "default" || h.Wiring != "dupont" || len(h.Objects) != 1 || len(h.Excluded) != 0 {
		t.Fatalf("default hand-off = %+v", h)
	}
	if u := h.Unknowns; len(u) < 2 || u[0].Field != "wiring" || u[1].Title != "R1" {
		t.Errorf("unknowns = %+v", u)
	}
	if !strings.Contains(h.Summary(), "dupont") {
		t.Errorf("summary = %q", h.Summary())
	}

	// a decision on a part that is not in the sketch is refused; the wiring is recorded
	if _, err := a.SetEnclosure("case", []byte(`{"objects":{"U9":{"outside":true}}}`), "test"); err == nil {
		t.Error("decision for a missing part accepted")
	}
	if _, err := a.SetEnclosure("case", []byte(`{"wiring":"soldered","objects":{"R1":{"include":true}}}`), "test"); err != nil {
		t.Fatal(err)
	}
	h, _ = a.Enclosure("case")
	if h.Wiring != "soldered" || h.WiringSource != "decided" {
		t.Errorf("wiring = %s (%s)", h.Wiring, h.WiringSource)
	}
	for _, u := range h.Unknowns {
		if u.Field == "wiring" {
			t.Errorf("decided wiring still asked: %+v", u)
		}
	}
	if len(h.Excluded) != 0 || len(h.Objects) != 1 || h.Objects[0].Title != "R1" {
		t.Errorf("R1 included: objects %+v excluded %+v", h.Objects, h.Excluded)
	}
	if !strings.Contains(h.Summary(), "R1 size_mm.z") {
		t.Errorf("summary does not list the questions: %q", h.Summary())
	}

	// the file is stamped with the sketch version and is an ordinary project file
	src, err := a.Store.ReadFile("case", project.EnclosureFile)
	if err != nil {
		t.Fatal(err)
	}
	d, err := enclosure.ParseDecisions([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if d.SketchVersion != a.Store.SketchVersion("case") || d.SketchVersion == 0 {
		t.Errorf("stamp = %d, sketch at %d", d.SketchVersion, a.Store.SketchVersion("case"))
	}
	if err := project.ValidFile(project.EnclosureFile); err != nil {
		t.Errorf("ValidFile: %v", err)
	}
	if info, _ := a.Store.Get("case"); !contains(info.Files, project.EnclosureFile) {
		t.Errorf("file list = %v", info.Files)
	}

	// enclosure.json stays out of what Fritzing gets and of the download
	files, err := a.bundleFiles("case")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name == project.EnclosureFile {
			t.Error("enclosure.json in the bundle")
		}
	}

	// null removes a field, a null object removes the part's decisions
	if _, err := a.SetEnclosure("case", []byte(`{"wiring":null,"objects":{"R1":null}}`), "test"); err != nil {
		t.Fatal(err)
	}
	h, _ = a.Enclosure("case")
	if h.WiringSource != "default" || len(h.Objects) != 1 || len(h.Orphans) != 0 {
		t.Errorf("after removal: %+v", h)
	}
	if _, err := a.SetEnclosure("nope", []byte(`{}`), "test"); err == nil {
		t.Error("unknown project accepted")
	}
}

// A hand-written enclosure.json is checked on save like the other files, so a broken one never
// reaches the hand-off.
func TestEnclosureFileIsCheckedOnWrite(t *testing.T) {
	a := newApp(t)
	if _, err := a.Store.Create("case", "", "", "test"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := a.WriteFile(ctx, "case", project.EnclosureFile, `{"objects":{"U1":{"outsde":true}}}`, "test", "", NoRender); err == nil {
		t.Error("misspelt field saved")
	}
	if _, err := a.WriteFile(ctx, "case", project.EnclosureFile, `{"wiring":"soldered"}`, "test", "", NoRender); err != nil {
		t.Errorf("valid file refused: %v", err)
	}
}

func TestEnclosureFileNameRules(t *testing.T) {
	if err := project.ValidFile("enclosure.json"); err != nil {
		t.Errorf("enclosure.json refused: %v", err)
	}
	for _, bad := range []string{"other.json", "enclosure.txt", "../enclosure.json"} {
		if err := project.ValidFile(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
