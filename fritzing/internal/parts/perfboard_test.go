package parts

import (
	"strings"
	"testing"
)

func TestPerfboardIDsAndSizes(t *testing.T) {
	if c, r, ok := PerfboardSize("12.8PerfboardModuleID"); !ok || c != 12 || r != 8 {
		t.Errorf("12.8 read as %d %d %v", c, r, ok)
	}
	for _, id := range []string{"4.8PerfboardModuleID", "200.8PerfboardModuleID", "PerfboardModuleID", "15.20Stripboard2ModuleID"} {
		if _, _, ok := PerfboardSize(id); ok {
			t.Errorf("%s read as a perfboard", id)
		}
	}
	if !IsPerfboardID("200.8PerfboardModuleID") {
		t.Error("an out-of-range perfboard id is not recognised as one (so it can be refused with a reason)")
	}
	if got := PerfboardModuleID(30, 20); got != "30.20PerfboardModuleID" {
		t.Errorf("module id %q", got)
	}
	for _, s := range []string{"12.8", " 12.8 "} {
		if c, r, err := ParsePerfboardSize(s); err != nil || c != 12 || r != 8 {
			t.Errorf("size %q: %d %d %v", s, c, r, err)
		}
	}
	if _, _, err := ParsePerfboardSize("12x8"); err == nil {
		t.Error("12x8 accepted")
	}
}

func TestPerfboardHoleConnectors(t *testing.T) {
	for _, c := range []struct {
		id     string
		jx, iy int
	}{{"connector0", 0, 0}, {"connector1002", 2, 1}, {"connector38999", 999, 38}} {
		jx, iy, ok := PerfboardHoleFromConnector(c.id)
		if !ok || jx != c.jx || iy != c.iy {
			t.Errorf("%s -> %d %d %v", c.id, jx, iy, ok)
		}
		if back := PerfboardHoleConnector(jx, iy); back != c.id {
			t.Errorf("%d %d -> %s, want %s", jx, iy, back, c.id)
		}
	}
	if _, _, ok := PerfboardHoleFromConnector("pin3"); ok {
		t.Error("pin3 read as a hole")
	}
}

func TestPerfboardFZPAndSVG(t *testing.T) {
	f, ok := PerfboardFZP(5, 6)
	if !ok || f.ModuleID != "5.6PerfboardModuleID" || len(f.Connectors) != 30 {
		t.Fatalf("fzp: %+v %v", f, ok)
	}
	if f.Layer("breadboard") != PerfboardLayer || f.Layer("schematic") != "" || f.Layer("pcb") != "" {
		t.Errorf("views: %q %q %q", f.Layer("breadboard"), f.Layer("schematic"), f.Layer("pcb"))
	}
	if f.Image("breadboard") != "breadboard/5.6perfboard.svg" {
		t.Errorf("image %q", f.Image("breadboard"))
	}
	c, err := f.Connector("1.5")
	if err != nil || c.ID != "connector5001" || c.Name != "1.5" {
		t.Errorf("hole 1.5: %+v %v", c, err)
	}
	if _, ok := PerfboardFZP(4, 6); ok {
		t.Error("a 4-column board accepted")
	}
	svg, ok := PerfboardSVG(5, 6)
	if !ok {
		t.Fatal("no svg")
	}
	s := string(svg)
	if n := strings.Count(s, "<circle"); n != 30 {
		t.Errorf("%d holes drawn, want 30", n)
	}
	if !strings.Contains(s, `id="connector5001pin"`) || !strings.Contains(s, `connectorname="1.5"`) {
		t.Error("hole 1.5 not named in the artwork")
	}
	if !strings.Contains(s, `viewBox="0 0 600 700"`) || !strings.Contains(s, `width="0.6in" height="0.7in"`) {
		t.Errorf("size of the artwork: %s", s[:200])
	}
}
