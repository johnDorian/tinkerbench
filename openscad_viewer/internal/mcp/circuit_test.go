package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/app"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/circuit"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/events"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/fritzing"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/project"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/render"
)

const (
	fixturePath = "../fritzing/testdata/enclosure-handoff.json"
	goldenPath  = "../circuit/testdata/circuit.scad.golden"
	sketchName  = "esp32c3-dht11-sensor"
)

// fritzingStub serves the hand-off at /api/projects/<sketch>/enclosure from *h, as the Fritzing
// workbench does, and 404 for any other sketch.
func fritzingStub(t *testing.T, h *fritzing.Handoff) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/projects/"+sketchName+"/enclosure" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(*h)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func loadFixtureHandoff(t *testing.T) fritzing.Handoff {
	t.Helper()
	b, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	var h fritzing.Handoff
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	return h
}

// circuitServer is an MCP server with a project "case" and import_circuit pointed at the stub.
func circuitServer(t *testing.T, h *fritzing.Handoff, r *render.Renderer) (*httptest.Server, *app.App) {
	t.Helper()
	srv, a, _ := circuitServerAt(t, fritzingStub(t, h).URL, r)
	return srv, a
}

// circuitServerAt is circuitServer with the Fritzing URL chosen by the test. It also returns the
// Server, so a test can change the Fritzing client or the check timeout.
func circuitServerAt(t *testing.T, fritzingURL string, r *render.Renderer) (*httptest.Server, *app.App, *Server) {
	t.Helper()
	store, err := project.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("case", "", "include <circuit.scad>\ncube(10);\n", "test"); err != nil {
		t.Fatal(err)
	}
	if r == nil {
		r = render.New("openscad-not-used", 0, 1)
	}
	a := app.New(store, r, events.NewHub())
	m := New(a, "http://localhost:8020", "220x220", "test")
	m.SetFritzing(fritzing.New(fritzingURL))
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv, a, m
}

// reportOf decodes the JSON block of an import_circuit result.
func reportOf(t *testing.T, content []any) map[string]any {
	t.Helper()
	for _, c := range content {
		m := c.(map[string]any)
		if s, _ := m["text"].(string); strings.HasPrefix(s, "{") {
			var out map[string]any
			if err := json.Unmarshal([]byte(s), &out); err != nil {
				t.Fatal(err)
			}
			return out
		}
	}
	t.Fatalf("no JSON report in %v", content)
	return nil
}

// lineOf returns the text of a 1-based line of a file, for checking an unknown's line.
func lineOf(text string, n float64) string {
	lines := strings.Split(text, "\n")
	if int(n) < 1 || int(n) > len(lines) {
		return ""
	}
	return lines[int(n)-1]
}

func TestToolListedOnlyWhenFritzingIsConfigured(t *testing.T) {
	has := func(srv *httptest.Server) bool {
		res := call(t, srv, "tools/list", nil)
		for _, raw := range res["tools"].([]any) {
			if raw.(map[string]any)["name"] == "import_circuit" {
				return true
			}
		}
		return false
	}
	plain, _ := testServer(t)
	if has(plain) {
		t.Error("import_circuit is listed without FRITZING_URL")
	}
	h := loadFixtureHandoff(t)
	configured, _ := circuitServer(t, &h, nil)
	if !has(configured) {
		t.Error("import_circuit is not listed with FRITZING_URL set")
	}
}

func TestInstructionsMentionImportCircuit(t *testing.T) {
	srv, _ := testServer(t)
	res := call(t, srv, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	ins, _ := res["instructions"].(string)
	for _, want := range []string{"import_circuit", "include <circuit.scad>", "circuit_stale"} {
		if !strings.Contains(ins, want) {
			t.Errorf("the server instructions never mention %q", want)
		}
	}
}

func TestImportCircuit(t *testing.T) {
	h := loadFixtureHandoff(t)
	srv, a := circuitServer(t, &h, nil)

	content := callTool(t, srv, "import_circuit", map[string]any{"project": "case", "sketch": sketchName, "render": false, "by": "test"})
	rep := reportOf(t, content)
	if rep["written"] != true || rep["file"] != "circuit.scad" || rep["sketch_version"] != float64(1) {
		t.Fatalf("report = %v", rep)
	}
	changes := rep["changes"].(map[string]any)
	if changes["first_import"] != true || changes["from_version"] != nil {
		t.Errorf("first import changes = %v", changes)
	}
	for _, k := range []string{"added", "removed", "sizes"} {
		if changes[k] == nil {
			t.Errorf("changes.%s is null, want []", k)
		}
	}

	written, err := a.Store.ReadFile("case", "circuit.scad")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if written != string(want) {
		t.Fatal("circuit.scad saved differs from the golden file")
	}

	objects := rep["objects"].([]any)
	if len(objects) != 4 {
		t.Fatalf("objects = %v", objects)
	}
	u1 := objects[3].(map[string]any)
	if u1["id"] != "U1" || u1["size"].([]any)[2] != 4.5 {
		t.Errorf("U1 = %v", u1)
	}

	// Every unknown points at the line that holds its value.
	unknowns := rep["unknowns"].([]any)
	if len(unknowns) != 2 {
		t.Fatalf("unknowns = %v", unknowns)
	}
	for _, raw := range unknowns {
		u := raw.(map[string]any)
		line, ok := u["line"].(float64)
		if !ok {
			t.Fatalf("unknown %v has no line", u)
		}
		text := lineOf(written, line)
		switch u["field"] {
		case "size_mm.z":
			if !strings.HasPrefix(text, "U1_size = [22.5, 18, 4.5];") {
				t.Errorf("size_mm.z line %v = %q", line, text)
			}
		case "wiring":
			if !strings.HasPrefix(text, "circuit_wiring = \"dupont\";") {
				t.Errorf("wiring line %v = %q", line, text)
			}
		}
	}

	// The same hand-off again writes nothing.
	versions := len(mustHistory(t, a))
	content = callTool(t, srv, "import_circuit", map[string]any{"project": "case", "sketch": sketchName, "render": false})
	rep = reportOf(t, content)
	if rep["written"] != false || len(mustHistory(t, a)) != versions {
		t.Errorf("unchanged import wrote a version: %v", rep)
	}
	if !strings.Contains(textOf(content), "unchanged") {
		t.Errorf("summary does not say unchanged: %q", textOf(content))
	}

	// A changed hand-off: BAT1 removed, U1 longer, sketch version 2.
	// The stub serves h itself, so changing it changes what Fritzing answers.
	h.SketchVersion = 2
	h.Objects = h.Objects[1:]
	h.Objects[2].Size.X = ptr(24.0) // U1 is now 24 mm long
	content = callTool(t, srv, "import_circuit", map[string]any{"project": "case", "sketch": sketchName, "render": false})
	rep = reportOf(t, content)
	changes = rep["changes"].(map[string]any)
	if rep["written"] != true || changes["first_import"] != false || changes["from_version"] != float64(1) {
		t.Fatalf("changed report = %v", rep)
	}
	if got := changes["removed"].([]any); len(got) != 1 || got[0] != "BAT1" {
		t.Errorf("removed = %v", got)
	}
	sizes := changes["sizes"].([]any)
	if len(sizes) != 1 || sizes[0].(map[string]any)["id"] != "U1" {
		t.Errorf("sizes = %v", sizes)
	}
	written, _ = a.Store.ReadFile("case", "circuit.scad")
	if !strings.Contains(written, "circuit_version = 2;") || strings.Contains(written, "BAT1_size") {
		t.Errorf("file after the change:\n%s", written)
	}
	if !strings.Contains(written, "U1_size = [24, 18, 4.5];") {
		t.Errorf("U1 size not updated:\n%s", written)
	}
}

func TestImportCircuitErrors(t *testing.T) {
	h := loadFixtureHandoff(t)
	srv, _ := circuitServer(t, &h, nil)
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"no sketch", map[string]any{"project": "case", "render": false}, "sketch is required"},
		{"unknown sketch", map[string]any{"project": "case", "sketch": "nope", "render": false}, "no sketch"},
		{"unknown project", map[string]any{"project": "missing", "sketch": sketchName, "render": false}, "not found"},
	}
	for _, c := range cases {
		res := call(t, srv, "tools/call", map[string]any{"name": "import_circuit", "arguments": c.args})
		if res["isError"] != true || !strings.Contains(textOf(res["content"].([]any)), c.want) {
			t.Errorf("%s: result = %v, want an error containing %q", c.name, res, c.want)
		}
	}

	// Without a Fritzing workbench the tool is refused, even when called by name.
	plain, _ := testServer(t)
	res := call(t, plain, "tools/call", map[string]any{"name": "import_circuit", "arguments": map[string]any{"project": "tag", "sketch": sketchName}})
	if res["isError"] != true || !strings.Contains(textOf(res["content"].([]any)), "FRITZING_URL") {
		t.Errorf("without FRITZING_URL: %v", res)
	}
}

// TestImportCircuitRenders saves the import through the real openscad, so the case renders
// with the generated file. Skipped when openscad is not installed.
func TestImportCircuitRenders(t *testing.T) {
	bin, err := exec.LookPath("openscad")
	if err != nil {
		t.Skip("openscad not installed")
	}
	h := loadFixtureHandoff(t)
	srv, _ := circuitServer(t, &h, render.New(bin, 2*time.Minute, 1))
	content := callTool(t, srv, "import_circuit", map[string]any{"project": "case", "sketch": sketchName})
	rep := reportOf(t, content)
	r, ok := rep["render"].(map[string]any)
	if !ok || r["ok"] != true {
		t.Fatalf("render = %v", rep["render"])
	}
}

func mustHistory(t *testing.T, a *app.App) []project.Version {
	t.Helper()
	vs, err := a.Store.History("case", "circuit.scad")
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func ptr[T any](v T) *T { return &v }

// projectReport calls get_project and decodes its JSON block.
func projectReport(t *testing.T, srv *httptest.Server) map[string]any {
	t.Helper()
	return reportOf(t, callTool(t, srv, "get_project", map[string]any{"project": "case"}))
}

// slowFritzing answers every request only after the client has gone away or 5 s have passed.
func slowFritzing(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestGetProjectCircuitStale covers the states of circuit_stale: fresh, a moved sketch, a changed
// decision with the same version, and a Fritzing that is down or slow (null with a note, never an
// error).
func TestGetProjectCircuitStale(t *testing.T) {
	h := loadFixtureHandoff(t)
	stub := fritzingStub(t, &h)
	srv, _, m := circuitServerAt(t, stub.URL, nil)
	imp := func() {
		callTool(t, srv, "import_circuit", map[string]any{"project": "case", "sketch": sketchName, "render": false})
	}
	imp()

	rep := projectReport(t, srv)
	if rep["has_circuit"] != true || rep["circuit_sketch"] != sketchName || rep["circuit_version"] != float64(1) {
		t.Fatalf("after import: %v", rep)
	}
	if rep["circuit_stale"] != false {
		t.Errorf("fresh import: circuit_stale = %v", rep["circuit_stale"])
	}
	if _, ok := rep["circuit_check"]; ok {
		t.Errorf("fresh import has a circuit_check note: %v", rep["circuit_check"])
	}

	h.SketchVersion = 2 // the sketch moved on
	rep = projectReport(t, srv)
	if rep["circuit_stale"] != true || rep["circuit_version"] != float64(1) {
		t.Errorf("sketch moved on: %v", rep)
	}

	imp() // circuit.scad now at v2 and fresh again
	if rep = projectReport(t, srv); rep["circuit_stale"] != false || rep["circuit_version"] != float64(2) {
		t.Errorf("re-import: %v", rep)
	}

	h.Wiring = "soldered" // a decision changed in Fritzing, the version did not
	if rep = projectReport(t, srv); rep["circuit_stale"] != true {
		t.Errorf("decision changed: %v", rep)
	}

	// Fritzing down: the port refuses connections.
	down := httptest.NewServer(http.NotFoundHandler())
	downURL := down.URL
	down.Close()
	m.SetFritzing(fritzing.New(downURL))
	rep = projectReport(t, srv)
	if v, ok := rep["circuit_stale"]; !ok || v != nil {
		t.Errorf("Fritzing down: circuit_stale = %v (present %v), want null", v, ok)
	}
	if note, _ := rep["circuit_check"].(string); !strings.Contains(note, "staleness not checked") {
		t.Errorf("Fritzing down: circuit_check = %q", note)
	}

	// Fritzing slow: the answer comes after the short timeout, not after the handler's own 5 s.
	m.circuitTimeout = 50 * time.Millisecond
	m.SetFritzing(fritzing.New(slowFritzing(t).URL))
	start := time.Now()
	rep = projectReport(t, srv)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("slow Fritzing held get_project for %v", elapsed)
	}
	if v, ok := rep["circuit_stale"]; !ok || v != nil {
		t.Errorf("Fritzing slow: circuit_stale = %v (present %v), want null", v, ok)
	}
	if note, _ := rep["circuit_check"].(string); !strings.Contains(note, "did not answer within") {
		t.Errorf("Fritzing slow: circuit_check = %q", note)
	}
}

// TestDefaultCircuitTimeoutIsShort keeps the default at about 2 s, as the plan asks.
func TestDefaultCircuitTimeoutIsShort(t *testing.T) {
	m := New(nil, "http://localhost:8020", "220x220", "test")
	if m.circuitTimeout != 2*time.Second {
		t.Errorf("circuitTimeout = %v, want 2s", m.circuitTimeout)
	}
}

// TestGetProjectCircuitWithoutFritzing: the file's sketch and version are reported, but there is
// no staleness check to make without a workbench.
func TestGetProjectCircuitWithoutFritzing(t *testing.T) {
	h := loadFixtureHandoff(t)
	text, err := circuit.Generate(h)
	if err != nil {
		t.Fatal(err)
	}
	srv, a := testServer(t)
	if _, err := a.Store.Create("case", "", "include <circuit.scad>\ncube(10);\n", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.WriteFile("case", "circuit.scad", text, "test", ""); err != nil {
		t.Fatal(err)
	}
	rep := reportOf(t, callTool(t, srv, "get_project", map[string]any{"project": "case"}))
	if rep["has_circuit"] != true || rep["circuit_sketch"] != sketchName || rep["circuit_version"] != float64(1) {
		t.Errorf("report = %v", rep)
	}
	if _, ok := rep["circuit_stale"]; ok {
		t.Errorf("circuit_stale without a Fritzing workbench: %v", rep["circuit_stale"])
	}

	rep = reportOf(t, callTool(t, srv, "get_project", map[string]any{"project": "tag"}))
	if rep["has_circuit"] != false {
		t.Errorf("project without circuit.scad: %v", rep)
	}
	if _, ok := rep["circuit_sketch"]; ok {
		t.Errorf("project without circuit.scad reports a sketch")
	}
}

// TestHandEditOfCircuitWarns: a save of circuit.scad by hand is kept, with a warning first in the
// result; the same tools on another file, and the import itself, carry no such warning.
func TestHandEditOfCircuitWarns(t *testing.T) {
	h := loadFixtureHandoff(t)
	srv, a := circuitServer(t, &h, nil)
	imp := callTool(t, srv, "import_circuit", map[string]any{"project": "case", "sketch": sketchName, "render": false})
	if strings.HasPrefix(textOf(imp[:1]), "warning:") {
		t.Errorf("import_circuit carries the hand-edit warning: %q", textOf(imp[:1]))
	}

	warned := func(content []any) bool {
		t.Helper()
		first, _ := content[0].(map[string]any)
		s, _ := first["text"].(string)
		return strings.HasPrefix(s, "warning: circuit.scad is generated by import_circuit")
	}
	text, _ := a.Store.ReadFile("case", "circuit.scad")

	edited := callTool(t, srv, "edit_file", map[string]any{"project": "case", "file": "circuit.scad", "old_string": "U1_pcb = 1;", "new_string": "U1_pcb = 1.5;", "render": false})
	if !warned(edited) {
		t.Errorf("edit_file on circuit.scad: no warning: %q", textOf(edited))
	}
	if got, _ := a.Store.ReadFile("case", "circuit.scad"); !strings.Contains(got, "U1_pcb = 1.5;") {
		t.Error("the hand edit was not kept")
	}

	vars := callTool(t, srv, "set_variables", map[string]any{"project": "case", "file": "circuit.scad", "values": map[string]any{"U1_pcb": 1.2}, "render": false})
	if !warned(vars) {
		t.Errorf("set_variables on circuit.scad: no warning: %q", textOf(vars))
	}

	written := callTool(t, srv, "write_file", map[string]any{"project": "case", "file": "circuit.scad", "content": text + "\n// by hand\n", "render": false})
	if !warned(written) {
		t.Errorf("write_file on circuit.scad: no warning: %q", textOf(written))
	}

	other := callTool(t, srv, "write_file", map[string]any{"project": "case", "file": "main.scad", "content": "cube(3);\n", "render": false})
	if warned(other) {
		t.Error("write_file on main.scad carries the circuit warning")
	}
}
