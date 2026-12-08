package tasks

import (
	"context"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// mockTownIntakeActions liefert eine feste Folge von Tick-Ergebnissen.
type mockTownIntakeActions struct {
	pending    bool
	results    []TownIntakeResult
	pendingHit int
	tickCalls  int
	resetCalls int
}

func (m *mockTownIntakeActions) Pending(world.State) bool {
	m.pendingHit++
	return m.pending
}

func (m *mockTownIntakeActions) Tick(world.State) TownIntakeResult {
	m.tickCalls++
	if len(m.results) == 0 || m.tickCalls > len(m.results) {
		return TownIntakeResult{Done: true}
	}
	return m.results[m.tickCalls-1]
}

func (m *mockTownIntakeActions) Reset() { m.resetCalls++ }

// TestForeignTownIntakeRunsBetweenWaypointAndStash deckt die Startidentifikation
// in Akt 3 ab: Nach dem Stadt-Wegpunkt und vor der fernen Truhe läuft genau eine
// Passage; erst danach geht der Lauf in die Einlagerung.
func TestForeignTownIntakeRunsBetweenWaypointAndStash(t *testing.T) {
	loot := &backlogLootActions{mockLootActions: &mockLootActions{}, backlog: true}
	egress := &mockTownEgressPlayback{done: true}
	intake := &mockTownIntakeActions{pending: true, results: []TownIntakeResult{{}, {Done: true}}}
	r := NewRunner(config.NewLogger("error"), RunSelection{Run: string(RunIDLowerKurast)}, RunConfig{StepTimeout: time.Second}, Deps{
		Loot: loot, Stash: &mockPersonalStashActions{}, TownEgress: egress, TownIntake: intake,
	})
	now := time.Now()

	res := r.Tick(context.Background(), foreignTownState(), now)
	if res.Step != pipelineStepAcquireTownWaypoint || res.Outcome != RunOutcomeRunning {
		t.Fatalf("first tick = %+v, want acquire_town_waypoint", res)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(time.Millisecond))
	if res.Step != pipelineStepTownIntake || res.Outcome != RunOutcomeRunning {
		t.Fatalf("egress tick = %+v, want town_intake", res)
	}
	if intake.pendingHit != 1 || intake.tickCalls != 0 {
		t.Fatalf("pending_hits=%d tick_calls=%d, want one probe before the step", intake.pendingHit, intake.tickCalls)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(2*time.Millisecond))
	if res.Step != pipelineStepTownIntake || intake.tickCalls != 1 {
		t.Fatalf("intake tick = %+v calls=%d, want a pending passage", res, intake.tickCalls)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(3*time.Millisecond))
	if res.Step != pipelineStepOpenStash || intake.tickCalls != 2 {
		t.Fatalf("intake completion = %+v calls=%d, want open_personal_stash", res, intake.tickCalls)
	}
}

// TestForeignTownIntakeSkippedWithoutPendingProbe hält fest, dass ein nicht
// fälliger Bestand keinen Umweg erzeugt.
func TestForeignTownIntakeSkippedWithoutPendingProbe(t *testing.T) {
	loot := &backlogLootActions{mockLootActions: &mockLootActions{}, backlog: true}
	egress := &mockTownEgressPlayback{done: true}
	intake := &mockTownIntakeActions{pending: false}
	r := NewRunner(config.NewLogger("error"), RunSelection{Run: string(RunIDLowerKurast)}, RunConfig{StepTimeout: time.Second}, Deps{
		Loot: loot, Stash: &mockPersonalStashActions{}, TownEgress: egress, TownIntake: intake,
	})
	now := time.Now()

	res := r.Tick(context.Background(), foreignTownState(), now)
	if res.Step != pipelineStepAcquireTownWaypoint {
		t.Fatalf("first tick = %+v, want acquire_town_waypoint", res)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(time.Millisecond))
	if res.Step != pipelineStepOpenStash || intake.tickCalls != 0 {
		t.Fatalf("egress tick = %+v calls=%d, want open_personal_stash", res, intake.tickCalls)
	}
}
