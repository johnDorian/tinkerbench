package fritzing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// fixture is the shared contract, also used by the Fritzing side.
const fixture = "testdata/enclosure-handoff.json"

func loadFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestFixtureDecodes decodes the fixture strictly: a field the Go types miss fails the test, so
// a format change on the Fritzing side is caught here.
func TestFixtureDecodes(t *testing.T) {
	dec := json.NewDecoder(bytes.NewReader(loadFixture(t)))
	dec.DisallowUnknownFields()
	var h Handoff
	if err := dec.Decode(&h); err != nil {
		t.Fatal(err)
	}
	if h.Format != FormatVersion || h.Sketch != "esp32c3-dht11-sensor" || h.SketchVersion != 1 {
		t.Fatalf("header = %+v", h)
	}
	if h.Wiring != "dupont" || h.WiringSource != "default" {
		t.Fatalf("wiring = %q (%s)", h.Wiring, h.WiringSource)
	}
	titles := []string{}
	for _, o := range h.Objects {
		titles = append(titles, o.Title)
	}
	if strings.Join(titles, ",") != "BAT1,DHT1,SW1,U1" {
		t.Fatalf("objects = %v", titles)
	}
	u1 := h.Objects[3]
	if u1.Size.Z != nil || u1.Size.X == nil || *u1.Size.X != 22.5 {
		t.Fatalf("U1 size = %+v", u1.Size)
	}
	if u1.PCBThickness == nil || *u1.PCBThickness != 1.0 {
		t.Fatalf("U1 pcb = %v", u1.PCBThickness)
	}
	if len(u1.Openings) != 1 || *u1.Openings[0].Face != "-x" || *u1.Openings[0].AtMM != [2]float64{9, 2.6} {
		t.Fatalf("U1 openings = %+v", u1.Openings)
	}
	if h.Objects[0].PCBThickness != nil || h.Objects[0].Openings == nil {
		t.Fatalf("BAT1: pcb must be null and openings an empty list: %+v", h.Objects[0])
	}
	if len(h.Unknowns) != 2 || h.Unknowns[0].Title != "" || h.Unknowns[0].Typical != "dupont" {
		t.Fatalf("unknowns = %+v", h.Unknowns)
	}
	if h.Unknowns[1].Typical != 4.5 {
		t.Fatalf("U1 typical = %v", h.Unknowns[1].Typical)
	}
}

func TestEnclosureFetchesSketch(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		if r.URL.Path != "/api/projects/esp32c3-dht11-sensor/enclosure" {
			http.NotFound(w, r)
			return
		}
		w.Write(loadFixture(t))
	}))
	defer srv.Close()

	h, err := New(srv.URL+"/").Enclosure(context.Background(), "esp32c3-dht11-sensor")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/projects/esp32c3-dht11-sensor/enclosure" || len(h.Objects) != 4 {
		t.Fatalf("path %q, objects %d", gotPath, len(h.Objects))
	}
}

func TestEnclosureErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/missing/enclosure"):
			http.NotFound(w, r)
		case strings.HasSuffix(r.URL.Path, "/broken/enclosure"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.HasSuffix(r.URL.Path, "/future/enclosure"):
			w.Write([]byte(`{"format": 2}`))
		default:
			w.Write([]byte(`{not json`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	ctx := context.Background()

	if _, err := c.Enclosure(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("404: err = %v, want ErrNotFound", err)
	}
	if _, err := c.Enclosure(ctx, "broken"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("500: err = %v", err)
	}
	if _, err := c.Enclosure(ctx, "future"); err == nil || !strings.Contains(err.Error(), "format 2") {
		t.Errorf("format 2: err = %v", err)
	}
	if _, err := c.Enclosure(ctx, "odd"); err == nil {
		t.Errorf("bad json: no error")
	}
	if _, err := New("http://127.0.0.1:1").Enclosure(ctx, "x"); err == nil {
		t.Errorf("unreachable: no error")
	}
}
