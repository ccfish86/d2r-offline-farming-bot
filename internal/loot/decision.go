package loot

import "github.com/Tyniann/d2r-offline-farming-bot/internal/world"

// DecisionStage names one step in the read-only loot decision pipeline.
type DecisionStage string

// Decision stages are ordered as observe, classify, pick candidate, pickup
// attempt, verify, and the terminal keep, stash, or fail outcomes.
const (
	DecisionStageObserve       DecisionStage = "observe"
	DecisionStageClassify      DecisionStage = "classify"
	DecisionStagePickCandidate DecisionStage = "pick_candidate"
	DecisionStagePickupAttempt DecisionStage = "pickup_attempt"
	DecisionStageVerify        DecisionStage = "verify"
	DecisionStageKeep          DecisionStage = "keep"
	DecisionStageStash         DecisionStage = "stash"
	DecisionStageFail          DecisionStage = "fail"
)

// DecisionKind describes what a pipeline stage decided for an item.
type DecisionKind string

// Decision kinds keep Pickit matching, pickup intent, and later keep/stash
// handling separate so future automation cannot conflate them.
const (
	DecisionKindIgnore           DecisionKind = "ignore"
	DecisionKindClassifyMatch    DecisionKind = "classify_match"
	DecisionKindPickCandidate    DecisionKind = "pick_candidate"
	DecisionKindPickupPending    DecisionKind = "pickup_pending"
	DecisionKindVerifyPending    DecisionKind = "verify_pending"
	DecisionKindKeep             DecisionKind = "keep"
	DecisionKindStash            DecisionKind = "stash"
	DecisionKindIdentifyRequired DecisionKind = "identify_required"
	DecisionKindSell             DecisionKind = "sell"
	DecisionKindDrop             DecisionKind = "drop"
	DecisionKindFail             DecisionKind = "fail"
)

// DecisionReason gives stable machine-readable context for a loot decision.
type DecisionReason string

// Decision reasons intentionally distinguish Pickit matching from real pickup,
// verification, and stash actions, which are implemented in later phases.
const (
	DecisionReasonPickitNoMatch      DecisionReason = "pickit_no_match"
	DecisionReasonPickitMatch        DecisionReason = "pickit_match"
	// DecisionReasonPickitDropRule marks a matching ground item that the operator explicitly told the bot to skip.
	DecisionReasonPickitDropRule     DecisionReason = "pickit_drop_rule"
	// DecisionReasonDropCandidate marks an inventory item eligible for removal.
	DecisionReasonDropCandidate      DecisionReason = "drop_candidate"
	// DecisionReasonPickupLimitReached marks a matching ground item whose
	// configured `max_owned` is already covered by the inventory.
	DecisionReasonPickupLimitReached DecisionReason = "pickup_limit_reached"
	DecisionReasonInventoryFull      DecisionReason = "inventory_full"
	DecisionReasonCapacityUnsafe     DecisionReason = "capacity_unsafe"
	DecisionReasonPickupNotAttempted DecisionReason = "pickup_not_attempted"
	DecisionReasonVerifyNotAttempted DecisionReason = "verify_not_attempted"
	DecisionReasonStashCandidate     DecisionReason = "stash_candidate"
	DecisionReasonIdentifyRequired   DecisionReason = "identify_required"
	DecisionReasonSellCandidate      DecisionReason = "sell_candidate"
	DecisionReasonUnknownSize        DecisionReason = DecisionReason(CapacityReasonUnknownSize)
	DecisionReasonOutOfBounds        DecisionReason = DecisionReason(CapacityReasonOutOfBounds)
	DecisionReasonOverlap            DecisionReason = DecisionReason(CapacityReasonOverlap)
)

// ItemDecision is one ordered event in the loot decision pipeline.
type ItemDecision struct {
	UnitID         uint32
	TxtFileNo      uint32
	Code           string
	Name           string
	Type           string
	Quality        world.ItemQuality
	IdentityKind   world.ItemIdentityKind
	IdentityKey    string
	IdentityValid  bool
	Location       world.ItemLocation
	Stage          DecisionStage
	Kind           DecisionKind
	Reason         DecisionReason
	CapacityReason DecisionReason
	Pickit         PickitResult
	Width          int
	Height         int
	CanFit         bool
}

// DecisionReport contains one read-only evaluation of observed loot state.
type DecisionReport struct {
	GroundItemCount    int
	InventoryItemCount int
	InventoryCapacity  InventoryCapacity
	Decisions          []ItemDecision
}

// Decide evaluates ground and inventory items without performing input actions.
//
// The returned Decisions slice is a stable ordered stage/event list. Multiple
// decisions for the same item are normal and represent progression through the
// pipeline, not a single final status per item.
func (f *Filter) Decide(state world.State) DecisionReport {
	if f == nil {
		return DecisionReport{}
	}

	groundItems := state.GroundItems()
	inventoryItems := state.InventoryItems()
	// Der Bestand wird einmal je Scan gezählt; `max_owned` begrenzt nur
	// Bodenfunde, nie vorhandene Keep-Items. Stücke in geschützten Zellen
	// belegen kein Kontingent: der Operator hat sie bewusst gesperrt, sie
	// dürfen eine Obergrenze nicht erreichen.
	owned := inventoryOwnedByCode(unprotectedInventoryItems(f.inventoryLock, inventoryItems))
	grid := NewInventoryGrid(f.inventoryLock, inventoryItems)
	capacity := grid.Capacity()
	report := DecisionReport{
		GroundItemCount:    len(groundItems),
		InventoryItemCount: len(inventoryItems),
		InventoryCapacity:  capacity,
		Decisions:          make([]ItemDecision, 0),
	}

	for _, item := range groundItems {
		result := f.evaluate(item)
		if !result.Matched {
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageClassify, DecisionKindIgnore, DecisionReasonPickitNoMatch, result))
			continue
		}

		report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageClassify, DecisionKindClassifyMatch, DecisionReasonPickitMatch, result))
		if result.Action == ActionDrop {
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageClassify, DecisionKindIgnore, DecisionReasonPickitDropRule, result))
			continue
		}
		if result.MaxOwned > 0 && owned[item.Code] >= result.MaxOwned {
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageClassify, DecisionKindIgnore, DecisionReasonPickupLimitReached, result))
			continue
		}
		if capacity.Unsafe {
			decision := newItemDecision(item, DecisionStageFail, DecisionKindFail, DecisionReasonCapacityUnsafe, result)
			decision.CapacityReason = mapCapacityReason(capacity.Reason)
			report.Decisions = append(report.Decisions, decision)
			continue
		}
		if item.Width <= 0 || item.Height <= 0 {
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageFail, DecisionKindFail, DecisionReasonUnknownSize, result))
			continue
		}
		if !grid.CanFit(item.Width, item.Height) {
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageFail, DecisionKindFail, DecisionReasonInventoryFull, result))
			continue
		}

		candidate := newItemDecision(item, DecisionStagePickCandidate, DecisionKindPickCandidate, DecisionReasonPickitMatch, result)
		candidate.CanFit = true
		report.Decisions = append(report.Decisions,
			candidate,
			newItemDecision(item, DecisionStagePickupAttempt, DecisionKindPickupPending, DecisionReasonPickupNotAttempted, result),
			newItemDecision(item, DecisionStageVerify, DecisionKindVerifyPending, DecisionReasonVerifyNotAttempted, result),
		)
	}

	for _, item := range inventoryItems {
		result := f.evaluate(item)
		if !result.Matched {
			continue
		}
		if result.Action == ActionDrop {
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageKeep, DecisionKindDrop, DecisionReasonDropCandidate, result))
			continue
		}
		if result.Action == ActionSell {
			if !item.Identified {
				report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageKeep, DecisionKindIdentifyRequired, DecisionReasonIdentifyRequired, result))
				continue
			}
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageKeep, DecisionKindSell, DecisionReasonSellCandidate, result))
			continue
		}
		if RequiresIdentificationForKeep(item) {
			report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageKeep, DecisionKindIdentifyRequired, DecisionReasonIdentifyRequired, result))
			continue
		}
		report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageKeep, DecisionKindKeep, DecisionReasonPickitMatch, result))
		if capacity.Unsafe || !stashEligible(f.inventoryLock, item) {
			continue
		}
		report.Decisions = append(report.Decisions, newItemDecision(item, DecisionStageStash, DecisionKindStash, DecisionReasonStashCandidate, result))
	}

	return report
}

func (f *Filter) evaluate(item world.Item) PickitResult {
	if f == nil || f.pickit == nil {
		return PickitResult{}
	}
	return f.pickit.Evaluate(item)
}

// Evaluate applies this filter's policy without performing input.
func (f *Filter) Evaluate(item world.Item) PickitResult { return f.evaluate(item) }

// InventoryFreeSlots reports the unlocked, unoccupied personal-inventory cells
// of one snapshot. ok is false when the snapshot cannot prove a safe grid (an
// item without size, outside the configured rows, or overlapping another item);
// callers must then treat the free count as unknown instead of full.
func (f *Filter) InventoryFreeSlots(state world.State) (free int, ok bool) {
	if f == nil {
		return 0, false
	}
	capacity := NewInventoryGrid(f.inventoryLock, state.InventoryItems()).Capacity()
	if capacity.Unsafe {
		return 0, false
	}
	return capacity.FreeSlots, true
}

// InventoryLocked reports whether any cell of item intersects the protected grid.
func (f *Filter) InventoryLocked(item world.Item) bool {
	if f == nil {
		return true
	}
	return itemTouchesLockedSlot(f.inventoryLock, item)
}

// StashEligible reports whether item may leave the personal inventory through
// an automated transfer. It is the exported form of the stash gate: an owned
// page-0 inventory item with a known footprint inside the configured grid that
// touches no protected cell. Callers outside this package use it to decide
// whether a carried item is processable at all.
func (f *Filter) StashEligible(item world.Item) bool {
	if f == nil {
		return false
	}
	return stashEligible(f.inventoryLock, item)
}

func newItemDecision(item world.Item, stage DecisionStage, kind DecisionKind, reason DecisionReason, result PickitResult) ItemDecision {
	return ItemDecision{
		UnitID:        item.UnitID,
		TxtFileNo:     item.TxtFileNo,
		Code:          item.Code,
		Name:          item.Name,
		Type:          item.Type,
		Quality:       item.Quality,
		IdentityKind:  item.IdentityKind,
		IdentityKey:   item.IdentityKey,
		IdentityValid: item.IdentityValid,
		Location:      item.Location,
		Stage:         stage,
		Kind:          kind,
		Reason:        reason,
		Pickit:        result,
		Width:         item.Width,
		Height:        item.Height,
	}
}

// unprotectedInventoryItems filtert den Inventarbestand auf Stücke, die
// nachweislich außerhalb der geschützten Gitterzellen liegen. Stücke in
// gesperrten Zellen belegen kein `max_owned`-Kontingent. Stücke ohne bekannte
// Größe oder Position bleiben enthalten: sie lassen sich nicht als geschützt
// nachweisen, und ein unbekannter Bestand darf eine Obergrenze nicht freigeben.
func unprotectedInventoryItems(lock InventoryLock, items []world.Item) []world.Item {
	filtered := make([]world.Item, 0, len(items))
	for _, item := range items {
		if item.Width > 0 && item.Height > 0 && item.GridX >= 0 && item.GridY >= 0 &&
			itemTouchesLockedSlot(lock, item) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

// inventoryOwnedByCode zählt Inventarstücke je Code. Nicht stapelbare Items
// liefern keine bekannte Menge und zählen als genau ein Stück.
func inventoryOwnedByCode(items []world.Item) map[string]int {
	owned := make(map[string]int, len(items))
	for _, item := range items {
		if item.Code == "" {
			continue
		}
		count := item.Quantity
		if !item.QuantityKnown || count <= 0 {
			count = 1
		}
		owned[item.Code] += count
	}
	return owned
}

func mapCapacityReason(reason string) DecisionReason {
	switch reason {
	case CapacityReasonUnknownSize:
		return DecisionReasonUnknownSize
	case CapacityReasonOutOfBounds:
		return DecisionReasonOutOfBounds
	case CapacityReasonOverlap:
		return DecisionReasonOverlap
	default:
		return ""
	}
}

func stashEligible(lock InventoryLock, item world.Item) bool {
	if item.Location != world.ItemLocationInventory || !item.PlayerOwned || item.Page != 0 {
		return false
	}
	if item.Width <= 0 || item.Height <= 0 ||
		item.GridX < 0 || item.GridY < 0 ||
		item.GridX+item.Width > inventoryCols ||
		item.GridY+item.Height > lock.Rows() {
		return false
	}
	return !itemTouchesLockedSlot(lock, item)
}

func itemTouchesLockedSlot(lock InventoryLock, item world.Item) bool {
	for row := item.GridY; row < item.GridY+item.Height; row++ {
		for col := item.GridX; col < item.GridX+item.Width; col++ {
			if lock.Locked(row, col) {
				return true
			}
		}
	}
	return false
}
