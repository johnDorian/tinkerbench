package sketch

import (
	"fmt"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// hooks restores the test seams when the test ends.
func hooks(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		jumperRefusal = nil
		layoutTry = nil
	})
}

// pairSupplyLayout: a supply P1 (GND, VCC) wired to two pairs, and a signal between the pairs.
func pairSupplyLayout(t *testing.T) (*Sketch, perfLib) {
	t.Helper()
	s, lib := newBreadboard(t)
	mustAdd(t, s, lib, "psu", "P1", 0, 200, nil)
	mustAdd(t, s, lib, "pair", "R1", 200, 0, nil)
	mustAdd(t, s, lib, "pair", "R2", 200, 200, nil)
	for _, w := range [][4]string{{"P1", "connector0", "R1", "connector0"}, {"P1", "connector1", "R2", "connector0"}, {"R1", "connector1", "R2", "connector1"}} {
		if _, err := s.Connect(lib, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return s, lib
}

// railLetter is the bus letter of a rail hole id (W, X, Y or Z), or "" for a strip hole.
func railLetter(h string) string {
	if h != "" && strings.ContainsAny(h[:1], "WXYZ") {
		return h[:1]
	}
	return ""
}

// a jumper whose end is a hole of the given polarity's rails
func touchesRail(js []Jumper, letters string) bool {
	for _, j := range js {
		for _, h := range []string{j.From, j.To} {
			if l := railLetter(h); l != "" && strings.Contains(letters, l) {
				return true
			}
		}
	}
	return false
}

// Pin's own hole refused: the jumper that would start there takes another hole of the strip and draws.
func TestJumperFallsBackFromPinHole(t *testing.T) {
	hooks(t)
	s, lib := pairSupplyLayout(t)
	dry, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1"})
	if err != nil {
		t.Fatal(err)
	}
	var pinHole string
	for _, pl := range dry.Placed {
		if pl.Part == "R1" {
			pinHole = pl.Holes["A"]
		}
	}
	if pinHole == "" {
		t.Fatal("R1 pin A has no hole")
	}
	jumperRefusal = func(from, to string) error {
		if from == pinHole || to == pinHole {
			return fmt.Errorf("refused: %s is blocked", pinHole)
		}
		return nil
	}
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true, Wires: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Refused != 0 {
		t.Fatalf("%d jumpers refused: %v", res.Refused, res.Notes)
	}
	for _, j := range res.Jumpers {
		if j.From == pinHole || j.To == pinHole {
			t.Errorf("a jumper uses the blocked pin hole %s: %+v", pinHole, j)
		}
	}
	if res.WiresDrawn == 0 {
		t.Error("no wire drawn")
	}
}

// The first candidate pair the router refuses, the next one is tried and drawn.
func TestFirstRefusalFallsThrough(t *testing.T) {
	hooks(t)
	s, lib := pairSupplyLayout(t)
	calls, refusedFirst := 0, false
	jumperRefusal = func(from, to string) error {
		calls++
		if !refusedFirst {
			refusedFirst = true
			return fmt.Errorf("refused: first try")
		}
		return nil
	}
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true, Wires: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Refused != 0 {
		t.Fatalf("refused %d: %v", res.Refused, res.Notes)
	}
	if calls <= res.WiresDrawn {
		t.Errorf("%d router calls for %d wires: the refused pair was not retried", calls, res.WiresDrawn)
	}
}

// Power pins go to the rails of their polarity: each strip of a supply or ground net has a jumper to
// a rail of its own polarity, or its pin is on that rail already. Ground takes W or Y, supply X or Z.
func TestPowerStripsGetRailJumpers(t *testing.T) {
	hooks(t)
	s, lib := pairSupplyLayout(t)
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true, Wires: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Refused != 0 {
		t.Fatalf("refused %d: %v", res.Refused, res.Notes)
	}
	var psu PerfboardPlacement
	for _, pl := range res.Placed {
		if pl.Part == "P1" {
			psu = pl
		}
	}
	if l := railLetter(psu.Holes["GND"]); l != "" && !strings.Contains("WY", l) {
		t.Errorf("GND pin on rail %s, which is supply", l)
	}
	if l := railLetter(psu.Holes["VCC"]); l != "" && !strings.Contains("XZ", l) {
		t.Errorf("VCC pin on rail %s, which is ground", l)
	}
	if railLetter(psu.Holes["GND"]) == "" && !touchesRail(res.Jumpers, "WY") {
		t.Errorf("GND pin at %s is in a strip and no jumper reaches a ground rail: %+v", psu.Holes["GND"], res.Jumpers)
	}
	if railLetter(psu.Holes["VCC"]) == "" && !touchesRail(res.Jumpers, "XZ") {
		t.Errorf("VCC pin at %s is in a strip and no jumper reaches a supply rail: %+v", psu.Holes["VCC"], res.Jumpers)
	}
	for _, j := range res.Jumpers {
		if railLetter(j.From) != "" && railLetter(j.To) != "" && railLetter(j.From) == railLetter(j.To) {
			t.Errorf("a jumper runs rail to the same rail: %+v", j)
		}
	}
}

// A net that reaches both ground rails (W and Y) joins them: rail to rail, one jumper, in the cost and
// in the jumpers railEdges plans. Unit test on the planner, with a strip at the top and one at the bottom.
func TestSplitRailsGetJoiningJumper(t *testing.T) {
	s, lib := newBreadboard(t)
	e := s.editor(lib)
	bi, err := s.chooseBoard(e, "BB1", kindBreadboard)
	if err != nil {
		t.Fatal(err)
	}
	m, err := readBoard(e, bi, kindBreadboard)
	if err != nil {
		t.Fatal(err)
	}
	group := func(id string) int {
		for h := range m.holes {
			if m.holes[h].id == id {
				return m.holes[h].group
			}
		}
		t.Fatalf("no hole %s", id)
		return -1
	}
	strip := func(g int) cnode { return cnode{key: g, pts: m.gpts[g], hs: m.groups[g]} }
	top, bottom := strip(group("A5")), strip(group("J5"))
	b := &perfBoard{m: m}
	var c layoutCost
	under := 0
	b.railEdges(0, polGround, []cnode{top, bottom}, &c, &under)
	if len(b.jumps) != 3 {
		t.Fatalf("%d jumpers, want 3 (one per strip to its rail, and the join): %+v", len(b.jumps), b.jumps)
	}
	joined := false
	for _, j := range b.jumps {
		l1, l2 := railLetter(m.holes[j.from].id), railLetter(m.holes[j.to].id)
		if l1 != "" && l2 != "" && l1 != l2 {
			joined = l1+l2 == "WY" || l1+l2 == "YW"
		}
	}
	if !joined {
		t.Errorf("no jumper joins the ground rails W and Y: %+v", b.jumps)
	}
	// the supply rails are X and Z: a supply net's strips reach those, not W and Y
	b2 := &perfBoard{m: m}
	var c2 layoutCost
	b2.railEdges(0, polSupply, []cnode{top, bottom}, &c2, &under)
	for _, j := range b2.jumps {
		for _, h := range []int{j.from, j.to} {
			if l := railLetter(m.holes[h].id); l == "W" || l == "Y" {
				t.Errorf("supply net jumps to ground rail %s", l)
			}
		}
	}
	if c2.mst <= 0 {
		t.Error("supply net costs nothing to reach its rails")
	}
}

// Every layout refused: the retry stops after placeTries layouts and keeps one, with a note.
func TestRetryIsBounded(t *testing.T) {
	hooks(t)
	s, lib := pairSupplyLayout(t)
	jumperRefusal = func(from, to string) error { return fmt.Errorf("refused") }
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true, Wires: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Tries != placeTries {
		t.Errorf("tries %d, want %d", res.Tries, placeTries)
	}
	if res.Refused == 0 || res.WiresDrawn != 0 {
		t.Errorf("refused %d, drawn %d: every wire was refused", res.Refused, res.WiresDrawn)
	}
	found := false
	for _, n := range res.Notes {
		found = found || strings.Contains(n, "still refused after")
	}
	if !found {
		t.Errorf("no note about the refusals after the retries: %v", res.Notes)
	}
}

// The first layout has a refused jumper and the later ones draw all: the result is a fully wired one.
func TestRetryPicksFullyWiredLayout(t *testing.T) {
	hooks(t)
	s, lib := pairSupplyLayout(t)
	tryNow := 0
	layoutTry = func(k int) { tryNow = k }
	jumperRefusal = func(from, to string) error {
		if tryNow == 0 {
			return fmt.Errorf("refused on the first layout")
		}
		return nil
	}
	res, err := s.PlaceOnBreadboard(lib, PerfboardOptions{Board: "BB1", Apply: true, Wires: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Refused != 0 {
		t.Fatalf("refused %d: %v", res.Refused, res.Notes)
	}
	if res.Tries < 2 {
		t.Errorf("tries %d: the first layout was refused and a later one should have been kept", res.Tries)
	}
}
