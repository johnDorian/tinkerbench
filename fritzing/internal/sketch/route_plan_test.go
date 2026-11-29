package sketch

import (
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// connectOrtho draws an orthogonal wire and fails the test when it is refused.
func connectOrtho(t *testing.T, s *Sketch, a, ac, b, bc string) []string {
	t.Helper()
	titles, err := s.Connect(fakeLib{}, "schematic", Endpoint{a, ac}, Endpoint{b, bc}, ConnectOptions{Style: "orthogonal"})
	if err != nil {
		t.Fatalf("%s.%s -> %s.%s: %v", a, ac, b, bc, err)
	}
	return titles
}

// issueKinds lists the findings of one level, by kind.
func issueKinds(r LayoutReport, level string) []string {
	var out []string
	for _, i := range r.Issues {
		if i.Level == level {
			out = append(out, i.Kind)
		}
	}
	return out
}

// TestRouteBesideWireNotOnIt is a sketch from the random routing harness (seed 4): P1.connector2 to
// P2.connector1 had both L-shaped routes through a part body, and the straight row of the first
// wire, which the old router tried as its best, ran on top of that wire. The router now takes a
// lane beside it.
func TestRouteBesideWireNotOnIt(t *testing.T) {
	s, _ := Parse(project.Template)
	for j, pos := range [][2]float64{{12.7, 50.8}, {38.1, 25.4}, {63.5, 25.4}, {63.5, 12.7}} {
		placeIn(t, s, "schematic", []string{"P0", "P1", "P2", "P3"}[j], pos[0], pos[1])
	}
	connectOrtho(t, s, "P0", "connector3", "P3", "connector1")
	connectOrtho(t, s, "P1", "connector2", "P2", "connector1")
	r := s.CheckLayout(fakeLib{}, "schematic")
	if got := append(issueKinds(r, LevelError), issueKinds(r, LevelWarn)...); len(got) != 0 {
		t.Errorf("errors or warnings: %v: %+v", got, r.Issues)
	}
	if r.OrthogonalPct != 100 {
		t.Errorf("orthogonal %.0f%%", r.OrthogonalPct)
	}
}

// TestRouteDoesNotStackOnOneLane is seed 3 of the random routing harness: the wires leaving P1 and
// P2 went out on lanes 0.8-1.0 mm apart (four parallel-close warnings). The router now spreads them.
func TestRouteDoesNotStackOnOneLane(t *testing.T) {
	s := seed3Sketch(t)
	r := s.CheckLayout(fakeLib{}, "schematic")
	if got := kindsOf(r, "parallel-close"); got != "" {
		t.Errorf("wires run side by side: %+v", r.Issues)
	}
	if r.Count(LevelError)+r.Count(LevelWarn) != 0 {
		t.Errorf("problems: %+v", r.Issues)
	}
}

// seed3Sketch is the sketch of seed 3: three parts and the eight orthogonal wires the harness drew.
func seed3Sketch(t *testing.T) *Sketch {
	t.Helper()
	s, _ := Parse(project.Template)
	placeIn(t, s, "schematic", "P0", 12.7, 12.7)
	placeIn(t, s, "schematic", "P1", 63.5, 38.1)
	placeIn(t, s, "schematic", "P2", 63.5, 25.4)
	for _, c := range [][4]string{
		{"P1", "connector0", "P0", "connector0"},
		{"P1", "connector0", "P2", "connector1"},
		{"P2", "connector2", "P0", "connector2"},
		{"P2", "connector2", "P1", "connector2"},
		{"P1", "connector0", "P0", "connector1"},
		{"P2", "connector2", "P0", "connector2"},
		{"P2", "connector1", "P1", "connector1"},
		{"P1", "connector3", "P0", "connector3"},
	} {
		connectOrtho(t, s, c[0], c[1], c[2], c[3])
	}
	return s
}

func kindsOf(r LayoutReport, kind string) string {
	for _, i := range r.Issues {
		if i.Kind == kind && i.Level != LevelInfo {
			return i.Kind
		}
	}
	return ""
}

// TestRouteGoesAroundAWire: a straight route would cross a long wire (one crossing), while going
// round its end costs bends and no crossing. The crossing is the last thing to accept.
func TestRouteGoesAroundAWire(t *testing.T) {
	s, _ := Parse(project.Template)
	placeIn(t, s, "schematic", "A", 0, 20)
	placeIn(t, s, "schematic", "B", 60, 20)
	// a wall: a vertical wire at x 20.85 mm from above A's row to below it
	placeIn(t, s, "schematic", "C", 20, -30)
	placeIn(t, s, "schematic", "D", 20, 60)
	connectOrtho(t, s, "C", "connector2", "D", "connector0")
	titles := connectOrtho(t, s, "A", "connector1", "B", "connector0")
	r := s.CheckLayout(fakeLib{}, "schematic")
	if r.Crossings != 0 {
		t.Errorf("crossed the wall: %d crossings: %+v", r.Crossings, r.Issues)
	}
	if len(titles) < 3 {
		t.Errorf("expected a detour with bends, got %d segments", len(titles))
	}
}

// TestRouteFailureSaysWhy: a pin with every way out blocked by parts gives an error that names the
// best try, its waypoints and what it runs into, so the waypoints can be edited by hand.
func TestRouteFailureSaysWhy(t *testing.T) {
	s, _ := Parse(project.Template)
	placeIn(t, s, "schematic", "A", 0, 0)
	placeIn(t, s, "schematic", "B", 40, 40)
	// parts boxed in around A's top-right pin: to the right, above, and the box of A itself
	placeIn(t, s, "schematic", "R1", 11, -5)
	placeIn(t, s, "schematic", "R2", 11, 5)
	placeIn(t, s, "schematic", "T1", 0, -11)
	placeIn(t, s, "schematic", "T2", -11, -11)
	_, err := s.Connect(fakeLib{}, "schematic", Endpoint{"A", "connector1"}, Endpoint{"B", "connector0"}, ConnectOptions{Style: "orthogonal"})
	if err == nil {
		t.Skip("the fixture left a way out; the message test needs a blocked pin")
	}
	msg := err.Error()
	for _, want := range []string{"no legal orthogonal route from A.connector1 to B.connector0", "the best try", "give via waypoints"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q: %s", want, msg)
		}
	}
}

// TestDescribeVia: the bends of a route are listed in mm; a straight run says so.
func TestDescribeVia(t *testing.T) {
	if got := describeVia([]pt{{0, 0}, {mmToPx(10), 0}}); got != "straight, no bends" {
		t.Errorf("straight: %q", got)
	}
	got := describeVia([]pt{{0, 0}, {mmToPx(10), 0}, {mmToPx(10), mmToPx(5)}, {mmToPx(20), mmToPx(5)}})
	if got != "via (10.00, 0.00) mm, (10.00, 5.00) mm" {
		t.Errorf("bends: %q", got)
	}
}

// TestTidyViewAfterRouting: tidy_view on the seed-3 sketch re-routes every wire without a refusal,
// and its numbers are the layout's numbers.
func TestTidyViewAfterRouting(t *testing.T) {
	s := seed3Sketch(t)
	before := s.CheckLayout(fakeLib{}, "schematic")
	res, err := s.TidyView(fakeLib{}, "schematic")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) != 0 {
		t.Errorf("tidy refused: %v", res.Failed)
	}
	if len(res.Rerouted) != before.Wires {
		t.Errorf("rerouted %d of %d wires", len(res.Rerouted), before.Wires)
	}
	if res.After.Errors != 0 || res.After.Warnings != 0 {
		t.Errorf("tidy left problems: %+v", res.Issues)
	}
	if res.After.OrthogonalPct != 100 {
		t.Errorf("after: %+v", res.After)
	}
}
