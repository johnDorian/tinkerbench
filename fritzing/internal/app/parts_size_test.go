package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/userparts"
)

// A board for the size tests: 1 in square artwork, its outline a 0.5 in square at (0.25 in, 0).
const boardPCB = `<svg xmlns="http://www.w3.org/2000/svg" width="1in" height="1in" viewBox="0 0 1000 1000">
<g id="board"><path id="boardoutline" d="M250,0h500v500h-500z"/></g>
<g id="silkscreen"><rect fill="none" x="250" y="0" width="500" height="500"/></g>
<g id="copper0"><rect id="connector0pin" x="300" y="100" width="10" height="10"/></g></svg>`

func TestGetPartSizesForUserPart(t *testing.T) {
	const fzp = `<?xml version="1.0"?><module moduleId="board-9"><title>Board Nine</title><label>B9</label>
<description>A board</description><tags><tag>board</tag></tags>
<properties><property name="family">test board</property></properties>
<views>
<breadboardView><layers image="breadboard/board-9_bb.svg"><layer layerId="breadboard"/></layers></breadboardView>
<pcbView><layers image="pcb/board-9_pcb.svg"><layer layerId="copper0"/></layers></pcbView>
</views>
<connectors>
<connector id="connector0" name="a" type="male"><views><pcbView><p layer="copper0" svgId="connector0pin"/></pcbView></views></connector>
</connectors></module>`
	const bb = `<svg xmlns="http://www.w3.org/2000/svg" width="0.5in" height="0.3in" viewBox="0 0 50 30"><rect id="connector0pin" x="0" y="10" width="5" height="2"/></svg>`
	a := newApp(t)
	lib, err := userparts.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Users = lib
	if _, err := lib.Import(zipBundle(t, map[string]string{"board-9.fzp": fzp, "svg.breadboard.board-9_bb.svg": bb, "svg.pcb.board-9_pcb.svg": boardPCB}), "test", false, nil); err != nil {
		t.Fatal(err)
	}
	p, err := a.GetPart("board-9")
	if err != nil {
		t.Fatal(err)
	}
	bbSize, ok := p.Sizes[parts.Breadboard]
	if !ok || bbSize.WidthMM != 12.7 || bbSize.HeightMM != 7.62 || bbSize.Outline != nil {
		t.Errorf("breadboard size = %+v", bbSize)
	}
	pcb, ok := p.Sizes[parts.PCB]
	if !ok || pcb.WidthMM != 25.4 || pcb.HeightMM != 25.4 {
		t.Fatalf("pcb size = %+v", pcb)
	}
	if pcb.Outline == nil || pcb.OutlineFrom != "boardoutline" || pcb.Outline.X != 6.35 || pcb.Outline.W != 12.7 || pcb.Outline.H != 12.7 {
		t.Errorf("pcb outline = %+v (%s)", pcb.Outline, pcb.OutlineFrom)
	}
	if _, ok := p.Sizes[parts.Schematic]; ok {
		t.Error("size for a view the part lacks")
	}
}

func TestGetPartSizesForLibraryPart(t *testing.T) {
	dir := os.Getenv("FRITZING_TEST_DATA")
	if dir == "" {
		t.Skip("FRITZING_TEST_DATA not set")
	}
	cat, err := parts.Open(filepath.Join(dir, "parts.db"), filepath.Join(dir, "parts"))
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close()
	a := newApp(t)
	a.Catalog = cat

	led, err := a.GetPart("5mmColorLEDModuleID")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range parts.Views {
		if sz, ok := led.Sizes[v]; !ok || sz.WidthMM <= 0 || sz.HeightMM <= 0 {
			t.Errorf("LED %s size = %+v", v, sz)
		}
	}
	if led.Sizes[parts.PCB].Outline != nil {
		t.Errorf("an LED has a board outline: %+v", led.Sizes[parts.PCB])
	}

	// a breakout board whose pcb artwork draws its board
	board, err := a.GetPart("sparkcore-pcb-shape")
	if err != nil {
		t.Fatal(err)
	}
	pcb := board.Sizes[parts.PCB]
	if pcb.Outline == nil || pcb.OutlineFrom != "boardoutline" || pcb.Outline.W <= 0 || pcb.Outline.W > pcb.WidthMM {
		t.Errorf("board outline = %+v", pcb)
	}
}
