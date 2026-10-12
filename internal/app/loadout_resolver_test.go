package app

import (
	"reflect"
	"testing"
)

// TestEffectiveInventoryGridReconcilesToConfiguredRows verifies a stored lock
// grid is grown or shrunk to the configured inventory height so a stale vanilla
// 4-row lock never misreads a big-inventory mod's extra rows as out-of-bounds.
func TestEffectiveInventoryGridReconcilesToConfiguredRows(t *testing.T) {
	fourRow := [][]int{
		{0, 0, 1, 1, 1, 1, 1, 1, 1, 1},
		{0, 0, 1, 1, 1, 1, 1, 1, 1, 1},
		{0, 0, 1, 1, 1, 1, 1, 1, 1, 1},
		{0, 0, 1, 1, 1, 1, 1, 1, 1, 1},
	}
	snapshot := CharacterLoadoutSnapshot{InventoryConfigured: true, InventoryGrid: fourRow}

	got := EffectiveInventoryGrid(snapshot, 8)
	if len(got) != 8 {
		t.Fatalf("reconciled rows = %d, want 8", len(got))
	}
	for row := 0; row < 4; row++ {
		if !reflect.DeepEqual(got[row], fourRow[row]) {
			t.Fatalf("row %d = %v, want stored %v", row, got[row], fourRow[row])
		}
	}
	locked := []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1}
	for row := 4; row < 8; row++ {
		if !reflect.DeepEqual(got[row], locked) {
			t.Fatalf("padded row %d = %v, want fail-closed locked %v", row, got[row], locked)
		}
	}

	// A stored grid taller than the configured height is truncated to it.
	eightRow := make([][]int, 8)
	for row := range eightRow {
		eightRow[row] = []int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	}
	truncated := EffectiveInventoryGrid(CharacterLoadoutSnapshot{InventoryConfigured: true, InventoryGrid: eightRow}, 4)
	if len(truncated) != 4 {
		t.Fatalf("truncated rows = %d, want 4", len(truncated))
	}

	// Unconfigured loadouts fall back to a fully-locked grid of the configured height.
	unconfigured := EffectiveInventoryGrid(CharacterLoadoutSnapshot{}, 8)
	if len(unconfigured) != 8 {
		t.Fatalf("unconfigured rows = %d, want 8", len(unconfigured))
	}
	for row, values := range unconfigured {
		if !reflect.DeepEqual(values, locked) {
			t.Fatalf("unconfigured row %d = %v, want locked %v", row, values, locked)
		}
	}

	// A zero configured height clamps to the vanilla default of 4.
	if got := EffectiveInventoryGrid(CharacterLoadoutSnapshot{}, 0); len(got) != 4 {
		t.Fatalf("zero rows = %d, want clamped 4", len(got))
	}
}
