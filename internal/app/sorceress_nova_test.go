package app

import (
	"context"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/memory"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile/sorceressnova"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

func TestSorceressNovaLocalClearStartsAfterTeleport(t *testing.T) {
	in := &recordingCombatInput{}
	nova := memory.MustSkillID("nova")
	bindings := configBindingSource{skills: map[uint16]input.SkillCast{
		nova:                 {SkillID: nova, SelectKey: "f3", CastButton: input.MouseRight},
		memory.SkillTeleport: {SkillID: memory.SkillTeleport, SelectKey: "f1", CastButton: input.MouseRight},
	}}
	adapter := newCombatAdapter(config.NewLogger("error"), in, bindings, pathing.DefaultConfig(), 2*time.Second)
	exec, err := profile.NewExecutor(config.NewLogger("error"), profile.Definition{ID: sorceressnova.ID}, &profileActionsAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := sorceressnova.NewFactory("lower-kurast")().Configure(exec, nova, adapter); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	player := world.Player{Position: world.Position{X: 100, Y: 100}, RightSkillID: memory.SkillTeleport}
	if sent, err := adapter.TeleportToward(now, player, world.Position{X: 105, Y: 100}, 0); err != nil || !sent {
		t.Fatalf("teleport=%v err=%v", sent, err)
	}
	request := profile.RouteClearRequest{RunID: "lower-kurast", DefinitionID: sorceressnova.ID, Player: player, Target: world.Monster{UnitID: 7, Position: world.Position{X: 105, Y: 100}, IsHovered: true}, Mode: profile.RouteClearThreat}
	var attacked bool
	for i := 8; i < 30; i++ {
		at := now.Add(time.Duration(i) * 100 * time.Millisecond)
		request.AssessmentAt = at
		if in.lastSkill == nova {
			request.Player.RightSkillID = nova
		}
		result := exec.TickRouteClear(context.Background(), request, at)
		if result.Status == profile.StatusFailed {
			t.Fatalf("clear=%+v", result)
		}
		if result.Status == profile.StatusAction {
			attacked = true
			break
		}
	}
	if !attacked {
		t.Fatalf("no Nova before the three-second local-clear budget; selections=%d clicks=%v", in.selectCalls, in.clickCalls)
	}
}

func TestSorceressTeleportRecoveryDoesNotWaitForNovaCooldown(t *testing.T) {
	in := &recordingCombatInput{}
	nova := memory.MustSkillID("nova")
	bindings := configBindingSource{skills: map[uint16]input.SkillCast{
		nova:                 {SkillID: nova, SelectKey: "f1", CastButton: input.MouseRight},
		memory.SkillTeleport: {SkillID: memory.SkillTeleport, SelectKey: "f3", CastButton: input.MouseRight},
	}}
	adapter := newCombatAdapter(config.NewLogger("error"), in, bindings, pathing.DefaultConfig(), 1800*time.Millisecond)
	now := time.Now()
	player := world.Player{Position: world.Position{X: 100, Y: 100}, RightSkillID: nova}
	target := world.Monster{UnitID: 7, Position: world.Position{X: 110, Y: 100}, IsHovered: true}
	if result, err := adapter.CastAttackAtMonster(now, nova, player, target); err != nil || !result.Sent {
		t.Fatalf("initial Nova: %+v, %v", result, err)
	}
	if sent, err := adapter.TeleportToward(now.Add(100*time.Millisecond), player, target.Position, 5); err != nil || sent || in.lastSkill != memory.SkillTeleport {
		t.Fatalf("recovery must select Teleport immediately: sent=%v skill=%d err=%v", sent, in.lastSkill, err)
	}
	player.RightSkillID = memory.SkillTeleport
	if sent, err := adapter.TeleportToward(now.Add(200*time.Millisecond), player, target.Position, 5); err != nil || !sent {
		t.Fatalf("confirmed Teleport must cast before Nova is ready: sent=%v err=%v", sent, err)
	}
	if adapter.attackReady(now.Add(300*time.Millisecond), nova) {
		t.Fatal("Teleport reset Nova cooldown")
	}
}

func TestSorceressNovaWaitsForItsOwnCadenceWithoutBridge(t *testing.T) {
	for _, run := range []string{"countess", "mephisto", "summoner", "nihlathak", "lower-kurast", "cows"} {
		t.Run(run, func(t *testing.T) {
			nova := memory.MustSkillID("nova")
			in := &recordingCombatInput{}
			bindings := configBindingSource{skills: map[uint16]input.SkillCast{
				nova: {SkillID: nova, SelectKey: "f3", CastButton: input.MouseRight},
			}}
			adapter := newCombatAdapter(config.NewLogger("error"), in, bindings, pathing.DefaultConfig(), 1800*time.Millisecond)
			exec, err := profile.NewExecutor(config.NewLogger("error"), profile.Definition{ID: sorceressnova.ID}, &profileActionsAdapter{})
			if err != nil {
				t.Fatal(err)
			}
			if err := sorceressnova.NewFactory(run)().Configure(exec, nova, adapter); err != nil {
				t.Fatal(err)
			}
			base := time.Now()
			req := profile.RouteClearRequest{RunID: run, DefinitionID: sorceressnova.ID, Mode: profile.RouteClearThreat,
				Player: world.Player{Position: world.Position{X: 100, Y: 100}, RightSkillID: nova},
				Target: world.Monster{UnitID: 7, Position: world.Position{X: 105, Y: 100}, IsHovered: true}}
			tick := func(ms int, wantSkill uint16, wantSent bool) {
				t.Helper()
				req.AssessmentAt = base.Add(time.Duration(ms) * time.Millisecond)
				got := exec.TickRouteClear(context.Background(), req, req.AssessmentAt)
				if got.Status == profile.StatusFailed || (got.Status == profile.StatusAction) != wantSent || (wantSent && (got.SkillID != wantSkill || got.TargetUnitID != req.Target.UnitID)) {
					t.Fatalf("%dms: result=%+v target=%+v", ms, got, req.Target)
				}
			}
			tick(0, nova, true)
			// Nova hat keine Brücke mehr: bis zum attack_interval_ms wird kein
			// Kettenblitz geschoben. Ein neuer Nachfolger wird anvisiert, aber
			// erst mit dem nächsten fälligen Nova angegriffen.
			req.Target = world.Monster{UnitID: 8, Position: world.Position{X: 106, Y: 100}, IsHovered: true}
			tick(100, nova, false)
			tick(1700, nova, false)
			if len(in.clickCalls) != 1 {
				t.Fatalf("Nova schob eine Brücke oder feuerte zu früh: clicks=%v", in.clickCalls)
			}
			tick(1800, nova, true)
			if len(in.clickCalls) != 2 {
				t.Fatalf("Nova verpasste die eigene Frist: clicks=%v", in.clickCalls)
			}
			tick(1900, nova, false) // Kein Burst aus mehrfach verarbeitetem Tick.
			if got, err := adapter.CastAttackAtMonster(base.Add(2*time.Second), nova, req.Player, world.Monster{}); err != nil || got.Sent {
				t.Fatalf("cast without living target: %+v, %v", got, err)
			}
		})
	}
}
