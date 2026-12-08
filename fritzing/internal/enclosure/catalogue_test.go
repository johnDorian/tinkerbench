package enclosure

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// The catalogue's ids, in the order the entries are listed.
func TestBuiltinCatalogueIDs(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range cat.Entries {
		ids = append(ids, e.ID)
	}
	want := "esp32-c3-supermini dht11 holder-3xAAA slide-switch-ss12d00 " +
		"esp32-devkit-30 esp32-devkit-38 wemos-d1-mini arduino-nano arduino-pro-mini raspberry-pi-pico " +
		"dht22 bme280-bmp280-breakout ds18b20-to92 ds18b20-probe pir-hc-sr501 hc-sr04 " +
		"holder-1xAA holder-2xAA holder-3xAA holder-4xAA holder-1xAAA holder-2xAAA holder-4xAAA holder-18650 tp4056 lipo-pouch " +
		"tactile-button-6mm tactile-button-12mm led-3mm led-5mm oled-096-128x64"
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

// Every entry with an unknown size has a typical value and a question for it, and every opening
// says how far it protrudes. Entries without a size question are not asked about anything.
func TestCatalogueAsksAndProtrusions(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range cat.Entries {
		e := &cat.Entries[i]
		for _, ax := range []struct {
			name string
			v    *float64
		}{{"x", e.SizeMM.X}, {"y", e.SizeMM.Y}, {"z", e.SizeMM.Z}} {
			if ax.v != nil {
				continue
			}
			if strings.TrimSpace(e.Ask["size_mm."+ax.name]) == "" {
				t.Errorf("%s: size_mm.%s is null without a question", e.ID, ax.name)
			}
		}
		for j, o := range e.Openings {
			if o.ProtrudesMM == nil {
				t.Errorf("%s: openings[%d] has no protrudes_mm", e.ID, j)
			}
		}
	}
	sw := cat.Lookup("esp32-c3-supermini")
	if sw == nil || *sw.Openings[0].ProtrudesMM != 0.8 {
		t.Errorf("SuperMini USB-C shell protrudes: %+v", sw)
	}
	if sw := cat.Lookup("slide-switch-ss12d00"); sw == nil || *sw.Openings[0].ProtrudesMM != 0 {
		t.Errorf("slide switch lever protrudes: %+v", sw)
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
			`"openings":[{"kind":"usb","face":"+x","at_mm":[11,2],"hole_mm":[3,3],"protrudes_mm":0}],"headers":[],"needs":[]}`), "not on the +x face"},
		"opening without protrusion": {doc(`{"id":"p","name":"P","kind":"part","match":{"name_regexp":"p"},"size_mm":{"x":10,"y":10,"z":5},` +
			`"openings":[{"kind":"usb","face":"+x","at_mm":[5,2],"hole_mm":[3,3]}],"headers":[],"needs":[]}`), "protrudes_mm is needed"},
		"negative protrusion": {doc(`{"id":"p","name":"P","kind":"part","match":{"name_regexp":"p"},"size_mm":{"x":10,"y":10,"z":5},` +
			`"openings":[{"kind":"usb","face":"+x","at_mm":[5,2],"hole_mm":[3,3],"protrudes_mm":-1}],"headers":[],"needs":[]}`), "protrudes_mm is needed"},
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

// A module id belongs to one entry only: the first hit would otherwise decide silently.
func TestModuleIDsBelongToOneEntry(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	owner := map[string]string{}
	for _, e := range cat.Entries {
		for _, m := range e.Match.Modules {
			if prev, dup := owner[m]; dup {
				t.Errorf("module %q is listed by %s and %s", m, prev, e.ID)
			}
			owner[m] = e.ID
		}
	}
}

// Names that people and vendors use for imported parts, each with the one entry it should reach
// (or none). The name rules are tried on the title and the label of the .fzp.
func TestImportedNamesMatchOneEntry(t *testing.T) {
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"ESP32 DevKit":                       "esp32-devkit-30",
		"ESP32 DevKit V1":                    "esp32-devkit-30",
		"ESP32 DevKit V1 30-pin":             "esp32-devkit-30",
		"ESP32 DevKit (30 pin)":              "esp32-devkit-30",
		"ESP32 DevKit 38 pin":                "esp32-devkit-38",
		"ESP32 DevKit V1 38-pin":             "esp32-devkit-38",
		"ESP32-DevKitC":                      "",
		"ESP32-C3 SuperMini":                 "esp32-c3-supermini",
		"Wemos D1 mini":                      "wemos-d1-mini",
		"D1 mini":                            "wemos-d1-mini",
		"WeMos D1 Mini Battery Shield":       "",
		"Arduino Nano":                       "arduino-nano",
		"Arduino Nano v3.0":                  "arduino-nano",
		"Arduino Pro Mini 3.3V":              "",
		"Arduino Pro Mini (3.3V)":            "arduino-pro-mini",
		"Arduino Pro Mini v13":               "arduino-pro-mini",
		"Raspberry Pi Pico":                  "raspberry-pi-pico",
		"Raspberry Pi Pico W":                "raspberry-pi-pico",
		"Modified Pico":                      "",
		"DHT22":                              "dht22",
		"AM2302":                             "dht22",
		"DHT11":                              "dht11",
		"BME280 Breakout":                    "bme280-bmp280-breakout",
		"BMP280 module":                      "bme280-bmp280-breakout",
		"BMP180 Breakout (GY-68)":            "",
		"DS18B20":                            "ds18b20-to92",
		"DS18B20 1-Wire Temperature Sensor":  "ds18b20-to92",
		"DS18B20 waterproof probe":           "ds18b20-probe",
		"DS18B20 stainless probe":            "ds18b20-probe",
		"HC-SR501 PIR":                       "pir-hc-sr501",
		"PIR sensor":                         "",
		"HC-SR04":                            "hc-sr04",
		"HC-SR04 Ultrasonic Distance Sensor": "hc-sr04",
		"US-100 Ultrasonic Distance Sensor":  "",
		"1 x AA battery holder":              "holder-1xAA",
		"2 x AA holder":                      "holder-2xAA",
		"2xAA battery box":                   "holder-2xAA",
		"AA x 3 holder":                      "holder-3xAA",
		"4 x AA battery mount":               "holder-4xAA",
		"1 x AAA battery holder":             "holder-1xAAA",
		"2 x AAA battery holder":             "holder-2xAAA",
		"2 x AAA":                            "",
		"4 x AAA Battery Mount":              "holder-4xAAA",
		"18650 holder":                       "holder-18650",
		"1x 18650 holder":                    "holder-18650",
		"2 x 18650 holder":                   "",
		"TP4056 module":                      "tp4056",
		"TP4056 Li-ion charger":              "tp4056",
		"LIPO-1000mAh":                       "lipo-pouch",
		"LIPO-110mAh":                        "lipo-pouch",
		"USB LiPoly Charger":                 "",
		"Tactile button 6mm":                 "tactile-button-6mm",
		"6 mm tact switch":                   "tactile-button-6mm",
		"Tactile button 12 mm":               "tactile-button-12mm",
		"12mm tactile push button":           "tactile-button-12mm",
		"Pushbutton":                         "",
		"Red LED - 3mm":                      "led-3mm",
		"LED 3 mm":                           "led-3mm",
		"Red LED - 5mm":                      "led-5mm",
		"LED 5mm":                            "led-5mm",
		"Grove OLED 128x96":                  "",
		"SSD1306 OLED":                       "oled-096-128x64",
		"0.96 inch OLED display":             "oled-096-128x64",
		"0,96\" OLED":                        "oled-096-128x64",
	}
	for title, want := range cases {
		var got []string
		for i := range cat.Entries {
			e := &cat.Entries[i]
			if re := e.Match.re; re != nil && (re.MatchString(title)) {
				got = append(got, e.ID)
			}
		}
		if len(got) > 1 {
			t.Errorf("%q matches %v: ambiguous", title, got)
			continue
		}
		var gotID string
		if len(got) == 1 {
			gotID = got[0]
		}
		if gotID != want {
			t.Errorf("%q matches %q, want %q", title, gotID, want)
		}
	}
}

// libraryDir is the parts library folder (parts.db and parts/); the test skips without it.
func libraryDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("FRITZING_TEST_DATA")
	if dir == "" {
		t.Skip("FRITZING_TEST_DATA not set")
	}
	return dir
}

// libraryPart opens the real parts library, or skips the test without FRITZING_TEST_DATA.
func libraryPart(t *testing.T) *parts.Catalog {
	t.Helper()
	dir := libraryDir(t)
	lib, err := parts.Open(filepath.Join(dir, "parts.db"), filepath.Join(dir, "parts"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	return lib
}

// levelMatches lists the entries a part matches at each level of the matching rules, as find
// tries them: by module id, then by name pattern (title or label). Family rules are not used by
// any entry yet, so they are not counted here.
func levelMatches(c *Catalogue, module string, f *parts.FZP) (byModule, byName []string) {
	for i := range c.Entries {
		e := &c.Entries[i]
		for _, m := range e.Match.Modules {
			if m == module {
				byModule = append(byModule, e.ID)
				break
			}
		}
		if re := e.Match.re; re != nil && f != nil && (re.MatchString(f.Title) || re.MatchString(f.Label)) {
			byName = append(byName, e.ID)
		}
	}
	return byModule, byName
}

// Every module id in the catalogue is a part of the real library, and it parses.
func TestCatalogueModuleIDsResolve(t *testing.T) {
	lib := libraryPart(t)
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for i := range cat.Entries {
		for _, m := range cat.Entries[i].Match.Modules {
			n++
			if _, _, err := lib.FZP(m); err != nil {
				t.Errorf("%s: module %q does not resolve: %v", cat.Entries[i].ID, m, err)
			}
		}
	}
	if n == 0 {
		t.Error("no module ids to check")
	}
}

// A few well-known core parts match the entry they are meant for, and the parts that are not
// meant for any entry match none. No part matches two entries at the same level.
func TestWellKnownCorePartsMatch(t *testing.T) {
	lib := libraryPart(t)
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"Arduino Nano3(fix)":                           "arduino-nano",
		"WeMos_D1_mini_fixed":                          "wemos-d1-mini",
		"Arduino-Pro-Mini.5v":                          "arduino-pro-mini",
		"SparkFun_BME280_Breakout":                     "bme280-bmp280-breakout",
		"hc-sr0489a24442a28f4051a3a8757dd4825d87":      "hc-sr04",
		"DS18B20_fixed":                                "ds18b20-to92",
		"3mmColorLEDModuleID":                          "led-3mm",
		"5mmColorLEDModuleID":                          "led-5mm",
		"c7c8e292b3beec531de0c51f2576d329":             "holder-4xAAA",
		"1000AFDF10011leg":                             "holder-2xAA",
		"Electromechanical-BATTERY-2-AA":               "holder-2xAA",
		"Electromechanical-BATTERY-2-AAA":              "holder-2xAAA",
		"SparkFun-Electromechanical-LIPO-OUTLINE-1100": "lipo-pouch",
		"SparkFun-Electromechanical-SWITCH-SPDT-PTH":   "slide-switch-ss12d00",
		"20A9BBEE34_ST":                                "", // Pushbutton: no entry yet
		"LiPo-USB-Charger-v21":                         "", // a LiPo charger, not a TP4056
		"77c36646df552e9fe72f360837f556ccleg":          "", // Battery block 9V
	}
	for module, want := range cases {
		f, _, err := lib.FZP(module)
		if err != nil {
			t.Errorf("%s: %v", module, err)
			continue
		}
		byModule, byName := levelMatches(cat, module, f)
		if len(byModule) > 1 || len(byName) > 1 {
			t.Errorf("%s (%s): ambiguous: by module %v, by name %v", module, f.Title, byModule, byName)
			continue
		}
		got := ""
		switch {
		case len(byModule) == 1:
			got = byModule[0]
		case len(byName) == 1:
			got = byName[0]
		}
		if got != want {
			t.Errorf("%s (%s) matches %q, want %q", module, f.Title, got, want)
		}
	}
}

// No core part matches two entries at the same level: find would take the first one silently.
func TestNoCorePartMatchesTwoEntries(t *testing.T) {
	dir := filepath.Join(libraryDir(t), "parts", "core")
	cat, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.fzp"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no core parts in %s: %v", dir, err)
	}
	var clashes []string
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parts.ParseFZP(b)
		if err != nil {
			continue // a broken definition is not this test's business
		}
		byModule, byName := levelMatches(cat, f.ModuleID, f)
		if len(byModule) > 1 || len(byName) > 1 {
			clashes = append(clashes, f.ModuleID+" ("+f.Title+"): by module "+strings.Join(byModule, ",")+"; by name "+strings.Join(byName, ","))
		}
	}
	sort.Strings(clashes)
	if len(clashes) > 0 {
		t.Errorf("%d core parts match two entries:\n%s", len(clashes), strings.Join(clashes, "\n"))
	}
}
