package tasks

import (
	"testing"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/telemetry"
)

// TestRunStageForStepCoversEveryKnownStep hält die Step-zu-Stage-Tabelle
// vollständig. Ein Step ohne Eintrag lässt emitStep fail-closed abbrechen und
// beendet den Lauf als telemetry_failed, noch bevor die Route beginnt.
func TestRunStageForStepCoversEveryKnownStep(t *testing.T) {
	steps := []struct {
		step  string
		stage telemetry.HistoryStage
	}{
		// Pipeline: Anreise in das Startgebiet.
		{pipelineStepPrecheck, telemetry.HistoryStageTravel},
		{pipelineStepApplyTownProfile, telemetry.HistoryStageTravel},
		{pipelineStepAcquireTownWaypoint, telemetry.HistoryStageTravel},
		{pipelineStepTownIntake, telemetry.HistoryStageTravel},
		{pipelineStepOpenWaypoint, telemetry.HistoryStageTravel},
		{pipelineStepSelectRunWaypoint, telemetry.HistoryStageTravel},
		{pipelineStepWaitEntryArea, telemetry.HistoryStageTravel},
		{pipelineStepPlayRoute, telemetry.HistoryStageTravel},
		// Pipeline: Kampf.
		{pipelineStepAcquireBoss, telemetry.HistoryStageCombat},
		{pipelineStepEngageBoss, telemetry.HistoryStageCombat},
		{pipelineStepClearNearbyHostiles, telemetry.HistoryStageCombat},
		{pipelineStepChestSweep, telemetry.HistoryStageCombat},
		// Pipeline: Beute.
		{pipelineStepRepositionForLoot, telemetry.HistoryStageLoot},
		{pipelineStepWaitForDrops, telemetry.HistoryStageLoot},
		{pipelineStepScanLoot, telemetry.HistoryStageLoot},
		{pipelineStepPickLoot, telemetry.HistoryStageLoot},
		// Pipeline: Rückkehr und Lager.
		{pipelineStepWaitRecoveryArea, telemetry.HistoryStageReturnTown},
		{pipelineStepCastTownPortal, telemetry.HistoryStageReturnTown},
		{pipelineStepEnterTownPortal, telemetry.HistoryStageReturnTown},
		{pipelineStepWaitOriginTown, telemetry.HistoryStageReturnTown},
		{pipelineStepPlayTownEgress, telemetry.HistoryStageReturnTown},
		{pipelineStepOpenOriginWaypoint, telemetry.HistoryStageReturnTown},
		{pipelineStepSelectHubWaypoint, telemetry.HistoryStageReturnTown},
		{pipelineStepWaitHubArea, telemetry.HistoryStageReturnTown},
		{pipelineStepOpenStash, telemetry.HistoryStageReturnTown},
		{pipelineStepStashItems, telemetry.HistoryStageReturnTown},
		{pipelineStepCompactStorage, telemetry.HistoryStageReturnTown},
		{pipelineStepCloseStash, telemetry.HistoryStageReturnTown},
		{pipelineStepPrepareTown, telemetry.HistoryStageReturnTown},
		{pipelineStepComplete, telemetry.HistoryStageReturnTown},
		// Cow-Level: Vorbereitung.
		{cowStepPreflight, telemetry.HistoryStageTravel},
		{cowStepDiscardLeg, telemetry.HistoryStageTravel},
		{cowStepTownReady, telemetry.HistoryStageTravel},
		{cowStepAcquireWaypoint, telemetry.HistoryStageTravel},
		{cowStepOpenWaypoint, telemetry.HistoryStageTravel},
		{cowStepSelectStony, telemetry.HistoryStageTravel},
		{cowStepWaitStony, telemetry.HistoryStageTravel},
		{cowStepPlayLegRoute, telemetry.HistoryStageTravel},
		{cowStepOpenWirt, telemetry.HistoryStageTravel},
		{cowStepPortalRecipe, telemetry.HistoryStageTravel},
		{cowStepRecipeComplete, telemetry.HistoryStageTravel},
		// Cow-Level: Kampf und Beute.
		{cowStepSweep, telemetry.HistoryStageCombat},
		{cowStepSweepComplete, telemetry.HistoryStageCombat},
		{cowStepPickupLeg, telemetry.HistoryStageLoot},
		// Cow-Level: Rückkehr.
		{cowStepCastReturnTP, telemetry.HistoryStageReturnTown},
		{cowStepEnterReturnTP, telemetry.HistoryStageReturnTown},
		{cowStepWaitRogue, telemetry.HistoryStageReturnTown},
		{cowStepBuyTome, telemetry.HistoryStageReturnTown},
		{cowStepSafeFailure, telemetry.HistoryStageReturnTown},
		{cowStepSetupComplete, telemetry.HistoryStageReturnTown},
	}

	for _, want := range steps {
		stage, ok := RunStageForStep(want.step)
		if !ok {
			t.Errorf("RunStageForStep(%q) fehlt in der Tabelle", want.step)
			continue
		}
		if stage != want.stage {
			t.Errorf("RunStageForStep(%q) = %q, want %q", want.step, stage, want.stage)
		}
	}
}

// TestRunStageForStepRejectsUnknownStep hält die Fail-closed-Semantik fest:
// unbekannte Steps dürfen keine Stage erfinden.
func TestRunStageForStepRejectsUnknownStep(t *testing.T) {
	if stage, ok := RunStageForStep("not_a_step"); ok || stage != "" {
		t.Fatalf("RunStageForStep(unbekannt) = (%q, %v), want (\"\", false)", stage, ok)
	}
}
