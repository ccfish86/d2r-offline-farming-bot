package tasks

import (
	"context"
	"math"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/telemetry"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	chestBlockerRadiusTiles = localThreatClearRadiusTiles
	chestBlockerMaxActions  = localThreatClearMaxActions
	// Ein Ausweichsprung soll den Charakter aus der Reichweite der
	// Camp-Gruppe bringen; die Klickprojektion kürzt die Strecke auf den
	// sichtbaren Clientbereich.
	chestEvadeDistanceTiles float64 = 12
	chestEvadeMaxAttempts           = 2
	// Der Monster-Guard des Pickups lehnt einen Gegenstand vor dem ersten
	// Klick ab, sobald ein Monster zu nah steht. Ohne Freigabe bliebe ein
	// Keep-Gegenstand (z. B. eine Rune) bis zum Sweep-Ende gesperrt, auch
	// wenn die Gruppe weiterzieht.
	lootThreatRetryDelay = 3 * time.Second
	lootThreatRetryMax   = 2
	// `chestLootRadiusTiles` begrenzt die Beutesuche nach einem geöffneten
	// Kasten auf dessen Umgebung. Ohne diese Grenze zieht der Pickup das
	// nächstgelegene Bodenstück des ganzen Areals nach: bei einem leeren
	// Kasten steht der Charakter dann vor nichts und läuft trotzdem quer über
	// die Karte.
	chestLootRadiusTiles float64 = 10
)

// pickitActionKeep ist der Pickit-Aktionswert, für den ein blockierter
// Pickup erneut angeboten wird. Verkaufsbeute bleibt gesperrt.
const pickitActionKeep = "keep"

func (c *runPipeline) resetChestWork() {
	c.chest = pipelineChestState{}
}

func (c *runPipeline) rememberChestDone(unitID uint32) {
	if unitID == 0 {
		return
	}
	if c.chest.skipped == nil {
		c.chest.skipped = make(map[uint32]bool)
	}
	c.chest.skipped[unitID] = true
}

func (c *runPipeline) rememberChestHoverMiss(unitID uint32) {
	if unitID == 0 {
		return
	}
	if c.chest.hoverMissed == nil {
		c.chest.hoverMissed = make(map[uint32]bool)
	}
	c.chest.hoverMissed[unitID] = true
}

// releaseHoverMissesForLeftoverSweep gives objects that failed hover during
// route playback exactly one more try from the campfire. The leftover sweep
// stands somewhere else; the same 15-pixel spiral is not retried in a loop.
func (c *runPipeline) releaseHoverMissesForLeftoverSweep() {
	if c.chest.leftoverHoverRetry {
		return
	}
	c.chest.leftoverHoverRetry = true
	for id := range c.chest.hoverMissed {
		delete(c.chest.skipped, id)
	}
}

func (c *runPipeline) markChestSkipped(deps pipelineChestDeps, object world.Object, reason string) error {
	if object.UnitID == 0 || c.chest.skipped[object.UnitID] {
		return nil
	}
	c.rememberChestDone(object.UnitID)
	event := telemetry.ChestSkipped
	if object.Kind == world.ObjectKindRack {
		event = telemetry.RackSkipped
	}
	return c.emitChestOutcome(deps, event, object, reason)
}

func (c *runPipeline) markChestOpened(deps pipelineChestDeps, object world.Object) error {
	if object.UnitID == 0 {
		return nil
	}
	if c.chest.opened == nil {
		c.chest.opened = make(map[uint32]bool)
	}
	already := c.chest.opened[object.UnitID]
	if !already && object.Kind == world.ObjectKindSuperChest {
		c.chest.openedSuperChests++
		c.chest.openedChests = append(c.chest.openedChests, object.Position)
	}
	c.chest.opened[object.UnitID] = true
	c.rememberChestDone(object.UnitID)
	if already {
		return nil
	}
	event := telemetry.ChestOpened
	if object.Kind == world.ObjectKindRack {
		event = telemetry.RackOperated
	}
	return c.emitChestOutcome(deps, event, object, "")
}

func (c *runPipeline) emitChestOutcome(deps pipelineChestDeps, event telemetry.EventName, object world.Object, reason string) error {
	if deps.Telemetry == nil {
		return nil
	}
	return deps.Telemetry.Emit(telemetry.Event{
		Event: event, DefinitionID: string(c.effectiveDefinition().ID), Step: pipelineStepChestSweep,
		Stage: telemetry.HistoryStageCombat, UnitID: object.UnitID, TxtFileNo: object.ID,
		Name: object.Name, Code: object.Kind.String(), Reason: reason,
		TargetX: object.Position.X, TargetY: object.Position.Y,
	})
}

func chestTelemetryFailed(err error) stepResult {
	if err == nil {
		return stepResult{}
	}
	return stepResult{failed: true, reason: "telemetry_failed"}
}

func (c *runPipeline) abandonChest(deps pipelineChestDeps, object world.Object, reason string) stepResult {
	if reason == "chest_hover_not_found" {
		c.rememberChestHoverMiss(object.UnitID)
	}
	if err := c.markChestSkipped(deps, object, reason); err != nil {
		return chestTelemetryFailed(err)
	}
	c.clearChestPin()
	c.chest.phase = chestPhaseIdle
	if deps.Chest != nil {
		deps.Chest.Reset()
	}
	return stepResult{}
}

func (c *runPipeline) completeChestOpen(deps pipelineChestDeps, object world.Object) stepResult {
	if err := c.markChestOpened(deps, object); err != nil {
		return chestTelemetryFailed(err)
	}
	if deps.Chest != nil {
		deps.Chest.Reset()
	}
	c.beginChestObjectLoot()
	return stepResult{}
}

func (c *runPipeline) completeUnknownModeAttempt(deps pipelineChestDeps, object world.Object) stepResult {
	// Mode cannot confirm the operate. The terminal UnitID set prevents a
	// second click while the normal drop window still catches delayed evidence.
	return c.completeUnconfirmedOpen(deps, object, "chest_mode_unknown_unconfirmed")
}

// completeUnconfirmedOpen legt ein geklicktes Objekt als bedient ab, ohne es
// als geöffnet zu melden: Es liefert keinen lesbaren Mode oder ist nicht mehr
// anhoverbar (leerer Kasten ohne Beute). Die UnitID bleibt terminal, damit
// derselbe Behälter nicht erneut angeklickt wird; das Beute-Fenster startet
// trotzdem, damit verzögerte Drops noch eingesammelt werden.
func (c *runPipeline) completeUnconfirmedOpen(deps pipelineChestDeps, object world.Object, reason string) stepResult {
	if err := c.markChestSkipped(deps, object, reason); err != nil {
		return chestTelemetryFailed(err)
	}
	if deps.Chest != nil {
		deps.Chest.Reset()
	}
	c.beginChestObjectLoot()
	return stepResult{}
}

func (c *runPipeline) observeEligibleChests(objects []world.Object) {
	if len(hutEligibleSuperChests(objects)) > 0 {
		c.chest.seenEligible = true
	}
}

func (c *runPipeline) clearChestPin() {
	c.chest.pin = world.Object{}
	c.chest.clicksOnPin = 0
	c.chest.keysAtClick = 0
	c.chest.groundAtClick = nil
	c.chest.settleTicks = 0
	c.chest.approachAttempts = 0
	c.chest.approachAt = time.Time{}
	c.chest.approachSnapshot = time.Time{}
	c.chest.closeIn = false
	c.resetChestBlockerState()
}

func (c *runPipeline) resetChestBlockerState() {
	c.chest.blockerUnitID = 0
	c.chest.clearResume = ""
	c.chest.clear = localThreatClear{}
	c.chest.evadeSent = false
	c.chest.evadeAttempts = 0
	c.chest.evadeAt = time.Time{}
	c.chest.evadeSnapshot = time.Time{}
}

func (c *runPipeline) beginChestObjectLoot() {
	// Der Anker hält die Position des geöffneten Objekts fest, bevor das Pinning
	// verworfen wird. Der Pickup darf danach nur Beute aus diesem Umkreis
	// einsammeln.
	if c.chest.pin.UnitID != 0 {
		c.chest.lootAnchor = c.chest.pin.Position
		c.chest.lootAnchorSet = true
	}
	c.clearChestPin()
	c.chest.phase = chestPhaseWaitDrops
	c.chest.dropWaitTicks = 0
	c.chest.lootNoTargetTicks = 0
	c.loot.lootPickupActive = false
	c.resetLootApproach()
}

func (c *runPipeline) finishChestObjectLoot() {
	c.clearChestPin()
	c.chest.phase = chestPhaseIdle
	c.chest.dropWaitTicks = 0
	c.chest.lootNoTargetTicks = 0
}

func (c *runPipeline) finishChestCluster() {
	c.clearChestPin()
	c.chest.clusterChest = world.Object{}
	c.chest.clusterActive = false
	c.chest.phase = chestPhaseIdle
	c.chest.dropWaitTicks = 0
	c.chest.lootNoTargetTicks = 0
}

func (c *runPipeline) tickChestSweep(ctx context.Context, deps pipelineChestDeps, w world.State, now time.Time) stepResult {
	c.releaseHoverMissesForLeftoverSweep()
	if !w.Valid {
		return stepResult{failed: true, reason: "invalid_world"}
	}
	if w.Phase != world.GamePhaseInGame {
		return stepResult{failed: true, reason: "not_in_game"}
	}
	if c.effectiveDefinition().RouteTerminalArea != 0 && w.Area.ID != c.effectiveDefinition().RouteTerminalArea {
		return stepResult{failed: true, reason: string(RunReasonUnexpectedArea)}
	}
	handled, result := c.tickChestWork(ctx, deps, w, now, chestSelectSweep)
	if result.failed {
		return result
	}
	if handled {
		return result
	}
	// Der aktuelle Camp ist abgearbeitet. Ein zweites Lagerfeuer oder die
	// zweite Supertruhe steht meist außerhalb der Sichtweite; ohne diesen
	// Sprung endet der Sweep, obwohl der nächste Anker noch gar nicht geöffnet
	// wurde.
	if res, moved := c.tickAnchorRelocate(deps, w, now); moved {
		return res
	}
	if !c.chest.seenEligible && c.chest.openedSuperChests == 0 {
		return stepResult{failed: true, reason: string(RunReasonChestSweepEmpty)}
	}
	// Erst ein vollständiger Sweep darf die Reihenfolge der Kartenanker
	// ersetzen: Jeder Anker muss dafür mindestens einmal angelaufen sein.
	c.learnAnchorTour(deps, w)
	return stepResult{complete: true}
}

func (c *runPipeline) tickRouteChestOperate(ctx context.Context, deps pipelineTravelDeps, w world.State, now time.Time) (bool, stepResult) {
	if !c.definition.HasCapability(RunCapabilityChestSweep) {
		return false, stepResult{}
	}
	if deps.Route != nil {
		if _, ok := deps.Route.Progress(w); !ok {
			return false, stepResult{}
		}
	}
	return c.tickChestWork(ctx, narrowChestDepsFromTravel(deps), w, now, chestSelectRoute)
}

func (c *runPipeline) tickChestWork(ctx context.Context, deps pipelineChestDeps, w world.State, now time.Time, mode chestSelectMode) (bool, stepResult) {
	// Drop objects whose map marker still resolves to a room the player left.
	// The pin lookup and the operate adapter then only ever see this area.
	w.Objects = objectsInArea(w.Objects, w.Area.ID)
	c.observeEligibleChests(w.Objects)
	c.releaseLootThreatRetries(deps, now)
	switch c.chest.phase {
	case chestPhaseClearBlocker:
		if err := c.holdChestRoute(deps, w); err != nil {
			return true, stepResult{failed: true, reason: err.Error()}
		}
		return true, c.tickChestBlockerClear(ctx, deps, w, now)
	case chestPhaseEvadeBlocker:
		if err := c.holdChestRoute(deps, w); err != nil {
			return true, stepResult{failed: true, reason: err.Error()}
		}
		return true, c.tickChestEvadeBlocker(deps, w, now)
	case chestPhasePickup:
		if err := c.holdChestRoute(deps, w); err != nil {
			return true, stepResult{failed: true, reason: err.Error()}
		}
		return true, c.tickChestPickup(deps, w, now)
	case chestPhaseWaitDrops:
		if err := c.holdChestRoute(deps, w); err != nil {
			return true, stepResult{failed: true, reason: err.Error()}
		}
		return true, c.tickChestWaitDrops(deps, w, now)
	case chestPhaseSettle:
		if err := c.holdChestRoute(deps, w); err != nil {
			return true, stepResult{failed: true, reason: err.Error()}
		}
		return true, c.tickChestSettle(deps, w)
	case chestPhaseClick:
		if err := c.holdChestRoute(deps, w); err != nil {
			return true, stepResult{failed: true, reason: err.Error()}
		}
		return true, c.tickChestClick(deps, w, now)
	}

	target, ok := selectChestOperateTarget(w.Player.Position, w.Objects, c.chest.skipped, c.chest.clusterChest, mode)
	if !ok {
		if c.chest.clusterActive {
			if err := c.holdChestRoute(deps, w); err != nil {
				return true, stepResult{failed: true, reason: err.Error()}
			}
			c.finishChestCluster()
			return true, stepResult{}
		}
		return false, stepResult{}
	}
	if err := c.holdChestRoute(deps, w); err != nil {
		return true, stepResult{failed: true, reason: err.Error()}
	}
	return true, c.beginChestClick(deps, w, now, target)
}

func (c *runPipeline) holdChestRoute(deps pipelineChestDeps, w world.State) error {
	if deps.Route == nil {
		return nil
	}
	if err := deps.Route.Hold(w); err != nil {
		return errRouteHoldFailed{}
	}
	return nil
}

type errRouteHoldFailed struct{}

func (errRouteHoldFailed) Error() string { return string(RouteThreatReasonStateInvalid) }

func (c *runPipeline) beginChestClick(deps pipelineChestDeps, w world.State, now time.Time, target world.Object) stepResult {
	if deps.Chest == nil {
		return stepResult{failed: true, reason: "chest_not_wired"}
	}
	c.chest.pin = target
	c.chest.clusterActive = true
	if target.Kind == world.ObjectKindSuperChest {
		c.chest.clusterChest = target
	}
	c.chest.phase = chestPhaseClick
	c.chest.settleTicks = 0
	distance := world.Distance(w.Player.Position, target.Position)
	if distance > c.chestOperateDistance(deps) {
		return c.tickChestApproach(deps, w, now, target)
	}
	c.chest.approachAttempts = 0
	return c.tickChestClick(deps, w, now)
}

// chestOperateDistance is the distance at which the wired chest operator can
// open a target without an approach. Sorceress Telekinesis raises it; every
// other loadout keeps the walking click range.
func (c *runPipeline) chestOperateDistance(deps pipelineChestDeps) float64 {
	if deps.Chest != nil {
		if distance := deps.Chest.OperateRangeTiles(); distance > 0 {
			return distance
		}
	}
	return defaultLootPickupDistance
}

func (c *runPipeline) tickChestApproach(deps pipelineChestDeps, w world.State, now time.Time, target world.Object) stepResult {
	if deps.Combat == nil {
		return stepResult{failed: true, reason: "combat_not_wired"}
	}
	operateDistance := c.chestOperateDistance(deps)
	distance := world.Distance(w.Player.Position, target.Position)
	if distance <= operateDistance && !c.chest.closeIn {
		c.chest.approachAttempts = 0
		return c.tickChestClick(deps, w, now)
	}
	if c.chest.approachAttempts >= chestApproachMaxAttempts {
		return c.abandonChest(deps, target, "chest_approach_exhausted")
	}
	if !lootRepositionReady(now, w.At, c.chest.approachAt, c.chest.approachSnapshot) {
		return stepResult{}
	}
	// Der Landepunkt bleibt vor der Truhe: deren eigene Kachel ist blockiert,
	// ein Teleport dorthin bewegt den Charakter nicht. Nach dem Sprung wird der
	// Operate erneut versucht, damit eine Darstellungsgrenze (Screen-Rand, HUD
	// oder ein aus der Ferne zu kleines Sprite) nicht als endgültiger
	// Fehlschlag endet.
	c.chest.closeIn = false
	sent, err := deps.Combat.TeleportToward(now, w.Player, target.Position, chestApproachStopTiles)
	if err != nil {
		return stepResult{failed: true, reason: "chest_approach_failed"}
	}
	if sent {
		c.chest.approachAttempts++
		c.chest.approachAt = now
		c.chest.approachSnapshot = w.At
	}
	return stepResult{}
}

func (c *runPipeline) tickChestClick(deps pipelineChestDeps, w world.State, now time.Time) stepResult {
	if deps.Chest == nil {
		return stepResult{failed: true, reason: "chest_not_wired"}
	}
	fresh, ok := objectByUnitID(w.Objects, c.chest.pin.UnitID)
	if !ok {
		return c.abandonChest(deps, c.chest.pin, "chest_unit_lost")
	}
	c.chest.pin = fresh
	operateDistance := c.chestOperateDistance(deps)
	if world.Distance(w.Player.Position, fresh.Position) > operateDistance {
		return c.tickChestApproach(deps, w, now, fresh)
	}
	result := deps.Chest.Tick(w, fresh, operateDistance)
	if result.BlockerUnitID != 0 {
		c.chest.blockerUnitID = result.BlockerUnitID
	}
	switch result.Status {
	case ChestOperatePending:
		return stepResult{}
	case ChestOperateClicked:
		c.chest.clicksOnPin++
		c.chest.keysAtClick = inventoryKeyCount(w)
		c.chest.groundAtClick = groundItemIDs(w)
		c.chest.settleTicks = 0
		c.chest.phase = chestPhaseSettle
		deps.Chest.Reset()
		return stepResult{}
	case ChestOperateTooFar:
		if result.Reason == ChestProjectionFailedReason {
			c.chest.closeIn = true
		}
		return c.tickChestApproach(deps, w, now, fresh)
	case ChestOperateHoverNotFound:
		if c.startChestBlockerRecovery(deps, w, now, fresh) {
			return stepResult{}
		}
		// Nach einem bestätigten Klick bedeutet ein Hover-Miss, dass der Körper
		// nicht mehr anklickbar ist: Der Kasten ist geöffnet, hat aber keine
		// Beute und keinen lesbaren Mode geliefert. Ein weiterer Anker-Sweep
		// plus Annäherung ändert daran nichts und kostet mehrere Sekunden.
		if c.chest.clicksOnPin > 0 {
			return c.completeUnconfirmedOpen(deps, fresh, "chest_hover_after_click")
		}
		// Aus der Telekinese-Reichweite ist das Truhen-Sprite klein; ein
		// Hover-Miss dort beweist kein unklickbares Objekt. Einmal näher
		// heranfliegen und erneut tippen, statt die Truhe endgültig zu
		// überspringen. Erst die walking click range beendet den Versuch.
		if c.chest.approachAttempts < chestApproachMaxAttempts &&
			world.Distance(w.Player.Position, fresh.Position) > chestHoverCloseTiles {
			c.chest.closeIn = true
			return c.tickChestApproach(deps, w, now, fresh)
		}
		return c.abandonChest(deps, fresh, "chest_hover_not_found")
	case ChestOperateFailed:
		skipped := c.abandonChest(deps, fresh, "chest_hover_not_found")
		if result.Reason != "" {
			return stepResult{failed: true, reason: result.Reason}
		}
		return skipped
	default:
		return stepResult{failed: true, reason: "chest_operate_failed"}
	}
}

func (c *runPipeline) startChestBlockerRecovery(deps pipelineChestDeps, w world.State, now time.Time, object world.Object) bool {
	if c.chest.blockerUnitID == 0 || object.UnitID == 0 || c.chest.clearAttempted[object.UnitID] {
		return false
	}
	c.chest.pin = object
	blocker, found := c.findChestBlockerTarget(w)
	if !found {
		return false
	}
	if c.chest.clearAttempted == nil {
		c.chest.clearAttempted = make(map[uint32]bool)
	}
	c.chest.clearAttempted[object.UnitID] = true
	if c.chest.clearResume == "" {
		c.chest.clearResume = chestPhaseClick
	}
	if c.effectiveDefinition().EvadeChestBlockers {
		c.startChestEvade(deps, blocker)
		return true
	}
	if deps.RouteClear == nil {
		return false
	}
	c.chest.phase = chestPhaseClearBlocker
	c.chest.clear.start(object.Position, c.chest.blockerUnitID, now)
	if deps.Chest != nil {
		deps.Chest.Reset()
	}
	return true
}

// startChestEvade beginnt die Ausweichphase für Läufe, die nicht kämpfen
// dürfen. Der Teleport-Auftrag bleibt auch ohne echten Teleport-Skill ein
// begrenzter Bewegungsschritt; Kampfinput entsteht nie.
func (c *runPipeline) startChestEvade(deps pipelineChestDeps, blocker world.Monster) {
	c.chest.blockerUnitID = blocker.UnitID
	c.chest.evadeSent = false
	c.chest.evadeAttempts = 0
	c.chest.evadeAt = time.Time{}
	c.chest.evadeSnapshot = time.Time{}
	c.chest.phase = chestPhaseEvadeBlocker
	if deps.Chest != nil {
		deps.Chest.Reset()
	}
}

func (c *runPipeline) startChestLootBlockerClear(deps pipelineChestDeps, w world.State, now time.Time, target LootTarget) bool {
	// Require a current monster hover so a leftover chest blocker ID cannot
	// start combat after an unrelated pickup miss.
	if target.UnitID == 0 || !w.Hover.IsHovered || w.Hover.UnitType != world.HoverUnitTypeMonster {
		return false
	}
	c.chest.blockerUnitID = w.Hover.UnitID
	c.chest.clearResume = chestPhasePickup
	object := world.Object{UnitID: target.UnitID, Position: target.Position, Name: target.Name}
	if c.startChestBlockerRecovery(deps, w, now, object) {
		return true
	}
	c.chest.clearResume = ""
	return false
}

// startLootThreatClear bekämpft einmalig den Gegner, der einen Pickup
// blockiert. Der Monster-Guard lehnt den Klick vor dem ersten Versuch ab;
// ohne eigenen Clear bleibt eine bewachte Rune dauerhaft liegen. Der Clear
// hängt an der Beute-Position, ist über [localThreatClear] begrenzt und läuft
// einmal pro Gegenstand, damit aus dem Pickup kein offener Routenkampf wird.
// Läufe mit `EvadeChestBlockers` umgehen damit nur den Truhen-Klick, nicht die
// Beute.
func (c *runPipeline) startLootThreatClear(deps pipelineChestDeps, w world.State, now time.Time, target LootTarget) bool {
	if deps.RouteClear == nil || target.UnitID == 0 {
		return false
	}
	if c.chest.clearAttempted == nil {
		c.chest.clearAttempted = make(map[uint32]bool)
	}
	if c.chest.clearAttempted[target.UnitID] {
		return false
	}
	preferred := uint32(0)
	if w.Hover.IsHovered && w.Hover.UnitType == world.HoverUnitTypeMonster {
		preferred = w.Hover.UnitID
	}
	blocker, found := selectLocalThreat(w, target.Position, preferred, chestBlockerRadiusTiles)
	if !found {
		return false
	}
	c.chest.clearAttempted[target.UnitID] = true
	c.chest.blockerUnitID = blocker.UnitID
	c.chest.clearResume = chestPhasePickup
	// Der Pin trägt hier die Beute-UnitID, damit [finishChestBlockerClear] den
	// Gegenstand aus der Skip-Liste des Loot-Adapters freigibt. Er zeigt auf
	// eine Bodenkachel, nicht auf ein Objekt; der Clear überspringt die
	// Objektsuche deshalb für `clearResume == chestPhasePickup`.
	c.chest.pin = world.Object{UnitID: target.UnitID, Position: target.Position, Name: target.Name}
	c.chest.phase = chestPhaseClearBlocker
	c.chest.clear.start(target.Position, blocker.UnitID, now)
	if deps.Chest != nil {
		deps.Chest.Reset()
	}
	return true
}

func (c *runPipeline) tickChestBlockerClear(ctx context.Context, deps pipelineChestDeps, w world.State, now time.Time) stepResult {
	if deps.RouteClear == nil {
		return stepResult{failed: true, reason: "combat_not_wired"}
	}
	if !w.Valid || w.Phase != world.GamePhaseInGame {
		return stepResult{}
	}
	if w.Area.ID != c.effectiveDefinition().RouteTerminalArea {
		c.stopChestBlockerClear(deps)
		return stepResult{failed: true, reason: string(RunReasonUnexpectedArea)}
	}
	// A loot pin is a ground item UnitID; looking it up in Objects would
	// abort the clear before Blessed Hammer runs.
	if c.chest.clearResume != chestPhasePickup {
		fresh, found := objectByUnitID(w.Objects, c.chest.pin.UnitID)
		if !found {
			c.stopChestBlockerClear(deps)
			return c.abandonChest(deps, c.chest.pin, "chest_unit_lost")
		}
		c.chest.pin = fresh
	}
	result := c.chest.clear.tick(ctx, deps.RouteClear, w, now, string(c.effectiveDefinition().ID), c.core.combat.Profile)
	if result.outcome == localThreatClearFailed {
		c.stopChestBlockerClear(deps)
		return stepResult{failed: true, reason: result.reason}
	}
	if result.outcome == localThreatClearCleared || result.outcome == localThreatClearExhausted {
		c.finishChestBlockerClear(deps)
	}
	return stepResult{}
}

// tickChestEvadeBlocker flieht aus dem Blocker-Radius, statt ihn zu
// bekämpfen. Ein gesendeter Sprung beendet die Phase sofort; ein gedrosselter
// oder fehlender Teleport verbraucht den Versuch nicht. Nach dem Budget wird
// ohne Ausweichsprung weitergezogen, damit der Sweep nie in einer
// Monstergruppe stehen bleibt.
func (c *runPipeline) tickChestEvadeBlocker(deps pipelineChestDeps, w world.State, now time.Time) stepResult {
	if !w.Valid || w.Phase != world.GamePhaseInGame {
		return stepResult{}
	}
	if w.Area.ID != c.effectiveDefinition().RouteTerminalArea {
		return c.finishChestEvade(deps, string(RunReasonUnexpectedArea))
	}
	if c.chest.evadeSent || c.chest.evadeAttempts >= chestEvadeMaxAttempts || deps.Combat == nil {
		return c.finishChestEvade(deps, "")
	}
	blocker, found := c.findChestBlockerTarget(w)
	if !found {
		return c.finishChestEvade(deps, "")
	}
	if !lootRepositionReady(now, w.At, c.chest.evadeAt, c.chest.evadeSnapshot) {
		return stepResult{}
	}
	sent, err := deps.Combat.TeleportToward(now, w.Player, chestRetreatPosition(w.Player.Position, blocker.Position), 0)
	if err != nil {
		return c.finishChestEvade(deps, "chest_evade_failed")
	}
	if sent {
		c.chest.evadeSent = true
		c.chest.evadeAttempts++
		c.chest.evadeAt = now
		c.chest.evadeSnapshot = w.At
	}
	return stepResult{}
}

// finishChestEvade beendet die Ausweichphase. Ein blockierter Klick lässt den
// Gegenstand endgültig aus; ein blockierter Pickup setzt den Sweep fort, ohne
// denselben Gegenstand erneut zu erzwingen.
func (c *runPipeline) finishChestEvade(deps pipelineChestDeps, failReason string) stepResult {
	resume := c.chest.clearResume
	pin := c.chest.pin
	c.chest.evadeSent = false
	c.chest.evadeAttempts = 0
	c.chest.evadeAt = time.Time{}
	c.chest.evadeSnapshot = time.Time{}
	c.chest.blockerUnitID = 0
	c.chest.clearResume = ""
	if failReason != "" {
		return stepResult{failed: true, reason: failReason}
	}
	if resume == chestPhasePickup {
		c.chest.phase = chestPhasePickup
		c.loot.lootPickupActive = false
		c.resetLootApproach()
		if deps.Chest != nil {
			deps.Chest.Reset()
		}
		return stepResult{}
	}
	return c.abandonChest(deps, pin, "chest_blocker_evaded")
}

// chestRetreatPosition liefert einen Landepunkt weg vom Blocker. Ohne
// Richtung (gleiche Kachel) geht es nach Osten.
func chestRetreatPosition(player, blocker world.Position) world.Position {
	dx := float64(player.X) - float64(blocker.X)
	dy := float64(player.Y) - float64(blocker.Y)
	length := math.Hypot(dx, dy)
	if length == 0 {
		dx, dy, length = 1, 0, 1
	}
	return world.Position{
		X: uint32(math.Max(0, math.Round(float64(player.X)+dx/length*chestEvadeDistanceTiles))),
		Y: uint32(math.Max(0, math.Round(float64(player.Y)+dy/length*chestEvadeDistanceTiles))),
	}
}

func (c *runPipeline) findChestBlockerTarget(w world.State) (world.Monster, bool) {
	// Hover may name a merc or corpse that is not in the hostile list. Prefer
	// that UnitID when it is a living hostile in range; otherwise the nearest
	// living monster within [chestBlockerRadiusTiles] of the pinned object.
	return selectLocalThreat(w, c.chest.pin.Position, c.chest.blockerUnitID, chestBlockerRadiusTiles)
}

func (c *runPipeline) finishChestBlockerClear(deps pipelineChestDeps) {
	resume := c.chest.clearResume
	itemID := c.chest.pin.UnitID
	c.stopChestBlockerClear(deps)
	if resume == chestPhasePickup {
		c.chest.phase = chestPhasePickup
		c.loot.lootPickupActive = false
		c.clearLootRecoveryPending()
		c.resetLootApproach()
		if deps.Loot != nil && itemID != 0 {
			deps.Loot.ClearSkippedPickup(itemID)
		}
	} else {
		c.chest.phase = chestPhaseClick
	}
	if deps.Chest != nil {
		deps.Chest.Reset()
	}
}

func (c *runPipeline) stopChestBlockerClear(deps pipelineChestDeps) {
	c.chest.clear.reset(deps.RouteClear)
	c.resetChestBlockerState()
}

func (c *runPipeline) tickChestSettle(deps pipelineChestDeps, w world.State) stepResult {
	c.chest.settleTicks++
	if c.chest.settleTicks < dropStableTicks {
		return stepResult{}
	}
	fresh, ok := objectByUnitID(w.Objects, c.chest.pin.UnitID)
	if ok {
		c.chest.pin = fresh
	}
	opened := objectIsOpened(c.chest.pin) || dropEvidenceNear(w, c.chest.pin, c.chest.groundAtClick)
	if opened {
		return c.completeChestOpen(deps, c.chest.pin)
	}
	if !c.chest.pin.ModeKnown {
		return c.completeUnknownModeAttempt(deps, c.chest.pin)
	}
	keysNow := inventoryKeyCount(w)
	if c.chest.pin.Kind == world.ObjectKindSuperChest && c.chest.keysAtClick == 0 {
		return c.abandonChest(deps, c.chest.pin, "chest_locked_no_key")
	}
	if keysNow < c.chest.keysAtClick {
		return c.completeChestOpen(deps, c.chest.pin)
	}
	if c.chest.clicksOnPin < 2 && c.chest.pin.ModeKnown {
		c.chest.phase = chestPhaseClick
		c.chest.settleTicks = 0
		if deps.Chest != nil {
			deps.Chest.Reset()
		}
		return stepResult{}
	}
	return c.abandonChest(deps, c.chest.pin, "chest_open_unconfirmed")
}

// chestLootInRange meldet, ob ein Bodenkandidat zur Beute des zuletzt
// geöffneten Objekts gehört. Ohne Anker (noch nichts geöffnet) bleibt die
// Suche unverändert unbegrenzt.
func (c *runPipeline) chestLootInRange(target LootTarget) bool {
	if !c.chest.lootAnchorSet {
		return true
	}
	return world.Distance(target.Position, c.chest.lootAnchor) <= chestLootRadiusTiles
}

func (c *runPipeline) tickChestWaitDrops(deps pipelineChestDeps, w world.State, now time.Time) stepResult {
	if !w.Valid || w.Phase != world.GamePhaseInGame {
		c.chest.dropWaitTicks = 0
		return stepResult{}
	}
	c.chest.dropWaitTicks++
	if c.chest.dropWaitTicks < dropStableTicks {
		return stepResult{}
	}
	c.chest.phase = chestPhasePickup
	c.chest.lootNoTargetTicks = 0
	return c.tickChestPickup(deps, w, now)
}

func (c *runPipeline) tickChestPickup(deps pipelineChestDeps, w world.State, now time.Time) stepResult {
	if deps.Loot == nil {
		c.finishChestObjectLoot()
		return stepResult{}
	}
	if c.loot.lootPickupActive {
		return c.tickChestLootPickup(deps, w, now)
	}
	if c.loot.lootRecoveryPending {
		return c.tickLootPickupRecovery(pipelineLootDeps{Combat: deps.Combat, Loot: deps.Loot}, w, now)
	}
	scan := deps.Loot.Scan(w)
	if scan.TelemetryFailed {
		return stepResult{failed: true, reason: "telemetry_failed"}
	}
	if scan.HasTarget && !c.chestLootInRange(scan.NextTarget) {
		// Beute eines Kastens entsteht an dessen Position. Ein Kandidat außerhalb
		// des Umkreises ist Streubeute früherer Kästen und gehört nicht zu diesem
		// Objekt; der Sweep sammelt ihn beim nächsten Kasten oder gar nicht ein.
		scan.HasTarget = false
		scan.NextTarget = LootTarget{}
	}
	if scan.InventoryFull || !scan.HasTarget {
		c.chest.lootNoTargetTicks++
		if scan.InventoryFull || (c.chest.lootNoTargetTicks >= lootNoTargetThreshold(scan) && !c.lootThreatRetryPending()) {
			c.finishChestObjectLoot()
		}
		return stepResult{}
	}
	c.chest.lootNoTargetTicks = 0
	c.loot.lootApproachTarget = scan.NextTarget
	c.loot.lootApproachTargetSet = true
	target := scan.NextTarget
	if world.Distance(w.Player.Position, target.Position) > c.effectiveLootPickupDistance() {
		if deps.Combat == nil {
			return stepResult{failed: true, reason: "combat_not_wired"}
		}
		if world.Distance(w.Player.Position, target.Position) <= lootApproachMaxDistanceTiles &&
			c.loot.lootApproachAttempts < lootRepositionMaxAttempts {
			if !lootRepositionReady(now, w.At, c.loot.lootApproachAt, c.loot.lootApproachSnapshot) {
				return stepResult{}
			}
			sent, err := deps.Combat.TeleportToward(now, w.Player, target.Position, 0)
			if err != nil {
				return stepResult{failed: true, reason: "loot_reposition_failed"}
			}
			if sent {
				c.loot.lootApproachAttempts++
				c.loot.lootApproachAt = now
				c.loot.lootApproachSnapshot = w.At
			}
			return stepResult{}
		}
	}
	if err := deps.Loot.StartPickup(target); err != nil {
		return stepResult{failed: true, reason: "loot_pickup_start_failed"}
	}
	c.loot.lootPickupActive = true
	c.resetLootApproach()
	return c.tickChestLootPickup(deps, w, now)
}

func (c *runPipeline) tickChestLootPickup(deps pipelineChestDeps, w world.State, now time.Time) stepResult {
	if deps.Loot == nil {
		c.loot.lootPickupActive = false
		return stepResult{}
	}
	res := deps.Loot.TickPickup(w, now)
	if !res.Done {
		return stepResult{}
	}
	switch res.Status {
	case LootPickupHoverNotFound, LootPickupFailed:
		// Monster hover on a gem is combat, not distance recovery. A teleport
		// retry would ClearSkippedPickup and burn another 15-probe spiral.
		c.loot.lootPickupActive = false
		c.resetLootApproach()
		if c.startChestLootBlockerClear(deps, w, now, res.Target) {
			return stepResult{}
		}
		return stepResult{}
	case LootPickupTooFar:
		c.loot.lootPickupActive = false
		c.resetLootApproach()
		if c.beginLootPickupRecovery(pipelineLootDeps{Combat: deps.Combat, Loot: deps.Loot}, res.Target, lootApproachMaxDistanceTiles) {
			return stepResult{}
		}
		return stepResult{}
	case LootPickupMonsterNearby:
		// Der Guard greift vor dem ersten Klick; der Adapter sperrt das Ziel
		// danach für den Rest des Schritts. Vor dem erneuten Anbieten wird der
		// bewachende Gegner einmal lokal und begrenzt bekämpft, damit eine
		// Rune nicht dauerhaft unter einer Monstergruppe liegen bleibt.
		c.loot.lootPickupActive = false
		c.resetLootApproach()
		if c.startLootThreatClear(deps, w, now, res.Target) {
			return stepResult{}
		}
		c.deferLootThreatRetry(deps, now, res.Target)
		return stepResult{}
	case LootPickupPickedUp, LootPickupTargetLost, LootPickupTargetUnstable:
		c.loot.lootPickupActive = false
		c.resetLootApproach()
		return stepResult{}
	case LootPickupInputBlocked, LootPickupProjectionFailed, LootPickupInvalidWorld, LootPickupTelemetryFailed:
		return stepResult{failed: true, reason: string(res.Status)}
	default:
		return stepResult{failed: true, reason: "loot_pickup_failed"}
	}
}

// deferLootThreatRetry merkt sich einen Keep-Gegenstand, den der Monster-Guard
// vor dem Klick abgelehnt hat. Nur Keep-Beute bekommt eine Freigabe: ein
// Verkaufsstück ist keinen zweiten Anlauf durch eine Monstergruppe wert.
func (c *runPipeline) deferLootThreatRetry(deps pipelineChestDeps, now time.Time, target LootTarget) {
	if deps.Loot == nil || target.UnitID == 0 || target.PickitAction != pickitActionKeep {
		return
	}
	if c.chest.lootThreatRetries == nil {
		c.chest.lootThreatRetries = make(map[uint32]int)
		c.chest.lootThreatReleaseAt = make(map[uint32]time.Time)
	}
	if c.chest.lootThreatRetries[target.UnitID] >= lootThreatRetryMax {
		return
	}
	c.chest.lootThreatRetries[target.UnitID]++
	c.chest.lootThreatReleaseAt[target.UnitID] = now.Add(lootThreatRetryDelay)
}

// releaseLootThreatRetries gibt fällige Gegenstände aus der Skip-Liste des
// Loot-Adapters frei, damit der nächste Scan sie erneut anbieten kann.
func (c *runPipeline) releaseLootThreatRetries(deps pipelineChestDeps, now time.Time) {
	if deps.Loot == nil || len(c.chest.lootThreatReleaseAt) == 0 {
		return
	}
	for unitID, releaseAt := range c.chest.lootThreatReleaseAt {
		if now.Before(releaseAt) {
			continue
		}
		delete(c.chest.lootThreatReleaseAt, unitID)
		deps.Loot.ClearSkippedPickup(unitID)
	}
}

// lootThreatRetryPending hält die Pickup-Phase offen, solange eine Freigabe
// aussteht. Ohne das Ende der Phase würde der erneute Scan nie stattfinden,
// weil ein gesperrtes Ziel als leere Bodenfläche gilt.
func (c *runPipeline) lootThreatRetryPending() bool {
	return len(c.chest.lootThreatReleaseAt) > 0
}
