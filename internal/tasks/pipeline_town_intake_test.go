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

// intakeBacklogLootActions meldet erst nach der Intake-Passage ein Stash-Ziel:
// Der Precheck sieht den noch unidentifizierten Bestand, die Passage schaltet
// die Keep-Kandidaten um.
type intakeBacklogLootActions struct {
	*mockLootActions
	calls   int
	backlog bool
}

func (m *intakeBacklogLootActions) StashBacklog(world.State) bool {
	m.calls++
	return m.calls > 1 && m.backlog
}

// TestForeignTownIntakeReevaluatesStashBacklog deckt ab, dass der Stash-Entscheid
// nach der Passage gegen den aktuellen Bestand neu bewertet wird. Erst dadurch
// landen frisch identifizierte Keep-Treffer im selben Start in der Truhe.
func TestForeignTownIntakeReevaluatesStashBacklog(t *testing.T) {
	loot := &intakeBacklogLootActions{mockLootActions: &mockLootActions{}, backlog: true}
	egress := &mockTownEgressPlayback{done: true}
	intake := &mockTownIntakeActions{pending: true, results: []TownIntakeResult{{Done: true}}}
	r := NewRunner(config.NewLogger("error"), RunSelection{Run: string(RunIDLowerKurast)}, RunConfig{StepTimeout: time.Second}, Deps{
		Loot: loot, Stash: &mockPersonalStashActions{}, TownEgress: egress, TownIntake: intake,
	})
	now := time.Now()

	res := r.Tick(context.Background(), foreignTownState(), now)
	if res.Step != pipelineStepAcquireTownWaypoint {
		t.Fatalf("first tick = %+v, want acquire_town_waypoint", res)
	}
	if loot.calls != 1 {
		t.Fatalf("backlog probes = %d, want exactly one precheck probe", loot.calls)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(time.Millisecond))
	if res.Step != pipelineStepTownIntake {
		t.Fatalf("egress tick = %+v, want town_intake", res)
	}
	res = r.Tick(context.Background(), foreignTownState(), now.Add(2*time.Millisecond))
	if res.Step != pipelineStepOpenStash || loot.calls != 2 {
		t.Fatalf("intake completion = %+v probes=%d, want open_personal_stash after a second probe", res, loot.calls)
	}
}

// TestForeignTownIntakeResetsOnStepEntry hält den Reset-Vertrag fest: Die
// Passage endet in einem terminalen Stadium. Ohne Reset bei jedem Eintritt in
// `town_intake` würde nur der erste Lauf einer Core-Sitzung sie versuchen.
func TestForeignTownIntakeResetsOnStepEntry(t *testing.T) {
	loot := &backlogLootActions{mockLootActions: &mockLootActions{}, backlog: true}
	egress := &mockTownEgressPlayback{done: true}
	intake := &mockTownIntakeActions{pending: true, results: []TownIntakeResult{{}, {Done: true}}}
	r := NewRunner(config.NewLogger("error"), RunSelection{Run: string(RunIDLowerKurast)}, RunConfig{StepTimeout: time.Second}, Deps{
		Loot: loot, Stash: &mockPersonalStashActions{}, TownEgress: egress, TownIntake: intake,
	})
	now := time.Now()

	r.Tick(context.Background(), foreignTownState(), now)
	if intake.resetCalls != 0 {
		t.Fatalf("reset calls before town_intake = %d, want 0", intake.resetCalls)
	}
	res := r.Tick(context.Background(), foreignTownState(), now.Add(time.Millisecond))
	if res.Step != pipelineStepTownIntake || intake.resetCalls != 1 {
		t.Fatalf("entry tick = %+v resets=%d, want exactly one reset on entry", res, intake.resetCalls)
	}
	r.Tick(context.Background(), foreignTownState(), now.Add(2*time.Millisecond))
	if intake.resetCalls != 1 {
		t.Fatalf("reset calls after further ticks = %d, want no per-tick reset", intake.resetCalls)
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
