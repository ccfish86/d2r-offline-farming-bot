package loot

import (
	"image"
	"log/slog"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// testInventoryGeometrySet liefert die 720p-Kalibrierung der Test-Fixtures.
func testInventoryGeometrySet() InventoryGeometrySet {
	return InventoryGeometrySet{image.Pt(1280, 720): {Left: 847, Top: 369, CellW: 33, CellH: 33}}
}

func newInventoryDropForTest(t *testing.T, in *leftoverInputMock) *InventoryDrop {
	t.Helper()
	drop, err := NewInventoryDrop(slog.Default(), in, InventoryDropConfig{
		Geometry: testInventoryGeometrySet(),
	})
	if err != nil {
		t.Fatalf("NewInventoryDrop() error = %v", err)
	}
	return drop
}

func inventoryDropState(generation uint64, at time.Time, item world.Item) world.State {
	return world.State{
		At: at, Generation: generation, Valid: true, Phase: world.GamePhaseInGame,
		Area:  world.LookupArea(world.KurastDocks),
		Items: []world.Item{item},
	}
}

func TestInventoryDropCtrlClicksBoundItemAndClosesInventory(t *testing.T) {
	in := &leftoverInputMock{window: input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}}
	drop := newInventoryDropForTest(t, in)
	if err := drop.Drop(nil); err == nil {
		t.Fatal("Drop() accepted an empty batch")
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	state := inventoryDropState(1, now, world.Item{
		UnitID: 9, Code: "amu", Location: world.ItemLocationInventory, PlayerOwned: true,
		Page: 0, GridX: 2, GridY: 1, Width: 1, Height: 1, Identified: true,
	})
	if err := drop.Drop([]uint32{9}); err != nil {
		t.Fatalf("Drop() error = %v", err)
	}
	if result := drop.Tick(state, now); result.Done {
		t.Fatalf("open tick completed: %+v", result)
	}
	if len(in.keys) != 1 || in.keys[0] != "i" {
		t.Fatalf("inventory open keys = %v", in.keys)
	}

	state.Generation, state.UI.InventoryOpen = 2, true
	state.At = now.Add(100 * time.Millisecond)
	if result := drop.Tick(state, state.At); result.Done {
		t.Fatalf("inventory-open tick completed: %+v", result)
	}

	state.Generation = 3
	state.At = now.Add(200 * time.Millisecond)
	if result := drop.Tick(state, state.At); result.Done || len(in.moves) != 1 {
		t.Fatalf("aim tick = %+v moves = %v", result, in.moves)
	}
	if in.moves[0] != [2]int{847 + 2*33 + 16, 369 + 33 + 16} {
		t.Fatalf("aim cell = %v", in.moves[0])
	}

	state.Generation = 4
	state.At = now.Add(300 * time.Millisecond)
	if result := drop.Tick(state, state.At); result.Done || len(in.modified) != 1 || in.modified[0] != "ctrl:left" {
		t.Fatalf("drop tick = %+v modified = %v", result, in.modified)
	}

	state.Generation = 5
	state.Items[0].Location = world.ItemLocationGround
	state.At = now.Add(400 * time.Millisecond)
	if result := drop.Tick(state, state.At); result.Done {
		t.Fatalf("verified tick completed before close: %+v", result)
	}

	state.Generation = 6
	state.At = now.Add(500 * time.Millisecond)
	if result := drop.Tick(state, state.At); result.Done || len(in.keys) != 2 {
		t.Fatalf("close tick = %+v keys = %v", result, in.keys)
	}

	state.UI.InventoryOpen = false
	state.At = now.Add(600 * time.Millisecond)
	if result := drop.Tick(state, state.At); !result.Done || result.Dropped != 1 || result.Reason != "" {
		t.Fatalf("final tick = %+v", result)
	}
	if drop.Active() {
		t.Fatal("drop is still active after the batch finished")
	}
}

func TestInventoryDropFailsClosedWhenDropIsNotConfirmed(t *testing.T) {
	in := &leftoverInputMock{window: input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}}
	drop := newInventoryDropForTest(t, in)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	state := inventoryDropState(1, now, world.Item{
		UnitID: 9, Code: "amu", Location: world.ItemLocationInventory, PlayerOwned: true,
		Page: 0, GridX: 0, GridY: 0, Width: 1, Height: 1, Identified: true,
	})
	if err := drop.Drop([]uint32{9}); err != nil {
		t.Fatalf("Drop() error = %v", err)
	}
	state.UI.InventoryOpen = true
	state.Generation = 2
	state.At = now.Add(100 * time.Millisecond)
	_ = drop.Tick(state, state.At)
	state.Generation = 3
	state.At = now.Add(200 * time.Millisecond)
	_ = drop.Tick(state, state.At)
	state.Generation = 4
	state.At = now.Add(300 * time.Millisecond)
	_ = drop.Tick(state, state.At)
	if len(in.modified) != 1 {
		t.Fatalf("expected exactly one ctrl+click, got %v", in.modified)
	}
	// Ohne Generation-Delta bleibt die Ablegung unbelegt; der Executor darf die
	// Aktion nicht wiederholen und muss fail-closed enden.
	state.At = now.Add(5 * time.Second)
	if result := drop.Tick(state, state.At); !result.Done || result.Reason != "drop_verify_timeout" {
		t.Fatalf("verify timeout = %+v", result)
	}
	if len(in.modified) != 1 {
		t.Fatalf("ctrl+click was retried: %v", in.modified)
	}
}

func TestInventoryDropRejectsUnsupportedResolution(t *testing.T) {
	in := &leftoverInputMock{window: input.WindowInfo{ClientWidth: 800, ClientHeight: 600}}
	drop := newInventoryDropForTest(t, in)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	if err := drop.Drop([]uint32{9}); err != nil {
		t.Fatalf("Drop() error = %v", err)
	}
	state := inventoryDropState(1, now, world.Item{UnitID: 9, Location: world.ItemLocationInventory, PlayerOwned: true, Page: 0})
	if result := drop.Tick(state, now); !result.Done || result.Reason != ReasonUnsupportedResolution {
		t.Fatalf("unsupported resolution = %+v", result)
	}
	if len(in.keys) != 0 || len(in.modified) != 0 {
		t.Fatalf("unsupported resolution sent input keys = %v modified = %v", in.keys, in.modified)
	}
}
