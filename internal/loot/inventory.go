package loot

import (
	"fmt"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// maxInventoryRows is the backing-array row bound. Vanilla inventory uses 4
	// rows; big-inventory mods use up to 8. The effective row count is per lock.
	maxInventoryRows = 8
	inventoryCols    = 10

	// inventoryRowsDefault keeps a zero-value lock fail-closed at the vanilla height.
	inventoryRowsDefault = 4

	// CapacityReasonUnknownSize marks a personal inventory item without a known footprint.
	CapacityReasonUnknownSize = "unknown_size"
	// CapacityReasonOutOfBounds marks a personal inventory item outside the configured grid.
	CapacityReasonOutOfBounds = "out_of_bounds"
	// CapacityReasonOverlap marks two personal inventory items occupying the same slot.
	CapacityReasonOverlap = "overlap"
)

// InventoryCapacity describes the conservative pickup capacity of personal inventory.
type InventoryCapacity struct {
	FreeSlots   int
	LockedSlots int
	Unsafe      bool
	Reason      string
}

// InventoryLock marks protected personal inventory slots. The effective grid is
// rows×inventoryCols; the backing array is sized to maxInventoryRows so a mod
// with a taller inventory needs no separate type.
type InventoryLock struct {
	rows   int
	locked [maxInventoryRows][inventoryCols]bool
}

// NewInventoryLock builds an inventory lock from a validated rows×10 config grid.
// The row count is taken from the grid itself, so a vanilla 4×10 and a mod 8×10
// lock both flow through the same capacity logic.
func NewInventoryLock(cells [][]int) (InventoryLock, error) {
	if len(cells) < 1 || len(cells) > maxInventoryRows {
		return InventoryLock{}, fmt.Errorf("inventory lock must have 1 to %d rows", maxInventoryRows)
	}
	lock := InventoryLock{rows: len(cells)}
	for row, values := range cells {
		if len(values) != inventoryCols {
			return InventoryLock{}, fmt.Errorf("inventory lock row %d must have %d columns", row, inventoryCols)
		}
		for col, value := range values {
			switch value {
			case 0:
			case 1:
				lock.locked[row][col] = true
			default:
				return InventoryLock{}, fmt.Errorf("inventory lock row %d column %d must be 0 or 1", row, col)
			}
		}
	}
	return lock, nil
}

// Rows returns the effective inventory row count carried by the lock.
func (l InventoryLock) Rows() int {
	if l.rows <= 0 {
		return inventoryRowsDefault
	}
	return l.rows
}

// Locked reports whether a zero-based row/column is protected. Cells outside the
// effective grid are treated as locked so pickups never target phantom rows.
func (l InventoryLock) Locked(row, col int) bool {
	if row < 0 || row >= l.Rows() || col < 0 || col >= inventoryCols {
		return true
	}
	return l.locked[row][col]
}

// LockedCells returns the protected grid (rows×10 within the max backing array)
// used by Cow recipe space checks; callers pair it with Rows().
func (l InventoryLock) LockedCells() [maxInventoryRows][inventoryCols]bool {
	return l.locked
}

// LockedSlots returns the number of protected slots in the effective grid.
func (l InventoryLock) LockedSlots() int {
	count := 0
	for row := 0; row < l.Rows(); row++ {
		for col := 0; col < inventoryCols; col++ {
			if l.locked[row][col] {
				count++
			}
		}
	}
	return count
}

// Grid returns a defensive rows×10 int copy of the lock for adapters that still need cell values.
func (l InventoryLock) Grid() [][]int {
	grid := make([][]int, l.Rows())
	for row := range grid {
		grid[row] = make([]int, inventoryCols)
		for col := 0; col < inventoryCols; col++ {
			if l.locked[row][col] {
				grid[row][col] = 1
			}
		}
	}
	return grid
}

// InventoryGrid projects personal inventory items onto the lock grid.
type InventoryGrid struct {
	lock     InventoryLock
	occupied [maxInventoryRows][inventoryCols]bool
	capacity InventoryCapacity
}

// NewInventoryGrid computes conservative pickup capacity for personal inventory items.
func NewInventoryGrid(lock InventoryLock, items []world.Item) InventoryGrid {
	rows := lock.Rows()
	grid := InventoryGrid{
		lock: lock,
		capacity: InventoryCapacity{
			LockedSlots: lock.LockedSlots(),
		},
	}

	for _, item := range items {
		if item.Width <= 0 || item.Height <= 0 {
			grid.markUnsafe(CapacityReasonUnknownSize)
			return grid
		}
		if item.GridX < 0 || item.GridY < 0 ||
			item.GridX+item.Width > inventoryCols ||
			item.GridY+item.Height > rows {
			grid.markUnsafe(CapacityReasonOutOfBounds)
			return grid
		}
		for row := item.GridY; row < item.GridY+item.Height; row++ {
			for col := item.GridX; col < item.GridX+item.Width; col++ {
				if grid.occupied[row][col] {
					grid.markUnsafe(CapacityReasonOverlap)
					return grid
				}
				grid.occupied[row][col] = true
			}
		}
	}

	free := 0
	for row := 0; row < rows; row++ {
		for col := 0; col < inventoryCols; col++ {
			if !lock.Locked(row, col) && !grid.occupied[row][col] {
				free++
			}
		}
	}
	grid.capacity.FreeSlots = free
	return grid
}

// Capacity returns the computed conservative pickup capacity.
func (g InventoryGrid) Capacity() InventoryCapacity {
	return g.capacity
}

// CanFit reports whether a width x height item can fit in unlocked, unoccupied personal inventory.
func (g InventoryGrid) CanFit(width, height int) bool {
	rows := g.lock.Rows()
	if g.capacity.Unsafe || width <= 0 || height <= 0 || width > inventoryCols || height > rows {
		return false
	}
	for row := 0; row <= rows-height; row++ {
		for col := 0; col <= inventoryCols-width; col++ {
			if g.canFitAt(col, row, width, height) {
				return true
			}
		}
	}
	return false
}

func (g InventoryGrid) canFitAt(startCol, startRow, width, height int) bool {
	for row := startRow; row < startRow+height; row++ {
		for col := startCol; col < startCol+width; col++ {
			if g.lock.Locked(row, col) || g.occupied[row][col] {
				return false
			}
		}
	}
	return true
}

func (g *InventoryGrid) markUnsafe(reason string) {
	g.capacity.Unsafe = true
	g.capacity.Reason = reason
	g.capacity.FreeSlots = 0
}
