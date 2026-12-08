package tasks

import "testing"

// TestPipelineSkipTownReturnEndsForeignLootInPlace deckt den letzten Queue-Lauf
// mit fremder Heimatstadt ab: Er endet im Gebiet, während ein Folgelauf und ein
// Akt-1-Lauf den Stadt-Handoff behalten.
func TestPipelineSkipTownReturnEndsForeignLootInPlace(t *testing.T) {
	definition := mustDefinition(t, RunIDMephisto)
	inPlace := func() *runPipeline {
		return &runPipeline{definition: definition, phase: RunPhaseLootAndReturn, core: pipelineCoreState{skipTownReturn: true}}
	}
	if got := inPlace().nextStep(pipelineStepScanLoot); got != pipelineStepComplete {
		t.Fatalf("scan_loot ohne Ziel = %q, want %q", got, pipelineStepComplete)
	}
	withTarget := inPlace()
	withTarget.loot.lootScanHasTarget = true
	if got := withTarget.nextStep(pipelineStepScanLoot); got != pipelineStepPickLoot {
		t.Fatalf("scan_loot mit Ziel = %q, want %q", got, pipelineStepPickLoot)
	}
	if got := withTarget.nextStep(pipelineStepPickLoot); got != pipelineStepComplete {
		t.Fatalf("pick_loot = %q, want %q", got, pipelineStepComplete)
	}

	townHandoff := &runPipeline{definition: definition, phase: RunPhaseLootAndReturn}
	if got := townHandoff.nextStep(pipelineStepScanLoot); got != pipelineStepCastTownPortal {
		t.Fatalf("scan_loot ohne skipTownReturn = %q, want %q", got, pipelineStepCastTownPortal)
	}
}

// TestPipelineSkipTownReturnKeepsAct1TownHandoff stellt sicher, dass ein
// Akt-1-Lauf auch als letzter Queue-Eintrag in die Stadt zurückkehrt, weil der
// Handoff dort Tränke und Schriftrollen für das folgende Spiel nachkauft.
func TestPipelineSkipTownReturnKeepsAct1TownHandoff(t *testing.T) {
	pipeline := &runPipeline{definition: mustDefinition(t, RunIDCountess), phase: RunPhaseLootAndReturn, core: pipelineCoreState{skipTownReturn: true}}
	if got := pipeline.nextStep(pipelineStepScanLoot); got != pipelineStepCastTownPortal {
		t.Fatalf("scan_loot Akt-1 = %q, want %q", got, pipelineStepCastTownPortal)
	}
	if got := pipeline.nextStep(pipelineStepPickLoot); got != pipelineStepCastTownPortal {
		t.Fatalf("pick_loot Akt-1 = %q, want %q", got, pipelineStepCastTownPortal)
	}
}
