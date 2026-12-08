package mcp

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/app"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/events"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/project"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/render"
)

func lookupServer(t *testing.T) *httptest.Server {
	t.Helper()
	store, err := project.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lib := t.TempDir()
	if err := render.InstallLibrary(lib); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(lib, "BOSL2"), 0o755)
	os.WriteFile(filepath.Join(lib, "BOSL2", "shapes3d.scad"), []byte(`// Includes:
//   include <BOSL2/std.scad>

// Module: cyl()
// Synopsis: Creates an attachable cylinder with roundovers.
// Usage:
//   cyl(l, r, [rounding=]);
// Arguments:
//   l = Length of cylinder.
//   r = Radius of cylinder.
//   ---
//   rounding = Radius of the edge rounding.
module cyl(l, r, rounding) {}
`), 0o644)
	a := app.New(store, render.New("openscad-not-used", 0, 1), events.NewHub())
	m := New(a, "http://localhost:8020", "220x220", "test")
	m.SetLibraryPaths([]string{lib})
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv
}

func TestLookupModule(t *testing.T) {
	srv := lookupServer(t)
	out := textOf(callTool(t, srv, "lookup_module", map[string]any{"name": "cyl(), part"}))
	for _, want := range []string{
		"cyl(): module, BOSL2/shapes3d.scad:4",
		"Needs: include <BOSL2/std.scad>",
		"  r = Radius of cylinder.\n  by name only:\n  rounding = ",
		"part(): module, workbench.scad:", // the workbench's own doc block
		"part(name) CHILDREN;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lookup lacks %q:\n%s", want, out)
		}
	}

	out = textOf(callTool(t, srv, "lookup_module", map[string]any{"name": "cylinder_rounded"}))
	if !strings.Contains(out, "not found") || !strings.Contains(out, "cyl() [module, BOSL2/shapes3d.scad]") {
		t.Errorf("unknown name should suggest close matches:\n%s", out)
	}

	out = textOf(callTool(t, srv, "lookup_module", map[string]any{"query": "cylinder"}))
	if !strings.HasPrefix(out, "cyl() [module, BOSL2/shapes3d.scad] Creates an attachable cylinder") {
		t.Errorf("search:\n%s", out)
	}

	res := call(t, srv, "tools/call", map[string]any{"name": "lookup_module", "arguments": map[string]any{}})
	if isErr, _ := res["isError"].(bool); !isErr {
		t.Errorf("no name and no query should be an error: %v", res)
	}
}
