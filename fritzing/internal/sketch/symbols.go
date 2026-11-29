package sketch

import (
	"strconv"
	"strings"
)

// Schematic symbols are connectivity-only parts: they draw no circuit of their own, they name a net.
// Fritzing joins them inside a schematic (SymbolPaletteItem in its source): every ground symbol is
// on the same net, net labels with the same text are on the same net, and power symbols with the
// same voltage are on the same net. The rules below follow that code (fritzing-app 0.9.6,
// src/items/symbolpaletteitem.cpp); the module ids are the ones in Fritzing's resources/parts/core.
//
// A power label (PowerLabelModuleID) is a net label whose text is its voltage, so it joins net
// labels with that text. A power symbol (JustPowerModuleID) joins other power symbols only.

// Symbol kinds, as they appear in SymbolJoin.Kind and in the wiring description.
const (
	SymbolGround     = "ground"
	SymbolNetLabel   = "net label"
	SymbolPowerLabel = "power label"
	SymbolPower      = "power symbol"
)

// symbolModules maps the module ids of the schematic symbols to their kind. LeftNetLabelModuleID
// is the obsolete net label (family "obsolete net label"); Fritzing still joins it like the others.
var symbolModules = map[string]string{
	"GroundModuleID":       SymbolGround,
	"NetLabelModuleID":     SymbolNetLabel,
	"LeftNetLabelModuleID": SymbolNetLabel,
	"PowerLabelModuleID":   SymbolPowerLabel,
	"JustPowerModuleID":    SymbolPower,
}

// SymbolKind says whether a module is a schematic symbol ("ground", "net label", "power label",
// "power symbol") and returns "" for everything else. Supplies such as DC2PowerModuleID are parts.
func SymbolKind(moduleID string) string { return symbolModules[moduleID] }

// SymbolJoin is a symbol's effect on a net: the symbol kind and what it names the net (the label
// text, or the voltage for power symbols). Net.Symbols lists the joins that made a net.
type SymbolJoin struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// symbolJoinOf works out the join of one symbol instance: a key that all symbols sharing a net have
// in common, and the join itself. ok is false for parts that are not symbols.
func symbolJoinOf(p PartInfo) (key string, join SymbolJoin, ok bool) {
	kind := SymbolKind(p.ModuleID)
	switch kind {
	case "":
		return "", SymbolJoin{}, false
	case SymbolGround:
		return "ground", SymbolJoin{Kind: kind}, true
	case SymbolNetLabel:
		text := strings.TrimSpace(p.Properties["label"])
		if text == "" {
			text = "net label" // Fritzing names an empty net label that way
		}
		return "label:" + text, SymbolJoin{Kind: kind, Name: text}, true
	case SymbolPowerLabel:
		// Fritzing keys a power label by its voltage text, the same key a net label with that text has
		v := voltageOf(p)
		text := formatVoltage(v)
		return "label:" + text, SymbolJoin{Kind: kind, Name: text}, true
	default: // SymbolPower
		v := voltageOf(p)
		text := formatVoltage(v)
		return "voltage:" + text, SymbolJoin{Kind: kind, Name: text}, true
	}
}

// voltageOf reads a power symbol's voltage property; Fritzing's default for a power symbol is 5 V.
func voltageOf(p PartInfo) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(p.Properties["voltage"]), 64); err == nil {
		return v
	}
	return 5
}

func formatVoltage(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// SymbolVoltage returns the voltage of a power symbol or power label, with ok false for other parts.
func SymbolVoltage(p PartInfo) (float64, bool) {
	if k := SymbolKind(p.ModuleID); k != SymbolPower && k != SymbolPowerLabel {
		return 0, false
	}
	return voltageOf(p), true
}

// properties returns an instance's own properties (name -> value).
func (i inst) properties() map[string]string {
	m := map[string]string{}
	for _, pr := range i.n.Kids("property") {
		m[pr.Attr("name")] = pr.Attr("value")
	}
	return m
}
