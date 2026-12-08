package loot

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// valuableStatTypes sind die Itemtypen, für die der Regel-Editor wertvolle
// Eigenschaften anbietet. Sie stammen aus dem Itemkatalog (`scha`, `mcha`,
// `lcha`, `jewl`).
var valuableStatTypes = map[string]bool{"scha": true, "mcha": true, "lcha": true, "jewl": true}

func TestValuableStatsAreWellFormed(t *testing.T) {
	seenKeys := map[string]bool{}
	for _, entry := range ValuableStats() {
		if entry.Key == "" {
			t.Fatal("wertvolle Eigenschaft ohne Schlüssel")
		}
		if seenKeys[entry.Key] {
			t.Fatalf("doppelter Schlüssel %q", entry.Key)
		}
		seenKeys[entry.Key] = true
		if len(entry.StatIDs) == 0 {
			t.Fatalf("%s: keine itemstatcost-ID", entry.Key)
		}
		if entry.Min <= 0 {
			t.Fatalf("%s: Mindestwert muss positiv sein", entry.Key)
		}
		if len(entry.Types) == 0 {
			t.Fatalf("%s: keine Itemtypen", entry.Key)
		}
		for _, typeCode := range entry.Types {
			if !valuableStatTypes[typeCode] {
				t.Fatalf("%s: unbekannter Itemtyp %q", entry.Key, typeCode)
			}
		}
		for _, id := range entry.StatIDs {
			if id.Name == "" {
				t.Fatalf("%s: itemstatcost-ID %d ohne Zeilenschlüssel", entry.Key, id.ID)
			}
		}
	}
}

// TestValuableStatsMatchItemStatCost belegt jede kuratierte ID gegen den
// lokalen CASC-Extrakt. Ohne Extrakt bleibt der Test aus, damit der Katalog
// nicht heimlich aus fremden Quellen gepflegt wird.
func TestValuableStatsMatchItemStatCost(t *testing.T) {
	path := filepath.Join("..", "..", ".tmp", "d2r-excel", "itemstatcost.txt")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("itemstatcost-Extrakt fehlt (%v)", err)
	}
	names := map[uint16]string{}
	for index, line := range strings.Split(string(raw), "\n") {
		if index == 0 {
			continue
		}
		columns := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(columns) < 2 {
			continue
		}
		id, convErr := strconv.ParseUint(strings.TrimSpace(columns[1]), 10, 16)
		if convErr != nil {
			continue
		}
		names[uint16(id)] = strings.TrimSpace(columns[0])
	}
	for _, entry := range ValuableStats() {
		for _, id := range entry.StatIDs {
			name, ok := names[id.ID]
			if !ok {
				t.Fatalf("%s: itemstatcost-ID %d fehlt im Extrakt", entry.Key, id.ID)
			}
			if name != id.Name {
				t.Fatalf("%s: ID %d ist %q, erwartet %q", entry.Key, id.ID, name, id.Name)
			}
		}
	}
}
