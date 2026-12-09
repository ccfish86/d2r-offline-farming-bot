package app

import (
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/loot"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/telemetry"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// townIntakeTestState baut einen Kurast-Docks-Snapshot mit dem Akt-3-Cain in
// Reichweite und einem Inventar, dessen freie Zellen der Test vorgibt. Die
// Stadtvariante `cain3` ist bewusst gewählt: `cain5` spawnt nur im Lager der Jägerinnen.
func townIntakeTestState(unidentified bool, items []world.Item) world.State {
	state := world.State{
		Valid: true, Phase: world.GamePhaseInGame, Generation: 1, At: time.Unix(1700, 0),
		Area:     world.LookupArea(world.KurastDocks),
		Player:   world.Player{Position: world.Position{X: 100, Y: 100}},
		Monsters: []world.Monster{{NPCID: world.CainAct3, UnitID: 77, Position: world.Position{X: 104, Y: 100}}},
	}
	for index := range items {
		if unidentified && index == 0 {
			items[index].Identified = false
		}
	}
	state.Items = items
	return state
}

// townIntakeVendorState ergänzt einen Ormus in Reichweite des Stadt-Wegpunkts.
func townIntakeVendorState(items []world.Item) world.State {
	state := townIntakeTestState(false, items)
	state.Monsters = append(state.Monsters, world.Monster{NPCID: world.Ormus, UnitID: 88, Position: world.Position{X: 103, Y: 100}})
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

// sellableIntakeItems markiert den Bestand als Pickit-Verkaufstreffer.
func sellableIntakeItems(fill int) []world.Item {
	items := crowdedIntakeItems(fill)
	for index := range items {
		items[index].Type = "charm"
	}
	return items
}

func charmSellRules() []loot.PickitRuleSpec {
	return []loot.PickitRuleSpec{{ProfileID: "charms", RuleID: "charm-trash", Action: loot.ActionSell, Expression: `[type] == "charm"`}}
}

func newTownIntakeWithRules(t *testing.T, cfg town.EntryIntakeConfig, rules []loot.PickitRuleSpec, grid [][]int) *townIntakeAdapter {
	t.Helper()
	return newTownIntakeWithController(t, &mockInput{enabled: true}, cfg, rules, grid)
}

// newTownIntakeWithController erlaubt Tests, die gesendeten Eingaben des
// Force-Move-Wegs zu prüfen.
func newTownIntakeWithController(t *testing.T, controller *mockInput, cfg town.EntryIntakeConfig, rules []loot.PickitRuleSpec, grid [][]int) *townIntakeAdapter {
	t.Helper()
	return newTownIntakeWithCache(t, controller, cfg, rules, grid, nil)
}

// newTownIntakeWithCache bindet zusätzlich einen Karten-Cache, damit Tests eine
// gemerkte NPC-Kachel ohne laufende Enumeration prüfen können.
func newTownIntakeWithCache(t *testing.T, controller *mockInput, cfg town.EntryIntakeConfig, rules []loot.PickitRuleSpec, grid [][]int, cache *MapCacheStore) *townIntakeAdapter {
	t.Helper()
	pickit, err := loot.CompilePickitRules("intake", rules)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := loot.NewInventoryLock(grid)
	if err != nil {
		t.Fatal(err)
	}
	filter := loot.NewFilter(config.NewLogger("error"), lock, pickit)
	intake, err := newTownIntakeAdapter(config.NewLogger("error"), controller, pathing.DefaultConfig(), cfg, config.LootStashConfig{
		InventoryGeometry: map[string]config.LootInventoryGeometry{"1280x720": {Left: 847, Top: 369, CellWidth: 33, CellHeight: 33}},
	}, filter, cache, nil)
	if err != nil {
		t.Fatal(err)
	}
	return intake
}

func newTownIntakeForTest(t *testing.T, cfg town.EntryIntakeConfig) *townIntakeAdapter {
	t.Helper()
	return newTownIntakeWithRules(t, cfg, charmSellRules(), [][]int{{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
}

// newTownIntakeSellKeepForTest kennt zusätzlich einen bestätigten Keep-Treffer,
// damit die Verkaufskette vor jeder Eingabe erneut entscheiden kann.
func newTownIntakeSellKeepForTest(t *testing.T, cfg town.EntryIntakeConfig) *townIntakeAdapter {
	t.Helper()
	rules := append(charmSellRules(), loot.PickitRuleSpec{ProfileID: "rings", RuleID: "ring-keep", Action: loot.ActionKeep, Expression: `[type] == "ring"`})
	return newTownIntakeWithRules(t, cfg, rules, [][]int{{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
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

// TestTownIntakePendingAcceptsIdentifiedWork deckt die zweite Startbedingung ab:
// Ein volles Inventar aus bereits identifizierten Stücken darf die Passage nicht
// blockieren. Gesperrte Zellen und Items ohne Regel lösen sie nicht aus.
func TestTownIntakePendingAcceptsIdentifiedWork(t *testing.T) {
	enabled := town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4}
	open := [][]int{{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}
	locked := [][]int{{1, 1, 1, 1, 1, 1, 1, 1, 1, 1}}
	for _, tc := range []struct {
		name    string
		rules   []loot.PickitRuleSpec
		grid    [][]int
		items   func() []world.Item
		pending bool
	}{
		{name: "Verkaufstreffer", rules: charmSellRules(), grid: open, items: func() []world.Item { return sellableIntakeItems(8) }, pending: true},
		{name: "Keep-Treffer", rules: []loot.PickitRuleSpec{{ProfileID: "rings", RuleID: "ring-keep", Action: loot.ActionKeep, Expression: `[type] == "ring"`}}, grid: open, items: func() []world.Item {
			items := crowdedIntakeItems(8)
			items[0].Type = "ring"
			return items
		}, pending: true},
		{name: "Verkaufstreffer mit genug Platz", rules: charmSellRules(), grid: open, items: func() []world.Item { return sellableIntakeItems(2) }, pending: false},
		{name: "Verkaufstreffer in gesperrten Zellen", rules: charmSellRules(), grid: locked, items: func() []world.Item { return sellableIntakeItems(8) }, pending: false},
		{name: "ohne Regel", rules: charmSellRules(), grid: open, items: func() []world.Item { return crowdedIntakeItems(8) }, pending: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			intake := newTownIntakeWithRules(t, enabled, tc.rules, tc.grid)
			if got := intake.Pending(townIntakeTestState(false, tc.items())); got != tc.pending {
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

// TestTownIntakeWalksToDistantCain deckt den Weg ab: Der Stadt-Wegpunkt in
// Kurast Docks liegt außerhalb der Klickdistanz zu Cain. Statt fail-closed zu
// enden, läuft die Passage per Force Move zu Cain.
func TestTownIntakeWalksToDistantCain(t *testing.T) {
	controller := &mockInput{enabled: true}
	intake := newTownIntakeWithController(t, controller, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4},
		charmSellRules(), [][]int{{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}})
	state := townIntakeTestState(true, crowdedIntakeItems(8))
	state.Monsters[0].Position = world.Position{X: 100 + uint32(townIntakeMaxDistance) + 5, Y: 100}
	if result := intake.Tick(state); result.Done {
		t.Fatalf("distant Cain ended the passage: %+v", result)
	}
	if intake.stage != townIntakeWalk || intake.walk == nil || intake.walk.vendor {
		t.Fatalf("stage=%q walk=%+v, want a Cain walk", intake.stage, intake.walk)
	}
	state.At = state.At.Add(time.Second)
	if result := intake.Tick(state); result.Done {
		t.Fatalf("walk step ended the passage: %+v", result)
	}
	if controller.lastClientX == 0 && controller.lastClientY == 0 {
		t.Fatal("no force move was sent toward Cain")
	}
}

// TestTownIntakeWalkReachesCain hält fest, dass der Weg in den regulären
// Klickpfad übergeht, sobald Cain in Reichweite steht.
func TestTownIntakeWalkReachesCain(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(true, crowdedIntakeItems(8))
	state.Monsters[0].Position = world.Position{X: 100 + uint32(townIntakeMaxDistance) + 5, Y: 100}
	intake.Tick(state)

	state.Player.Position = world.Position{X: 108, Y: 100}
	state.At = state.At.Add(time.Second)
	if result := intake.Tick(state); result.Done {
		t.Fatalf("arrival ended the passage: %+v", result)
	}
	if intake.stage != townIntakeNPC || intake.walk != nil {
		t.Fatalf("stage=%q walk=%+v, want the Cain click path", intake.stage, intake.walk)
	}
}

// TestTownIntakeWalkTimesOutWithoutProgress hält den fail-closed-Abbruch des
// Wegs fest: Ohne Annäherung endet die Passage mit einem eigenen Grund.
func TestTownIntakeWalkTimesOutWithoutProgress(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(true, crowdedIntakeItems(8))
	state.Monsters[0].Position = world.Position{X: 100 + uint32(townIntakeMaxDistance) + 5, Y: 100}
	intake.Tick(state)

	state.At = state.At.Add(townIntakeApproachTimeout + time.Second)
	if result := intake.Tick(state); !result.Done || result.Reason != "town_intake_cain_approach_timeout" {
		t.Fatalf("walk timeout result = %+v", result)
	}
}

// TestTownIntakeWalksToDistantVendor deckt den Händlerweg ab: Auch Ormus kann
// außerhalb der Klickdistanz stehen; der Weg endet in der Verkaufskette.
func TestTownIntakeWalksToDistantVendor(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeVendorState(sellableIntakeItems(8))
	state.Monsters[1].Position = world.Position{X: 100 + uint32(townIntakeVendorMaxDistance) + 5, Y: 100}
	if result := intake.Tick(state); result.Done {
		t.Fatalf("distant vendor ended the passage: %+v", result)
	}
	if intake.stage != townIntakeWalk || intake.walk == nil || !intake.walk.vendor {
		t.Fatalf("stage=%q walk=%+v, want a vendor walk", intake.stage, intake.walk)
	}

	state.Player.Position = world.Position{X: 108, Y: 100}
	state.At = state.At.Add(time.Second)
	if result := intake.Tick(state); result.Done {
		t.Fatalf("vendor arrival ended the passage: %+v", result)
	}
	if intake.stage != townIntakeVendor || len(intake.sellQueue) != 8 {
		t.Fatalf("stage=%q queue=%v, want the vendor path", intake.stage, intake.sellQueue)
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

func TestTownIntakeTickWithoutWorkEndsImmediately(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(false, crowdedIntakeItems(8))
	if result := intake.Tick(state); !result.Done || result.Reason != "" {
		t.Fatalf("nothing to do result = %+v", result)
	}
}

// TestTownIntakeArmsVendorForIdentifiedSellMatches deckt den Händlerweg ab: Ohne
// unbekanntes Stück springt die Passage direkt zu Ormus und pinnt genau die
// Verkaufstreffer, die in ungeschützten Zellen liegen.
func TestTownIntakeArmsVendorForIdentifiedSellMatches(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeVendorState(sellableIntakeItems(8))
	if result := intake.Tick(state); result.Done {
		t.Fatalf("vendor arming ended the passage: %+v", result)
	}
	if intake.stage != townIntakeVendor {
		t.Fatalf("stage = %q, want %q", intake.stage, townIntakeVendor)
	}
	if len(intake.sellQueue) != 8 || intake.sellIndex != 0 || intake.sellExec != nil {
		t.Fatalf("sell queue = %v index=%d exec=%v", intake.sellQueue, intake.sellIndex, intake.sellExec)
	}
}

// TestTownIntakeSkipsLockedCells hält die Operator-Entscheidung fest: Stücke in
// gesperrten Zellen werden weder verkauft noch abgelegt.
func TestTownIntakeSkipsLockedCells(t *testing.T) {
	intake := newTownIntakeWithRules(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4}, charmSellRules(),
		[][]int{{1, 1, 1, 0, 0, 0, 0, 0, 0, 0}})
	state := townIntakeVendorState(sellableIntakeItems(8))
	if result := intake.Tick(state); result.Done {
		t.Fatalf("vendor arming ended the passage: %+v", result)
	}
	if len(intake.sellQueue) != 5 {
		t.Fatalf("sell queue = %v, want only the 5 unlocked units", intake.sellQueue)
	}
}

// TestTownIntakeMissingVendorFallsBackToDrop hält die Fail-Closed-Semantik fest:
// Ohne Händler endet die Passage nicht hart, sondern überlässt die Verkaufsware
// dem Ablegen und merkt sich den ursprünglichen Grund.
func TestTownIntakeMissingVendorFallsBackToDrop(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeTestState(false, sellableIntakeItems(8))
	if result := intake.Tick(state); result.Done {
		t.Fatalf("vendor fallback ended the passage early: %+v", result)
	}
	if intake.stage != townIntakeVendorClose || intake.pendingReason != "town_intake_vendor_not_found" {
		t.Fatalf("stage=%q reason=%q", intake.stage, intake.pendingReason)
	}
	if result := intake.Tick(state); result.Done {
		t.Fatalf("drop arming ended the passage: %+v", result)
	}
	if intake.stage != townIntakeDrop {
		t.Fatalf("stage = %q, want %q", intake.stage, townIntakeDrop)
	}
}

// TestTownIntakeSellRecheckRevokesKeepDrift deckt die Verkaufskette ab: Ein
// gepinntes Stück, das nach der Identifikation zum Keep wird, darf keine
// Eingabe auslösen.
func TestTownIntakeSellRecheckRevokesKeepDrift(t *testing.T) {
	intake := newTownIntakeSellKeepForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeVendorState(sellableIntakeItems(8))
	state.UI.NPCShopOpen = true
	state.Items[0].Type = "ring"
	intake.stage = townIntakeSell
	intake.sellQueue = []uint32{300}
	if result := intake.Tick(state); result.Done {
		t.Fatalf("revoked sell ended the passage: %+v", result)
	}
	if intake.sellExec != nil || intake.sellIndex != 1 || intake.sold != 0 {
		t.Fatalf("revoked sell kept an executor: exec=%v index=%d sold=%d", intake.sellExec, intake.sellIndex, intake.sold)
	}
}

// TestTownIntakeSellCompletesOnlyAfterItemLeftInventory hält fest, dass der
// Händlerklick allein keinen Verkauf abschließt.
func TestTownIntakeSellCompletesOnlyAfterItemLeftInventory(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeVendorState(sellableIntakeItems(8))
	state.UI.NPCShopOpen = true
	intake.stage = townIntakeSell
	intake.sellQueue = []uint32{300}
	if result := intake.Tick(state); result.Done {
		t.Fatalf("sell input ended the passage: %+v", result)
	}
	if intake.sellExec == nil || intake.sold != 0 {
		t.Fatalf("sell did not arm an executor: exec=%v sold=%d", intake.sellExec, intake.sold)
	}
	if result := intake.Tick(state); result.Done {
		t.Fatalf("unverified sell ended the passage: %+v", result)
	}
	if intake.sold != 0 {
		t.Fatalf("sold = %d before the item left the inventory", intake.sold)
	}
	state.Items = state.Items[1:]
	if result := intake.Tick(state); result.Done {
		t.Fatalf("verified sell ended the passage: %+v", result)
	}
	if intake.sold != 1 || intake.sellIndex != 1 || intake.sellExec != nil {
		t.Fatalf("verified sell state: sold=%d index=%d exec=%v", intake.sold, intake.sellIndex, intake.sellExec)
	}
}

// intakeTelemetryRecorder sammelt die Statistik-Ereignisse der Passage, damit
// Tests bestätigte Verkäufe und Ablegen ohne laufenden Recorder prüfen können.
type intakeTelemetryRecorder struct {
	events []town.ExecutorEvent
}

func (r *intakeTelemetryRecorder) EmitTown(event town.ExecutorEvent) error {
	r.events = append(r.events, event)
	return nil
}

// TestTownIntakeEmitsConfirmedSellAndDropEvents hält fest, dass nur bestätigte
// Inventar-Austritte in die Lauf-Statistik gelangen.
func TestTownIntakeEmitsConfirmedSellAndDropEvents(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	recorder := &intakeTelemetryRecorder{}
	intake.telemetry = recorder
	items := sellableIntakeItems(2)
	state := townIntakeTestState(false, items)
	intake.sellItem = items[0]
	intake.sellPolicy = loot.PickitResult{ProfileID: "charms", RuleID: "charm-trash", Action: loot.ActionSell}
	intake.emitSoldItem()
	intake.dropItems = items
	if dropped := intake.emitDroppedItems(state); dropped != 0 {
		t.Fatalf("drop count before the item left the inventory = %d", dropped)
	}
	state.Items[1].Location = world.ItemLocationGround
	if dropped := intake.emitDroppedItems(state); dropped != 1 {
		t.Fatalf("confirmed drop count = %d", dropped)
	}
	if len(recorder.events) != 2 {
		t.Fatalf("events = %+v", recorder.events)
	}
	if recorder.events[0].Event != string(telemetry.SellSuccess) || recorder.events[0].VendorUnitID != items[0].UnitID || recorder.events[0].PickitAction != string(loot.ActionSell) {
		t.Fatalf("sell event = %+v", recorder.events[0])
	}
	if recorder.events[1].Event != string(telemetry.ItemDropped) || recorder.events[1].VendorUnitID != items[1].UnitID {
		t.Fatalf("drop event = %+v", recorder.events[1])
	}
}

// TestTownIntakeSellWithoutOpenShopFailsClosed deckt den Händler-Gate ab: Ohne
// bestätigtes Händlerfenster wird kein Verkauf gesendet.
func TestTownIntakeSellWithoutOpenShopFailsClosed(t *testing.T) {
	intake := newTownIntakeForTest(t, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4})
	state := townIntakeVendorState(sellableIntakeItems(8))
	intake.stage = townIntakeSell
	intake.sellQueue = []uint32{300}
	if result := intake.Tick(state); result.Done {
		t.Fatalf("closed shop ended the passage: %+v", result)
	}
	if intake.sellExec != nil || intake.pendingReason != "town_intake_shop_not_open" {
		t.Fatalf("closed shop state: exec=%v reason=%q", intake.sellExec, intake.pendingReason)
	}
}

// TestTownIntakeWalksToRememberedCain deckt den Cache-Rückfall ab: Fehlt Cain
// im Snapshot, läuft die Passage zur gemerkten Kachel und endet dort
// fail-closed, statt eine Klickposition zu raten.
func TestTownIntakeWalksToRememberedCain(t *testing.T) {
	store := mapCacheTestStore(t, mapCacheTestConfig(t))
	learned := townIntakeTestState(true, crowdedIntakeItems(8))
	learned.Identity = world.GameIdentity{Valid: true, CharacterName: "MrBones", MapSeed: 42}
	learned.Monsters[0].Position = world.Position{X: 5000, Y: 3000}
	store.LearnAnchors(learned)

	intake := newTownIntakeWithCache(t, &mockInput{enabled: true}, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4},
		charmSellRules(), [][]int{{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}, store)
	state := townIntakeTestState(true, crowdedIntakeItems(8))
	state.Identity = learned.Identity
	state.Monsters = nil
	if result := intake.Tick(state); result.Done {
		t.Fatalf("remembered Cain ended the passage: %+v", result)
	}
	if intake.stage != townIntakeWalk || intake.walk == nil || intake.walk.vendor || intake.walk.npcID != 0 {
		t.Fatalf("stage=%q walk=%+v, want a cached Cain walk", intake.stage, intake.walk)
	}
	if intake.walk.target != (world.Position{X: 5000, Y: 3000}) {
		t.Fatalf("walk target = %+v, want the remembered tile", intake.walk.target)
	}

	// Ohne Enumeration an der gemerkten Kachel endet die Passage fail-closed.
	state.Player.Position = world.Position{X: 5000, Y: 3000}
	state.At = state.At.Add(time.Second)
	if result := intake.Tick(state); !result.Done || result.Reason != "town_intake_cain_not_found" {
		t.Fatalf("arrival without Cain result = %+v", result)
	}
}

// TestTownIntakeWalksToRememberedVendor hält den Händler-Rückfall fest: Ohne
// Ormus im Snapshot folgt der Verkaufsweg der gemerkten Kachel und endet am
// Ziel beim Ablegen.
func TestTownIntakeWalksToRememberedVendor(t *testing.T) {
	store := mapCacheTestStore(t, mapCacheTestConfig(t))
	learned := townIntakeVendorState(crowdedIntakeItems(8))
	learned.Identity = world.GameIdentity{Valid: true, CharacterName: "MrBones", MapSeed: 42}
	learned.Monsters[1].Position = world.Position{X: 5200, Y: 3000}
	store.LearnAnchors(learned)

	intake := newTownIntakeWithCache(t, &mockInput{enabled: true}, town.EntryIntakeConfig{Enabled: true, MaxFreeCells: 4},
		charmSellRules(), [][]int{{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}, store)
	state := townIntakeVendorState(sellableIntakeItems(8))
	state.Identity = learned.Identity
	// Cain bleibt sichtbar; Ormus fehlt und ist nur aus dem Cache bekannt.
	state.Monsters = state.Monsters[:1]
	if result := intake.Tick(state); result.Done {
		t.Fatalf("remembered vendor ended the passage: %+v", result)
	}
	if intake.stage != townIntakeWalk || intake.walk == nil || !intake.walk.vendor || intake.walk.npcID != 0 {
		t.Fatalf("stage=%q walk=%+v, want a cached vendor walk", intake.stage, intake.walk)
	}

	state.Player.Position = world.Position{X: 5200, Y: 3000}
	state.At = state.At.Add(time.Second)
	if result := intake.Tick(state); result.Done {
		t.Fatalf("vendor arrival ended the passage: %+v", result)
	}
	if intake.stage != townIntakeVendorClose || intake.pendingReason != "town_intake_vendor_not_found" {
		t.Fatalf("stage=%q reason=%q, want the drop fallback", intake.stage, intake.pendingReason)
	}
}
