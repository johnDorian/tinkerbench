package enclosure

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Decisions is enclosure.json: what the person and the agent decided about the circuit's parts. It
// is an ordinary versioned project file that Fritzing never sees. SketchVersion is the sketch
// version it was last written against.
type Decisions struct {
	SketchVersion int                 `json:"sketch_version,omitempty"`
	Wiring        *string             `json:"wiring,omitempty"`
	Objects       map[string]Decision `json:"objects,omitempty"`
}

// Decision holds what is decided about one part, keyed by its title. Every field is optional; a set
// field overrides the catalogue and the artwork.
type Decision struct {
	// As names a catalogue entry to use instead of the one the part matched.
	As *string `json:"as,omitempty"`
	// Include overrides the rule that leaves small inline parts (resistors, capacitors, diodes) out.
	Include *bool `json:"include,omitempty"`
	// Outside: the object hangs outside the case, so the case needs a cable exit, not a pocket.
	Outside *bool `json:"outside,omitempty"`
	// Source is "measured" when the overridden values were measured by the person; otherwise they
	// are reported as decided.
	Source *string `json:"source,omitempty"`

	Name           *string       `json:"name,omitempty"`
	Kind           *string       `json:"kind,omitempty"`
	SizeMM         *SizeDecision `json:"size_mm,omitempty"`
	PCBThicknessMM *float64      `json:"pcb_thickness_mm,omitempty"`
	Openings       *[]Opening    `json:"openings,omitempty"`
	Headers        *[]Header     `json:"headers,omitempty"`
	Needs          *[]Need       `json:"needs,omitempty"`
}

// SizeDecision sets some axes of an object's size; unset axes keep their value.
type SizeDecision struct {
	X *float64 `json:"x,omitempty"`
	Y *float64 `json:"y,omitempty"`
	Z *float64 `json:"z,omitempty"`
}

// Check is what Merge validates a change against.
type Check struct {
	// Catalogue checks `as`; nil accepts any id.
	Catalogue *Catalogue
	// Known reports whether a part with the title is in the sketch; nil accepts any title. A null
	// value (removing a decision) is accepted for any title, so orphans can be cleaned up.
	Known func(title string) bool
	// SketchVersion stamps the result when above zero.
	SketchVersion int
}

// Rename moves the decisions of one part to another title (rename_part keeps them this way). It
// reports false when there were none for from. The caller refuses a to that already has decisions.
func (d Decisions) Rename(from, to string) (Decisions, bool) {
	dec, ok := d.Objects[from]
	if !ok {
		return d, false
	}
	out := d.clone()
	delete(out.Objects, from)
	if out.Objects == nil {
		out.Objects = map[string]Decision{}
	}
	out.Objects[to] = dec
	return out, true
}

// ParseDecisions reads enclosure.json strictly: unknown fields and invalid values are errors.
func ParseDecisions(data []byte) (Decisions, error) {
	var d Decisions
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return Decisions{}, fmt.Errorf("enclosure.json: %w", err)
	}
	if err := d.validate(nil); err != nil {
		return Decisions{}, fmt.Errorf("enclosure.json: %w", err)
	}
	return d, nil
}

// Marshal is the file content of the decisions: indented JSON with a final newline.
func (d Decisions) Marshal() ([]byte, error) {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func (d Decisions) clone() Decisions {
	out := Decisions{SketchVersion: d.SketchVersion, Wiring: d.Wiring}
	if d.Objects != nil {
		out.Objects = make(map[string]Decision, len(d.Objects))
		for k, v := range d.Objects {
			out.Objects[k] = v
		}
	}
	return out
}

// Merge applies a patch to the decisions, as set_enclosure does. The patch is a JSON object with
// optional "wiring" (a string, or null to remove the decision) and "objects": a map from title to
// an object of fields to set, or null to remove that part's decisions. Inside an object a null
// field removes that field; size_mm merges per axis. Titles and values are checked and the result
// is returned; d itself is not changed.
func Merge(d Decisions, patch []byte, chk Check) (Decisions, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(patch, &top); err != nil {
		return d, fmt.Errorf("the change must be a JSON object: %w", err)
	}
	for k := range top {
		if k != "wiring" && k != "objects" {
			return d, fmt.Errorf("unknown field %q (wiring, objects)", k)
		}
	}
	out := d.clone()
	if raw, ok := top["wiring"]; ok {
		if isNull(raw) {
			out.Wiring = nil
		} else {
			var w string
			if err := json.Unmarshal(raw, &w); err != nil {
				return d, fmt.Errorf("wiring must be a string or null: %w", err)
			}
			if w != WiringDupont && w != WiringSoldered {
				return d, fmt.Errorf("wiring %q: use %s or %s", w, WiringDupont, WiringSoldered)
			}
			out.Wiring = &w
		}
	}
	if raw, ok := top["objects"]; ok && !isNull(raw) {
		var objs map[string]json.RawMessage
		if err := json.Unmarshal(raw, &objs); err != nil {
			return d, fmt.Errorf("objects must map part titles to objects: %w", err)
		}
		titles := make([]string, 0, len(objs))
		for t := range objs {
			titles = append(titles, t)
		}
		sort.Strings(titles)
		for _, t := range titles {
			v := objs[t]
			if isNull(v) {
				delete(out.Objects, t)
				continue
			}
			if strings.TrimSpace(t) == "" {
				return d, fmt.Errorf("an object needs a part title")
			}
			if chk.Known != nil && !chk.Known(t) {
				return d, fmt.Errorf("no part titled %q in the sketch (a null value removes its decisions)", t)
			}
			cur, err := applyFields(out.Objects[t], v, chk.Catalogue)
			if err != nil {
				return d, fmt.Errorf("%s: %w", t, err)
			}
			if cur.empty() {
				delete(out.Objects, t)
				continue
			}
			if out.Objects == nil {
				out.Objects = map[string]Decision{}
			}
			out.Objects[t] = cur
		}
	}
	if chk.SketchVersion > 0 {
		out.SketchVersion = chk.SketchVersion
	}
	if err := out.validate(chk.Catalogue); err != nil {
		return d, err
	}
	return out, nil
}

// applyFields sets and removes the fields of one decision: the fields of cur as JSON, changed by
// the patch object (null removes a field, size_mm merges per axis), then decoded strictly.
func applyFields(cur Decision, patch json.RawMessage, cat *Catalogue) (Decision, error) {
	var pm map[string]json.RawMessage
	if err := json.Unmarshal(patch, &pm); err != nil {
		return cur, fmt.Errorf("must be an object or null: %w", err)
	}
	fields := map[string]json.RawMessage{}
	cb, err := json.Marshal(cur)
	if err != nil {
		return cur, err
	}
	if err := json.Unmarshal(cb, &fields); err != nil {
		return cur, err
	}
	for k, v := range pm {
		if k == "size_mm" && !isNull(v) && isObject(v) {
			sizes := map[string]json.RawMessage{}
			if old, ok := fields["size_mm"]; ok {
				if err := json.Unmarshal(old, &sizes); err != nil {
					return cur, err
				}
			}
			var axes map[string]json.RawMessage
			if err := json.Unmarshal(v, &axes); err != nil {
				return cur, fmt.Errorf("size_mm: %w", err)
			}
			for ax, av := range axes {
				if isNull(av) {
					delete(sizes, ax)
				} else {
					sizes[ax] = av
				}
			}
			if len(sizes) == 0 {
				delete(fields, "size_mm")
				continue
			}
			sb, err := json.Marshal(sizes)
			if err != nil {
				return cur, err
			}
			fields["size_mm"] = sb
			continue
		}
		if isNull(v) {
			delete(fields, k)
		} else {
			fields[k] = v
		}
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return cur, err
	}
	var out Decision
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return cur, fmt.Errorf("%w (fields: as, include, outside, source, name, kind, size_mm, pcb_thickness_mm, openings, headers, needs)", err)
	}
	if err := out.validate(cat); err != nil {
		return cur, err
	}
	return out, nil
}

func (d Decisions) validate(cat *Catalogue) error {
	if d.Wiring != nil && *d.Wiring != WiringDupont && *d.Wiring != WiringSoldered {
		return fmt.Errorf("wiring %q: use %s or %s", *d.Wiring, WiringDupont, WiringSoldered)
	}
	for t, o := range d.Objects {
		if strings.TrimSpace(t) == "" {
			return fmt.Errorf("an object needs a part title")
		}
		if err := o.validate(cat); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
	}
	return nil
}

func (o Decision) empty() bool {
	b, _ := json.Marshal(o)
	return string(b) == "{}"
}

func (o Decision) validate(cat *Catalogue) error {
	if o.As != nil {
		if strings.TrimSpace(*o.As) == "" {
			return fmt.Errorf("as is empty")
		}
		if cat != nil && cat.Lookup(*o.As) == nil {
			return fmt.Errorf("as %q: no such catalogue entry", *o.As)
		}
	}
	if o.Source != nil && *o.Source != SourceMeasured {
		return fmt.Errorf("source %q: only %q is written here (other sources are worked out)", *o.Source, SourceMeasured)
	}
	if o.Name != nil && strings.TrimSpace(*o.Name) == "" {
		return fmt.Errorf("name is empty")
	}
	if o.Kind != nil && !ValidKind(*o.Kind) {
		return fmt.Errorf("kind %q is not one of module, sensor, switch, power, led, part", *o.Kind)
	}
	if s := o.SizeMM; s != nil {
		for ax, v := range map[string]*float64{"x": s.X, "y": s.Y, "z": s.Z} {
			if v != nil && *v <= 0 {
				return fmt.Errorf("size_mm.%s must be positive", ax)
			}
		}
	}
	if o.PCBThicknessMM != nil && *o.PCBThicknessMM <= 0 {
		return fmt.Errorf("pcb_thickness_mm must be positive")
	}
	if o.Openings != nil {
		for i, op := range *o.Openings {
			if strings.TrimSpace(op.Kind) == "" || op.Face == nil || !ValidFace(*op.Face) {
				return fmt.Errorf("openings[%d]: kind and a face (-x +x -y +y -z +z) are needed", i)
			}
			if len(op.AtMM) != 2 || len(op.HoleMM) != 2 {
				return fmt.Errorf("openings[%d]: at_mm and hole_mm need two numbers", i)
			}
			if op.AtMM[0] < 0 || op.AtMM[1] < 0 || op.HoleMM[0] <= 0 || op.HoleMM[1] <= 0 {
				return fmt.Errorf("openings[%d]: at_mm must not be negative, hole_mm must be positive", i)
			}
			if op.ProtrudesMM == nil || *op.ProtrudesMM < 0 {
				return fmt.Errorf("openings[%d]: protrudes_mm is needed (0 when the shell is flush with the face)", i)
			}
		}
	}
	if o.Headers != nil {
		for i, h := range *o.Headers {
			if h.Pins < 1 || !ValidFace(h.Side) || h.PitchMM <= 0 {
				return fmt.Errorf("headers[%d]: pins, side (a face) and pitch_mm are needed", i)
			}
		}
	}
	if o.Needs != nil {
		for i, n := range *o.Needs {
			if strings.TrimSpace(n.Kind) == "" {
				return fmt.Errorf("needs[%d]: kind is needed", i)
			}
			if n.Face != nil && !ValidFace(*n.Face) {
				return fmt.Errorf("needs[%d]: face must be one of -x +x -y +y -z +z", i)
			}
			if n.DepthMM != nil && *n.DepthMM <= 0 {
				return fmt.Errorf("needs[%d]: depth_mm must be positive", i)
			}
		}
	}
	return nil
}

func isNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

func isObject(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && t[0] == '{'
}
