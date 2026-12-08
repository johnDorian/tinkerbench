// Package circuit turns the enclosure hand-off of a Fritzing sketch (package fritzing) into
// circuit.scad: the sizes, openings and modules a case is designed from. The file is generated
// and overwritten by every import; a case pulls it in with `include <circuit.scad>`, never `use`,
// because only include brings the variables.
//
// Axes and faces are those of the hand-off: an object's X is its longer side, Z is up from the
// underside, the origin is the bottom-left-front corner. An opening's at_mm is the centre of its
// hole, counted from the face's lower-left corner as seen from outside. The direction u runs
// (seen from outside, with Z up for the side faces and +Y up for the top and bottom faces):
// -x face along -y, +x face along +y, -y face along +x, +y face along -x, -z face along -x,
// +z face along +x. v runs along Z for the side faces and along Y for the top and bottom.
package circuit

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/johnDorian/tinkerbench/openscad_viewer/internal/fritzing"
)

// FileName is the project file the import writes.
const FileName = "circuit.scad"

var faceAxes = map[string]bool{"-x": true, "+x": true, "-y": true, "+y": true, "-z": true, "+z": true}

// Ident is the OpenSCAD name of a part: its title with every character other than a letter, a
// digit or an underscore replaced by an underscore. A title that cannot start an identifier
// (empty, or starting with a digit) gets the prefix c_.
func Ident(title string) string {
	var b strings.Builder
	for _, r := range title {
		if r < 128 && (r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	s := b.String()
	if s == "" || s[0] >= '0' && s[0] <= '9' {
		s = "c_" + s
	}
	return s
}

// Generate returns circuit.scad for a hand-off. It is a pure function: the same hand-off always
// gives the same text. It fails when the hand-off cannot be written as a file (two titles with
// one name, an opening on a face that does not exist, a size that is unknown with no typical).
func Generate(h fritzing.Handoff) (string, error) {
	typical := map[string]any{}
	for _, u := range h.Unknowns {
		typical[u.Title+"\x00"+u.Field] = u.Typical
	}

	var out []string
	out = append(out,
		fmt.Sprintf("// %s: generated from Fritzing sketch %s v%d. Do not edit:", FileName, scadString(oneLine(h.Sketch)), h.SketchVersion),
		"// change the parts in the Fritzing workbench (set_enclosure) and run import_circuit again.",
		fmt.Sprintf("// circuit_sketch = %s; circuit_version = %d;", scadString(h.Sketch), h.SketchVersion),
		"// <ID>_openings entries: [kind, face, at_mm, hole_mm, protrudes_mm]. at_mm is the hole centre from the",
		"// face's lower-left corner seen from outside; hole_mm is the hole to cut; protrudes_mm is how far the",
		"// shell sticks out past the face (0 when flush). Append-only: a case reads the elements by index.",
		"",
		fmt.Sprintf("circuit_wiring = %s;   // wiring: %s", scadString(h.Wiring), wiringSource(h.WiringSource)),
		"",
	)

	seen := map[string]string{} // identifier -> title
	for i, o := range h.Objects {
		id := Ident(o.Title)
		if other, dup := seen[id]; dup {
			return "", fmt.Errorf("parts %q and %q both become %q in %s; rename one of them", other, o.Title, id, FileName)
		}
		seen[id] = o.Title
		if i > 0 {
			out = append(out, "")
		}
		lines, err := object(o, id, typical)
		if err != nil {
			return "", err
		}
		out = append(out, lines...)
	}

	out = append(out, "")
	out = append(out, helpers(h.Objects)...)
	return strings.Join(out, "\n") + "\n", nil
}

// object writes one part: its size, board, openings and outside flag as variables, then the
// body and cutter modules.
func object(o fritzing.Object, id string, typical map[string]any) ([]string, error) {
	var l []string
	add := func(s ...string) { l = append(l, s...) }

	add(fmt.Sprintf("// ---- %s: %s (%s) ----", oneLine(o.Title), oneLine(o.Name), oneLine(o.Kind)))

	// Size: a null axis takes the unknown's typical value, and the comment says where every value came from.
	axes := []struct {
		name string
		v    *float64
		src  string
	}{{"x", o.Size.X, o.Source.Size}, {"y", o.Size.Y, o.Source.Size}, {"z", o.Size.Z, o.Source.Z}}
	var vals [3]float64
	var srcs [3]string
	for i, a := range axes {
		if a.v != nil {
			vals[i], srcs[i] = *a.v, sourceText(a.src)
			continue
		}
		t, err := typicalNumber(typical, o.Title, "size_mm."+a.name)
		if err != nil {
			return nil, err
		}
		vals[i], srcs[i] = t, "typical, measure"
	}
	var parts []string
	if srcs[0] == srcs[1] {
		parts = append(parts, "x, y: "+srcs[0])
	} else {
		parts = append(parts, "x: "+srcs[0], "y: "+srcs[1])
	}
	parts = append(parts, "z: "+srcs[2])
	add(fmt.Sprintf("%s_size = [%s, %s, %s];   // %s", id, num(vals[0]), num(vals[1]), num(vals[2]), strings.Join(parts, "; ")))

	if o.PCBThickness != nil {
		add(fmt.Sprintf("%s_pcb = %s;   // board under the part", id, num(*o.PCBThickness)))
	}

	var ops, opSrc []string
	for _, op := range o.Openings {
		face, at, hole, protrudes := "undef", "undef", "undef", "undef"
		if op.Face != nil {
			if !faceAxes[*op.Face] {
				return nil, fmt.Errorf("%s: opening %q is on face %q; want one of -x +x -y +y -z +z", o.Title, op.Kind, *op.Face)
			}
			face = scadString(*op.Face)
		}
		if op.AtMM != nil {
			at = vec2(*op.AtMM)
		}
		if op.HoleMM != nil {
			hole = vec2(*op.HoleMM)
		}
		if op.ProtrudesMM != nil {
			protrudes = num(*op.ProtrudesMM)
		}
		ops = append(ops, fmt.Sprintf("[%s, %s, %s, %s, %s]", scadString(op.Kind), face, at, hole, protrudes))
		opSrc = append(opSrc, sourceText(op.Source))
	}
	if len(ops) == 0 {
		add(id + "_openings = [];")
	} else {
		add(fmt.Sprintf("%s_openings = [%s];   // openings: %s", id, strings.Join(ops, ", "), strings.Join(unique(opSrc), ", ")))
	}
	add(fmt.Sprintf("%s_outside = %t;", id, o.Outside))

	for _, n := range needLines(o) {
		add("// " + n)
	}

	add("", fmt.Sprintf("module %s_body() {", id))
	if o.PCBThickness != nil {
		add(fmt.Sprintf("    cube([%s_size[0], %s_size[1], %s_pcb]);", id, id, id),
			fmt.Sprintf("    translate([0, 0, %s_pcb]) cube([%s_size[0], %s_size[1], %s_size[2] - %s_pcb]);", id, id, id, id, id))
	} else {
		add(fmt.Sprintf("    cube(%s_size);", id))
	}
	add("}")

	add("", fmt.Sprintf("module %s_cutters(wall) {", id))
	if len(o.Openings) == 0 {
		add("    // no openings")
	}
	for _, op := range o.Openings {
		if op.Face == nil || op.AtMM == nil || op.HoleMM == nil {
			add(fmt.Sprintf("    // %s: face or position unknown, not cut", oneLine(op.Kind)))
			continue
		}
		centre, size := cutter(id, *op.Face, *op.AtMM, *op.HoleMM)
		add(fmt.Sprintf("    // %s on the %s face (%s)", oneLine(op.Kind), *op.Face, sourceText(op.Source)),
			fmt.Sprintf("    translate([%s]) cube([%s], center = true);", strings.Join(centre, ", "), strings.Join(size, ", ")))
	}
	add("}")
	return l, nil
}

// cutter is the centre and size of an opening's solid, `wall` deep outward from its face. The
// centre expressions use the part's size variables, so a changed size moves the hole with it.
func cutter(id, face string, at, hole [2]float64) (centre, size []string) {
	x, y, z := id+"_size[0]", id+"_size[1]", id+"_size[2]"
	u, v := num(at[0]), num(at[1])
	hu, hv := num(hole[0]), num(hole[1])
	switch face {
	case "-x":
		return []string{"-wall / 2", minus(y, at[0]), v}, []string{"wall", hu, hv}
	case "+x":
		return []string{plus(x, "wall / 2"), u, v}, []string{"wall", hu, hv}
	case "-y":
		return []string{u, "-wall / 2", v}, []string{hu, "wall", hv}
	case "+y":
		return []string{minus(x, at[0]), plus(y, "wall / 2"), v}, []string{hu, "wall", hv}
	case "-z":
		return []string{minus(x, at[0]), v, "-wall / 2"}, []string{hu, hv, "wall"}
	default: // +z
		return []string{u, v, plus(z, "wall / 2")}, []string{hu, hv, "wall"}
	}
}

// helpers are the title-selected modules: circuit_ref draws a part in the background (%), and
// circuit_clearance is its box grown by gap on every side.
func helpers(objs []fritzing.Object) []string {
	var l []string
	l = append(l,
		"// Helpers selected by title. circuit_ref(title) shows a part as a background (%) shape;",
		"// circuit_clearance(title, gap) is the part's box grown by gap on every side.",
		"module circuit_ref(title) {")
	var refs, clears []string
	for _, o := range objs {
		id, t := Ident(o.Title), scadString(o.Title)
		refs = append(refs, fmt.Sprintf("(title == %s) { %% %s_body(); }", t, id))
		clears = append(clears, fmt.Sprintf("(title == %s) { translate([-gap, -gap, -gap]) cube([%s_size[0] + 2 * gap, %s_size[1] + 2 * gap, %s_size[2] + 2 * gap]); }",
			t, id, id, id))
	}
	l = append(l, chain("circuit_ref", refs)...)
	l = append(l, "}", "", "module circuit_clearance(title, gap) {")
	l = append(l, chain("circuit_clearance", clears)...)
	l = append(l, "}")
	return l
}

// chain writes if / else if branches and an echo for a title nothing matches.
func chain(name string, branches []string) []string {
	miss := "echo(str(" + scadString(name+": no part titled ") + ", title));"
	if len(branches) == 0 {
		return []string{"    " + miss}
	}
	var l []string
	for i, b := range branches {
		kw := "if "
		if i > 0 {
			kw = "else if "
		}
		l = append(l, "    "+kw+b)
	}
	return append(l, "    else "+miss)
}

// needLines comments what an object needs from its surroundings and its header rows, so the
// design in the case file can see them.
func needLines(o fritzing.Object) []string {
	var l []string
	for _, n := range o.Needs {
		var d []string
		if n.Face != nil {
			d = append(d, "face "+*n.Face)
		}
		if n.DepthMM != nil {
			d = append(d, num(*n.DepthMM)+" mm deep")
		}
		s := "needs: " + oneLine(n.Kind)
		if len(d) > 0 {
			s += " (" + strings.Join(d, ", ") + ")"
		}
		l = append(l, s)
	}
	for _, h := range o.Headers {
		var d []string
		if h.Pins != nil {
			d = append(d, fmt.Sprintf("%d pins", *h.Pins))
		}
		if h.Side != nil {
			d = append(d, "on "+*h.Side)
		}
		if h.PitchMM != nil {
			d = append(d, "pitch "+num(*h.PitchMM)+" mm")
		}
		if len(d) > 0 {
			l = append(l, "header: "+strings.Join(d, ", "))
		}
	}
	return l
}

// Parsed is what Parse reads back from a circuit.scad: the version it was made from, the sizes
// it holds and the line of each top-level variable (for locating an unknown in the file).
type Parsed struct {
	Sketch   string
	Version  int // 0 when the file has no version line
	Wiring   string
	Sizes    map[string][3]float64 // identifier -> size as written
	Openings map[string]string     // identifier -> the openings list as written
	Lines    map[string]int        // top-level variable -> 1-based line of its declaration
}

// Parse reads a circuit.scad. It is tolerant: a hand-edited file yields what it can.
func Parse(text string) Parsed {
	p := Parsed{Sizes: map[string][3]float64{}, Openings: map[string]string{}, Lines: map[string]int{}}
	if m := versionRe.FindStringSubmatch(text); m != nil {
		p.Sketch = unescape(m[1])
		p.Version, _ = strconv.Atoi(m[2])
	}
	for i, line := range strings.Split(text, "\n") {
		m := assignRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if _, seen := p.Lines[m[1]]; !seen {
			p.Lines[m[1]] = i + 1
		}
		if m[1] == "circuit_wiring" {
			if w := wiringRe.FindStringSubmatch(line); w != nil {
				p.Wiring = unescape(w[1])
			}
		}
		if o := openingsRe.FindStringSubmatch(line); o != nil {
			p.Openings[o[1]] = o[2]
		}
		if s := sizeRe.FindStringSubmatch(line); s != nil {
			if v, ok := parseVec3(s[2]); ok {
				p.Sizes[s[1]] = v
			}
		}
	}
	return p
}

var (
	versionRe  = regexp.MustCompile(`circuit_sketch = "((?:[^"\\]|\\.)*)"; circuit_version = (\d+);`)
	assignRe   = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*) = `)
	wiringRe   = regexp.MustCompile(`^circuit_wiring = "((?:[^"\\]|\\.)*)";`)
	sizeRe     = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)_size = \[([^\]]*)\];`)
	openingsRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)_openings = (.*);`)
)

// VariableFor names the circuit.scad variable that holds an unknown's value, or "" when the
// file has no line for it. title is empty for sketch-wide unknowns.
func VariableFor(title, field string) string {
	if title == "" {
		if field == "wiring" {
			return "circuit_wiring"
		}
		return ""
	}
	id := Ident(title)
	switch {
	case strings.HasPrefix(field, "size_mm"):
		return id + "_size"
	case field == "pcb_thickness_mm":
		return id + "_pcb"
	case strings.HasPrefix(field, "openings"):
		return id + "_openings"
	case field == "outside":
		return id + "_outside"
	}
	return ""
}

// Changes is what an import changed compared with the circuit.scad it replaces.
type Changes struct {
	FromVersion int          // version of the previous file, 0 when unknown
	Added       []string     // identifiers of parts that are new
	Removed     []string     // identifiers of parts that are gone
	Sizes       []SizeChange // parts in both whose size changed
	Openings    []string     // identifiers of parts in both whose openings changed
	WiringFrom  string       // the previous wiring, when it changed
}

// SizeChange is one part's size before and after.
type SizeChange struct {
	ID   string     `json:"id"`
	From [3]float64 `json:"from"`
	To   [3]float64 `json:"to"`
}

// Diff compares the previous file with the new one.
func Diff(prev, next Parsed) Changes {
	c := Changes{FromVersion: prev.Version}
	for _, id := range sortedKeys(next.Sizes) {
		old, ok := prev.Sizes[id]
		if !ok {
			c.Added = append(c.Added, id)
		} else if old != next.Sizes[id] {
			c.Sizes = append(c.Sizes, SizeChange{ID: id, From: old, To: next.Sizes[id]})
		}
	}
	for _, id := range sortedKeys(prev.Sizes) {
		if _, ok := next.Sizes[id]; !ok {
			c.Removed = append(c.Removed, id)
		}
	}
	for _, id := range sortedKeys(next.Sizes) {
		if old, ok := prev.Openings[id]; ok && old != next.Openings[id] {
			c.Openings = append(c.Openings, id)
		}
	}
	if prev.Wiring != "" && prev.Wiring != next.Wiring {
		c.WiringFrom = prev.Wiring
	}
	return c
}

// Empty reports whether nothing in the parts or the wiring changed.
func (c Changes) Empty() bool {
	return len(c.Added) == 0 && len(c.Removed) == 0 && len(c.Sizes) == 0 && len(c.Openings) == 0 && c.WiringFrom == ""
}

func sortedKeys(m map[string][3]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func typicalNumber(typical map[string]any, title, field string) (float64, error) {
	v, ok := typical[title+"\x00"+field]
	if !ok {
		return 0, fmt.Errorf("%s: %s is unknown and the hand-off gives no typical value", title, field)
	}
	f, ok := v.(float64)
	if !ok {
		return 0, fmt.Errorf("%s: typical value of %s is not a number", title, field)
	}
	return f, nil
}

func wiringSource(s string) string {
	switch s {
	case "default":
		return "default, confirm"
	case "":
		return "unknown"
	}
	return oneLine(s)
}

// sourceText says where a value came from; anything not measured is to be measured.
func sourceText(s string) string {
	switch s {
	case "":
		return "unknown, measure"
	case "measured":
		return s
	}
	return oneLine(s) + ", measure"
}

func unique(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func vec2(v [2]float64) string { return "[" + num(v[0]) + ", " + num(v[1]) + "]" }

func minus(base string, n float64) string {
	switch {
	case n == 0:
		return base
	case n < 0:
		return base + " + " + num(-n)
	}
	return base + " - " + num(n)
}

func plus(base, expr string) string { return base + " + " + expr }

// oneLine makes a value safe for a // comment.
func oneLine(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
}

// scadString quotes a value as an OpenSCAD string literal.
func scadString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

func unescape(s string) string {
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n", `\r`, "\r", `\t`, "\t").Replace(s)
}

// parseVec3 reads "a, b, c" as written by Generate.
func parseVec3(s string) ([3]float64, bool) {
	var v [3]float64
	parts := strings.Split(s, ",")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return v, false
		}
		v[i] = f
	}
	return v, true
}
