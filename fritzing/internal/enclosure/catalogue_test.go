package enclosure

import (
	"strings"
	"testing"
)

// The catalogue holds exactly the four parts the example needs (v1); the rest of the seed list
// follows once the format has proved itself.
func TestBuiltinCatalogueIDs(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range cat.Entries {
		ids = append(ids, e.ID)
	}
	want := "esp32-c3-supermini dht11 holder-3xAAA slide-switch-ss12d00"
	if got := strings.Join(ids, " "); got != want {
		t.Errorf("ids = %q, want %q", got, want)
	}
}

// Every entry is complete, and its openings lie on the face of the object (the centre of the hole
// is on the face; the hole itself may run past the edge, as a plug's overmould does).
func TestEveryEntryIsComplete(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range cat.Entries {
		e := &cat.Entries[i]
		if problems := e.Problems(); len(problems) > 0 {
			t.Errorf("%s: %s", e.ID, strings.Join(problems, "; "))
		}
	}
}

func TestOpeningsOnFace(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	sw := cat.Lookup("slide-switch-ss12d00")
	if sw == nil || len(sw.Openings) != 1 {
		t.Fatalf("switch openings: %+v", sw)
	}
	// the lever is at the centre of the top face: 8.6 x 4.4 mm
	if o := sw.Openings[0]; *o.Face != "+z" || o.AtMM[0] != 4.3 || o.AtMM[1] != 2.2 {
		t.Errorf("lever opening = %+v", o)
	}
}

// A catalogue with broken entries is refused as a whole, with each problem named.
func TestLoadRefusesBrokenEntries(t *testing.T) {
	doc := func(entries ...string) string {
		return `{"format":1,"entries":[` + strings.Join(entries, ",") + `]}`
	}
	const good = `{"id":"p","name":"P","kind":"part","match":{"name_regexp":"p"},"size_mm":{"x":10,"y":10,"z":5},"openings":[],"headers":[],"needs":[]}`
	cases := map[string]struct {
		json string
		want string
	}{
		"opening off the face": {doc(`{"id":"p","name":"P","kind":"part","match":{"name_regexp":"p"},"size_mm":{"x":10,"y":10,"z":5},` +
			`"openings":[{"kind":"usb","face":"+x","at_mm":[11,2],"hole_mm":[3,3]}],"headers":[],"needs":[]}`), "not on the +x face"},
		"unknown z without typical": {doc(`{"id":"p","name":"P","kind":"part","match":{"name_regexp":"p"},"size_mm":{"x":10,"y":10,"z":null},` +
			`"ask":{"size_mm.z":"h"},"openings":[],"headers":[],"needs":[]}`), "no positive typical"},
		"unknown z without question": {doc(`{"id":"p","name":"P","kind":"part","match":{"name_regexp":"p"},"size_mm":{"x":10,"y":10,"z":null},` +
			`"typical":{"z":4},"openings":[],"headers":[],"needs":[]}`), "no question"},
		"no match rules": {doc(`{"id":"p","name":"P","kind":"part","match":{},"size_mm":{"x":10,"y":10,"z":5},"openings":[],"headers":[],"needs":[]}`), "no match rules"},
		"bad regexp":     {doc(`{"id":"p","name":"P","kind":"part","match":{"name_regexp":"("},"size_mm":{"x":10,"y":10,"z":5},"openings":[],"headers":[],"needs":[]}`), "name_regexp"},
		"bad kind":       {doc(`{"id":"p","name":"P","kind":"gizmo","match":{"name_regexp":"p"},"size_mm":{"x":10,"y":10,"z":5},"openings":[],"headers":[],"needs":[]}`), "kind"},
		"duplicate id":   {doc(good, good), "duplicate"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(c.json))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}
