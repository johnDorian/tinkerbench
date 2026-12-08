package sketch

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// holePx is the hole pitch in scene px: 2.54 mm is 9 px.
var holePx = mmToPx(parts.PerfboardPitchMM)

const (
	holeTolPx   = 1.07             // about 0.3 mm: how far a pin may sit off the hole lattice and still count as on it
	legWeight   = 0.5              // per hole a bendable leg (or any pin drawn outside its part's box) runs over: short legs first
	railReward  = 8.0              // per pin of a power net already on its rail (on top of the distance every other strip pays)
	placeTries  = 8                // breadboard with wires: layouts tried (one per seed) until every jumper draws
	placeBudget = 20 * time.Second // and no new try starts after this
	bodyUnderWt = 1.0              // per cell a jumper would run under another part\'s body (the router refuses those); the retries raise it
	annealSteps = 20000            // moves of the annealing search; fixed, so the same sketch and seed give the same layout
	annealT0    = 3.0              // start temperature, in holes of cost
	annealT1    = 0.02             // end temperature
	crossWeight = 2.0              // one crossing of two nets costs as much as two holes of wire
	spanWeight  = 0.1              // per hole of the used area's width plus height: compact boards
	centreWt    = 0.001            // tie-break of the greedy start: nearer the middle of the board
	greedyStart = 6                // holes around the middle of a part's partners where the greedy start looks first
)

var quarterTurns = []float64{0, 90, 180, 270}

// cell is a lattice cell: column x and row y in units of the hole pitch, from the board's top-left hole.
type cell struct{ x, y int }

// rotPlan is one turn of a part that puts all its pins on holes.
type rotPlan struct {
	deg      float64
	m        aff
	set      bool
	rel      []pt       // per pin: attach point relative to the drawn top-left, scene px
	off      []cell     // per pin: cell offset from pin 0's hole
	box      [4]float64 // the artwork box in the same units as off: x0, y0, x1, y1
	body     []cell     // offsets from pin 0 of every cell the part covers on a perfboard: its box, its legs and its pins
	bodyOnly []cell     // the same without the pins: what the body covers on a breadboard, where pins may sit under bodies
	legs     int        // cells of the legs alone (not the box, not the pins)
}

// pinSite is one pin of a part that can sit in a hole: a connector with a breadboard view.
type pinSite struct {
	connector string
	name      string  // what the result calls the pin: the connector's name, unique within the part
	layer     string  // the layer the pin plugs in on
	role      string  // RoleGround, a supply name, or "" (see ConnectorRole)
	lx, ly    float64 // attach point in the artwork's own px
}

// perfPart is a part as the placement sees it.
type perfPart struct {
	idx     int // index into perfBoard.parts
	in      inst
	title   string
	w, h    float64
	pins    []pinSite
	scope   bool // asked for: in the parts to place, or fixed
	fixed   bool // the user said keep it where it is
	movable bool // the search may move it
	plans   []rotPlan
	why     string // why it does not move, when it does not
	// where it is now
	curM     aff
	curTL    pt      // drawn top-left, scene px
	curDeg   float64 // clockwise turn, degrees
	curPts   []pt    // per pin: attach point, scene px
	curIdx   []pt    // per pin: attach point in lattice cell units (fractional off the lattice)
	curHole  []int   // per pin: the hole it sits in now, -1 if none
	onGrid   bool    // every pin sits in a hole
	coverAll []cell  // the cells it covers now, pins included (perfboard)
	coverOn  []cell  // the same without the pins (breadboard)
	legNow   int     // cells of its legs now (not its box, not its pins)
}

// Layout states of a part.
const (
	modeOut    = iota // not in this layout (the greedy start has not decided it yet)
	modeHere          // stays where it is now
	modePlaced        // at the turn and hole the search gave it
)

// pstate is where a movable part is in the layout being searched.
type pstate struct {
	mode   int
	plan   int // index into the part's plans
	ax, ay int // the cell of its pin 0
}

// netPin is one pin of a net: a part (index into perfBoard.parts) and its pin (index into its pins).
type netPin struct{ part, pin int }

// pedge is an edge of a net's spanning tree, for the crossing estimate.
type pedge struct {
	a, b pt
	net  int
}

// jump is an edge of a net's spanning tree between two groups of holes: a jumper wire, when both ends
// are holes.
type jump struct {
	net      int
	from, to int // hole indices, -1 when an end is not a hole
	pa, pb   pt
	length   float64 // holes
}

// perfBoard is one search: the board, its parts, the nets among them and which holes are taken.
type perfBoard struct {
	m         *boardModel
	shared    bool // a perfboard: a body covers its holes too, so no pin may sit under another part's body
	parts     []*perfPart
	nets      [][]netPin
	pinNet    [][]int      // per part, per pin: the index of its net; a negative number for a pin in no net
	powerNet  []bool       // per net: a supply or ground pin is in it
	netPol    []int        // per net: polSupply or polGround for a power net (ground if it has a ground pin), else 0
	pinOwner  []int        // per hole: -1 free, -2 held by a part that stays, else the part whose pin it holds
	holeNet   []int        // per hole: the net of the pin in it
	bodyOwner map[cell]int // per cell: the part whose body covers it (-2: one that stays); absent when free
	st        []pstate
	edges     []pedge
	jumps     []jump
	bodyWt    float64 // the weight of a jumper's cells under other bodies (bodyUnderWt unless a retry raises it)
}

// change is a new state for one part.
type change struct {
	part int
	to   pstate
}

// retryBodyWeights are the weights of a jumper's cells under other bodies, one per layout the breadboard
// retry tries: the first layout as usual, then higher, so that a layout whose jumpers the router refused
// is searched again with them kept off the bodies.
var retryBodyWeights = []float64{bodyUnderWt, 5, 10, 20}

// PerfboardOptions say what place_on_perfboard and place_on_breadboard work on.
type PerfboardOptions struct {
	Board  string   // title of the board; default the only one of the kind in the sketch
	Parts  []string // titles to place; default every part in the breadboard view that is not a board
	Fixed  []string // titles to keep where they are: they keep their holes and their pins count in the cost
	Seed   int64    // seed of the search (default 1): the same sketch and seed give the same layout
	Apply  bool     // save the layout (move, turn and plug in the parts); otherwise it is only reported
	Wires  bool     // breadboard only: draw the jumper wires too (applied layouts only)
	bodyWt float64  // the weight of jumper cells under bodies in this layout (a retry's); 0 for the default
}

// PerfboardNumbers are the cost terms of a layout: the wire length (minimum spanning trees of the
// nets, jumpers included), the crossings between different nets (estimated) and the size of the used
// area in holes.
type PerfboardNumbers struct {
	MSTMM      float64 `json:"wire_length_mm"`
	Crossings  int     `json:"crossings"`
	WidthHoles int     `json:"used_width_holes"`
	HeightHole int     `json:"used_height_holes"`
	Cost       float64 `json:"cost"`
}

// PerfboardPlacement is where one part went.
type PerfboardPlacement struct {
	Part     string            `json:"part"`
	XMM      float64           `json:"x_mm"` // top-left of the part as drawn, after the turn (what move_part takes)
	YMM      float64           `json:"y_mm"`
	Rotation float64           `json:"rotation_deg"`
	Holes    map[string]string `json:"holes"` // pin name -> hole name (perfboard "column.row", breadboard the connector id)
	Moved    bool              `json:"moved"`
}

// PerfboardSkip is a part the layout leaves where it is, with the reason.
type PerfboardSkip struct {
	Part   string `json:"part"`
	Reason string `json:"reason"`
}

// Jumper is a wire the layout needs between two holes of a breadboard: the net it carries and the
// holes at each end.
type Jumper struct {
	Net   string `json:"net"`
	From  string `json:"from"`
	To    string `json:"to"`
	Holes int    `json:"length_holes"`
}

// PerfboardResult is what the placement found, and saved it when Applied is true.
type PerfboardResult struct {
	Board      string               `json:"board"`
	Size       string               `json:"size,omitempty"` // columns.rows of a perfboard
	Applied    bool                 `json:"applied"`
	Before     PerfboardNumbers     `json:"before"`
	After      PerfboardNumbers     `json:"after"`
	Placed     []PerfboardPlacement `json:"placed"`
	Skipped    []PerfboardSkip      `json:"skipped"`
	Fixed      []string             `json:"fixed,omitempty"`
	Plugged    int                  `json:"pins_plugged"`
	Jumpers    []Jumper             `json:"jumpers,omitempty"`       // breadboard: wires the layout still needs
	WiresDrawn int                  `json:"wires_drawn,omitempty"`   // with wires: true and apply
	Refused    int                  `json:"wires_refused,omitempty"` // jumpers the router refused (each is in notes)
	Tries      int                  `json:"tries,omitempty"`         // layouts tried for the wires (breadboard, wires and apply)
	Notes      []string             `json:"notes,omitempty"`
}

// perfMove is a part to move and turn: its drawn top-left in mm and its turn in degrees.
type perfMove struct {
	part    string
	x, y    float64
	degrees float64
}

// perfPlug is the pins of a part and the holes they go into.
type perfPlug struct {
	part inst
	pins []plug
}

// plug is one pin of a part plugged into a hole of the board.
type plug struct {
	connector, layer  string // the part's connector and the layer it plugs in on
	holeID, holeLayer string // the board's connector and its layer
}

// perfboardRequest resolves a request for a part that may be a perfboard: a module id of any size,
// and a size property ("12.8") that overrides the size in the id. It returns the module id to use
// and the properties to store, with the size written as columns.rows.
func perfboardRequest(module string, props map[string]string) (string, map[string]string, error) {
	if !parts.IsPerfboardID(module) {
		return module, props, nil
	}
	cols, rows, ok := parts.PerfboardSize(module)
	if size := props["size"]; size != "" {
		c, r, err := parts.ParsePerfboardSize(size)
		if err != nil {
			return "", nil, err
		}
		cols, rows, ok = c, r, true
	}
	if !ok {
		return "", nil, fmt.Errorf("perfboard %s: columns and rows must each be from %d to %d (or give a size property, e.g. 12.8)",
			module, parts.PerfboardMinSize, parts.PerfboardMaxSize)
	}
	out := map[string]string{}
	for k, v := range props {
		out[k] = v
	}
	out["size"] = parts.PerfboardSizeString(cols, rows)
	return parts.PerfboardModuleID(cols, rows), out, nil
}

// resizePerfboard changes a perfboard's size: its module id, its path and (through SetProperty) its
// size property. It is refused when something is plugged into a hole that the new size would drop,
// since the part or wire would fall off. It returns the size as columns.rows.
func (s *Sketch) resizePerfboard(i inst, value string) (string, error) {
	cols, rows, err := parts.ParsePerfboardSize(value)
	if err != nil {
		return "", err
	}
	byIdx := s.byIndex()
	lost := map[string]bool{}
	if vn := i.viewNode(parts.Breadboard); vn != nil {
		for _, c := range vn.Child("connectors").kids() {
			jx, iy, ok := parts.PerfboardHoleFromConnector(c.Attr("connectorId"))
			if !ok || (jx < cols && iy < rows) {
				continue
			}
			for _, cc := range c.Child("connects").kids() {
				idx, _ := strconv.Atoi(cc.Attr("modelIndex"))
				if t, ok := byIdx[idx]; ok {
					lost[t.title] = true
				}
			}
		}
	}
	if len(lost) > 0 {
		var names []string
		for n := range lost {
			names = append(names, n)
		}
		sort.Strings(names)
		return "", fmt.Errorf("cannot make %s %s: %s is plugged into holes outside it; unplug them or keep the size",
			i.title, parts.PerfboardSizeString(cols, rows), strings.Join(names, ", "))
	}
	id := parts.PerfboardModuleID(cols, rows)
	i.n.SetAttr("moduleIdRef", id)
	i.n.SetAttr("path", parts.PerfboardFZPPath(id))
	return parts.PerfboardSizeString(cols, rows), nil
}

// connectorNode returns the <connector> of a view with that id, creating it when missing.
func connectorNode(view *Node, id, layer string) *Node {
	cs := view.Ensure("connectors")
	for _, c := range cs.Kids("connector") {
		if c.Attr("connectorId") == id {
			return c
		}
	}
	c := cs.Add(El("connector", "connectorId", id, "layer", layer))
	c.Add(El("geometry", "x", "0", "y", "0"))
	return c
}

// primMST is the minimum spanning tree of the points under the Manhattan distance; emit gets its edges.
func primMST(pts []pt, emit func(a, b pt)) float64 {
	n := len(pts)
	if n < 2 {
		return 0
	}
	in := make([]bool, n)
	dist := make([]float64, n)
	from := make([]int, n)
	for k := range dist {
		dist[k] = math.Inf(1)
		from[k] = -1
	}
	dist[0] = 0
	total := 0.0
	for it := 0; it < n; it++ {
		best := -1
		for k := 0; k < n; k++ {
			if !in[k] && (best < 0 || dist[k] < dist[best]) {
				best = k
			}
		}
		in[best] = true
		if from[best] >= 0 {
			total += dist[best]
			emit(pts[from[best]], pts[best])
		}
		for k := 0; k < n; k++ {
			if !in[k] {
				if d := math.Abs(pts[best][0]-pts[k][0]) + math.Abs(pts[best][1]-pts[k][1]); d < dist[k] {
					dist[k], from[k] = d, best
				}
			}
		}
	}
	return total
}

func orient(a, b, c pt) float64 { return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0]) }

// segmentsCross reports whether two segments cross inside (sharing an end point is not a crossing).
func segmentsCross(a, b, c, d pt) bool {
	if a == c || a == d || b == c || b == d {
		return false
	}
	return orient(a, b, c)*orient(a, b, d) < 0 && orient(c, d, a)*orient(c, d, b) < 0
}

// layoutCost is the cost of a layout.
type layoutCost struct {
	mst       float64 // holes
	crossings int
	w, h      float64 // used area, holes
	legs      int     // holes under bendable legs
	railPins  int     // power pins already on a rail of their polarity
	total     float64
}

func perfNumbers(c layoutCost) PerfboardNumbers {
	return PerfboardNumbers{
		MSTMM:      round2(c.mst * parts.PerfboardPitchMM),
		Crossings:  c.crossings,
		WidthHoles: int(math.Ceil(c.w - 1e-9)),
		HeightHole: int(math.Ceil(c.h - 1e-9)),
		Cost:       round2(c.total),
	}
}

// turnDeg is the clockwise turn of a transform in degrees, 0 to 360, to 0.1.
func turnDeg(t aff) float64 {
	d := math.Mod(math.Atan2(t[1], t[0])*180/math.Pi+360, 360)
	return math.Round(d*10) / 10
}

// inBreadboard reports whether a part is in the breadboard view.
func inBreadboard(s *Sketch, title string) bool {
	i, err := s.find(title)
	return err == nil && i.viewNode(parts.Breadboard) != nil
}

func hasPart(ps []*perfPart, title string) bool {
	for _, p := range ps {
		if p.title == title {
			return true
		}
	}
	return false
}

// plugIn records that the pins of a part sit in holes of a board, on both sides: the part's connector
// lists the hole and the hole lists the pin. What the part and the board had to each other before is
// replaced.
func (s *Sketch) plugIn(board, part inst, pins []plug) {
	bv, pv := board.viewNode(parts.Breadboard), part.viewNode(parts.Breadboard)
	if bv == nil || pv == nil {
		return
	}
	s.dropConnects(board, part.index)
	s.dropConnects(part, board.index)
	for _, p := range pins {
		pc := connectorNode(pv, p.connector, p.layer)
		pc.Ensure("connects").Add(El("connect", "connectorId", p.holeID, "modelIndex", strconv.Itoa(board.index), "layer", p.holeLayer))
		bc := connectorNode(bv, p.holeID, p.holeLayer)
		bc.Ensure("connects").Add(El("connect", "connectorId", p.connector, "modelIndex", strconv.Itoa(part.index), "layer", p.layer))
	}
}

// turnPlans works out which quarter turns put every pin of a part on the hole lattice, relative to
// pin 0, and which cells the part covers from there. A turn is usable when the offsets of the pins
// from pin 0 are whole multiples of 2.54 mm (within 0.3 mm) and no two pins share a hole.
func turnPlans(p *perfPart) ([]rotPlan, string) {
	var plans []rotPlan
	why := ""
	for _, deg := range quarterTurns {
		m, set := rotMatrix(deg, p.w, p.h)
		ox, oy := boxOffset(m, p.w, p.h)
		box := aabb(m, 0, 0, p.w, p.h)
		rel := make([]pt, len(p.pins))
		for k, sp := range p.pins {
			x, y := m.apply(sp.lx, sp.ly)
			rel[k] = pt{x - ox, y - oy}
		}
		off := make([]cell, len(p.pins))
		ok := true
		for k := range rel {
			dx, dy := rel[k][0]-rel[0][0], rel[k][1]-rel[0][1]
			ix, iy := math.Round(dx/holePx), math.Round(dy/holePx)
			if math.Abs(dx-ix*holePx) > holeTolPx || math.Abs(dy-iy*holePx) > holeTolPx {
				if why == "" {
					why = fmt.Sprintf("its pins are not on a 2.54 mm grid: %s is %.2f mm across and %.2f mm down from %s, and no quarter turn puts them on holes",
						p.pins[k].name, pxToMM(dx), pxToMM(dy), p.pins[0].name)
				}
				ok = false
				break
			}
			off[k] = cell{int(ix), int(iy)}
		}
		if ok {
			seen := map[cell]bool{}
			for _, o := range off {
				if seen[o] {
					ok = false
					if why == "" {
						why = "two of its pins would share a hole"
					}
				}
				seen[o] = true
			}
		}
		if !ok {
			continue
		}
		// the box in offsets from pin 0's hole (rel is relative to the drawn top-left, so the box starts at 0)
		x0 := -rel[0][0] / holePx
		y0 := -rel[0][1] / holePx
		bx := [4]float64{x0, y0, x0 + (box.x1-box.x0)/holePx, y0 + (box.y1-box.y0)/holePx}
		attach := make([]pt, len(rel))
		for k := range rel {
			attach[k] = pt{(rel[k][0] - rel[0][0]) / holePx, (rel[k][1] - rel[0][1]) / holePx}
		}
		body, only, legs := coverOf(bx, attach, off)
		plans = append(plans, rotPlan{deg: deg, m: m, set: set, rel: rel, off: off, box: bx, body: body, bodyOnly: only, legs: legs})
	}
	return plans, why
}

// rectCells lists the cells a box covers, in cell units (cell k is centred on k and spans k-0.5 to
// k+0.5): a cell counts when its square overlaps the box at all. Boxes that overlap by more than
// overlapEpsPx always share such a cell, so a placement never leaves two parts check_layout reports
// as overlapping.
func rectCells(b [4]float64) []cell {
	var out []cell
	for _, y := range holeRange(b[1], b[3]) {
		for _, x := range holeRange(b[0], b[2]) {
			out = append(out, cell{x, y})
		}
	}
	return out
}

func holeRange(a, b float64) []int {
	var out []int
	for k := int(math.Floor(a)) - 1; k <= int(math.Ceil(b))+1; k++ {
		if float64(k)+0.5 > a && float64(k)-0.5 < b {
			out = append(out, k)
		}
	}
	return out
}

// legCells lists the cells a leg runs over: the straight line from a pin to the nearest point of the
// box, sampled every tenth of a cell. A bendable leg (or a pin drawn outside its part's box) is
// part of the part on the board, so the cells under it are taken too.
func legCells(from pt, b [4]float64) []cell {
	to := pt{math.Min(math.Max(from[0], b[0]), b[2]), math.Min(math.Max(from[1], b[1]), b[3])}
	n := int(math.Ceil(math.Hypot(to[0]-from[0], to[1]-from[1]) * 10))
	var out []cell
	for s := 0; s <= n && n > 0; s++ {
		t := float64(s) / float64(n)
		x := from[0] + (to[0]-from[0])*t
		y := from[1] + (to[1]-from[1])*t
		out = append(out, cell{int(math.Floor(x + 0.5)), int(math.Floor(y + 0.5))})
	}
	return out
}

// coverOf is the cells a part covers: its box, its pins and the legs from each pin to the box. pins
// are in the box's units, pinCells are the cells they sit in. body is all of it; bodyOnly is the box and
// the legs, without the pins that sit outside the box (a pin of another part may sit under a breadboard
// body, but not under the box itself);
// legs counts the cells of the legs alone.
func coverOf(box [4]float64, pins []pt, pinCells []cell) (body, bodyOnly []cell, legs int) {
	rect := map[cell]bool{}
	for _, c := range rectCells(box) {
		rect[c] = true
	}
	pinSet := map[cell]bool{}
	for _, c := range pinCells {
		pinSet[c] = true
	}
	lg := map[cell]bool{}
	for _, p := range pins {
		for _, c := range legCells(p, box) {
			if !rect[c] && !pinSet[c] {
				lg[c] = true
			}
		}
	}
	all := map[cell]bool{}
	only := map[cell]bool{}
	for c := range rect {
		all[c], only[c] = true, true
	}
	for c := range pinSet {
		all[c] = true
	}
	for c := range lg {
		all[c], only[c] = true, true
	}
	toSorted := func(m map[cell]bool) []cell {
		out := make([]cell, 0, len(m))
		for c := range m {
			out = append(out, c)
		}
		sort.Slice(out, func(a, b int) bool {
			if out[a].y != out[b].y {
				return out[a].y < out[b].y
			}
			return out[a].x < out[b].x
		})
		return out
	}
	return toSorted(all), toSorted(only), len(lg)
}

// planBody is the cells a plan's body covers on this board.
func (b *perfBoard) planBody(plan *rotPlan) []cell {
	if b.shared {
		return plan.body
	}
	return plan.bodyOnly
}

// standBody is the cells a part that stays covers on this board.
func (b *perfBoard) standBody(p *perfPart) []cell {
	if b.shared {
		return p.coverAll
	}
	return p.coverOn
}

// isPower reports whether a net carries a supply or ground pin. A pin in no net is not power.
func (b *perfBoard) isPower(n int) bool { return n >= 0 && b.powerNet[n] }

// fits reports whether a movable part could take state s, given the holes and cells taken now.
// Pins need free holes; a pin may not share a group (bus) with a pin of another net, and a non-power
// net may not sit on a rail. Bodies need free cells; on a perfboard a body may not cover a hole with a
// pin in it, on a breadboard it may. The artwork box lies on the board.
func (b *perfBoard) fits(i int, s pstate) bool {
	p := b.parts[i]
	plan := &p.plans[s.plan]
	m := b.m
	for _, o := range plan.off {
		if _, ok := m.holeIndex(cell{s.ax + o.x, s.ay + o.y}); !ok {
			return false
		}
	}
	// the artwork box lies on the board, not only the pins
	edge := overlapEpsPx / holePx
	bx := plan.box
	if float64(s.ax)+bx[0] < m.edge[0]-edge || float64(s.ay)+bx[1] < m.edge[1]-edge ||
		float64(s.ax)+bx[2] > m.edge[2]+edge || float64(s.ay)+bx[3] > m.edge[3]+edge {
		return false
	}
	for _, o := range b.planBody(plan) {
		c := cell{s.ax + o.x, s.ay + o.y}
		if _, taken := b.bodyOwner[c]; taken {
			return false
		}
		if h, ok := m.holeIndex(c); ok && b.shared && b.pinOwner[h] != -1 {
			return false
		}
	}
	for k, o := range plan.off {
		h, _ := m.holeIndex(cell{s.ax + o.x, s.ay + o.y})
		if b.pinOwner[h] != -1 {
			return false
		}
		n := b.pinNet[i][k]
		g := m.holes[h].group
		if m.rail[g] && (!b.isPower(n) || m.pol[g] != b.netPol[n]) {
			return false // a rail takes only a net of its own polarity
		}
		for _, h2 := range m.groups[g] {
			if h2 != h && b.pinOwner[h2] != -1 && b.holeNet[h2] != n {
				return false
			}
		}
		for k2 := 0; k2 < k; k2++ {
			h2, _ := m.holeIndex(cell{s.ax + plan.off[k2].x, s.ay + plan.off[k2].y})
			if m.holes[h2].group == g && b.pinNet[i][k2] != n {
				return false
			}
		}
	}
	return true
}

// coverPlan marks the cells and holes a movable part takes in state s as its own, or with release frees them.
func (b *perfBoard) coverPlan(i int, s pstate, release bool) {
	p := b.parts[i]
	plan := &p.plans[s.plan]
	for _, o := range b.planBody(plan) {
		c := cell{s.ax + o.x, s.ay + o.y}
		if release {
			if owner, ok := b.bodyOwner[c]; ok && owner == i {
				delete(b.bodyOwner, c)
			}
		} else {
			b.bodyOwner[c] = i
		}
	}
	for k, o := range plan.off {
		h, ok := b.m.holeIndex(cell{s.ax + o.x, s.ay + o.y})
		if !ok {
			continue
		}
		if release {
			if b.pinOwner[h] == i {
				b.pinOwner[h] = -1
			}
		} else {
			b.pinOwner[h] = i
			b.holeNet[h] = b.pinNet[i][k]
		}
	}
}

// markStay takes the holes and cells of a part that stays where it is.
func (b *perfBoard) markStay(p *perfPart) {
	for _, c := range b.standBody(p) {
		b.bodyOwner[c] = -2
	}
	for k, h := range p.curHole {
		if h >= 0 {
			b.pinOwner[h] = -2
			b.holeNet[h] = b.pinNet[p.idx][k]
		}
	}
}

// set moves several parts to new states at once. Nothing changes when they do not all fit.
func (b *perfBoard) set(changes []change) bool {
	olds := make([]pstate, len(changes))
	for k, c := range changes {
		olds[k] = b.st[c.part]
		if olds[k].mode == modePlaced {
			b.coverPlan(c.part, olds[k], true)
		}
	}
	ok := true
	for _, c := range changes {
		b.st[c.part] = c.to
		if c.to.mode == modePlaced {
			if !b.fits(c.part, c.to) {
				ok = false
				break
			}
			b.coverPlan(c.part, c.to, false)
		}
	}
	if ok {
		return true
	}
	for _, c := range changes {
		if b.st[c.part].mode == modePlaced {
			b.coverPlan(c.part, b.st[c.part], true)
		}
	}
	for k, c := range changes {
		b.st[c.part] = olds[k]
	}
	for k, c := range changes {
		if olds[k].mode == modePlaced {
			b.coverPlan(c.part, olds[k], false)
		}
	}
	return false
}

// pointOf is where pin k of part i is in the layout, in cell units. ok is false when the part is not
// in the layout (the greedy start has not decided on it yet).
func (b *perfBoard) pointOf(i, k int) (pt, bool) {
	s := b.st[i]
	switch s.mode {
	case modePlaced:
		o := b.parts[i].plans[s.plan].off[k]
		return pt{float64(s.ax + o.x), float64(s.ay + o.y)}, true
	case modeHere:
		return b.parts[i].curIdx[k], true
	}
	return pt{}, false
}

// holeOf is the hole pin k of part i sits in, -1 for none, and whether the part is in the layout.
func (b *perfBoard) holeOf(i, k int) (int, bool) {
	s := b.st[i]
	switch s.mode {
	case modePlaced:
		o := b.parts[i].plans[s.plan].off[k]
		h, ok := b.m.holeIndex(cell{s.ax + o.x, s.ay + o.y})
		if !ok {
			return -1, true
		}
		return h, true
	case modeHere:
		return b.parts[i].curHole[k], true
	}
	return -1, false
}

// assignNets takes the nets from the sketch and gives every pin its net. A pin in no net gets its own
// negative number, so it shares a group with no other pin.
func (b *perfBoard) assignNets(all []Net) {
	b.nets = b.netsOf(all)
	b.pinNet = make([][]int, len(b.parts))
	for i, p := range b.parts {
		b.pinNet[i] = make([]int, len(p.pins))
		for k := range b.pinNet[i] {
			b.pinNet[i][k] = -1 - (i<<16 + k)
		}
	}
	b.powerNet = make([]bool, len(b.nets))
	b.netPol = make([]int, len(b.nets))
	for n, net := range b.nets {
		for _, np := range net {
			b.pinNet[np.part][np.pin] = n
			role := b.parts[np.part].pins[np.pin].role
			if role == "" {
				continue
			}
			b.powerNet[n] = true
			if role == RoleGround {
				b.netPol[n] = polGround
			} else if b.netPol[n] == 0 {
				b.netPol[n] = polSupply
			}
		}
	}
}

// cnode is a node of a net's tree: a group of holes (the holes of a bus, or one hole) or a pin on no
// hole, with the points it can be joined from.
type cnode struct {
	key int
	pts []pt
	hs  []int
}

// nodeGap is the closest pair of points of two nodes (Manhattan) and the holes they are in.
func nodeGap(a, z *cnode) (d float64, pa, pz pt, ha, hz int) {
	d = math.Inf(1)
	ha, hz = -1, -1
	for x, p := range a.pts {
		for y, q := range z.pts {
			if dd := math.Abs(p[0]-q[0]) + math.Abs(p[1]-q[1]); dd < d {
				d, pa, pz, ha, hz = dd, p, q, a.hs[x], z.hs[y]
			}
		}
	}
	return
}

// cost sums the minimum spanning trees of the nets, the crossings between edges of different nets
// (straight segments between the ends of the tree's edges), the size of the used area, the holes
// under bendable legs, and the power pins on the rails. A net's pins in one group are joined for
// free; the tree joins the groups, and its edges are the jumper wires.
func (b *perfBoard) cost() layoutCost {
	var c layoutCost
	m := b.m
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	any := false
	for i, p := range b.parts {
		for k := range p.pins {
			q, ok := b.pointOf(i, k)
			if !ok {
				continue
			}
			any = true
			minX, maxX = math.Min(minX, q[0]), math.Max(maxX, q[0])
			minY, maxY = math.Min(minY, q[1]), math.Max(maxY, q[1])
		}
	}
	b.edges = b.edges[:0]
	b.jumps = b.jumps[:0]
	under := 0 // cells the jumpers would run under other parts' bodies
	for n, net := range b.nets {
		var nodes []cnode
		index := map[int]int{}
		for _, e := range net {
			q, ok := b.pointOf(e.part, e.pin)
			if !ok {
				continue
			}
			h, _ := b.holeOf(e.part, e.pin)
			var nd cnode
			if h >= 0 {
				g := m.holes[h].group
				nd = cnode{key: g, pts: m.gpts[g], hs: m.groups[g]}
			} else {
				key := -1 - (e.part<<16 + e.pin)
				nd = cnode{key: key, pts: []pt{q}, hs: []int{-1}}
			}
			if _, seen := index[nd.key]; !seen {
				index[nd.key] = len(nodes)
				nodes = append(nodes, nd)
			}
		}
		if pol := b.netPol[n]; pol != 0 && len(m.railOf[pol]) > 0 {
			b.railEdges(n, pol, nodes, &c, &under)
			continue
		}
		if len(nodes) < 2 {
			continue
		}
		// Prim over the nodes
		k := len(nodes)
		in := make([]bool, k)
		dist := make([]float64, k)
		from := make([]int, k)
		type gapInfo struct {
			d      float64
			pa, pz pt
			ha, hz int
		}
		gaps := make([]gapInfo, k)
		for x := range dist {
			dist[x] = math.Inf(1)
			from[x] = -1
		}
		dist[0] = 0
		for it := 0; it < k; it++ {
			best := -1
			for x := 0; x < k; x++ {
				if !in[x] && (best < 0 || dist[x] < dist[best]) {
					best = x
				}
			}
			in[best] = true
			if from[best] >= 0 {
				g := gaps[best]
				c.mst += g.d
				b.edges = append(b.edges, pedge{g.pa, g.pz, n})
				if g.ha >= 0 && g.hz >= 0 {
					b.jumps = append(b.jumps, jump{net: n, from: g.ha, to: g.hz, pa: g.pa, pb: g.pz, length: g.d})
					under += b.bodiesUnder(g.pa, g.pz, g.ha, g.hz)
				}
			}
			for x := 0; x < k; x++ {
				if !in[x] {
					d, pa, pz, ha, hz := nodeGap(&nodes[best], &nodes[x])
					if d < dist[x] {
						dist[x], from[x] = d, best
						gaps[x] = gapInfo{d, pa, pz, ha, hz}
					}
				}
			}
		}
	}
	for x := range b.edges {
		for y := x + 1; y < len(b.edges); y++ {
			if b.edges[x].net != b.edges[y].net && segmentsCross(b.edges[x].a, b.edges[x].b, b.edges[y].a, b.edges[y].b) {
				c.crossings++
			}
		}
	}
	for i, p := range b.parts {
		switch b.st[i].mode {
		case modePlaced:
			c.legs += p.plans[b.st[i].plan].legs
		case modeHere:
			c.legs += p.legNow
		}
	}
	if any {
		c.w, c.h = maxX-minX+1, maxY-minY+1
	}
	c.total = c.mst + crossWeight*float64(c.crossings) + spanWeight*(c.w+c.h) +
		legWeight*float64(c.legs) + b.bodyWeight()*float64(under) - railReward*float64(c.railPins)
	return c
}

// railEdges is the cost of a power net: each node (a strip, or a pin off the holes) is joined by one
// jumper to the nearest rail of the net's polarity, a pin already on such a rail needs none, and the
// rails the net reaches are joined to each other (a split rail, or both rails of a pair). Signal nets
// do not come here: they get the minimum spanning tree between their groups.
func (b *perfBoard) railEdges(n, pol int, nodes []cnode, c *layoutCost, under *int) {
	m := b.m
	used := map[int]bool{}
	var rails []int
	use := func(g int) {
		if !used[g] {
			used[g] = true
			rails = append(rails, g)
		}
	}
	for x := range nodes {
		nd := &nodes[x]
		if h := nd.hs[0]; h >= 0 && m.rail[m.holes[h].group] && m.pol[m.holes[h].group] == pol {
			use(m.holes[h].group)
			c.railPins++
			continue
		}
		best := -1
		var bd float64
		var bpa, bpz pt
		var bha, bhz int
		for _, g := range m.railOf[pol] {
			rn := cnode{key: g, pts: m.gpts[g], hs: m.groups[g]}
			if d, pa, pz, ha, hz := nodeGap(nd, &rn); best < 0 || d < bd {
				best, bd, bpa, bpz, bha, bhz = g, d, pa, pz, ha, hz
			}
		}
		if best < 0 {
			continue
		}
		c.mst += bd
		b.edges = append(b.edges, pedge{bpa, bpz, n})
		if bha >= 0 && bhz >= 0 {
			b.jumps = append(b.jumps, jump{net: n, from: bha, to: bhz, pa: bpa, pb: bpz, length: bd})
			*under += b.bodiesUnder(bpa, bpz, bha, bhz)
		}
		use(best)
	}
	for _, g := range rails[min(1, len(rails)):] {
		a := cnode{key: rails[0], pts: m.gpts[rails[0]], hs: m.groups[rails[0]]}
		z := cnode{key: g, pts: m.gpts[g], hs: m.groups[g]}
		d, pa, pz, ha, hz := nodeGap(&a, &z)
		c.mst += d
		b.edges = append(b.edges, pedge{pa, pz, n})
		b.jumps = append(b.jumps, jump{net: n, from: ha, to: hz, pa: pa, pb: pz, length: d})
		*under += b.bodiesUnder(pa, pz, ha, hz)
	}
}

// bodyWeight is the cost of one jumper cell under a body: the breadboard's default, or the retry's.
func (b *perfBoard) bodyWeight() float64 {
	if b.bodyWt > 0 {
		return b.bodyWt
	}
	return bodyUnderWt
}

// bodiesUnder counts the cells a jumper from a to z would run under a body that is not the one holding
// its end hole (the wire would cross that part, and the router refuses such a wire).
func (b *perfBoard) bodiesUnder(a, z pt, ha, hz int) int {
	n := int(math.Ceil(math.Hypot(z[0]-a[0], z[1]-a[1]) * 4))
	seen := map[cell]bool{}
	count := 0
	for st := 0; st <= n && n > 0; st++ {
		t := float64(st) / float64(n)
		c := cell{int(math.Floor(a[0] + (z[0]-a[0])*t + 0.5)), int(math.Floor(a[1] + (z[1]-a[1])*t + 0.5))}
		if seen[c] {
			continue
		}
		seen[c] = true
		owner, ok := b.bodyOwner[c]
		if !ok {
			continue
		}
		if h, isHole := b.m.holeIndex(c); isHole && (h == ha || h == hz) && b.pinOwner[h] == owner {
			continue // the pin's own part: its body is where its pin is
		}
		count++
	}
	return count
}

// partnersCentre is the middle of the pins this part is wired to, in the layout as it is now (the
// middle of the board when it has none yet).
func (b *perfBoard) partnersCentre(i int) (float64, float64) {
	var sx, sy float64
	n := 0
	for _, net := range b.nets {
		mine := false
		for _, e := range net {
			mine = mine || e.part == i
		}
		if !mine {
			continue
		}
		for _, e := range net {
			if e.part == i {
				continue
			}
			if q, ok := b.pointOf(e.part, e.pin); ok {
				sx, sy = sx+q[0], sy+q[1]
				n++
			}
		}
	}
	if n == 0 {
		return float64(b.m.minC.x+b.m.maxC.x) / 2, float64(b.m.minC.y+b.m.maxC.y) / 2
	}
	return sx / float64(n), sy / float64(n)
}

// bounds is the width and height of the cells the board's holes cover.
func (b *perfBoard) bounds() (w, h int) {
	return b.m.maxC.x - b.m.minC.x + 1, b.m.maxC.y - b.m.minC.y + 1
}

// greedy places the movable parts one at a time, each where it costs least given the ones before it
// (order: most connected first). A part with no free place is left to stay where it is.
func (b *perfBoard) greedy(order []int) {
	W, H := b.bounds()
	cx0, cy0 := float64(b.m.minC.x+b.m.maxC.x)/2, float64(b.m.minC.y+b.m.maxC.y)/2
	for _, i := range order {
		b.st[i] = pstate{mode: modeOut}
	}
	for _, i := range order {
		p := b.parts[i]
		cx, cy := b.partnersCentre(i)
		found, bestS, bestScore := false, pstate{}, math.Inf(1)
		ix, iy := int(math.Round(cx)), int(math.Round(cy))
		for r := greedyStart; ; r *= 2 {
			for ay := max(iy-r, b.m.minC.y); ay <= min(iy+r, b.m.maxC.y); ay++ {
				for ax := max(ix-r, b.m.minC.x); ax <= min(ix+r, b.m.maxC.x); ax++ {
					for k := range p.plans {
						s := pstate{mode: modePlaced, plan: k, ax: ax, ay: ay}
						if !b.fits(i, s) {
							continue
						}
						b.coverPlan(i, s, false)
						b.st[i] = s
						score := b.cost().total + centreWt*(math.Abs(float64(ax)-cx0)+math.Abs(float64(ay)-cy0))
						b.coverPlan(i, s, true)
						b.st[i] = pstate{mode: modeOut}
						if score < bestScore-1e-12 {
							found, bestS, bestScore = true, s, score
						}
					}
				}
			}
			if found || r >= max(W, H) {
				break
			}
		}
		if found {
			b.coverPlan(i, bestS, false)
			b.st[i] = bestS
		}
	}
	for _, i := range order {
		if b.st[i].mode == modeOut {
			b.st[i] = pstate{mode: modeHere}
		}
	}
}

// anneal moves the placed parts at random (shift a few holes, turn, jump, swap places with another
// part), keeping moves that lower the cost and some that raise it while the temperature falls. The
// random source is seeded, so the same seed gives the same layout.
func (b *perfBoard) anneal(rng *rand.Rand) {
	var placed []int
	for _, i := range b.movable() {
		if b.st[i].mode == modePlaced {
			placed = append(placed, i)
		}
	}
	if len(placed) == 0 {
		return
	}
	W, H := b.bounds()
	cur := b.cost().total
	best := append([]pstate(nil), b.st...)
	bestCost := cur
	for it := 0; it < annealSteps; it++ {
		temp := annealT0 * math.Pow(annealT1/annealT0, float64(it)/float64(annealSteps))
		i := placed[rng.Intn(len(placed))]
		old := b.st[i]
		var changes []change
		switch r := rng.Float64(); {
		case r < 0.55: // a few holes along or across
			s := old
			s.ax += rng.Intn(7) - 3
			s.ay += rng.Intn(7) - 3
			if s != old {
				changes = []change{{i, s}}
			}
		case r < 0.8: // another turn
			if n := len(b.parts[i].plans); n > 1 {
				s := old
				s.plan = rng.Intn(n)
				if s.plan != old.plan {
					changes = []change{{i, s}}
				}
			}
		case r < 0.93: // anywhere on the board
			s := old
			s.ax, s.ay = b.m.minC.x+rng.Intn(W), b.m.minC.y+rng.Intn(H)
			changes = []change{{i, s}}
		default: // swap the holes of two parts
			if len(placed) < 2 {
				continue
			}
			j := placed[rng.Intn(len(placed))]
			if j == i {
				continue
			}
			sj := b.st[j]
			changes = []change{
				{i, pstate{mode: modePlaced, plan: old.plan, ax: sj.ax, ay: sj.ay}},
				{j, pstate{mode: modePlaced, plan: sj.plan, ax: old.ax, ay: old.ay}},
			}
		}
		if len(changes) == 0 {
			continue
		}
		undo := make([]change, len(changes))
		for k, c := range changes {
			undo[k] = change{c.part, b.st[c.part]}
		}
		if !b.set(changes) {
			continue
		}
		c := b.cost().total
		d := c - cur
		if d <= 0 || rng.Float64() < math.Exp(-d/temp) {
			cur = c
			if cur < bestCost-1e-9 {
				bestCost = cur
				best = append(best[:0], b.st...)
			}
		} else {
			b.set(undo)
		}
	}
	var back []change
	for _, i := range b.movable() {
		back = append(back, change{i, best[i]})
	}
	b.set(back)
}

// movable lists the parts the search may move.
func (b *perfBoard) movable() []int {
	var out []int
	for i, p := range b.parts {
		if p.movable {
			out = append(out, i)
		}
	}
	return out
}

// locate works out where a part sits now: its pins' cells and holes, and whether all of them are on holes.
func (b *perfBoard) locate(p *perfPart) {
	m := b.m
	p.curIdx = make([]pt, len(p.pins))
	p.curHole = make([]int, len(p.pins))
	p.onGrid = len(p.pins) > 0
	for k, q := range p.curPts {
		c := pt{(q[0] - m.ref[0]) / holePx, (q[1] - m.ref[1]) / holePx}
		p.curIdx[k] = c
		p.curHole[k] = -1
		ix, iy := math.Round(c[0]), math.Round(c[1])
		if math.Abs(c[0]-ix)*holePx > holeTolPx || math.Abs(c[1]-iy)*holePx > holeTolPx {
			p.onGrid = false
			continue
		}
		if h, ok := m.holeIndex(cell{int(ix), int(iy)}); ok {
			p.curHole[k] = h
		} else {
			p.onGrid = false
		}
	}
}

// coverNow sets the cells a part covers where it is (its box, its legs and, on a perfboard, its pins)
// and how many cells its legs take.
func (b *perfBoard) coverNow(p *perfPart) {
	box := aabb(p.curM, 0, 0, p.w, p.h)
	ref := b.m.ref
	bx := [4]float64{(box.x0 - ref[0]) / holePx, (box.y0 - ref[1]) / holePx, (box.x1 - ref[0]) / holePx, (box.y1 - ref[1]) / holePx}
	pinCells := make([]cell, len(p.curIdx))
	for k, q := range p.curIdx {
		pinCells[k] = cell{int(math.Round(q[0])), int(math.Round(q[1]))}
	}
	p.coverAll, p.coverOn, p.legNow = coverOf(bx, p.curIdx, pinCells)
}

// ---------- the operation ----------

// PlaceOnPerfboard finds holes for the pins of the parts on a perfboard: a turn for each part and the
// hole of its pin 0, so that every pin sits in a hole, no two parts share a hole and no part covers a
// hole another part covers. Among those layouts it keeps the cheapest: the wire length (minimum
// spanning trees of the nets, in holes), the crossings between nets and the size of the used area.
// With Apply the parts are moved, turned and plugged in; otherwise nothing changes.
func (s *Sketch) PlaceOnPerfboard(res Resolver, o PerfboardOptions) (PerfboardResult, error) {
	return s.placeOn(res, o, kindPerfboard)
}

// PlaceOnBreadboard does what PlaceOnPerfboard does on a breadboard: the holes of a strip (or a rail)
// are joined, so a pin joins the pins already in its group; a hole holds one pin; two pins of
// different nets never share a group (a short); a non-power net never sits on a rail. The wires the
// layout still needs between groups are reported as jumpers, and drawn with Wires when applied.
func (s *Sketch) PlaceOnBreadboard(res Resolver, o PerfboardOptions) (PerfboardResult, error) {
	return s.placeOn(res, o, kindBreadboard)
}

// placeOn lays the parts out and, with apply, saves them. A breadboard with wires tries up to placeTries
// seeds (on a copy of the sketch) until every jumper draws, and keeps the layout with the fewest refused
// jumpers, then the lowest cost; the sketch gets that one.
func (s *Sketch) placeOn(res Resolver, o PerfboardOptions, kind boardKind) (PerfboardResult, error) {
	if !o.Apply || !o.Wires || kind != kindBreadboard {
		r, err := s.placeOnce(res, o, kind)
		r.Tries = 1
		return r, err
	}
	base := o.Seed
	if base == 0 {
		base = 1
	}
	start := time.Now()
	var best PerfboardResult
	var bestSketch *Sketch
	tries := 0
	for k := 0; k < placeTries; k++ {
		tries++
		if layoutTry != nil {
			layoutTry(k)
		}
		c, err := Parse(s.String())
		if err != nil {
			return PerfboardResult{}, err
		}
		o2 := o
		o2.Seed = base + int64(k)
		o2.bodyWt = retryBodyWeights[min(k, len(retryBodyWeights)-1)]
		r, err := c.placeOnce(res, o2, kind)
		if err != nil {
			return PerfboardResult{}, err
		}
		if bestSketch == nil || r.Refused < best.Refused || (r.Refused == best.Refused && r.After.Cost < best.After.Cost) {
			best, bestSketch = r, c
		}
		if best.Refused == 0 || time.Since(start) > placeBudget {
			break
		}
	}
	*s = *bestSketch
	best.Tries = tries
	if best.Refused > 0 {
		best.Notes = append(best.Notes, fmt.Sprintf("%d jumper(s) still refused after %d layouts: the notes give the reasons; move a part or give waypoints by hand", best.Refused, tries))
	}
	return best, nil
}

// placeOnce is one layout with one seed (o.Seed).
func (s *Sketch) placeOnce(res Resolver, o PerfboardOptions, kind boardKind) (PerfboardResult, error) {
	if res == nil {
		return PerfboardResult{}, errors.New("no parts library")
	}
	if o.Wires && kind == kindPerfboard {
		return PerfboardResult{}, errors.New("wires: true is for breadboards: on a perfboard the wires between pins are yours to draw")
	}
	e := s.editor(res)
	bi, err := s.chooseBoard(e, o.Board, kind)
	if err != nil {
		return PerfboardResult{}, err
	}
	for _, t := range append(append([]string(nil), o.Parts...), o.Fixed...) {
		target, err := s.find(t)
		if err != nil {
			return PerfboardResult{}, err
		}
		if target.isWire || isBase(target.module, target.title) {
			return PerfboardResult{}, fmt.Errorf("%s is not a part to place (boards and wires are left out)", t)
		}
	}
	_, _, bm, ok := e.placed(bi, parts.Breadboard)
	if !ok {
		return PerfboardResult{}, fmt.Errorf("%s is not in the breadboard view", bi.title)
	}
	if bm[0] != 1 || bm[1] != 0 || bm[2] != 0 || bm[3] != 1 {
		return PerfboardResult{}, fmt.Errorf("%s is turned: turn it back to 0 degrees first, its holes are laid out on the sketch's grid", bi.title)
	}
	m, err := readBoard(e, bi, kind)
	if err != nil {
		return PerfboardResult{}, err
	}
	b := &perfBoard{m: m, shared: kind == kindPerfboard, bodyWt: o.bodyWt}
	b.pinOwner = make([]int, len(m.holes))
	b.holeNet = make([]int, len(m.holes))
	for k := range b.pinOwner {
		b.pinOwner[k] = -1
	}
	b.bodyOwner = map[cell]int{}

	want := map[string]bool{}
	for _, t := range o.Parts {
		want[t] = true
	}
	fixed := map[string]bool{}
	for _, t := range o.Fixed {
		fixed[t] = true
	}
	for _, t := range o.Parts {
		if !inBreadboard(s, t) {
			return PerfboardResult{}, fmt.Errorf("%s is not in the breadboard view", t)
		}
	}
	for _, i := range s.all() {
		if i.isWire || i.index == bi.index || isBase(i.module, i.title) {
			continue
		}
		p, ok := s.perfPartOf(e, i)
		if !ok {
			continue
		}
		p.fixed = fixed[i.title]
		p.scope = p.fixed || len(o.Parts) == 0 || want[i.title]
		b.parts = append(b.parts, p)
	}
	for i, p := range b.parts {
		p.idx = i
	}
	for _, t := range append(append([]string(nil), o.Parts...), o.Fixed...) {
		if !hasPart(b.parts, t) {
			return PerfboardResult{}, fmt.Errorf("%s is not in the breadboard view", t)
		}
	}
	b.assignNets(s.nets(res, s.byIndex()))

	// where each part is now, and which parts the search may move
	for _, p := range b.parts {
		b.locate(p)
		switch {
		case len(p.pins) == 0:
			p.why = "it has no connectors in the breadboard view"
		case p.fixed:
		case !p.scope:
		default:
			p.plans, p.why = turnPlans(p)
			p.movable = len(p.plans) > 0
		}
		if p.onGrid {
			b.coverNow(p)
			if !p.movable {
				b.markStay(p)
			}
		}
	}

	// the cost before: everything where it is; then the search starts from nothing placed
	b.st = make([]pstate, len(b.parts))
	for i := range b.st {
		b.st[i] = pstate{mode: modeHere}
	}
	before := b.cost()
	for _, i := range b.movable() {
		b.st[i] = pstate{mode: modeOut}
	}

	seed := o.Seed
	if seed == 0 {
		seed = 1
	}
	order := b.movable()
	deg := b.degrees()
	sort.SliceStable(order, func(x, y int) bool {
		a, c := order[x], order[y]
		if deg[a] != deg[c] {
			return deg[a] > deg[c]
		}
		if len(b.parts[a].pins) != len(b.parts[c].pins) {
			return len(b.parts[a].pins) > len(b.parts[c].pins)
		}
		return b.parts[a].title < b.parts[c].title
	})
	b.greedy(order)
	b.anneal(rand.New(rand.NewSource(seed)))
	after := b.cost()

	out := PerfboardResult{
		Board: bi.title, Applied: o.Apply,
		Before: perfNumbers(before), After: perfNumbers(after),
		Placed: []PerfboardPlacement{}, Skipped: []PerfboardSkip{},
	}
	if kind == kindPerfboard {
		out.Size = parts.PerfboardSizeString(m.cols, m.rows)
	}
	moves, plugs := b.report(&out)
	if kind == kindBreadboard {
		out.Jumpers = b.jumperList()
		if m.offLattice > 0 {
			out.Notes = append(out.Notes, fmt.Sprintf("%d connectors of %s are off its hole lattice (usually its rails): they are not holes here, so no part uses them", m.offLattice, bi.title))
		}
	}
	if o.Apply {
		if err := s.applyPerfboard(res, bi, moves, plugs); err != nil {
			return PerfboardResult{}, err
		}
		if o.Wires {
			s.drawJumpers(res, bi, b, &out)
		}
	}
	for _, p := range plugs {
		out.Plugged += len(p.pins)
	}
	return out, nil
}

// perfPartOf reads a part for the placement: its pins with their attach points and roles, and where
// it sits.
func (s *Sketch) perfPartOf(e *editor, i inst) (*perfPart, bool) {
	inf, g, m, ok := e.placed(i, parts.Breadboard)
	if !ok || inf == nil {
		return nil, false
	}
	p := &perfPart{in: i, title: i.title, w: inf.W, h: inf.H, curM: m}
	if f, _, err := e.fzp(i.module); err == nil {
		seen := map[string]int{}
		for _, c := range f.Connectors {
			pins := c.Pins(parts.Breadboard)
			if len(pins) == 0 {
				continue
			}
			sp, err := e.attachLocal(i, parts.Breadboard, c.ID)
			if err != nil {
				continue
			}
			name := strings.TrimSpace(c.Name)
			if name == "" {
				name = c.ID
			}
			seen[name]++
			if seen[name] > 1 {
				name += " [" + c.ID + "]"
			}
			p.pins = append(p.pins, pinSite{connector: c.ID, name: name, layer: pins[0].Layer,
				role: ConnectorRole(f, i.module, c.ID), lx: sp.lx, ly: sp.ly})
		}
	}
	for _, sp := range p.pins {
		x, y := m.apply(sp.lx, sp.ly)
		p.curPts = append(p.curPts, pt{x, y})
	}
	box := aabb(m, 0, 0, inf.W, inf.H)
	p.curTL = pt{box.x0, box.y0}
	p.curDeg = turnDeg(transformOf(g))
	return p, true
}

// netsOf joins the pins of the nets of every view: a pin joined in one view and in another is one net.
// The holes of the board are not counted, but they pass the connection on from one part to another.
func (b *perfBoard) netsOf(all []Net) [][]netPin {
	parent := map[string]string{}
	var find func(k string) string
	find = func(k string) string {
		p, ok := parent[k]
		if !ok {
			parent[k] = k
			return k
		}
		if p == k {
			return k
		}
		r := find(p)
		parent[k] = r
		return r
	}
	for _, n := range all {
		for k, p := range n.Pins {
			find(p)
			if k > 0 {
				parent[find(n.Pins[0])] = find(p)
			}
		}
	}
	lookup := map[string]netPin{}
	for pi, p := range b.parts {
		for k, sp := range p.pins {
			lookup[p.title+"."+sp.connector] = netPin{pi, k}
		}
	}
	keys := make([]string, 0, len(parent))
	for k := range parent {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	groups := map[string][]netPin{}
	var roots []string
	for _, k := range keys {
		np, ok := lookup[k]
		if !ok {
			continue
		}
		r := find(k)
		if _, seen := groups[r]; !seen {
			roots = append(roots, r)
		}
		groups[r] = append(groups[r], np)
	}
	var out [][]netPin
	for _, r := range roots {
		if len(groups[r]) >= 2 {
			out = append(out, groups[r])
		}
	}
	return out
}

// degrees counts, for each part, the nets it has a pin in.
func (b *perfBoard) degrees() []int {
	d := make([]int, len(b.parts))
	for _, net := range b.nets {
		seen := map[int]bool{}
		for _, e := range net {
			if !seen[e.part] {
				seen[e.part] = true
				d[e.part]++
			}
		}
	}
	return d
}

// holesOf is the hole each pin of a movable part sits in, for state s (-1 where there is none).
func (b *perfBoard) holesOf(i int, s pstate) []int {
	p := b.parts[i]
	out := make([]int, len(p.pins))
	for k := range p.pins {
		o := p.plans[s.plan].off[k]
		h, ok := b.m.holeIndex(cell{s.ax + o.x, s.ay + o.y})
		if !ok {
			h = -1
		}
		out[k] = h
	}
	return out
}

// netLabel names a net for the report: GND or the supply's name when it has one, else the first pin.
func (b *perfBoard) netLabel(n int) string {
	first := ""
	for _, np := range b.nets[n] {
		sp := b.parts[np.part].pins[np.pin]
		switch {
		case sp.role == RoleGround:
			return "GND"
		case sp.role != "":
			return sp.role
		}
		if name := b.parts[np.part].title + "." + sp.name; first == "" || name < first {
			first = name
		}
	}
	return first
}

// validJumps are the jumpers between two holes, in report order (by net, then from).
func (b *perfBoard) validJumps() ([]jump, map[int]string) {
	labels := map[int]string{}
	var out []jump
	for _, j := range b.jumps {
		if j.from < 0 || j.to < 0 {
			continue
		}
		if _, ok := labels[j.net]; !ok {
			labels[j.net] = b.netLabel(j.net)
		}
		out = append(out, j)
	}
	sort.SliceStable(out, func(x, y int) bool {
		a, c := out[x], out[y]
		if labels[a.net] != labels[c.net] {
			return labels[a.net] < labels[c.net]
		}
		if a.from != c.from {
			return b.m.holes[a.from].name < b.m.holes[c.from].name
		}
		return b.m.holes[a.to].name < b.m.holes[c.to].name
	})
	return out, labels
}

// jumperList is the jumpers as the result reports them.
func (b *perfBoard) jumperList() []Jumper {
	js, labels := b.validJumps()
	out := make([]Jumper, 0, len(js))
	for _, j := range js {
		out = append(out, Jumper{Net: labels[j.net], From: b.m.holes[j.from].name, To: b.m.holes[j.to].name,
			Holes: int(math.Round(j.length))})
	}
	return out
}

// report says where every part went and what was skipped, and gathers what applying the layout has to
// do: the parts to move and the pins to plug in (the placed parts, and fixed parts that sit on holes).
func (b *perfBoard) report(out *PerfboardResult) ([]perfMove, []perfPlug) {
	var moves []perfMove
	var plugs []perfPlug
	m := b.m
	for i, p := range b.parts {
		if p.fixed {
			out.Fixed = append(out.Fixed, p.title)
			if !p.onGrid {
				out.Notes = append(out.Notes, fmt.Sprintf("fixed part %s is not on the hole grid: its pins are not plugged in and its place is not kept free", p.title))
			} else {
				plugs = append(plugs, perfPlug{p.in, b.plugsFor(p, p.curHole)})
			}
			continue
		}
		if !p.scope {
			continue
		}
		if !p.movable {
			out.Skipped = append(out.Skipped, PerfboardSkip{Part: p.title, Reason: p.why})
			continue
		}
		st := b.st[i]
		if st.mode != modePlaced {
			out.Skipped = append(out.Skipped, PerfboardSkip{Part: p.title, Reason: "no free place on the board for it at any turn"})
			continue
		}
		plan := p.plans[st.plan]
		origin := m.sceneOf(float64(st.ax), float64(st.ay))
		tl := pt{origin[0] - plan.rel[0][0], origin[1] - plan.rel[0][1]}
		holesHere := b.holesOf(i, st)
		holes := map[string]string{}
		for k, sp := range p.pins {
			holes[sp.name] = m.holes[holesHere[k]].name
		}
		moved := math.Abs(tl[0]-p.curTL[0]) > 0.01 || math.Abs(tl[1]-p.curTL[1]) > 0.01 || math.Abs(plan.deg-p.curDeg) > 0.05
		out.Placed = append(out.Placed, PerfboardPlacement{
			Part: p.title, XMM: round2(pxToMM(tl[0])), YMM: round2(pxToMM(tl[1])),
			Rotation: plan.deg, Holes: holes, Moved: moved,
		})
		if moved {
			moves = append(moves, perfMove{p.title, pxToMM(tl[0]), pxToMM(tl[1]), plan.deg})
		}
		plugs = append(plugs, perfPlug{p.in, b.plugsFor(p, holesHere)})
	}

	// a part that stays because the search could not place it, but sits on holes the layout uses
	for i, p := range b.parts {
		if !p.movable || b.st[i].mode == modePlaced || !p.onGrid {
			continue
		}
		for _, h := range p.curHole {
			if b.pinOwner[h] >= 0 {
				out.Notes = append(out.Notes, fmt.Sprintf("%s was not placed and now sits on holes the layout uses: move it by hand or make the board bigger", p.title))
				break
			}
		}
	}

	// a board too small for the parts that did not fit: the size that would hold them
	need, maxSide := 0, 0
	for i, p := range b.parts {
		if !p.movable || b.st[i].mode == modePlaced {
			continue
		}
		best := -1
		for _, pl := range p.plans {
			if best < 0 || len(pl.body) < best {
				best = len(pl.body)
			}
			maxSide = max(maxSide, bboxSide(pl.body))
		}
		need += best
	}
	if need > 0 {
		if m.kind == kindPerfboard {
			side := int(math.Ceil(math.Sqrt(float64(need) * 1.6)))
			side = min(max(side, maxSide+2, m.cols, m.rows), parts.PerfboardMaxSize)
			out.Notes = append(out.Notes, fmt.Sprintf("the board (%s) has no room for every part: a %s board (%d by %d holes) would hold them",
				parts.PerfboardSizeString(m.cols, m.rows), parts.PerfboardSizeString(side, side), side, side))
		} else {
			out.Notes = append(out.Notes, "the breadboard has no room for every part: take some parts off it, or use a bigger breadboard")
		}
	}
	if len(out.Placed) == 0 && len(out.Skipped) == 0 {
		out.Notes = append(out.Notes, "nothing to place: no part in the breadboard view other than boards")
	}
	sort.SliceStable(out.Placed, func(x, y int) bool { return out.Placed[x].Part < out.Placed[y].Part })
	sort.SliceStable(out.Skipped, func(x, y int) bool { return out.Skipped[x].Part < out.Skipped[y].Part })
	return moves, plugs
}

// curHoles is the hole each pin of a part on the grid is in now.
func (b *perfBoard) curHoles(p *perfPart) []int { return p.curHole }

// plugsFor pairs each pin of a part with the hole it goes into.
func (b *perfBoard) plugsFor(p *perfPart, holes []int) []plug {
	out := make([]plug, len(p.pins))
	for k, sp := range p.pins {
		h := b.m.holes[holes[k]]
		out[k] = plug{sp.connector, sp.layer, h.id, h.layer}
	}
	return out
}

// bboxSide is the larger side, in holes, of the box a set of holes covers.
func bboxSide(cells []cell) int {
	if len(cells) == 0 {
		return 0
	}
	x0, x1, y0, y1 := cells[0].x, cells[0].x, cells[0].y, cells[0].y
	for _, c := range cells {
		x0, x1 = min(x0, c.x), max(x1, c.x)
		y0, y1 = min(y0, c.y), max(y1, c.y)
	}
	return max(x1-x0+1, y1-y0+1)
}

// applyPerfboard moves and turns the parts that changed, then records the plug-ins.
func (s *Sketch) applyPerfboard(res Resolver, bi inst, moves []perfMove, plugs []perfPlug) error {
	for _, mv := range moves {
		x, y, deg := mv.x, mv.y, mv.degrees
		if err := s.MoveTo(res, mv.part, parts.Breadboard, MoveOptions{X: &x, Y: &y, Rotate: &deg}); err != nil {
			return err
		}
	}
	for _, p := range plugs {
		s.plugIn(bi, p.part, p.pins)
	}
	return nil
}

// maxJumpTries is how many hole pairs a jumper tries before it is refused.
const maxJumpTries = 40

// occupied is the holes the parts hold now (their pins), with the holes of parts that stay.
func (b *perfBoard) occupied() map[int]bool {
	occ := map[int]bool{}
	for i, p := range b.parts {
		switch b.st[i].mode {
		case modeHere:
			for _, h := range p.curHole {
				if h >= 0 {
					occ[h] = true
				}
			}
		case modePlaced:
			for _, h := range b.holesOf(i, b.st[i]) {
				if h >= 0 {
					occ[h] = true
				}
			}
		}
	}
	return occ
}

// holePenalty ranks a hole for a jumper's end: 2 when a body covers it (the wire would run under a
// part), 1 when a hole beside it in the same row or column holds a pin of another group (the wire
// would run along a part's pin row), else 0.
func (b *perfBoard) holePenalty(h int, occ map[int]bool) int {
	m := b.m
	c := m.holes[h].c
	if _, under := b.bodyOwner[c]; under {
		return 2
	}
	for _, nb := range []cell{{c.x - 1, c.y}, {c.x + 1, c.y}, {c.x, c.y - 1}, {c.x, c.y + 1}} {
		if nh, ok := m.holeIndex(nb); ok && occ[nh] && m.holes[nh].group != m.holes[h].group {
			return 1
		}
	}
	return 0
}

// jumpCandidates are the hole pairs a jumper may use: the free holes of its two groups (not the pin's
// own hole when another is free), best first: fewest penalties, then shortest.
func (b *perfBoard) jumpCandidates(j jump, occ, used map[int]bool) [][2]int {
	m := b.m
	free := func(g int, planned int) []int {
		var out []int
		for _, h := range m.groups[g] {
			if !occ[h] && !used[h] {
				out = append(out, h)
			}
		}
		if len(out) == 0 {
			out = []int{planned}
		}
		return out
	}
	as := free(m.holes[j.from].group, j.from)
	zs := free(m.holes[j.to].group, j.to)
	type cand struct {
		pair  [2]int
		score int
		dist  int
	}
	var cs []cand
	for _, a := range as {
		for _, z := range zs {
			ca, cz := m.holes[a].c, m.holes[z].c
			d := abs(ca.x-cz.x) + abs(ca.y-cz.y)
			cs = append(cs, cand{[2]int{a, z}, b.holePenalty(a, occ) + b.holePenalty(z, occ), d})
		}
	}
	sort.SliceStable(cs, func(x, y int) bool {
		if cs[x].score != cs[y].score {
			return cs[x].score < cs[y].score
		}
		return cs[x].dist < cs[y].dist
	})
	out := make([][2]int, len(cs))
	for k, c := range cs {
		out[k] = c.pair
	}
	return out
}

// drawJumps draws the jumpers of an applied breadboard layout, coloured by net. Each jumper tries its
// candidate hole pairs in order (connect is the router, and must leave the sketch as it was when it
// refuses); the first that routes is drawn and its holes are taken. A jumper that no pair routes is
// refused: a note gives its planned holes and the router's reason. It returns the number refused, and
// fills out.Jumpers with the wires drawn.
func drawJumps(b *perfBoard, connect func(a, z int, colour string) error, out *PerfboardResult) int {
	js, labels := b.validJumps()
	order := map[string]int{} // signal nets, in the order they are drawn: the palette index
	for _, j := range js {
		if b.netPol[j.net] == 0 {
			if _, ok := order[labels[j.net]]; !ok {
				order[labels[j.net]] = len(order)
			}
		}
	}
	occ := b.occupied()
	used := map[int]bool{}
	refused := 0
	out.Jumpers = []Jumper{}
	for _, j := range js {
		col := jumperColour(b.netPol[j.net], order[labels[j.net]])
		var first error
		drawn := false
		for k, pair := range b.jumpCandidates(j, occ, used) {
			if k == maxJumpTries {
				break
			}
			err := connect(pair[0], pair[1], col)
			if err == nil {
				used[pair[0]], used[pair[1]] = true, true
				out.WiresDrawn++
				out.Jumpers = append(out.Jumpers, Jumper{Net: labels[j.net], From: b.m.holes[pair[0]].name,
					To: b.m.holes[pair[1]].name, Holes: abs(b.m.holes[pair[0]].c.x-b.m.holes[pair[1]].c.x) + abs(b.m.holes[pair[0]].c.y-b.m.holes[pair[1]].c.y)})
				drawn = true
				break
			}
			if first == nil {
				first = err
			}
		}
		if !drawn {
			refused++
			reason := "no free hole pair to try"
			if first != nil {
				reason = first.Error()
			}
			out.Notes = append(out.Notes, fmt.Sprintf("jumper %s -> %s (%s) not drawn: %s", b.m.holes[j.from].name, b.m.holes[j.to].name, labels[j.net], reason))
		}
	}
	out.Refused = refused
	return refused
}

// jumperRefusal is a test seam: when set, it is asked before the router about each jumper's two hole ids,
// and an error refuses that jumper. Nil in the program.
var jumperRefusal func(from, to string) error

// layoutTry is a test seam: called with the index of each layout the breadboard retry tries.
var layoutTry func(k int)

// drawJumpers draws the jumpers of the breadboard layout in the sketch with the router.
func (s *Sketch) drawJumpers(res Resolver, bi inst, b *perfBoard, out *PerfboardResult) {
	connect := func(a, z int, colour string) error {
		if jumperRefusal != nil {
			if err := jumperRefusal(b.m.holes[a].id, b.m.holes[z].id); err != nil {
				return err
			}
		}
		_, err := s.Connect(res, parts.Breadboard, Endpoint{bi.title, b.m.holes[a].id}, Endpoint{bi.title, b.m.holes[z].id},
			ConnectOptions{Style: "orthogonal", Color: colour})
		return err
	}
	drawJumps(b, connect, out)
}

// abs is the absolute value of an integer.
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
