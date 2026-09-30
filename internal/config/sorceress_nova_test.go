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
		if !p.Setup.Enabled || p.Setup.Default || p.Combat.AttackIntervalMs != 1000 || p.Combat.StandardAttack != "nova" || len(p.Hooks.BossEngage) != 3 || p.Hooks.TownReady[0].OncePerGame {
			t.Fatalf("profile=%+v", p)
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
				if p.RequiredSkills[i].Skill == "chain_lightning" {
					p.RequiredSkills[i].Slot = "left"
				}
			}
		},
	} {
		p := defaults["sorceress_nova"]
		mutate(&p)
		if err := (ProfilesConfig{"sorceress_nova": p}).validate("sorceress_nova", "test"); err == nil {
			t.Fatalf("invalid profile accepted: %+v", p)
		}
	}
}
