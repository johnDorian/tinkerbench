package mcp

import (
	"context"
	"errors"
	"fmt"

	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/circuit"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/fritzing"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/project"
)

// SetFritzing turns on import_circuit: the client of the Fritzing workbench whose sketches the
// tool reads. Without it the tool is not listed.
func (m *Server) SetFritzing(c *fritzing.Client) { m.circuit = c }

const importCircuitDesc = `Fetch the enclosure hand-off of a Fritzing sketch (the parts that go in a case: size, openings, what each needs, and the values nobody has measured yet) and write it as circuit.scad in this project. It is a normal versioned save and is rendered like any other. circuit.scad is generated: each import overwrites it, so design the case around its circuit_* modules and variables (include <circuit.scad>, never use: variables would be missing) and never retype its numbers.
The result lists the objects (id is the name used in the file, e.g. U1 for U1_size), each unknown with the circuit.scad line of its value (it is used as a typical value until measured: ask the person about it with add_comment on that line), and what changed since the last import (parts added or removed, sizes changed, wiring). An unchanged hand-off writes nothing.`

// circuitTool is the import_circuit tool definition, listed only when the Fritzing workbench is configured.
func circuitTool() map[string]any {
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	return map[string]any{
		"name":        "import_circuit",
		"description": importCircuitDesc,
		"inputSchema": obj(map[string]any{
			"project": str("OpenSCAD project to write circuit.scad into (lowercase letters, digits, - and _)"),
			"sketch":  str("Fritzing project name of the circuit (the sketch whose enclosure is wanted)"),
			"by":      str("Who makes the change (your agent name); shown in the history"),
		}, "project", "sketch"),
		"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false},
	}
}

type importReport struct {
	Sketch        string           `json:"sketch"`
	SketchVersion int              `json:"sketch_version"`
	Wiring        string           `json:"wiring"`
	File          string           `json:"file"`
	Written       bool             `json:"written"`
	Version       *project.Version `json:"version,omitempty"`
	Changes       changesReport    `json:"changes"`
	Objects       []objectReport   `json:"objects"`
	Unknowns      []unknownReport  `json:"unknowns"`
	Render        any              `json:"render,omitempty"`
}

type changesReport struct {
	FirstImport bool                 `json:"first_import"`
	FromVersion *int                 `json:"from_version"` // sketch version of the previous circuit.scad, null when unknown
	Added       []string             `json:"added"`        // identifiers of parts that are new
	Removed     []string             `json:"removed"`      // identifiers of parts that are gone
	Sizes       []circuit.SizeChange `json:"sizes"`
	WiringFrom  string               `json:"wiring_from,omitempty"` // the previous wiring, when it changed
}

type objectReport struct {
	Title   string     `json:"title"`
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Kind    string     `json:"kind"`
	Size    [3]float64 `json:"size"` // as circuit.scad holds it (typical values included)
	Outside bool       `json:"outside"`
}

type unknownReport struct {
	Title   string `json:"title"`
	Field   string `json:"field"`
	Ask     string `json:"ask"`
	Typical any    `json:"typical"`
	Line    *int   `json:"line"` // circuit.scad line of the value, null when the file has none
}

// importCircuit answers import_circuit: fetch, generate, compare with the file it replaces,
// save as a version (unless nothing changed) and report.
func (m *Server) importCircuit(ctx context.Context, a args) ([]any, error) {
	if m.circuit == nil {
		return nil, errors.New("import_circuit needs the Fritzing workbench: set FRITZING_URL on the server")
	}
	p := a.str("project")
	sketch := a.str("sketch")
	if sketch == "" {
		return nil, errors.New("sketch is required: the Fritzing project name of the circuit")
	}
	if _, err := m.app.Store.Get(p); err != nil {
		return nil, err
	}
	h, err := m.circuit.Enclosure(ctx, sketch)
	if errors.Is(err, fritzing.ErrNotFound) {
		return nil, fmt.Errorf("Fritzing has no sketch %q", sketch)
	}
	if err != nil {
		return nil, err
	}
	content, err := circuit.Generate(h)
	if err != nil {
		return nil, err
	}

	rep := importReport{Sketch: h.Sketch, SketchVersion: h.SketchVersion, Wiring: h.Wiring, File: circuit.FileName}
	prev, err := m.app.Store.ReadFile(p, circuit.FileName)
	first := errors.Is(err, project.ErrNotFound)
	if err != nil && !first {
		return nil, err
	}
	parsed := circuit.Parse(content)
	rep.Changes = changesReport{Added: []string{}, Removed: []string{}, Sizes: []circuit.SizeChange{}, FirstImport: first}
	if !first {
		prevParsed := circuit.Parse(prev)
		d := circuit.Diff(prevParsed, parsed)
		if prevParsed.Version > 0 {
			v := prevParsed.Version
			rep.Changes.FromVersion = &v
		}
		rep.Changes.Added, rep.Changes.Removed, rep.Changes.Sizes, rep.Changes.WiringFrom = nonNil(d.Added), nonNil(d.Removed), d.Sizes, d.WiringFrom
	}

	var summaryText string
	if !first && prev == content {
		summaryText = circuit.FileName + " is unchanged: the hand-off matches the file, nothing was saved."
	} else {
		note := fmt.Sprintf("import from Fritzing sketch %s v%d", h.Sketch, h.SketchVersion)
		res, err := m.app.WriteFile(ctx, p, circuit.FileName, content, a.by(), note, a.mode())
		if err != nil {
			return nil, err
		}
		rep.Written = true
		rep.Version = &res.Version
		rep.Render = summary(res.Render)
		summaryText = fmt.Sprintf("%s written as version %d from Fritzing sketch %s v%d.", circuit.FileName, res.Version.N, h.Sketch, h.SketchVersion)
	}

	for _, o := range h.Objects {
		id := circuit.Ident(o.Title)
		rep.Objects = append(rep.Objects, objectReport{Title: o.Title, ID: id, Name: o.Name, Kind: o.Kind, Size: parsed.Sizes[id], Outside: o.Outside})
	}
	if rep.Objects == nil {
		rep.Objects = []objectReport{}
	}
	rep.Unknowns = []unknownReport{}
	for _, u := range h.Unknowns {
		ur := unknownReport{Title: u.Title, Field: u.Field, Ask: u.Ask, Typical: u.Typical}
		if line, ok := parsed.Lines[circuit.VariableFor(u.Title, u.Field)]; ok {
			ur.Line = &line
		}
		rep.Unknowns = append(rep.Unknowns, ur)
	}
	return []any{text(summaryText), jsonText(rep)}, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
