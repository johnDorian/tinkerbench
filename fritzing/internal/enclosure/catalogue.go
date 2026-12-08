package enclosure

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
	"github.com/johnDorian/tinkerbench/fritzing/internal/sketch"
)

//go:embed catalogue.json
var catalogueJSON []byte

// Catalogue is the typical physical data for the parts hobby builds use (catalogue.json).
type Catalogue struct {
	Format  int     `json:"format"`
	Entries []Entry `json:"entries"`

	byID map[string]*Entry
}

// Entry is one catalogue part. Size values that are null are unknown and must come with a typical
// value and a question (Ask, keyed "size_mm.<axis>"). Openings are in the object's own axes.
type Entry struct {
	ID string `json:"id"`
	// Name is the human name the hand-off reports for an object matched to the entry.
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Manual entries are reached only through an `as` decision: they have no match rules.
	Manual         bool              `json:"manual,omitempty"`
	Match          Match             `json:"match"`
	SizeMM         Size              `json:"size_mm"`
	Typical        Size              `json:"typical"`
	Ask            map[string]string `json:"ask,omitempty"`
	PCBThicknessMM *float64          `json:"pcb_thickness_mm"`
	Openings       []Opening         `json:"openings"`
	Headers        []Header          `json:"headers"`
	Needs          []Need            `json:"needs"`
}

// Match are the rules that pick an entry for a part. A part matches the first entry that fits, and
// the rules are tried level by level: module ids, then name_regexp (against the .fzp title and
// label), then family with properties.
type Match struct {
	Modules    []string          `json:"modules,omitempty"`
	NameRegexp string            `json:"name_regexp,omitempty"`
	Family     string            `json:"family,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`

	re *regexp.Regexp
}

func (m Match) empty() bool {
	return len(m.Modules) == 0 && m.NameRegexp == "" && m.Family == "" && len(m.Properties) == 0
}

// Builtin is the catalogue embedded in the binary.
func Builtin() (*Catalogue, error) { return builtin() }

var builtin = sync.OnceValues(func() (*Catalogue, error) { return Load(catalogueJSON) })

// Load parses and checks a catalogue. Every entry must be complete (see Entry.Problems).
func Load(data []byte) (*Catalogue, error) {
	var c Catalogue
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("catalogue: %w", err)
	}
	if c.Format != Format {
		return nil, fmt.Errorf("catalogue: format %d, want %d", c.Format, Format)
	}
	c.byID = map[string]*Entry{}
	var problems []string
	for i := range c.Entries {
		e := &c.Entries[i]
		if _, dup := c.byID[e.ID]; dup {
			problems = append(problems, fmt.Sprintf("%s: duplicate id", e.ID))
		}
		c.byID[e.ID] = e
		problems = append(problems, e.Problems()...)
		if e.Match.NameRegexp != "" {
			re, err := regexp.Compile(e.Match.NameRegexp)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: name_regexp: %v", e.ID, err))
			}
			e.Match.re = re
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("catalogue: %s", strings.Join(problems, "; "))
	}
	return &c, nil
}

// Lookup returns the entry with the id, nil when there is none.
func (c *Catalogue) Lookup(id string) *Entry {
	if c == nil {
		return nil
	}
	return c.byID[id]
}

// Problems lists what makes an entry incomplete or wrong: missing name or kind, an unknown size
// without a typical value and a question, openings without protrudes_mm or not lying on the object's
// face, headers that are not on a face,
// match rules that do not compile, and entries without match rules that are not marked manual.
func (e *Entry) Problems() []string {
	var out []string
	bad := func(format string, a ...any) { out = append(out, e.ID+": "+fmt.Sprintf(format, a...)) }

	if e.ID == "" || strings.ContainsAny(e.ID, " /\\") {
		bad("id missing or not a plain name")
	}
	if strings.TrimSpace(e.Name) == "" {
		bad("name missing")
	}
	if !ValidKind(e.Kind) {
		bad("kind %q is not one of module, sensor, switch, power, led, part", e.Kind)
	}
	if e.Match.empty() && !e.Manual {
		bad("no match rules: add some, or set manual when the entry is only reached with an as decision")
	}
	if !e.Match.empty() && e.Manual {
		bad("manual entries take no match rules")
	}
	if e.Match.NameRegexp != "" {
		if _, err := regexp.Compile(e.Match.NameRegexp); err != nil {
			bad("name_regexp: %v", err)
		}
	}

	// sizes: a null axis needs a typical value and a question
	for _, ax := range []struct {
		name string
		v    *float64
		typ  *float64
	}{{"x", e.SizeMM.X, e.Typical.X}, {"y", e.SizeMM.Y, e.Typical.Y}, {"z", e.SizeMM.Z, e.Typical.Z}} {
		key := "size_mm." + ax.name
		switch {
		case ax.v != nil && *ax.v <= 0:
			bad("%s must be positive", key)
		case ax.v == nil && (ax.typ == nil || *ax.typ <= 0):
			bad("%s is unknown but has no positive typical value", key)
		case ax.v == nil && strings.TrimSpace(e.Ask[key]) == "":
			bad("%s is unknown but has no question (ask)", key)
		}
	}
	if e.PCBThicknessMM != nil && *e.PCBThicknessMM <= 0 {
		bad("pcb_thickness_mm must be positive or null")
	}

	// the size a face is measured on: the size, or the typical value where it is unknown
	dims := func(a Size, t Size) (x, y, z float64, ok bool) {
		pick := func(v *float64, typ *float64) (float64, bool) {
			if v != nil {
				return *v, true
			}
			if typ != nil {
				return *typ, true
			}
			return 0, false
		}
		var okX, okY, okZ bool
		x, okX = pick(a.X, t.X)
		y, okY = pick(a.Y, t.Y)
		z, okZ = pick(a.Z, t.Z)
		return x, y, z, okX && okY && okZ
	}
	x, y, z, sized := dims(e.SizeMM, e.Typical)

	for i, o := range e.Openings {
		where := fmt.Sprintf("openings[%d]", i)
		if strings.TrimSpace(o.Kind) == "" {
			bad("%s: kind missing", where)
		}
		if o.ProtrudesMM == nil || *o.ProtrudesMM < 0 {
			bad("%s: protrudes_mm is needed (0 when the shell is flush with the face)", where)
		}
		if o.Face == nil || !ValidFace(*o.Face) {
			bad("%s: face must be one of -x +x -y +y -z +z", where)
			continue
		}
		if len(o.AtMM) != 2 || len(o.HoleMM) != 2 {
			bad("%s: at_mm and hole_mm need two numbers", where)
			continue
		}
		if o.HoleMM[0] <= 0 || o.HoleMM[1] <= 0 {
			bad("%s: hole_mm must be positive", where)
		}
		if !sized {
			bad("%s: cannot check the face without the size", where)
			continue
		}
		// the centre of the hole lies on the face (the hole itself may run past the edge)
		var w, h float64
		switch *o.Face {
		case "-x", "+x":
			w, h = y, z
		case "-y", "+y":
			w, h = x, z
		default:
			w, h = x, y
		}
		if o.AtMM[0] < 0 || o.AtMM[0] > w || o.AtMM[1] < 0 || o.AtMM[1] > h {
			bad("%s: at_mm %v is not on the %s face (%.4g x %.4g mm)", where, o.AtMM, *o.Face, w, h)
		}
	}
	for i, h := range e.Headers {
		where := fmt.Sprintf("headers[%d]", i)
		if h.Pins < 1 || !ValidFace(h.Side) || h.PitchMM <= 0 {
			bad("%s: pins, side (a face) and pitch_mm are needed", where)
		}
	}
	for i, n := range e.Needs {
		where := fmt.Sprintf("needs[%d]", i)
		if strings.TrimSpace(n.Kind) == "" {
			bad("%s: kind missing", where)
		}
		if n.Face != nil && !ValidFace(*n.Face) {
			bad("%s: face must be one of -x +x -y +y -z +z", where)
		}
		if n.DepthMM != nil && *n.DepthMM <= 0 {
			bad("%s: depth_mm must be positive", where)
		}
	}
	return out
}

// find returns the entry a part matches by its module id, name pattern or family and properties.
// Manual entries never match. Levels are tried in turn, so an exact module id beats a name pattern.
func (c *Catalogue) find(p sketch.PartInfo, f *parts.FZP) *Entry {
	if c == nil {
		return nil
	}
	for i := range c.Entries {
		e := &c.Entries[i]
		for _, m := range e.Match.Modules {
			if m == p.ModuleID {
				return e
			}
		}
	}
	if f != nil {
		for i := range c.Entries {
			e := &c.Entries[i]
			if re := e.Match.re; re != nil && (re.MatchString(f.Title) || re.MatchString(f.Label)) {
				return e
			}
		}
	}
	for i := range c.Entries {
		e := &c.Entries[i]
		if e.Match.Family == "" && len(e.Match.Properties) == 0 {
			continue
		}
		if e.Match.Family != "" && (f == nil || !strings.EqualFold(propOf(p, f, "family"), e.Match.Family)) {
			continue
		}
		ok := true
		for name, want := range e.Match.Properties {
			if !strings.EqualFold(propOf(p, f, name), want) {
				ok = false
				break
			}
		}
		if ok {
			return e
		}
	}
	return nil
}

// propOf reads a property of a part: the sketch's own value first, then the .fzp's.
func propOf(p sketch.PartInfo, f *parts.FZP, name string) string {
	for k, v := range p.Properties {
		if strings.EqualFold(k, name) {
			return strings.TrimSpace(v)
		}
	}
	if f != nil {
		for _, pr := range f.Props {
			if strings.EqualFold(pr.Name, name) {
				return strings.TrimSpace(pr.Value)
			}
		}
	}
	return ""
}
