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
		// Sechs Pflicht-Skills, Kettenblitz raus, Energieschild rein.
		slots := map[string]string{}
		for _, s := range p.RequiredSkills {
			slots[s.Skill] = s.Slot
		}
		if len(slots) != 6 || slots["energy_shield"] != "right" {
			t.Fatalf("Nova requires six duty skills with energy_shield on right: %+v", slots)
		}
		if _, hasChain := slots["chain_lightning"]; hasChain {
			t.Fatalf("Nova must not require chain_lightning: %+v", slots)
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
	for _, mutate := range []func(*ProfileConfig){
		func(p *ProfileConfig) { p.RequiresMercenary = false },
		func(p *ProfileConfig) { p.Combat.StandardAttack = "blizzard" },
		func(p *ProfileConfig) { p.Hooks.BossEngage = p.Hooks.BossEngage[:1] },
		func(p *ProfileConfig) { p.CharacterClass = "necromancer" },
		func(p *ProfileConfig) {
			for i := range p.RequiredSkills {
				if p.RequiredSkills[i].Skill == "energy_shield" {
					p.RequiredSkills[i].Slot = "left"
				}
			}
		},
		func(p *ProfileConfig) {
			// Ein statischer Town-Ready-Buff verstößt gegen den Prebuff-Vertrag.
			p.Hooks.TownReady = []ProfileActionConfig{{Skill: "frozen_armor", Target: "self"}}
		},
		func(p *ProfileConfig) { p.OptionalSkillPairs = nil },
	} {
		p := defaults["sorceress_nova"]
		mutate(&p)
		if err := (ProfilesConfig{"sorceress_nova": p}).validate("sorceress_nova", "test"); err == nil {
			t.Fatalf("invalid profile accepted: %+v", p)
		}
	}
}
