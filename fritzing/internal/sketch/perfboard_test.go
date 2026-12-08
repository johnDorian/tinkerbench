package sketch

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// The fake library: the perfboards come from the workbench's own generator, and four synthetic parts
// stand in for real ones. pair is a two-pin part at 10.16 mm (0.4 in) pitch, dip a DIP-8 (2.54 mm
// pins, 7.62 mm between the rows), fine a two-pin part at 2 mm, which no turn puts on the grid, and
// strip a module named like a stripboard.

const pairFZP = `<module moduleId="pair"><title>Pair</title><label>R</label>
<views><breadboardView><layers image="pair.svg"><layer layerId="breadboard"/></layers></breadboardView></views>
<connectors>
<connector id="connector0" name="A"><views><breadboardView><p layer="breadboard" svgId="pinA"/></breadboardView></views></connector>
<connector id="connector1" name="B"><views><breadboardView><p layer="breadboard" svgId="pinB"/></breadboardView></views></connector>
</connectors></module>`

const pairSVG = `<svg width="48px" height="12px" viewBox="0 0 48 12"><rect id="body" x="0" y="0" width="48" height="12"/>
<rect id="pinA" x="0.5" y="4.5" width="3" height="3"/><rect id="pinB" x="36.5" y="4.5" width="3" height="3"/></svg>`

// dipFZP and dipSVG: left column connector0..3 from the top, right column connector4..7 from the bottom.
var dipFZP = func() string {
	var b strings.Builder
	b.WriteString(`<module moduleId="dip"><title>DIP8</title><label>U</label>
<views><breadboardView><layers image="dip.svg"><layer layerId="breadboard"/></layers></breadboardView></views><connectors>`)
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&b, `<connector id="connector%d" name="%d"><views><breadboardView><p layer="breadboard" svgId="pinC%d"/></breadboardView></views></connector>`, i, i+1, i)
	}
	b.WriteString(`</connectors></module>`)
	return b.String()
}()

var dipSVG = func() string {
	var b strings.Builder
	b.WriteString(`<svg width="36px" height="36px" viewBox="0 0 36 36"><rect id="body" x="8" y="4" width="20" height="28"/>`)
	pos := [][2]float64{{4.5, 4.5}, {4.5, 13.5}, {4.5, 22.5}, {4.5, 31.5}, {31.5, 31.5}, {31.5, 22.5}, {31.5, 13.5}, {31.5, 4.5}}
	for i, p := range pos {
		fmt.Fprintf(&b, `<rect id="pinC%d" x="%g" y="%g" width="3" height="3"/>`, i, p[0]-1.5, p[1]-1.5)
	}
	b.WriteString(`</svg>`)
	return b.String()
}()

// fineSVG: two pins 2 mm apart.
const fineFZP = `<module moduleId="fine"><title>Fine</title><label>F</label>
<views><breadboardView><layers image="fine.svg"><layer layerId="breadboard"/></layers></breadboardView></views>
<connectors>
<connector id="connector0" name="A"><views><breadboardView><p layer="breadboard" svgId="pinA"/></breadboardView></views></connector>
<connector id="connector1" name="B"><views><breadboardView><p layer="breadboard" svgId="pinB"/></breadboardView></views></connector>
</connectors></module>`

const fineSVG = `<svg width="20px" height="12px" viewBox="0 0 20 12"><rect id="body" x="0" y="0" width="20" height="12"/>
<rect id="pinA" x="0.5" y="4.5" width="3" height="3"/><rect id="pinB" x="8.059" y="4.5" width="3" height="3"/></svg>`

// leggedFZP and leggedSVG: a part with bendable legs. Its body is the 18 by 9 px box; its two pins sit
// 18 px (two holes) above the box, outside it, one hole apart, and are joined to it by legs.
const leggedFZP = `<module moduleId="legged"><title>Legged</title><label>C</label>
<views><breadboardView><layers image="legged.svg"><layer layerId="breadboard"/></layers></breadboardView></views>
<connectors>
<connector id="connector0" name="A"><views><breadboardView><p layer="breadboard" svgId="pinA" legId="legA"/></breadboardView></views></connector>
<connector id="connector1" name="B"><views><breadboardView><p layer="breadboard" svgId="pinB" legId="legB"/></breadboardView></views></connector>
</connectors></module>`

const leggedSVG = `<svg width="18px" height="9px" viewBox="0 0 18 9"><rect id="body" x="0" y="0" width="18" height="9"/>
<rect id="pinA" x="3" y="-19.5" width="3" height="3"/><rect id="pinB" x="12" y="-19.5" width="3" height="3"/></svg>`

// perfLib is the fake library: perfboards from the generator, synthetic parts from modLib.
type perfLib struct{ mods modLib }

func (l perfLib) FZP(id string) (*parts.FZP, string, error) {
	if c, r, ok := parts.PerfboardSize(id); ok {
		f, _ := parts.PerfboardFZP(c, r)
		return f, parts.PerfboardFZPPath(id), nil
	}
	return l.mods.FZP(id)
}

func (l perfLib) SVG(id, view string) ([]byte, error) {
	if c, r, ok := parts.PerfboardSize(id); ok {
		if view != parts.Breadboard {
			return nil, parts.ErrNotFound
		}
		b, _ := parts.PerfboardSVG(c, r)
		return b, nil
	}
	return l.mods.SVG(id, view)
}

func testLib() perfLib {
	strip := strings.Replace(pairFZP, `moduleId="pair"`, `moduleId="15.20Stripboard2ModuleID"`, 1)
	return perfLib{modLib{
		"pair":                     {pairFZP, pairSVG},
		"dip":                      {dipFZP, dipSVG},
		"fine":                     {fineFZP, fineSVG},
		"legged":                   {leggedFZP, leggedSVG},
		"synthbreadboard":          {bbFZP, bbSVG},
		"psu":                      {psuFZP, psuSVG},
		"15.20Stripboard2ModuleID": {strip, pairSVG},
	}}
}

// mustAdd adds a part at a position (mm) in the breadboard view and fails the test on error.
func mustAdd(t *testing.T, s *Sketch, lib perfLib, module, title string, x, y float64, props map[string]string) {
	t.Helper()
	opts := AddOptions{Title: title, Properties: props, Position: map[string]XY{parts.Breadboard: {X: x, Y: y}}}
	if _, err := s.AddPart(lib, module, opts); err != nil {
		t.Fatalf("add %s: %v", title, err)
	}
}

// newBoard is an empty sketch with a perfboard of cols by rows at the origin.
func newBoard(t *testing.T, cols, rows int) (*Sketch, perfLib) {
	t.Helper()
	lib := testLib()
	s, err := Parse(project.Template)
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, lib, "30.20PerfboardModuleID", "Perf1", 0, 0, map[string]string{"size": parts.PerfboardSizeString(cols, rows)})
	return s, lib
}

// holeOf is the hole a part's pin sits in now (column, row), and whether it sits on one of the board.
func holeOf(t *testing.T, s *Sketch, lib perfLib, board, title, connector string) (cell, bool) {
	t.Helper()
	bi, err := s.find(board)
	if err != nil {
		t.Fatal(err)
	}
	e := s.editor(lib)
	_, _, bm, _ := e.placed(bi, parts.Breadboard)
	o := pt{bm[4], bm[5]}
	pi, err := s.find(title)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.perfPartOf(e, pi)
	if !ok {
		t.Fatalf("%s has no breadboard view", title)
	}
	for k, sp := range p.pins {
		if sp.connector != connector {
			continue
		}
		q := p.curPts[k]
		ix, iy := math.Round((q[0]-o[0])/holePx-1), math.Round((q[1]-o[1])/holePx-1)
		back := pt{o[0] + holePx*(ix+1), o[1] + holePx*(iy+1)}
		on := math.Abs(back[0]-q[0]) <= 0.01 && math.Abs(back[1]-q[1]) <= 0.01
		return cell{int(ix), int(iy)}, on
	}
	t.Fatalf("%s has no pin %s", title, connector)
	return cell{}, false
}

func TestPerfboardSVGPinsAreOnTheGrid(t *testing.T) {
	const cols, rows = 6, 5
	b, ok := parts.PerfboardSVG(cols, rows)
	if !ok {
		t.Fatal("no svg")
	}
	info, ok := ParseSVG(b)
	if !ok {
		t.Fatal("svg not read")
	}
	if got, want := pxToMM(info.W), 2.54*(cols+1); math.Abs(got-want) > 0.02 {
		t.Errorf("width %.3f mm, want %.3f", got, want)
	}
	for iy := 0; iy < rows; iy++ {
		for jx := 0; jx < cols; jx++ {
			x, y, ok := info.Pin(fmt.Sprintf("connector%dpin", iy*1000+jx), "", "")
			if !ok {
				t.Fatalf("hole %d.%d not in the artwork", jx, iy)
			}
			wx, wy := 2.54*float64(jx+1), 2.54*float64(iy+1)
			if math.Abs(pxToMM(x)-wx) > 0.01 || math.Abs(pxToMM(y)-wy) > 0.01 {
				t.Errorf("hole %d.%d at (%.3f, %.3f) mm, want (%.3f, %.3f)", jx, iy, pxToMM(x), pxToMM(y), wx, wy)
			}
		}
	}
	f, _ := parts.PerfboardFZP(cols, rows)
	if len(f.Connectors) != cols*rows {
		t.Fatalf("%d connectors, want %d", len(f.Connectors), cols*rows)
	}
	c, err := f.Connector("connector1002")
	if err != nil || c.Name != "2.1" {
		t.Errorf("connector1002 = %+v, %v; want name 2.1 (column 2, row 1)", c, err)
	}
}

func TestPerfboardSizes(t *testing.T) {
	id, props, err := perfboardRequest("30.20PerfboardModuleID", map[string]string{"size": "12.8"})
	if err != nil || id != "12.8PerfboardModuleID" || props["size"] != "12.8" {
		t.Fatalf("size property: %q %v %v", id, props, err)
	}
	id, props, err = perfboardRequest("30.20PerfboardModuleID", nil)
	if err != nil || id != "30.20PerfboardModuleID" || props["size"] != "30.20" {
		t.Fatalf("default size: %q %v %v", id, props, err)
	}
	for _, bad := range []string{"4.8", "200.8", "8.x", "1.1"} {
		if _, _, err := parts.ParsePerfboardSize(bad); err == nil {
			t.Errorf("size %q accepted", bad)
		}
	}
	if _, _, err := perfboardRequest("300.20PerfboardModuleID", nil); err == nil {
		t.Error("out-of-range module id accepted")
	}
	if id, _, err := perfboardRequest("pair", nil); err != nil || id != "pair" {
		t.Errorf("a part is not changed: %q %v", id, err)
	}
	if _, ok := parts.PerfboardSVG(4, 4); ok {
		t.Error("svg for a 4-column board")
	}
}

func TestAddPerfboardAndResize(t *testing.T) {
	s, lib := newBoard(t, 20, 10)
	sum := s.Describe(lib)
	var board *PartInfo
	for k := range sum.Parts {
		if sum.Parts[k].Title == "Perf1" {
			board = &sum.Parts[k]
		}
	}
	if board == nil || board.ModuleID != "20.10PerfboardModuleID" || board.Properties["size"] != "20.10" {
		t.Fatalf("board: %+v", board)
	}
	if _, ok := board.Positions[parts.Schematic]; ok {
		t.Error("a perfboard has a schematic view")
	}
	if err := s.SetProperty("Perf1", "size", "4.4"); err == nil {
		t.Error("size 4.4 accepted")
	}
	mustAdd(t, s, lib, "pair", "R1", 100, 100, nil)
	if _, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Parts: []string{"R1"}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	maxX, maxY := 0, 0
	for _, c := range []string{"connector0", "connector1"} {
		h, on := holeOf(t, s, lib, "Perf1", "R1", c)
		if !on {
			t.Fatalf("R1 %s is not in a hole", c)
		}
		maxX, maxY = max(maxX, h.x), max(maxY, h.y)
	}
	if maxX < parts.PerfboardMinSize {
		t.Fatalf("R1 lies in columns up to %d; this test needs it further right", maxX)
	}
	// dropping the column R1's far pin is in must be refused, and the board keeps its size
	if err := s.SetProperty("Perf1", "size", fmt.Sprintf("%d.10", maxX)); err == nil || !strings.Contains(err.Error(), "R1") {
		t.Errorf("shrinking under R1 accepted or unexplained: %v", err)
	}
	if err := s.SetProperty("Perf1", "size", "20.10"); err != nil {
		t.Errorf("keeping the size: %v", err)
	}
	if err := s.SetProperty("Perf1", "size", "24.12"); err != nil {
		t.Fatalf("growing: %v", err)
	}
	if got := s.Describe(lib).Parts[0]; got.ModuleID != "24.12PerfboardModuleID" || got.Properties["size"] != "24.12" {
		t.Errorf("after growing: module %s, size property %q", got.ModuleID, got.Properties["size"])
	}
	if _, ok := holeOf(t, s, lib, "Perf1", "R1", "connector0"); !ok {
		t.Error("growing moved R1 off its holes")
	}
}

func TestAddPartRefusesStripboardPlacement(t *testing.T) {
	s, lib := newBoard(t, 10, 10)
	mustAdd(t, s, lib, "15.20Stripboard2ModuleID", "Strip1", 0, 60, nil)
	if _, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Board: "Strip1"}); err == nil || !strings.Contains(err.Error(), "stripboard") {
		t.Errorf("stripboard accepted as the board: %v", err)
	}
	if _, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Board: "R9"}); err == nil {
		t.Error("unknown board accepted")
	}
}

func TestPlacementGridNoOverlapAndCheaper(t *testing.T) {
	s, lib := newBoard(t, 14, 10)
	// deliberately bad start: the parts are far apart and the wires long
	mustAdd(t, s, lib, "pair", "R1", 0, 200, nil)
	mustAdd(t, s, lib, "pair", "R2", 300, 0, nil)
	mustAdd(t, s, lib, "dip", "U1", 150, 120, nil)
	mustAdd(t, s, lib, "fine", "F1", 40, 40, nil)
	for _, w := range [][4]string{{"R1", "connector1", "U1", "connector0"}, {"R2", "connector0", "U1", "connector5"}, {"R1", "connector0", "R2", "connector1"}} {
		if _, err := s.Connect(lib, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Error("a dry run says applied")
	}
	if res.After.Cost >= res.Before.Cost {
		t.Errorf("cost did not fall: before %v, after %v", res.Before, res.After)
	}
	if len(res.Placed) != 3 {
		t.Errorf("placed %d parts, want 3: %+v", len(res.Placed), res)
	}
	var skippedF1 bool
	for _, sk := range res.Skipped {
		if sk.Part == "F1" && strings.Contains(sk.Reason, "grid") {
			skippedF1 = true
		}
	}
	if !skippedF1 {
		t.Errorf("F1 (2 mm pitch) not reported as off the grid: %+v", res.Skipped)
	}
	// every pin in a hole of the board, and no hole used twice
	used := map[string]string{}
	for _, pl := range res.Placed {
		for pin, hole := range pl.Holes {
			var jx, iy int
			if _, err := fmt.Sscanf(hole, "%d.%d", &jx, &iy); err != nil || jx < 0 || iy < 0 || jx >= 14 || iy >= 10 {
				t.Errorf("%s.%s at %q: not a hole of the board", pl.Part, pin, hole)
			}
			if other, dup := used[hole]; dup {
				t.Errorf("hole %s used by %s and %s", hole, other, pl.Part)
			}
			used[hole] = pl.Part
		}
	}
	if _, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Apply: true}); err != nil {
		t.Fatal(err)
	}
	for _, pl := range res.Placed {
		for pin, hole := range pl.Holes {
			var jx, iy int
			fmt.Sscanf(hole, "%d.%d", &jx, &iy)
			conn := map[string]string{"A": "connector0", "B": "connector1", "1": "connector0"}[pin]
			if pl.Part == "U1" {
				conn = fmt.Sprintf("connector%d", pinIndex(pin))
			}
			got, on := holeOf(t, s, lib, "Perf1", pl.Part, conn)
			if !on || got.x != jx || got.y != iy {
				t.Errorf("%s pin %s applied at %+v (on hole %v), reported %s", pl.Part, pin, got, on, hole)
			}
		}
	}
	// the wires follow the parts and the board records the plug-ins
	res2, err := s.PlaceOnPerfboard(lib, PerfboardOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res2.After.Cost > res.After.Cost+1e-9 {
		t.Errorf("a second run found a worse layout: %v then %v", res.After.Cost, res2.After.Cost)
	}
}

func pinIndex(name string) int {
	var n int
	fmt.Sscanf(name, "%d", &n)
	return n - 1
}

func TestPlacementIsReproducible(t *testing.T) {
	build := func() *Sketch {
		s, lib := newBoard(t, 12, 9)
		mustAdd(t, s, lib, "pair", "R1", 0, 150, nil)
		mustAdd(t, s, lib, "pair", "R2", 200, 0, nil)
		mustAdd(t, s, lib, "pair", "R3", 90, 90, nil)
		s.Connect(lib, parts.Breadboard, Endpoint{"R1", "connector1"}, Endpoint{"R2", "connector0"}, ConnectOptions{})
		s.Connect(lib, parts.Breadboard, Endpoint{"R2", "connector1"}, Endpoint{"R3", "connector0"}, ConnectOptions{})
		return s
	}
	_, lib := newBoard(t, 12, 9)
	a, err := build().PlaceOnPerfboard(lib, PerfboardOptions{Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	b, err := build().PlaceOnPerfboard(lib, PerfboardOptions{Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(a.Placed) != fmt.Sprint(b.Placed) || a.After != b.After {
		t.Errorf("same seed, different layouts:\n%+v\n%+v", a, b)
	}
}

func TestFixedPartStaysAndKeepsItsHoles(t *testing.T) {
	s, lib := newBoard(t, 10, 6)
	mustAdd(t, s, lib, "pair", "R1", 100, 100, nil)
	if _, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Parts: []string{"R1"}, Apply: true}); err != nil {
		t.Fatal(err)
	}
	before := s.Describe(lib)
	pos := func(sum Summary, title string) Placing {
		for _, p := range sum.Parts {
			if p.Title == title {
				return p.Positions[parts.Breadboard]
			}
		}
		t.Fatalf("no part %s", title)
		return Placing{}
	}
	fixedAt := pos(before, "R1")
	mustAdd(t, s, lib, "pair", "R2", 200, 0, nil)
	res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Fixed: []string{"R1"}, Parts: []string{"R2"}, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Fixed) != 1 || res.Fixed[0] != "R1" {
		t.Errorf("fixed = %v", res.Fixed)
	}
	after := s.Describe(lib)
	if got := pos(after, "R1"); got != fixedAt {
		t.Errorf("fixed R1 moved from %+v to %+v", fixedAt, got)
	}
	r1 := map[string]bool{}
	for _, c := range []string{"connector0", "connector1"} {
		h, on := holeOf(t, s, lib, "Perf1", "R1", c)
		if !on {
			t.Fatalf("R1 %s not in a hole", c)
		}
		r1[fmt.Sprint(h)] = true
	}
	for _, pl := range res.Placed {
		if pl.Part == "R1" {
			t.Error("fixed part listed as placed")
		}
		for _, hole := range pl.Holes {
			var jx, iy int
			fmt.Sscanf(hole, "%d.%d", &jx, &iy)
			if r1[fmt.Sprint(cell{jx, iy})] {
				t.Errorf("R2 uses hole %s of the fixed R1", hole)
			}
		}
	}
}

func TestNoRoomSuggestsASize(t *testing.T) {
	s, lib := newBoard(t, 5, 5)
	for k := 0; k < 4; k++ {
		mustAdd(t, s, lib, "dip", fmt.Sprintf("U%d", k+1), float64(40*k), 0, nil)
	}
	res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) == 0 {
		t.Fatalf("four DIPs on 5x5 all placed: %+v", res.Placed)
	}
	var suggested bool
	for _, n := range res.Notes {
		if strings.Contains(n, "too small") || strings.Contains(n, "no room") {
			suggested = true
		}
	}
	if !suggested {
		t.Errorf("no size suggested: %v", res.Notes)
	}
}

func TestThirtyPartsTiming(t *testing.T) {
	// each test part covers about 18 holes (its 48 px body and pins), so 30 of them need a board of about 30 by 30
	s, lib := newBoard(t, 30, 30)
	for k := 0; k < 30; k++ {
		title := fmt.Sprintf("R%d", k+1)
		mustAdd(t, s, lib, "pair", title, float64(k%6)*60, float64(k/6)*60, nil)
		if k > 0 {
			prev := fmt.Sprintf("R%d", k)
			if _, err := s.Connect(lib, parts.Breadboard, Endpoint{prev, "connector1"}, Endpoint{title, "connector0"}, ConnectOptions{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	start := time.Now()
	res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{})
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("30 parts on 30x30: %v, cost %.1f -> %.1f, placed %d, skipped %d", took, res.Before.Cost, res.After.Cost, len(res.Placed), len(res.Skipped))
	if len(res.Placed) != 30 {
		t.Errorf("placed %d of 30: %+v", len(res.Placed), res.Skipped)
	}
	if took > 5*time.Second {
		t.Errorf("took %v", took)
	}
	// applied: no two artwork boxes overlap, no pins touch
	if _, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Apply: true}); err != nil {
		t.Fatal(err)
	}
	rep := s.CheckLayout(lib, parts.Breadboard)
	for _, is := range rep.Issues {
		if is.Kind == "parts-overlap" || is.Kind == "pin-contact" {
			t.Errorf("after placing: %s %s: %s", is.Level, is.Kind, is.Text)
		}
	}
}

func TestSegmentsCrossAndMST(t *testing.T) {
	if !segmentsCross(pt{0, 0}, pt{2, 2}, pt{0, 2}, pt{2, 0}) {
		t.Error("X not a crossing")
	}
	if segmentsCross(pt{0, 0}, pt{2, 2}, pt{2, 2}, pt{4, 0}) {
		t.Error("shared end counted as a crossing")
	}
	var edges int
	if got := primMST([]pt{{0, 0}, {3, 0}, {3, 4}}, func(a, b pt) { edges++ }); got != 7 || edges != 2 {
		t.Errorf("mst = %v over %d edges, want 7 over 2", got, edges)
	}
}

// With the real parts library: the library's own perfboard row, and sizes it does not list.
func TestPerfboardFromLibrary(t *testing.T) {
	cat := catalog(t)
	hits, err := cat.Search(parts.Query{Text: "perfboard"})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, h := range hits {
		found = found || h.ModuleID == "30.20PerfboardModuleID"
	}
	if !found {
		t.Errorf("search for perfboard found no 30.20PerfboardModuleID: %+v", hits)
	}
	p, err := cat.Get("12.8PerfboardModuleID")
	if err != nil || len(p.Views) != 1 || p.Views[0] != parts.Breadboard {
		t.Errorf("12.8 from the library: %+v %v", p, err)
	}
	s, err := Parse(project.Template)
	if err != nil {
		t.Fatal(err)
	}
	title, err := s.AddPart(cat, "30.20PerfboardModuleID", AddOptions{Properties: map[string]string{"size": "12.8"}})
	if err != nil {
		t.Fatal(err)
	}
	sum := s.Describe(cat)
	if len(sum.Parts) != 1 || sum.Parts[0].Title != title || sum.Parts[0].ModuleID != "12.8PerfboardModuleID" {
		t.Errorf("added board: %+v", sum.Parts)
	}
	res, err := s.PlaceOnPerfboard(cat, PerfboardOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Placed) != 0 || len(res.Notes) == 0 {
		t.Errorf("an empty board: %+v", res)
	}
}
