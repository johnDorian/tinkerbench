package sketch

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

type pt = [2]float64

// facing is the direction a pin leaves its part: the unit vector towards the nearest edge of the
// part's box ({0,0} for parts without a clear side, such as breadboards).
func facing(p lpart, x, y float64) pt {
	if p.base {
		return pt{}
	}
	d := []float64{x - p.box.x0, p.box.x1 - x, y - p.box.y0, p.box.y1 - y}
	dirs := []pt{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	best := 0
	for k := range d {
		if d[k] < d[best] {
			best = k
		}
	}
	return dirs[best]
}

// simplify drops repeated points and joints on a straight line; ok is false when the route
// turns back on itself.
func simplify(p []pt) (out []pt, ok bool) {
	const e = 0.05
	for _, q := range p {
		if len(out) > 0 && math.Abs(out[len(out)-1][0]-q[0]) < e && math.Abs(out[len(out)-1][1]-q[1]) < e {
			continue
		}
		out = append(out, q)
	}
	for k := 1; k+1 < len(out); {
		a, b, c := out[k-1], out[k], out[k+1]
		cross := (b[0]-a[0])*(c[1]-b[1]) - (b[1]-a[1])*(c[0]-b[0])
		dot := (b[0]-a[0])*(c[0]-b[0]) + (b[1]-a[1])*(c[1]-b[1])
		if math.Abs(cross) < 1e-6 {
			if dot < 0 {
				return nil, false
			}
			out = append(out[:k], out[k+1:]...)
			continue
		}
		k++
	}
	return out, len(out) >= 2
}

// routeScore is how good a candidate route is. Violations make a route illegal; the rest order the
// legal ones (see less).
type routeScore struct {
	viol      int
	why       []violation
	crossings int // wires of other nets crossed at a point
	parallel  int // stretches running alongside a wire of another net closer than parallelCloseMM
	unfaced   int // the first or last leg does not leave the pin on the side it faces
	length    float64
	bends     int
}

// violation says what a route ran into, by index into the router's lists; text makes the message.
type violation struct {
	kind string // "pin", "bend", "body", "box" or "wire"
	i    int
}

// foreignPin is a pin a route must not touch: it belongs to another net.
type foreignPin struct {
	r    rect
	in   inst
	conn string
}

// router is what a candidate route is checked against: the foreign pins, the bodies of the parts
// the route must avoid, the two parts it joins (it may cross their bodies nowhere), and the wires of
// the other nets.
type router struct {
	res  Resolver
	pins []foreignPin
	// bendPins are every pin of every non-base part: a bend may not land on any of them (checkVia
	// refuses that, whatever the net)
	bendPins []foreignPin
	ends     []lpart
	other    []lpart
	wires    []seg
	boxes    []rect // the bounding box of each wire, for the parallel test
}

// score checks a candidate route. Violations come first; crossings and parallel runs are counted only
// for a route without any, since a route that is not legal is never chosen (its crossings are then 0).
// With stopAtFirst the check ends at the first violation: the caller only needs to know it is not
// legal, which is all it needs once a legal route is in hand.
func (r *router) score(p []pt, stopAtFirst bool) routeScore {
	var sc routeScore
	sc.bends = len(p) - 2
	for k := 1; k+1 < len(p); k++ {
		for n, fp := range r.bendPins {
			if p[k][0] >= fp.r.x0 && p[k][0] <= fp.r.x1 && p[k][1] >= fp.r.y0 && p[k][1] <= fp.r.y1 {
				sc.viol++
				sc.why = append(sc.why, violation{"bend", n})
				if stopAtFirst {
					return sc
				}
			}
		}
	}
	for k := 0; k+1 < len(p); k++ {
		g := seg{x1: p[k][0], y1: p[k][1], x2: p[k+1][0], y2: p[k+1][1]}
		sc.length += g.length()
		for n, fp := range r.pins {
			if fp.r.hitBySegment(g.x1, g.y1, g.x2, g.y2) {
				sc.viol++
				sc.why = append(sc.why, violation{"pin", n})
				if stopAtFirst {
					return sc
				}
			}
		}
		for n, part := range r.ends {
			if crossesBody(part, g) {
				sc.viol++
				sc.why = append(sc.why, violation{"body", n})
				if stopAtFirst {
					return sc
				}
			}
		}
		for n, part := range r.other {
			if part.box.hitBySegment(g.x1, g.y1, g.x2, g.y2) {
				sc.viol++
				sc.why = append(sc.why, violation{"box", n})
				if stopAtFirst {
					return sc
				}
			}
		}
		for n, w := range r.wires {
			if overlapCollinear(g, w) {
				sc.viol++
				sc.why = append(sc.why, violation{"wire", n})
				if stopAtFirst {
					return sc
				}
			}
		}
	}
	if sc.viol > 0 {
		return sc
	}
	for k := 0; k+1 < len(p); k++ {
		g := seg{x1: p[k][0], y1: p[k][1], x2: p[k+1][0], y2: p[k+1][1]}
		near := rect{math.Min(g.x1, g.x2), math.Min(g.y1, g.y2), math.Max(g.x1, g.x2), math.Max(g.y1, g.y2)}.grow(mmToPx(parallelCloseMM))
		for n, w := range r.wires {
			if _, _, ok := intersect(g, w); ok {
				sc.crossings++
			} else if near.overlaps(r.boxes[n]) {
				if _, gap, ok := runsAlong(g, w); ok && gap < mmToPx(parallelCloseMM) {
					sc.parallel++
				}
			}
		}
	}
	return sc
}

// text is the message for a violation, in the words the tools report.
func (r *router) text(v violation) string {
	switch v.kind {
	case "pin":
		fp := r.pins[v.i]
		return "runs over " + pinName(r.res, fp.in, fp.conn)
	case "bend":
		fp := r.bendPins[v.i]
		return "a bend lands on " + pinName(r.res, fp.in, fp.conn)
	case "body":
		return "cuts through " + r.ends[v.i].in.title
	case "box":
		return "crosses " + r.other[v.i].in.title
	}
	return "runs on top of " + r.wires[v.i].title
}

// overlapCollinear: two axis-aligned segments on the same line that share more than 0.5 mm.
func overlapCollinear(a, b seg) bool {
	const e = 0.2
	min, max := math.Min, math.Max
	if math.Abs(a.x1-a.x2) < e && math.Abs(b.x1-b.x2) < e && math.Abs(a.x1-b.x1) < e {
		return min(max(a.y1, a.y2), max(b.y1, b.y2))-max(min(a.y1, a.y2), min(b.y1, b.y2)) > mmToPx(0.5)
	}
	if math.Abs(a.y1-a.y2) < e && math.Abs(b.y1-b.y2) < e && math.Abs(a.y1-b.y1) < e {
		return min(max(a.x1, a.x2), max(b.x1, b.x2))-max(min(a.x1, a.x2), min(b.x1, b.x2)) > mmToPx(0.5)
	}
	return false
}

// routeLanes are the coordinates a route may bend at (px, on the 1.27 mm grid).
type routeLanes struct {
	xs, ys []float64 // every lane: the one-bend and two-bend shapes use these
	// the lanes near the two pins (and the outside of all parts): the three- and four-bend shapes
	// use these, so their count stays small in a big sketch
	xsNear, ysNear []float64
	nearX, nearY   []float64 // the few lanes for the four-bend shapes
}

// planRoute picks the waypoints (mm) of an orthogonal route between two pins: horizontal and
// vertical segments that leave each pin on the side it faces when it can. Candidates are tried in
// tiers, from a single bend up to four, and every legal one is compared: fewest crossings, then
// fewest runs alongside a wire of another net, then legs that leave a pin on the wrong side, then
// shortest, then fewest bends. When no candidate is legal the error gives the best try and why it
// fails, so its waypoints can be edited by hand.
func (s *Sketch) planRoute(res Resolver, view string, ia inst, pa pinPoint, ib inst, pb pinPoint) ([]XY, error) {
	m := s.model(res, view)
	ka, kb := ia.title+"."+pa.connector, ib.title+"."+pb.connector
	nets := map[string]bool{m.net(ka): true, m.net(kb): true}
	var da, db pt
	for _, p := range m.parts {
		if p.in.index == ia.index {
			da = facing(p, pa.x, pa.y)
		}
		if p.in.index == ib.index {
			db = facing(p, pb.x, pb.y)
		}
	}
	margin := mmToPx(2.54)
	A, B := pt{pa.x, pa.y}, pt{pb.x, pb.y}

	rt := &router{res: res}
	for _, p := range m.parts {
		if p.in.index == ia.index || p.in.index == ib.index {
			rt.ends = append(rt.ends, p)
		} else if !p.base {
			rt.other = append(rt.other, p)
		}
		if p.base {
			continue
		}
		for _, c := range sortedKeys(p.pins) {
			key := p.in.title + "." + c
			rt.bendPins = append(rt.bendPins, foreignPin{r: p.pins[c], in: p.in, conn: c})
			if key == ka || key == kb || nets[m.net(key)] {
				continue
			}
			rt.pins = append(rt.pins, foreignPin{r: p.pins[c], in: p.in, conn: c})
		}
	}
	for _, w := range m.wires {
		if !nets[w.net] {
			rt.wires = append(rt.wires, w)
			rt.boxes = append(rt.boxes, rect{math.Min(w.x1, w.x2), math.Min(w.y1, w.y2), math.Max(w.x1, w.x2), math.Max(w.y1, w.y2)})
		}
	}
	lanes := routeLanesOf(m, A, B, rt.wires, margin)

	type scored struct {
		p  []pt
		sc routeScore
	}
	var legal, worst *scored
	// consider scores one candidate; head and tail are the stubs outside the pins (A and B
	// themselves when the route leaves from a stub)
	consider := func(path, head, tail []pt) {
		full := append(append(append([]pt{}, head...), path...), reverse(tail)...)
		p, ok := simplify(full)
		if !ok || !orthogonal(p) {
			return
		}
		sc := rt.score(p, legal != nil)
		if sc.viol > 0 && legal != nil {
			return // not legal, and a legal route is in hand: its details are not needed
		}
		if da != (pt{}) && !leaves(p[0], p[1], da) {
			sc.unfaced++
		}
		if db != (pt{}) && !leaves(p[len(p)-1], p[len(p)-2], db) {
			sc.unfaced++
		}
		if sc.viol > 0 {
			if worst == nil || sc.viol < worst.sc.viol || (sc.viol == worst.sc.viol && less(sc, worst.sc)) {
				worst = &scored{p, sc}
			}
			return
		}
		if legal == nil || less(sc, legal.sc) {
			legal = &scored{p, sc}
		}
	}
	// shapes emits the candidates between P and Q by tier: direct, one bend (L) and two bends (Z)
	// are tier 1; tier 2 has three bends (through two lanes); tier 3 four bends (out, across and back,
	// with the bends near the pins).
	shapes := func(P, Q pt, head, tail []pt, tier int) {
		c := func(pts ...pt) { consider(pts, head, tail) }
		if tier == 1 {
			c(P, Q)
			c(P, pt{Q[0], P[1]}, Q)
			c(P, pt{P[0], Q[1]}, Q)
			for _, x := range lanes.xs {
				c(P, pt{x, P[1]}, pt{x, Q[1]}, Q)
			}
			for _, y := range lanes.ys {
				c(P, pt{P[0], y}, pt{Q[0], y}, Q)
			}
		}
		if tier == 2 {
			for _, x := range lanes.xsNear {
				for _, y := range lanes.ysNear {
					c(P, pt{x, P[1]}, pt{x, y}, pt{Q[0], y}, Q)
					c(P, pt{P[0], y}, pt{x, y}, pt{x, Q[1]}, Q)
				}
			}
		}
		if tier == 3 {
			for _, x1 := range lanes.nearX {
				for _, x2 := range lanes.nearX {
					for _, y := range lanes.ysNear {
						c(P, pt{x1, P[1]}, pt{x1, y}, pt{x2, y}, pt{x2, Q[1]}, Q)
					}
				}
			}
			for _, y1 := range lanes.nearY {
				for _, y2 := range lanes.nearY {
					for _, x := range lanes.xsNear {
						c(P, pt{P[0], y1}, pt{x, y1}, pt{x, y2}, pt{Q[0], y2}, Q)
					}
				}
			}
		}
	}
	// the stubbed pass leaves each pin straight out on its facing side; the plain pass starts
	// at the pins. Both are candidates; a plain leg on the wrong side costs a point.
	type stub struct {
		P, Q       pt
		head, tail []pt
	}
	stubs := []stub{{P: A, Q: B}}
	if da != (pt{}) || db != (pt{}) {
		st := stub{P: A, Q: B}
		if da != (pt{}) {
			st.P = pt{A[0] + da[0]*margin, A[1] + da[1]*margin}
			st.head = []pt{A}
		}
		if db != (pt{}) {
			st.Q = pt{B[0] + db[0]*margin, B[1] + db[1]*margin}
			st.tail = []pt{B}
		}
		stubs = append([]stub{st}, stubs...)
	}
	// deeper tiers only when the routes so far are not clean and short: nothing orthogonal is
	// shorter than the distance between the pins, so a clean route of nearly that length stands
	manhattan := math.Abs(A[0]-B[0]) + math.Abs(A[1]-B[1])
	done := func() bool {
		return legal != nil && legal.sc.crossings == 0 && legal.sc.parallel == 0 && legal.sc.unfaced == 0 &&
			legal.sc.length <= manhattan+4*margin
	}
	for tier := 1; tier <= 3 && !done(); tier++ {
		if tier == 3 && legal != nil {
			break // a legal route is in hand: four bends are only tried when there is none
		}
		for _, st := range stubs {
			shapes(st.P, st.Q, st.head, st.tail, tier)
		}
	}

	if legal == nil {
		reason := "no candidate route"
		if worst != nil {
			var w []string
			seen := map[string]bool{}
			for _, v := range worst.sc.why {
				if r := rt.text(v); !seen[r] {
					seen[r] = true
					w = append(w, r)
				}
			}
			reason = fmt.Sprintf("the best try (%s) %s", describeVia(worst.p), strings.Join(w, ", "))
		}
		return nil, fmt.Errorf("no legal orthogonal route from %s.%s to %s.%s: %s; move a part, or give via waypoints by hand (start from the best try and move the corner that causes it)",
			ia.title, pa.connector, ib.title, pb.connector, reason)
	}
	var via []XY
	for _, p := range legal.p[1 : len(legal.p)-1] {
		via = append(via, XY{X: round2(pxToMM(p[0])), Y: round2(pxToMM(p[1]))})
	}
	return via, nil
}

// routeLanes collects the bend coordinates: the midpoint and the pins of both ends (±2.54 mm), the
// boxes of every other part (±2.54 mm), the outside of all parts (±2.54 and ±5.08 mm), and the
// coordinates of wires of other nets (±1.27 and ±2.54 mm), so that a second wire leaving the same
// side of a part takes a lane of its own. Coordinates are snapped to the 1.27 mm grid and each
// lane appears once.
func routeLanesOf(m *lmodel, A, B pt, wires []seg, margin float64) routeLanes {
	grid := mmToPx(1.27)
	snap := func(v float64) float64 { return math.Round(v/grid) * grid }
	type laneSet struct {
		seen map[int64]bool
		vals []float64
	}
	xsSet, ysSet := &laneSet{seen: map[int64]bool{}}, &laneSet{seen: map[int64]bool{}}
	add := func(l *laneSet, v float64) {
		k := int64(math.Round(v / grid))
		if !l.seen[k] {
			l.seen[k] = true
			l.vals = append(l.vals, float64(k)*grid)
		}
	}
	addX := func(v ...float64) {
		for _, x := range v {
			add(xsSet, snap(x))
		}
	}
	addY := func(v ...float64) {
		for _, y := range v {
			add(ysSet, snap(y))
		}
	}
	addX((A[0]+B[0])/2, A[0]-margin, A[0]+margin, B[0]-margin, B[0]+margin)
	addY((A[1]+B[1])/2, A[1]-margin, A[1]+margin, B[1]-margin, B[1]+margin)
	// the outside of every part (the ends included): a route can go around all of them
	first := true
	var out rect
	for _, p := range m.parts {
		if p.base {
			continue
		}
		addX(p.box.x0-margin, p.box.x1+margin)
		addY(p.box.y0-margin, p.box.y1+margin)
		if first {
			out, first = p.box, false
			continue
		}
		out = rect{math.Min(out.x0, p.box.x0), math.Min(out.y0, p.box.y0), math.Max(out.x1, p.box.x1), math.Max(out.y1, p.box.y1)}
	}
	if !first {
		addX(out.x0-margin, out.x1+margin, out.x0-2*margin, out.x1+2*margin)
		addY(out.y0-margin, out.y1+margin, out.y0-2*margin, out.y1+2*margin)
	}
	// lanes beside the wires of other nets, for the wires that lie between the two pins
	lo := math.Min(A[0], B[0]) - 2*margin
	hi := math.Max(A[0], B[0]) + 2*margin
	loY := math.Min(A[1], B[1]) - 2*margin
	hiY := math.Max(A[1], B[1]) + 2*margin
	for _, w := range wires {
		if math.Abs(w.x1-w.x2) < 0.2 && w.x1 >= lo && w.x1 <= hi {
			for _, d := range []float64{-1.27, 1.27, -2.54, 2.54} {
				addX(w.x1 + mmToPx(d))
			}
		}
		if math.Abs(w.y1-w.y2) < 0.2 && w.y1 >= loY && w.y1 <= hiY {
			for _, d := range []float64{-1.27, 1.27, -2.54, 2.54} {
				addY(w.y1 + mmToPx(d))
			}
		}
	}
	l := routeLanes{xs: xsSet.vals, ys: ysSet.vals}
	// the lanes near the pins: the box of the two pins grown by four margins, and the outside
	inX := func(v float64) bool { return v >= lo-2*margin && v <= hi+2*margin }
	inY := func(v float64) bool { return v >= loY-2*margin && v <= hiY+2*margin }
	for _, v := range l.xs {
		if inX(v) || (!first && (v == snap(out.x0-margin) || v == snap(out.x1+margin) || v == snap(out.x0-2*margin) || v == snap(out.x1+2*margin))) {
			l.xsNear = append(l.xsNear, v)
		}
	}
	for _, v := range l.ys {
		if inY(v) || (!first && (v == snap(out.y0-margin) || v == snap(out.y1+margin) || v == snap(out.y0-2*margin) || v == snap(out.y1+2*margin))) {
			l.ysNear = append(l.ysNear, v)
		}
	}
	// the few lanes for the four-bend shapes
	nx, ny := &laneSet{seen: map[int64]bool{}}, &laneSet{seen: map[int64]bool{}}
	for _, v := range []float64{A[0] - margin, A[0] + margin, B[0] - margin, B[0] + margin} {
		add(nx, snap(v))
	}
	if !first {
		add(nx, snap(out.x0-margin))
		add(nx, snap(out.x1+margin))
	}
	for _, v := range []float64{A[1] - margin, A[1] + margin, B[1] - margin, B[1] + margin} {
		add(ny, snap(v))
	}
	if !first {
		add(ny, snap(out.y0-margin))
		add(ny, snap(out.y1+margin))
	}
	l.nearX, l.nearY = nx.vals, ny.vals
	return l
}

// describeVia is the bends of a route in mm, for messages.
func describeVia(p []pt) string {
	if len(p) <= 2 {
		return "straight, no bends"
	}
	var parts []string
	for _, q := range p[1 : len(p)-1] {
		parts = append(parts, fmt.Sprintf("(%.2f, %.2f) mm", pxToMM(q[0]), pxToMM(q[1])))
	}
	return "via " + strings.Join(parts, ", ")
}

// less orders legal routes: fewest crossings, then fewest runs alongside another net's wire, then
// fewest legs off their pin's facing side, then shortest (0.5 mm is the same), then fewest bends.
func less(a, b routeScore) bool {
	if a.crossings != b.crossings {
		return a.crossings < b.crossings
	}
	if a.parallel != b.parallel {
		return a.parallel < b.parallel
	}
	if a.unfaced != b.unfaced {
		return a.unfaced < b.unfaced
	}
	if math.Abs(a.length-b.length) > mmToPx(0.5) {
		return a.length < b.length
	}
	return a.bends < b.bends
}

func reverse(p []pt) []pt {
	out := make([]pt, len(p))
	for i, q := range p {
		out[len(p)-1-i] = q
	}
	return out
}

func orthogonal(p []pt) bool {
	for k := 0; k+1 < len(p); k++ {
		if math.Abs(p[k][0]-p[k+1][0]) > 0.05 && math.Abs(p[k][1]-p[k+1][1]) > 0.05 {
			return false
		}
	}
	return true
}

// leaves: the segment from a towards b goes in direction d.
func leaves(a, b, d pt) bool {
	return (b[0]-a[0])*d[0]+(b[1]-a[1])*d[1] > 0
}

// checkVia refuses waypoints that sit on a pin: the joint would short it.
func (s *Sketch) checkVia(res Resolver, view string, via []XY) error {
	if len(via) == 0 {
		return nil
	}
	m := s.model(res, view)
	for _, v := range via {
		x, y := mmToPx(v.X), mmToPx(v.Y)
		for _, p := range m.parts {
			if p.base {
				continue
			}
			for c, r := range p.pins {
				if x >= r.x0 && x <= r.x1 && y >= r.y0 && y <= r.y1 {
					return fmt.Errorf("waypoint (%.1f, %.1f) mm lies on %s (pin-contact): move it", v.X, v.Y, pinName(res, p.in, c))
				}
			}
		}
	}
	return nil
}

// ---- chains: re-route and tidy ----

type chainEnd struct {
	part, connector, layer string
}

// chainOfWire returns the wires of the chain w belongs to.
func (s *Sketch) chainOfWire(w inst) []inst {
	seen := map[int]bool{w.index: true}
	out := []inst{w}
	for k := 0; k < len(out); k++ {
		for _, n := range s.wireNeighbors(out[k]) {
			if !seen[n.index] {
				seen[n.index] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// chainEnds finds the two parts' connectors a chain is plugged into, its colour and pcb side.
func (s *Sketch) chainEnds(w inst) (ends []chainEnd, view, color, side string, err error) {
	byIdx := s.byIndex()
	view = wireView(w.wireFlags())
	for _, c := range s.chainOfWire(w) {
		vn := c.viewNode(view)
		if vn == nil {
			continue
		}
		if x := vn.Child("wireExtras"); x != nil && color == "" {
			color = x.Attr("color")
		}
		if vn.Attr("layer") == "copper1trace" {
			side = "top"
		}
		for _, cn := range vn.Child("connectors").kids() {
			for _, cc := range cn.Child("connects").kids() {
				idx, _ := strconv.Atoi(cc.Attr("modelIndex"))
				if t, ok := byIdx[idx]; ok && !t.isWire {
					ends = append(ends, chainEnd{t.title, cc.Attr("connectorId"), cc.Attr("layer")})
				}
			}
		}
	}
	if len(ends) != 2 {
		return nil, view, "", "", fmt.Errorf("%s is not plugged into a part at both ends (%d ends): it cannot be re-routed", w.title, len(ends))
	}
	return ends, view, color, side, nil
}

// RerouteWire replaces a wire or chain by a new route between the same two connectors, keeping its
// colour. style is "orthogonal" (default when no via is given) or "straight"; via are explicit
// waypoints in mm. Returns the titles of the new wires.
func (s *Sketch) RerouteWire(res Resolver, ref, style string, via []XY) ([]string, error) {
	w, err := s.find(ref)
	if err != nil {
		return nil, err
	}
	if !w.isWire {
		return nil, fmt.Errorf("%s is a part, not a wire", ref)
	}
	if style == "" && len(via) == 0 {
		style = "orthogonal"
	}
	ends, view, color, side, err := s.chainEnds(w)
	if err != nil {
		return nil, err
	}
	backup := s.String()
	if _, err := s.RemoveOpt(w.title, false); err != nil {
		return nil, err
	}
	o := ConnectOptions{Via: via, Style: style, Side: side}
	if view == parts.Breadboard {
		o.Color = color
	}
	titles, err := s.Connect(res, view, Endpoint{ends[0].part, ends[0].connector}, Endpoint{ends[1].part, ends[1].connector}, o)
	if err != nil {
		if old, perr := Parse(backup); perr == nil {
			s.root = old.root
		}
		return nil, err
	}
	return titles, nil
}

// LayoutSummary is the numbers of a LayoutReport without the part list.
type LayoutSummary struct {
	Wires         int     `json:"wires"`
	Bends         int     `json:"bends"`
	Crossings     int     `json:"crossings"`
	Errors        int     `json:"errors"`
	Warnings      int     `json:"warnings"`
	WireLengthMM  float64 `json:"wire_length_mm"`
	OrthogonalPct float64 `json:"orthogonal_pct"`
	PartsWidthMM  float64 `json:"parts_width_mm"`
	PartsHeightMM float64 `json:"parts_height_mm"`
	Tidiness      float64 `json:"tidiness"`
}

func (r LayoutReport) Summary() LayoutSummary {
	return LayoutSummary{r.Wires, r.Bends, r.Crossings, r.Count(LevelError), r.Count(LevelWarn), r.WireLength, r.OrthogonalPct, r.BBoxW, r.BBoxH, r.Tidiness}
}

// TidyResult is what TidyView did (or would do).
type TidyResult struct {
	View     string        `json:"view"`
	Before   LayoutSummary `json:"before"`
	After    LayoutSummary `json:"after"`
	Rerouted []string      `json:"rerouted"`
	Failed   []string      `json:"failed,omitempty"` // wires left as they were, with the reason
	Issues   []string      `json:"issues,omitempty"` // findings after tidying
}

// TidyView re-routes every wire of a view orthogonally, shortest first. Part positions never change.
func (s *Sketch) TidyView(res Resolver, view string) (TidyResult, error) {
	if !validView(view) {
		return TidyResult{}, fmt.Errorf("unknown view %q (breadboard, schematic, pcb)", view)
	}
	before := s.CheckLayout(res, view)
	out := TidyResult{View: view, Before: before.Summary(), Rerouted: []string{}}
	m := s.model(res, view)
	type item struct {
		ref string
		len float64
	}
	var items []item
	for _, c := range m.chains {
		l := 0.0
		for _, i := range c.segs {
			l += m.wires[i].length()
		}
		items = append(items, item{c.id, l})
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].len < items[b].len })
	for _, it := range items {
		titles, err := s.RerouteWire(res, it.ref, "orthogonal", nil)
		if err != nil {
			out.Failed = append(out.Failed, it.ref+": "+err.Error())
			continue
		}
		out.Rerouted = append(out.Rerouted, strings.Join(titles, "+"))
	}
	after := s.CheckLayout(res, view)
	out.After = after.Summary()
	out.Issues = after.Brief()
	return out, nil
}
