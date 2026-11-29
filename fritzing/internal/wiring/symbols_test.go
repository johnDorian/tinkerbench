package wiring

import (
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/sketch"
)

// symbolLib adds the schematic symbols to the test library. Fritzing keeps their artwork built in,
// so the real catalog has no definition for them: the test leaves them out in the other tests and
// checks that they are not treated as parts with a view of their own here.
func symbolLib() fake {
	l := lib()
	g := &parts.FZP{ModuleID: "GroundModuleID", Title: "Ground", Connectors: []parts.FZPConnector{conn("connector0", "GND", "ground")}}
	g.Views.Breadboard.Layers.Image = "schematic/ground.svg"
	l["GroundModuleID"] = g
	return l
}

// symbolSummary is what the sketch package reports for a schematic with a ground symbol, a net
// label "VCC" and a 5 V power symbol, next to two resistors wired in the breadboard.
func symbolSummary() sketch.Summary {
	schem := func(pins ...string) sketch.Net { return sketch.Net{View: parts.Schematic, Pins: pins} }
	return sketch.Summary{
		Parts: []sketch.PartInfo{
			{Title: "R1", ModuleID: "res", Properties: map[string]string{"resistance": "1000", "package": "THT"}, Positions: both("")},
			{Title: "R2", ModuleID: "res", Properties: map[string]string{"resistance": "1000", "package": "THT"}, Positions: both("")},
			{Title: "GND1", ModuleID: "GroundModuleID", Positions: map[string]sketch.Placing{parts.Schematic: {}}},
			{Title: "NL1", ModuleID: "NetLabelModuleID", Properties: map[string]string{"label": "VCC"}, Positions: map[string]sketch.Placing{parts.Schematic: {}}},
			{Title: "PWR1", ModuleID: "JustPowerModuleID", Properties: map[string]string{"voltage": "5"}, Positions: map[string]sketch.Placing{parts.Schematic: {}}},
		},
		Wires: []sketch.WireInfo{
			{Title: "Wire1", View: parts.Breadboard, From: "R1.connector0", To: "R2.connector0"},
		},
		Nets: []sketch.Net{
			{View: parts.Breadboard, Pins: []string{"R1.connector0", "R2.connector0"}},
			schem("GND1.connector0", "R1.connector0", "R2.connector0"),
			{View: parts.Schematic, Pins: []string{"NL1.connector0", "R1.connector1"}, Symbols: []sketch.SymbolJoin{{Kind: sketch.SymbolNetLabel, Name: "VCC"}}},
			{View: parts.Schematic, Pins: []string{"PWR1.connector0", "R2.connector1"}, Symbols: []sketch.SymbolJoin{{Kind: sketch.SymbolPower, Name: "5"}}},
		},
	}
}

func TestSymbolNetsAreNamed(t *testing.T) {
	s := symbolSummary()
	// the ground symbol makes the schematic ground net; drop the breadboard one for clarity
	s.Nets[1].Symbols = []sketch.SymbolJoin{{Kind: sketch.SymbolGround}}
	w := Build(Input{Project: "demo", View: parts.Schematic, Summary: s, Res: symbolLib()})

	names := map[string][]string{}
	for _, n := range w.Nets {
		var pins []string
		for _, p := range n.Pins {
			pins = append(pins, p.Pin)
		}
		names[n.Name] = pins
	}
	if got := strings.Join(names["GND"], " "); !strings.Contains(got, "GND1.connector0") || !strings.Contains(got, "R1.connector0") {
		t.Errorf("GND net = %v (all nets: %v)", names["GND"], names)
	}
	if got := names["VCC"]; len(got) != 2 {
		t.Errorf("VCC net = %v (all nets: %v)", got, names)
	}
	if got := names["5 V"]; len(got) != 2 {
		t.Errorf("5 V net = %v (all nets: %v)", got, names)
	}
	// labels a person reads: the symbol's own name, not a bare connector id
	found := false
	for _, c := range w.Connections {
		if c.From == "GND1.GND" || c.To == "GND1.GND" {
			found = true
		}
	}
	if !found {
		t.Errorf("connections do not show the ground symbol by its name: %+v", w.Connections)
	}
}

func TestSymbolsLeftOutOfPartsList(t *testing.T) {
	w := Build(Input{Project: "demo", View: parts.Schematic, Summary: symbolSummary(), Res: symbolLib()})
	if len(w.Parts) != 1 || w.Parts[0].Count != 2 || w.Parts[0].ModuleID != "res" {
		t.Errorf("parts list = %+v, want the two resistors only", w.Parts)
	}
	for _, p := range w.PinUsage {
		if strings.HasPrefix(p.Part, "GND") || strings.HasPrefix(p.Part, "NL") || strings.HasPrefix(p.Part, "PWR") {
			t.Errorf("pin usage lists a symbol: %+v", p)
		}
	}
	for _, warn := range w.Warnings {
		if warn.Kind == "missing-in-view" {
			t.Errorf("symbol reported as missing from a view: %+v", warn)
		}
	}
}

func TestSymbolOnlyDifferenceIsNoMismatch(t *testing.T) {
	// The schematic joins R1 and R2 through a ground symbol; the breadboard joins them with a wire.
	// Both views agree, so the symbol must not show as a mismatch.
	s := symbolSummary()
	s.Nets = s.Nets[:2]
	s.Nets[1].Pins = []string{"GND1.connector0", "R1.connector0", "R2.connector0"}
	w := Build(Input{Project: "demo", View: parts.Breadboard, Summary: s, Res: symbolLib()})
	for _, warn := range w.Warnings {
		if warn.Kind == "view-mismatch" {
			t.Errorf("symbol produced a mismatch: %+v", warn)
		}
	}
}

func TestRealMismatchStillReported(t *testing.T) {
	// the schematic joins R1 and R2 through a net label, the breadboard does not join them
	s := symbolSummary()
	s.Nets = []sketch.Net{
		{View: parts.Breadboard, Pins: []string{"R1.connector0", "R2.connector0"}},
		{View: parts.Schematic, Pins: []string{"NL1.connector0", "R1.connector1", "R2.connector1"}, Symbols: []sketch.SymbolJoin{{Kind: sketch.SymbolNetLabel, Name: "VCC"}}},
	}
	w := Build(Input{Project: "demo", View: parts.Schematic, Summary: s, Res: symbolLib()})
	var got []string
	for _, warn := range w.Warnings {
		if warn.Kind == "view-mismatch" {
			got = append(got, warn.Text)
		}
	}
	if len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), "VCC") {
		t.Errorf("mismatch not reported: %v", got)
	}
	for _, text := range got {
		if strings.Contains(text, "NL1") {
			t.Errorf("symbol pin in a mismatch: %s", text)
		}
	}
}

func TestSupplyShortedToGroundThroughSymbols(t *testing.T) {
	s := symbolSummary()
	ws := Circuit(Input{Summary: s, Res: symbolLib()}, parts.Schematic)
	var short bool
	for _, w := range ws {
		if w.Kind == "circuit-power-short" || w.Kind == "power-short" {
			short = true
		}
	}
	// GND1 and the 5 V power symbol are on different nets in symbolSummary; now put them together
	if short {
		t.Fatalf("unexpected short: %+v", ws)
	}
	s.Nets[1].Pins = append(s.Nets[1].Pins, "PWR1.connector0")
	ws = Circuit(Input{Summary: s, Res: symbolLib()}, parts.Schematic)
	short = false
	for _, w := range ws {
		if w.Level == "error" && strings.Contains(w.Text, "supply pin and ground") {
			short = true
		}
	}
	if !short {
		t.Errorf("a 5 V symbol on the ground net was not reported: %+v", ws)
	}
}
