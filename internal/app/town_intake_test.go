package app

import (
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/loot"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// townIntakeTestState baut einen Kurast-Docks-Snapshot mit einem Cain in
// Reichweite und einem Inventar, dessen freie Zellen der Test vorgibt.
func townIntakeTestState(unidentified bool, items []world.Item) world.State {
	state := world.State{
		Valid: true, Phase: world.GamePhaseInGame, Generation: 1, At: time.Unix(1700, 0),
		Area:     world.LookupArea(world.KurastDocks),
		Player:   world.Player{Position: world.Position{X: 100, Y: 100}},
		Monsters: []world.Monster{{NPCID: world.DeckardCain, UnitID: 77, Position: world.Position{X: 104, Y: 100}}},
	}
	for index := range items {
		if unidentified && index == 0 {
			items[index].Identified = false
		}
	}
	state.Items = items
	return state
}

func crowdedIntakeItems(fill int) []world.Item {
	items := make([]world.Item, 0, fill)
	for col := 0; col < fill; col++ {
		items = append(items, world.Item{
			UnitID: uint32(300 + col), Code: "amu", Location: world.ItemLocationInventory, PlayerOwned: true,
			Page: 0, GridX: col, GridY: 0, Width: 1, Height: 1, Identified: true,
		})
	}
	return items
}

func newTownIntakeForTest(t *testing.T, cfg town.EntryIntakeConfig) *townIntakeAdapter {
	t.Helper()
	pickit, err := loot.CompilePickitRules("intake", []loot.PickitRuleSpec{
		{ProfileID: "charms", RuleID: "charm-trash", Action: loot.ActionSell, Expression: `[type] == "charm"`},
	})
	if err != nil {
		t.Fatal(err)
	}
	lock, err := loot.NewInventoryLock([][]int{{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
	if err != nil {
		t.Fatal(err)
	}
	filter := loot.NewFilter(config.NewLogger("error"), lock, pickit)
	controller := &mockInput{enabled: true}
	intake, err := newTownIntakeAdapter(config.NewLogger("error"), controller, pathing.DefaultConfig(), cfg, config.LootStashConfig{
		InventoryLeft: 847, InventoryTop: 369, InventoryCellW: 33, InventoryCellH: 33,
	}, filter)
	if err != nil {
		t.Fatal(err)
	}
	return intake
}

func TestTownIntakePendingNeedsAct3SpaceAndUnidentifiedItems(t *testing.T) {
	enabled := town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4}
	for _, tc := range []struct {
		name    string
		cfg     town.EntryIntakeConfig
		state   func() world.State
		pending bool
	}{
		{name: "voll und unidentifiziert", cfg: enabled, state: func() world.State { return townIntakeTestState(true, crowdedIntakeItems(8)) }, pending: true},
		{name: "voll aber alles identifiziert", cfg: enabled, state: func() world.State { return townIntakeTestState(false, crowdedIntakeItems(8)) }, pending: false},
		{name: "genug Platz", cfg: enabled, state: func() world.State { return townIntakeTestState(true, crowdedIntakeItems(2)) }, pending: false},
		{name: "deaktiviert", cfg: town.EntryIntakeConfig{Enabled: false, MaxFreeCells: 4}, state: func() world.State { return townIntakeTestState(true, crowdedIntakeItems(8)) }, pending: false},
		{name: "falscher Akt", cfg: enabled, state: func() world.State {
			state := townIntakeTestState(true, crowdedIntakeItems(8))
			state.Area = world.LookupArea(world.RogueEncampment)
			return state
		}, pending: false},
		{name: "kein laufendes Spiel", cfg: enabled, state: func() world.State {
			state := townIntakeTestState(true, crowdedIntakeItems(8))
			state.Phase = world.GamePhaseLoading
			return state
		}, pending: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			intake := newTownIntakeForTest(t, tc.cfg)
			if got := intake.Pending(tc.state()); got != tc.pending {
				t.Fatalf("Pending() = %v, want %v", got, tc.pending)
			}
		})
	}
}

func TestTownIntakePendingRejectsUnsafeInventory(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	items := crowdedIntakeItems(8)
	items[0].Width, items[0].Height = 0, 0
	if intake.Pending(townIntakeTestState(true, items)) {
		t.Fatal("Pending() accepted an inventory with an unknown item footprint")
	}
}

func TestTownIntakeTickFailsClosedWithoutCain(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(true, crowdedIntakeItems(8))
	state.Monsters = nil
	if result := intake.Tick(state); !result.Done || result.Reason != "town_intake_cain_not_found" {
		t.Fatalf("missing Cain result = %+v", result)
	}
}

func TestTownIntakeTickFailsClosedWithDistantCain(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(true, crowdedIntakeItems(8))
	state.Monsters[0].Position = world.Position{X: 100 + uint32(townIntakeMaxDistance) + 5, Y: 100}
	if result := intake.Tick(state); !result.Done || result.Reason != "town_intake_cain_too_far" {
		t.Fatalf("distant Cain result = %+v", result)
	}
}

func TestTownIntakeTickStartsWithCainInRange(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(true, crowdedIntakeItems(8))
	if result := intake.Tick(state); result.Done {
		t.Fatalf("start tick ended the passage: %+v", result)
	}
	if intake.stage != townIntakeNPC {
		t.Fatalf("stage after start = %q", intake.stage)
	}
	if len(intake.bound) != 1 || intake.bound[0] != 300 {
		t.Fatalf("bound units = %v", intake.bound)
	}
	intake.Reset()
	if intake.stage != townIntakeIdle || intake.bound != nil {
		t.Fatalf("Reset() kept state: stage=%q bound=%v", intake.stage, intake.bound)
	}
}

func TestTownIntakeTickWithoutUnidentifiedItemsEndsImmediately(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(false, crowdedIntakeItems(8))
	if result := intake.Tick(state); !result.Done || result.Reason != "town_intake_nothing_to_identify" {
		t.Fatalf("nothing to identify result = %+v", result)
	}
}
