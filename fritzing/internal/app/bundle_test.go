package app

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
	"github.com/johnDorian/tinkerbench/fritzing/internal/userparts"
)

// fritzingMatch repeats what Fritzing 0.9.6 does with the artwork of a bundle (MainWindow::copySvg):
// for every image of every .fzp, in document order, it takes the svg files whose names contain the
// image path after its folder, and each file is taken once. It returns the images that found none.
func fritzingMatch(files []project.File) []string {
	var svgs []string
	for _, f := range files {
		if strings.HasSuffix(f.Name, ".svg") {
			svgs = append(svgs, f.Name)
		}
	}
	var missing []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".fzp") {
			continue
		}
		for _, m := range imageRef.FindAllStringSubmatch(f.Content, -1) {
			if m[2] == "" {
				continue
			}
			_, sub := subpathOf(m[2])
			var left []string
			gotOne := false
			for _, n := range svgs {
				if strings.Contains(n, sub) {
					gotOne = true
					continue
				}
				left = append(left, n)
			}
			svgs = left
			if !gotOne {
				missing = append(missing, m[2])
			}
		}
	}
	return missing
}

func byName(files []project.File, name string) (project.File, bool) {
	for _, f := range files {
		if f.Name == name {
			return f, true
		}
	}
	return project.File{}, false
}

const sharedFZP = `<?xml version="1.0"?><module moduleId="widget-1"><title>Widget</title>
<views>
<iconView><layers image="breadboard/widget.svg"><layer layerId="icon"/></layers></iconView>
<breadboardView><layers image="breadboard/widget.svg"><layer layerId="breadboard"/></layers></breadboardView>
<schematicView><layers image="schematic/widget_sch.svg"><layer layerId="schematic"/></layers></schematicView>
</views></module>`

func TestSeparateArtworkGivesRepeatedViewsTheirOwnFile(t *testing.T) {
	files := []project.File{
		{Name: "part.widget.fzp", Content: sharedFZP},
		{Name: "svg.breadboard.widget.svg", Content: "<svg>bb</svg>"},
		{Name: "svg.schematic.widget_sch.svg", Content: "<svg>sch</svg>"},
		{Name: "main.fz", Content: "<module/>"},
	}
	if miss := fritzingMatch(files); len(miss) != 1 {
		t.Fatalf("the unchanged bundle should show the repeated image once, got %v", miss)
	}

	out := separateArtwork(files)
	if miss := fritzingMatch(out); len(miss) != 0 {
		t.Fatalf("images without artwork after separating: %v", miss)
	}
	fzp, ok := byName(out, "part.widget.fzp")
	if !ok {
		t.Fatal("fzp missing")
	}
	// the first view keeps the picture, the later one names its own copy
	if !strings.Contains(fzp.Content, `<iconView><layers image="breadboard/widget.svg">`) {
		t.Errorf("first view changed:\n%s", fzp.Content)
	}
	if !strings.Contains(fzp.Content, `<breadboardView><layers image="breadboard/widget_breadboard.svg">`) {
		t.Errorf("later view not renamed:\n%s", fzp.Content)
	}
	if !strings.Contains(fzp.Content, `image="schematic/widget_sch.svg"`) {
		t.Errorf("unique image changed:\n%s", fzp.Content)
	}
	cp, ok := byName(out, "svg.breadboard.widget_breadboard.svg")
	if !ok || cp.Content != "<svg>bb</svg>" {
		t.Errorf("copy of the artwork missing or different: %+v", cp)
	}
	if p, err := parts.ParseFZP([]byte(fzp.Content)); err != nil || p.Image(parts.Breadboard) != "breadboard/widget_breadboard.svg" || p.Image("icon") != "breadboard/widget.svg" {
		t.Errorf("rewritten fzp does not parse as the same part: %v", err)
	}
	// nothing stored is changed
	if files[0].Content != sharedFZP {
		t.Error("input .fzp changed")
	}
	if len(out) != len(files)+1 {
		t.Errorf("%d files, want %d", len(out), len(files)+1)
	}
}

func TestSeparateArtworkLeavesOtherBundlesAlone(t *testing.T) {
	plain := []project.File{
		{Name: "part.a.fzp", Content: `<module moduleId="a"><views><breadboardView><layers image="breadboard/a.svg"/></breadboardView></views></module>`},
		{Name: "svg.breadboard.a.svg", Content: "<svg/>"},
		{Name: "main.fz", Content: "<module/>"},
	}
	out := separateArtwork(plain)
	if len(out) != len(plain) {
		t.Fatalf("files added to a bundle without repeats: %v", out)
	}
	for i := range plain {
		if out[i] != plain[i] {
			t.Errorf("file %s changed", plain[i].Name)
		}
	}
	// a missing artwork file is not an error here; Fritzing reports it as it always did
	noSVG := []project.File{{Name: "part.b.fzp", Content: sharedFZP}}
	if out := separateArtwork(noSVG); len(out) != 1 || out[0].Content != sharedFZP {
		t.Errorf("fzp without artwork changed: %+v", out)
	}
}

func TestSeparateArtworkNamesDoNotClash(t *testing.T) {
	// a project already holds a file that looks like the first choice of name, and another part's
	// image is a substring of it: neither may be matched by the other's lookup
	files := []project.File{
		{Name: "part.widget.fzp", Content: sharedFZP},
		{Name: "svg.breadboard.widget.svg", Content: "<svg>bb</svg>"},
		{Name: "svg.schematic.widget_sch.svg", Content: "<svg>sch</svg>"},
		{Name: "svg.breadboard.widget_breadboard.svg", Content: "<svg>taken</svg>"},
	}
	out := separateArtwork(files)
	if miss := fritzingMatch(out); len(miss) != 0 {
		t.Fatalf("images without artwork: %v", miss)
	}
	var added []string
	for _, f := range out {
		if _, dup := byName(files, f.Name); !dup && strings.HasPrefix(f.Name, "svg.") {
			added = append(added, f.Name)
		}
	}
	if len(added) != 1 || added[0] == "svg.breadboard.widget_breadboard.svg" {
		t.Errorf("added %v, want one new name", added)
	}
}

// zipBundle makes a .fzpz with the given files.
func zipBundle(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestUserPartSharedArtworkBundle is the reported case: an imported part whose icon and breadboard
// views both use the breadboard picture. The .fzz the app builds must give Fritzing every image.
func TestUserPartSharedArtworkBundle(t *testing.T) {
	const svgBB = `<svg xmlns="http://www.w3.org/2000/svg" width="0.5in" height="0.3in" viewBox="0 0 50 30">
<rect id="connector0pin" x="0" y="10" width="5" height="2"/><rect id="connector1pin" x="45" y="10" width="5" height="2"/></svg>`
	fzp := `<?xml version="1.0"?><module moduleId="widget-2"><title>Widget Two</title><label>W</label>
<description>A widget</description><tags><tag>widget</tag></tags>
<properties><property name="family">test family</property></properties>
<views>
<iconView><layers image="breadboard/widget-2_bb.svg"><layer layerId="icon"/></layers></iconView>
<breadboardView><layers image="breadboard/widget-2_bb.svg"><layer layerId="breadboard"/></layers></breadboardView>
</views>
<connectors>
<connector id="connector0" name="a" type="male"><views><breadboardView><p layer="breadboard" svgId="connector0pin"/></breadboardView></views></connector>
<connector id="connector1" name="b" type="male"><views><breadboardView><p layer="breadboard" svgId="connector1pin"/></breadboardView></views></connector>
</connectors></module>`
	bundle := zipBundle(t, map[string]string{"widget-2.fzp": fzp, "svg.breadboard.widget-2_bb.svg": svgBB})

	a := newApp(t)
	lib, err := userparts.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Import(bundle, "test", false, nil); err != nil {
		t.Fatal(err)
	}
	a.Users = lib
	sketchSrc := `<module><instances><instance moduleIdRef="widget-2" modelIndex="1" path="x"><title>W1</title></instance></instances></module>`
	if _, err := a.Store.Create("shared", "", sketchSrc, "test"); err != nil {
		t.Fatal(err)
	}

	files, err := a.bundleFiles("shared")
	if err != nil {
		t.Fatal(err)
	}
	if miss := fritzingMatch(files); len(miss) != 0 {
		t.Errorf("Fritzing finds no artwork for %v", miss)
	}
	// the stored part is untouched: its .fzp still names the shared picture twice
	stored, err := lib.Files("widget-2")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range stored {
		if strings.HasSuffix(f.Name, ".fzp") && strings.Count(f.Content, "widget-2_bb.svg") != 2 {
			t.Errorf("stored part changed: %s", f.Content)
		}
	}
}
