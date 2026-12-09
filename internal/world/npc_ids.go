package world

import "time"

// Monster is an interpreted living monster entity.
type Monster struct {
	NPCID           uint32
	UnitID          uint32
	Position        Position
	Name            string
	MonsterTypeFlag uint8
	IsHovered       bool // True when the hover buffer confirms this unit under the cursor.
}

// CowCorpse is a directly observed, current-snapshot corpse that may be
// considered by the cow task. It is not cast authority by itself: callers must
// also bind its UnitID to the current State generation.
type CowCorpse struct {
	NPCID              uint32
	UnitID             uint32
	Position           Position
	Name               string
	MonsterTypeFlag    uint8
	ObservedAt         time.Time
	SnapshotGeneration uint64
	Consumed           bool
	ConsumptionKnown   bool
}

// DarkStalker is the Countess base NPC type (d2go npc.ID iota 45; file line ≠ iota value).
const DarkStalker uint32 = 45

const (
	// ArcaneSpecter is the hostile Specter/Ghost family used by Summoner route clear.
	ArcaneSpecter uint32 = 40
	// ArcaneHellClan is the hostile Hell Clan family used by Summoner route clear.
	ArcaneHellClan uint32 = 56
	// ArcaneGhoulLord is the hostile Ghoul Lord family used by Summoner route clear.
	ArcaneGhoulLord uint32 = 131
	// DeckardCain is the live-validated Rogue Encampment `cain5` NPC ID.
	DeckardCain uint32 = 265
	// CainAct3 is the monstats row `cain3`. Welche Stadt welche Cain-Variante
	// spawnt, legt das Spiel fest; Kurast Docks nutzt nicht `cain5`.
	CainAct3 uint32 = 245
	// Akara is the Act-1 potion, scroll, and sell vendor NPC ID.
	Akara uint32 = 148
	// Charsi is the Act-1 repair vendor NPC ID.
	Charsi uint32 = 154
	// Kashya is the Act-1 hireling revive NPC ID from monstats (`kashya` / 150).
	Kashya uint32 = 150
	// Hratli is the Act-3 Kurast Docks blacksmith vendor from monstats
	// (`hratli` / 253). `npc.txt` lists it with the Act-3 questflag group 17.
	Hratli uint32 = 253
	// Alkor is the Act-3 Kurast Docks gambling and potion vendor from monstats
	// (`alkor` / 254).
	Alkor uint32 = 254
	// Ormus is the Act-3 Kurast Docks magic vendor from monstats (`ormus` / 255).
	Ormus uint32 = 255
)

// SuperUniqueMonsterFlag is the unitData flag for super-unique monsters in d2go.
const SuperUniqueMonsterFlag uint8 = 10

// cainNPCIDs hält alle monstats-Varianten aus `cain1`…`cain6`. Die Stadtzuordnung
// ist spielintern, deshalb fragt [State.FindCain] jede Variante ab, statt eine
// bestimmte Stadt zu raten.
var cainNPCIDs = []uint32{146, 244, 245, 246, 265, 520}

// IsCainNPCID reports whether id is one of the monstats Cain variants.
func IsCainNPCID(id uint32) bool {
	for _, cain := range cainNPCIDs {
		if cain == id {
			return true
		}
	}
	return false
}

// LookupNPCName returns a display name for known Countess-route NPC IDs.
func LookupNPCName(id uint32) string {
	if name := generatedNPCNames[id]; name != "" {
		return name
	}
	if IsCainNPCID(id) {
		return "Deckard Cain"
	}
	switch id {
	case ArcaneSpecter:
		return "Specter"
	case ArcaneHellClan:
		return "Hell Clan"
	case ArcaneGhoulLord:
		return "Ghoul Lord"
	case DarkStalker:
		return "Dark Stalker"
	case DeckardCain:
		return "Deckard Cain"
	case Akara:
		return "Akara"
	case Charsi:
		return "Charsi"
	case Kashya:
		return "Kashya"
	case Hratli:
		return "Hratli"
	case Alkor:
		return "Alkor"
	case Ormus:
		return "Ormus"
	}
	return ""
}
