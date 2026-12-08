package enclosure

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/sketch"
)

// fakeRes is a parts resolver over fixed definitions and breadboard artwork.
type fakeRes struct {
	fzp map[string]*parts.FZP
	svg map[string]string
}

func (r fakeRes) FZP(id string) (*parts.FZP, string, error) {
	if f, ok := r.fzp[id]; ok {
		return f, "", nil
	}
	return nil, "", parts.ErrNotFound
}

func (r fakeRes) SVG(id, view string) ([]byte, error) {
	if s, ok := r.svg[id]; ok && view == parts.Breadboard {
		return []byte(s), nil
	}
	return nil, parts.ErrNotFound
}

func mustFZP(t *testing.T, src string) *parts.FZP {
	t.Helper()
	f, err := parts.ParseFZP([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// def is a minimal .fzp with a title and a family and optional extra properties.
func def(module, title, family string, props ...string) string {
	var p strings.Builder
	p.WriteString(`<property name="family">` + family + `</property>`)
	for i := 0; i+1 < len(props); i += 2 {
		p.WriteString(`<property name="` + props[i] + `">` + props[i+1] + `</property>`)
	}
	return `<module moduleId="` + module + `"><title>` + title + `</title><properties>` + p.String() + `</properties><connectors/></module>`
}

// artwork0310 is breadboard art 0.3 in wide and 0.5 in high: 7.62 x 12.7 mm, drawn upright.
const artwork0310 = `<svg xmlns="http://www.w3.org/2000/svg" width="0.3in" height="0.5in" viewBox="0 0 30 50"></svg>`

func part(title, module string, props map[string]string) sketch.PartInfo {
	return sketch.PartInfo{Title: title, ModuleID: module, Properties: props}
}

// jsonOf is the hand-off as generic JSON, for comparing shapes without caring about key order.
func jsonOf(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func findObject(t *testing.T, h Handoff, title string) Object {
	t.Helper()
	for _, o := range h.Objects {
		if o.Title == title {
			return o
		}
	}
	t.Fatalf("no object %s in %+v", title, h.Objects)
	return Object{}
}

func unknownFor(h Handoff, title, field string) *Unknown {
	for i := range h.Unknowns {
		if h.Unknowns[i].Title == title && h.Unknowns[i].Field == field {
			return &h.Unknowns[i]
		}
	}
	return nil
}

func TestArtworkSizeAndUnknownHeight(t *testing.T) {
	res := fakeRes{
		fzp: map[string]*parts.FZP{"board": mustFZP(t, def("board", "Mystery board", "microcontroller"))},
		svg: map[string]string{"board": artwork0310},
	}
	h := Build(Input{Sketch: "s", SketchVersion: 3, Res: res, Summary: sketch.Summary{
		Parts: []sketch.PartInfo{part("B1", "board", nil)},
	}})
	o := findObject(t, h, "B1")
	// the longer side is X; Z is never taken from artwork
	if *o.SizeMM.X != 12.7 || *o.SizeMM.Y != 7.62 || o.SizeMM.Z != nil {
		t.Errorf("size = %+v", o.SizeMM)
	}
	if o.Source.Size != "artwork" || o.Source.Z != "unknown" || o.Source.Match != nil {
		t.Errorf("source = %+v", o.Source)
	}
	if o.Name != "Mystery board" || o.Kind != "module" {
		t.Errorf("name/kind = %q/%q", o.Name, o.Kind)
	}
	u := unknownFor(h, "B1", "size_mm.z")
	if u == nil || u.Typical != float64(unknownSizeMM) {
		t.Errorf("height question = %+v", u)
	}
	// without a catalogue question the text names the part and says what is asked
	if u.Ask != "height of B1 (Mystery board) from its underside to its highest point" {
		t.Errorf("height ask = %q", u.Ask)
	}
	if unknownFor(h, "B1", "size_mm.x") != nil || unknownFor(h, "B1", "size_mm.y") != nil {
		t.Error("artwork sizes asked again")
	}
}

func TestExcludedParts(t *testing.T) {
	res := fakeRes{fzp: map[string]*parts.FZP{
		"BreadboardModuleID": mustFZP(t, def("BreadboardModuleID", "Breadboard", "breadboard")),
		"GroundModuleID":     mustFZP(t, def("GroundModuleID", "Ground", "schematic")),
		"ResistorModuleID":   mustFZP(t, def("ResistorModuleID", "Resistor", "Resistor", "package", "THT")),
		"SMDResistor":        mustFZP(t, def("SMDResistor", "Resistor", "Resistor", "package", "SMD")),
	}, svg: map[string]string{"SMDResistor": artwork0310}}
	h := Build(Input{Sketch: "s", Res: res, Summary: sketch.Summary{Parts: []sketch.PartInfo{
		part("Breadboard1", "BreadboardModuleID", nil),
		part("GND1", "GroundModuleID", nil),
		part("PERF1", "30.20PerfboardModuleID", nil),
		part("R1", "ResistorModuleID", map[string]string{"resistance": "10k"}),
		part("R2", "SMDResistor", map[string]string{"package": "SMD"}),
		part("R3", "ResistorModuleID", map[string]string{"resistance": "1k"}),
		part("WIRE", wireModule, nil),
	}}, Decisions: Decisions{Objects: map[string]Decision{"R3": {Include: boolPtr(true)}}}})

	want := []Excluded{
		{"Breadboard1", "breadboard"},
		{"GND1", "schematic symbol (ground)"},
		{"PERF1", "perfboard"},
		{"R1", "small inline part"},
	}
	if !reflect.DeepEqual(h.Excluded, want) {
		t.Errorf("excluded = %+v", h.Excluded)
	}
	var titles []string
	for _, o := range h.Objects {
		titles = append(titles, o.Title)
	}
	if strings.Join(titles, ",") != "R2,R3" {
		t.Errorf("objects = %v, want R2 and R3 (an SMD resistor, and a THT one included by decision)", titles)
	}
}

func boolPtr(b bool) *bool       { return &b }
func strOf(s string) *string     { return &s }
func floatOf(f float64) *float64 { return &f }

func TestDecisionsOverride(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	res := fakeRes{fzp: map[string]*parts.FZP{
		"ModuleX":          mustFZP(t, def("ModuleX", "Esp32-c3 super mini", "module")),
		"holder":           mustFZP(t, def("holder", "Two cell holder", "battery")),
		"ResistorModuleID": mustFZP(t, def("ResistorModuleID", "Resistor", "Resistor", "package", "THT")),
	}}
	dec := Decisions{
		Wiring: strOf(WiringSoldered),
		Objects: map[string]Decision{
			"U1":   {SizeMM: &SizeDecision{Z: floatOf(4.2)}, Source: strOf(SourceMeasured), Outside: boolPtr(true)},
			"BAT1": {As: strOf("holder-3xAAA")},
			"R1":   {Include: boolPtr(false)},
			"GONE": {Outside: boolPtr(true)},
		},
	}
	h := Build(Input{Sketch: "s", SketchVersion: 7, Res: res, Catalogue: cat, Decisions: dec, Summary: sketch.Summary{Parts: []sketch.PartInfo{
		part("U1", "ModuleX", nil),
		part("BAT1", "holder", nil),
		part("R1", "ResistorModuleID", map[string]string{"resistance": "10k"}),
	}}})

	if h.Wiring != WiringSoldered || h.WiringSource != SourceDecided {
		t.Errorf("wiring = %s (%s)", h.Wiring, h.WiringSource)
	}
	if unknownFor(h, "", "wiring") != nil {
		t.Error("decided wiring still asked")
	}
	u1 := findObject(t, h, "U1")
	if *u1.SizeMM.Z != 4.2 || u1.Source.Z != SourceMeasured || !u1.Outside {
		t.Errorf("U1 = %+v", u1)
	}
	if u1.Source.Match == nil || *u1.Source.Match != "catalogue:esp32-c3-supermini" {
		t.Errorf("U1 match = %v", u1.Source.Match)
	}
	if unknownFor(h, "U1", "size_mm.z") != nil {
		t.Error("measured height still asked")
	}
	bat := findObject(t, h, "BAT1")
	if bat.Name != "3 x AAA battery holder" || *bat.Source.Match != "catalogue:holder-3xAAA" || *bat.SizeMM.X != 48 {
		t.Errorf("BAT1 via as = %+v", bat)
	}
	if len(h.Excluded) != 1 || h.Excluded[0] != (Excluded{"R1", "left out in enclosure.json"}) {
		t.Errorf("excluded = %+v", h.Excluded)
	}
	if len(h.Orphans) != 1 || h.Orphans[0].Title != "GONE" {
		t.Errorf("orphans = %+v", h.Orphans)
	}
	if h.SketchVersion != 7 {
		t.Errorf("sketch version = %d", h.SketchVersion)
	}
}

func TestUnknownAsAndDefaultWiring(t *testing.T) {
	h := Build(Input{Sketch: "s", Summary: sketch.Summary{Parts: []sketch.PartInfo{part("X1", "nothing", nil)}},
		Decisions: Decisions{Objects: map[string]Decision{"X1": {As: strOf("no-such-entry")}}}})
	if h.WiringSource != SourceDefault || h.Wiring != WiringDupont {
		t.Errorf("wiring = %s (%s)", h.Wiring, h.WiringSource)
	}
	// sketch-wide questions come first
	if len(h.Unknowns) < 2 || h.Unknowns[0].Title != "" || h.Unknowns[0].Field != "wiring" || h.Unknowns[0].Typical != WiringDupont {
		t.Fatalf("unknowns = %+v", h.Unknowns)
	}
	if u := unknownFor(h, "X1", "as"); u == nil || u.Typical != "" {
		t.Errorf("bad as not reported: %+v", h.Unknowns)
	}
}

func TestGuessedOpeningNeedsItsFace(t *testing.T) {
	res := fakeRes{fzp: map[string]*parts.FZP{
		"tact": mustFZP(t, def("tact", "Tactile switch", "Switch")),
	}}
	h := Build(Input{Sketch: "s", Res: res, Summary: sketch.Summary{Parts: []sketch.PartInfo{part("SW2", "tact", nil)}}})
	o := findObject(t, h, "SW2")
	if len(o.Openings) != 1 || o.Openings[0].Face != nil || o.Openings[0].Source != "guess" || o.Openings[0].AtMM != nil {
		t.Fatalf("openings = %+v", o.Openings)
	}
	if p := o.Openings[0].ProtrudesMM; p == nil || *p != 0 {
		t.Errorf("guessed opening protrudes = %v, want 0", p)
	}
	u := unknownFor(h, "SW2", "openings[0]")
	if u == nil || u.Typical != "+z" {
		t.Errorf("face question = %+v", u)
	} else if want := "which face of SW2 (Tactile switch) has its control opening, and where is the hole on it (at_mm, hole_mm)?"; u.Ask != want {
		t.Errorf("face ask = %q", u.Ask)
	}
	if o.Source.Match != nil {
		t.Errorf("unmatched part has a match: %v", *o.Source.Match)
	}
}

// The module id of a part beats its name pattern, and an as decision beats both.
func TestMatchOrder(t *testing.T) {
	cat, err := Load([]byte(`{"format":1,"entries":[
	 {"id":"by-name","name":"By name","kind":"part","match":{"name_regexp":"(?i)widget"},"size_mm":{"x":1,"y":2,"z":3},"openings":[],"headers":[],"needs":[]},
	 {"id":"by-module","name":"By module","kind":"part","match":{"modules":["m1"]},"size_mm":{"x":4,"y":5,"z":6},"openings":[],"headers":[],"needs":[]},
	 {"id":"manual","name":"Manual","kind":"part","manual":true,"match":{},"size_mm":{"x":7,"y":8,"z":9},"openings":[],"headers":[],"needs":[]}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	res := fakeRes{fzp: map[string]*parts.FZP{"m1": mustFZP(t, def("m1", "Widget", "part"))}}
	h := Build(Input{Sketch: "s", Res: res, Catalogue: cat, Summary: sketch.Summary{Parts: []sketch.PartInfo{part("W1", "m1", nil)}}})
	if o := findObject(t, h, "W1"); *o.Source.Match != "catalogue:by-module" {
		t.Errorf("match = %v, want the module id", *o.Source.Match)
	}
	h = Build(Input{Sketch: "s", Res: res, Catalogue: cat, Decisions: Decisions{Objects: map[string]Decision{"W1": {As: strOf("manual")}}},
		Summary: sketch.Summary{Parts: []sketch.PartInfo{part("W1", "m1", nil)}}})
	if o := findObject(t, h, "W1"); *o.Source.Match != "catalogue:manual" || o.Name != "Manual" {
		t.Errorf("as = %+v", o)
	}
}

func TestMergeDecisions(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	known := func(title string) bool { return title == "U1" || title == "BAT1" }
	chk := Check{Catalogue: cat, Known: known, SketchVersion: 5}

	d, err := Merge(Decisions{}, []byte(`{"wiring":"soldered","objects":{"U1":{"size_mm":{"z":4.2},"outside":true},"BAT1":{"as":"holder-3xAAA"}}}`), chk)
	if err != nil {
		t.Fatal(err)
	}
	if *d.Wiring != "soldered" || *d.Objects["U1"].SizeMM.Z != 4.2 || *d.Objects["U1"].Outside != true || *d.Objects["BAT1"].As != "holder-3xAAA" || d.SketchVersion != 5 {
		t.Fatalf("merged = %+v", d)
	}
	// a null field removes that field only; size_mm merges per axis
	d, err = Merge(d, []byte(`{"objects":{"U1":{"size_mm":{"x":22.5,"z":null},"outside":null}}}`), chk)
	if err != nil {
		t.Fatal(err)
	}
	u := d.Objects["U1"]
	if u.SizeMM.Z != nil || *u.SizeMM.X != 22.5 || u.Outside != nil {
		t.Errorf("after field removal = %+v", u)
	}
	// null removes a whole object and the wiring decision
	d, err = Merge(d, []byte(`{"wiring":null,"objects":{"U1":null,"BAT1":{"as":null}}}`), chk)
	if err != nil {
		t.Fatal(err)
	}
	if d.Wiring != nil || len(d.Objects) != 0 {
		t.Errorf("after removal = %+v", d)
	}
	// the input is not changed by a merge
	base, _ := Merge(Decisions{}, []byte(`{"objects":{"U1":{"outside":true}}}`), chk)
	if _, err := Merge(base, []byte(`{"objects":{"U1":null}}`), chk); err != nil || base.Objects["U1"].Outside == nil {
		t.Errorf("merge changed its input: %+v %v", base, err)
	}

	refused := map[string]string{
		`{"objects":{"NOPE":{"outside":true}}}`:            "no part titled",
		`{"wiring":"wifi"}`:                                "wiring",
		`{"objects":{"U1":{"as":"nothing"}}}`:              "no such catalogue entry",
		`{"objects":{"U1":{"size_mm":{"w":3}}}}`:           "w",
		`{"objects":{"U1":{"size_mm":{"z":-1}}}}`:          "positive",
		`{"objects":{"U1":{"source":"catalogue"}}}`:        "only \"measured\"",
		`{"objects":{"U1":{"openings":[{"kind":"usb"}]}}}`: "openings[0]",
		`{"objects":{"U1":{"kind":"gizmo"}}}`:              "kind",
		`{"colour":"red"}`:                                 "unknown field",
		`{"objects":{"U1":{"typo_field":1}}}`:              "typo_field",
		`[1,2]`:                                            "JSON object",
	}
	for patch, want := range refused {
		if _, err := Merge(Decisions{}, []byte(patch), chk); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to mention %q", patch, err, want)
		}
	}
}

func TestParseDecisionsIsStrict(t *testing.T) {
	if _, err := ParseDecisions([]byte(`{"objects":{"U1":{"outsde":true}}}`)); err == nil {
		t.Error("misspelt field accepted")
	}
	d, err := ParseDecisions([]byte(`{"sketch_version":2,"objects":{"U1":{"outside":true}}}`))
	if err != nil || d.SketchVersion != 2 || !*d.Objects["U1"].Outside {
		t.Fatalf("parse: %+v %v", d, err)
	}
	b, err := d.Marshal()
	if err != nil || !strings.HasSuffix(string(b), "}\n") {
		t.Fatalf("marshal: %q %v", b, err)
	}
}

// exampleSketch is the example's .fzz as the files it holds.
func exampleSketch(t *testing.T) (map[string][]byte, bool) {
	t.Helper()
	path := filepath.Join("..", "..", "..", "examples", "esp32-temperature-sensor", "esp32c3-dht11-sensor.fzz")
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Logf("example sketch: %v", err)
		return nil, false
	}
	defer zr.Close()
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = b
	}
	return files, true
}

// bundleRes resolves the example's own parts from the .fzz, then the parts library when there is one.
type bundleRes struct {
	files map[string][]byte
	lib   *parts.Catalog
	extra map[string]*parts.FZP
}

func (r bundleRes) FZP(id string) (*parts.FZP, string, error) {
	for name, b := range r.files {
		if strings.HasSuffix(name, ".fzp") {
			if f, err := parts.ParseFZP(b); err == nil && f.ModuleID == id {
				return f, name, nil
			}
		}
	}
	if f, ok := r.extra[id]; ok {
		return f, "", nil
	}
	if r.lib != nil {
		return r.lib.FZP(id)
	}
	return nil, "", parts.ErrNotFound
}

func (r bundleRes) SVG(id, view string) ([]byte, error) {
	f, _, err := r.FZP(id)
	if err != nil {
		return nil, err
	}
	img := f.Image(view)
	base := img[strings.LastIndex(img, "/")+1:]
	if b, ok := r.files["svg."+view+"."+base]; ok {
		return b, nil
	}
	return nil, parts.ErrNotFound
}

// buildExample builds the hand-off of the example sketch with its decisions, as the app would.
func buildExample(t *testing.T, res bundleRes) Handoff {
	t.Helper()
	files, _ := exampleSketch(t)
	s, err := sketch.Parse(string(files["sketch.fz"]))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	dec, err := ParseDecisions(readFixture(t, "example-decisions.json"))
	if err != nil {
		t.Fatal(err)
	}
	return Build(Input{Sketch: "esp32c3-dht11-sensor", SketchVersion: 1, Summary: s.Describe(res), Res: res, Catalogue: cat, Decisions: dec})
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func checkAgainstFixture(t *testing.T, h Handoff) {
	t.Helper()
	var want any
	if err := json.Unmarshal(readFixture(t, "enclosure-handoff.json"), &want); err != nil {
		t.Fatal(err)
	}
	got := jsonOf(t, h)
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.MarshalIndent(got, "", "  ")
		t.Errorf("hand-off differs from the fixture:\n%s", gb)
	}
}

// The example sketch with its decisions is the shared fixture. The library's own parts (the
// resistors) need FRITZING_TEST_DATA, so this test skips without it.
func TestExampleMatchesFixture(t *testing.T) {
	dir := os.Getenv("FRITZING_TEST_DATA")
	if dir == "" {
		t.Skip("FRITZING_TEST_DATA not set")
	}
	lib, err := parts.Open(filepath.Join(dir, "parts.db"), filepath.Join(dir, "parts"))
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	files, ok := exampleSketch(t)
	if !ok {
		t.Skip("example sketch missing")
	}
	h := buildExample(t, bundleRes{files: files, lib: lib})
	checkAgainstFixture(t, h)
}

// The same check without the library: the resistors are stood in by a definition with family
// Resistor and package THT, the two facts Build reads from the library for them. The rest of the
// example (the imported parts and the catalogue) is read from the .fzz itself.
func TestExampleMatchesFixtureWithoutLibrary(t *testing.T) {
	files, ok := exampleSketch(t)
	if !ok {
		t.Skip("example sketch missing")
	}
	standIn := map[string]*parts.FZP{
		"ResistorModuleID": mustFZP(t, def("ResistorModuleID", "Resistor", "Resistor", "package", "THT")),
	}
	h := buildExample(t, bundleRes{files: files, extra: standIn})
	checkAgainstFixture(t, h)
	if !strings.Contains(h.Summary(), "open questions") || !strings.Contains(h.Summary(), "U1 size_mm.z") {
		t.Errorf("summary = %q", h.Summary())
	}
}

// protrudes_mm comes from the catalogue, or from the person's openings in enclosure.json, which
// must say it (the openings list replaces the catalogue's whole list).
func TestOpeningProtrusionDecisions(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	res := fakeRes{fzp: map[string]*parts.FZP{
		"ModuleX": mustFZP(t, def("ModuleX", "Esp32-c3 super mini", "module")),
	}}
	chk := Check{Catalogue: cat, Known: func(title string) bool { return title == "U1" }}
	sum := sketch.Summary{Parts: []sketch.PartInfo{part("U1", "ModuleX", nil)}}

	// the catalogue's shell: the SuperMini's USB-C sticks out 0.8 mm
	h := Build(Input{Sketch: "s", Res: res, Catalogue: cat, Summary: sum})
	if o := findObject(t, h, "U1"); len(o.Openings) != 1 || *o.Openings[0].ProtrudesMM != 0.8 || o.Openings[0].Source != srcCatalogue {
		t.Fatalf("catalogue opening = %+v", o.Openings)
	}

	// the person's value replaces it
	d, err := Merge(Decisions{}, []byte(`{"objects":{"U1":{"openings":[{"kind":"usb-c","face":"-x","at_mm":[9,2.6],"hole_mm":[12.5,7],"protrudes_mm":1.5}]}}}`), chk)
	if err != nil {
		t.Fatal(err)
	}
	h = Build(Input{Sketch: "s", Res: res, Catalogue: cat, Decisions: d, Summary: sum})
	if o := findObject(t, h, "U1"); len(o.Openings) != 1 || *o.Openings[0].ProtrudesMM != 1.5 || o.Openings[0].Source != SourceDecided {
		t.Errorf("decided opening = %+v", o.Openings)
	}

	// an opening written without it is refused, not taken as flush
	if _, err := Merge(Decisions{}, []byte(`{"objects":{"U1":{"openings":[{"kind":"usb-c","face":"-x","at_mm":[9,2.6],"hole_mm":[12.5,7]}]}}}`), chk); err == nil || !strings.Contains(err.Error(), "protrudes_mm") {
		t.Errorf("opening without protrudes_mm: err = %v", err)
	}
	if _, err := Merge(Decisions{}, []byte(`{"objects":{"U1":{"openings":[{"kind":"usb-c","face":"-x","at_mm":[9,2.6],"hole_mm":[12.5,7],"protrudes_mm":-0.5}]}}}`), chk); err == nil {
		t.Error("negative protrudes_mm accepted")
	}
}
