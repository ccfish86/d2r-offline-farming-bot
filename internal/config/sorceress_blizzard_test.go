package config

import "testing"

func TestSorceressBlizzardDefaultsAndExample(t *testing.T) {
	var defaults ProfilesConfig
	defaults.ApplyDefaults()
	cfg, err := Load("../../configs/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, profiles := range []ProfilesConfig{defaults, cfg.Profiles} {
		if err := profiles.validate("sorceress_blizzard", "test"); err != nil {
			t.Fatal(err)
		}
		p := profiles["sorceress_blizzard"]
		if !p.Setup.Enabled || !p.Setup.Default || p.Combat.AttackIntervalMs != 1800 || len(p.Hooks.BossEngage) != 3 || p.Hooks.TownReady[0].OncePerGame {
			t.Fatalf("profile=%+v", p)
		}
		// Vier Pflicht-Skills; Eisrüstung, Statikfeld und Telekinese sind einzeln
		// optional, damit eine fehlende F-Taste den Run nicht blockiert.
		slots := map[string]string{}
		for _, s := range p.RequiredSkills {
			slots[s.Skill] = s.Slot
		}
		if len(slots) != 4 || slots["ice_blast"] != "right" {
			t.Fatalf("Blizzard requires four duty skills with ice_blast on right: %+v", slots)
		}
		if _, required := slots["frozen_armor"]; required {
			t.Fatalf("Blizzard must not require frozen_armor: %+v", slots)
		}
		optional := map[string]string{}
		for _, s := range p.OptionalSkills {
			optional[s.Skill] = s.Slot
		}
		if len(optional) != 3 || optional["frozen_armor"] != "right" || optional["static_field"] != "right" || optional["telekinesis"] != "right" {
			t.Fatalf("Blizzard must declare frozen_armor, static_field and telekinesis as optional right skills: %+v", optional)
		}
	}
	// Ältere Configs führen Eisrüstung und Statikfeld weiter in required_skills.
	// Das bleibt gültig, damit ein Upgrade keine bestehende Config unbrauchbar macht.
	legacy := defaults["sorceress_blizzard"]
	legacy.RequiredSkills = append(append([]RequiredSkillConfig{}, legacy.RequiredSkills...), RequiredSkillConfig{Skill: "static_field", DisplayName: "Statikfeld", Slot: "right"}, RequiredSkillConfig{Skill: "frozen_armor", DisplayName: "Eisrüstung", Slot: "right"})
	legacy.OptionalSkills = []ProfileSkillSlotConfig{{Skill: "telekinesis", Slot: "right"}}
	if err := (ProfilesConfig{"sorceress_blizzard": legacy}).validate("sorceress_blizzard", "test"); err != nil {
		t.Fatalf("legacy static_field/frozen_armor in required_skills must stay valid: %v", err)
	}
	for _, mutate := range []func(*ProfileConfig){
		func(p *ProfileConfig) { p.Combat.AttackIntervalMs = 350 },
		func(p *ProfileConfig) { p.RequiresMercenary = false },
		func(p *ProfileConfig) { p.Hooks.BossEngage = p.Hooks.BossEngage[:1] },
		func(p *ProfileConfig) { p.CharacterClass = "necromancer" },
		func(p *ProfileConfig) {
			p.RequiredSkills = append(append([]RequiredSkillConfig{}, p.RequiredSkills...), RequiredSkillConfig{Skill: "frozen_orb", DisplayName: "Frostkugel", Slot: "right"})
		},
		func(p *ProfileConfig) {
			p.OptionalSkills = []ProfileSkillSlotConfig{{Skill: "static_field", Slot: "left"}}
		},
	} {
		p := defaults["sorceress_blizzard"]
		mutate(&p)
		if err := (ProfilesConfig{"sorceress_blizzard": p}).validate("sorceress_blizzard", "test"); err == nil {
			t.Fatalf("invalid profile accepted: %+v", p)
		}
	}
}
