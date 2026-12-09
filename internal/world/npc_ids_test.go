package world

import "testing"

func TestDarkStalkerID(t *testing.T) {
	if DarkStalker != 45 {
		t.Fatalf("DarkStalker = %d, want 45 (d2go npc iota)", DarkStalker)
	}
}

func TestAct1TownNPCIDs(t *testing.T) {
	if DeckardCain != 265 || Akara != 148 || Charsi != 154 || Kashya != 150 {
		t.Fatalf("town NPC IDs = %d/%d/%d/%d", DeckardCain, Akara, Charsi, Kashya)
	}
}

func TestAct3TownVendorIDs(t *testing.T) {
	if Hratli != 253 || Alkor != 254 || Ormus != 255 {
		t.Fatalf("Act-3 vendor IDs = %d/%d/%d, want 253/254/255 (monstats)", Hratli, Alkor, Ormus)
	}
	for id, want := range map[uint32]string{Hratli: "Hratli", Alkor: "Alkor", Ormus: "Ormus"} {
		if got := LookupNPCName(id); got != want {
			t.Fatalf("LookupNPCName(%d) = %q, want %q", id, got, want)
		}
	}
}
