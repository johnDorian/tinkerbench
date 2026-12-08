package sketch

import (
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// The library's breadboards: the holes are read from the artwork and grouped by the buses. Counts and
// lattice relations are checked against what the boards are (a half board has 30 columns of strips in
// two halves, a full board twice that), so a wrong reading shows up here.
func TestLibraryBreadboardHoles(t *testing.T) {
	cat := catalog(t)
	cases := []struct {
		module       string
		holes, rails int
		groups       int
	}{
		{"HalfBreadboardModuleID", 420, 4, 68},
		{"BreadboardModuleID", 840, 8, 136},
		{"MiniBreadboardModuleID", 170, 0, 34},
	}
	for _, c := range cases {
		s, err := Parse(project.Template)
		if err != nil {
			t.Fatal(err)
		}
		title, err := s.AddPart(cat, c.module, AddOptions{Title: "BB", Position: map[string]XY{parts.Breadboard: {X: 0, Y: 0}}})
		if err != nil {
			t.Fatal(err)
		}
		e := s.editor(cat)
		bi, err := s.find(title)
		if err != nil {
			t.Fatal(err)
		}
		m, err := readBoard(e, bi, kindBreadboard)
		if err != nil {
			t.Fatalf("%s: %v", c.module, err)
		}
		if len(m.holes) != c.holes {
			t.Errorf("%s: %d holes, want %d (off the lattice: %d)", c.module, len(m.holes), c.holes, m.offLattice)
		}
		if len(m.groups) != c.groups {
			t.Errorf("%s: %d groups, want %d", c.module, len(m.groups), c.groups)
		}
		rails := 0
		for _, r := range m.rail {
			if r {
				rails++
			}
		}
		if rails != c.rails {
			t.Errorf("%s: %d rail groups, want %d", c.module, rails, c.rails)
		}
		// every strip is five holes of one column in one half; a rail is a whole row
		for g, hs := range m.groups {
			if m.rail[g] {
				continue
			}
			if len(hs) != 5 {
				t.Errorf("%s: strip %d has %d holes", c.module, g, len(hs))
			}
		}
		// within a strip the holes are one pitch apart; the two halves are separated by the gap (three pitches
		// between E and F), which is how a DIP straddles it
		byID := map[string]boardHole{}
		for _, h := range m.holes {
			byID[h.id] = h
		}
		checked := 0
		for id, h := range byID {
			if len(id) < 2 || id[0] != 'A' {
				continue
			}
			num := id[1:]
			if e1, ok := byID["E"+num]; ok && checked < 3 {
				if e1.c.y-h.c.y != 4 || e1.c.x != h.c.x || m.groups[e1.group] == nil || h.group != e1.group {
					t.Errorf("%s: A%s at %v and E%s at %v: not one strip four pitches apart", c.module, num, h.c, num, e1.c)
				}
				if f1, ok := byID["F"+num]; ok {
					if f1.c.y-e1.c.y != 3 || f1.group == e1.group {
						t.Errorf("%s: E%s at %v and F%s at %v: not across the gap", c.module, num, e1.c, num, f1.c)
					}
				}
				checked++
			}
		}
		if checked == 0 {
			t.Errorf("%s: no A/E holes to check the strip geometry on", c.module)
		}
	}
}

// Placing parts on the library's half breadboard: the layout has no short by the nets the sketch
// reports, no parts overlap, and every pin is in a hole.
func TestLibraryBreadboardPlacementNoShorts(t *testing.T) {
	cat := catalog(t)
	s, err := Parse(project.Template)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPart(cat, "HalfBreadboardModuleID", AddOptions{Title: "BB", Position: map[string]XY{parts.Breadboard: {X: 0, Y: 0}}}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"R1", "R2", "R3"} {
		if _, err := s.AddPart(cat, "ResistorModuleID", AddOptions{Title: r, Position: map[string]XY{parts.Breadboard: {X: 200, Y: 200}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddPart(cat, "5mmColorLEDModuleID", AddOptions{Title: "LED1", Position: map[string]XY{parts.Breadboard: {X: 300, Y: 100}}}); err != nil {
		t.Fatal(err)
	}
	for _, w := range [][4]string{{"R1", "connector1", "LED1", "connector1"}, {"LED1", "connector0", "R2", "connector0"}, {"R2", "connector1", "R3", "connector0"}, {"R3", "connector1", "R1", "connector0"}} {
		if _, err := s.Connect(cat, parts.Breadboard, Endpoint{w[0], w[1]}, Endpoint{w[2], w[3]}, ConnectOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	before := s.nets(cat, s.byIndex())
	res, err := s.PlaceOnBreadboard(cat, PerfboardOptions{Board: "BB", Apply: true, Wires: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("half breadboard: placed %d, skipped %+v, jumpers %d (wires drawn %d), cost %.1f -> %.1f, notes %v",
		len(res.Placed), res.Skipped, len(res.Jumpers), res.WiresDrawn, res.Before.Cost, res.After.Cost, res.Notes)
	if len(res.Placed) != 4 {
		t.Fatalf("placed %d of 4: skipped %+v", len(res.Placed), res.Skipped)
	}
	for _, pl := range res.Placed {
		if len(pl.Holes) == 0 {
			t.Errorf("%s: no holes", pl.Part)
		}
	}
	noShorts(t, s, cat, before, "BB")
	for _, is := range s.CheckLayout(cat, parts.Breadboard).Issues {
		if is.Kind == "parts-overlap" || is.Kind == "pin-contact" {
			t.Errorf("after placing: %s %s: %s", is.Level, is.Kind, is.Text)
		}
	}
}
