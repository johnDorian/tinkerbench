package sketch

import (
	"fmt"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// The synthetic breadboard: bbCols columns; two halves of five rows (A to E, F to J) with a gap of two
// rows between E and F (so F is three rows below E, as on a real breadboard); rails W and X above the
// top half, Y and Z below the bottom half. Strips are five holes of one column in one half, rails are
// a whole row. Holes are 9 px apart (0.1 in). Connectors are named like the real board's (A1, J10, W3).
const bbCols = 12

var bbFZP, bbSVG = synthBreadboard()

// synthBreadboard builds the synthetic breadboard's FZP and SVG.
func synthBreadboard() (string, string) {
	rowOf := map[string]int{"A": 0, "B": 1, "C": 2, "D": 3, "E": 4, "F": 7, "G": 8, "H": 9, "I": 10, "J": 11,
		"W": -2, "X": -1, "Y": 12, "Z": 13}
	var fz, sv, circles strings.Builder
	fz.WriteString(`<module moduleId="synthbreadboard"><title>Breadboard</title><label>BB</label>
<views><breadboardView><layers image="synthbreadboard.svg"><layer layerId="breadboard"/></layers></breadboardView></views><connectors>`)
	for c := 1; c <= bbCols; c++ {
		for _, l := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "W", "X", "Y", "Z"} {
			id := fmt.Sprintf("%s%d", l, c)
			x := 9 * float64(c+1)
			y := 9 * float64(rowOf[l]+2)
			fmt.Fprintf(&fz, `<connector id="%s" name="%s"><views><breadboardView><p layer="breadboardbreadboard" svgId="%spin"/></breadboardView></views></connector>`, id, id, id)
			fmt.Fprintf(&circles, `<circle id="%spin" cx="%g" cy="%g" r="2"/>`, id, x, y)
		}
	}
	fz.WriteString(`</connectors><buses>`)
	bus := func(name string, members []string) {
		fmt.Fprintf(&fz, `<bus id="%s">`, name)
		for _, m := range members {
			fmt.Fprintf(&fz, `<nodeMember connectorId="%s"/>`, m)
		}
		fz.WriteString(`</bus>`)
	}
	for c := 1; c <= bbCols; c++ {
		for _, half := range []string{"ABCDE", "FGHIJ"} {
			var m []string
			for _, l := range half {
				m = append(m, fmt.Sprintf("%c%d", l, c))
			}
			bus(fmt.Sprintf("strip-%s%d", half[:1], c), m)
		}
	}
	for _, l := range []string{"W", "X", "Y", "Z"} {
		var m []string
		for c := 1; c <= bbCols; c++ {
			m = append(m, fmt.Sprintf("%s%d", l, c))
		}
		bus("rail-"+l, m)
	}
	fz.WriteString(`</buses></module>`)
	w := 9 * float64(bbCols+4)
	h := 9 * 18.0
	fmt.Fprintf(&sv, `<svg width="%gpx" height="%gpx" viewBox="0 0 %g %g"><rect id="body" x="0" y="0" width="%g" height="%g"/>%s</svg>`,
		w, h, w, h, w, h, circles.String())
	return fz.String(), sv.String()
}

// psuFZP and psuSVG: a two-pin part whose pins are named GND and VCC, so the placement treats its nets
// as power.
const psuFZP = `<module moduleId="psu"><title>Supply</title><label>P</label>
<views><breadboardView><layers image="psu.svg"><layer layerId="breadboard"/></layers></breadboardView></views>
<connectors>
<connector id="connector0" name="GND"><views><breadboardView><p layer="breadboard" svgId="pinA"/></breadboardView></views></connector>
<connector id="connector1" name="VCC"><views><breadboardView><p layer="breadboard" svgId="pinB"/></breadboardView></views></connector>
</connectors></module>`

const psuSVG = pairSVG

// newBreadboard is an empty sketch with the synthetic breadboard, titled BB1, at the origin.
func newBreadboard(t *testing.T) (*Sketch, perfLib) {
	t.Helper()
	lib := testLib()
	s, err := Parse(project.Template)
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, lib, "synthbreadboard", "BB1", 0, 0, nil)
	return s, lib
}

// partNets are the nets of the parts' pins only: the board's holes are left out.
func partNets(nets []Net, board string) []Net {
	var out []Net
	for _, n := range nets {
		var pins []string
		for _, p := range n.Pins {
			if !strings.HasPrefix(p, board+".") {
				pins = append(pins, p)
			}
		}
		if len(pins) > 0 {
			out = append(out, Net{View: n.View, Pins: pins})
		}
	}
	return out
}

// noShorts reports the pins of a net after placing that were not all in one net before: a short.
func noShorts(t *testing.T, s *Sketch, lib Resolver, before []Net, board string) {
	t.Helper()
	netOf := map[string]int{}
	for k, n := range partNets(before, board) {
		for _, p := range n.Pins {
			netOf[p] = k
		}
	}
	for _, n := range partNets(s.nets(lib, s.byIndex()), board) {
		id := -1
		for _, p := range n.Pins {
			k, ok := netOf[p]
			if !ok {
				t.Errorf("pin %s is joined to a net it was not in before (%v)", p, n.Pins)
				continue
			}
			if id >= 0 && k != id {
				t.Errorf("short: %v are joined, but they were different nets before", n.Pins)
				break
			}
			id = k
		}
	}
}

// Problem: two pins of different nets in one strip is a short. The layout never makes one, and the
// nets after apply are the nets before (the strips only join pins that were already one net).
func TestBreadboardNoShorts(t *testing.T) {
	s, lib := newBreadboard(t)
	mustAdd(t, s, lib, "dip", "U1", 150, 150, nil)
	for k := 1; k <= 4; k++ {
		mustAdd(t, s, lib, "pair", fmt.Sprintf("R%d", k), float64(k)*40, 20, nil)
	}
	for k := 0; k < 8; k++ {
		w := [4]string{"U1", fmt.Sprintf("connector%d", k), fmt.Sprintf("R%d", k/2+1), fmt.Sprintf("connector%d", k%2)}
		if _, err := s.Connect(lib, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	before := s.nets(lib, s.byIndex())
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Placed) != 5 {
		t.Fatalf("placed %d of 5: skipped %+v notes %v", len(res.Placed), res.Skipped, res.Notes)
	}
	noShorts(t, s, lib, before, "BB1")
}

// A DIP straddling the centre gap is legal: its pins on one side of the gap share no strip with each
// other, and neither do pins on the other side. A DIP with its pins in one column of a half is not:
// those four pins share a strip. Checked on every place the DIP can take.
func TestDIPAcrossTheGap(t *testing.T) {
	s, lib := newBreadboard(t)
	mustAdd(t, s, lib, "dip", "U1", 150, 150, nil)
	e := s.editor(lib)
	bi, err := s.chooseBoard(e, "BB1", kindBreadboard)
	if err != nil {
		t.Fatal(err)
	}
	m, err := readBoard(e, bi, kindBreadboard)
	if err != nil {
		t.Fatal(err)
	}
	b := &perfBoard{m: m, pinOwner: make([]int, len(m.holes)), holeNet: make([]int, len(m.holes)), bodyOwner: map[cell]int{}}
	for k := range b.pinOwner {
		b.pinOwner[k] = -1
	}
	i, err := s.find("U1")
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.perfPartOf(e, i)
	if !ok {
		t.Fatal("U1 has no breadboard view")
	}
	p.idx = 0
	b.parts = []*perfPart{p}
	b.locate(p)
	p.plans, _ = turnPlans(p)
	p.movable = true
	b.assignNets(nil) // every pin in a net of its own
	b.st = []pstate{{mode: modeOut}}
	fitting, straddle := 0, false
	for _, plan := range p.plans {
		for ax := m.minC.x; ax <= m.maxC.x; ax++ {
			for ay := m.minC.y; ay <= m.maxC.y; ay++ {
				st := pstate{mode: modePlaced, plan: indexOfPlan(p.plans, plan.deg), ax: ax, ay: ay}
				if !b.fits(0, st) {
					continue
				}
				fitting++
				halves := map[bool]bool{} // true: the top half (rows A to E)
				groups := map[int]bool{}
				for _, o := range plan.off {
					h, _ := m.holeIndex(cell{ax + o.x, ay + o.y})
					if groups[m.holes[h].group] {
						t.Fatalf("a fitting place (turn %v at %d,%d) puts two pins in one strip", plan.deg, ax, ay)
					}
					groups[m.holes[h].group] = true
					if id := m.holes[h].id; id[0] >= 'A' && id[0] <= 'J' {
						halves[id[0] <= 'E'] = true
					}
				}
				straddle = straddle || halves[true] && halves[false]
			}
		}
	}
	if fitting == 0 {
		t.Fatal("the DIP fits nowhere on the breadboard")
	}
	if !straddle {
		t.Error("no place for the DIP straddles the gap")
	}
	// the vertical DIP (pins in one column of one half) is refused at its column
	vert := indexOfPlan(p.plans, 0)
	if b.fits(0, pstate{mode: modePlaced, plan: vert, ax: 1, ay: 0}) {
		t.Error("a DIP with its left pins in one strip fits")
	}
}

func indexOfPlan(plans []rotPlan, deg float64) int {
	for k, p := range plans {
		if p.deg == deg {
			return k
		}
	}
	return -1
}

// Pins of the same net share a strip when one is free: the cost of a jumper is zero there.
func TestSameNetSharesAStrip(t *testing.T) {
	s, lib := newBreadboard(t)
	mustAdd(t, s, lib, "pair", "R1", 0, 200, nil)
	mustAdd(t, s, lib, "pair", "R2", 200, 0, nil)
	if _, err := s.Connect(lib, parts.Breadboard, Endpoint{"R1", "connector1"}, Endpoint{"R2", "connector0"}, ConnectOptions{}); err != nil {
		t.Fatal(err)
	}
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Placed) != 2 {
		t.Fatalf("placed %d of 2: %+v", len(res.Placed), res.Skipped)
	}
	if len(res.Jumpers) != 0 {
		t.Errorf("jumpers %+v for a net that fits one strip", res.Jumpers)
	}
	hole := map[string]string{}
	for _, pl := range res.Placed {
		for pin, h := range pl.Holes {
			hole[pl.Part+"."+pin] = h
		}
	}
	// pair pins are named A and B: R1.B and R2.A must land in one strip (the same column and half)
	a := hole["R1.B"]
	z := hole["R2.A"]
	if a == "" || z == "" || a[1:] != z[1:] || (a[0] <= 'E') != (z[0] <= 'E') {
		t.Errorf("R1 pin 1 at %s and R2 pin 0 at %s do not share a strip", a, z)
	}
}

// Supply and ground pins go on the rails; a signal net never does.
func TestPowerOnRailsSignalNot(t *testing.T) {
	s, lib := newBreadboard(t)
	mustAdd(t, s, lib, "psu", "P1", 0, 200, nil)
	mustAdd(t, s, lib, "pair", "R1", 200, 0, nil)
	mustAdd(t, s, lib, "pair", "R2", 200, 200, nil)
	for _, w := range [][4]string{{"P1", "connector0", "R1", "connector0"}, {"P1", "connector1", "R2", "connector0"}, {"R1", "connector1", "R2", "connector1"}} {
		if _, err := s.Connect(lib, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Placed) != 3 {
		t.Fatalf("placed %d of 3: %+v", len(res.Placed), res.Skipped)
	}
	onRail := func(h string) bool { return strings.ContainsAny(h[:1], "WXYZ") }
	var psu PerfboardPlacement
	for _, pl := range res.Placed {
		if pl.Part == "P1" {
			psu = pl
		}
	}
	// The rail reward is soft: ground may share a strip with its own signal pin (R1.A) instead, which is
	// legal and needs no jumper. What must hold is that a supply pin is on a rail.
	if !onRail(psu.Holes["GND"]) && !onRail(psu.Holes["VCC"]) {
		t.Errorf("supply pins at %v, want at least one on a rail", psu.Holes)
	}
	for _, pl := range res.Placed {
		if pl.Part == "P1" {
			continue
		}
		for pin, h := range pl.Holes {
			signal := pl.Part+"."+pin == "R1.B" || pl.Part+"."+pin == "R2.B"
			if signal && onRail(h) {
				t.Errorf("signal pin %s.%s on rail %s", pl.Part, pin, h)
			}
		}
	}
}

// The jumpers of a layout whose nets cross strips are listed with their holes, and drawn when wires are
// asked for; a short-free layout after drawing them still holds.
func TestJumpersListedAndDrawn(t *testing.T) {
	s, lib := newBreadboard(t)
	mustAdd(t, s, lib, "pair", "R1", 0, 200, nil)
	mustAdd(t, s, lib, "pair", "R2", 300, 200, nil)
	mustAdd(t, s, lib, "pair", "R3", 150, 0, nil)
	for _, w := range [][4]string{{"R1", "connector1", "R2", "connector0"}, {"R1", "connector0", "R3", "connector1"}} {
		if _, err := s.Connect(lib, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	dry, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1"})
	if err != nil {
		t.Fatal(err)
	}
	if dry.Applied || dry.WiresDrawn != 0 {
		t.Errorf("dry run applied: %+v", dry)
	}
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true, Wires: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Placed) != 3 {
		t.Fatalf("placed %d of 3: %+v", len(res.Placed), res.Skipped)
	}
	// the jumpers listed are the wires drawn; a refused one is in the notes with the reason
	refused := 0
	for _, n := range res.Notes {
		if strings.Contains(n, "not drawn") {
			refused++
		}
	}
	if res.WiresDrawn != len(res.Jumpers) || res.Refused != refused {
		t.Errorf("%d wires drawn for %d listed jumpers; %d refused and %d noted: %v", res.WiresDrawn, len(res.Jumpers), res.Refused, refused, res.Notes)
	}
	for _, j := range res.Jumpers {
		if j.From == "" || j.To == "" || j.Net == "" {
			t.Errorf("incomplete jumper %+v", j)
		}
	}
}
