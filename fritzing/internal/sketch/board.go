package sketch

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// A board is a part whose holes a placement can use. A perfboard has one hole per connector, each in
// a group of its own. A breadboard (any part with buses: full, half, mini) has holes joined by its
// buses (a strip of five, a rail); a hole held by a pin is joined to its whole group.

type boardKind int

const (
	kindPerfboard  boardKind = iota // one hole per group
	kindBreadboard                  // holes joined by the board's buses
)

// Rail polarity, by the bus the rail is in. The convention, not read from the artwork: X and Z are
// supply rails (the inner rail of the top pair and the outer rail of the bottom pair, as Fritzing's
// breadboard colours them), W and Y are ground. Every rail has one polarity, and a supply or ground
// net only uses the rails of its own.
const (
	polSupply = 1
	polGround = 2
)

// railPolarity is the polarity of a rail by its bus letter (W, X, Y or Z).
func railPolarity(letter string) int {
	if letter == "X" || letter == "Z" {
		return polSupply
	}
	return polGround
}

// boardHole is a hole: a connector of the board that has breadboard artwork.
type boardHole struct {
	id    string // the connector id: what a pin is plugged into
	name  string // what the result calls it: "column.row" on a perfboard, the connector id otherwise
	layer string // the layer a pin plugs in on
	c     cell   // lattice cell: the hole's position in units of the hole pitch, from the top-left hole (0, 0)
	group int    // the bus it is in; a perfboard hole is its own group
}

// boardModel is a board read from its artwork.
type boardModel struct {
	kind   boardKind
	inst   inst
	holes  []boardHole
	at     map[cell]int // lattice cell -> hole index
	groups [][]int      // group -> its holes
	gpts   [][]pt       // group -> its holes' cells as float points (for distances)
	rail   []bool       // group is a power rail (W, X, Y or Z holes of a breadboard)
	pol    []int        // the rail's polarity (polSupply or polGround); 0 for a strip
	// railOf lists the rail groups of each polarity (index polSupply or polGround)
	railOf [3][]int
	ref    pt         // scene px of cell (0, 0)
	edge   [4]float64 // the board's artwork in cell units: x0, y0, x1, y1
	minC   cell       // bounds of the holes' cells
	maxC   cell
	cols   int // perfboard size (columns and rows), 0 on a breadboard
	rows   int
	// offLattice counts the connectors with artwork that are not on the board's lattice (and so are not holes)
	offLattice int
}

// holeIndex is the hole at a lattice cell, when there is one.
func (m *boardModel) holeIndex(c cell) (int, bool) {
	h, ok := m.at[c]
	return h, ok
}

// railGroup reports whether a hole sits on a power rail.
func (m *boardModel) railHole(h int) bool { return m.rail[m.holes[h].group] }

// sceneOf converts a point in cell units to scene px.
func (m *boardModel) sceneOf(x, y float64) pt {
	return pt{m.ref[0] + holePx*x, m.ref[1] + holePx*y}
}

// boardKindOf says whether a part is a board the placement works on, and which kind. A perfboard is
// recognised by its module id; a breadboard is any base part whose FZP has buses.
func boardKindOf(e *editor, i inst) (boardKind, bool) {
	if i.isWire {
		return 0, false
	}
	if parts.IsPerfboardID(i.module) {
		return kindPerfboard, true
	}
	if !isBase(i.module, i.title) || strings.Contains(strings.ToLower(i.module), "stripboard") {
		return 0, false
	}
	if f, _, err := e.fzp(i.module); err == nil && len(f.Buses) > 0 {
		return kindBreadboard, true
	}
	return 0, false
}

// readBoard reads a board's holes from its artwork (through its transform, which must be the identity
// for the lattice to mean anything). A connector without breadboard artwork is not a hole, and nor is
// one that sits off the 0.1 in lattice of the board.
func readBoard(e *editor, bi inst, kind boardKind) (*boardModel, error) {
	f, _, err := e.fzp(bi.module)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id, layer string
		p         pt
	}
	var cs []cand
	for k := range f.Connectors {
		c := &f.Connectors[k]
		pins := c.Pins(parts.Breadboard)
		if len(pins) == 0 {
			continue
		}
		p, err := e.pin(bi, parts.Breadboard, c.ID, pins[0].Layer)
		if err != nil {
			continue // no artwork element for this connector
		}
		cs = append(cs, cand{c.ID, pins[0].Layer, pt{p.x, p.y}})
	}
	if len(cs) == 0 {
		return nil, fmt.Errorf("%s has no holes in its breadboard artwork", bi.title)
	}
	// the lattice is the phase most holes share (a rail may sit off it, as on some half breadboards);
	// its top-left hole is cell (0, 0)
	phase := func(p pt) [2]int { return [2]int{int(math.Round(p[0]*2)) % 18, int(math.Round(p[1]*2)) % 18} }
	count := map[[2]int]int{}
	for _, c := range cs {
		count[phase(c.p)]++
	}
	var best [2]int
	for k, n := range count {
		if n > count[best] || n == count[best] && (k[1] < best[1] || k[1] == best[1] && k[0] < best[0]) {
			best = k
		}
	}
	ref := pt{}
	found := false
	for _, c := range cs {
		if phase(c.p) != best {
			continue
		}
		if !found || c.p[1] < ref[1] || c.p[1] == ref[1] && c.p[0] < ref[0] {
			ref, found = c.p, true
		}
	}
	m := &boardModel{kind: kind, inst: bi, ref: ref, at: map[cell]int{}}
	byID := map[string]int{}
	for _, c := range cs {
		cx, cy := math.Round((c.p[0]-ref[0])/holePx), math.Round((c.p[1]-ref[1])/holePx)
		if math.Abs(ref[0]+cx*holePx-c.p[0]) > holeTolPx || math.Abs(ref[1]+cy*holePx-c.p[1]) > holeTolPx {
			m.offLattice++ // off the lattice (a rail on some half breadboards)
			continue
		}
		k := cell{int(cx), int(cy)}
		if _, dup := m.at[k]; dup {
			continue
		}
		name := c.id
		if kind == kindPerfboard {
			if jx, iy, ok := parts.PerfboardHoleFromConnector(c.id); ok {
				name = fmt.Sprintf("%d.%d", jx, iy)
			}
		}
		m.at[k] = len(m.holes)
		byID[c.id] = len(m.holes)
		m.holes = append(m.holes, boardHole{id: c.id, name: name, layer: c.layer, c: k, group: -1})
	}
	if len(m.holes) == 0 {
		return nil, fmt.Errorf("%s has no holes on the 0.1 in grid", bi.title)
	}
	// groups: union the holes of each bus
	parent := make([]int, len(m.holes))
	for k := range parent {
		parent[k] = k
	}
	var find func(k int) int
	find = func(k int) int {
		if parent[k] != k {
			parent[k] = find(parent[k])
		}
		return parent[k]
	}
	for _, bus := range f.Buses {
		first := -1
		for _, mem := range bus.Members {
			h, ok := byID[mem.ConnectorID]
			if !ok {
				continue
			}
			if first < 0 {
				first = h
			} else {
				parent[find(h)] = find(first)
			}
		}
	}
	gid := map[int]int{}
	for h := range m.holes {
		r := find(h)
		g, ok := gid[r]
		if !ok {
			g = len(m.groups)
			gid[r] = g
			m.groups = append(m.groups, nil)
			m.gpts = append(m.gpts, nil)
			m.rail = append(m.rail, false)
			m.pol = append(m.pol, 0)
		}
		m.holes[h].group = g
		m.groups[g] = append(m.groups[g], h)
		m.gpts[g] = append(m.gpts[g], pt{float64(m.holes[h].c.x), float64(m.holes[h].c.y)})
		if kind == kindBreadboard && strings.ContainsAny(m.holes[h].id[:1], "WXYZ") {
			m.rail[g] = true
			m.pol[g] = railPolarity(m.holes[h].id[:1])
		}
	}
	for g := range m.groups {
		if m.rail[g] {
			m.railOf[m.pol[g]] = append(m.railOf[m.pol[g]], g)
		}
	}
	first := true
	for _, h := range m.holes {
		if first {
			m.minC, m.maxC = h.c, h.c
			first = false
		}
		m.minC = cell{min(m.minC.x, h.c.x), min(m.minC.y, h.c.y)}
		m.maxC = cell{max(m.maxC.x, h.c.x), max(m.maxC.y, h.c.y)}
	}
	if kind == kindPerfboard {
		m.cols, m.rows, _ = parts.PerfboardSize(bi.module)
	}
	inf, _, mtx, ok := e.placed(bi, parts.Breadboard)
	if !ok || inf == nil {
		return nil, fmt.Errorf("%s is not in the breadboard view", bi.title)
	}
	box := aabb(mtx, 0, 0, inf.W, inf.H)
	m.edge = [4]float64{(box.x0 - ref[0]) / holePx, (box.y0 - ref[1]) / holePx, (box.x1 - ref[0]) / holePx, (box.y1 - ref[1]) / holePx}
	return m, nil
}

// boardsOf lists the boards of a kind in the sketch.
func (s *Sketch) boardsOf(e *editor, kind boardKind) []inst {
	var out []inst
	for _, i := range s.all() {
		if k, ok := boardKindOf(e, i); ok && k == kind {
			out = append(out, i)
		}
	}
	return out
}

// chooseBoard finds the board to place on: the named one, or the only one of the kind in the sketch.
func (s *Sketch) chooseBoard(e *editor, name string, kind boardKind) (inst, error) {
	label := map[boardKind]string{kindPerfboard: "perfboard", kindBreadboard: "breadboard"}[kind]
	if name != "" {
		i, err := s.find(name)
		if err != nil {
			return inst{}, err
		}
		if strings.Contains(strings.ToLower(i.module), "stripboard") {
			return inst{}, fmt.Errorf("%s is a stripboard: its strips join holes, which the placement does not model; place its parts with move_part and connect them", i.title)
		}
		k, ok := boardKindOf(e, i)
		if !ok {
			return inst{}, fmt.Errorf("%s is not a perfboard or breadboard", name)
		}
		if k != kind {
			other := map[boardKind]string{kindPerfboard: "place_on_breadboard", kindBreadboard: "place_on_perfboard"}[kind]
			return inst{}, fmt.Errorf("%s is a %s: use %s for it", i.title, map[boardKind]string{kindPerfboard: "perfboard", kindBreadboard: "breadboard"}[k], other)
		}
		return i, nil
	}
	boards := s.boardsOf(e, kind)
	switch len(boards) {
	case 0:
		for _, i := range s.all() {
			if !i.isWire && strings.Contains(strings.ToLower(i.module), "stripboard") {
				return inst{}, fmt.Errorf("the sketch has no %s; %s is a stripboard, which the placement does not model", label, i.title)
			}
		}
		if kind == kindPerfboard {
			return inst{}, errors.New("the sketch has no perfboard: add one with add_part (module 30.20PerfboardModuleID; properties {\"size\": \"12.8\"} for 12 columns by 8 rows)")
		}
		return inst{}, errors.New("the sketch has no breadboard: add one with add_part (module BreadboardModuleID, HalfBreadboardModuleID or MiniBreadboardModuleID)")
	case 1:
		return boards[0], nil
	}
	var names []string
	for _, b := range boards {
		names = append(names, b.title)
	}
	return inst{}, fmt.Errorf("the sketch has %d %ss (%s): name one with board", len(boards), label, strings.Join(names, ", "))
}

// jumperColour is the colour of a jumper wire by its net: black for ground, red for supply, and for a
// signal the n-th colour of a palette (n counts the signal nets drawn so far).
func jumperColour(pol, n int) string {
	switch pol {
	case polGround:
		return "#1f1f1f"
	case polSupply:
		return "#d62b2b"
	}
	palette := []string{"#f2c600", "#2a9d4b", "#2f6fd6", "#e07020", "#7b4fb0", "#8a5a2b", "#e8e8e8"}
	return palette[n%len(palette)]
}
