package tasks

import (
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// fakeCampfireLandmarks is the remembered fire list for one map binding.
type fakeCampfireLandmarks struct {
	fires   []world.Position
	learned int
}

func (f *fakeCampfireLandmarks) Campfires(world.State) []world.Position {
	return append([]world.Position(nil), f.fires...)
}

func (f *fakeCampfireLandmarks) LearnCampfires(world.State) {
	f.learned++
}

func campfireRun(t *testing.T) *runPipeline {
	t.Helper()
	definition, ok := DefaultRunRegistry().Definition(RunIDLowerKurast)
	if !ok {
		t.Fatal("lower-kurast definition missing")
	}
	return &runPipeline{definition: definition}
}

func campfireState(player world.Position, fires ...world.Position) world.State {
	state := world.State{
		At: time.Now(), Valid: true, Phase: world.GamePhaseInGame,
		Area: world.LookupArea(world.LowerKurast), Player: world.Player{Position: player},
	}
	for index, fire := range fires {
		state.Objects = append(state.Objects, world.Object{
			Kind: world.ObjectKindCampFire, ID: world.CampFireID, UnitID: uint32(900 + index), Position: fire,
		})
	}
	return state
}

func TestCampfireCandidatesMergeLiveAndRememberedFires(t *testing.T) {
	state := campfireState(world.Position{X: 100, Y: 100}, world.Position{X: 5000, Y: 3000})
	landmarks := &fakeCampfireLandmarks{fires: []world.Position{{X: 5002, Y: 3001}, {X: 5400, Y: 3000}}}

	got := campfireCandidates(state, landmarks)
	if len(got) != 2 {
		t.Fatalf("candidates = %v, want the live fire plus one distinct remembered camp", got)
	}
}

func TestCampfireTravelFliesToRememberedCamp(t *testing.T) {
	pipeline := campfireRun(t)
	state := campfireState(world.Position{X: 5000, Y: 3000})
	landmarks := &fakeCampfireLandmarks{fires: []world.Position{{X: 5400, Y: 3000}}}
	combat := &mockCombatActions{}

	result, handled := pipeline.tickCampfireTravel(pipelineTravelDeps{Combat: combat, Campfires: landmarks}, state, time.Now())
	if !handled || result.failed || result.complete {
		t.Fatalf("remembered camp = %+v handled=%t, want pending", result, handled)
	}
	if combat.teleportCalls != 1 || combat.lastTeleportTarget != (world.Position{X: 5400, Y: 3000}) {
		t.Fatalf("teleports = %d target = %+v", combat.teleportCalls, combat.lastTeleportTarget)
	}
	if landmarks.learned == 0 {
		t.Fatal("travel must record visible camp fires")
	}
}

func TestCampfireTravelLeavesPlaybackInChargeWithoutFire(t *testing.T) {
	pipeline := campfireRun(t)
	pipeline.core.routeID = "lower-kurast-route"
	state := campfireState(world.Position{X: 5000, Y: 3000})
	if _, handled := pipeline.tickCampfireTravel(pipelineTravelDeps{Combat: &mockCombatActions{}, Campfires: &fakeCampfireLandmarks{}}, state, time.Now()); handled {
		t.Fatal("a map without remembered fire must keep the recorded route in charge")
	}
}

// Die erste Fahrt für eine Karte lernt das sichtbare Feuer, folgt aber weiter
// der aufgezeichneten Route. Nur so werden beide Camps eingesammelt.
func TestCampfireTravelLearnsVisibleFireWithoutTakingOverPlayback(t *testing.T) {
	pipeline := campfireRun(t)
	pipeline.core.routeID = "lower-kurast-route"
	state := campfireState(world.Position{X: 5000, Y: 3000}, world.Position{X: 5400, Y: 3000})
	landmarks := &fakeCampfireLandmarks{}

	if _, handled := pipeline.tickCampfireTravel(pipelineTravelDeps{Combat: &mockCombatActions{}, Campfires: landmarks}, state, time.Now()); handled {
		t.Fatal("a visible but unremembered fire must not replace the first recorded trip")
	}
	if landmarks.learned == 0 {
		t.Fatal("the first trip must record the visible fire")
	}
}

func TestCampfireTravelFailsWithoutRouteOrLandmark(t *testing.T) {
	pipeline := campfireRun(t)
	state := campfireState(world.Position{X: 5000, Y: 3000})

	result, handled := pipeline.tickCampfireTravel(pipelineTravelDeps{Combat: &mockCombatActions{}, Campfires: &fakeCampfireLandmarks{}}, state, time.Now())
	if !handled || !result.failed || result.reason != "campfire_landmarks_missing" {
		t.Fatalf("missing anchors = %+v handled=%t, want campfire_landmarks_missing", result, handled)
	}
}

func TestCampfireTravelCompletesOnArrival(t *testing.T) {
	pipeline := campfireRun(t)
	fire := world.Position{X: 5005, Y: 3000}
	state := campfireState(world.Position{X: 5000, Y: 3000}, fire)
	landmarks := &fakeCampfireLandmarks{fires: []world.Position{fire}}

	result, handled := pipeline.tickCampfireTravel(pipelineTravelDeps{Combat: &mockCombatActions{}, Campfires: landmarks}, state, time.Now())
	if !handled || !result.complete || result.failed {
		t.Fatalf("arrival = %+v handled=%t, want complete", result, handled)
	}
}

func TestCampfireRelocateMovesToSecondCamp(t *testing.T) {
	pipeline := campfireRun(t)
	state := campfireState(world.Position{X: 5000, Y: 3000},
		world.Position{X: 5000, Y: 3000}, world.Position{X: 5500, Y: 3000})
	combat := &mockCombatActions{}

	result, moved := pipeline.tickCampfireRelocate(pipelineChestDeps{Combat: combat}, state, time.Now())
	if !moved || result.failed {
		t.Fatalf("relocate = %+v moved=%t, want a pending flight", result, moved)
	}
	if combat.lastTeleportTarget != (world.Position{X: 5500, Y: 3000}) {
		t.Fatalf("target = %+v, want the unvisited camp", combat.lastTeleportTarget)
	}
}

func TestCampfireRelocateAbandonsUnreachableCamp(t *testing.T) {
	pipeline := campfireRun(t)
	second := world.Position{X: 5500, Y: 3000}
	state := campfireState(world.Position{X: 5000, Y: 3000}, world.Position{X: 5000, Y: 3000}, second)
	combat := &mockCombatActions{}

	for tick := 0; tick < campfireStallLimit+2; tick++ {
		if _, moved := pipeline.tickCampfireRelocate(pipelineChestDeps{Combat: combat}, state, time.Now()); !moved {
			break
		}
	}
	if !pipeline.chest.fireVisited[campfireKey(second)] {
		t.Fatalf("unreachable camp must be abandoned, visited=%v", pipeline.chest.fireVisited)
	}
	if _, moved := pipeline.tickCampfireRelocate(pipelineChestDeps{Combat: combat}, state, time.Now()); moved {
		t.Fatal("without an unvisited camp the sweep must be allowed to finish")
	}
}
