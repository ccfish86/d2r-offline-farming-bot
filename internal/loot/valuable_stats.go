package loot

// ValuableStatID verknüpft eine itemstatcost-Zeile mit ihrer stabilen Kennung.
// Die Kennung ist der Zeilenschlüssel der CASC-Datei; der Test in
// valuable_stats_test.go prüft sie gegen den lokalen Extrakt, damit keine ID
// aus fremden Quellen in den Katalog gelangt.
type ValuableStatID struct {
	ID   uint16
	Name string
}

// ValuableStat ist eine kuratierte, für Zauber und Schmuckstücke wertvolle
// Eigenschaft mit empfohlenem Mindestwert. Mehrere StatIDs bilden eine Gruppe,
// die gemeinsam erfüllt sein muss (z. B. alle vier Resistenzen); der
// Regel-Editor verknüpft ausgewählte Einträge mit ODER.
type ValuableStat struct {
	// Key ist der sprachneutrale Schlüssel für die Oberflächentexte.
	Key string
	// StatIDs sind die itemstatcost-IDs dieser Eigenschaft.
	StatIDs []ValuableStatID
	// Min ist der empfohlene Mindestwert; der Operator bleibt im Editor
	// veränderbar, die Regel selbst verwendet `>=`.
	Min int
	// Types begrenzt den Eintrag auf die Itemtypen, die ihn rollen können.
	Types []string
}

// valuableStats ist die einzige kuratierte Quelle für wertvolle Eigenschaften
// im Regel-Editor. Die Reihenfolge ist die Anzeigereihenfolge.
var valuableStats = []ValuableStat{
	{
		Key:     "all_resist",
		StatIDs: []ValuableStatID{{39, "fireresist"}, {41, "lightresist"}, {43, "coldresist"}, {45, "poisonresist"}},
		Min:     4,
		Types:   []string{"scha", "mcha", "lcha", "jewl"},
	},
	{
		Key:     "fire_resist",
		StatIDs: []ValuableStatID{{39, "fireresist"}},
		Min:     10,
		Types:   []string{"scha", "mcha", "lcha", "jewl"},
	},
	{
		Key:     "cold_resist",
		StatIDs: []ValuableStatID{{43, "coldresist"}},
		Min:     10,
		Types:   []string{"scha", "mcha", "lcha", "jewl"},
	},
	{
		Key:     "lightning_resist",
		StatIDs: []ValuableStatID{{41, "lightresist"}},
		Min:     10,
		Types:   []string{"scha", "mcha", "lcha", "jewl"},
	},
	{
		Key:     "poison_resist",
		StatIDs: []ValuableStatID{{45, "poisonresist"}},
		Min:     10,
		Types:   []string{"scha", "mcha", "lcha", "jewl"},
	},
	{
		Key:     "life",
		StatIDs: []ValuableStatID{{7, "maxhp"}},
		Min:     20,
		Types:   []string{"scha", "mcha", "lcha"},
	},
	{
		Key:     "mana",
		StatIDs: []ValuableStatID{{9, "maxmana"}},
		Min:     15,
		Types:   []string{"scha", "mcha", "lcha"},
	},
	{
		Key:     "magic_find",
		StatIDs: []ValuableStatID{{80, "item_magicbonus"}},
		Min:     7,
		Types:   []string{"scha", "mcha", "lcha"},
	},
	{
		Key:     "max_damage",
		StatIDs: []ValuableStatID{{22, "maxdamage"}},
		Min:     3,
		Types:   []string{"scha", "jewl"},
	},
	{
		Key:     "faster_hit_recovery",
		StatIDs: []ValuableStatID{{99, "item_fastergethitrate"}},
		Min:     17,
		Types:   []string{"scha", "mcha", "lcha"},
	},
	{
		Key:     "skill_tab",
		StatIDs: []ValuableStatID{{188, "item_addskill_tab"}},
		Min:     1,
		Types:   []string{"lcha"},
	},
	{
		Key:     "enhanced_damage",
		StatIDs: []ValuableStatID{{17, "item_maxdamage_percent"}},
		Min:     40,
		Types:   []string{"jewl"},
	},
	{
		Key:     "attack_speed",
		StatIDs: []ValuableStatID{{93, "item_fasterattackrate"}},
		Min:     15,
		Types:   []string{"jewl"},
	},
	{
		Key:     "cast_speed",
		StatIDs: []ValuableStatID{{105, "item_fastercastrate"}},
		Min:     10,
		Types:   []string{"jewl"},
	},
}

// ValuableStats liefert eine defensive Kopie der kuratierten Eigenschaften.
func ValuableStats() []ValuableStat {
	entries := make([]ValuableStat, len(valuableStats))
	for i, entry := range valuableStats {
		ids := make([]ValuableStatID, len(entry.StatIDs))
		copy(ids, entry.StatIDs)
		types := make([]string, len(entry.Types))
		copy(types, entry.Types)
		entries[i] = ValuableStat{Key: entry.Key, StatIDs: ids, Min: entry.Min, Types: types}
	}
	return entries
}
