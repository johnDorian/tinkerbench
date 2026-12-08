package parts

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A perfboard is a plain board of holes on a 0.1 in (2.54 mm) grid. Fritzing draws it itself from
// its module id (<columns>.<rows>PerfboardModuleID), so the workbench writes the part definition and
// the artwork the way Fritzing 0.9.6 builds them (src/items/perfboard.cpp): one socket per hole,
// connector<rows-index*1000+column-index>, named "column.row" counted from 0 at the top-left.

const (
	PerfboardMinSize = 5   // Fritzing's range for columns and for rows
	PerfboardMaxSize = 199 // the artwork is sized in 0.1 in steps, so the board stays under 20 in
	// PerfboardPitchMM is the hole pitch.
	PerfboardPitchMM = 2.54
	// PerfboardTitle and PerfboardLabel are what Fritzing calls the part.
	PerfboardTitle = "basic single-sided perfboard"
	PerfboardLabel = "Perfboard"
	// PerfboardFamily is the family the parts library files perfboards under.
	PerfboardFamily = "Prototyping Board"
	// PerfboardLayer is the layer of a perfboard's artwork and holes (what Fritzing writes into the .fz).
	PerfboardLayer = "breadboardbreadboard"
	// perfboardPathFmt is where an instance names the definition: Fritzing's built-in resources.
	perfboardPathFmt = ":/resources/parts/core/%s.fzp"
)

var perfboardRe = regexp.MustCompile(`^(\d+)\.(\d+)PerfboardModuleID$`)

// PerfboardSize reads the columns and rows from a perfboard module id ("12.8PerfboardModuleID").
// ok is false for anything else, and for a size outside the range Fritzing accepts.
func PerfboardSize(moduleID string) (cols, rows int, ok bool) {
	m := perfboardRe.FindStringSubmatch(moduleID)
	if m == nil {
		return 0, 0, false
	}
	c, err1 := strconv.Atoi(m[1])
	r, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil || !inPerfboardRange(c) || !inPerfboardRange(r) {
		return 0, 0, false
	}
	return c, r, true
}

// IsPerfboardID reports whether a module id has the perfboard shape, whatever its size.
func IsPerfboardID(moduleID string) bool { return perfboardRe.MatchString(moduleID) }

// ParsePerfboardSize reads a size written as "12.8" (columns.rows).
func ParsePerfboardSize(s string) (cols, rows int, err error) {
	s = strings.TrimSpace(s)
	c, r, ok := strings.Cut(s, ".")
	if ok {
		cols, err1 := strconv.Atoi(c)
		rows, err2 := strconv.Atoi(r)
		if err1 == nil && err2 == nil && inPerfboardRange(cols) && inPerfboardRange(rows) {
			return cols, rows, nil
		}
	}
	return 0, 0, fmt.Errorf("perfboard size %q: give columns.rows, each from %d to %d (12.8 is 12 columns by 8 rows)", s, PerfboardMinSize, PerfboardMaxSize)
}

func inPerfboardRange(n int) bool { return n >= PerfboardMinSize && n <= PerfboardMaxSize }

// PerfboardModuleID is the module id of a perfboard with cols columns and rows rows.
func PerfboardModuleID(cols, rows int) string {
	return fmt.Sprintf("%d.%dPerfboardModuleID", cols, rows)
}

// PerfboardSizeString is the size property of such a board: "12.8".
func PerfboardSizeString(cols, rows int) string { return fmt.Sprintf("%d.%d", cols, rows) }

// PerfboardHoleConnector is the id of the connector of the hole at column jx, row iy (both from 0).
func PerfboardHoleConnector(jx, iy int) string { return fmt.Sprintf("connector%d", iy*1000+jx) }

// PerfboardHoleFromConnector reverses PerfboardHoleConnector; ok is false for other ids.
func PerfboardHoleFromConnector(id string) (jx, iy int, ok bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "connector"))
	if err != nil || !strings.HasPrefix(id, "connector") || n < 0 {
		return 0, 0, false
	}
	return n % 1000, n / 1000, true
}

// PerfboardFZP is the part definition of a perfboard, built in code (a 199 by 199 board has 39601
// sockets; parsing generated XML for that on every edit would be wasteful). Like Fritzing's own
// perfboards it has a breadboard view only. ok is false when the size is out of range.
func PerfboardFZP(cols, rows int) (*FZP, bool) {
	if !inPerfboardRange(cols) || !inPerfboardRange(rows) {
		return nil, false
	}
	id := PerfboardModuleID(cols, rows)
	f := &FZP{
		ModuleID:    id,
		Title:       PerfboardTitle,
		Label:       PerfboardLabel,
		Description: "A board of holes on a 0.1 in grid; each hole is a socket named column.row, counted from 0 at the top-left.",
		Connectors:  make([]FZPConnector, 0, cols*rows),
	}
	f.Props = []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:",chardata"`
	}{{"family", PerfboardFamily}, {"type", "Perfboard"}, {"size", PerfboardSizeString(cols, rows)}}
	bb := &f.Views.Breadboard
	bb.Layers.Image = fmt.Sprintf("breadboard/%d.%dperfboard.svg", cols, rows)
	bb.Layers.Layer = make([]struct {
		ID string `xml:"layerId,attr"`
	}, 1)
	bb.Layers.Layer[0].ID = PerfboardLayer
	for iy := 0; iy < rows; iy++ {
		for jx := 0; jx < cols; jx++ {
			c := FZPConnector{
				ID:          PerfboardHoleConnector(jx, iy),
				Name:        fmt.Sprintf("%d.%d", jx, iy),
				Type:        "female",
				Description: "perfboard socket",
			}
			c.Views.Breadboard.P = []Pin{{Layer: PerfboardLayer, SvgID: c.ID + "pin"}}
			f.Connectors = append(f.Connectors, c)
		}
	}
	f.indexConnectors()
	return f, true
}

// PerfboardFZPPath is the path an instance of a perfboard names for its definition.
func PerfboardFZPPath(moduleID string) string { return fmt.Sprintf(perfboardPathFmt, moduleID) }

// PerfboardSVG is the breadboard artwork of a perfboard: the board, its holes (the outline's inner
// subpaths) and one circle per hole that carries the pin's id and name. Units are Fritzing's 1000 per
// inch: the holes are 100 apart and the first is 100 from the corner.
func PerfboardSVG(cols, rows int) ([]byte, bool) {
	if !inPerfboardRange(cols) || !inPerfboardRange(rows) {
		return nil, false
	}
	var holes, pins strings.Builder
	for iy := 0; iy < rows; iy++ {
		top := 100 + 100*float64(iy)
		for jx := 0; jx < cols; jx++ {
			left := 100 + 100*float64(jx)
			fmt.Fprintf(&holes, "M%s,%sa17.5,17.5 0 1 0 35,0 17.5,17.5 0 1 0 -35,0z\n", ftoa(left-17.5), ftoa(top))
			fmt.Fprintf(&pins, "<circle fill=\"none\" cx=\"%s\" cy=\"%s\" connectorname=\"%d.%d\" stroke=\"#c49c59\" r=\"27.5\" id=\"%spin\" stroke-width=\"20\"/>\n",
				ftoa(left), ftoa(top), jx, iy, PerfboardHoleConnector(jx, iy))
		}
	}
	w := float64(cols+1) / 10 // inches
	h := float64(rows+1) / 10
	vbW, vbH := 100*float64(cols+1), 100*float64(rows+1)
	var b strings.Builder
	fmt.Fprintf(&b, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%sin\" height=\"%sin\" viewBox=\"0 0 %s %s\" >\n", ftoa(w), ftoa(h), ftoa(vbW), ftoa(vbH))
	b.WriteString("<g id=\"breadboardbreadboard\">\n")
	fmt.Fprintf(&b, "<path id=\"boardoutline\" stroke-width=\"0\" stroke=\"none\" fill=\"#deb675\" fill-opacity=\"1\" d=\"M0,0L%s,0 %s,%s 0,%sz\n%s\" />\n",
		ftoa(vbW), ftoa(vbW), ftoa(vbH), ftoa(vbH), holes.String())
	fmt.Fprintf(&b, "<path stroke-width=\"8\" stroke=\"#deb675\" fill=\"none\" stroke-opacity=\"1\" d=\"M4,4L%s,4 %s,%s 4,%sz\" />\n",
		ftoa(vbW-8), ftoa(vbW-8), ftoa(vbH-8), ftoa(vbH-8))
	b.WriteString(pins.String())
	b.WriteString("</g>\n</svg>\n")
	return []byte(b.String()), true
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// perfboardPart is the library entry of a perfboard of any size, built from the same definition.
func perfboardPart(moduleID string) (*Part, bool) {
	cols, rows, ok := PerfboardSize(moduleID)
	if !ok {
		return nil, false
	}
	return &Part{
		Hit: Hit{
			ModuleID:    moduleID,
			Title:       PerfboardTitle,
			Family:      PerfboardFamily,
			Description: fmt.Sprintf("%d columns by %d rows of holes; each hole is a connector named column.row from 0 at the top-left (connector list left out: one per hole)", cols, rows),
			Properties:  map[string]string{"size": PerfboardSizeString(cols, rows), "type": "Perfboard"},
			Source:      "library",
		},
		Label:   PerfboardLabel,
		FZPPath: PerfboardFZPPath(moduleID),
		Views:   []string{Breadboard},
	}, true
}
