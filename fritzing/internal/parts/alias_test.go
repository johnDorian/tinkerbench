package parts

import (
	"strings"
	"testing"
)

func TestAliasTableIsConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range aliases {
		if seen[a.Number] {
			t.Errorf("alias %s listed twice", a.Number)
		}
		seen[a.Number] = true
		if a.Number != normalizeNumber(a.Number) || a.Target == "" || a.Desc == "" {
			t.Errorf("bad alias %+v", a)
		}
	}
	if len(aliasByNumber) != len(aliases) {
		t.Errorf("%d aliases, %d keys", len(aliases), len(aliasByNumber))
	}
}

func TestLookupAlias(t *testing.T) {
	for word, want := range map[string]string{"2n2222": "NPN-to92-ebc", "2N-2222": "NPN-to92-ebc", "irf 520": "1001ABDC04", "1N4007": "3254CBFC44diode"} {
		a, ok := LookupAlias(word)
		if !ok || a.Target != want {
			t.Errorf("LookupAlias(%q) = %+v %v, want %s", word, a, ok, want)
		}
	}
	if _, ok := LookupAlias("resistor"); ok {
		t.Error("a plain word is an alias")
	}
}

// Every alias must point at a part that is in the library and not obsolete: this needs Fritzing's
// parts.db (FRITZING_TEST_DATA).
func TestAliasTargetsAreInLibrary(t *testing.T) {
	c := open(t)
	for _, a := range aliases {
		p, err := c.Get(a.Target)
		if err != nil {
			t.Errorf("alias %s: %v", a.Number, err)
			continue
		}
		if p.Obsolete {
			t.Errorf("alias %s points at obsolete part %s", a.Number, a.Target)
		}
	}
	// the pinout notes depend on the parts' type property
	if p, _ := c.Get("2244EBEC10e"); !strings.Contains(p.Properties["type"], "CBE") {
		t.Errorf("BC547 target is not the CBE part: %v", p.Properties)
	}
	if p, _ := c.Get("NPN-to92-ebc"); !strings.Contains(p.Properties["type"], "EBC") {
		t.Errorf("2N2222 target is not the EBC part: %v", p.Properties)
	}
}

func TestSearchFindsAliases(t *testing.T) {
	c := open(t)
	hits, err := c.Search(Query{Text: "2N2222"})
	if err != nil || len(hits) == 0 {
		t.Fatalf("2N2222: %v %v", hits, err)
	}
	if hits[0].ModuleID != "NPN-to92-ebc" || !strings.Contains(hits[0].Alias, "2N2222 is not in the library") || !strings.Contains(hits[0].Alias, `"part number"`) {
		t.Errorf("2N2222 hit: %+v", hits[0])
	}

	hits, _ = c.Search(Query{Text: "bc547"})
	if len(hits) != 1 || hits[0].ModuleID != "2244EBEC10e" {
		t.Errorf("bc547: %+v", hits)
	}
	hits, _ = c.Search(Query{Text: "lm7805"})
	if len(hits) == 0 || hits[0].ModuleID != "1238DBDC00-voltage-reg_7805" {
		t.Errorf("lm7805: %+v", hits)
	}
	hits, _ = c.Search(Query{Text: "1n4005"})
	if len(hits) == 0 || hits[0].ModuleID != "3254CBFC44diode" {
		t.Errorf("1n4005: %+v", hits)
	}

	// a real word of the query still has to match: the alias narrows, it does not replace the search
	hits, _ = c.Search(Query{Text: "bc547 npn"})
	if len(hits) != 1 || hits[0].ModuleID != "2244EBEC10e" {
		t.Errorf("bc547 npn: %+v", hits)
	}
	hits, _ = c.Search(Query{Text: "bc547 pnp"})
	if len(hits) != 0 {
		t.Errorf("bc547 pnp matched: %+v", hits)
	}

	// the filters still apply to the alias
	hits, _ = c.Search(Query{Text: "2N2222", Family: "resistor"})
	if len(hits) != 0 {
		t.Errorf("alias ignored the family filter: %+v", hits)
	}
	// a library part that is found by its own name has no alias note
	hits, _ = c.Search(Query{Text: "NPN-Transistor", Limit: 3})
	for _, h := range hits {
		if h.Alias != "" {
			t.Errorf("alias note on a plain hit: %+v", h)
		}
	}
}
