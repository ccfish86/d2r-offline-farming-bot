package tasks

import (
	"context"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/memory"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile/sorceressnova"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// novaTaskFixture spiegelt blizzardTaskFixture für sorceress_nova und beweist,
// dass Nova dieselbe anvisierbare Clear-Pipeline und dieselbe Statikfeld-Annäherung nutzt.
func novaTaskFixture(t *testing.T, runID RunID) (*runPipeline, *profile.Executor, *sorceressnova.EncounterExecutor, *mockCombatActions, world.State) {
	t.Helper()
	var profiles config.ProfilesConfig
	profiles.ApplyDefaults()
	cfg := profiles[sorceressnova.ID]
	definition, ok := DefaultRunRegistry().Definition(runID)
	if !ok {
		t.Fatal("missing route", runID)
	}
	combat := &mockCombatActions{}
	hooks := map[profile.Hook][]profile.Action{}
	for hook, actions := range map[profile.Hook][]config.ProfileActionConfig{profile.HookTownReady: cfg.Hooks.TownReady, profile.HookBossEngage: cfg.Hooks.BossEngage} {
		for _, action := range actions {
			hooks[hook] = append(hooks[hook], profile.Action{SkillID: memory.MustSkillID(action.Skill), Target: profile.TargetKind(action.Target), OncePerEncounter: action.OncePerEncounter, OncePerGame: action.OncePerGame, Delay: time.Duration(action.DelayMs) * time.Millisecond, Settle: time.Duration(action.SettleMs) * time.Millisecond})
		}
	}
	exec, err := profile.NewExecutor(config.NewLogger("error"), profile.Definition{ID: sorceressnova.ID, CharacterClass: world.CharacterClassSorceress, Hooks: hooks}, combat)
	if err != nil {
		t.Fatal(err)
	}
	if err := sorceressnova.NewFactory(string(runID))().Configure(exec, memory.MustSkillID(cfg.Combat.StandardAttack), combat); err != nil {
		t.Fatal(err)
	}
	pipeline := &runPipeline{definition: definition, core: pipelineCoreState{combat: CombatConfig{Profile: sorceressnova.ID, AttackSkillID: memory.MustSkillID(cfg.Combat.StandardAttack), AttackInterval: time.Duration(cfg.Combat.AttackIntervalMs) * time.Millisecond, EngageDistanceTiles: cfg.Combat.EngageDistanceTiles, RepositionDistanceTiles: cfg.Combat.RepositionDistanceTiles, KillConfirmTicks: cfg.Combat.KillConfirmTicks}}}
	w := world.State{Valid: true, Phase: world.GamePhaseInGame, At: time.Now().Add(time.Hour), Generation: 1, Area: world.LookupArea(definition.RouteTerminalArea), Identity: world.GameIdentity{Valid: true, Class: world.CharacterClassSorceress}, Player: world.Player{Position: world.Position{X: 100, Y: 100}, HP: 100, MaxHP: 100, Mana: 100, MaxMana: 100}}
	return pipeline, exec, sorceressnova.NewEncounterExecutor(exec, combat), combat, w
}

func TestSorceressNovaMephistoSharesStaticFieldApproachAndCastsNova(t *testing.T) {
	p, exec, hooks, combat, w := novaTaskFixture(t, RunIDMephisto)
	nova := memory.MustSkillID("nova")
	boss := world.Monster{UnitID: 7, NPCID: p.definition.Boss.NPCID, Position: world.Position{X: 140, Y: 100}, MonsterTypeFlag: world.SuperUniqueMonsterFlag}
	w.Monsters = []world.Monster{boss}
	deps := Deps{Combat: combat, Profile: hooks, RouteClear: exec}
	if got := p.onBossTick(context.Background(), deps, pipelineStepAcquireBoss, w, w.At); got.failed || !got.complete || p.boss.targetUnitID != 7 {
		t.Fatalf("acquire=%+v", got)
	}
	for i := 0; i < 15; i++ {
		w.At = w.At.Add(600 * time.Millisecond)
		got := p.onBossTick(context.Background(), deps, pipelineStepEngageBoss, w, w.At)
		if got.failed {
			t.Fatalf("engage=%+v", got)
		}
		if combat.teleportCalls > 0 {
			w.Player.Position = world.Position{X: 137, Y: 100}
		}
		if combat.lastSkillID == nova {
			break
		}
	}
	static := 0
	for _, skill := range combat.castSkills {
		if skill == memory.MustSkillID("static_field") {
			static++
		} else if skill != nova {
			t.Fatalf("unexpected skill %d", skill)
		}
	}
	if static != 3 || combat.lastSkillID != nova || combat.holdCalls != 0 {
		t.Fatalf("casts=%v static=%d", combat.castSkills, static)
	}
	if combat.teleportCalls != 1 || combat.lastDesired != 3 {
		t.Fatalf("Static Field approach=%+v", combat)
	}
}

func TestSorceressNovaRouteIdleTriggersAtTwoSecondsDespiteMercenaryKills(t *testing.T) {
	p, _, _, _, w := novaTaskFixture(t, RunIDCows)
	cfg, progress := phase17ThreatConfig(), phase17ThreatProgress()
	cfg.NoProgressTimeout = 12 * time.Second
	route, clear := controllerRoute(progress), &routeClearMock{}
	w.Monsters = cowLivingPack(3)
	var controller RouteThreatController
	base := w.At
	for _, ms := range []int{0, 1900, 2000} {
		w.At = base.Add(time.Duration(ms) * time.Millisecond)
		w.MonsterCoverage.EligibleMonsterCount = 100 - ms/100
		assessment := assessThreats(w, progress, p.definition.RouteHostileNPCIDs, cfg)
		got := controller.Tick(context.Background(), route, clear, w, progress, assessment, p.definition, cfg, p.core.combat, w.At)
		if got.Failed || got.AllowMovement || got.StopAttack != (ms == 2000) {
			t.Fatalf("%dms idle recovery: %+v", ms, got)
		}
	}
}

func TestSorceressNovaAimPreferenceKeepsThreatsAndDropsDeadTargets(t *testing.T) {
	p, _, _, _, w := novaTaskFixture(t, RunIDCows)
	cfg, progress := phase17ThreatConfig(), phase17ThreatProgress()
	w.Monsters = []world.Monster{
		{NPCID: world.HellBovine, UnitID: 7, Position: world.Position{X: 101, Y: 101}},
		{NPCID: world.HellBovine, UnitID: 8, Position: world.Position{X: 110, Y: 100}},
		{NPCID: world.HellBovine, UnitID: 9, Position: world.Position{X: 112, Y: 100}},
	}
	combat := &selectiveAimCombat{}
	assessment := assessThreats(w, progress, p.definition.RouteHostileNPCIDs, cfg)
	target, mode, found := selectAimableRouteTarget(w, progress, assessment, p.definition.RouteHostileNPCIDs, cfg, combat, 0)
	if !found || target.UnitID != 8 || mode != profile.RouteClearThreat || assessment.RelevantThreatCount != 3 {
		t.Fatalf("projectable preference: %+v %v %v assessment=%+v", target, mode, found, assessment)
	}
	w.Monsters = append(w.Monsters[:1], w.Monsters[2:]...)
	assessment = assessThreats(w, progress, p.definition.RouteHostileNPCIDs, cfg)
	target, _, found = selectAimableRouteTarget(w, progress, assessment, p.definition.RouteHostileNPCIDs, cfg, combat, 0)
	if !found || target.UnitID != 9 {
		t.Fatalf("dead target reused: %+v", target)
	}
}
