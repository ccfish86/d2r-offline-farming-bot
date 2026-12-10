package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

func mapCacheTestStore(t *testing.T, cfg *config.Config) *MapCacheStore {
	t.Helper()
	cfg.Routes.CampfireFile = filepath.Join(t.TempDir(), "map-cache.local.yaml")
	store, err := NewMapCacheStore(cfg, config.NewLogger("error"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func mapCacheTestConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(filepath.Join("..", "..", "configs", "config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Session.Character = "MrBones"
	cfg.Session.Difficulty = "nightmare"
	return cfg
}

func mapCacheTestState(seed uint32, area world.AreaID) world.State {
	return world.State{
		At: time.Now(), Valid: true, Phase: world.GamePhaseInGame,
		Area: world.LookupArea(area), Player: world.Player{Position: world.Position{X: 5000, Y: 3000}},
		Identity: world.GameIdentity{Valid: true, CharacterName: "MrBones", MapSeed: seed},
	}
}

// mapCacheWaypointObject ist der Wegpunkt aus objects.txt (237 = WaypointAct3),
// den die Layout-Bindung als stabilen Anker liest.
func mapCacheWaypointObject(x, y uint32) world.Object {
	return world.Object{Kind: world.ObjectKindWaypoint, ID: 237, UnitID: 50, Position: world.Position{X: x, Y: y}}
}

func mapCacheChestObject(unitID uint32, x, y uint32) world.Object {
	return world.Object{
		Kind: world.ObjectKindSuperChest, ID: world.JungleChest2ID, UnitID: unitID,
		Position: world.Position{X: x, Y: y}, AreaKnown: true, AreaID: uint32(world.LowerKurast),
	}
}

func mapCacheSuperChestObject(unitID, objectID uint32, x, y uint32) world.Object {
	return world.Object{
		Kind: world.ObjectKindSuperChest, ID: objectID, UnitID: unitID,
		Position: world.Position{X: x, Y: y}, AreaKnown: true, AreaID: uint32(world.LowerKurast),
	}
}

func mapCacheRackObject(unitID uint32, x, y uint32) world.Object {
	return world.Object{
		Kind: world.ObjectKindRack, ID: world.ArmorStand1ID, UnitID: unitID,
		Position: world.Position{X: x, Y: y}, AreaKnown: true, AreaID: uint32(world.LowerKurast),
	}
}

func TestMapCacheStorePersistsAnchorsPerMapBinding(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	state := mapCacheTestState(42, world.LowerKurast)
	state.Objects = append(state.Objects,
		mapCacheWaypointObject(5000, 3000),
		world.Object{Kind: world.ObjectKindCampFire, ID: world.CampFireID, UnitID: 900, Position: world.Position{X: 5000, Y: 3000}},
		mapCacheChestObject(901, 5400, 3000),
	)

	store.LearnAnchors(state)
	if got := store.Anchors(state); len(got) != 2 {
		t.Fatalf("remembered anchors = %+v, want camp fire and super chest", got)
	}

	// Ein neuer Store liest die Datei; derselbe Seed liefert dieselben Anker.
	reloaded, err := NewMapCacheStore(cfg, config.NewLogger("error"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Anchors(state); len(got) != 2 {
		t.Fatalf("reloaded anchors = %+v, want both anchors", got)
	}
	if got := reloaded.Anchors(mapCacheTestState(43, world.LowerKurast)); len(got) != 0 {
		t.Fatalf("new map seed anchors = %+v, want none", got)
	}
	if got := reloaded.Anchors(mapCacheTestState(42, world.KurastBazaar)); len(got) != 0 {
		t.Fatalf("foreign area anchors = %+v, want none", got)
	}
}

func TestMapCacheStoreNeverOverwritesCorruptFile(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	corrupt := []byte("schema_version: [")
	if err := os.WriteFile(store.path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	state := mapCacheTestState(42, world.LowerKurast)
	state.Objects = append(state.Objects, mapCacheChestObject(901, 5400, 3000))

	store.LearnAnchors(state)
	if got := store.Anchors(state); len(got) != 0 {
		t.Fatalf("corrupt file anchors = %+v, want none", got)
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(corrupt) {
		t.Fatalf("corrupt file overwritten with %q", data)
	}
}

// Anker aus den Schemata 1 und 2 können während einer abgebrochenen ersten
// Fahrt nur teilweise gelernt sein und würden einen Camp dauerhaft auslassen.
// Das Laden verwirft sie und behält nur die Layout-Bindung.
func TestMapCacheDropsAnchorsFromOlderSchemas(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	legacy := []byte("schema_version: 2\nmaps:\n  - character: MrBones\n    difficulty: nightmare\n    game_version: \"\"\n    map_seed: 42\n    area_id: 79\n    layout_anchors:\n      - o:237:5000,3000\n    anchors:\n      - {kind: super_chest, object_id: 183, x: 5400, y: 3000}\n    tour:\n      - {x: 5000, y: 3000}\n")
	if err := os.WriteFile(store.path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := mustLoadMapCache(t, store.path)
	if manifest.SchemaVersion != mapCacheSchemaVersion {
		t.Fatalf("schema = %d, want %d", manifest.SchemaVersion, mapCacheSchemaVersion)
	}
	seed := uint32(42)
	if got := manifest.AnchorsOf("MrBones", "nightmare", "", &seed, world.LowerKurast); len(got) != 0 {
		t.Fatalf("old anchors = %+v, want them discarded", got)
	}
	if len(manifest.Maps) != 1 || len(manifest.Maps[0].LayoutAnchors) != 1 {
		t.Fatalf("layout binding = %+v, want it preserved", manifest.Maps)
	}
}

func mustLoadMapCache(t *testing.T, path string) MapCacheManifest {
	t.Helper()
	manifest, err := LoadMapCache(path)
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

// Der Cache merkt nur Supertruhen der Hüttenklasse `JungleChest2` (183) und
// Lagerfeuer. Truhen der Klasse 181 und Gestelle werden im Camp bedient, bilden
// aber keinen Anker: Mit ihnen wächst die Anflugroute über das ganze Camp und
// `chest_sweep` läuft ins Zeitlimit.
func TestMapCacheLearnsOnlyJungleChest2AndCamps(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	state := mapCacheTestState(42, world.LowerKurast)
	state.Objects = append(state.Objects,
		mapCacheWaypointObject(5000, 3000),
		world.Object{Kind: world.ObjectKindCampFire, ID: world.CampFireID, UnitID: 900, Position: world.Position{X: 5200, Y: 3200}},
		mapCacheSuperChestObject(901, world.JungleChest2ID, 5400, 3000),
		// 181 neben der Hütte: wird geöffnet, aber nie Anker.
		mapCacheSuperChestObject(902, world.JungleChestID, 5420, 3000),
		// 181 an derselben Kachel wie eine 183 bleibt ebenfalls draußen.
		mapCacheSuperChestObject(903, world.JungleChestID, 5400, 3000),
		mapCacheSuperChestObject(905, world.JungleChest2ID, 7030, 2960),
		mapCacheRackObject(906, 7040, 2950),
	)

	store.LearnAnchors(state)
	anchors := store.Anchors(state)
	wanted := []world.Position{{X: 5200, Y: 3200}, {X: 5400, Y: 3000}, {X: 7030, Y: 2960}}
	if len(anchors) != len(wanted) {
		t.Fatalf("learned anchors = %+v, want %+v", anchors, wanted)
	}
	for _, want := range wanted {
		found := false
		for _, anchor := range anchors {
			if anchor.Position == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("anchor %+v missing in %+v", want, anchors)
		}
	}
	for _, anchor := range anchors {
		if anchor.Position == (world.Position{X: 5420, Y: 3000}) || anchor.Position == (world.Position{X: 7040, Y: 2950}) {
			t.Fatalf("JungleChest 181 or rack became an anchor: %+v", anchor)
		}
	}
}

// Lern-Ticks sehen mit jedem Anflug mehr Räume und damit mehr Truhen der Klasse
// 183. Ohne Grenze wächst der Ankersatz mit jedem Lauf; die Flugroute wird länger
// und `chest_sweep` läuft ins Zeitlimit.
func TestMapCacheCapsChestAnchorsPerMap(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	state := mapCacheTestState(42, world.LowerKurast)
	state.Objects = append(state.Objects, mapCacheWaypointObject(5000, 3000))
	for index := 0; index < mapCacheMaxChestAnchors+4; index++ {
		state.Objects = append(state.Objects, mapCacheChestObject(uint32(100+index), uint32(5400+40*index), 3000))
	}

	store.LearnAnchors(state)
	if got := len(store.Anchors(state)); got != mapCacheMaxChestAnchors {
		t.Fatalf("learned anchors = %d, want cap %d", got, mapCacheMaxChestAnchors)
	}

	// Ein weiterer Lauf mit demselben Satz schreibt nichts dazu.
	store.LearnAnchors(state)
	if got := len(store.Anchors(state)); got != mapCacheMaxChestAnchors {
		t.Fatalf("anchors after second learn = %d, want cap %d", got, mapCacheMaxChestAnchors)
	}
}

// Eine bereits überfüllte Datei wird beim Laden gekappt, damit der nächste Sweep
// nicht den alten Ankersatz abfliegt.
func TestMapCacheTrimsExcessChestAnchorsOnLoad(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	anchors := ""
	for index := 0; index < mapCacheMaxChestAnchors+4; index++ {
		anchors += fmt.Sprintf("      - {kind: super_chest, object_id: 183, x: %d, y: 3000}\n", 5400+40*index)
	}
	current := []byte("schema_version: 4\nmaps:\n  - character: MrBones\n    difficulty: nightmare\n    game_version: \"\"\n    map_seed: 42\n    area_id: 79\n    layout_anchors:\n      - o:237:5000,3000\n    anchors:\n" + anchors)
	if err := os.WriteFile(store.path, current, 0o600); err != nil {
		t.Fatal(err)
	}

	manifest := mustLoadMapCache(t, store.path)
	seed := uint32(42)
	if got := len(manifest.AnchorsOf("MrBones", "nightmare", "", &seed, world.LowerKurast)); got != mapCacheMaxChestAnchors {
		t.Fatalf("loaded chest anchors = %d, want cap %d", got, mapCacheMaxChestAnchors)
	}
}

// Ältere Dateien führen auch Klasse 181 als Truhen-Anker. Das Laden verwirft sie,
// damit ein bereits verschmutzter Cache ohne Handarbeit sauber wird.
func TestMapCacheDropsJungleChest1AnchorsOnLoad(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	current := []byte("schema_version: 4\nmaps:\n  - character: MrBones\n    difficulty: nightmare\n    game_version: \"\"\n    map_seed: 42\n    area_id: 79\n    layout_anchors:\n      - o:237:5000,3000\n    anchors:\n      - {kind: super_chest, object_id: 181, x: 5400, y: 3000}\n      - {kind: super_chest, object_id: 183, x: 5420, y: 3000}\n      - {kind: camp_fire, object_id: 435, x: 5200, y: 3200}\n    tour:\n      - {x: 5420, y: 3000}\n")
	if err := os.WriteFile(store.path, current, 0o600); err != nil {
		t.Fatal(err)
	}

	manifest := mustLoadMapCache(t, store.path)
	seed := uint32(42)
	anchors := manifest.AnchorsOf("MrBones", "nightmare", "", &seed, world.LowerKurast)
	if len(anchors) != 2 {
		t.Fatalf("loaded anchors = %+v, want 183 chest and camp fire only", anchors)
	}
	for _, anchor := range anchors {
		if anchor.Kind == tasks.MapAnchorSuperChest && anchor.ObjectID != world.JungleChest2ID {
			t.Fatalf("foreign chest anchor survived loading: %+v", anchor)
		}
	}
}

// Ein Truhen-Anker, den der Sweep im Flug nicht erreicht, bleibt gesperrt: Die
// Truhe wird beim nächsten Anflug wieder sichtbar, erreichbar aber nicht.
func TestMapCacheBlocksUnreachableChestAnchor(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	state := mapCacheTestState(42, world.LowerKurast)
	state.Objects = append(state.Objects,
		mapCacheWaypointObject(5000, 3000),
		mapCacheChestObject(901, 5400, 3000),
	)
	store.LearnAnchors(state)
	if got := store.Anchors(state); len(got) != 1 {
		t.Fatalf("anchors = %+v, want the learned super chest", got)
	}

	store.MarkBlocked(state, world.Position{X: 5400, Y: 3000})
	if got := store.Anchors(state); len(got) != 0 {
		t.Fatalf("anchors = %+v, want none for a blocked chest", got)
	}
	if got := store.Blocked(state); len(got) != 1 {
		t.Fatalf("blocked = %+v, want the marked tile", got)
	}

	// Die Truhe bleibt sichtbar; das Lernen darf sie nicht wieder aufnehmen.
	store.LearnAnchors(state)
	if got := store.Anchors(state); len(got) != 0 {
		t.Fatalf("anchors after relearn = %+v, want the blocked chest to stay out", got)
	}

	manifest := mustLoadMapCache(t, store.path)
	if len(manifest.Maps) != 1 || len(manifest.Maps[0].Blocked) != 1 || len(manifest.Maps[0].Anchors) != 0 {
		t.Fatalf("manifest = %+v, want one blocked tile and no chest anchor", manifest.Maps)
	}
}

// Schema 3 merkte jede Truhe der Supertruhen-Klassen. Das Laden verwirft diese
// Sweep-Anker samt Tour und behält Stadt-NPCs und Layout-Bindung.
func TestMapCacheDropsUnconfirmedSweepAnchorsFromSchema3(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	legacy := []byte("schema_version: 3\nmaps:\n  - character: MrBones\n    difficulty: nightmare\n    game_version: \"\"\n    map_seed: 42\n    area_id: 79\n    layout_anchors:\n      - o:237:5000,3000\n    anchors:\n      - {kind: super_chest, object_id: 183, x: 5400, y: 3000}\n      - {kind: camp_fire, object_id: 435, x: 5200, y: 3200}\n      - {kind: npc, object_id: 255, x: 5128, y: 5091}\n    tour:\n      - {x: 5400, y: 3000}\n")
	if err := os.WriteFile(store.path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	manifest := mustLoadMapCache(t, store.path)
	if manifest.SchemaVersion != mapCacheSchemaVersion {
		t.Fatalf("schema = %d, want %d", manifest.SchemaVersion, mapCacheSchemaVersion)
	}
	seed := uint32(42)
	anchors := manifest.AnchorsOf("MrBones", "nightmare", "", &seed, world.LowerKurast)
	if len(anchors) != 1 || anchors[0].Kind != tasks.MapAnchorNPC {
		t.Fatalf("schema-3 anchors = %+v, want only the town NPC", anchors)
	}
	if len(manifest.Maps) != 1 || len(manifest.Maps[0].Tour) != 0 || len(manifest.Maps[0].LayoutAnchors) != 1 {
		t.Fatalf("schema-3 map = %+v, want tour dropped and layout kept", manifest.Maps)
	}
}

// Ein neu erzeugtes Layout unter derselben Seed-Kennung darf den Cache nicht
// weiter bedienen: Der alte Supertruhen-Anker würde in eine fremde Karte
// springen. Der nächste Lern-Tick setzt den Eintrag neu auf.
func TestMapCacheDropsAnchorsOnLayoutMismatch(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	learned := mapCacheTestState(42, world.LowerKurast)
	learned.Objects = append(learned.Objects, mapCacheWaypointObject(5000, 3000), mapCacheChestObject(901, 5400, 3000))
	store.LearnAnchors(learned)

	regenerated := mapCacheTestState(42, world.LowerKurast)
	regenerated.Objects = append(regenerated.Objects, mapCacheWaypointObject(5200, 3000), mapCacheChestObject(902, 5600, 3000))
	if got := store.Anchors(regenerated); len(got) != 0 {
		t.Fatalf("mismatched layout anchors = %+v, want none", got)
	}

	store.LearnAnchors(regenerated)
	got := store.Anchors(regenerated)
	if len(got) != 1 {
		t.Fatalf("relearned anchors = %+v, want the new super chest only", got)
	}
	if got[0].Position != (world.Position{X: 5600, Y: 3000}) {
		t.Fatalf("relearned anchor = %+v, want the new chest tile", got[0])
	}
}

func TestMapCacheLearnsTourOnlyWhenCoveredAndCheaper(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	state := mapCacheTestState(42, world.LowerKurast)
	state.Objects = append(state.Objects,
		mapCacheWaypointObject(5000, 3000),
		mapCacheChestObject(901, 5000, 3000),
		mapCacheChestObject(902, 5600, 3000),
		mapCacheChestObject(903, 5300, 3300),
	)
	store.LearnAnchors(state)

	// A partial order covers only one anchor and must not become the route.
	store.LearnTour(state, []world.Position{{X: 5000, Y: 3000}})
	if got := store.Tour(state); len(got) != 0 {
		t.Fatalf("partial tour = %+v, want none", got)
	}

	store.LearnTour(state, []world.Position{{X: 5000, Y: 3000}, {X: 5600, Y: 3000}, {X: 5300, Y: 3300}})
	if got := store.Tour(state); len(got) != 3 || got[1] != (world.Position{X: 5600, Y: 3000}) {
		t.Fatalf("learned tour = %+v, want the full first order", got)
	}

	// Die Umkehrung ist kürzer (424 + 300 statt 600 + 424) und ersetzt die Route.
	store.LearnTour(state, []world.Position{{X: 5000, Y: 3000}, {X: 5300, Y: 3300}, {X: 5600, Y: 3000}})
	if got := store.Tour(state); len(got) != 3 || got[1] != (world.Position{X: 5300, Y: 3300}) {
		t.Fatalf("cheaper tour = %+v, want the shorter second order", got)
	}

	// Eine teurere Reihenfolge ersetzt die gemerkte Route nicht.
	store.LearnTour(state, []world.Position{{X: 5600, Y: 3000}, {X: 5300, Y: 3300}, {X: 5000, Y: 3000}})
	if got := store.Tour(state); len(got) != 3 || got[0] != (world.Position{X: 5000, Y: 3000}) {
		t.Fatalf("tour after expensive order = %+v, want the cheaper order kept", got)
	}

	// Ein später gelernter Anker macht die alte Route ungültig.
	extended := state
	extended.Objects = append(append([]world.Object(nil), state.Objects...), mapCacheChestObject(904, 5800, 3200))
	store.LearnAnchors(extended)
	if got := store.Tour(extended); len(got) != 0 {
		t.Fatalf("tour covering a stale anchor set = %+v, want none", got)
	}
}

func TestMapCacheRemembersTownNPC(t *testing.T) {
	cfg := mapCacheTestConfig(t)
	store := mapCacheTestStore(t, cfg)
	state := mapCacheTestState(7, world.KurastDocks)
	state.Objects = append(state.Objects, mapCacheWaypointObject(5159, 5049))
	state.Monsters = append(state.Monsters,
		world.Monster{NPCID: world.CainAct3, UnitID: 77, Position: world.Position{X: 5141, Y: 5057}},
		world.Monster{NPCID: world.Ormus, UnitID: 78, Position: world.Position{X: 5180, Y: 5100}},
	)

	store.LearnAnchors(state)
	position, ok := store.RememberedNPC(state, world.CainAct3)
	if !ok || position != (world.Position{X: 5141, Y: 5057}) {
		t.Fatalf("remembered Cain = %+v ok=%t", position, ok)
	}
	if _, ok := store.RememberedNPC(state, world.Ormus); !ok {
		t.Fatal("remembered Ormus missing")
	}
}

func TestMapCacheAllowsLowerKurastWithoutRoute(t *testing.T) {
	cfg := availabilityConfig(t)
	writeTestRouteAssignments(t, cfg, map[tasks.RunID]string{
		tasks.RunIDCountess: "black-marsh-cellar5-nightmare-mrbones", tasks.RunIDMephisto: "durance-2-mephisto-nightmare-mrbones",
	})
	state, fingerprint := egressTestState(t)
	saveEgressTestRoute(t, cfg.ResolvePath(cfg.Town.Egress[town.OriginAct3].RoutesDirectory), state, fingerprint)
	seed := state.Identity.MapSeed
	context := RunAvailabilityContext{
		Character: "MrBones", CharacterClass: "necromancer", Difficulty: "nightmare", GameVersion: "3.2.92777", MapSeed: &seed,
	}

	report, err := ResolveRunAvailabilities(cfg, context)
	if err != nil {
		t.Fatal(err)
	}
	lowerKurast, _ := findRunAvailability(report.Runs, tasks.RunIDLowerKurast)
	if !containsRunReason(lowerKurast.Reasons, tasks.RunReasonRouteAssignmentMissing) {
		t.Fatalf("Lower Kurast reasons without anchors = %v", lowerKurast.Reasons)
	}

	if err := writeTestMapCache(cfg, state); err != nil {
		t.Fatal(err)
	}
	report, err = ResolveRunAvailabilities(cfg, context)
	if err != nil {
		t.Fatal(err)
	}
	lowerKurast, _ = findRunAvailability(report.Runs, tasks.RunIDLowerKurast)
	if lowerKurast.Status != tasks.RunAvailabilityAvailable || len(lowerKurast.Reasons) != 0 {
		t.Fatalf("Lower Kurast availability with anchors = %+v", lowerKurast)
	}
	if lowerKurast.Route.RouteID != "" {
		t.Fatalf("Lower Kurast route = %+v, want no route binding", lowerKurast.Route)
	}
}

func writeTestMapCache(cfg *config.Config, state world.State) error {
	manifest := MapCacheManifest{SchemaVersion: mapCacheSchemaVersion, Maps: []MapCacheMap{{
		Character: state.Identity.CharacterName, Difficulty: cfg.Session.Difficulty, GameVersion: cfg.Memory.GameVersion,
		MapSeed: state.Identity.MapSeed, AreaID: world.LowerKurast,
		Anchors: []MapCacheAnchor{
			{Kind: string(tasks.MapAnchorSuperChest), ObjectID: world.JungleChest2ID, X: 5400, Y: 3000},
		},
		UpdatedAt: time.Now().UTC(),
	}}}
	store := &MapCacheStore{path: cfg.ResolvePath(cfg.Routes.CampfireFile), manifest: manifest}
	return store.writeLocked()
}
