// Package fritzing reads the enclosure hand-off of the Fritzing workbench: the physical objects
// of a circuit (size, openings, what they need) and the numbers still unknown. The types follow
// the contract in docs/plans/fritzing-openscad-enclosure.md; the shared fixture
// testdata/enclosure-handoff.json is the authority.
//
// Each object's own axes: X along its longer side, Y across, Z up from the underside, origin at
// the bottom-left-front corner. Faces are -x +x -y +y -z +z. An opening's at_mm is the centre of
// its hole on the face, measured from the face's lower-left corner as seen from outside.
package fritzing

// FormatVersion is the only hand-off format this package reads.
const FormatVersion = 1

// Handoff is GET /api/projects/{sketch}/enclosure.
type Handoff struct {
	Format        int        `json:"format"`
	Sketch        string     `json:"sketch"`
	SketchVersion int        `json:"sketch_version"`
	Wiring        string     `json:"wiring"`
	WiringSource  string     `json:"wiring_source"` // decided or default
	Objects       []Object   `json:"objects"`
	Excluded      []Excluded `json:"excluded"`
	Orphans       []Orphan   `json:"orphans"`
	Unknowns      []Unknown  `json:"unknowns"`
}

// Object is one physical part of the circuit that goes into the case.
type Object struct {
	Title        string    `json:"title"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	Size         Size      `json:"size_mm"`
	PCBThickness *float64  `json:"pcb_thickness_mm"` // null for parts without a board
	Source       Source    `json:"source"`
	Openings     []Opening `json:"openings"`
	Headers      []Header  `json:"headers"`
	Needs        []Need    `json:"needs"`
	Outside      bool      `json:"outside"`
}

// Size is the bounding box in the object's own axes; a null component is unknown.
type Size struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
	Z *float64 `json:"z"`
}

// Source says where the sizes came from: measured, catalogue, artwork or unknown. Match is the
// catalogue entry the object was matched to (catalogue:<id>), null when none matched.
type Source struct {
	Size  string  `json:"size"`
	Z     string  `json:"z"`
	Match *string `json:"match"`
}

// Opening is a hole in one face of an object. Face, AtMM, HoleMM and ProtrudesMM are null when
// unknown. ProtrudesMM is how far the port's shell sticks out past the face (0 when flush).
type Opening struct {
	Kind        string      `json:"kind"`
	Face        *string     `json:"face"`
	AtMM        *[2]float64 `json:"at_mm"`
	HoleMM      *[2]float64 `json:"hole_mm"`
	ProtrudesMM *float64    `json:"protrudes_mm"`
	Source      string      `json:"source"`
}

// Header is a row of pins (for example a board's header strip).
type Header struct {
	Pins    *int     `json:"pins"`
	Side    *string  `json:"side"`
	PitchMM *float64 `json:"pitch_mm"`
}

// Need is something the object requires of its surroundings (air, distance from heat, no metal).
type Need struct {
	Kind    string   `json:"kind"`
	Face    *string  `json:"face,omitempty"`
	DepthMM *float64 `json:"depth_mm,omitempty"`
}

// Excluded is a part left out of the hand-off, with the reason.
type Excluded struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// Orphan is a decision whose part no longer exists in the sketch.
type Orphan struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// Unknown is a value nobody has measured yet. Typical is what circuit.scad uses until then: a
// number for sizes, a string for wiring. Title is empty for sketch-wide unknowns.
type Unknown struct {
	Title   string `json:"title"`
	Field   string `json:"field"`
	Ask     string `json:"ask"`
	Typical any    `json:"typical"`
}
