package libdoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sample is a cut-down BOSL2 file in its documentation format.
const sample = `//////////////////////////////////////////////////////////////////////
// LibFile: shapes.scad
//   Some shapes.
// Includes:
//   include <BOSL2/std.scad>
//   include <BOSL2/shapes.scad>
// FileGroup: Basic Modeling
//////////////////////////////////////////////////////////////////////

// Section: Cubes

// Module: cuboid()
// Synopsis: Creates a cube with chamfering and roundovers.
// Topics: Shapes (3D), Attachable
// See Also: prismoid(), rounded_prism()
// Usage: Standard Cubes
//   cuboid(size, [anchor=], [spin=], [orient=]);
// Usage: Rounded Cubes
//   cuboid(size, [rounding=], [edges=]);
//
// Description:
//   Creates a cube or cuboid object, with optional chamfering or rounding.
//   You cannot mix chamfering and rounding.
//   .
//   See {{edge_profile()}} for fillets.
// Arguments:
//   size = The size of the cube, a number or length 3 vector.
//   l / length / h / height = Length of it.
//   ---
//   rounding = Radius of the edge rounding.
//     Default: No rounding.
//   anchor = Translate so anchor point is at origin.  Default: ` + "`CENTER`" + `
// Example: Simple regular cube.
//   cuboid(40);
// Example(3D,Med):
//   cuboid(40, rounding=5);
module cuboid(size=[1,1,1], rounding, anchor=CENTER) {
    cube(size, center=true);
}

function cuboid(size=[1,1,1], rounding, anchor=CENTER) = no_function("cuboid");

// Constant: FRONT
// Aliases: FWD, FORWARD
// Synopsis: The front-wards (Y-) direction vector constant ` + "`[0,-1,0]`" + `.
// Topics: Constants, Vectors
// Description: Vector pointing forward.
FRONT = [0, -1, 0];

// A helper without docs.
module rounded_slot(
    l = 10,   // length
    w = 3
) {
    square([l, w]);
}

module _private_helper() {}
function helper_fn(x, y=2) = x + y;
`

func load(t *testing.T) *Index {
	t.Helper()
	ix := &Index{byName: map[string][]*Entry{}, includes: map[string][]string{}}
	ix.Add("BOSL2/shapes.scad", sample)
	return ix
}

func TestParseDocBlock(t *testing.T) {
	ix := load(t)
	got := ix.Lookup("cuboid()")
	if len(got) != 1 {
		t.Fatalf("cuboid: %d entries, want the documented one only", len(got))
	}
	e := got[0]
	if e.Kind != "module" || e.Line != 12 || e.Synopsis != "Creates a cube with chamfering and roundovers." {
		t.Errorf("header: %+v", e)
	}
	if strings.Join(e.Topics, "|") != "Shapes (3D)|Attachable" {
		t.Errorf("topics %q", e.Topics)
	}
	if len(e.Usage) != 2 || e.Usage[1].Title != "Rounded Cubes" || e.Usage[1].Lines[0] != "cuboid(size, [rounding=], [edges=]);" {
		t.Errorf("usage %+v", e.Usage)
	}
	want := []Arg{
		{Name: "size", Desc: "The size of the cube, a number or length 3 vector."},
		{Name: "l / length / h / height", Desc: "Length of it."},
		{Name: "rounding", Desc: "Radius of the edge rounding. Default: No rounding.", Named: true},
		{Name: "anchor", Desc: "Translate so anchor point is at origin.  Default: `CENTER`", Named: true},
	}
	if len(e.Args) != len(want) {
		t.Fatalf("args %+v", e.Args)
	}
	for i := range want {
		if e.Args[i] != want[i] {
			t.Errorf("arg %d = %+v, want %+v", i, e.Args[i], want[i])
		}
	}
	if e.Description != "Creates a cube or cuboid object, with optional chamfering or rounding. You cannot mix chamfering and rounding.\n\nSee edge_profile() for fillets." {
		t.Errorf("description %q", e.Description)
	}
	if len(e.Examples) != 2 || e.Examples[0] != "// Simple regular cube.\ncuboid(40);" || e.Examples[1] != "cuboid(40, rounding=5);" {
		t.Errorf("examples %q", e.Examples)
	}
	if inc := ix.Includes(e.File); len(inc) != 2 || inc[1] != "include <BOSL2/shapes.scad>" {
		t.Errorf("includes %q", inc)
	}
}

func TestConstantAndAliases(t *testing.T) {
	ix := load(t)
	for _, n := range []string{"FRONT", "FWD", "FORWARD"} {
		got := ix.Lookup(n)
		if len(got) != 1 || got[0].Name != "FRONT" || got[0].Kind != "constant" || got[0].Description != "Vector pointing forward." {
			t.Errorf("%s: %+v", n, got)
		}
	}
}

func TestUndocumentedDeclarations(t *testing.T) {
	ix := load(t)
	got := ix.Lookup("rounded_slot")
	if len(got) != 1 || got[0].Signature != "module rounded_slot( l = 10, w = 3 )" {
		t.Fatalf("rounded_slot: %+v", got)
	}
	if got := ix.Lookup("helper_fn"); len(got) != 1 || got[0].Signature != "function helper_fn(x, y=2)" {
		t.Errorf("helper_fn: %+v", got)
	}
	if got := ix.Lookup("_private_helper"); len(got) != 0 {
		t.Errorf("private helper indexed: %+v", got)
	}
}

func TestSearch(t *testing.T) {
	ix := load(t)
	names := func(es []*Entry) string {
		var s []string
		for _, e := range es {
			s = append(s, e.Name)
		}
		return strings.Join(s, " ")
	}
	cases := map[string]string{
		"cuboid":       "cuboid",              // exact name, function stub hidden
		"round":        "rounded_slot cuboid", // name before synopsis
		"vector":       "FRONT",               // topics
		"chamfer cube": "cuboid",              // synopsis, several words
		"fillets":      "cuboid",              // description only
		"slot cube":    "cuboid rounded_slot", // one word each: documented first
		"nothing":      "",
	}
	for q, want := range cases {
		if got := names(ix.Search(q, 10)); got != want {
			t.Errorf("Search(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestFormat(t *testing.T) {
	ix := load(t)
	out := ix.Format(ix.Lookup("cuboid")[0], false)
	for _, want := range []string{
		"cuboid(): module, BOSL2/shapes.scad:12",
		"Needs: include <BOSL2/std.scad>; include <BOSL2/shapes.scad>",
		"Usage (Rounded Cubes):\n  cuboid(size, [rounding=], [edges=]);",
		"  l / length / h / height = Length of it.\n  by name only:\n  rounding = ",
		"(1 more examples with full=true)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Format lacks %q:\n%s", want, out)
		}
	}
	if full := ix.Format(ix.Lookup("cuboid")[0], true); !strings.Contains(full, "cuboid(40, rounding=5);") {
		t.Errorf("full Format lacks the second example:\n%s", full)
	}
}

func TestLoadOrderAndSkips(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write := func(path, src string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(a, "lib", "x.scad"), "module first() {}\n")
	write(filepath.Join(b, "lib", "x.scad"), "module second() {}\n")
	write(filepath.Join(b, "lib", "tests", "t.scad"), "module in_tests() {}\n")
	write(filepath.Join(b, "lib", "y.scad"), "module other() {}\n")
	ix := Load([]string{a, "", filepath.Join(a, "missing"), b})
	for name, want := range map[string]int{"first": 1, "second": 0, "in_tests": 0, "other": 1} {
		if got := len(ix.Lookup(name)); got != want {
			t.Errorf("%s: %d entries, want %d", name, got, want)
		}
	}
}

// TestRealBOSL2 parses a BOSL2 checkout when BOSL2_DIR points at one (the folder holding
// std.scad), e.g. a clone of https://github.com/BelfrySCAD/BOSL2.
func TestRealBOSL2(t *testing.T) {
	dir := os.Getenv("BOSL2_DIR")
	if dir == "" {
		t.Skip("BOSL2_DIR not set")
	}
	ix := Load([]string{filepath.Dir(dir)})
	if ix.Len() < 500 {
		t.Fatalf("only %d entries from %d files", ix.Len(), ix.Files)
	}
	e := ix.Lookup("threaded_rod")
	if len(e) != 1 || len(e[0].Usage) == 0 || len(e[0].Args) < 5 {
		t.Fatalf("threaded_rod: %+v", e)
	}
	if out := ix.Format(e[0], false); !strings.Contains(out, "include <BOSL2/threading.scad>") {
		t.Errorf("threaded_rod lacks its include:\n%s", out)
	}
	if hits := ix.Search("thread", 5); len(hits) == 0 || !strings.Contains(hits[0].Name, "thread") {
		t.Errorf("Search(thread): %v", hits)
	}
}
