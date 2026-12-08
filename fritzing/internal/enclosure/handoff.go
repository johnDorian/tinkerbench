// Package enclosure builds the hand-off that the OpenSCAD workbench reads to design a case around a
// circuit: per physical object its size, openings, headers and needs, where each value came from,
// and the questions still open. The hand-off is derived from the sketch, the parts catalogue
// (catalogue.json) and the person's decisions (enclosure.json in the project).
//
// The JSON shape is a contract shared with openscad_viewer/internal/fritzing; both copies of
// testdata/enclosure-handoff.json must agree. Axes: X along the object's longer side, Y across, Z up
// from the underside, origin at the bottom-left-front corner. Faces are -x +x -y +y -z +z.
package enclosure

import (
	"fmt"
	"strings"
)

// Format is the version of the hand-off JSON.
const Format = 1

// Wiring values and where they come from.
const (
	WiringDupont   = "dupont"
	WiringSoldered = "soldered"

	SourceDecided  = "decided"
	SourceDefault  = "default"
	SourceMeasured = "measured"
)

// Size sources (the hand-off's source.size and source.z). The decided and measured values are
// SourceDecided and SourceMeasured.
const (
	srcUnknown   = "unknown"
	srcArtwork   = "artwork"
	srcCatalogue = "catalogue"
)

// Opening sources: where a hole came from.
const srcGuess = "guess"

// unknownSizeMM is the typical value used for a size nobody knows and the catalogue does not give.
const unknownSizeMM = 10

// Handoff is the whole hand-off of one sketch.
type Handoff struct {
	Format        int        `json:"format"`
	Sketch        string     `json:"sketch"`
	SketchVersion int        `json:"sketch_version"`
	Wiring        string     `json:"wiring"`
	WiringSource  string     `json:"wiring_source"`
	Objects       []Object   `json:"objects"`
	Excluded      []Excluded `json:"excluded"`
	Orphans       []Orphan   `json:"orphans"`
	Unknowns      []Unknown  `json:"unknowns"`
}

// Object is one physical thing to fit into the case.
type Object struct {
	Title          string    `json:"title"`
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	SizeMM         Size      `json:"size_mm"`
	PCBThicknessMM *float64  `json:"pcb_thickness_mm"`
	Source         Source    `json:"source"`
	Openings       []Opening `json:"openings"`
	Headers        []Header  `json:"headers"`
	Needs          []Need    `json:"needs"`
	Outside        bool      `json:"outside"`
}

// Size is the bounding box in mm; a null axis is not known yet.
type Size struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
	Z *float64 `json:"z"`
}

// Source says where the size and the match came from. Size is the weaker of X and Y; Z is its own.
type Source struct {
	Size  string  `json:"size"`
	Z     string  `json:"z"`
	Match *string `json:"match"`
}

// Opening is a hole the case needs on one face. At is the centre of the hole on that face, measured
// from the face's lower-left corner as seen from outside; Hole is the hole to cut. Protrudes is how
// far the port's shell sticks out past the face (0 when flush), so a case can set the board back
// from its wall. A guessed opening has no face yet (Face, AtMM and HoleMM are null) and is flush.
type Opening struct {
	Kind        string    `json:"kind"`
	Face        *string   `json:"face"`
	AtMM        []float64 `json:"at_mm"`
	HoleMM      []float64 `json:"hole_mm"`
	ProtrudesMM *float64  `json:"protrudes_mm"`
	Source      string    `json:"source"`
}

// Header is a row of pins that needs room on one side.
type Header struct {
	Pins    int     `json:"pins"`
	Side    string  `json:"side"`
	PitchMM float64 `json:"pitch_mm"`
}

// Need is something the object needs around it: air, distance from heat, no metal over an antenna.
type Need struct {
	Kind    string   `json:"kind"`
	Face    *string  `json:"face,omitempty"`
	DepthMM *float64 `json:"depth_mm,omitempty"`
}

// Excluded is a part left out of the case, with the reason.
type Excluded struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// Orphan is a decision whose part is no longer in the sketch.
type Orphan struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// Unknown is a value still to be asked. Typical is what circuit.scad uses until it is measured: a
// number for sizes, a string for wiring. Title is "" for sketch-wide questions.
type Unknown struct {
	Title   string `json:"title"`
	Field   string `json:"field"`
	Ask     string `json:"ask"`
	Typical any    `json:"typical"`
}

// Summary is a short text of the hand-off for an agent: counts and the open questions.
func (h Handoff) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "enclosure of %q at sketch v%d: %d objects, %d excluded, %d unknowns\n",
		h.Sketch, h.SketchVersion, len(h.Objects), len(h.Excluded), len(h.Unknowns))
	if len(h.Unknowns) == 0 {
		b.WriteString("no open questions\n")
		return b.String()
	}
	b.WriteString("open questions:\n")
	for _, u := range h.Unknowns {
		who := "sketch"
		if u.Title != "" {
			who = u.Title
		}
		fmt.Fprintf(&b, "- %s %s: %s (typical %v)\n", who, u.Field, u.Ask, u.Typical)
	}
	return b.String()
}

// faces are the six faces of an object's box.
var faces = map[string]bool{"-x": true, "+x": true, "-y": true, "+y": true, "-z": true, "+z": true}

// Kinds of objects.
var kinds = map[string]bool{"module": true, "sensor": true, "switch": true, "power": true, "led": true, "part": true}

// ValidFace reports whether f is one of the six faces.
func ValidFace(f string) bool { return faces[f] }

// ValidKind reports whether k is an object kind.
func ValidKind(k string) bool { return kinds[k] }

func strPtr(s string) *string     { return &s }
func floatPtr(f float64) *float64 { return &f }

// rank orders size sources: a size is as good as its weakest axis.
var rank = map[string]int{srcUnknown: 0, srcArtwork: 1, srcCatalogue: 2, SourceDecided: 3, SourceMeasured: 4}

func weaker(a, b string) string {
	if rank[a] <= rank[b] {
		return a
	}
	return b
}
