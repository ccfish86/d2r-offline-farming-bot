package tasks

import (
	"time"
)

const (
	// RunPhaseTravelEntry selects travel from the Act-1 hub to the definition's entry area.
	RunPhaseTravelEntry = "travel-entry"
	// RunPhasePlayRoute selects travel through the definition's complete bound route.
	RunPhasePlayRoute = "play-route"
	// RunPhaseBoss selects boss acquisition, encounter actions, and combat.
	RunPhaseBoss = "boss"
	// RunPhaseLootAndReturn selects loot, portal return, and stash recovery.
	RunPhaseLootAndReturn = "loot-and-return"
	// RunPhaseRetryReturn selects the input-minimal portal and foreign-town
	// normalization path used before retrying a failed run in a fresh game.
	RunPhaseRetryReturn = "retry-return"
	// RunPhaseStashPersonal selects transfer-free Act-1 personal-stash navigation and opening.
	RunPhaseStashPersonal = "stash-personal"
	// RunPhaseTownReady selects the isolated class-profile Town-ready hook.
	RunPhaseTownReady = "town-ready"

	pipelineStepPrecheck            = "precheck"
	pipelineStepApplyTownProfile    = "town_ready_profile"
	pipelineStepAcquireTownWaypoint = "acquire_town_waypoint"
	pipelineStepTownIntake          = "town_intake"
	pipelineStepOpenWaypoint        = "open_waypoint"
	pipelineStepSelectRunWaypoint   = "select_run_waypoint"
	pipelineStepWaitEntryArea       = "wait_entry_area"
	pipelineStepPlayRoute           = "play_bound_route"
	pipelineStepChestSweep          = "chest_sweep"
	pipelineStepAcquireBoss         = "acquire_boss"
	pipelineStepEngageBoss          = "engage_boss"
	pipelineStepClearNearbyHostiles = "clear_nearby_hostiles"
	pipelineStepRepositionForLoot   = "reposition_for_loot"
	pipelineStepWaitForDrops        = "wait_for_drops"
	pipelineStepScanLoot            = "scan_loot"
	pipelineStepPickLoot            = "pick_loot"
	pipelineStepWaitRecoveryArea    = "wait_recovery_area"
	pipelineStepCastTownPortal      = "cast_town_portal"
	pipelineStepEnterTownPortal     = "enter_town_portal"
	pipelineStepWaitOriginTown      = "wait_origin_town"
	pipelineStepPlayTownEgress      = "play_town_egress"
	pipelineStepOpenOriginWaypoint  = "open_origin_waypoint"
	pipelineStepSelectHubWaypoint   = "select_hub_waypoint"
	pipelineStepWaitHubArea         = "wait_hub_area"
	pipelineStepOpenStash           = "open_personal_stash"
	pipelineStepStashItems          = "stash_items"
	pipelineStepCompactStorage      = "compact_storage"
	pipelineStepCloseStash          = "close_personal_stash"
	pipelineStepPrepareTown         = "prepare_town_handoff"
	pipelineStepComplete            = "complete"

	waypointSelectSettleDelay = 500 * time.Millisecond
	// entryAreaResendAfter ist die Ruhezeit in der Startstadt, nach der
	// wait_entry_area den Ziel-Versand wiederholt. Ein greifender Klick
	// verlässt die Stadt in etwa einer Sekunde.
	entryAreaResendAfter = 6 * time.Second
	// entryAreaReopenDelay trennt den Neuversand vom erneuten Öffnen des
	// Wegpunkts, damit ein spät greifender Versand nicht überklickt wird.
	entryAreaReopenDelay = 3 * time.Second
	// Memory can report the destination area, and even InGame, while the
	// waypoint load fade is still up. Require a settled InGame arrival before
	// field-ready or route input.
	entryAreaArriveSettle    = 3 * time.Second
	entryAreaArriveSnapshots = 3
	dropStableTicks          = 3
	lootNoTargetStableTicks  = 3
	// lootUnverifiedStableTicks is the bounded grace for a scan whose item walk
	// skipped units: such a scan cannot prove an empty floor, yet a persistent
	// truncation must not stall every run, so looting continues after ~1 s.
	lootUnverifiedStableTicks = 10
	postKillLootDistanceTiles = 4
	defaultLootPickupDistance = 8
	// lootApproachMaxDistanceTiles caps post-kill / route loot chase teleports.
	// Beyond this, the candidate is handed to pickup as too_far without yanking
	// the character multiple screens away before town portal.
	lootApproachMaxDistanceTiles        float64 = 20
	lootRepositionRetryDelay                    = 250 * time.Millisecond
	lootRepositionMaxAttempts                   = 3
	routeLootRadiusTiles                float64 = 30
	routeThreatApproachSettle                   = 500 * time.Millisecond
	routeThreatApproachSelectionTimeout         = 2 * time.Second
	// A single incomplete identity/route projection is a read-side flake, not
	// an internal route contract violation. No input is allowed during this
	// grace; sustained unavailability still fails closed.
	routeProgressUnavailableGrace = 2 * time.Second
	// Der Map-Seed-Reader liefert direkt nach einem Arealwechsel für wenige
	// Ticks keinen Wert. Ein unbekannter Seed beweist keine fremde Welt, deshalb
	// wartet der Route-Start ohne Eingabe begrenzt zu; nach der Frist bleibt er
	// fail-closed.
	routeStartSeedGrace = 5 * time.Second
	// Memory exposes integer world positions. A one-tile diagonal input can
	// therefore resolve to a much smaller positive projection onto the sent
	// command vector. Any unambiguous forward component is objective progress;
	// zero, lateral, and backward movement still consume the bounded retry.
	routeThreatApproachProgressEpsilonTiles         = 0.01
	routeThreatApproachMaxFailures                  = 3
	bossApproachSettle                              = 700 * time.Millisecond
	postBossCleanupRadiusTiles              float64 = 18
	nihlathakCleanupRadiusTiles             float64 = 30
	postBossCleanupMaxCasts                         = 20
	nihlathakCleanupMaxCasts                        = 40
	postBossCleanupStableTicks                      = 3
	nihlathakCleanupNoProgressTimeout               = 3 * time.Second
)

func (c *runPipeline) effectiveDefinition() RunDefinition {
	return c.definition
}

func (c *runPipeline) handlesResources(step string) bool {
	if c.phase == RunPhaseRetryReturn && c.ret.destinationPhase == portalDestinationClear {
		return true
	}
	return step == pipelineStepPlayRoute &&
		c.core.routeCombat.Enabled &&
		c.definition.HasCapability(RunCapabilityRouteClear)
}

func (c *runPipeline) firstStep() string {
	return pipelineStepPrecheck
}

// nextSharedPortalReturn returns the successor inside the shared town-portal
// subsequence. Branch points after wait_origin_town stay in nextStep.
func nextSharedPortalReturn(current string) string {
	switch current {
	case pipelineStepCastTownPortal:
		return pipelineStepEnterTownPortal
	case pipelineStepEnterTownPortal:
		return pipelineStepWaitOriginTown
	default:
		return ""
	}
}

// nextSharedWaypointTravel returns the successor inside the shared Act-1
// waypoint subsequence. precheck and wait_entry_area stay phase-specific.
func nextSharedWaypointTravel(current string) string {
	switch current {
	case pipelineStepAcquireTownWaypoint:
		return pipelineStepOpenWaypoint
	case pipelineStepOpenWaypoint:
		return pipelineStepSelectRunWaypoint
	case pipelineStepSelectRunWaypoint:
		return pipelineStepWaitEntryArea
	default:
		return ""
	}
}

// nextSharedStash returns the successor inside the shared personal-stash
// subsequence. close_personal_stash stays a phase-specific branch.
func nextSharedStash(current string) string {
	switch current {
	case pipelineStepOpenStash:
		return pipelineStepStashItems
	case pipelineStepStashItems:
		return pipelineStepCloseStash
	default:
		return ""
	}
}

// shouldClearNearbyAfterBoss reports whether the current profile should run
// the definition's post-boss cleanup. Hammerdin skips it: Blessed Hammer is
// an AOE and already clears most nearby hostiles during the engage.
func (c *runPipeline) shouldClearNearbyAfterBoss() bool {
	return c.effectiveDefinition().ClearNearbyAfterBoss && !c.hammerdinBossCombat()
}

// townReturnStep ends the loot phase. Ein letzter Queue-Eintrag mit fremder
// Heimatstadt endet direkt im Gebiet: Der Supervisor verlässt das Spiel
// ohnehin, das nächste Spiel beginnt in einer Stadt, und ein solcher Lauf
// erreicht den Akt-1-Town-Handoff nie (sein [pipelineStepWaitOriginTown]
// schließt bereits ab). Akt-1-Läufe behalten das Portal, damit der Handoff
// Tränke und Schriftrollen für das folgende Spiel nachkauft.
func (c *runPipeline) townReturnStep() string {
	if c.core.skipTownReturn && foreignTownOrigin(c.effectiveDefinition().ReturnOrigin) {
		return pipelineStepComplete
	}
	return pipelineStepCastTownPortal
}

func (c *runPipeline) nextStep(current string) string {
	// Only a confirmed full Keep-target adds this bounded detour. Successful
	// compaction returns to the ordinary stash scan, whose transfer is verified.
	if current == pipelineStepStashItems && c.ret.pendingCompaction != nil {
		return pipelineStepCompactStorage
	}
	if current == pipelineStepCompactStorage {
		return pipelineStepStashItems
	}
	if c.phase == RunPhaseTownReady {
		switch current {
		case pipelineStepPrecheck:
			return pipelineStepApplyTownProfile
		case pipelineStepApplyTownProfile:
			return pipelineStepComplete
		case pipelineStepComplete:
			return ""
		default:
			return ""
		}
	}
	if c.phase == RunPhaseStashPersonal {
		switch current {
		case pipelineStepPrecheck:
			return pipelineStepOpenStash
		case pipelineStepOpenStash, pipelineStepStashItems:
			return nextSharedStash(current)
		case pipelineStepCloseStash:
			return pipelineStepComplete
		case pipelineStepComplete:
			return ""
		default:
			return ""
		}
	}
	if c.phase == RunPhaseBoss {
		if c.definition.HasCapability(RunCapabilityChestSweep) {
			switch current {
			case pipelineStepPrecheck:
				return pipelineStepChestSweep
			case pipelineStepChestSweep, pipelineStepComplete:
				return ""
			default:
				return ""
			}
		}
		switch current {
		case pipelineStepPrecheck:
			return pipelineStepAcquireBoss
		case pipelineStepAcquireBoss:
			return pipelineStepEngageBoss
		case pipelineStepEngageBoss:
			return ""
		default:
			return ""
		}
	}
	if c.phase == RunPhaseLootAndReturn {
		switch current {
		case pipelineStepPrecheck:
			return pipelineStepWaitForDrops
		case pipelineStepWaitForDrops:
			return pipelineStepScanLoot
		case pipelineStepScanLoot:
			if c.loot.lootScanHasTarget {
				return pipelineStepPickLoot
			}
			return c.townReturnStep()
		case pipelineStepPickLoot:
			return c.townReturnStep()
		case pipelineStepCastTownPortal, pipelineStepEnterTownPortal:
			return nextSharedPortalReturn(current)
		case pipelineStepWaitOriginTown:
			// Ein Lauf mit fremder Heimatstadt endet dort. Die frühere
			// Waypoint-Reise nach Akt 1 diente nur der dortigen Versorgung;
			// Auftanken und Einlagern übernimmt der nächste Start in der
			// Heimatstadt selbst.
			return pipelineStepComplete
		case pipelineStepWaitHubArea:
			return pipelineStepComplete
		case pipelineStepOpenStash, pipelineStepStashItems:
			return nextSharedStash(current)
		case pipelineStepCloseStash:
			return pipelineStepComplete
		case pipelineStepComplete:
			return ""
		default:
			return ""
		}
	}
	if c.phase == RunPhaseRetryReturn {
		switch current {
		case pipelineStepPrecheck:
			return pipelineStepWaitRecoveryArea
		case pipelineStepWaitRecoveryArea:
			return pipelineStepCastTownPortal
		case pipelineStepCastTownPortal, pipelineStepEnterTownPortal:
			return nextSharedPortalReturn(current)
		case pipelineStepWaitOriginTown:
			return pipelineStepComplete
		case pipelineStepWaitHubArea:
			return pipelineStepComplete
		case pipelineStepComplete:
			return ""
		default:
			return ""
		}
	}
	if c.isTravelPhase() {
		switch current {
		case pipelineStepPrecheck:
			if c.travel.resumeAfterPrecheckSet {
				return c.travel.resumeAfterPrecheck
			}
			return pipelineStepAcquireTownWaypoint
		case pipelineStepAcquireTownWaypoint:
			// Auch eine Reisephase kann in Akt 3 starten; die Startidentifikation
			// läuft dort einmalig vor dem Wegpunkt.
			if c.travel.intakePending {
				c.travel.intakePending = false
				return pipelineStepTownIntake
			}
			return nextSharedWaypointTravel(current)
		case pipelineStepTownIntake:
			return nextSharedWaypointTravel(pipelineStepOpenWaypoint)
		case pipelineStepOpenWaypoint, pipelineStepSelectRunWaypoint:
			return nextSharedWaypointTravel(current)
		case pipelineStepWaitEntryArea:
			if c.phase == RunPhasePlayRoute {
				return pipelineStepPlayRoute
			}
			return ""
		case pipelineStepPlayRoute:
			return ""
		default:
			return ""
		}
	}
	switch current {
	case pipelineStepPrecheck:
		// Loot aus dem vorherigen Lauf liegt noch im Inventar. Erst die Truhe
		// leeren, dann zum Wegpunkt — so bleibt der Start trotzdem lokal. In
		// Akt 2–5 dreht [pipelineTravelState.stashAfterAcquire] die Reihenfolge.
		if c.travel.stashBeforeTravel && !c.travel.stashAfterAcquire {
			return pipelineStepOpenStash
		}
		return pipelineStepAcquireTownWaypoint
	case pipelineStepAcquireTownWaypoint:
		// Der Wegpunkt-Weg lädt den Stadtteil mit der Truhe. Erst danach kennt
		// das World Model das Stash-Objekt. In Akt 3 identifiziert der Lauf
		// vorher das getragene Inventar am nahen Cain (gesetzt von
		// [runPipeline.armTownIntake]), damit frische Keep-Funde im selben
		// Start eingelagert werden.
		if c.travel.intakePending {
			c.travel.intakePending = false
			return pipelineStepTownIntake
		}
		if c.travel.stashAfterAcquire {
			return pipelineStepOpenStash
		}
		return nextSharedWaypointTravel(current)
	case pipelineStepTownIntake:
		if c.travel.stashAfterAcquire {
			return pipelineStepOpenStash
		}
		return pipelineStepOpenWaypoint
	case pipelineStepOpenWaypoint, pipelineStepSelectRunWaypoint:
		return nextSharedWaypointTravel(current)
	case pipelineStepWaitEntryArea:
		return pipelineStepPlayRoute
	case pipelineStepPlayRoute:
		if c.definition.HasCapability(RunCapabilityChestSweep) {
			return pipelineStepChestSweep
		}
		return pipelineStepAcquireBoss
	case pipelineStepChestSweep:
		return pipelineStepWaitForDrops
	case pipelineStepAcquireBoss:
		if c.boss.bossKillEmitted {
			if c.shouldClearNearbyAfterBoss() {
				return pipelineStepClearNearbyHostiles
			}
			return pipelineStepRepositionForLoot
		}
		return pipelineStepEngageBoss
	case pipelineStepEngageBoss:
		if c.shouldClearNearbyAfterBoss() {
			return pipelineStepClearNearbyHostiles
		}

		return pipelineStepRepositionForLoot
	case pipelineStepRepositionForLoot:
		return pipelineStepWaitForDrops
	case pipelineStepClearNearbyHostiles:
		return pipelineStepRepositionForLoot
	case pipelineStepWaitForDrops:
		return pipelineStepScanLoot
	case pipelineStepScanLoot:
		if c.loot.lootScanHasTarget {
			return pipelineStepPickLoot
		}
		return c.townReturnStep()
	case pipelineStepPickLoot:
		return c.townReturnStep()
	case pipelineStepCastTownPortal, pipelineStepEnterTownPortal:
		return nextSharedPortalReturn(current)
	case pipelineStepWaitOriginTown:
		if foreignTownOrigin(c.effectiveDefinition().ReturnOrigin) {
			return pipelineStepComplete
		}
		return pipelineStepPrepareTown
	case pipelineStepWaitHubArea:
		return pipelineStepPrepareTown
	case pipelineStepOpenStash, pipelineStepStashItems:
		return nextSharedStash(current)
	case pipelineStepCloseStash:
		if c.travel.stashBeforeTravel {
			c.travel.stashBeforeTravel = false
			if c.travel.stashAfterAcquire {
				// Der Wegpunkt ist bereits erreicht; nur noch öffnen.
				c.travel.stashAfterAcquire = false
				return pipelineStepOpenWaypoint
			}
			return pipelineStepAcquireTownWaypoint
		}
		return pipelineStepPrepareTown
	case pipelineStepPrepareTown:
		return pipelineStepComplete
	case pipelineStepComplete:
		return ""
	default:
		return ""
	}
}

func (c *runPipeline) usesTickTimeout(step string) bool {
	// Compaction owns its finite active-time budget; the ordinary wall-clock
	// step timeout must not expire during a paused 77-recipe batch.
	return step == pipelineStepPlayRoute || step == pipelineStepCompactStorage
}

func (c *runPipeline) timeoutReason(step string) string {
	if step == pipelineStepWaitRecoveryArea {
		return "retry_return_area_unstable"
	}
	if step == pipelineStepTownIntake {
		return "town_intake_timeout"
	}
	if step == pipelineStepWaitEntryArea || step == pipelineStepWaitHubArea {
		return string(RunReasonWaypointDestinationTimeout)
	}
	if step == pipelineStepWaitOriginTown {
		return string(RunReasonTownPortalDestinationTimeout)
	}
	return string(RunReasonStepTimeout)
}

func (c *runPipeline) allowsNonInputTick(step string) bool {
	if step == pipelineStepCompactStorage {
		return true
	}
	if c.phase == RunPhaseRetryReturn && step == pipelineStepWaitRecoveryArea {
		return true
	}
	if step == pipelineStepWaitOriginTown && (c.phase == "" || c.phase == RunPhaseLootAndReturn || c.phase == RunPhaseRetryReturn) {
		return true
	}
	return (c.isTravelPhase() || c.phase == "") && (step == pipelineStepWaitEntryArea || step == pipelineStepPlayRoute)
}

func (c *runPipeline) isTravelPhase() bool {
	return c.phase == RunPhaseTravelEntry || c.phase == RunPhasePlayRoute
}
