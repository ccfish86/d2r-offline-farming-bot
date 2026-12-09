package loot

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const inventoryDropStageTimeout = 4 * time.Second

type inventoryDropStage string

const (
	inventoryDropOpen  inventoryDropStage = "open_inventory"
	inventoryDropAim   inventoryDropStage = "aim_inventory_item"
	inventoryDropDrop  inventoryDropStage = "ctrl_drop_inventory_item"
	inventoryDropWait  inventoryDropStage = "wait_dropped"
	inventoryDropClose inventoryDropStage = "close_inventory"
	inventoryDropDone  inventoryDropStage = "done"
)

// InventoryDropInput is the same personal-inventory surface as the Akara sell
// path and the Cow leftover-leg drop.
type InventoryDropInput interface {
	Window() (input.WindowInfo, bool)
	MoveTo(clientX, clientY int) error
	ClickWithModifier(modifier string, button input.MouseButton) error
	PressKey(key string) error
}

// InventoryDropConfig reuses the resolution-bound personal-inventory geometry.
type InventoryDropConfig struct {
	// Geometry bindet die Inventargeometrie an exakte Client-Größen. Eine live
	// gemessene Größe ohne Eintrag wird vor jedem Input fail-closed abgelehnt.
	Geometry InventoryGeometrySet
}

// Validate rejects inventory geometry that could click outside the known grid.
func (c InventoryDropConfig) Validate() error {
	if err := c.Geometry.Validate(); err != nil {
		return fmt.Errorf("inventory drop %w", err)
	}
	return nil
}

// InventoryDropResult reports bounded drop progress or the terminal reason.
type InventoryDropResult struct {
	Done    bool
	Dropped int
	Reason  string
}

// InventoryDrop wirft genau die übergebenen Inventar-UnitIDs per Ctrl+Linksklick
// auf den Boden. Jeder Abgang wird über die Inventar-Generation verifiziert;
// eine gesendete Aktion wird nie wiederholt. Bei jedem Zweifel endet der
// Executor fail-closed, die übrigen Items bleiben im Inventar.
type InventoryDrop struct {
	log   *slog.Logger
	input InventoryDropInput
	cfg   InventoryDropConfig

	queue          []uint32
	stage          inventoryDropStage
	stageStartedAt time.Time
	generation     uint64
	boundUnitID    uint32
	dropped        int
	openSent       bool
	closeSent      bool
	resolved       ResolvedInventoryGeometry
}

// NewInventoryDrop creates the resettable personal-inventory dropper.
func NewInventoryDrop(log *slog.Logger, in InventoryDropInput, cfg InventoryDropConfig) (*InventoryDrop, error) {
	if log == nil || in == nil {
		return nil, fmt.Errorf("inventory drop logger and input are required")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	drop := &InventoryDrop{log: log.With("component", "loot.inventory_drop"), input: in, cfg: cfg}
	drop.Reset()
	return drop, nil
}

// Reset clears the queue and all stage state without sending input.
func (d *InventoryDrop) Reset() {
	if d == nil {
		return
	}
	d.queue = nil
	d.stage = inventoryDropDone
	d.stageStartedAt = time.Time{}
	d.generation = 0
	d.boundUnitID = 0
	d.dropped = 0
	d.openSent = false
	d.closeSent = false
	d.resolved = ResolvedInventoryGeometry{}
}

// Drop arms one bounded drop batch. Ein bereits laufender Batch muss zuerst
// abgeschlossen oder zurückgesetzt werden.
func (d *InventoryDrop) Drop(unitIDs []uint32) error {
	if d == nil {
		return fmt.Errorf("inventory drop is not wired")
	}
	if len(unitIDs) == 0 {
		return fmt.Errorf("inventory drop needs at least one unit")
	}
	if d.stage != inventoryDropDone || len(d.queue) != 0 {
		return fmt.Errorf("inventory drop is already active")
	}
	d.queue = append([]uint32(nil), unitIDs...)
	d.stage = inventoryDropOpen
	d.stageStartedAt = time.Time{}
	d.generation = 0
	d.boundUnitID = 0
	d.dropped = 0
	d.openSent = false
	d.closeSent = false
	return nil
}

// Active reports whether a batch is still in flight.
func (d *InventoryDrop) Active() bool {
	return d != nil && d.stage != inventoryDropDone
}

// Tick advances at most one step and never retries a sent Ctrl+click.
func (d *InventoryDrop) Tick(state world.State, now time.Time) InventoryDropResult {
	if d == nil || d.input == nil || !state.Valid || state.Phase != world.GamePhaseInGame {
		return InventoryDropResult{}
	}
	if now.IsZero() {
		now = state.At
	}
	if now.IsZero() {
		now = time.Now()
	}
	// Der erste Tick der Passage startet die Stufenuhr, damit auch ein nie
	// öffnendes Inventar begrenzt bleibt.
	if d.stageStartedAt.IsZero() {
		d.stageStartedAt = now
	}
	win, bound := d.input.Window()
	resolved, reason := d.cfg.Geometry.ResolveForWindow(win, bound)
	if reason != "" {
		d.log.Warn("drop_unsupported_resolution", "reason", reason, "window_bound", bound,
			"client_width", win.ClientWidth, "client_height", win.ClientHeight,
			"configured_resolutions", geometryKeysText(d.cfg.Geometry.Keys()))
		return d.fail(reason)
	}
	d.resolved = resolved
	switch d.stage {
	case inventoryDropOpen:
		return d.tickOpen(state, now)
	case inventoryDropAim:
		return d.tickAim(state, now)
	case inventoryDropDrop:
		return d.tickDrop(state, now)
	case inventoryDropWait:
		return d.tickWait(state, now)
	case inventoryDropClose:
		return d.tickClose(state, now)
	default:
		return InventoryDropResult{Done: true, Dropped: d.dropped}
	}
}

func (d *InventoryDrop) tickOpen(state world.State, now time.Time) InventoryDropResult {
	if state.UI.InventoryOpen {
		d.advance(inventoryDropAim, now, state.Generation)
		return InventoryDropResult{}
	}
	if d.expired(now) {
		return d.fail("drop_inventory_open_timeout")
	}
	if !d.openSent {
		if err := d.input.PressKey("i"); err != nil {
			return d.fail("drop_inventory_open_failed")
		}
		d.openSent = true
	}
	return InventoryDropResult{}
}

func (d *InventoryDrop) tickAim(state world.State, now time.Time) InventoryDropResult {
	if !state.UI.InventoryOpen {
		return d.fail("drop_inventory_closed")
	}
	if len(d.queue) == 0 {
		d.advance(inventoryDropClose, now, state.Generation)
		return InventoryDropResult{}
	}
	item, ok := d.boundInventoryItem(state, d.queue[0])
	if !ok {
		// Das Item ist bereits weg (z. B. durch die Identifikation verschoben).
		d.queue = d.queue[1:]
		return InventoryDropResult{}
	}
	if d.expired(now) {
		return d.fail("drop_aim_timeout")
	}
	if err := d.moveInventoryItem(item); err != nil {
		return d.fail(dropMoveReason(err))
	}
	d.boundUnitID = item.UnitID
	d.log.Info("Inventar-Item zum Ablegen anvisiert", "unit_id", item.UnitID, "code", item.Code, "grid_x", item.GridX, "grid_y", item.GridY)
	d.advance(inventoryDropDrop, now, state.Generation)
	return InventoryDropResult{}
}

func (d *InventoryDrop) tickDrop(state world.State, now time.Time) InventoryDropResult {
	if !state.UI.InventoryOpen {
		return d.fail("drop_inventory_closed")
	}
	item, ok := d.boundInventoryItem(state, d.boundUnitID)
	if !ok {
		// Das gebundene Item ist verschwunden; der Batch bleibt verifizierbar.
		d.boundUnitID = 0
		d.queue = d.queue[1:]
		d.advance(inventoryDropWait, now, state.Generation)
		return InventoryDropResult{}
	}
	// Der Hover des Inventar-Items ist nicht zuverlässig lesbar. Wie beim
	// Verkauf entscheidet deshalb die erneut geprüfte Zelle, nicht ein Hover.
	if err := d.moveInventoryItem(item); err != nil {
		return d.fail(dropMoveReason(err))
	}
	if err := d.input.ClickWithModifier("ctrl", input.MouseLeft); err != nil {
		return d.fail("drop_ctrl_click_failed")
	}
	d.log.Info("Inventar-Item per Ctrl+Linksklick abgelegt", "unit_id", item.UnitID, "code", item.Code)
	d.queue = d.queue[1:]
	d.advance(inventoryDropWait, now, state.Generation)
	return InventoryDropResult{}
}

func (d *InventoryDrop) tickWait(state world.State, now time.Time) InventoryDropResult {
	if state.Generation <= d.generation {
		if d.expired(now) {
			return d.fail("drop_verify_timeout")
		}
		return InventoryDropResult{}
	}
	if d.boundUnitID != 0 {
		if _, ok := d.boundInventoryItem(state, d.boundUnitID); ok {
			if d.expired(now) {
				return d.fail("drop_verify_timeout")
			}
			return InventoryDropResult{}
		}
		d.dropped++
		d.boundUnitID = 0
	}
	if len(d.queue) == 0 {
		d.advance(inventoryDropClose, now, state.Generation)
		return InventoryDropResult{}
	}
	d.advance(inventoryDropAim, now, state.Generation)
	return InventoryDropResult{}
}

func (d *InventoryDrop) tickClose(state world.State, now time.Time) InventoryDropResult {
	if !state.UI.InventoryOpen {
		d.stage = inventoryDropDone
		d.log.Info("Inventar nach dem Ablegen geschlossen", "dropped", d.dropped)
		return InventoryDropResult{Done: true, Dropped: d.dropped}
	}
	if d.expired(now) {
		return d.fail("drop_inventory_close_timeout")
	}
	if !d.closeSent {
		if err := d.input.PressKey("i"); err != nil {
			return d.fail("drop_inventory_close_failed")
		}
		d.closeSent = true
	}
	return InventoryDropResult{}
}

func (d *InventoryDrop) boundInventoryItem(state world.State, unitID uint32) (world.Item, bool) {
	if unitID == 0 {
		return world.Item{}, false
	}
	item, ok := state.FindItemByUnitID(unitID)
	if !ok || item.Location != world.ItemLocationInventory || !item.PlayerOwned || item.Page != 0 ||
		item.GridX < 0 || item.GridY < 0 {
		return world.Item{}, false
	}
	return item, true
}

// moveInventoryItem zielt auf den Zellmittelpunkt der aufgelösten Geometrie.
// Liegt der Mittelpunkt außerhalb des live gemessenen Clients, wird keine
// Eingabe gesendet und [errInventoryCellOutsideClient] zurückgegeben.
func (d *InventoryDrop) moveInventoryItem(item world.Item) error {
	if !d.resolved.Geometry.CellInside(d.resolved.Window, item.GridX, item.GridY) {
		x, y := d.resolved.Geometry.CellCenter(item.GridX, item.GridY)
		d.log.Warn("drop_inventory_cell_outside_client", "unit_id", item.UnitID, "code", item.Code,
			"grid_x", item.GridX, "grid_y", item.GridY, "client_x", x, "client_y", y,
			"client_width", d.resolved.Window.ClientWidth, "client_height", d.resolved.Window.ClientHeight)
		return errInventoryCellOutsideClient
	}
	x, y := d.resolved.Geometry.CellCenter(item.GridX, item.GridY)
	return d.input.MoveTo(x, y)
}

// dropMoveReason übersetzt einen Ziel-Fehler in den terminalen Grund.
func dropMoveReason(err error) string {
	if errors.Is(err, errInventoryCellOutsideClient) {
		return ReasonInventoryGeometryOutsideClient
	}
	return "drop_move_failed"
}

func (d *InventoryDrop) advance(stage inventoryDropStage, now time.Time, generation uint64) {
	d.stage, d.stageStartedAt, d.generation = stage, now, generation
	switch stage {
	case inventoryDropOpen:
		d.openSent = false
	case inventoryDropClose:
		d.closeSent = false
	}
}

func (d *InventoryDrop) expired(now time.Time) bool {
	return !d.stageStartedAt.IsZero() && now.Sub(d.stageStartedAt) >= inventoryDropStageTimeout
}

func (d *InventoryDrop) fail(reason string) InventoryDropResult {
	d.stage = inventoryDropDone
	d.queue = nil
	d.log.Warn("Inventar-Items konnten nicht vollständig abgelegt werden", "reason", reason, "dropped", d.dropped)
	return InventoryDropResult{Done: true, Dropped: d.dropped, Reason: reason}
}
