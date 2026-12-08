package mcp

import (
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/project"
)

func TestEditFileAcceptsEditsAndReportsLines(t *testing.T) {
	srv, a := testServer(t)
	if _, err := a.WriteFile(t.Context(), "tag", project.MainFile, "w = 1;\nh = 2;\ncube([w, h, 3]);\n", "test", "", 0); err != nil {
		t.Fatal(err)
	}
	content := callTool(t, srv, "edit_file", map[string]any{"project": "tag", "render": false, "edits": []any{
		map[string]any{"old_string": "w = 1;", "new_string": "w = 4;"},
		map[string]any{"old_string": "h = 2;", "new_string": "h = 5;"},
	}})
	if got := textOf(content[:1]); got != "changed lines: 1-2" {
		t.Fatalf("first line = %q", got)
	}
	if c, _ := a.Store.ReadFile("tag", project.MainFile); c != "w = 4;\nh = 5;\ncube([w, h, 3]);\n" {
		t.Fatalf("content = %q", c)
	}
}

func TestEditFileSingleFormStillWorks(t *testing.T) {
	srv, a := testServer(t)
	content := callTool(t, srv, "edit_file", map[string]any{"project": "tag", "render": false,
		"old_string": "cube(1);", "new_string": "cube(2);"})
	if got := textOf(content[:1]); got != "changed lines: 1" {
		t.Fatalf("first line = %q", got)
	}
	if c, _ := a.Store.ReadFile("tag", project.MainFile); c != "cube(2);\n" {
		t.Fatalf("content = %q", c)
	}
}

func TestEditFileErrors(t *testing.T) {
	srv, a := testServer(t) // main.scad is "cube(1);\n"
	for _, c := range []struct {
		name, want string
		args       map[string]any
	}{
		{"both forms", "not both", map[string]any{"project": "tag", "old_string": "a", "new_string": "b", "edits": []any{}}},
		{"empty list", "non-empty array", map[string]any{"project": "tag", "edits": []any{}}},
		{"item without new_string", "edits[0]: new_string is required", map[string]any{"project": "tag", "edits": []any{map[string]any{"old_string": "a"}}}},
		{"failing middle edit", "edits[1]: old_string not found", map[string]any{"project": "tag", "render": false, "edits": []any{
			map[string]any{"old_string": "cube(1);", "new_string": "cube(3);"},
			map[string]any{"old_string": "nothere", "new_string": "x"},
		}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := call(t, srv, "tools/call", map[string]any{"name": "edit_file", "arguments": c.args})
			if isErr, _ := res["isError"].(bool); !isErr {
				t.Fatalf("want an error, got %v", res)
			}
			if got := textOf(res["content"].([]any)); !strings.Contains(got, c.want) {
				t.Fatalf("error = %q, want %q", got, c.want)
			}
		})
	}
	if c, _ := a.Store.ReadFile("tag", project.MainFile); c != "cube(1);\n" {
		t.Fatalf("file changed by a failed call: %q", c)
	}
}

func TestSetVariablesTool(t *testing.T) {
	srv, a := testServer(t)
	if _, err := a.WriteFile(t.Context(), "tag", project.MainFile, "wall = 2; // [1:0.5:10]\ncube(wall);\n", "test", "", 0); err != nil {
		t.Fatal(err)
	}
	content := callTool(t, srv, "set_variables", map[string]any{"project": "tag", "render": false,
		"values": map[string]any{"wall": 2.4}, "by": "bot"})
	if got := textOf(content[:1]); got != "changed lines: 1" {
		t.Fatalf("first line = %q", got)
	}
	if c, _ := a.Store.ReadFile("tag", project.MainFile); c != "wall = 2.4; // [1:0.5:10]\ncube(wall);\n" {
		t.Fatalf("content = %q", c)
	}
	versions, _ := a.Store.History("tag", project.MainFile)
	if last := versions[len(versions)-1]; last.Note != "wall 2 → 2.4" || last.Source != "bot" {
		t.Fatalf("version = %+v", last)
	}

	res := call(t, srv, "tools/call", map[string]any{"name": "set_variables", "arguments": map[string]any{"project": "tag", "render": false,
		"values": map[string]any{"depth": 4}}})
	if isErr, _ := res["isError"].(bool); !isErr {
		t.Fatal("unknown variable should be an error")
	}
	if got := textOf(res["content"].([]any)); !strings.Contains(got, `top-level variables are: wall`) {
		t.Fatalf("error = %q", got)
	}

	res = call(t, srv, "tools/call", map[string]any{"name": "set_variables", "arguments": map[string]any{"project": "tag"}})
	if isErr, _ := res["isError"].(bool); !isErr {
		t.Fatal("missing values should be an error")
	}
}

func TestEditAndSetVariablesSchemas(t *testing.T) {
	srv, _ := testServer(t)
	res := call(t, srv, "tools/list", nil)
	tools, _ := res["tools"].([]any)
	var edit, set map[string]any
	for _, raw := range tools {
		m := raw.(map[string]any)
		switch m["name"] {
		case "edit_file":
			edit = m["inputSchema"].(map[string]any)
		case "set_variables":
			set = m["inputSchema"].(map[string]any)
		}
	}
	if edit == nil || set == nil {
		t.Fatalf("missing tools: edit=%v set=%v", edit != nil, set != nil)
	}
	props := edit["properties"].(map[string]any)
	if _, ok := props["edits"]; !ok {
		t.Fatal("edit_file schema has no edits")
	}
	if _, ok := edit["anyOf"]; !ok {
		t.Fatal("edit_file schema does not say old_string/new_string or edits")
	}
	if req := set["required"].([]any); len(req) != 2 {
		t.Fatalf("set_variables required = %v", req)
	}
}
