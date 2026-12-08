package sketch

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// placedGeom is a part on the board after the layout, in scene px: its artwork box, the attach point
// of each pin, and the same pins in hole coordinates.
type placedGeom struct {
	title string
	box   rect
	pins  []pt
	holes []pt
}

// boardGeom is the board's top-left in scene px and every part in the breadboard view (not boards,
// not wires).
func boardGeom(t *testing.T, s *Sketch, lib perfLib, board string) (origin pt, cols, rows int, out []placedGeom) {
	t.Helper()
	bi, c, r, err := s.chooseBoard(board)
	if err != nil {
		t.Fatal(err)
	}
	e := s.editor(lib)
	_, _, bm, _ := e.placed(bi, parts.Breadboard)
	origin = pt{bm[4], bm[5]}
	for _, i := range s.all() {
		if i.isWire || i.index == bi.index || isBase(i.module, i.title) {
			continue
		}
		p, ok := s.perfPartOf(e, i)
		if !ok {
			continue
		}
		g := placedGeom{title: p.title, box: aabb(p.curM, 0, 0, p.w, p.h), pins: p.curPts}
		for _, q := range p.curPts {
			g.holes = append(g.holes, pt{(q[0]-origin[0])/holePx - 1, (q[1]-origin[1])/holePx - 1})
		}
		out = append(out, g)
	}
	return origin, c, r, out
}

// legConflicts walks along every leg of a placed part (from each pin to its box) and reports the
// holes under the leg that another part covers: its box, or its pin.
func legConflicts(t *testing.T, s *Sketch, lib perfLib, board string) []string {
	t.Helper()
	origin, _, _, gs := boardGeom(t, s, lib, board)
	seen := map[string]bool{}
	var msgs []string
	for _, g := range gs {
		for _, q := range g.pins {
			end := pt{math.Min(math.Max(q[0], g.box.x0), g.box.x1), math.Min(math.Max(q[1], g.box.y0), g.box.y1)}
			n := int(math.Ceil(math.Hypot(end[0]-q[0], end[1]-q[1]) * 10 / holePx))
			for st := 0; st <= n && n > 0; st++ {
				f := float64(st) / float64(n)
				x := (q[0]+(end[0]-q[0])*f-origin[0])/holePx - 1
				y := (q[1]+(end[1]-q[1])*f-origin[1])/holePx - 1
				hole := cell{int(math.Floor(x + 0.5)), int(math.Floor(y + 0.5))}
				for _, o := range gs {
					if o.title == g.title {
						continue
					}
					ob := rect{(o.box.x0-origin[0])/holePx - 1, (o.box.y0-origin[1])/holePx - 1,
						(o.box.x1-origin[0])/holePx - 1, (o.box.y1-origin[1])/holePx - 1}
					var msg string
					switch {
					case float64(hole.x)+0.5 > ob.x0 && float64(hole.x)-0.5 < ob.x1 &&
						float64(hole.y)+0.5 > ob.y0 && float64(hole.y)-0.5 < ob.y1:
						msg = fmt.Sprintf("the leg of %s runs under the body of %s at hole %d.%d", g.title, o.title, hole.x, hole.y)
					}
					for _, ph := range o.holes {
						if int(math.Round(ph[0])) == hole.x && int(math.Round(ph[1])) == hole.y {
							msg = fmt.Sprintf("the leg of %s runs over a pin of %s at hole %d.%d", g.title, o.title, hole.x, hole.y)
						}
					}
					if msg != "" && !seen[msg] {
						seen[msg] = true
						msgs = append(msgs, msg)
					}
				}
			}
		}
	}
	sort.Strings(msgs)
	return msgs
}

// Problem: a part with bendable legs (pins drawn off its body) covered only its body and pin holes, so
// another part could sit under its legs. The plan now takes the legs too.
func TestTurnPlansTakeTheLegs(t *testing.T) {
	s, lib := newBoard(t, 10, 10)
	mustAdd(t, s, lib, "legged", "C1", 0, 0, nil)
	i, err := s.find("C1")
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.perfPartOf(s.editor(lib), i)
	if !ok {
		t.Fatal("C1 has no breadboard view")
	}
	plans, why := turnPlans(p)
	if len(plans) != 4 {
		t.Fatalf("%d turns, want 4 (%s)", len(plans), why)
	}
	plan := plans[0]
	if plan.deg != 0 {
		t.Fatalf("first plan turns %v", plan.deg)
	}
	// pins at hole offsets (0,0) and (1,0), the box from row 2 down, legs over row 1
	has := map[cell]bool{}
	for _, c := range plan.body {
		has[c] = true
	}
	for _, c := range []cell{{0, 0}, {1, 0}, {0, 1}, {1, 1}, {0, 2}, {1, 2}} {
		if !has[c] {
			t.Errorf("plan at 0 degrees does not cover hole %v (body %v)", c, plan.body)
		}
	}
	if plan.legs != 2 {
		t.Errorf("legs = %d holes, want 2 (one under each leg)", plan.legs)
	}
}

// Problem: the same, end to end. Parts placed around a part with legs never sit under those legs.
func TestLegsAreNotCrossedByOtherParts(t *testing.T) {
	for seed := int64(1); seed <= 3; seed++ {
		s, lib := newBoard(t, 12, 12)
		mustAdd(t, s, lib, "legged", "C1", 100, 100, nil)
		mustAdd(t, s, lib, "pair", "R1", 0, 200, nil)
		mustAdd(t, s, lib, "pair", "R2", 300, 0, nil)
		mustAdd(t, s, lib, "dip", "U1", 150, 150, nil)
		for _, w := range [][4]string{{"C1", "connector0", "R1", "connector1"}, {"C1", "connector1", "U1", "connector0"},
			{"R2", "connector0", "U1", "connector4"}, {"R1", "connector0", "R2", "connector1"}} {
			if _, err := s.Connect(lib, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Apply: true, Seed: seed})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Placed) != 4 {
			t.Fatalf("seed %d: placed %d of 4: skipped %+v", seed, len(res.Placed), res.Skipped)
		}
		if msgs := legConflicts(t, s, lib, "Perf1"); len(msgs) > 0 {
			t.Errorf("seed %d: %s", seed, strings.Join(msgs, "; "))
		}
	}
}

// Problem: a part whose pins fit but whose artwork hangs off the board was placed. Its box must lie on
// the board too. A pair is 4 holes between its pins and its box runs 1.1 holes past the second pin:
// on a 5 by 5 board the pins fit in a row, the box does not, and no turn fits, so it is skipped.
func TestBoxStaysOnBoard(t *testing.T) {
	s, lib := newBoard(t, 5, 5)
	mustAdd(t, s, lib, "pair", "R1", 0, 0, nil)
	res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Placed) != 0 {
		t.Fatalf("placed R1 with its box off the board: %+v", res.Placed)
	}
	if len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, "no free place") {
		t.Fatalf("skipped = %+v, want R1 with no free place", res.Skipped)
	}
	// and on a board that holds it, every placed box is inside the board
	s, lib = newBoard(t, 9, 9)
	mustAdd(t, s, lib, "legged", "C1", 0, 0, nil)
	mustAdd(t, s, lib, "pair", "R1", 0, 200, nil)
	mustAdd(t, s, lib, "fine", "F1", 300, 300, nil)
	res, err = s.PlaceOnPerfboard(lib, PerfboardOptions{Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	placed := map[string]bool{}
	for _, pl := range res.Placed {
		placed[pl.Part] = true
	}
	if len(placed) != 2 {
		t.Fatalf("placed %v, want C1 and R1 (F1 is skipped: %+v)", placed, res.Skipped)
	}
	origin, cols, rows, gs := boardGeom(t, s, lib, "Perf1")
	edge := overlapEpsPx
	right := origin[0] + float64(cols+1)*holePx
	bottom := origin[1] + float64(rows+1)*holePx
	for _, g := range gs {
		if !placed[g.title] {
			continue
		}
		if g.box.x0 < origin[0]-edge || g.box.y0 < origin[1]-edge || g.box.x1 > right+edge || g.box.y1 > bottom+edge {
			t.Errorf("%s box (%.2f, %.2f)-(%.2f, %.2f) px is off the board (%.2f, %.2f)-(%.2f, %.2f) px",
				g.title, g.box.x0, g.box.y0, g.box.x1, g.box.y1, origin[0], origin[1], right, bottom)
		}
	}
}

// Problem: placement shrank boxes by 0.15 hole, check_layout does not, so boxes that check_layout
// reports as overlapping were placed. The placement rule now is check_layout's: two boxes that
// overlap by more than overlapEpsPx always share a hole.
func TestBoxesThatOverlapShareAHole(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	randBox := func() [4]float64 {
		x, y := rng.Float64()*10-5, rng.Float64()*10-5
		return [4]float64{x, y, x + 0.05 + rng.Float64()*4, y + 0.05 + rng.Float64()*4}
	}
	px := func(b [4]float64) rect { return rect{b[0] * holePx, b[1] * holePx, b[2] * holePx, b[3] * holePx} }
	overlapping := 0
	for n := 0; n < 20000; n++ {
		a, b := randBox(), randBox()
		if !px(a).overlaps(px(b)) {
			continue
		}
		overlapping++
		shared := false
		cb := map[cell]bool{}
		for _, c := range rectCells(b) {
			cb[c] = true
		}
		for _, c := range rectCells(a) {
			if cb[c] {
				shared = true
				break
			}
		}
		if !shared {
			t.Fatalf("boxes %v and %v overlap (check_layout's rule) but share no hole", a, b)
		}
	}
	if overlapping < 1000 {
		t.Fatalf("only %d overlapping pairs in the sample; the test proves little", overlapping)
	}
}

// Problem: after apply check_layout still reported parts-overlap. A dense layout must have none.
func TestDensePlacementHasNoPartsOverlap(t *testing.T) {
	for seed := int64(1); seed <= 4; seed++ {
		s, lib := newBoard(t, 14, 14)
		for k := 1; k <= 6; k++ {
			mustAdd(t, s, lib, "pair", fmt.Sprintf("R%d", k), float64((k*37)%150), float64((k*53)%150), nil)
		}
		mustAdd(t, s, lib, "dip", "U1", 120, 40, nil)
		mustAdd(t, s, lib, "dip", "U2", 30, 120, nil)
		for _, w := range [][4]string{{"R1", "connector1", "U1", "connector0"}, {"R2", "connector0", "U1", "connector5"},
			{"R3", "connector1", "U2", "connector2"}, {"R4", "connector0", "U2", "connector7"}, {"R5", "connector1", "R6", "connector0"}} {
			if _, err := s.Connect(lib, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Apply: true, Seed: seed})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Placed) != 8 {
			t.Fatalf("seed %d: placed %d of 8: %+v", seed, len(res.Placed), res.Skipped)
		}
		for _, is := range s.CheckLayout(lib, parts.Breadboard).Issues {
			if is.Kind == "parts-overlap" || is.Kind == "pin-contact" {
				t.Errorf("seed %d: %s %s: %s", seed, is.Level, is.Kind, is.Text)
			}
		}
	}
}

// A fixed part with legs keeps its legs' holes: a part placed later does not go under them.
func TestLegsOfFixedPartStayFree(t *testing.T) {
	for seed := int64(1); seed <= 3; seed++ {
		s, lib := newBoard(t, 10, 10)
		mustAdd(t, s, lib, "legged", "C1", 40, 40, nil)
		mustAdd(t, s, lib, "pair", "R1", 0, 200, nil)
		mustAdd(t, s, lib, "pair", "R2", 200, 0, nil)
		if _, err := s.Connect(lib, parts.Breadboard, Endpoint{"C1", "connector0"}, Endpoint{"R1", "connector0"}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Connect(lib, parts.Breadboard, Endpoint{"C1", "connector1"}, Endpoint{"R2", "connector1"}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
		res, err := s.PlaceOnPerfboard(lib, PerfboardOptions{Apply: true, Seed: seed, Fixed: []string{"C1"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Placed) != 2 {
			t.Fatalf("seed %d: placed %d of 2: skipped %+v", seed, len(res.Placed), res.Skipped)
		}
		if msgs := legConflicts(t, s, lib, "Perf1"); len(msgs) > 0 {
			t.Errorf("seed %d: %s", seed, strings.Join(msgs, "; "))
		}
	}
}

// The holes under a fixed part's legs are taken: a movable part that would cover one does not fit.
func TestFixedLegsAreBlocked(t *testing.T) {
	s, lib := newBoard(t, 10, 10)
	// C1 on the lattice: its pins in holes (2,3) and (3,3); its box starts two holes below them, so its
	// legs run over row 4
	mustAdd(t, s, lib, "legged", "C1", (3*9-4.5)*25.4/90, (4*9+18)*25.4/90, nil)
	mustAdd(t, s, lib, "pair", "R1", 0, 200, nil)
	bi, cols, rows, err := s.chooseBoard("Perf1")
	if err != nil {
		t.Fatal(err)
	}
	e := s.editor(lib)
	_, _, bm, _ := e.placed(bi, parts.Breadboard)
	b := &perfBoard{cols: cols, rows: rows, origin: pt{bm[4], bm[5]}, owner: make([]int, cols*rows)}
	for k := range b.owner {
		b.owner[k] = -1
	}
	load := func(title string, fixed bool) *perfPart {
		i, err := s.find(title)
		if err != nil {
			t.Fatal(err)
		}
		p, ok := s.perfPartOf(e, i)
		if !ok {
			t.Fatalf("%s has no breadboard view", title)
		}
		p.fixed = fixed
		p.curIdx = make([]pt, len(p.pins))
		p.onGrid = true
		for k, q := range p.curPts {
			p.curIdx[k] = b.index(q)
			if _, ok := b.lattice(q); !ok {
				p.onGrid = false
			}
		}
		if fixed && !p.onGrid {
			t.Fatalf("%s is not on the lattice", title)
		}
		if !fixed {
			p.plans, _ = turnPlans(p)
			p.movable = len(p.plans) > 0
		}
		return p
	}
	c1 := load("C1", true)
	c1.cover = b.coverNow(c1)
	b.markCells(c1.cover, -2)
	if c1.legNow != 2 {
		t.Errorf("C1 legs now = %d holes, want 2", c1.legNow)
	}
	for _, c := range []cell{{2, 4}, {3, 4}, {2, 3}, {3, 3}, {2, 5}} {
		if b.owner[c.y*b.cols+c.x] != -2 {
			t.Errorf("hole %v is not taken by C1 (owner %d)", c, b.owner[c.y*b.cols+c.x])
		}
	}
	r1 := load("R1", false)
	b.parts = []*perfPart{c1, r1}
	b.st = []pstate{{mode: modeHere}, {mode: modeOut}}
	// R1 with its first pin on the leg hole (2,4): its second pin lands on (6,4), its box over the leg
	onLeg := pstate{mode: modePlaced, plan: 0, ax: 2, ay: 4}
	if b.fits(1, onLeg) {
		t.Errorf("R1 fits with its pin on the leg of C1 at hole (2,4)")
	}
	// the same part clear of C1 fits
	clear := pstate{mode: modePlaced, plan: 0, ax: 2, ay: 8}
	if !b.fits(1, clear) {
		t.Errorf("R1 does not fit clear of C1 at hole (2,8)")
	}
}
