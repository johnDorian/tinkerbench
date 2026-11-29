package parts

import (
	"strings"
)

// Alias says which generic library part stands in for a common part number. Fritzing's library has
// the generic (NPN-Transistor, Rectifier Diode, ...), not the part people buy, so a search for
// 2N2222 finds nothing. The alias finds the generic part and says so in the hit, so the agent sets
// the real number as the "part number" property.
type Alias struct {
	Number string // the part number, upper case without spaces or dashes
	Target string // module id of the generic part in parts.db
	Desc   string // what the generic part is, with the pins that matter
}

// aliases are checked against parts.db by the tests; every Target must be in the library.
var aliases = []Alias{
	// NPN transistors. The generic EBC part has the pins of 2N2222 and 2N3904 (E-B-C); BC547 has
	// C-B-E, which is the CBE part (its type property says so).
	{"2N2222", "NPN-to92-ebc", "NPN transistor, TO-92, pins E-B-C"},
	{"2N2222A", "NPN-to92-ebc", "NPN transistor, TO-92, pins E-B-C"},
	{"2N3904", "NPN-to92-ebc", "NPN transistor, TO-92, pins E-B-C"},
	{"BC337", "NPN-to92-ebc", "NPN transistor, TO-92; pins not checked against the BC337 datasheet"},
	{"BC547", "2244EBEC10e", "NPN transistor, TO-92, pins C-B-E"},
	{"BC547B", "2244EBEC10e", "NPN transistor, TO-92, pins C-B-E"},
	// PNP transistors
	{"2N3906", "2244EBEC21e", "PNP transistor, TO-92, pins E-B-C"},
	{"BC557", "PNP-CBE", "PNP transistor, TO-92, pins C-B-E"},
	{"BC557B", "PNP-CBE", "PNP transistor, TO-92, pins C-B-E"},
	// rectifier diodes: 1A, the 1N400x family differ only in voltage
	{"1N4001", "3254CBFC44diode", "rectifier diode, 1 A, 300 mil through-hole"},
	{"1N4002", "3254CBFC44diode", "rectifier diode, 1 A, 300 mil through-hole"},
	{"1N4003", "3254CBFC44diode", "rectifier diode, 1 A, 300 mil through-hole"},
	{"1N4004", "3254CBFC44diode", "rectifier diode, 1 A, 300 mil through-hole"},
	{"1N4005", "3254CBFC44diode", "rectifier diode, 1 A, 300 mil through-hole"},
	{"1N4006", "3254CBFC44diode", "rectifier diode, 1 A, 300 mil through-hole"},
	{"1N4007", "3254CBFC44diode", "rectifier diode, 1 A, 300 mil through-hole"},
	// small-signal diode: the library's 1N4148 footprint (a SparkFun part)
	{"1N4148", "SparkFun-DiscreteSemi-DIODE-1N4148_v2", "small-signal diode, 1N4148 footprint"},
	// N-channel power MOSFETs (TO-220, pins gate, drain, source)
	{"IRLZ44N", "1001ABDC04", "N-channel MOSFET, TO-220, pins gate, drain, source"},
	{"IRFZ44N", "1001ABDC04", "N-channel MOSFET, TO-220, pins gate, drain, source"},
	{"IRF520", "1001ABDC04", "N-channel MOSFET, TO-220, pins gate, drain, source"},
	{"IRF540", "1001ABDC04", "N-channel MOSFET, TO-220, pins gate, drain, source"},
	// 5 V linear regulator (TO-220, pins input, GND, output)
	{"LM7805", "1238DBDC00-voltage-reg_7805", "5 V regulator, TO-220, pins input, GND, output"},
	{"L7805", "1238DBDC00-voltage-reg_7805", "5 V regulator, TO-220, pins input, GND, output"},
	{"7805", "1238DBDC00-voltage-reg_7805", "5 V regulator, TO-220, pins input, GND, output"},
	// timers
	{"NE555", "1001AAAB555Timer", "555 timer, DIP-8"},
	{"LM555", "1001AAAB555Timer", "555 timer, DIP-8"},
}

var aliasByNumber = func() map[string]Alias {
	m := make(map[string]Alias, len(aliases))
	for _, a := range aliases {
		m[a.Number] = a
	}
	return m
}()

// normalizeNumber makes "2n-2222" and "2N2222" the same key.
func normalizeNumber(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
}

// LookupAlias returns the generic part for a part number typed as one search word.
func LookupAlias(word string) (Alias, bool) {
	a, ok := aliasByNumber[normalizeNumber(word)]
	return a, ok
}
