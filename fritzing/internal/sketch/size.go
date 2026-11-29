package sketch

import (
	"bytes"
	"encoding/xml"
	"io"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// outlineShare is how much of the artwork the silkscreen fallback must cover to count as the board.
const outlineShare = 0.6

// ArtworkSize reads the physical size of one view's artwork. For PCB artwork (pcb true) it also
// finds the board outline: see parts.ViewSize for the rules. ok is false when the artwork has no
// usable width and height.
func ArtworkSize(svg []byte, pcb bool) (parts.ViewSize, bool) {
	info, ok := ParseSVG(svg)
	if !ok {
		return parts.ViewSize{}, false
	}
	out := parts.ViewSize{WidthMM: round2(pxToMM(info.W)), HeightMM: round2(pxToMM(info.H))}
	if !pcb {
		return out, true
	}
	if b, ok := info.elementBox("boardoutline"); ok {
		out.Outline, out.OutlineFrom = info.toMM(b), "boardoutline"
	} else if b, ok := info.elementBox("board"); ok {
		out.Outline, out.OutlineFrom = info.toMM(b), "board"
	} else if b, ok := info.silkscreenOutline(); ok {
		out.Outline, out.OutlineFrom = info.toMM(b), "silkscreen"
	}
	return out, true
}

// toMM turns a box in the artwork's user units into millimetres from its top-left corner.
func (s *SVGInfo) toMM(b box) *parts.Box {
	x0, y0 := (b.minX-s.vbX)*s.sx, (b.minY-s.vbY)*s.sy
	x1, y1 := (b.maxX-s.vbX)*s.sx, (b.maxY-s.vbY)*s.sy
	return &parts.Box{
		X: round2(pxToMM(x0)), Y: round2(pxToMM(y0)),
		W: round2(pxToMM(x1 - x0)), H: round2(pxToMM(y1 - y0)),
	}
}

// silkscreenOutline is the largest stroke-only shape inside the silkscreen layer, if it covers at
// least outlineShare of the artwork. Boards draw their edge there; a chip draws its body, so this is
// a guess the caller labels as one.
func (s *SVGInfo) silkscreenOutline() (box, bool) {
	dec := xml.NewDecoder(bytes.NewReader(s.data))
	dec.Strict = false
	stack := []aff{identity}
	inSilk := []bool{false}
	var best box
	bestArea := 0.0
	for {
		tok, err := dec.Token()
		if err == io.EOF || err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			at := map[string]string{}
			for _, a := range t.Attr {
				at[a.Name.Local] = a.Value
			}
			m := stack[len(stack)-1]
			if tr := at["transform"]; tr != "" {
				m = mul(m, parseTransform(tr))
			}
			in := inSilk[len(inSilk)-1] || at["id"] == "silkscreen"
			stack = append(stack, m)
			inSilk = append(inSilk, in)
			if in && at["fill"] == "none" {
				var b box
				addShape(&b, t.Name.Local, at, m)
				if a := boxArea(b); b.any && a > bestArea {
					best, bestArea = b, a
				}
			}
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
				inSilk = inSilk[:len(inSilk)-1]
			}
		}
	}
	artwork := (s.W / s.sx) * (s.H / s.sy) // the viewBox area in user units
	if bestArea == 0 || bestArea < outlineShare*artwork {
		return box{}, false
	}
	return best, true
}

func boxArea(b box) float64 {
	if !b.any {
		return 0
	}
	return (b.maxX - b.minX) * (b.maxY - b.minY)
}
