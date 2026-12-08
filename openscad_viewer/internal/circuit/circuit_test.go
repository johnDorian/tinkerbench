package circuit

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/fritzing"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/render"
)

var update = flag.Bool("update", false, "rewrite testdata/circuit.scad.golden from the fixture")

const (
	fixture = "../fritzing/testdata/enclosure-handoff.json"
	golden  = "testdata/circuit.scad.golden"
)

func loadHandoff(t *testing.T, path string) fritzing.Handoff {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var h fritzing.Handoff
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&h); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestGenerateGolden(t *testing.T) {
	got, err := Generate(loadHandoff(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("circuit.scad differs from %s (run with -update after checking the change):\n%s", golden, got)
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	h := loadHandoff(t, fixture)
	a, _ := Generate(h)
	b, _ := Generate(h)
	if a != b {
		t.Fatal("two runs differ")
	}
}

// TestGenerateNamesVersion checks the machine-readable version line, which get_project and the
// import read back.
func TestGenerateNamesVersion(t *testing.T) {
	text, err := Generate(loadHandoff(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	p := Parse(text)
	if p.Sketch != "esp32c3-dht11-sensor" || p.Version != 1 || p.Wiring != "dupont" {
		t.Fatalf("parsed = %+v", p)
	}
	if !strings.Contains(text, `// circuit_sketch = "esp32c3-dht11-sensor"; circuit_version = 1;`) {
		t.Fatal("version line missing")
	}
	if got := p.Sizes["U1"]; got != [3]float64{22.5, 18, 4.5} {
		t.Fatalf("U1 size = %v (the null z must be the typical 4.5)", got)
	}
}

func TestParseLinesPointAtDeclarations(t *testing.T) {
	text, err := Generate(loadHandoff(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(text, "\n")
	p := Parse(text)
	for _, name := range []string{"U1_size", "U1_pcb", "U1_openings", "U1_outside", "circuit_wiring"} {
		n, ok := p.Lines[name]
		if !ok {
			t.Errorf("no line for %s", name)
			continue
		}
		if !strings.HasPrefix(lines[n-1], name+" = ") {
			t.Errorf("line %d for %s is %q", n, name, lines[n-1])
		}
	}
}

func TestVariableFor(t *testing.T) {
	cases := []struct{ title, field, want string }{
		{"U1", "size_mm.z", "U1_size"},
		{"U1", "pcb_thickness_mm", "U1_pcb"},
		{"U1", "openings[0].face", "U1_openings"},
		{"DHT1", "outside", "DHT1_outside"},
		{"", "wiring", "circuit_wiring"},
		{"", "something_else", ""},
		{"U1", "needs[0].face", ""},
		{"R-1", "size_mm.x", "R_1_size"},
	}
	for _, c := range cases {
		if got := VariableFor(c.title, c.field); got != c.want {
			t.Errorf("VariableFor(%q, %q) = %q, want %q", c.title, c.field, got, c.want)
		}
	}
}

func TestIdent(t *testing.T) {
	cases := map[string]string{
		"U1":       "U1",
		"DHT-1":    "DHT_1",
		"R1 (x)":   "R1__x_",
		"1A":       "c_1A",
		"":         "c_",
		"Größe":    "Gr__e",
		"_private": "_private",
	}
	for in, want := range cases {
		if got := Ident(in); got != want {
			t.Errorf("Ident(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGenerateQuotesStrings(t *testing.T) {
	h := fritzing.Handoff{Sketch: `a "quoted"\name`, SketchVersion: 2, Wiring: "soldered", WiringSource: "decided"}
	text, err := Generate(h)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `circuit_sketch = "a \"quoted\"\\name"; circuit_version = 2;`) {
		t.Fatalf("sketch not escaped:\n%s", text)
	}
	if p := Parse(text); p.Sketch != `a "quoted"\name` || p.Wiring != "soldered" {
		t.Fatalf("round trip = %+v", p)
	}
	if !strings.Contains(text, `circuit_wiring = "soldered";   // wiring: decided`) {
		t.Fatalf("wiring line:\n%s", text)
	}
}

func TestGenerateEmptyHandoff(t *testing.T) {
	text, err := Generate(fritzing.Handoff{Sketch: "empty", SketchVersion: 1, Wiring: "dupont"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "module circuit_ref(title) {\n    echo(") {
		t.Fatalf("empty helpers:\n%s", text)
	}
}

func TestGenerateRejects(t *testing.T) {
	base := loadHandoff(t, fixture)
	obj := base.Objects[3] // U1

	dup := base
	a, b := obj, obj
	a.Title, b.Title = "A-1", "A_1"
	a.Size.Z, b.Size.Z = ptr(4.5), ptr(4.5) // no typical is given for these titles
	dup.Objects = []fritzing.Object{a, b}
	if _, err := Generate(dup); err == nil || !strings.Contains(err.Error(), "rename") {
		t.Errorf("duplicate names: err = %v", err)
	}

	badFace := base
	o := obj
	face := "top"
	o.Openings = []fritzing.Opening{{Kind: "usb", Face: &face}}
	badFace.Objects = []fritzing.Object{o}
	if _, err := Generate(badFace); err == nil || !strings.Contains(err.Error(), `"top"`) {
		t.Errorf("bad face: err = %v", err)
	}

	noTypical := base
	noTypical.Unknowns = nil
	if _, err := Generate(noTypical); err == nil || !strings.Contains(err.Error(), "typical") {
		t.Errorf("null size without typical: err = %v", err)
	}
}

// TestGenerateUnknownOpening keeps an opening whose face or position is not known in the list,
// as undef, and leaves it out of the cutters with a comment.
func TestGenerateUnknownOpening(t *testing.T) {
	h := loadHandoff(t, fixture)
	h.Objects[3].Openings = append(h.Objects[3].Openings, fritzing.Opening{Kind: "reset", Source: "catalogue"})
	text, err := Generate(h)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `["reset", undef, undef, undef, undef]`) {
		t.Errorf("list entry:\n%s", text)
	}
	if !strings.Contains(text, "// reset: face or position unknown, not cut") {
		t.Errorf("cutter comment missing:\n%s", text)
	}
}

// TestCutterFaces checks the at_mm rule per face: the hole centre sits at the stated distance
// from the lower-left corner seen from outside.
func TestCutterFaces(t *testing.T) {
	cases := []struct {
		face         string
		centre, size []string
	}{
		{"-x", []string{"-wall / 2", "P_size[1] - 9", "2.6"}, []string{"wall", "12.5", "7"}},
		{"+x", []string{"P_size[0] + wall / 2", "9", "2.6"}, []string{"wall", "12.5", "7"}},
		{"-y", []string{"9", "-wall / 2", "2.6"}, []string{"12.5", "wall", "7"}},
		{"+y", []string{"P_size[0] - 9", "P_size[1] + wall / 2", "2.6"}, []string{"12.5", "wall", "7"}},
		{"-z", []string{"P_size[0] - 9", "2.6", "-wall / 2"}, []string{"12.5", "7", "wall"}},
		{"+z", []string{"9", "2.6", "P_size[2] + wall / 2"}, []string{"12.5", "7", "wall"}},
	}
	for _, c := range cases {
		centre, size := cutter("P", c.face, [2]float64{9, 2.6}, [2]float64{12.5, 7})
		if strings.Join(centre, "|") != strings.Join(c.centre, "|") || strings.Join(size, "|") != strings.Join(c.size, "|") {
			t.Errorf("%s: centre %v size %v, want %v %v", c.face, centre, size, c.centre, c.size)
		}
	}
}

func TestDiff(t *testing.T) {
	prevText, err := Generate(loadHandoff(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	h := loadHandoff(t, fixture)
	h.SketchVersion = 2
	h.Wiring = "soldered"
	h.Objects = h.Objects[1:]                       // drop BAT1
	h.Objects[2].Size.X = ptr(24.0)                 // U1 is now 24 mm long
	h.Objects[2].Openings[0].ProtrudesMM = ptr(1.2) // U1's USB-C shell sticks out further
	led := h.Objects[0]
	led.Title, led.Name = "LED1", "LED"
	h.Objects = append(h.Objects, led)
	nextText, err := Generate(h)
	if err != nil {
		t.Fatal(err)
	}

	c := Diff(Parse(prevText), Parse(nextText))
	if c.FromVersion != 1 || c.WiringFrom != "dupont" {
		t.Errorf("version/wiring = %d %q", c.FromVersion, c.WiringFrom)
	}
	if strings.Join(c.Added, ",") != "LED1" || strings.Join(c.Removed, ",") != "BAT1" {
		t.Errorf("added %v removed %v", c.Added, c.Removed)
	}
	if len(c.Sizes) != 1 || c.Sizes[0].ID != "U1" || c.Sizes[0].From != [3]float64{22.5, 18, 4.5} || c.Sizes[0].To != [3]float64{24, 18, 4.5} {
		t.Errorf("sizes = %+v", c.Sizes)
	}
	if strings.Join(c.Openings, ",") != "U1" {
		t.Errorf("openings changed = %v", c.Openings)
	}
	if c.Empty() {
		t.Error("Empty() on a changed file")
	}
	if same := Diff(Parse(prevText), Parse(prevText)); !same.Empty() {
		t.Errorf("identical files differ: %+v", same)
	}
}

func ptr[T any](v T) *T { return &v }

// TestGeneratedRenders renders a case that includes the generated file with the real openscad.
// Skipped when openscad is not installed.
func TestGeneratedRenders(t *testing.T) {
	bin, err := exec.LookPath("openscad")
	if err != nil {
		t.Skip("openscad not installed")
	}
	text, err := Generate(loadHandoff(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	empty, err := Generate(fritzing.Handoff{Sketch: "empty", SketchVersion: 1, Wiring: "dupont"})
	if err != nil {
		t.Fatal(err)
	}
	main := "include <circuit.scad>\n" +
		"circuit_ref(\"U1\");\n" +
		"translate([0, 40, 0]) U1_body();\n" +
		"circuit_clearance(\"SW1\", 0.5);\n" +
		"difference() {\n" +
		"    translate([-5, -5, -5]) cube([60, 60, 20]);\n" +
		"    U1_cutters(2);\n" +
		"    SW1_cutters(2);\n" +
		"}\n"
	r := render.New(bin, 2*time.Minute, 1)
	for _, c := range []struct{ name, circuit, main string }{
		{"fixture", text, main},
		{"empty", empty, "include <circuit.scad>\ncircuit_ref(\"x\");\ncube(5);\n"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(c.circuit), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.scad"), []byte(c.main), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := r.Render(context.Background(), dir, "main.scad", nil)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !res.OK || len(res.Errors) > 0 || res.Stats == nil {
			t.Fatalf("%s: render failed: errors %v\n%s", c.name, res.Errors, res.Log)
		}
	}
}
