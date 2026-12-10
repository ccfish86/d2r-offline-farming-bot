package loot

import (
	"os"
	"path/filepath"
	"reflect"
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

// TestStatFixedPointShiftMatchesItemStatCost belegt die Festkomma-Tabelle gegen
// den lokalen CASC-Extrakt: Jede Zeile mit `ValShift > 0` muss exakt mit
// demselben Schiebewert in [statFixedPointShift] stehen. Ohne Extrakt bleibt
// der Test aus, damit die Tabelle nicht heimlich aus fremden Quellen wächst.
func TestStatFixedPointShiftMatchesItemStatCost(t *testing.T) {
	const valShiftColumn = 17
	path := filepath.Join("..", "..", ".tmp", "d2r-excel", "itemstatcost.txt")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("itemstatcost-Extrakt fehlt (%v)", err)
	}
	want := map[uint16]uint8{}
	for index, line := range strings.Split(string(raw), "\n") {
		if index == 0 {
			continue
		}
		columns := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(columns) <= valShiftColumn {
			continue
		}
		id, convErr := strconv.ParseUint(strings.TrimSpace(columns[1]), 10, 16)
		if convErr != nil {
			continue
		}
		shift, shiftErr := strconv.ParseUint(strings.TrimSpace(columns[valShiftColumn]), 10, 8)
		if shiftErr != nil || shift == 0 {
			continue
		}
		want[uint16(id)] = uint8(shift)
	}
	if len(want) == 0 {
		t.Fatal("Extrakt enthält keine Zeile mit ValShift > 0")
	}
	if !reflect.DeepEqual(want, statFixedPointShift) {
		t.Fatalf("statFixedPointShift = %v, Extrakt verlangt %v", statFixedPointShift, want)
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
