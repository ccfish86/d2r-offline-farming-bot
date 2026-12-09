package memory

// Countess-relevant entity ID allowlists. IDs must stay in sync with internal/world/*_ids.go.

// SuperUniqueMonsterFlag is the unitData type flag for super-unique monsters (d2go getMonsterType).
const SuperUniqueMonsterFlag uint8 = 10

// IsCountessNPCID reports whether id is the Dark Stalker base type (d2go npc iota 45).
// Use [IsCountessMonsterCandidate] for probe enumeration (super-unique flag).
func IsCountessNPCID(id uint32) bool {
	return id == 45
}

// IsCountessMonsterCandidate reports whether a living monster unit should appear in the Countess probe snapshot.
// Super-uniques (flag 10) are included regardless of NPC id so The Countess is found even when her base type is not 51.
func IsCountessMonsterCandidate(_ uint32, monsterTypeFlag uint8) bool {
	return monsterTypeFlag == SuperUniqueMonsterFlag
}

// runtimeTownNPCIDs hält die städtischen NPCs, die die Startpassagen brauchen.
// Die Cain-Einträge sind die monstats-Zeilen `cain1`…`cain6`: Welche Stadt welche
// Variante spawnt, ist spielintern, deshalb werden alle Varianten geführt. Ohne
// `cain3`/`ormus` bleibt `FindNPC` in Kurast Docks leer und die Akt-3-Passage
// endet sofort mit `town_intake_cain_not_found`.
var runtimeTownNPCIDs = map[uint32]bool{
	146: true, // cain1
	244: true, // cain2
	245: true, // cain3
	246: true, // cain4
	265: true, // cain5
	520: true, // cain6
	148: true, // akara
	150: true, // kashya
	154: true, // charsi
	253: true, // hratli
	254: true, // alkor
	255: true, // ormus
}

// IsRuntimeMonsterCandidate reports whether a living unit is required by current run or Town features.
func IsRuntimeMonsterCandidate(id uint32, monsterTypeFlag uint8) bool {
	if IsCountessMonsterCandidate(id, monsterTypeFlag) {
		return true
	}
	if IsPostBossCleanupNPCID(id) {
		return true
	}
	if _, ok := runtimeBossNPCIDs[id]; ok {
		return true
	}
	if _, ok := runtimeLowerKurastMonsterNPCIDs[id]; ok {
		return true
	}
	if _, ok := runtimePhase20MonsterNPCIDs[id]; ok {
		return true
	}
	return runtimeTownNPCIDs[id]
}

func isRuntimePriorityMonsterCandidate(id uint32, monsterTypeFlag uint8) bool {
	if IsCountessMonsterCandidate(id, monsterTypeFlag) {
		return true
	}
	if _, ok := runtimeBossNPCIDs[id]; ok {
		return true
	}
	if _, ok := runtimePhase20PriorityNPCIDs[id]; ok {
		return true
	}
	return runtimeTownNPCIDs[id]
}

// IsPostBossCleanupNPCID reports whether id is a hostile base type that can
// accompany Summoner or Nihlathak post-boss cleanup. Countess skips cleanup
// because many Tower Cellar hostiles sit behind walls and waste the budget.
// The allowlist intentionally excludes player summons and unrelated monster
// units.
func IsPostBossCleanupNPCID(id uint32) bool {
	switch id {
	case 40, 56, 131: // Arcane Sanctuary.
		return true
	case 295, 438, 458, 472, 546, 547, 551, 552, 553, 554, 555, 578, 597, 631, 656, 659, 662, 682, 685: // Halls of Vaught and spawned minions.
		return true
	default:
		return false
	}
}

// IsCountessTowerNPCID reports tower-area trash monster NPC ids (Forgotten Tower cellars).
func IsCountessTowerNPCID(id uint32) bool {
	switch id {
	case 43, 44, 45, 46, 47: // DarkHunter … FleshHunter (d2go npc iota)
		return true
	default:
		return false
	}
}

// IsRuntimeObjectID reports whether id is needed by the current run and recovery features.
func IsRuntimeObjectID(id uint32) bool {
	_, ok := runtimeObjectIDs[id]
	return ok
}

// IsCountessEntranceID reports whether id is a Countess-route entrance candidate.
// Entrance units are a small segment and some transition units in fixed rooms
// use IDs outside the known d2go tower/stairs constants, so probes keep all
// entrance IDs and let the world layer classify the known subset.
func IsCountessEntranceID(id uint32) bool {
	return id > 0
}
