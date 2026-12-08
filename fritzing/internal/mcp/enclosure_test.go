package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/app"
	"github.com/johnDorian/tinkerbench/fritzing/internal/events"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// allText joins the text of every content block of a result: the summary and the hand-off JSON.
func allText(t *testing.T, m *Server, name string, args map[string]any) string {
	t.Helper()
	out, err := m.call(context.Background(), name, args)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var sb strings.Builder
	for _, c := range out {
		if b, ok := c.(map[string]any); ok {
			s, _ := b["text"].(string)
			sb.WriteString(s + "\n")
		}
	}
	return sb.String()
}

func TestEnclosureTools(t *testing.T) {
	names := map[string]bool{}
	for _, tl := range mcpTools() {
		names[tl["name"].(string)] = true
	}
	for _, n := range []string{"get_enclosure", "set_enclosure"} {
		if !names[n] {
			t.Fatalf("%s is not registered", n)
		}
	}

	st, err := project.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &app.App{Store: st, Hub: events.NewHub()}
	m := New(a, "http://localhost:8030", "test")
	if _, err := a.Store.Create("case", "", "", "test"); err != nil {
		t.Fatal(err)
	}

	before := allText(t, m, "get_enclosure", map[string]any{"project": "case"})
	if !strings.Contains(before, "dupont") || !strings.Contains(before, `"wiring_source": "default"`) {
		t.Errorf("get_enclosure before any decision = %s", before)
	}

	// the answer to the wiring question, then the hand-off comes back with it
	after := allText(t, m, "set_enclosure", map[string]any{"project": "case", "wiring": "soldered", "by": "test"})
	if !strings.Contains(after, `"wiring": "soldered"`) || !strings.Contains(after, `"wiring_source": "decided"`) {
		t.Errorf("set_enclosure result = %s", after)
	}

	// a title that is not in the sketch is refused, and a bad field too
	ctx := context.Background()
	if _, err := m.call(ctx, "set_enclosure", map[string]any{"project": "case", "objects": map[string]any{"U7": map[string]any{"outside": true}}}); err == nil {
		t.Error("decision for a missing part accepted")
	}
	if _, err := m.call(ctx, "set_enclosure", map[string]any{"project": "case", "wiring": "wifi"}); err == nil {
		t.Error("bad wiring accepted")
	}
	if !strings.Contains(m.instructions, "set_enclosure") {
		t.Error("instructions do not mention set_enclosure")
	}
}
