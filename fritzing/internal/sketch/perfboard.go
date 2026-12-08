package sketch

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// Perfboards: a board of holes on a 2.54 mm grid. A part is plugged in by putting its pins in holes.
// place_on_perfboard searches for a layout (which turn each part gets and which hole its first pin
// sits in) and, when asked, writes it: the parts are moved and turned, and each plugged pin is
// recorded on both sides the way Fritzing keeps it (a connect on the part's connector and one on the
// hole).

// holePx is the hole pitch in scene px: 2.54 mm is 9 px.
var holePx = mmToPx(parts.PerfboardPitchMM)

const (
	holeTolPx   = 1.07  // about 0.3 mm: how far a pin may sit off the hole lattice and still count as on it
	legWeight   = 0.5   // per hole a bendable leg (or any pin drawn outside its part's box) runs over: short legs first
	annealSteps = 20000 // moves of the annealing search; fixed, so the same sketch and seed give the same layout
	annealT0    = 3.0   // start temperature, in holes of cost
	annealT1    = 0.02  // end temperature
	crossWeight = 2.0   // one crossing of two nets costs as much as two holes of wire
	spanWeight  = 0.1   // per hole of the used area's width plus height: compact boards
	centreWt    = 0.001 // tie-break of the greedy start: nearer the middle of the board
	greedyStart = 6     // holes around the middle of a part's partners where the greedy start looks first
)

var quarterTurns = []float64{0, 90, 180, 270}

// cell is a hole: column x and row y, counted from 0 at the top-left.
type cell struct{ x, y int }

// rotPlan is one turn of a part that puts all its pins on holes.
type rotPlan struct {
	deg  float64
	m    aff
	set  bool
	rel  []pt       // per pin: attach point relative to the drawn top-left, scene px
	off  []cell     // per pin: hole offset from pin 0's hole
	box  [4]float64 // the artwork box in the same hole units as off: x0, y0, x1, y1
	body []cell     // offsets from pin 0's hole of every hole the part covers: its box, its pins and the legs between
	legs int        // holes of the legs alone (not the box, not the pins)
}

// pinSite is one pin of a part that can sit in a hole: a connector with a breadboard view.
type pinSite struct {
	connector string
	name      string  // what the result calls the pin: the connector's name, unique within the part
	layer     string  // the layer the pin plugs in on
	lx, ly    float64 // attach point in the artwork's own px
}

// perfPart is a part as the placement sees it.
type perfPart struct {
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
	curM   aff
	curTL  pt      // drawn top-left, scene px
	curDeg float64 // clockwise turn, degrees
	curPts []pt    // per pin: attach point, scene px
	curIdx []pt    // per pin: hole coordinates on the board (see index), fractional off the grid
	onGrid bool    // every pin sits on the hole lattice
	cover  []cell  // the holes it covers now, when it is on the grid
	legNow int     // holes of its legs now (not its box, not its pins)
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
	ax, ay int // the hole of its pin 0
}

// netPin is one pin of a net: a part (index into perfBoard.parts) and its pin (index into its pins).
type netPin struct{ part, pin int }

// pedge is an edge of a net's spanning tree, for the crossing estimate.
type pedge struct {
	a, b pt
	net  int
}

// perfBoard is one search: the board, its parts, the nets among them and which holes are taken.
type perfBoard struct {
	cols, rows int
	origin     pt // scene px of the board's top-left
	parts      []*perfPart
	nets       [][]netPin
	owner      []int // per hole: -1 free, -2 covered by a part that stays, else the index of the part placed on it
	st         []pstate
	edges      []pedge
}

// change is a new state for one part.
type change struct {
	part int
	to   pstate
}

// PerfboardOptions say what place_on_perfboard works on.
type PerfboardOptions struct {
	Board string   // title of the perfboard; default the only one in the sketch
	Parts []string // titles to place; default every part in the breadboard view that is not a board
	Fixed []string // titles to keep where they are: they keep their holes and their pins count in the cost
	Seed  int64    // seed of the search (default 1): the same sketch and seed give the same layout
	Apply bool     // save the layout (move, turn and plug in the parts); otherwise it is only reported
}

// PerfboardNumbers are the cost terms of a layout: the wire length (minimum spanning trees of the
// nets), the crossings between different nets (estimated) and the size of the used area in holes.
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
	Holes    map[string]string `json:"holes"` // pin name -> hole "column.row", counted from 0
	Moved    bool              `json:"moved"`
}

// PerfboardSkip is a part the layout leaves where it is, with the reason.
type PerfboardSkip struct {
	Part   string `json:"part"`
	Reason string `json:"reason"`
}

// PerfboardResult is what place_on_perfboard found, and saved it when Applied is true.
type PerfboardResult struct {
	Board   string               `json:"board"`
	Size    string               `json:"size"` // columns.rows
	Applied bool                 `json:"applied"`
	Before  PerfboardNumbers     `json:"before"`
	After   PerfboardNumbers     `json:"after"`
	Placed  []PerfboardPlacement `json:"placed"`
	Skipped []PerfboardSkip      `json:"skipped"`
	Fixed   []string             `json:"fixed,omitempty"`
	Plugged int                  `json:"pins_plugged"`
	Notes   []string             `json:"notes,omitempty"`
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

// plug is one pin of a part plugged into a hole.
type plug struct {
	connector, layer string
	hole             cell
}

// ---------- sketch-level operations ----------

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

// perfboards lists the perfboards in the sketch.
func (s *Sketch) perfboards() []inst {
	var out []inst
	for _, i := range s.all() {
		if !i.isWire && parts.IsPerfboardID(i.module) {
			out = append(out, i)
		}
	}
	return out
}

// chooseBoard finds the perfboard to work on: the named one, or the only one in the sketch.
func (s *Sketch) chooseBoard(name string) (inst, int, int, error) {
	if name != "" {
		i, err := s.find(name)
		if err != nil {
			return inst{}, 0, 0, err
		}
		if strings.Contains(strings.ToLower(i.module), "stripboard") {
			return inst{}, 0, 0, fmt.Errorf("%s is a stripboard: its strips join holes, which place_on_perfboard does not model; place its parts with move_part and connect them", i.title)
		}
		if i.isWire || !parts.IsPerfboardID(i.module) {
			return inst{}, 0, 0, fmt.Errorf("%s is not a perfboard", name)
		}
		cols, rows, ok := parts.PerfboardSize(i.module)
		if !ok {
			return inst{}, 0, 0, fmt.Errorf("%s has a size the workbench does not know", i.title)
		}
		return i, cols, rows, nil
	}
	boards := s.perfboards()
	switch len(boards) {
	case 0:
		for _, i := range s.all() {
			if !i.isWire && strings.Contains(strings.ToLower(i.module), "stripboard") {
				return inst{}, 0, 0, fmt.Errorf("the sketch has no perfboard; %s is a stripboard, which place_on_perfboard does not model", i.title)
			}
		}
		return inst{}, 0, 0, errors.New("the sketch has no perfboard: add one with add_part (module 30.20PerfboardModuleID; properties {\"size\": \"12.8\"} for 12 columns by 8 rows)")
	case 1:
		cols, rows, _ := parts.PerfboardSize(boards[0].module)
		return boards[0], cols, rows, nil
	}
	var names []string
	for _, b := range boards {
		names = append(names, b.title)
	}
	return inst{}, 0, 0, fmt.Errorf("the sketch has %d perfboards (%s): name one with board", len(boards), strings.Join(names, ", "))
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
		hole := parts.PerfboardHoleConnector(p.hole.x, p.hole.y)
		pc := connectorNode(pv, p.connector, p.layer)
		pc.Ensure("connects").Add(El("connect", "connectorId", hole, "modelIndex", strconv.Itoa(board.index), "layer", parts.PerfboardLayer))
		bc := connectorNode(bv, hole, parts.PerfboardLayer)
		bc.Ensure("connects").Add(El("connect", "connectorId", p.connector, "modelIndex", strconv.Itoa(part.index), "layer", p.layer))
	}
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

// ---------- geometry of a layout ----------

// turnPlans works out which quarter turns put every pin of a part on the hole lattice, relative to
// pin 0, and which holes the part covers from there. A turn is usable when the offsets of the pins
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
		cells, legs := coverOf(bx, attach, off)
		plans = append(plans, rotPlan{deg: deg, m: m, set: set, rel: rel, off: off, box: bx, body: cells, legs: legs})
	}
	return plans, why
}

// rectCells lists the holes a box covers, in hole units (hole k is centred on k and spans k-0.5 to
// k+0.5): a hole counts when its square overlaps the box at all. Boxes that overlap by more than
// overlapEpsPx always share such a hole, so a placement never leaves two parts check_layout reports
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

// legCells lists the holes a leg runs over: the straight line from a pin to the nearest point of the
// box, sampled every tenth of a hole. A bendable leg (or a pin drawn outside its part's box) is
// part of the part on the board, so the holes under it are taken too.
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

// coverOf is the holes a part covers: the holes of its box, its pins and the legs from each pin to the
// box. pins are in the box's units, pinCells are the holes they sit in. legs counts the holes of the
// legs alone.
func coverOf(box [4]float64, pins []pt, pinCells []cell) (cells []cell, legs int) {
	body := map[cell]bool{}
	for _, c := range rectCells(box) {
		body[c] = true
	}
	for _, c := range pinCells {
		body[c] = true
	}
	lg := map[cell]bool{}
	for _, p := range pins {
		for _, c := range legCells(p, box) {
			if !body[c] {
				lg[c] = true
			}
		}
	}
	for c := range lg {
		body[c] = true
	}
	cells = make([]cell, 0, len(body))
	for c := range body {
		cells = append(cells, c)
	}
	sort.Slice(cells, func(a, b int) bool {
		if cells[a].y != cells[b].y {
			return cells[a].y < cells[b].y
		}
		return cells[a].x < cells[b].x
	})
	return cells, len(lg)
}

// index converts a scene point to hole coordinates on the board (the first hole is 0,0).
func (b *perfBoard) index(p pt) pt {
	return pt{(p[0]-b.origin[0])/holePx - 1, (p[1]-b.origin[1])/holePx - 1}
}

// scene converts hole coordinates to scene px.
func (b *perfBoard) scene(x, y float64) pt {
	return pt{b.origin[0] + holePx*(x+1), b.origin[1] + holePx*(y+1)}
}

// lattice returns the hole a scene point sits on, when it sits on one (within holeTolPx).
func (b *perfBoard) lattice(p pt) (cell, bool) {
	ix, iy := math.Round((p[0]-b.origin[0])/holePx-1), math.Round((p[1]-b.origin[1])/holePx-1)
	q := b.scene(ix, iy)
	if math.Abs(q[0]-p[0]) > holeTolPx || math.Abs(q[1]-p[1]) > holeTolPx {
		return cell{}, false
	}
	return cell{int(ix), int(iy)}, true
}

func (b *perfBoard) inside(x, y int) bool { return x >= 0 && y >= 0 && x < b.cols && y < b.rows }

// fits reports whether a movable part could take state s, given the holes covered now.
func (b *perfBoard) fits(i int, s pstate) bool {
	plan := &b.parts[i].plans[s.plan]
	for _, o := range plan.off {
		if !b.inside(s.ax+o.x, s.ay+o.y) {
			return false
		}
	}
	// the artwork box lies on the board, not only the pins. The board's drawing runs half a pitch
	// beyond its outer holes: in hole coordinates from -1 to cols (rows).
	edge := overlapEpsPx / holePx
	bx := plan.box
	if float64(s.ax)+bx[0] < -1-edge || float64(s.ay)+bx[1] < -1-edge ||
		float64(s.ax)+bx[2] > float64(b.cols)+edge || float64(s.ay)+bx[3] > float64(b.rows)+edge {
		return false
	}
	for _, o := range plan.body {
		x, y := s.ax+o.x, s.ay+o.y
		if b.inside(x, y) && b.owner[y*b.cols+x] != -1 {
			return false
		}
	}
	return true
}

// coverPlan marks the holes a movable part covers in state s as its own, or with release frees them.
func (b *perfBoard) coverPlan(i int, s pstate, release bool) {
	plan := &b.parts[i].plans[s.plan]
	for _, o := range plan.body {
		x, y := s.ax+o.x, s.ay+o.y
		if !b.inside(x, y) {
			continue
		}
		k := y*b.cols + x
		if release {
			if b.owner[k] == i {
				b.owner[k] = -1
			}
		} else {
			b.owner[k] = i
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

// pointOf is where pin k of part i is in the layout, in hole coordinates. ok is false when the part
// is not in the layout (the greedy start has not decided on it yet).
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
	total     float64
}

// cost sums the minimum spanning trees of the nets, the crossings between edges of different nets
// (straight segments between the ends of the tree's edges), the size of the used area and the holes
// under bendable legs.
func (b *perfBoard) cost() layoutCost {
	var c layoutCost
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
	for n, net := range b.nets {
		var pts []pt
		for _, e := range net {
			if q, ok := b.pointOf(e.part, e.pin); ok {
				pts = append(pts, q)
			}
		}
		if len(pts) < 2 {
			continue
		}
		c.mst += primMST(pts, func(a, z pt) { b.edges = append(b.edges, pedge{a, z, n}) })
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
	c.total = c.mst + crossWeight*float64(c.crossings) + spanWeight*(c.w+c.h) + legWeight*float64(c.legs)
	return c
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
		return float64(b.cols-1) / 2, float64(b.rows-1) / 2
	}
	return sx / float64(n), sy / float64(n)
}

// greedy places the movable parts one at a time, each where it costs least given the ones before it
// (order: most connected first). A part with no free place is left to stay where it is.
func (b *perfBoard) greedy(order []int) {
	cx0, cy0 := float64(b.cols-1)/2, float64(b.rows-1)/2
	for _, i := range order {
		b.st[i] = pstate{mode: modeOut}
	}
	for _, i := range order {
		p := b.parts[i]
		cx, cy := b.partnersCentre(i)
		found, bestS, bestScore := false, pstate{}, math.Inf(1)
		ix, iy := int(math.Round(cx)), int(math.Round(cy))
		for r := greedyStart; ; r *= 2 {
			for ay := max(iy-r, 0); ay <= min(iy+r, b.rows-1); ay++ {
				for ax := max(ix-r, 0); ax <= min(ix+r, b.cols-1); ax++ {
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
			if found || r >= max(b.cols, b.rows) {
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
			s.ax, s.ay = rng.Intn(b.cols), rng.Intn(b.rows)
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

// ---------- the operation ----------

// PlaceOnPerfboard finds holes for the pins of the parts: a turn for each part and the hole of its
// pin 0, so that every pin sits in a hole, no two parts share a hole and no part covers a hole that
// another part covers. Among those layouts it keeps the cheapest: the wire length (minimum spanning
// trees of the nets, in holes), the crossings between nets and the size of the used area. With Apply
// the parts are moved, turned and plugged in; otherwise nothing changes.
func (s *Sketch) PlaceOnPerfboard(res Resolver, o PerfboardOptions) (PerfboardResult, error) {
	if res == nil {
		return PerfboardResult{}, errors.New("no parts library")
	}
	bi, cols, rows, err := s.chooseBoard(o.Board)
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
	e := s.editor(res)
	_, _, bm, ok := e.placed(bi, parts.Breadboard)
	if !ok {
		return PerfboardResult{}, fmt.Errorf("%s is not in the breadboard view", bi.title)
	}
	if bm[0] != 1 || bm[1] != 0 || bm[2] != 0 || bm[3] != 1 {
		return PerfboardResult{}, fmt.Errorf("%s is turned: turn it back to 0 degrees first, its holes are laid out on the sketch's grid", bi.title)
	}
	b := &perfBoard{cols: cols, rows: rows, origin: pt{bm[4], bm[5]}}
	b.owner = make([]int, cols*rows)
	for k := range b.owner {
		b.owner[k] = -1
	}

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
	for _, t := range append(append([]string(nil), o.Parts...), o.Fixed...) {
		if !hasPart(b.parts, t) {
			return PerfboardResult{}, fmt.Errorf("%s is not in the breadboard view", t)
		}
	}

	// where each part is now, and which parts the search may move
	for _, p := range b.parts {
		p.curIdx = make([]pt, len(p.pins))
		p.onGrid = len(p.pins) > 0
		for k, q := range p.curPts {
			p.curIdx[k] = b.index(q)
			if _, ok := b.lattice(q); !ok {
				p.onGrid = false
			}
		}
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
			p.cover = b.coverNow(p)
			if !p.movable {
				b.markCells(p.cover, -2)
			}
		}
	}
	b.nets = b.netsOf(s.nets(res, s.byIndex()))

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
		Board: bi.title, Size: parts.PerfboardSizeString(cols, rows), Applied: o.Apply,
		Before: perfNumbers(before), After: perfNumbers(after),
		Placed: []PerfboardPlacement{}, Skipped: []PerfboardSkip{},
	}
	moves, plugs := b.report(&out)
	if o.Apply {
		if err := s.applyPerfboard(res, bi, moves, plugs); err != nil {
			return PerfboardResult{}, err
		}
	}
	for _, p := range plugs {
		out.Plugged += len(p.pins)
	}
	return out, nil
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

func perfNumbers(c layoutCost) PerfboardNumbers {
	return PerfboardNumbers{
		MSTMM:      round2(c.mst * parts.PerfboardPitchMM),
		Crossings:  c.crossings,
		WidthHoles: int(math.Ceil(c.w - 1e-9)),
		HeightHole: int(math.Ceil(c.h - 1e-9)),
		Cost:       round2(c.total),
	}
}

// perfPartOf reads a part's artwork, its pins and where it is in the breadboard view now.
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
			p.pins = append(p.pins, pinSite{connector: c.ID, name: name, layer: pins[0].Layer, lx: sp.lx, ly: sp.ly})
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

// turnDeg is the clockwise turn of a transform in degrees, 0 to 360, to 0.1.
func turnDeg(t aff) float64 {
	d := math.Mod(math.Atan2(t[1], t[0])*180/math.Pi+360, 360)
	return math.Round(d*10) / 10
}

// coverNow is the holes a part covers where it is: its box, its pins and the legs between them.
// It also sets how many holes its legs take (legNow).
func (b *perfBoard) coverNow(p *perfPart) []cell {
	box := aabb(p.curM, 0, 0, p.w, p.h)
	bx := [4]float64{(box.x0-b.origin[0])/holePx - 1, (box.y0-b.origin[1])/holePx - 1,
		(box.x1-b.origin[0])/holePx - 1, (box.y1-b.origin[1])/holePx - 1}
	pinCells := make([]cell, len(p.curIdx))
	for k, q := range p.curIdx {
		pinCells[k] = cell{int(math.Round(q[0])), int(math.Round(q[1]))}
	}
	cells, legs := coverOf(bx, p.curIdx, pinCells)
	p.legNow = legs
	return cells
}

// markCells gives holes to an owner (-2: a part that stays).
func (b *perfBoard) markCells(cells []cell, owner int) {
	for _, c := range cells {
		if b.inside(c.x, c.y) {
			b.owner[c.y*b.cols+c.x] = owner
		}
	}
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

// holesOf is the hole each pin of a part sits in, for a movable part in state s.
func (b *perfBoard) holesOf(i int, s pstate) []cell {
	p := b.parts[i]
	out := make([]cell, len(p.pins))
	for k := range p.pins {
		o := p.plans[s.plan].off[k]
		out[k] = cell{s.ax + o.x, s.ay + o.y}
	}
	return out
}

// report says where every part went and what was skipped, and gathers what applying the layout has to
// do: the parts to move and the pins to plug in (the placed parts, and fixed parts that sit on holes).
func (b *perfBoard) report(out *PerfboardResult) ([]perfMove, []perfPlug) {
	var moves []perfMove
	var plugs []perfPlug
	for i, p := range b.parts {
		if p.fixed {
			out.Fixed = append(out.Fixed, p.title)
			if !p.onGrid {
				out.Notes = append(out.Notes, fmt.Sprintf("fixed part %s is not on the hole grid: its pins are not plugged in and its place is not kept free", p.title))
			} else if !b.allInside(p) {
				out.Notes = append(out.Notes, fmt.Sprintf("fixed part %s has pins outside the board", p.title))
			} else {
				plugs = append(plugs, perfPlug{p.in, b.plugsFor(p, b.curHoles(p))})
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
		origin := b.scene(float64(st.ax), float64(st.ay))
		tl := pt{origin[0] - plan.rel[0][0], origin[1] - plan.rel[0][1]}
		holes := map[string]string{}
		holesHere := b.holesOf(i, st)
		for k, sp := range p.pins {
			holes[sp.name] = fmt.Sprintf("%d.%d", holesHere[k].x, holesHere[k].y)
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
		for _, c := range p.cover {
			if b.inside(c.x, c.y) && b.owner[c.y*b.cols+c.x] >= 0 {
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
		side := int(math.Ceil(math.Sqrt(float64(need) * 1.6)))
		side = min(max(side, maxSide+2, b.cols, b.rows), parts.PerfboardMaxSize)
		out.Notes = append(out.Notes, fmt.Sprintf("the board (%s) has no room for every part: a %s board (%d by %d holes) would hold them",
			parts.PerfboardSizeString(b.cols, b.rows), parts.PerfboardSizeString(side, side), side, side))
	}
	if len(out.Placed) == 0 && len(out.Skipped) == 0 {
		out.Notes = append(out.Notes, "nothing to place: no part in the breadboard view other than boards")
	}
	sort.SliceStable(out.Placed, func(x, y int) bool { return out.Placed[x].Part < out.Placed[y].Part })
	sort.SliceStable(out.Skipped, func(x, y int) bool { return out.Skipped[x].Part < out.Skipped[y].Part })
	return moves, plugs
}

// curHoles is the hole each pin of a part on the grid is in now.
func (b *perfBoard) curHoles(p *perfPart) []cell {
	out := make([]cell, len(p.pins))
	for k, q := range p.curIdx {
		out[k] = cell{int(math.Round(q[0])), int(math.Round(q[1]))}
	}
	return out
}

// plugsFor pairs each pin of a part with the hole it goes into.
func (b *perfBoard) plugsFor(p *perfPart, holes []cell) []plug {
	out := make([]plug, len(p.pins))
	for k, sp := range p.pins {
		out[k] = plug{sp.connector, sp.layer, holes[k]}
	}
	return out
}

// allInside reports whether every pin of a part on the grid sits on a hole of the board.
func (b *perfBoard) allInside(p *perfPart) bool {
	for _, c := range b.curHoles(p) {
		if !b.inside(c.x, c.y) {
			return false
		}
	}
	return true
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
