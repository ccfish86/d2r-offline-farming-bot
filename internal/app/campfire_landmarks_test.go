package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

func campfireTestStore(t *testing.T, cfg *config.Config) *CampfireLandmarkStore {
	t.Helper()
	cfg.Routes.CampfireFile = filepath.Join(t.TempDir(), "campfire-landmarks.local.yaml")
	store, err := NewCampfireLandmarkStore(cfg, config.NewLogger("error"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func campfireTestState(seed uint32, area world.AreaID, fires ...world.Position) world.State {
	state := world.State{
		At: time.Now(), Valid: true, Phase: world.GamePhaseInGame,
		Area: world.LookupArea(area), Player: world.Player{Position: world.Position{X: 5000, Y: 3000}},
		Identity: world.GameIdentity{Valid: true, CharacterName: "MrBones", MapSeed: seed},
	}
	for index, fire := range fires {
		state.Objects = append(state.Objects, world.Object{
			Kind: world.ObjectKindCampFire, ID: world.CampFireID, UnitID: uint32(900 + index), Position: fire,
		})
	}
	return state
}

func TestCampfireLandmarkStorePersistsFiresPerMapBinding(t *testing.T) {
	cfg, err := config.Load(filepath.Join("..", "..", "configs", "config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Session.Character = "MrBones"
	cfg.Session.Difficulty = "nightmare"
	store := campfireTestStore(t, cfg)
	state := campfireTestState(42, world.LowerKurast, world.Position{X: 5000, Y: 3000}, world.Position{X: 5400, Y: 3000})

	store.LearnCampfires(state)
	if got := store.Campfires(state); len(got) != 2 {
		t.Fatalf("remembered fires = %v, want both camps", got)
	}

	// Ein neuer Store liest die Datei; derselbe Seed liefert dieselben Feuer.
	reloaded, err := NewCampfireLandmarkStore(cfg, config.NewLogger("error"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Campfires(state); len(got) != 2 {
		t.Fatalf("reloaded fires = %v, want both camps", got)
	}
	if got := reloaded.Campfires(campfireTestState(43, world.LowerKurast)); len(got) != 0 {
		t.Fatalf("new map seed fires = %v, want none", got)
	}
	if got := reloaded.Campfires(campfireTestState(42, world.KurastBazaar)); len(got) != 0 {
		t.Fatalf("foreign area fires = %v, want none", got)
	}
}

func TestCampfireLandmarkStoreNeverOverwritesCorruptFile(t *testing.T) {
	cfg, err := config.Load(filepath.Join("..", "..", "configs", "config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Session.Character = "MrBones"
	cfg.Session.Difficulty = "nightmare"
	store := campfireTestStore(t, cfg)
	corrupt := []byte("schema_version: [")
	if err := os.WriteFile(store.path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	state := campfireTestState(42, world.LowerKurast, world.Position{X: 5000, Y: 3000})

	store.LearnCampfires(state)
	if got := store.Campfires(state); len(got) != 0 {
		t.Fatalf("corrupt file fires = %v, want none", got)
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(corrupt) {
		t.Fatalf("corrupt file overwritten with %q", data)
	}
}

func TestCampfireLandmarksAllowLowerKurastWithoutRoute(t *testing.T) {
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
		t.Fatalf("Lower Kurast reasons without landmarks = %v", lowerKurast.Reasons)
	}

	if err := writeCampfireLandmarks(cfg, state); err != nil {
		t.Fatal(err)
	}
	report, err = ResolveRunAvailabilities(cfg, context)
	if err != nil {
		t.Fatal(err)
	}
	lowerKurast, _ = findRunAvailability(report.Runs, tasks.RunIDLowerKurast)
	if lowerKurast.Status != tasks.RunAvailabilityAvailable || len(lowerKurast.Reasons) != 0 {
		t.Fatalf("Lower Kurast availability with landmarks = %+v", lowerKurast)
	}
	if lowerKurast.Route.RouteID != "" {
		t.Fatalf("Lower Kurast route = %+v, want no route binding", lowerKurast.Route)
	}
}

func writeCampfireLandmarks(cfg *config.Config, state world.State) error {
	manifest := CampfireLandmarkManifest{SchemaVersion: campfireLandmarkSchemaVersion, Maps: []CampfireLandmarkMap{{
		Character: state.Identity.CharacterName, Difficulty: cfg.Session.Difficulty, GameVersion: cfg.Memory.GameVersion,
		MapSeed: state.Identity.MapSeed, AreaID: world.LowerKurast,
		Fires:     []CampfireLandmarkPoint{{X: 5000, Y: 3000}, {X: 5400, Y: 3000}},
		UpdatedAt: time.Now().UTC(),
	}}}
	store := &CampfireLandmarkStore{path: cfg.ResolvePath(cfg.Routes.CampfireFile), manifest: manifest}
	return store.writeLocked()
}
