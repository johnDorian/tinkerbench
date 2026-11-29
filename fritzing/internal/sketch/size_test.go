package sketch

import (
	"math"
	"testing"
)

// A 1 in wide artwork with a 1000 unit viewBox: 100 user units are 2.54 mm.
const svgHead = `<svg xmlns="http://www.w3.org/2000/svg" width="1in" height="0.5in" viewBox="0 0 1000 500">`

func near(a, b float64) bool { return math.Abs(a-b) < 0.011 }

func TestArtworkSizeInMM(t *testing.T) {
	sz, ok := ArtworkSize([]byte(svgHead+`<rect x="0" y="0" width="10" height="10"/></svg>`), false)
	if !ok || !near(sz.WidthMM, 25.4) || !near(sz.HeightMM, 12.7) || sz.Outline != nil {
		t.Errorf("size = %+v ok=%v", sz, ok)
	}
	if _, ok := ArtworkSize([]byte(`<svg><rect/></svg>`), false); ok {
		t.Error("artwork without a size accepted")
	}
}

func TestBoardOutlineMarkers(t *testing.T) {
	// the boardoutline element (Fritzing's board shapes) wins over a board group
	src := svgHead + `<g id="board"><rect x="0" y="0" width="900" height="450"/><path id="boardoutline" d="M100,0h100v50h-100z"/></g></svg>`
	sz, ok := ArtworkSize([]byte(src), true)
	if !ok || sz.Outline == nil || sz.OutlineFrom != "boardoutline" {
		t.Fatalf("outline: %+v", sz)
	}
	o := sz.Outline
	if !near(o.X, 2.54) || !near(o.Y, 0) || !near(o.W, 2.54) || !near(o.H, 1.27) {
		t.Errorf("boardoutline box = %+v, want x 2.54 y 0 w 2.54 h 1.27 mm", o)
	}
	// the same artwork read as a non-pcb view reports no outline
	if sz, _ := ArtworkSize([]byte(src), false); sz.Outline != nil {
		t.Error("outline reported outside the pcb view")
	}

	// a board group is the box round its contents
	sz, _ = ArtworkSize([]byte(svgHead+`<g id="board"><rect x="0" y="0" width="200" height="100"/></g></svg>`), true)
	if sz.Outline == nil || sz.OutlineFrom != "board" || !near(sz.Outline.W, 5.08) || !near(sz.Outline.H, 2.54) {
		t.Errorf("board group: %+v", sz)
	}
}

func TestSilkscreenOutlineFallback(t *testing.T) {
	// a stroke outline covering 81% of the artwork, with a small label box, and a transform on the layer
	src := svgHead + `<g id="silkscreen" transform="translate(100,0)">` +
		`<rect fill="none" x="0" y="0" width="900" height="450"/>` +
		`<rect fill="none" x="10" y="10" width="50" height="20"/></g></svg>`
	sz, ok := ArtworkSize([]byte(src), true)
	if !ok || sz.Outline == nil || sz.OutlineFrom != "silkscreen" {
		t.Fatalf("fallback: %+v", sz)
	}
	if !near(sz.Outline.X, 2.54) || !near(sz.Outline.W, 22.86) || !near(sz.Outline.H, 11.43) {
		t.Errorf("silkscreen box = %+v", sz.Outline)
	}

	// a small outline (a chip's pin row, say) is not taken for the board
	small := svgHead + `<g id="silkscreen"><rect fill="none" x="0" y="0" width="100" height="100"/></g></svg>`
	if sz, _ := ArtworkSize([]byte(small), true); sz.Outline != nil {
		t.Errorf("small outline taken for the board: %+v", sz.Outline)
	}
	// filled shapes are not outlines
	filled := svgHead + `<g id="silkscreen"><rect x="0" y="0" width="900" height="450"/></g></svg>`
	if sz, _ := ArtworkSize([]byte(filled), true); sz.Outline != nil {
		t.Errorf("filled shape taken for the board: %+v", sz.Outline)
	}
}

// The ESP32 Super Mini of the reported case: its board edge is a silkscreen path, and the box at the
// top (the USB connector) is smaller. The edge must win over the box.
func TestSilkscreenEdgePathBeatsLabelBox(t *testing.T) {
	src := `<svg xmlns="http://www.w3.org/2000/svg" width="0.71866in" height="0.98028in" viewBox="0 0 718.66 980.28">` +
		`<g id="silkscreen"><path id="upper" fill="none" d="m 5,88 h 708 v 800 h -708 z"/>` +
		`<rect id="rect1" fill="none" x="211" y="5" width="280" height="83"/></g>` +
		`<g id="copper1"><circle id="connector0pin" cx="59" cy="600" r="3"/></g></svg>`
	sz, ok := ArtworkSize([]byte(src), true)
	if !ok || sz.OutlineFrom != "silkscreen" || sz.Outline == nil {
		t.Fatalf("%+v", sz)
	}
	// 708 x 800 units at 1000 units per inch
	if !near(sz.Outline.W, 17.98) || !near(sz.Outline.H, 20.32) {
		t.Errorf("edge box = %+v", sz.Outline)
	}
}
