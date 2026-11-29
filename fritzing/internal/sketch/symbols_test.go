package sketch

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// circuit writes a small sketch by hand, so the symbol rules can be tested without Fritzing or the
// parts library. Every join is written on both ends, as Fritzing does.
type circuit struct {
	insts []cinst
	links map[int][]clink
}

type cinst struct {
	idx    int
	module string
	title  string
	view   string // the view element the instance lives in
	flags  int    // wireFlags of a wire
	props  map[string]string
}

type clink struct {
	from, to string // connector ids on this instance and on the other one
	other    int
}

func newCircuit() *circuit { return &circuit{links: map[int][]clink{}} }

// part adds a part (or a symbol) with its artwork in one view.
func (c *circuit) part(idx int, module, title, view string, props map[string]string) {
	c.insts = append(c.insts, cinst{idx: idx, module: module, title: title, view: view, props: props})
}

// join connects connector ac of instance a with connector bc of instance b.
func (c *circuit) join(a int, ac string, b int, bc string) {
	c.links[a] = append(c.links[a], clink{from: ac, to: bc, other: b})
	c.links[b] = append(c.links[b], clink{from: bc, to: ac, other: a})
}

// wire adds a wire of its own in a view, from pin a.ac to pin b.bc.
func (c *circuit) wire(idx int, view string, a int, ac string, b int, bc string) {
	flags := map[string]int{parts.Breadboard: 64, parts.Schematic: 128, parts.PCB: 4}[view]
	c.insts = append(c.insts, cinst{idx: idx, module: wireModule, title: fmt.Sprintf("Wire%d", idx), view: view, flags: flags})
	c.join(idx, "connector0", a, ac)
	c.join(idx, "connector1", b, bc)
}

func (c *circuit) sketch(t *testing.T) *Sketch {
	t.Helper()
	var b strings.Builder
	b.WriteString(`<module fritzingVersion="0.9.6"><instances>`)
	for _, in := range c.insts {
		fmt.Fprintf(&b, `<instance moduleIdRef="%s" modelIndex="%d" path="x">`, in.module, in.idx)
		names := make([]string, 0, len(in.props))
		for k := range in.props {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			fmt.Fprintf(&b, `<property name="%s" value="%s"/>`, k, in.props[k])
		}
		fmt.Fprintf(&b, `<title>%s</title><views><%sView layer="x"><geometry x="0" y="0"`, in.title, in.view)
		if in.module == wireModule {
			fmt.Fprintf(&b, ` wireFlags="%d"`, in.flags)
		}
		b.WriteString(`/><connectors>`)
		var ids []string
		byID := map[string][]clink{}
		for _, l := range c.links[in.idx] {
			if _, ok := byID[l.from]; !ok {
				ids = append(ids, l.from)
			}
			byID[l.from] = append(byID[l.from], l)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Fprintf(&b, `<connector connectorId="%s" layer="x"><connects>`, id)
			for _, l := range byID[id] {
				fmt.Fprintf(&b, `<connect connectorId="%s" layer="x" modelIndex="%d"/>`, l.to, l.other)
			}
			b.WriteString(`</connects></connector>`)
		}
		fmt.Fprintf(&b, `</connectors></%sView></views></instance>`, in.view)
	}
	b.WriteString(`</instances></module>`)
	s, err := Parse(b.String())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func findNet(sum Summary, view, pin string) (Net, bool) {
	for _, n := range sum.Nets {
		if n.View != view {
			continue
		}
		for _, p := range n.Pins {
			if p == pin {
				return n, true
			}
		}
	}
	return Net{}, false
}

func pinsOf(n Net) string { return strings.Join(n.Pins, " ") }

func TestGroundSymbolsJoinEachOther(t *testing.T) {
	c := newCircuit()
	c.part(1, "GroundModuleID", "GND1", parts.Schematic, nil)
	c.part(2, "GroundModuleID", "GND2", parts.Schematic, nil)
	c.part(3, "GroundModuleID", "GND3", parts.Breadboard, nil) // a ground in the breadboard view only
	c.part(4, "ResistorModuleID", "R1", parts.Schematic, nil)
	c.part(5, "ResistorModuleID", "R2", parts.Schematic, nil)
	c.wire(10, parts.Schematic, 1, "connector0", 4, "connector0")
	c.wire(11, parts.Schematic, 2, "connector0", 5, "connector0")
	sum := c.sketch(t).Describe(nil)

	n, ok := findNet(sum, parts.Schematic, "R1.connector0")
	if !ok {
		t.Fatalf("no schematic net for R1: %+v", sum.Nets)
	}
	if want := "GND1.connector0 GND2.connector0 R1.connector0 R2.connector0"; pinsOf(n) != want {
		t.Errorf("ground net = %q, want %q", pinsOf(n), want)
	}
	if len(n.Symbols) != 1 || n.Symbols[0].Kind != SymbolGround {
		t.Errorf("symbols = %+v, want one ground join", n.Symbols)
	}
	for _, net := range sum.Nets {
		if net.View == parts.Breadboard {
			t.Errorf("a symbol joined a breadboard net: %+v", net)
		}
	}
}

func TestNetLabelsJoinByText(t *testing.T) {
	c := newCircuit()
	c.part(1, "NetLabelModuleID", "NL1", parts.Schematic, map[string]string{"label": "VCC"})
	c.part(2, "NetLabelModuleID", "NL2", parts.Schematic, map[string]string{"label": "VCC"})
	c.part(3, "LeftNetLabelModuleID", "NL3", parts.Schematic, map[string]string{"label": "vcc"})
	c.part(4, "ResistorModuleID", "R1", parts.Schematic, nil)
	c.part(5, "ResistorModuleID", "R2", parts.Schematic, nil)
	c.part(6, "ResistorModuleID", "R3", parts.Schematic, nil)
	c.wire(10, parts.Schematic, 1, "connector0", 4, "connector1")
	c.wire(11, parts.Schematic, 2, "connector0", 5, "connector1")
	c.wire(12, parts.Schematic, 3, "connector0", 6, "connector1")
	sum := c.sketch(t).Describe(nil)

	n, ok := findNet(sum, parts.Schematic, "R1.connector1")
	if !ok {
		t.Fatalf("no net for R1: %+v", sum.Nets)
	}
	// NL1 and NL2 both say VCC; NL3 says "vcc", which Fritzing does not join with it
	if want := "NL1.connector0 NL2.connector0 R1.connector1 R2.connector1"; pinsOf(n) != want {
		t.Errorf("VCC net = %q, want %q", pinsOf(n), want)
	}
	if len(n.Symbols) != 1 || n.Symbols[0] != (SymbolJoin{Kind: SymbolNetLabel, Name: "VCC"}) {
		t.Errorf("symbols = %+v", n.Symbols)
	}
	if n3, ok := findNet(sum, parts.Schematic, "R3.connector1"); !ok || strings.Contains(pinsOf(n3), "NL1") {
		t.Errorf("lowercase net label joined the VCC net: %+v", n3)
	}
}

func TestPowerSymbolsJoinByVoltage(t *testing.T) {
	c := newCircuit()
	c.part(1, "JustPowerModuleID", "PWR1", parts.Schematic, map[string]string{"voltage": "5"})
	c.part(2, "JustPowerModuleID", "PWR2", parts.Schematic, map[string]string{"voltage": "5"})
	c.part(3, "JustPowerModuleID", "PWR3", parts.Schematic, map[string]string{"voltage": "3.3"})
	// a supply is a part: it does not join the symbols
	c.part(7, "DC2PowerModuleID", "BAT1", parts.Schematic, map[string]string{"voltage": "5"})
	c.part(4, "ResistorModuleID", "R1", parts.Schematic, nil)
	c.part(5, "ResistorModuleID", "R2", parts.Schematic, nil)
	c.part(6, "ResistorModuleID", "R3", parts.Schematic, nil)
	c.part(8, "ResistorModuleID", "R4", parts.Schematic, nil)
	c.wire(10, parts.Schematic, 1, "connector0", 4, "connector1")
	c.wire(11, parts.Schematic, 2, "connector0", 5, "connector1")
	c.wire(12, parts.Schematic, 3, "connector0", 6, "connector1")
	c.wire(13, parts.Schematic, 7, "connector0", 8, "connector1")
	sum := c.sketch(t).Describe(nil)

	n, ok := findNet(sum, parts.Schematic, "R1.connector1")
	if !ok {
		t.Fatalf("no 5 V net: %+v", sum.Nets)
	}
	if want := "PWR1.connector0 PWR2.connector0 R1.connector1 R2.connector1"; pinsOf(n) != want {
		t.Errorf("5 V net = %q, want %q", pinsOf(n), want)
	}
	if len(n.Symbols) != 1 || n.Symbols[0] != (SymbolJoin{Kind: SymbolPower, Name: "5"}) {
		t.Errorf("symbols = %+v", n.Symbols)
	}
	if n3, ok := findNet(sum, parts.Schematic, "R3.connector1"); !ok || strings.Contains(pinsOf(n3), "PWR1") {
		t.Errorf("3.3 V symbol joined the 5 V net: %+v", n3)
	}
	if n4, ok := findNet(sum, parts.Schematic, "R4.connector1"); !ok || strings.Contains(pinsOf(n4), "PWR") {
		t.Errorf("supply joined a power symbol: %+v", n4)
	}
}

func TestSymbolKinds(t *testing.T) {
	for mod, want := range map[string]string{
		"GroundModuleID":       SymbolGround,
		"NetLabelModuleID":     SymbolNetLabel,
		"LeftNetLabelModuleID": SymbolNetLabel,
		"PowerLabelModuleID":   SymbolPowerLabel,
		"JustPowerModuleID":    SymbolPower,
		"DC2PowerModuleID":     "",
		"ResistorModuleID":     "",
	} {
		if got := SymbolKind(mod); got != want {
			t.Errorf("SymbolKind(%s) = %q, want %q", mod, got, want)
		}
	}
}
