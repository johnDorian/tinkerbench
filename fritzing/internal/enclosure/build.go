package enclosure

import (
	"fmt"
	"sort"
	"strings"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/sketch"
)

// wireModule is the module id of a wire in a sketch summary (wires are not objects).
const wireModule = "WireModuleID"

// Input is everything Build needs. Build is a pure function of it.
type Input struct {
	Sketch        string // project name
	SketchVersion int
	Summary       sketch.Summary
	Res           sketch.Resolver // optional: names, families, properties and breadboard artwork
	Catalogue     *Catalogue      // nil: nothing matches and every size comes from artwork or is unknown
	Decisions     Decisions
}

// Build turns a sketch into its hand-off: objects with their sizes and openings and where each
// value came from, the parts left out, the decisions that point at nothing, and every value still
// unknown with its question and typical value.
func Build(in Input) Handoff {
	b := &builder{res: in.Res, cat: in.Catalogue, dec: in.Decisions, fzp: map[string]*parts.FZP{}}
	h := Handoff{
		Format: Format, Sketch: in.Sketch, SketchVersion: in.SketchVersion,
		Objects: []Object{}, Excluded: []Excluded{}, Orphans: []Orphan{}, Unknowns: []Unknown{},
	}
	if w := in.Decisions.Wiring; w != nil {
		h.Wiring, h.WiringSource = *w, SourceDecided
	} else {
		h.Wiring, h.WiringSource = WiringDupont, SourceDefault
		h.Unknowns = append(h.Unknowns, Unknown{Title: "", Field: "wiring",
			Ask: "Dupont connectors on the header pins or wires soldered directly?", Typical: WiringDupont})
	}

	present := map[string]bool{}
	for _, p := range in.Summary.Parts {
		if p.ModuleID == wireModule {
			continue
		}
		present[p.Title] = true
		f := b.load(p.ModuleID)
		if reason, out := b.excluded(p, f); out {
			h.Excluded = append(h.Excluded, Excluded{Title: p.Title, Reason: reason})
			continue
		}
		obj, unk := b.object(p, f)
		h.Objects = append(h.Objects, obj)
		h.Unknowns = append(h.Unknowns, unk...)
	}
	for t := range in.Decisions.Objects {
		if !present[t] {
			h.Orphans = append(h.Orphans, Orphan{Title: t, Reason: "no part with this title in the sketch"})
		}
	}

	sort.SliceStable(h.Objects, func(i, j int) bool { return h.Objects[i].Title < h.Objects[j].Title })
	sort.SliceStable(h.Excluded, func(i, j int) bool { return h.Excluded[i].Title < h.Excluded[j].Title })
	sort.SliceStable(h.Orphans, func(i, j int) bool { return h.Orphans[i].Title < h.Orphans[j].Title })
	sort.SliceStable(h.Unknowns, func(i, j int) bool {
		a, b := h.Unknowns[i], h.Unknowns[j]
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.Field < b.Field
	})
	return h
}

type builder struct {
	res sketch.Resolver
	cat *Catalogue
	dec Decisions
	fzp map[string]*parts.FZP
}

func (b *builder) load(module string) *parts.FZP {
	if f, ok := b.fzp[module]; ok {
		return f
	}
	var f *parts.FZP
	if b.res != nil {
		if x, _, err := b.res.FZP(module); err == nil {
			f = x
		}
	}
	b.fzp[module] = f
	return f
}

// excluded says whether a part stays out of the case, and why. Breadboards, perfboards and
// schematic symbols are not physical objects; small inline parts (THT resistors, capacitors,
// diodes) are left out unless the decision says include: true.
func (b *builder) excluded(p sketch.PartInfo, f *parts.FZP) (string, bool) {
	if k := sketch.SymbolKind(p.ModuleID); k != "" {
		return "schematic symbol (" + k + ")", true
	}
	text := strings.ToLower(p.ModuleID + " " + titleOf(f))
	if strings.Contains(text, "perfboard") {
		return "perfboard", true
	}
	if strings.Contains(text, "breadboard") {
		return "breadboard", true
	}
	d := b.dec.Objects[p.Title]
	if d.Include != nil && !*d.Include {
		return "left out in enclosure.json", true
	}
	if d.Include == nil && smallInline(p, f) {
		return "small inline part", true
	}
	return "", false
}

// smallInline: a THT resistor, capacitor or diode (an SMD one is an object of its own).
func smallInline(p sketch.PartInfo, f *parts.FZP) bool {
	kind := strings.ToLower(propOf(p, f, "family") + " " + titleOf(f))
	if !strings.Contains(kind, "resistor") && !strings.Contains(kind, "capacitor") && !strings.Contains(kind, "diode") {
		return false
	}
	pkg := propOf(p, f, "package")
	return pkg == "" || strings.Contains(strings.ToUpper(pkg), "THT")
}

// object builds one object and the questions still open about it.
func (b *builder) object(p sketch.PartInfo, f *parts.FZP) (Object, []Unknown) {
	d := b.dec.Objects[p.Title]
	var unk []Unknown

	matched := b.cat.find(p, f)
	e := matched
	if d.As != nil {
		if ae := b.cat.Lookup(*d.As); ae != nil {
			e = ae
		} else {
			unk = append(unk, Unknown{Title: p.Title, Field: "as",
				Ask:     fmt.Sprintf("no catalogue entry %q: pick one of the catalogue ids or remove the decision", *d.As),
				Typical: entryID(matched)})
		}
	}

	name := titleOf(f)
	if name == "" {
		name = p.ModuleID
	}
	kind := kindOf(p, f)
	var ops []Opening
	var headers []Header
	var needs []Need
	if e != nil {
		name, kind = e.Name, e.Kind
		headers, needs = e.Headers, e.Needs
		for _, o := range e.Openings {
			ops = append(ops, Opening{Kind: o.Kind, Face: o.Face, AtMM: o.AtMM, HoleMM: o.HoleMM,
				ProtrudesMM: copyF(o.ProtrudesMM), Source: srcCatalogue})
		}
	}
	if d.Name != nil {
		name = *d.Name
	}
	if d.Kind != nil {
		kind = *d.Kind
	}

	// size: catalogue, else the breadboard artwork (both axes, longer side as X), then the decision
	sz, src, typ, ask := b.size(p, e, d)
	if d.Openings != nil {
		ops = nil
		src := decidedSource(d)
		for _, o := range *d.Openings {
			ops = append(ops, Opening{Kind: o.Kind, Face: o.Face, AtMM: o.AtMM, HoleMM: o.HoleMM,
				ProtrudesMM: copyF(o.ProtrudesMM), Source: src})
		}
	} else if e == nil {
		for _, g := range guessOpenings(p, f) {
			ops = append(ops, g)
			unk = append(unk, Unknown{Title: p.Title, Field: fmt.Sprintf("openings[%d]", len(ops)-1),
				Ask: fmt.Sprintf("which face of %s (%s) has its %s opening, and where is the hole on it (at_mm, hole_mm)?",
					p.Title, name, g.Kind),
				Typical: "+z"})
		}
	}
	if d.Headers != nil {
		headers = *d.Headers
	}
	if d.Needs != nil {
		needs = *d.Needs
	}
	if ops == nil {
		ops = []Opening{}
	}
	if headers == nil {
		headers = []Header{}
	}
	if needs == nil {
		needs = []Need{}
	}

	o := Object{
		Title: p.Title, Name: name, Kind: kind,
		SizeMM:   sz,
		Source:   Source{Size: src.size, Z: src.z},
		Openings: ops, Headers: headers, Needs: needs,
		Outside: d.Outside != nil && *d.Outside,
	}
	if e != nil {
		o.Source.Match = strPtr("catalogue:" + e.ID)
	}
	if e != nil && e.PCBThicknessMM != nil {
		o.PCBThicknessMM = floatPtr(*e.PCBThicknessMM)
	}
	if d.PCBThicknessMM != nil {
		o.PCBThicknessMM = floatPtr(*d.PCBThicknessMM)
	}

	// every size still unknown is a question, with the value circuit.scad uses until it is measured
	for _, ax := range []struct {
		name string
		word string // a question with %s for the part's title and name
		v    **float64
		t    *float64
	}{
		{"x", "length of %s (%s) along its longer side", &sz.X, typ.X},
		{"y", "width of %s (%s) across its shorter side", &sz.Y, typ.Y},
		{"z", "height of %s (%s) from its underside to its highest point", &sz.Z, typ.Z},
	} {
		if *ax.v != nil {
			continue
		}
		key := "size_mm." + ax.name
		text := ask[key]
		if text == "" { // no catalogue question: name the part, as the summary and the UI show it
			text = fmt.Sprintf(ax.word, p.Title, name)
		}
		var typical float64 = unknownSizeMM
		if ax.t != nil {
			typical = *ax.t
		}
		unk = append(unk, Unknown{Title: p.Title, Field: key, Ask: text, Typical: typical})
	}
	return o, unk
}

type sizeSources struct{ size, z string }

// size works out an object's size and where each axis came from. typ and ask are the catalogue's
// typical values and questions for axes it does not know.
func (b *builder) size(p sketch.PartInfo, e *Entry, d Decision) (Size, sizeSources, Size, map[string]string) {
	var sz Size
	var typ Size
	ask := map[string]string{}
	srcX, srcY, srcZ := srcUnknown, srcUnknown, srcUnknown
	if e != nil {
		sz = Size{X: copyF(e.SizeMM.X), Y: copyF(e.SizeMM.Y), Z: copyF(e.SizeMM.Z)}
		if sz.X != nil {
			srcX = srcCatalogue
		}
		if sz.Y != nil {
			srcY = srcCatalogue
		}
		if sz.Z != nil {
			srcZ = srcCatalogue
		}
		typ, ask = e.Typical, e.Ask
	}
	if sz.X == nil && sz.Y == nil {
		if long, short, ok := b.artwork(p.ModuleID); ok {
			sz.X, sz.Y = floatPtr(long), floatPtr(short)
			srcX, srcY = srcArtwork, srcArtwork
		}
	}
	// the artwork is never a height
	if s := d.SizeMM; s != nil {
		ds := decidedSource(d)
		if s.X != nil {
			sz.X, srcX = copyF(s.X), ds
		}
		if s.Y != nil {
			sz.Y, srcY = copyF(s.Y), ds
		}
		if s.Z != nil {
			sz.Z, srcZ = copyF(s.Z), ds
		}
	}
	return sz, sizeSources{size: weaker(srcX, srcY), z: srcZ}, typ, ask
}

// artwork is the size of the breadboard picture, longer side first. It is roughly 1:1.
func (b *builder) artwork(module string) (long, short float64, ok bool) {
	if b.res == nil {
		return 0, 0, false
	}
	svg, err := b.res.SVG(module, parts.Breadboard)
	if err != nil {
		return 0, 0, false
	}
	s, ok := sketch.ArtworkSize(svg, false)
	if !ok || s.WidthMM <= 0 || s.HeightMM <= 0 {
		return 0, 0, false
	}
	long, short = s.WidthMM, s.HeightMM
	if short > long {
		long, short = short, long
	}
	return long, short, true
}

// guessOpenings are the holes a part of a known family usually needs, with no face yet.
func guessOpenings(p sketch.PartInfo, f *parts.FZP) []Opening {
	text := strings.ToLower(propOf(p, f, "family") + " " + titleOf(f))
	var kind string
	switch {
	case strings.Contains(text, "switch"), strings.Contains(text, "button"):
		kind = "control"
	case strings.Contains(text, "led"):
		kind = "led"
	case strings.Contains(text, "usb"):
		kind = "usb"
	case strings.Contains(text, "sensor"):
		kind = "sensor-window"
	default:
		return nil
	}
	return []Opening{{Kind: kind, Source: srcGuess, ProtrudesMM: floatPtr(0)}}
}

// kindOf classifies a part without a catalogue entry by its family and title.
func kindOf(p sketch.PartInfo, f *parts.FZP) string {
	text := strings.ToLower(propOf(p, f, "family") + " " + titleOf(f))
	switch {
	case strings.Contains(text, "sensor"):
		return "sensor"
	case strings.Contains(text, "switch"), strings.Contains(text, "button"):
		return "switch"
	case strings.Contains(text, "battery"), strings.Contains(text, "power"):
		return "power"
	case strings.Contains(text, "microcontroller"), strings.Contains(text, "board"):
		return "module"
	case strings.Contains(text, "led"):
		return "led"
	}
	return "part"
}

func decidedSource(d Decision) string {
	if d.Source != nil && *d.Source == SourceMeasured {
		return SourceMeasured
	}
	return SourceDecided
}

func entryID(e *Entry) string {
	if e == nil {
		return ""
	}
	return e.ID
}

func titleOf(f *parts.FZP) string {
	if f == nil {
		return ""
	}
	return strings.TrimSpace(f.Title)
}

func copyF(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return floatPtr(*v)
}
