package config

import "testing"

func TestSorceressNovaDefaultsAndExample(t *testing.T) {
	var defaults ProfilesConfig
	defaults.ApplyDefaults()
	cfg, err := Load("../../configs/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, profiles := range []ProfilesConfig{defaults, cfg.Profiles} {
		if err := profiles.validate("sorceress_nova", "test"); err != nil {
			t.Fatal(err)
		}
		p := profiles["sorceress_nova"]
		if !p.Setup.Enabled || p.Setup.Default || p.Combat.AttackIntervalMs != 1000 || p.Combat.StandardAttack != "nova" || len(p.Hooks.BossEngage) != 3 {
			t.Fatalf("profile=%+v", p)
		}
		// Nova verzichtet auf statische Town-Ready-Buffs: Frozen Armor und Energy
		// Shield laufen über den Field-Ready-Prebuff.
		if len(p.Hooks.TownReady) != 0 {
			t.Fatalf("Nova must not declare a town_ready buff: %+v", p.Hooks.TownReady)
		}
		// Drei Pflicht-Skills, Kettenblitz raus; Eisrüstung und Energieschild sind
		// einzeln optional und blockieren den Run nicht mehr.
		slots := map[string]string{}
		for _, s := range p.RequiredSkills {
			slots[s.Skill] = s.Slot
		}
		if len(slots) != 3 || slots["nova"] != "right" {
			t.Fatalf("Nova requires three duty skills with nova on right: %+v", slots)
		}
		if _, hasChain := slots["chain_lightning"]; hasChain {
			t.Fatalf("Nova must not require chain_lightning: %+v", slots)
		}
		// Eisrüstung, Energieschild, Statikfeld und Telekinese sind einzeln
		// optional (acht F-Tasten, CTA-Paar).
		optional := map[string]string{}
		for _, s := range p.OptionalSkills {
			optional[s.Skill] = s.Slot
		}
		if len(optional) != 4 || optional["frozen_armor"] != "right" || optional["energy_shield"] != "right" || optional["static_field"] != "right" || optional["telekinesis"] != "right" {
			t.Fatalf("Nova must declare frozen_armor, energy_shield, static_field and telekinesis as optional right skills: %+v", optional)
		}
		// Optionale BC/BO-Paarung für das CTA-Skillorn.
		if len(p.OptionalSkillPairs) != 1 || len(p.OptionalSkillPairs[0].Skills) != 2 {
			t.Fatalf("Nova must declare one optional BC/BO pair: %+v", p.OptionalSkillPairs)
		}
		pair := p.OptionalSkillPairs[0].Skills
		if pair[0].Skill != "battle_command" || pair[1].Skill != "battle_orders" {
			t.Fatalf("Nova optional pair must be battle_command/battle_orders: %+v", pair)
		}
	}
	// Nova kennt keine aus skills.txt abgeleitete Mindestangriffspause: eine
	// niedrige attack_interval_ms bleibt gültig und wird in-game abgestimmt.
	low := defaults["sorceress_nova"]
	low.Combat.AttackIntervalMs = 350
	if err := (ProfilesConfig{"sorceress_nova": low}).validate("sorceress_nova", "test"); err != nil {
		t.Fatalf("Nova must accept a low attack interval: %v", err)
	}
	// Ältere Configs führen Statikfeld, Eisrüstung und Energieschild weiter in
	// required_skills und deklarieren Telekinese gar nicht. Alles bleibt gültig:
	// optionale Skills ohne Deklaration sind schlicht nicht belegt.
	legacy := defaults["sorceress_nova"]
	legacy.RequiredSkills = append(append([]RequiredSkillConfig{}, legacy.RequiredSkills...), RequiredSkillConfig{Skill: "static_field", DisplayName: "Statikfeld", Slot: "right"}, RequiredSkillConfig{Skill: "frozen_armor", DisplayName: "Eisrüstung", Slot: "right"}, RequiredSkillConfig{Skill: "energy_shield", DisplayName: "Energieschild", Slot: "right"})
	legacy.OptionalSkills = nil
	if err := (ProfilesConfig{"sorceress_nova": legacy}).validate("sorceress_nova", "test"); err != nil {
		t.Fatalf("legacy sorceress config must stay valid: %v", err)
	}
	for _, mutate := range []func(*ProfileConfig){
		func(p *ProfileConfig) { p.RequiresMercenary = false },
		func(p *ProfileConfig) { p.Combat.StandardAttack = "blizzard" },
		func(p *ProfileConfig) { p.Hooks.BossEngage = p.Hooks.BossEngage[:1] },
		func(p *ProfileConfig) { p.CharacterClass = "necromancer" },
		func(p *ProfileConfig) {
			for i := range p.OptionalSkills {
				if p.OptionalSkills[i].Skill == "energy_shield" {
					p.OptionalSkills[i].Slot = "left"
				}
			}
		},
		func(p *ProfileConfig) {
			// Ein statischer Town-Ready-Buff verstößt gegen den Prebuff-Vertrag.
			p.Hooks.TownReady = []ProfileActionConfig{{Skill: "frozen_armor", Target: "self"}}
		},
		func(p *ProfileConfig) { p.OptionalSkillPairs = nil },
		func(p *ProfileConfig) {
			p.RequiredSkills = append(append([]RequiredSkillConfig{}, p.RequiredSkills...), RequiredSkillConfig{Skill: "frozen_orb", DisplayName: "Frostkugel", Slot: "right"})
		},
	} {
		p := defaults["sorceress_nova"]
		mutate(&p)
		if err := (ProfilesConfig{"sorceress_nova": p}).validate("sorceress_nova", "test"); err == nil {
			t.Fatalf("invalid profile accepted: %+v", p)
		}
	}
}

// Ältere Zauberinnen-Configs entstanden vor dem optional_skills-Vertrag: sie
// führen Statikfeld und Eisrüstung als Pflichtskill und kennen Telekinese gar
// nicht. Der Loader ergänzt die fehlenden optionalen Einträge und stuft
// Eisrüstung/Energieschild herab, damit eine fehlende F-Taste den Run nicht
// blockiert.
func TestSorceressProfilesMigrateOptionalSkills(t *testing.T) {
	legacy := ProfilesConfig{
		"sorceress_blizzard": {
			CharacterClass: "sorceress",
			RequiredSkills: []RequiredSkillConfig{
				{Skill: "static_field", DisplayName: "Statikfeld", Slot: "right"},
				{Skill: "frozen_armor", DisplayName: "Eisrüstung", Slot: "right"},
			},
		},
		"sorceress_nova": {
			CharacterClass: "sorceress",
			RequiredSkills: []RequiredSkillConfig{
				{Skill: "telekinesis", DisplayName: "Telekinese", Slot: "right"},
				{Skill: "frozen_armor", DisplayName: "Eisrüstung", Slot: "right"},
				{Skill: "energy_shield", DisplayName: "Energieschild", Slot: "right"},
			},
		},
	}
	legacy.applyDefaults()

	// Eisrüstung und Statikfeld werden herabgestuft und genau einmal optional
	// geführt; Telekinese kommt hinzu.
	blizzard := legacy["sorceress_blizzard"]
	if len(blizzard.RequiredSkills) != 0 {
		t.Fatalf("blizzard required skills = %+v", blizzard.RequiredSkills)
	}
	if len(blizzard.OptionalSkills) != 3 || blizzard.OptionalSkills[0] != (ProfileSkillSlotConfig{Skill: "frozen_armor", Slot: "right"}) || blizzard.OptionalSkills[1] != (ProfileSkillSlotConfig{Skill: "static_field", Slot: "right"}) || blizzard.OptionalSkills[2] != (ProfileSkillSlotConfig{Skill: "telekinesis", Slot: "right"}) {
		t.Fatalf("blizzard optional skills = %+v", blizzard.OptionalSkills)
	}
	// Eisrüstung und Energieschild wandern aus den Pflichtskills; eine bereits
	// vorhandene Pflicht-Deklaration wird nicht zusätzlich optional geführt.
	nova := legacy["sorceress_nova"]
	if len(nova.RequiredSkills) != 1 || nova.RequiredSkills[0].Skill != "telekinesis" {
		t.Fatalf("nova required skills = %+v", nova.RequiredSkills)
	}
	for _, skill := range []string{"frozen_armor", "energy_shield", "telekinesis"} {
		if count := countProfileSkill(nova, skill); count != 1 {
			t.Fatalf("nova declares %s %d times: required %+v optional %+v", skill, count, nova.RequiredSkills, nova.OptionalSkills)
		}
	}
}

func countProfileSkill(profile ProfileConfig, skill string) int {
	count := 0
	for _, entry := range profile.RequiredSkills {
		if entry.Skill == skill {
			count++
		}
	}
	for _, entry := range profile.OptionalSkills {
		if entry.Skill == skill {
			count++
		}
	}
	for _, pair := range profile.OptionalSkillPairs {
		for _, entry := range pair.Skills {
			if entry.Skill == skill {
				count++
			}
		}
	}
	return count
}
