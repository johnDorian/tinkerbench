package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/events"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/project"
	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/render"
)

// nextFileChanged waits for the next file_changed event on the hub.
func nextFileChanged(t *testing.T, ch chan events.Event) events.Event {
	t.Helper()
	for {
		select {
		case e := <-ch:
			if e.Kind == events.FileChanged {
				return e
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no file_changed event")
		}
	}
}

func TestFileChangedCarriesVersionNote(t *testing.T) {
	store, err := project.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("box", "", "wall = 2; // [1:0.5:10]\nhole_d = 3;\n", "t"); err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub()
	ch := hub.Subscribe()
	a := New(store, render.New("openscad-not-used", 0, 1), hub)
	ctx := context.Background()

	// set_variables without a note: the generated note is the event's detail.
	res, err := a.SetVariables(ctx, "box", project.MainFile, map[string]any{"wall": 2.4, "hole_d": 3.2}, "agent", "", NoRender)
	if err != nil {
		t.Fatal(err)
	}
	if e := nextFileChanged(t, ch); e.Detail != "wall 2 → 2.4, hole_d 3 → 3.2" || e.Source != "agent" || e.File != project.MainFile {
		t.Fatalf("event = %+v", e)
	}
	if got := res.Changed; len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("changed = %v", got)
	}

	// edit_file with a list of edits and a note.
	res, err = a.EditFile(ctx, "box", project.MainFile, []project.Edit{
		{Old: "hole_d = 3.2;", New: "hole_d = 4;"},
		{Old: "wall = 2.4;", New: "wall = 2.6;"},
	}, true, "agent", "fit the lid", NoRender)
	if err != nil {
		t.Fatal(err)
	}
	if e := nextFileChanged(t, ch); e.Detail != "fit the lid" {
		t.Fatalf("event detail = %q", e.Detail)
	}
	if c, _ := store.ReadFile("box", project.MainFile); c != "wall = 2.6; // [1:0.5:10]\nhole_d = 4;\n" {
		t.Fatalf("content = %q", c)
	}

	// A plain edit without a note has an empty detail.
	if _, err := a.EditFile(ctx, "box", project.MainFile, []project.Edit{{Old: "hole_d = 4;", New: "hole_d = 5;"}}, false, "web", "", NoRender); err != nil {
		t.Fatal(err)
	}
	if e := nextFileChanged(t, ch); e.Detail != "" {
		t.Fatalf("detail = %q, want empty", e.Detail)
	}
}

func TestSetVariablesFormatsValues(t *testing.T) {
	store, err := project.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("box", "", "label = \"A\";\nholes = [3, 4];\non = false;\n", "t"); err != nil {
		t.Fatal(err)
	}
	a := New(store, render.New("openscad-not-used", 0, 1), events.NewHub())
	_, err = a.SetVariables(context.Background(), "box", project.MainFile, map[string]any{
		"label": "M3", "holes": []any{2.0, 5.5}, "on": true,
	}, "agent", "", NoRender)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := store.ReadFile("box", project.MainFile)
	if want := "label = \"M3\";\nholes = [2, 5.5];\non = true;\n"; c != want {
		t.Fatalf("content = %q, want %q", c, want)
	}
	if _, err := a.SetVariables(context.Background(), "box", project.MainFile, map[string]any{"nope": 1.0}, "agent", "", NoRender); err == nil || !strings.Contains(err.Error(), "top-level variables are: label, holes, on") {
		t.Fatalf("err = %v", err)
	}
}
