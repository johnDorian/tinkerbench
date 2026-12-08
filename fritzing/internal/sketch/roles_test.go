package sketch

import (
	"testing"

	"github.com/johnDorian/tinkerbench/fritzing/internal/parts"
)

// A generic connector name is read from the description: a 555's "Pin 1" is ground, its "Pin 8" supply.
func TestConnectorRoleReadsDescriptionOfGenericName(t *testing.T) {
	f := &parts.FZP{Connectors: []parts.FZPConnector{
		{ID: "connector0", Name: "Pin 1", Description: "Ground"},
		{ID: "connector7", Name: "Pin 8", Description: "+Vcc Supply Voltage"},
		{ID: "connector3", Name: "Pin 4", Description: "Reset"},
		{ID: "connector9", Name: "GND", Description: "anything"},
		{ID: "connector8", Name: "Gate", Description: "Ground reference gate"},
	}}
	cases := map[string]string{"connector0": RoleGround, "connector7": "VCC", "connector3": "", "connector9": RoleGround, "connector8": ""}
	for id, want := range cases {
		if got := ConnectorRole(f, "x", id); got != want {
			t.Errorf("%s: role %q, want %q", id, got, want)
		}
	}
}
