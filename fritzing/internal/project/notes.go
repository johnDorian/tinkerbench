package project

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// NotesFile holds the written wiring notes. It is an ordinary versioned project file, but it is
// not part of what Fritzing gets (render bundle) or what is downloaded as .fzz.
const NotesFile = "notes.md"

// EnclosureFile holds the decisions about the circuit's parts for the case (enclosure package): an
// ordinary versioned project file that is left out of the .fzz bundle, as notes.md is.
const EnclosureFile = "enclosure.json"

// EnclosureVersion is the sketch version enclosure.json was written against (its sketch_version):
// 0 when it has none or is not JSON, which reads as out of date once the sketch has been saved.
func EnclosureVersion(content []byte) int {
	var stamp struct {
		SketchVersion int `json:"sketch_version"`
	}
	if json.Unmarshal(content, &stamp) != nil {
		return 0
	}
	return stamp.SketchVersion
}

var stamp = regexp.MustCompile(`(?m)^<!-- written against sketch v([0-9]+) -->[ \t]*\r?\n?`)

// ParseNotes splits stored notes into the body and the sketch version they were written against
// (0 if there is no stamp).
func ParseNotes(stored string) (body string, version int) {
	m := stamp.FindStringSubmatch(stored)
	if m == nil {
		return strings.TrimSpace(stored), 0
	}
	version, _ = strconv.Atoi(m[1])
	return strings.TrimSpace(stamp.ReplaceAllString(stored, "")), version
}

// StampNotes prepares notes for storing: the body plus the version stamp. Empty notes give "".
func StampNotes(body string, version int) string {
	body, _ = ParseNotes(body)
	if body == "" {
		return ""
	}
	return fmt.Sprintf("<!-- written against sketch v%d -->\n%s\n", version, body)
}
