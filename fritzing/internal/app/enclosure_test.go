package app

import (
	"context"
	"fmt"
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

// addResistor puts a resistor with the given title into a project's sketch: a versioned save of
// sketch.fz, so the sketch moves on.
func addResistor(t *testing.T, a *App, name, title string, index int) {
	t.Helper()
	src, err := a.Store.ReadFile(name, project.MainFile)
	if err != nil {
		t.Fatal(err)
	}
	inst := fmt.Sprintf(`<instance moduleIdRef="ResistorModuleID" modelIndex="%d" path=":/resources/parts/core/resistor.fzp">`+
		`<title>%s</title><property name="resistance" value="10k"/></instance>`, index, title)
	src = strings.Replace(src, "<instances>", "<instances>"+inst, 1)
	if _, err := a.Store.WriteFile(name, project.MainFile, src, "test", "resistor"); err != nil {
		t.Fatal(err)
	}
}

// Info says whether enclosure.json exists and whether the sketch moved on since it was written.
func TestEnclosureStaleness(t *testing.T) {
	a := newApp(t)
	if _, err := a.Store.Create("case", "", "", "test"); err != nil {
		t.Fatal(err)
	}
	if info, _ := a.Store.Get("case"); info.HasEnclosure || info.EnclosureStale {
		t.Fatalf("no decisions yet: %+v", info)
	}
	addResistor(t, a, "case", "R1", 1)
	if _, err := a.SetEnclosure("case", []byte(`{"wiring":"soldered"}`), "test"); err != nil {
		t.Fatal(err)
	}
	if info, _ := a.Store.Get("case"); !info.HasEnclosure || info.EnclosureStale {
		t.Fatalf("written against the current sketch: %+v", info)
	}
	addResistor(t, a, "case", "R2", 2) // the sketch moves on
	if info, _ := a.Store.Get("case"); !info.EnclosureStale {
		t.Errorf("sketch changed after the decisions, not stale: %+v", info)
	}
	if _, err := a.SetEnclosure("case", []byte(`{"objects":{"R2":{"include":true}}}`), "test"); err != nil {
		t.Fatal(err)
	}
	if info, _ := a.Store.Get("case"); info.EnclosureStale {
		t.Errorf("decisions written again, still stale: %+v", info)
	}
	// a hand-written file without a stamp is out of date once the sketch has been saved
	if _, err := a.WriteFile(context.Background(), "case", project.EnclosureFile, `{"wiring":"dupont"}`, "test", "", NoRender); err != nil {
		t.Fatal(err)
	}
	if info, _ := a.Store.Get("case"); !info.EnclosureStale {
		t.Errorf("unstamped decisions not stale: %+v", info)
	}
}

// rename_part moves a part's decisions to the new title with the sketch save, keeps the stamp
// when the decisions were up to date, leaves a stale file stale, and refuses a title that already
// has decisions before saving anything.
func TestRenamePartMovesDecisions(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	if _, err := a.Store.Create("case", "", "", "test"); err != nil {
		t.Fatal(err)
	}
	addResistor(t, a, "case", "R1", 1)
	addResistor(t, a, "case", "R2", 2)
	if _, err := a.SetEnclosure("case", []byte(`{"objects":{"R1":{"include":true,"outside":true},"R2":{"include":true}}}`), "test"); err != nil {
		t.Fatal(err)
	}

	// R2 already has decisions: refused, and the sketch keeps R1
	before, _ := a.Store.ReadFile("case", project.MainFile)
	if _, err := a.RenamePart(ctx, "case", "R1", "R2", "test", NoRender); err == nil || !strings.Contains(err.Error(), "already has decisions") {
		t.Fatalf("rename onto decided title: err = %v", err)
	}
	if after, _ := a.Store.ReadFile("case", project.MainFile); after != before {
		t.Error("refused rename changed the sketch")
	}

	// R1 moves to LED9: the sketch and the decisions both follow, in two versions
	encBefore := enclosureVersions(t, a)
	res, err := a.RenamePart(ctx, "case", "R1", "LED9", "test", NoRender)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version.N != a.Store.SketchVersion("case") {
		t.Errorf("sketch save is version %d, the sketch is at %d", res.Version.N, a.Store.SketchVersion("case"))
	}
	src, _ := a.Store.ReadFile("case", project.EnclosureFile)
	d, err := enclosure.ParseDecisions([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if _, old := d.Objects["R1"]; old || d.Objects["LED9"].Outside == nil || !*d.Objects["LED9"].Outside {
		t.Errorf("decisions after rename = %+v", d.Objects)
	}
	if d.SketchVersion != res.Version.N {
		t.Errorf("stamp = %d, want the sketch's new version %d", d.SketchVersion, res.Version.N)
	}
	if n := enclosureVersions(t, a); n != encBefore+1 {
		t.Errorf("enclosure versions %d -> %d, want one more", encBefore, n)
	}
	detail, _ := res.Detail.(map[string]any)
	if detail == nil || detail["enclosure_version"] != lastEnclosure(t, a) {
		t.Errorf("detail = %+v", res.Detail)
	}
	if info, _ := a.Store.Get("case"); info.EnclosureStale {
		t.Errorf("a rename alone made the decisions stale: %+v", info)
	}

	// the sketch moves on without the decisions; then a rename keeps them stale
	addResistor(t, a, "case", "R3", 3)
	if _, err := a.RenamePart(ctx, "case", "R2", "R5", "test", NoRender); err != nil {
		t.Fatal(err)
	}
	src, _ = a.Store.ReadFile("case", project.EnclosureFile)
	d, _ = enclosure.ParseDecisions([]byte(src))
	if _, ok := d.Objects["R5"]; !ok || d.SketchVersion == a.Store.SketchVersion("case") {
		t.Errorf("stale decisions after a rename: stamp %d (sketch %d), objects %+v", d.SketchVersion, a.Store.SketchVersion("case"), d.Objects)
	}
	if info, _ := a.Store.Get("case"); !info.EnclosureStale {
		t.Errorf("stale decisions reported fresh after a rename: %+v", info)
	}

	// a part without decisions: no enclosure version is written
	encBefore = enclosureVersions(t, a)
	res, err = a.RenamePart(ctx, "case", "R3", "R4", "test", NoRender)
	if err != nil {
		t.Fatal(err)
	}
	if res.Detail != nil || enclosureVersions(t, a) != encBefore {
		t.Errorf("rename without decisions wrote enclosure.json: detail %+v", res.Detail)
	}
}

// lastEnclosure is the number of the latest saved version of enclosure.json.
func lastEnclosure(t *testing.T, a *App) int {
	t.Helper()
	vs, err := a.Store.History("case", project.EnclosureFile)
	if err != nil || len(vs) == 0 {
		t.Fatalf("no versions of enclosure.json: %v", err)
	}
	return vs[len(vs)-1].N
}

// enclosureVersions counts the saved versions of enclosure.json.
func enclosureVersions(t *testing.T, a *App) int {
	t.Helper()
	vs, err := a.Store.History("case", project.EnclosureFile)
	if err != nil {
		t.Fatal(err)
	}
	return len(vs)
}
