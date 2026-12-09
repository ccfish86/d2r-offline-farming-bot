package memory

import "fmt"

const (
	itemUnitType = 4

	itemOffsetRawLocation = 0x0C

	itemDataOffsetQuality     = 0x00
	itemDataOffsetOwnerID     = 0x0C
	itemDataOffsetFlags       = 0x18
	itemDataOffsetUniqueSetID = 0x34
	itemDataOffsetPage        = 0x55

	itemFlagIdentified = 0x10
	itemFlagEthereal   = 0x400000
	// itemFlagSocketed is the live-confirmed ItemData.Flags bit from Gate 19.0
	// (2026-07-31, D2R 3.2.92777): set on socketed whites/grays and runewords,
	// clear on unsocketed controls such as Skullder's Ire. See docs/features/socket-pickit.md.
	itemFlagSocketed = 0x800

	itemRawLocationInventory = 0
	itemRawLocationEquipped  = 1
	itemRawLocationBelt      = 2
	itemRawLocationGround    = 3
	itemRawLocationCursor    = 4
	itemRawLocationDropping  = 5
	itemRawLocationSocket    = 6

	// itemFlagVendorStock marks a unit the vendor offers on the open shop screen;
	// the world model resolves it to the vendor location.
	itemFlagVendorStock = 0x00002000

	itemOwnerPlayerSentinel = 1
)

// ItemCoverage describes how complete one item walk was.
type ItemCoverage struct {
	// UnitsVisited counts every item unit the walk inspected, readable or not.
	UnitsVisited int
	// ContainersTruncated reports that the player's own containers exceeded
	// [maxItemsPerSnapshot]. Inventory, cube and stash contents are incomplete
	// whenever it is set, so callers must not treat the item list as authoritative.
	ContainersTruncated bool
	// UnreadableUnits counts item units the walk had to skip because a field read
	// failed. Their contents stay unknown, so a list with skipped units cannot
	// prove that one specific item is absent either.
	UnreadableUnits int
}

// enumerateItems walks every readable item unit of the item segment once.
//
// The walk must not stop at the first N units: a session with a large shared
// stash fills the segment, and stopping early hides the operator's inventory
// depending on hash-bucket order. Instead every container item of the player is
// kept (bounded by [maxItemsPerSnapshot]) while ground, socket and foreign units
// are reduced to the nearest [maxGroundItemsPerSnapshot].
func (p *ProbeReader) enumerateItems(moduleBase uintptr, off OffsetSet, snap *Snapshot) error {
	visited := 0
	unreadable := 0
	containers := make([]ItemUnit, 0, 64)
	ground := make([]ItemUnit, 0, maxGroundItemsPerSnapshot)
	snap.ItemCoverage = ItemCoverage{}

	err := p.walkUnitSegment(moduleBase, off, unitSegmentItem, &visited, maxItemUnitVisits, func(unitAddr uintptr) (unitWalkAction, error) {
		itemUnit, ok := p.readItemUnit(unitAddr, off, snap.PlayerUnitID)
		if !ok {
			unreadable++
			return unitWalkContinue, nil
		}

		if containerItemUnit(itemUnit) {
			if len(containers) >= maxItemsPerSnapshot {
				snap.ItemCoverage.ContainersTruncated = true
				return unitWalkContinue, nil
			}
			containers = append(containers, itemUnit)
			return unitWalkContinue, nil
		}

		ground = appendNearestItem(ground, itemUnit, snap.PosX, snap.PosY)
		return unitWalkContinue, nil
	})
	if err != nil {
		return err
	}
	snap.ItemCoverage.UnitsVisited = visited
	snap.ItemCoverage.UnreadableUnits = unreadable
	snap.Items = append(containers, ground...)
	return nil
}

// containerItemUnit reports items whose absence would break container logic:
// the player's inventory, stash pages, cube, equipped slots, belt and cursor as
// well as the vendor stock the buy flow resolves.
func containerItemUnit(item ItemUnit) bool {
	switch item.RawLocation {
	case itemRawLocationInventory, itemRawLocationEquipped, itemRawLocationBelt:
		return item.PlayerOwned || itemVendorStock(item)
	case itemRawLocationCursor:
		return true
	default:
		return false
	}
}

// itemVendorStock reports a unit the vendor holds.
func itemVendorStock(item ItemUnit) bool {
	return item.Flags&itemFlagVendorStock != 0 && item.OwnerID == ^uint32(0)
}

// appendNearestItem keeps the [maxGroundItemsPerSnapshot] units nearest to the
// player and drops the farthest one. Foreign and socket units report position
// zero, so they lose against any real pickup candidate.
func appendNearestItem(items []ItemUnit, item ItemUnit, playerX, playerY uint32) []ItemUnit {
	if len(items) < maxGroundItemsPerSnapshot {
		return append(items, item)
	}
	farthest := 0
	farthestDistance := squaredTileDistance(playerX, playerY, items[0].PosX, items[0].PosY)
	for i := 1; i < len(items); i++ {
		if distance := squaredTileDistance(playerX, playerY, items[i].PosX, items[i].PosY); distance > farthestDistance {
			farthest, farthestDistance = i, distance
		}
	}
	if squaredTileDistance(playerX, playerY, item.PosX, item.PosY) < farthestDistance {
		items[farthest] = item
	}
	return items
}

func (p *ProbeReader) readItemUnit(unitAddr uintptr, off OffsetSet, mainPlayerUnitID uint32) (ItemUnit, bool) {
	unitType, err := p.reader.ReadUint32(unitAddr + unitOffsetUnitType)
	if err != nil || unitType != itemUnitType {
		return ItemUnit{}, false
	}

	rawLocation, err := p.reader.ReadUint32(unitAddr + itemOffsetRawLocation)
	if err != nil {
		return ItemUnit{}, false
	}

	txtFileNo, err := p.reader.ReadUint32(unitAddr + unitOffsetTxtFileNo)
	if err != nil {
		return ItemUnit{}, false
	}
	unitID, err := p.reader.ReadUint32(unitAddr + off.Unit.UnitID)
	if err != nil {
		return ItemUnit{}, false
	}

	unitData, err := p.reader.ReadUint64(unitAddr + unitOffsetUnitData)
	if err != nil || unitData == 0 {
		return ItemUnit{}, false
	}
	quality, err := p.reader.ReadUint32(uintptr(unitData) + itemDataOffsetQuality)
	if err != nil {
		return ItemUnit{}, false
	}
	flags, err := p.reader.ReadUint32(uintptr(unitData) + itemDataOffsetFlags)
	if err != nil {
		return ItemUnit{}, false
	}
	ownerID, err := p.reader.ReadUint32(uintptr(unitData) + itemDataOffsetOwnerID)
	if err != nil {
		return ItemUnit{}, false
	}
	page, err := p.reader.ReadUint8(uintptr(unitData) + itemDataOffsetPage)
	if err != nil {
		return ItemUnit{}, false
	}
	pathPtr, err := p.reader.ReadUint64(unitAddr + off.Unit.Path)
	if err != nil || pathPtr == 0 {
		return ItemUnit{}, false
	}
	posX, err := p.reader.ReadUint16(uintptr(pathPtr) + pathOffsetObjectX)
	if err != nil {
		return ItemUnit{}, false
	}
	posY, err := p.reader.ReadUint16(uintptr(pathPtr) + pathOffsetObjectY)
	if err != nil {
		return ItemUnit{}, false
	}
	stats, socketActive, socketBase, quantityActive, quantityBase := p.readItemStats(unitAddr, off)
	sockets, socketsAvailable, socketed := decodeItemSockets(flags, socketActive, socketBase)
	quantity, quantityKnown := decodeItemQuantity(quantityActive, quantityBase)
	// Die Set-/Unique-Referenz ist eine optionale Diagnosequelle. Ein einzelner
	// fehlgeschlagener Read darf das ansonsten konsistente Item nicht verwerfen.
	uniqueSetIDRaw, uniqueSetIDErr := p.reader.ReadUint32(uintptr(unitData) + itemDataOffsetUniqueSetID)

	return ItemUnit{
		TxtFileNo:            txtFileNo,
		UnitID:               unitID,
		Quality:              quality,
		UniqueSetID:          int32(uniqueSetIDRaw),
		UniqueSetIDAvailable: uniqueSetIDErr == nil,
		RawLocation:          rawLocation,
		OwnerID:              ownerID,
		PlayerOwned:          isPlayerOwnedItem(ownerID, mainPlayerUnitID),
		Page:                 uint32(page),
		GridX:                uint32(posX),
		GridY:                uint32(posY),
		PosX:                 uint32(posX),
		PosY:                 uint32(posY),
		Flags:                flags,
		Identified:           flags&itemFlagIdentified != 0,
		Ethereal:             flags&itemFlagEthereal != 0,
		Stats:                stats,
		SocketStatActive:     socketActive,
		SocketStatBase:       socketBase,
		Sockets:              sockets,
		SocketsAvailable:     socketsAvailable,
		Socketed:             socketed,
		Quantity:             quantity,
		QuantityKnown:        quantityKnown,
	}, true
}

// readItemStats liest die vollständige Item-Liste und Base jeweils höchstens
// einmal. Die produktive Stats-Liste bevorzugt [UnitOffsets.StatsListItemFull]
// (in D2R 3.2.92777 `0xE8`) bei erfolgreichem Parse und fällt nur dann auf Base
// zurück; die d2go-Active-Liste (`0xA8`) ist in diesem Build für Items leer.
// Socket- und Quantity-Evidenz werden unabhängig aus beiden Listen gewonnen,
// damit ein leeres Item-Stat 194 oder 70 nicht verdeckt.
func (p *ProbeReader) readItemStats(unitAddr uintptr, off OffsetSet) ([]RawStat, SocketStatEvidence, SocketStatEvidence, SocketStatEvidence, SocketStatEvidence) {
	statsListEx, err := p.reader.ReadUint64(unitAddr + off.Unit.StatsListEx)
	if err != nil || statsListEx == 0 {
		return nil, SocketStatEvidence{}, SocketStatEvidence{}, SocketStatEvidence{}, SocketStatEvidence{}
	}

	activeHeader := uintptr(statsListEx) + off.Unit.StatsListItemFull
	activeStats, activeErr := parseRawStats(p.reader, activeHeader, off.Stats)
	socketActive := layerZeroStatEvidence(activeStats, activeErr, StatNumSockets)
	quantityActive := layerZeroStatEvidence(activeStats, activeErr, StatQuantity)

	baseHeader := uintptr(statsListEx) + off.Unit.StatsListBase
	baseStats, baseErr := parseRawStats(p.reader, baseHeader, off.Stats)
	socketBase := layerZeroStatEvidence(baseStats, baseErr, StatNumSockets)
	quantityBase := layerZeroStatEvidence(baseStats, baseErr, StatQuantity)

	if activeErr == nil {
		return activeStats, socketActive, socketBase, quantityActive, quantityBase
	}
	if baseErr == nil {
		return baseStats, socketActive, socketBase, quantityActive, quantityBase
	}
	p.reader.log.Debug("item stats read failed",
		"unit_addr", fmt.Sprintf("0x%X", unitAddr),
		"active_error", activeErr,
		"base_error", baseErr,
	)
	return nil, socketActive, socketBase, quantityActive, quantityBase
}

func layerZeroStatEvidence(stats []RawStat, err error, id uint16) SocketStatEvidence {
	if err != nil {
		return SocketStatEvidence{}
	}
	ev := SocketStatEvidence{ListReadable: true}
	for _, stat := range stats {
		if stat.Layer != 0 || stat.ID != id {
			continue
		}
		ev.Present = true
		ev.Value = stat.Value
		return ev
	}
	return ev
}

// decodeItemSockets applies the Gate-19.0 consistency table.
// Stat 194 is taken from Active if present, otherwise Base; a successful Active
// parse without Stat 194 must not hide a Base-only value. Unreadable lists,
// out-of-range values, or Flag/Stat contradictions stay unavailable (fail-closed).
// Readable lists with the socketed flag off and Stat 194 absent are the live
// unsocketed case and project as known zero sockets.
func decodeItemSockets(flags uint32, active, base SocketStatEvidence) (sockets int, available bool, socketed bool) {
	flagOn := flags&itemFlagSocketed != 0
	value, present := resolveSocketStatValue(active, base)
	if !present {
		if !flagOn && active.ListReadable && base.ListReadable {
			return 0, true, false
		}
		return 0, false, false
	}
	if value < 0 || value > 6 {
		return 0, false, false
	}
	if value == 0 {
		if flagOn {
			return 0, false, false
		}
		// Explicit live null case (not observed on 2026-07-31; kept for completeness).
		return 0, true, false
	}
	if !flagOn {
		return 0, false, false
	}
	return int(value), true, true
}

func resolveSocketStatValue(active, base SocketStatEvidence) (value int32, present bool) {
	if active.Present && base.Present && active.Value != base.Value {
		return 0, false
	}
	if active.Present {
		return active.Value, true
	}
	if base.Present {
		return base.Value, true
	}
	return 0, false
}

// decodeItemQuantity reads stack size from Stat 70. Live keys keep the value on
// Base while Active is empty, so Base wins when both lists are readable.
// A successful empty Active parse must not hide a Base-only value. Negative
// values and Active/Base conflicts stay unknown. D2R omits quantity on empty
// stacks; absence means zero only when both lists were read successfully.
func decodeItemQuantity(active, base SocketStatEvidence) (quantity int, known bool) {
	if active.ListReadable && base.ListReadable && !active.Present && !base.Present {
		return 0, true
	}
	value, present := resolveQuantityStatValue(active, base)
	if !present || value < 0 {
		return 0, false
	}
	return int(value), true
}

func resolveQuantityStatValue(active, base SocketStatEvidence) (value int32, present bool) {
	if active.Present && base.Present && active.Value != base.Value {
		return 0, false
	}
	if base.Present {
		return base.Value, true
	}
	if active.Present {
		return active.Value, true
	}
	return 0, false
}

// FormatSocketStatEvidence returns a stable Gate-19.0 log token for one list.
func FormatSocketStatEvidence(ev SocketStatEvidence) string {
	switch {
	case !ev.ListReadable:
		return "unreadable"
	case !ev.Present:
		return "absent"
	default:
		return fmt.Sprintf("value:%d", ev.Value)
	}
}

func isPlayerOwnedItem(ownerID, mainPlayerUnitID uint32) bool {
	return ownerID == itemOwnerPlayerSentinel || (mainPlayerUnitID != 0 && ownerID == mainPlayerUnitID)
}
