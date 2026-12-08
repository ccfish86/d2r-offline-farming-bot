package tasks

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// foreignTownState liefert einen Start in der Heimatstadt eines Akt-3-Laufs.
func foreignTownState() world.State {
	return world.State{
		Valid: true,
		Phase: world.GamePhaseInGame,
		Area:  world.LookupArea(world.KurastDocks),
	}
}

// TestForeignTownBacklogStashesAfterTownWaypoint deckt den Start in Akt 2–5 ab:
// Die Truhe steht in einem Stadtteil, den der Client erst streamt, wenn der
// Charakter die obere Stadt erreicht. Der Lauf läuft deshalb zuerst zum
// Wegpunkt und stasht erst dort, statt vor dem Wegpunkt auf ein noch
// unbekanntes Stash-Objekt zu warten.
func TestForeignTownBacklogStashesAfterTownWaypoint(t *testing.T) {
	loot := &backlogLootActions{mockLootActions: &mockLootActions{}, backlog: true}
	egress := &mockTownEgressPlayback{done: true}
	r := NewRunner(config.NewLogger("error"), RunSelection{Run: string(RunIDLowerKurast)}, RunConfig{StepTimeout: time.Second}, Deps{
		Loot: loot, Stash: &mockPersonalStashActions{}, TownEgress: egress,
	})
	now := time.Now()

	res := r.Tick(context.Background(), foreignTownState(), now)
	if res.Step != pipelineStepAcquireTownWaypoint || res.Outcome != RunOutcomeRunning {
		t.Fatalf("first tick = %+v, want acquire_town_waypoint", res)
	}

	res = r.Tick(context.Background(), foreignTownState(), now.Add(time.Millisecond))
	if res.Step != pipelineStepOpenStash || res.Outcome != RunOutcomeRunning {
		t.Fatalf("egress tick = %+v, want open_personal_stash", res)
	}
	if len(egress.anchors) != 1 || egress.anchors[0] != town.AnchorSpawn {
		t.Fatalf("egress anchors = %+v, want the spawn anchor", egress.anchors)
	}

	res = r.Tick(context.Background(), foreignTownState(), now.Add(2*time.Millisecond))
	if res.Step != pipelineStepStashItems {
		t.Fatalf("open tick = %+v, want stash_items", res)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(3*time.Millisecond))
	if res.Step != pipelineStepCloseStash {
		t.Fatalf("stash tick = %+v, want close_personal_stash", res)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(4*time.Millisecond))
	if res.Step != pipelineStepOpenWaypoint {
		t.Fatalf("close tick = %+v, want open_waypoint without a second walk", res)
	}
}

// TestForeignTownSpawnMismatchOpensWaypointDirectly deckt ein übernommenes
// Spiel ab: Der Charakter stand bereits in der Stadt, also bestätigt der
// Spawn-Egress seinen Standort nicht. Der Lauf geht dann ohne Umweg über den
// Spawn direkt zum Wegpunkt der Stadt.
func TestForeignTownSpawnMismatchOpensWaypointDirectly(t *testing.T) {
	egress := &mockTownEgressPlayback{err: fmt.Errorf("spawn: %w", pathing.ErrRouteStartMismatch)}
	waypoint := &mockWaypointActions{results: []pathing.WaypointActionResult{{Status: pathing.WaypointActionPending}}}
	r := NewRunner(config.NewLogger("error"), RunSelection{Run: string(RunIDLowerKurast)}, RunConfig{StepTimeout: time.Second}, Deps{
		TownEgress: egress, Waypoint: waypoint,
	})
	now := time.Now()

	res := r.Tick(context.Background(), foreignTownState(), now)
	if res.Step != pipelineStepAcquireTownWaypoint || res.Outcome != RunOutcomeRunning {
		t.Fatalf("first tick = %+v, want acquire_town_waypoint", res)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(time.Millisecond))
	if res.Step != pipelineStepOpenWaypoint || res.Outcome != RunOutcomeRunning {
		t.Fatalf("mismatch tick = %+v, want open_waypoint", res)
	}
	if egress.ticks != 0 {
		t.Fatalf("egress ticks = %d, want none without a spawn route", egress.ticks)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(2*time.Millisecond))
	if res.Step != pipelineStepOpenWaypoint || waypoint.tickCalls != 1 {
		t.Fatalf("open tick = %+v waypoint_ticks=%d, want the direct open", res, waypoint.tickCalls)
	}
}

// TestAct1BacklogStashesBeforeTownWaypoint hält die bestehende Reihenfolge in
// Akt 1 fest: Der Charakter steht dort direkt an der Truhe, der Stash läuft
// deshalb weiterhin vor dem Wegpunkt-Weg.
func TestAct1BacklogStashesBeforeTownWaypoint(t *testing.T) {
	loot := &backlogLootActions{mockLootActions: &mockLootActions{}, backlog: true}
	r := NewRunner(config.NewLogger("error"), RunSelection{Run: "countess"}, RunConfig{StepTimeout: time.Second, RouteID: "test-countess-route"}, Deps{
		Loot: loot, Stash: &mockPersonalStashActions{}, TownWalk: &mockTownWalker{},
	})
	now := time.Now()

	res := r.Tick(context.Background(), townState(), now)
	if res.Step != pipelineStepOpenStash || res.Outcome != RunOutcomeRunning {
		t.Fatalf("first tick = %+v, want open_personal_stash", res)
	}
}
