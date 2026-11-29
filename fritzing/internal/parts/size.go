package parts

// Box is a rectangle in millimetres, X and Y from the top-left corner of the artwork.
type Box struct {
	X float64 `json:"x_mm"`
	Y float64 `json:"y_mm"`
	W float64 `json:"width_mm"`
	H float64 `json:"height_mm"`
}

// ViewSize is the physical size of one view's artwork. The size is what the artwork's width and
// height say (Fritzing draws the artwork at that size on the 1:1 scale of its scene).
//
// For PCB artwork Outline is the board outline, where one could be found, and OutlineFrom says how:
//   - "boardoutline": an element with id boardoutline (Fritzing's board shapes; the board group
//     holds it),
//   - "board": a group with id board (the outline is the box round its contents),
//   - "silkscreen": the largest stroke-only shape in the silkscreen layer, when it covers at least
//     60% of the artwork. That is a guess: a chip's package outline passes too, so check it.
type ViewSize struct {
	WidthMM     float64 `json:"width_mm"`
	HeightMM    float64 `json:"height_mm"`
	Outline     *Box    `json:"outline_mm,omitempty"`
	OutlineFrom string  `json:"outline_from,omitempty"`
}
