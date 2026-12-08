package app

import (
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/memory"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

type recordingChestInput struct {
	preparationInputMock
	x, y int
}

func (m *recordingChestInput) MoveTo(x, y int) error {
	m.x, m.y = x, y
	return m.preparationInputMock.MoveTo(x, y)
}

func TestChestOperateAdapterAimsAtObjectBodyNotGroundTile(t *testing.T) {
	in := &recordingChestInput{}
	cfg := pathing.DefaultConfig()
	adapter := newChestOperateAdapter(config.NewLogger("error"), in, cfg, nil)
	player := world.Position{X: 100, Y: 100}
	target := world.Object{
		ID: world.JungleChest2ID, Kind: world.ObjectKindSuperChest, UnitID: 183,
		Position: world.Position{X: 103, Y: 103}, Name: "Super Chest",
		Mode: world.ObjectModeClosed, ModeKnown: true,
	}
	state := world.State{
		At: time.Now(), Valid: true, Phase: world.GamePhaseInGame, Area: world.LookupArea(world.LowerKurast),
		Player: world.Player{Position: player}, Objects: []world.Object{target},
	}
	if first := adapter.Tick(state, target, 8); first.Status != tasks.ChestOperatePending || in.moves != 1 {
		t.Fatalf("aim tick=%+v moves=%d", first, in.moves)
	}
	win := input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}
	bodyX, bodyY, ok := pathing.ProjectHoverProbe(cfg.Projector(), player, target.Position, win, cfg.Click, 0)
	if !ok {
		t.Fatal("body projection failed")
	}
	groundCfg := cfg.Click
	groundCfg.AnchorOffsetTiles = 0
	groundX, groundY, ok := pathing.ProjectHoverProbe(cfg.Projector(), player, target.Position, win, groundCfg, 0)
	if !ok {
		t.Fatal("ground projection failed")
	}
	if in.x != bodyX || in.y != bodyY {
		t.Fatalf("probe = (%d,%d), want object-body (%d,%d)", in.x, in.y, bodyX, bodyY)
	}
	if in.x == groundX && in.y == groundY {
		t.Fatalf("probe landed on ground tile (%d,%d) instead of object body", groundX, groundY)
	}
}

func TestChestOperateAdapterClicksOnHoverConfirm(t *testing.T) {
	in := &preparationInputMock{}
	adapter := newChestOperateAdapter(config.NewLogger("error"), in, pathing.DefaultConfig(), nil)
	now := time.Now()
	target := world.Object{
		ID: world.JungleChest2ID, Kind: world.ObjectKindSuperChest, UnitID: 183,
		Position: world.Position{X: 103, Y: 103}, Name: "Super Chest",
		Mode: world.ObjectModeClosed, ModeKnown: true,
	}
	state := world.State{
		At: now, Valid: true, Phase: world.GamePhaseInGame, Area: world.LookupArea(world.LowerKurast),
		Player:  world.Player{Position: world.Position{X: 100, Y: 100}},
		Objects: []world.Object{target},
	}
	first := adapter.Tick(state, target, 8)
	if first.Status != tasks.ChestOperatePending || first.Done || in.moves != 1 || in.clicks != 0 {
		t.Fatalf("aim tick=%+v moves/clicks=%d/%d", first, in.moves, in.clicks)
	}
	state.At = now.Add(100 * time.Millisecond)
	state.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 183}
	second := adapter.Tick(state, target, 8)
	if second.Status != tasks.ChestOperateClicked || !second.Done || in.clicks != 1 {
		t.Fatalf("confirmed tick=%+v clicks=%d", second, in.clicks)
	}
}

func TestChestOperateAdapterReportsMonsterHoverAfterProbe(t *testing.T) {
	in := &preparationInputMock{}
	adapter := newChestOperateAdapter(config.NewLogger("error"), in, pathing.DefaultConfig(), nil)
	target := world.Object{
		ID: world.JungleChest2ID, Kind: world.ObjectKindSuperChest, UnitID: 183,
		Position: world.Position{X: 103, Y: 103}, Name: "Super Chest",
		Mode: world.ObjectModeClosed, ModeKnown: true,
	}
	state := world.State{
		At: time.Now(), Valid: true, Phase: world.GamePhaseInGame, Area: world.LookupArea(world.LowerKurast),
		Player: world.Player{Position: world.Position{X: 100, Y: 100}}, Objects: []world.Object{target},
	}
	if first := adapter.Tick(state, target, 8); first.Status != tasks.ChestOperatePending {
		t.Fatalf("first tick = %+v", first)
	}
	state.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeMonster, UnitID: 42}
	second := adapter.Tick(state, target, 8)
	if second.Status != tasks.ChestOperatePending || second.BlockerUnitID != 42 {
		t.Fatalf("monster blocker tick = %+v, want blocker 42", second)
	}
}

func telekinesisChestHarness(t *testing.T) (*recordingCombatInput, *chestOperateAdapter, world.Object) {
	t.Helper()
	in := &recordingCombatInput{}
	bindings := configBindingSource{skills: map[uint16]input.SkillCast{
		memory.SkillTelekinesis: {SkillID: memory.SkillTelekinesis, SelectKey: "f5", CastButton: input.MouseRight},
	}}
	tk := newRemoteTelekinesis(config.NewLogger("error"), "sorceress", config.PathingChestConfig{TelekinesisDistanceTiles: 18}, NewRightSkillSelector(bindings, in), in)
	if tk == nil {
		t.Fatal("telekinesis opener not wired")
	}
	adapter := newChestOperateAdapter(config.NewLogger("error"), in, pathing.DefaultConfig(), tk)
	target := world.Object{
		ID: world.JungleChest2ID, Kind: world.ObjectKindSuperChest, UnitID: 183,
		Position: world.Position{X: 100, Y: 112}, Name: "Super Chest",
		Mode: world.ObjectModeClosed, ModeKnown: true,
	}
	return in, adapter, target
}

func TestChestOperateAdapterOpensChestWithTelekinesis(t *testing.T) {
	in, adapter, target := telekinesisChestHarness(t)
	if adapter.OperateRangeTiles() != 18 {
		t.Fatalf("operate range = %v, want 18", adapter.OperateRangeTiles())
	}
	now := time.Now()
	state := world.State{
		At: now, Valid: true, Phase: world.GamePhaseInGame, Area: world.LookupArea(world.LowerKurast),
		Player:  world.Player{Position: world.Position{X: 100, Y: 100}, RightSkillID: memory.SkillTeleport},
		Objects: []world.Object{target},
	}
	if first := adapter.Tick(state, target, 18); first.Status != tasks.ChestOperatePending || in.moveCalls != 1 || in.selectCalls != 0 {
		t.Fatalf("aim tick=%+v moves=%d selects=%d", first, in.moveCalls, in.selectCalls)
	}
	state.At = now.Add(100 * time.Millisecond)
	state.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: target.UnitID}
	if second := adapter.Tick(state, target, 18); second.Status != tasks.ChestOperatePending || in.selectCalls != 1 || len(in.clickCalls) != 0 {
		t.Fatalf("select tick=%+v selects=%d clicks=%v", second, in.selectCalls, in.clickCalls)
	}
	state.At = now.Add(200 * time.Millisecond)
	state.Player.RightSkillID = memory.SkillTelekinesis
	third := adapter.Tick(state, target, 18)
	if third.Status != tasks.ChestOperateClicked || !third.Done {
		t.Fatalf("cast tick=%+v, want clicked", third)
	}
	if len(in.clickCalls) != 1 || in.clickCalls[0] != input.MouseRight {
		t.Fatalf("clicks=%v, want one right click", in.clickCalls)
	}
	if in.moveCalls != 1 {
		t.Fatalf("moves=%d, telekinesis must keep the confirmed cursor", in.moveCalls)
	}
}

func TestChestOperateAdapterFallsBackWhenTelekinesisUnbound(t *testing.T) {
	in := &recordingCombatInput{}
	bindings := configBindingSource{skills: map[uint16]input.SkillCast{}}
	tk := newRemoteTelekinesis(config.NewLogger("error"), "sorceress", config.PathingChestConfig{TelekinesisDistanceTiles: 18}, NewRightSkillSelector(bindings, in), in)
	if tk == nil {
		t.Fatal("telekinesis opener not wired")
	}
	adapter := newChestOperateAdapter(config.NewLogger("error"), in, pathing.DefaultConfig(), tk)
	target := world.Object{
		ID: world.JungleChest2ID, Kind: world.ObjectKindSuperChest, UnitID: 183,
		Position: world.Position{X: 100, Y: 112}, Name: "Super Chest",
		Mode: world.ObjectModeClosed, ModeKnown: true,
	}
	now := time.Now()
	state := world.State{
		At: now, Valid: true, Phase: world.GamePhaseInGame, Area: world.LookupArea(world.LowerKurast),
		Player:  world.Player{Position: world.Position{X: 100, Y: 100}, RightSkillID: memory.SkillTeleport},
		Objects: []world.Object{target},
	}
	if first := adapter.Tick(state, target, 18); first.Status != tasks.ChestOperatePending {
		t.Fatalf("aim tick=%+v", first)
	}
	state.At = now.Add(100 * time.Millisecond)
	state.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: target.UnitID}
	degraded := adapter.Tick(state, target, 18)
	if degraded.Status != tasks.ChestOperateTooFar || len(in.clickCalls) != 0 {
		t.Fatalf("unbound tick=%+v clicks=%v, want too_far without click", degraded, in.clickCalls)
	}
	if adapter.OperateRangeTiles() != 0 {
		t.Fatalf("operate range = %v after fallback, want 0", adapter.OperateRangeTiles())
	}
}

func TestNewRemoteTelekinesisRequiresSorceressProfile(t *testing.T) {
	in := &recordingCombatInput{}
	selector := NewRightSkillSelector(configBindingSource{}, in)
	if tk := newRemoteTelekinesis(config.NewLogger("error"), "paladin", config.PathingChestConfig{TelekinesisDistanceTiles: 18}, selector, in); tk != nil {
		t.Fatal("non-sorceress profile must keep the walking click")
	}
	if tk := newRemoteTelekinesis(config.NewLogger("error"), "sorceress", config.PathingChestConfig{TelekinesisDistanceTiles: -1}, selector, in); tk != nil {
		t.Fatal("disabled distance must keep the walking click")
	}
}
