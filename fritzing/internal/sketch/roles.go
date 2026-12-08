package sketch

import (
	"strings"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// Pin roles, by the connector's name and description: the placement keeps power nets on the rails and
// check_circuit reads the same roles.
const (
	RoleGround = "gnd" // a ground pin
)

// isGenericName is a connector name that tells nothing about the pin: "Pin 1", "pin3" or a number.
func isGenericName(name string) bool {
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		return true
	}
	return strings.HasPrefix(name, "PIN") && len(name) > 3 && name[3] >= '0' && name[3] <= '9'
}

// ConnectorRole classifies a connector of a part by its name: RoleGround, a supply rail ("5 V", "3.3 V",
// "VCC", "VIN") or "" for anything else (a transistor's gate is not ground).
func ConnectorRole(f *parts.FZP, module, connectorID string) string {
	for _, c := range f.Connectors {
		if c.ID != connectorID {
			continue
		}
		name := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(c.Name), " ", ""))
		desc := strings.ToLower(strings.TrimSpace(c.Description))
		// a name that says nothing ("Pin 1" of a 555) is read from the description
		if name != "" && !isGenericName(name) {
			// the name decides
		} else if desc == "ground" || strings.HasPrefix(desc, "ground ") && !strings.Contains(desc, "reference") {
			return RoleGround
		} else if strings.Contains(desc, "supply voltage") || strings.Contains(desc, "+vcc") {
			return "VCC"
		}
		switch {
		case name == "G" && (strings.Contains(desc, "gate") || strings.Contains(strings.ToLower(f.Title+module), "fet")):
			return ""
		case name == "G", name == "GND", name == "GROUND", name == "VSS", name == "AGND", name == "DGND", strings.HasPrefix(name, "GND"):
			return RoleGround
		case name == "5V", name == "+5V", name == "5V0", name == "VBUS", name == "USB5V":
			return "5 V"
		case name == "3V3", name == "3.3V", name == "+3V3", name == "3V":
			return "3.3 V"
		case name == "VIN":
			return "VIN"
		case name == "VCC", name == "VDD", name == "V+", name == "+V":
			return "VCC"
		}
	}
	return ""
}
