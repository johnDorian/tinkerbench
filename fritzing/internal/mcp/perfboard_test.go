package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/app"
	"github.com/johnDorian/tinkerbench/fritzing/internal/events"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// A two-pin part at 10.16 mm pitch, kept in the project itself so no parts library is needed.
const testPairFZP = `<module moduleId="pair"><title>Pair</title><label>R</label>
<views><breadboardView><layers image="pair.svg"><layer layerId="breadboard"/></layers></breadboardView></views>
<connectors>
<connector id="connector0" name="A"><views><breadboardView><p layer="breadboard" svgId="pinA"/></breadboardView></views></connector>
<connector id="connector1" name="B"><views><breadboardView><p layer="breadboard" svgId="pinB"/></breadboardView></views></connector>
</connectors></module>`

const testPairSVG = `<svg width="48px" height="12px" viewBox="0 0 48 12"><rect id="body" x="0" y="0" width="48" height="12"/>
<rect id="pinA" x="0.5" y="4.5" width="3" height="3"/><rect id="pinB" x="36.5" y="4.5" width="3" height="3"/></svg>`

// callTool runs one tool and returns its text result.
func callTool(t *testing.T, m *Server, name string, args map[string]any) string {
	t.Helper()
	out, err := m.call(context.Background(), name, args)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if len(out) == 0 {
		t.Fatalf("%s: no result", name)
	}
	c, _ := out[0].(map[string]any)
	s, _ := c["text"].(string)
	return s
}

func TestPlaceOnPerfboardTool(t *testing.T) {
	names := map[string]bool{}
	for _, tl := range mcpTools() {
		names[tl["name"].(string)] = true
	}
	if !names["place_on_perfboard"] {
		t.Fatal("place_on_perfboard is not registered")
	}

	st, err := project.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &app.App{Store: st, Hub: events.NewHub()}
	m := New(a, "http://localhost:8030", "test")
	ctx := context.Background()
	if _, err := a.Store.Create("p1", "", "", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WriteFile(ctx, "p1", "pair.fzp", testPairFZP, "test", "", app.NoRender); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WriteFile(ctx, "p1", "pair.svg", testPairSVG, "test", "", app.NoRender); err != nil {
		t.Fatal(err)
	}
	callTool(t, m, "add_part", map[string]any{"project": "p1", "module_id": "30.20PerfboardModuleID",
		"title": "Perf1", "properties": map[string]any{"size": "12.8"}, "render": false})
	callTool(t, m, "add_part", map[string]any{"project": "p1", "module_id": "pair", "title": "R1",
		"positions": map[string]any{"breadboard": map[string]any{"x": 100.0, "y": 100.0}}, "render": false})

	before, err := a.Store.ReadFile("p1", project.MainFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(before, `moduleIdRef="12.8PerfboardModuleID"`) {
		t.Fatal("the board is not 12.8")
	}

	dry := callTool(t, m, "place_on_perfboard", map[string]any{"project": "p1", "parts": []any{"R1"}, "render": false})
	if !strings.Contains(dry, `"dry_run": true`) || !strings.Contains(dry, `"board": "Perf1"`) {
		t.Errorf("dry run result: %s", dry)
	}
	if after, _ := a.Store.ReadFile("p1", project.MainFile); after != before {
		t.Error("a dry run changed the sketch")
	}

	applied := callTool(t, m, "place_on_perfboard", map[string]any{"project": "p1", "parts": []any{"R1"}, "dry_run": false, "render": false})
	if !strings.Contains(applied, `"pins_plugged": 2`) {
		t.Errorf("apply result: %s", applied)
	}
	if after, _ := a.Store.ReadFile("p1", project.MainFile); after == before || !strings.Contains(after, `connectorId="connector`) {
		t.Error("applying the layout did not change the sketch")
	}
}
