package mcp

import (
	"context"
	"fmt"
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

// get_enclosure says when the decisions were written against an older sketch, and rename_part
// carries a part's decisions to its new title.
func TestEnclosureStaleNoteAndRename(t *testing.T) {
	st, err := project.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &app.App{Store: st, Hub: events.NewHub()}
	m := New(a, "http://localhost:8030", "test")
	if _, err := a.Store.Create("case", "", "", "test"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	src, err := a.Store.ReadFile("case", project.MainFile)
	if err != nil {
		t.Fatal(err)
	}
	inst := `<instance moduleIdRef="ResistorModuleID" modelIndex="1" path=":/resources/parts/core/resistor.fzp">` +
		`<title>R1</title><property name="resistance" value="10k"/></instance>`
	if _, err := a.Store.WriteFile("case", project.MainFile, strings.Replace(src, "<instances>", "<instances>"+inst, 1), "test", "resistor"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.call(ctx, "set_enclosure", map[string]any{"project": "case", "objects": map[string]any{"R1": map[string]any{"include": true}}, "by": "test"}); err != nil {
		t.Fatal(err)
	}
	if got := allText(t, m, "get_enclosure", map[string]any{"project": "case"}); strings.Contains(got, "older sketch") {
		t.Errorf("fresh decisions flagged as stale: %s", got)
	}

	// the sketch moves on: the answer says so
	cur, err := a.Store.ReadFile("case", project.MainFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.WriteFile("case", project.MainFile, cur+"\n", "test", "touch"); err != nil {
		t.Fatal(err)
	}
	if got := allText(t, m, "get_enclosure", map[string]any{"project": "case"}); !strings.Contains(got, "older sketch") {
		t.Errorf("stale decisions not mentioned: %s", got)
	}

	// rename_part moves the decisions with the part
	out, err := m.call(ctx, "rename_part", map[string]any{"project": "case", "part": "R1", "title": "LED1", "by": "test", "render": false})
	if err != nil {
		t.Fatalf("rename_part: %v", err)
	}
	if text := fmt.Sprint(out); !strings.Contains(text, "enclosure_version") {
		t.Errorf("rename_part does not report the enclosure version: %s", text)
	}
	enc, _ := a.Store.ReadFile("case", project.EnclosureFile)
	if !strings.Contains(enc, `"LED1"`) || strings.Contains(enc, `"R1"`) {
		t.Errorf("enclosure.json after rename = %s", enc)
	}
}
