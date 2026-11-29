package sketch

import (
	"math"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// modLib is a resolver with any number of fake parts: each has an FZP and an SVG.
type modLib map[string][2]string

func (l modLib) FZP(id string) (*parts.FZP, string, error) {
	m, ok := l[id]
	if !ok {
		return nil, "", parts.ErrNotFound
	}
	f, err := parts.ParseFZP([]byte(m[0]))
	return f, id + ".fzp", err
}

func (l modLib) SVG(id, view string) ([]byte, error) {
	m, ok := l[id]
	if !ok {
		return nil, parts.ErrNotFound
	}
	return []byte(m[1]), nil
}

// bar is 80×40 px (not square, so a quarter turn changes its box): pin L at the left edge, pin R at
// the right edge, both 6 px square, at mid height.
const barFZP = `<module moduleId="bar"><title>Bar</title><label>B</label>
<views>
<breadboardView><layers image="bar.svg"><layer layerId="breadboard"/></layers></breadboardView>
<schematicView><layers image="bar.svg"><layer layerId="schematic"/></layers></schematicView>
</views>
<connectors>
<connector id="connector0" name="L"><views><breadboardView><p layer="breadboard" svgId="pinL"/></breadboardView><schematicView><p layer="schematic" svgId="pinL"/></schematicView></views></connector>
<connector id="connector1" name="R"><views><breadboardView><p layer="breadboard" svgId="pinR"/></breadboardView><schematicView><p layer="schematic" svgId="pinR"/></schematicView></views></connector>
</connectors></module>`

const barSVG = `<svg width="80" height="40" viewBox="0 0 80 40">
<rect id="body" x="0" y="0" width="80" height="40"/>
<rect id="pinL" x="0" y="17" width="6" height="6"/><rect id="pinR" x="74" y="17" width="6" height="6"/></svg>`

// term is 40×40 px with a pin whose terminal point (where a wire attaches) is off the centre of
// the pin's own element: the element's centre is (5, 5) px, the terminal (3, 7) px.
const termFZP = `<module moduleId="term"><title>Term</title><label>T</label>
<views><schematicView><layers image="term.svg"><layer layerId="schematic"/></layers></schematicView></views>
<connectors><connector id="connector0" name="T"><views><schematicView><p layer="schematic" svgId="pinA" terminalId="termA"/></schematicView></views></connector></connectors></module>`

const termSVG = `<svg width="40" height="40" viewBox="0 0 40 40">
<rect id="body" x="0" y="0" width="40" height="40"/>
<rect id="pinA" x="0" y="0" width="10" height="10"/><rect id="termA" x="2" y="6" width="2" height="2"/></svg>`

func geomLib() modLib {
	return modLib{"bar": {barFZP, barSVG}, "term": {termFZP, termSVG}}
}

func addMod(t *testing.T, s *Sketch, module, title, view string, x, y, rot float64) {
	t.Helper()
	o := AddOptions{Title: title, Rotation: rot}
	if view != "" {
		o.Position = map[string]XY{view: {X: x, Y: y}}
	}
	if _, err := s.AddPart(geomLib(), module, o); err != nil {
		t.Fatal(err)
	}
}

func layoutPart(t *testing.T, r LayoutReport, title string) LayoutPart {
	t.Helper()
	for _, p := range r.Parts {
		if p.Title == title {
			return p
		}
	}
	t.Fatalf("no part %s in %+v", title, r.Parts)
	return LayoutPart{}
}

func approx(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// TestMoveRotatedTopLeft: x and y are the top-left of the box as drawn, whatever the turn.
func TestMoveRotatedTopLeft(t *testing.T) {
	for _, deg := range []float64{0, 90, 180, 270, 450} {
		s, _ := Parse(project.Template)
		addMod(t, s, "bar", "R", "schematic", 10, 10, 0)
		x, y := 20.32, 30.48
		if err := s.Move(geomLib(), "R", "schematic", &x, &y, &deg); err != nil {
			t.Fatal(err)
		}
		p := layoutPart(t, s.CheckLayout(geomLib(), "schematic"), "R")
		if !approx(p.X, x, 0.01) || !approx(p.Y, y, 0.01) {
			t.Errorf("rotation %v: asked (%.2f, %.2f), drawn top-left (%.2f, %.2f)", deg, x, y, p.X, p.Y)
		}
		wantW, wantH := 80.0, 40.0
		if int(deg)%180 == 90 {
			wantW, wantH = 40, 80
		}
		if !approx(p.W, pxToMM(wantW), 0.02) || !approx(p.H, pxToMM(wantH), 0.02) {
			t.Errorf("rotation %v: box %.2f x %.2f mm", deg, p.W, p.H)
		}
	}
}

// TestMoveRotationKeepsTopLeft: a turn alone keeps the drawn top-left where it is.
func TestMoveRotationKeepsTopLeft(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "bar", "R", "schematic", 10, 10, 0)
	for _, deg := range []float64{90, 180, 270} {
		d := deg
		if err := s.Move(geomLib(), "R", "schematic", nil, nil, &d); err != nil {
			t.Fatal(err)
		}
		p := layoutPart(t, s.CheckLayout(geomLib(), "schematic"), "R")
		if !approx(p.X, 10, 0.01) || !approx(p.Y, 10, 0.01) {
			t.Errorf("turn %v moved the top-left to (%.2f, %.2f)", deg, p.X, p.Y)
		}
	}
}

// TestMoveXOnlyKeepsRotation: with a turn in place, an x alone moves the drawn box in x and keeps y.
func TestMoveXOnlyKeepsRotation(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "bar", "R", "schematic", 10, 10, 90)
	x := 30.0
	if err := s.Move(geomLib(), "R", "schematic", &x, nil, nil); err != nil {
		t.Fatal(err)
	}
	p := layoutPart(t, s.CheckLayout(geomLib(), "schematic"), "R")
	if !approx(p.X, 30, 0.01) || !approx(p.Y, 10, 0.01) || !approx(p.H, pxToMM(80), 0.02) {
		t.Errorf("x only: (%.2f, %.2f), %.2f high", p.X, p.Y, p.H)
	}
}

// TestAddPartRotatedPosition: a part added with a position and a turn is drawn with its top-left there.
func TestAddPartRotatedPosition(t *testing.T) {
	for _, deg := range []float64{90, 180, 270} {
		s, _ := Parse(project.Template)
		addMod(t, s, "bar", "R", "schematic", 20.32, 30.48, deg)
		p := layoutPart(t, s.CheckLayout(geomLib(), "schematic"), "R")
		if !approx(p.X, 20.32, 0.01) || !approx(p.Y, 30.48, 0.01) {
			t.Errorf("rotation %v: drawn at (%.2f, %.2f)", deg, p.X, p.Y)
		}
	}
}

// pinAt returns the attach point (mm) the layout reports for a pin of a part.
func pinAt(t *testing.T, r LayoutReport, title, pin string) (float64, float64) {
	t.Helper()
	p := layoutPart(t, r, title)
	lp, ok := p.Pins[pin]
	if !ok {
		t.Fatalf("%s has no pin %s: %+v", title, pin, p.Pins)
	}
	return lp.EndX, lp.EndY
}

// TestMoveAnchorsConnector: a pin placed on (x, y) is where its wire attaches, after a turn too.
func TestMoveAnchorsConnector(t *testing.T) {
	for _, tc := range []struct {
		connector string
		deg       float64
		x, y      float64
	}{
		{"connector0", 0, 50.8, 25.4},
		{"connector0", 90, 50.8, 25.4},
		{"connector1", 180, 12.7, 40.64},
		{"connector1", 270, 63.5, 7.62},
	} {
		s, _ := Parse(project.Template)
		addMod(t, s, "bar", "R", "schematic", 0, 0, 0)
		x, y, d := tc.x, tc.y, tc.deg
		if err := s.MoveTo(geomLib(), "R", "schematic", MoveOptions{X: &x, Y: &y, Rotate: &d, Connector: tc.connector}); err != nil {
			t.Fatal(err)
		}
		r := s.CheckLayout(geomLib(), "schematic")
		name := map[string]string{"connector0": "L", "connector1": "R"}[tc.connector]
		ex, ey := pinAt(t, r, "R", name)
		if !approx(ex, tc.x, 0.01) || !approx(ey, tc.y, 0.01) {
			t.Errorf("%s turn %v: pin at (%.2f, %.2f), asked (%.2f, %.2f)", tc.connector, tc.deg, ex, ey, tc.x, tc.y)
		}
	}
}

// TestMoveAnchorKeepsPinWhenOnlyTurned: a turn with a connector and no x or y keeps that pin where it is.
func TestMoveAnchorKeepsPinWhenOnlyTurned(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "bar", "R", "schematic", 0, 0, 0)
	x, y := 50.8, 25.4
	if err := s.MoveTo(geomLib(), "R", "schematic", MoveOptions{X: &x, Y: &y, Connector: "connector0"}); err != nil {
		t.Fatal(err)
	}
	d := 90.0
	if err := s.MoveTo(geomLib(), "R", "schematic", MoveOptions{Rotate: &d, Connector: "connector0"}); err != nil {
		t.Fatal(err)
	}
	ex, ey := pinAt(t, s.CheckLayout(geomLib(), "schematic"), "R", "L")
	if !approx(ex, 50.8, 0.01) || !approx(ey, 25.4, 0.01) {
		t.Errorf("pin moved to (%.2f, %.2f)", ex, ey)
	}
}

func TestMoveAnchorUnknownConnector(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "bar", "R", "schematic", 0, 0, 0)
	x := 1.0
	if err := s.MoveTo(geomLib(), "R", "schematic", MoveOptions{X: &x, Connector: "connector9"}); err == nil {
		t.Error("an unknown connector should fail")
	}
}

// TestLayoutEndIsTerminal: where a pin's wire attaches is the terminal point, not the centre of the
// pin's own element; the area keeps the element.
func TestLayoutEndIsTerminal(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "term", "T", "schematic", 10, 10, 0)
	r := s.CheckLayout(geomLib(), "schematic")
	p := layoutPart(t, r, "T")
	lp := p.Pins["T"]
	wantEndX := pxToMM(mmToPx(10) + 3)
	wantEndY := pxToMM(mmToPx(10) + 7)
	wantX := pxToMM(mmToPx(10) + 5)
	if !approx(lp.EndX, wantEndX, 0.01) || !approx(lp.EndY, wantEndY, 0.01) {
		t.Errorf("end (%.2f, %.2f), want (%.2f, %.2f)", lp.EndX, lp.EndY, wantEndX, wantEndY)
	}
	if !approx(lp.X, wantX, 0.01) {
		t.Errorf("area centre x %.2f, want %.2f", lp.X, wantX)
	}
	if approx(lp.EndX, lp.X, 0.05) {
		t.Errorf("the terminal should differ from the area's centre in this fixture: %+v", lp)
	}
}

// TestWireStartsAtTerminal: a wire from a pin with a terminal point starts exactly there, and the
// layout's end point for that pin is where the wire is.
func TestWireStartsAtTerminal(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "term", "T", "schematic", 0, 0, 0)
	addMod(t, s, "bar", "R", "schematic", 30, 30, 0)
	titles, err := s.Connect(geomLib(), "schematic", Endpoint{"T", "connector0"}, Endpoint{"R", "connector0"}, ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r := s.CheckLayout(geomLib(), "schematic")
	ex, ey := pinAt(t, r, "T", "T")
	m := s.model(geomLib(), "schematic")
	var w *seg
	for k := range m.wires {
		if m.wires[k].title == titles[0] {
			w = &m.wires[k]
		}
	}
	if w == nil {
		t.Fatalf("wire %v not in the model", titles)
	}
	if !approx(pxToMM(w.x1), ex, 0.01) || !approx(pxToMM(w.y1), ey, 0.01) {
		t.Errorf("wire starts at (%.2f, %.2f), pin ends at (%.2f, %.2f)", pxToMM(w.x1), pxToMM(w.y1), ex, ey)
	}
}

// TestPinsRoundTripThroughWaypoints: a wire given a waypoint taken from end_x/end_y starts at that pin.
func TestPinsRoundTripThroughWaypoints(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "term", "T", "schematic", 0, 0, 0)
	addMod(t, s, "bar", "R", "schematic", 40, 0, 0)
	ex, ey := pinAt(t, s.CheckLayout(geomLib(), "schematic"), "T", "T")
	if _, err := s.Connect(geomLib(), "schematic", Endpoint{"T", "connector0"}, Endpoint{"R", "connector0"},
		ConnectOptions{Via: []XY{{X: ex, Y: ey + 10}}}); err != nil {
		t.Fatal(err)
	}
	// the first leg starts at the reported end, so it is a straight run down from there
	first := s.model(geomLib(), "schematic").wires[0]
	if !approx(pxToMM(first.x1), ex, 0.01) || !approx(pxToMM(first.y1), ey, 0.01) {
		t.Errorf("first leg starts at (%.2f, %.2f), the reported end is (%.2f, %.2f)", pxToMM(first.x1), pxToMM(first.y1), ex, ey)
	}
}

// TestMoveErrorsNameThePart: a view the part is not in is named in the error.
func TestMoveErrorsNameThePart(t *testing.T) {
	s, _ := Parse(project.Template)
	addMod(t, s, "term", "T", "schematic", 0, 0, 0)
	x := 1.0
	err := s.MoveTo(geomLib(), "T", "breadboard", MoveOptions{X: &x})
	if err == nil || !strings.Contains(err.Error(), "T is not in the breadboard view") {
		t.Errorf("err %v", err)
	}
}
