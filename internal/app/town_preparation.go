package app

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/loot"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// akaraApproachTimeout bounds the force-move that closes a visible Akara
	// who has wandered past the click gate after the recorded edge arrived.
	akaraApproachTimeout = 8 * time.Second
	// akaraNotInSnapshotReason means the handoff snapshot has no live Akara,
	// so there is no position to walk toward.
	akaraNotInSnapshotReason = "akara_not_in_snapshot"
	// akaraApproachFailedReason means the follow-up walk toward a visible
	// Akara timed out, stuck, or could not send input.
	akaraApproachFailedReason = "akara_approach_failed"
)

// townPreparationController is the shared input surface required by graph
// walking and gated shop actions; Status keeps pause/stop outside Town policy.
type townPreparationController interface {
	pathing.InputDriver
	town.ShopInput
	Status() input.Status
}

// townPreparationAdapter has two deliberately narrow modes. Initial run setup
// uses the layout-bound Stash-to-Waypoint path and, for Cow only, a one-shot
// Cain/Akara trash dump when recipe space is already missing. Post-run
// preparation may additionally create and execute a demand-driven service plan.
type townPreparationAdapter struct {
	log                   *slog.Logger
	driver                pathing.InputDriver
	controller            townPreparationController
	pathCfg               pathing.Config
	graph                 town.ServiceGraph
	directory             string
	thresholds            town.Thresholds
	traversals            []town.Traversal
	index                 int
	walker                *pathing.TownWalker
	started               bool
	done                  bool
	layout                string
	layoutOrigin          world.Position
	layoutPin             *townLayoutPin
	townCfg               town.Config
	profile               config.ProfileResourcesConfig
	telemetry             town.ExecutorTelemetry
	services              bool
	executor              *town.Executor
	handler               *townPreparationStepHandler
	lootFilter            *loot.Filter
	stashConfig           config.LootStashConfig
	nextRunID             string
	startAnchor           town.Anchor
	resolvedStart         town.Anchor
	targetAnchor          town.Anchor
	startedRuns           int
	lastRepairStartedRuns int
	allowIntervalRepair   bool

	layoutSettleSince time.Time
	probeTargets      []world.Position
	probeIdx          int
	probeWalker       *pathing.TownWalker
	// probeEngaged records that the cold-start activation nudge actually started a
	// march. The nudge deliberately drags the character toward the Stash/Waypoint, so
	// once it ran the graph origin must resolve from there instead of replaying the
	// far Town-Portal-to-Waypoint edge from the landing point.
	probeEngaged bool
	// egressTargets/egressIdx/egressWalker drive the post-activation straight march
	// toward the now-visible Waypoint. They are kept separate from the pre-activation
	// probe fields so a leftover Stash-ray never reuses a stale target once the
	// Waypoint is enumerable.
	egressTargets         []world.Position
	egressIdx             int
	egressWalker          *pathing.TownWalker
	akaraApproachStarted  time.Time
	akaraApproachLastMove time.Time
	akaraApproachLastPos  world.Position
	akaraApproachProgress time.Time
}

func (a *townPreparationAdapter) setItemPolicies(filter *loot.Filter, stash config.LootStashConfig) {
	a.lootFilter, a.stashConfig = filter, stash
}

// setStartedRuns updates the session start counter used for interval repair.
// A drop below the latch (new session) clears lastRepairStartedRuns.
func (a *townPreparationAdapter) setStartedRuns(n int) {
	if a == nil {
		return
	}
	if n < a.lastRepairStartedRuns {
		a.lastRepairStartedRuns = 0
	}
	a.startedRuns = n
}

// AllowIntervalRepair enables Charsi interval repair only for post-run handoff.
// Run readiness must keep this false so the shared adapter cannot double-fire.
func (a *townPreparationAdapter) AllowIntervalRepair(allow bool) {
	if a == nil {
		return
	}
	a.allowIntervalRepair = allow
}

// layoutTownWaypointWalker adapts the initial no-service mode to the legacy
// task dependency without reintroducing difficulty-selected Town routes.
type layoutTownWaypointWalker struct{ adapter *townPreparationAdapter }

func (w *layoutTownWaypointWalker) TickAct1Waypoint(ctx context.Context, state world.State) pathing.TownWalkResult {
	if w == nil || w.adapter == nil {
		return pathing.TownWalkResult{Status: pathing.TownWalkRouteMissing, Reason: string(town.ReasonTownLayoutRouteMissing), Done: true}
	}
	// A previous same-game run may already stand at the live Waypoint. Skipping
	// the fresh run's Stash origin then avoids replaying the wrong graph edge.
	// This cold-start fast path must not fire after walking has begun: entering
	// MaxClickDistance mid Force-Move would otherwise open/select the waypoint
	// while the character is still sliding past it.
	if !w.adapter.started {
		if waypoint, ok := state.NearestObject(world.ObjectKindWaypoint); ok &&
			world.Distance(state.Player.Position, waypoint.Position) <= w.adapter.pathCfg.Waypoint.MaxClickDistance &&
			!w.adapter.cowTrashSellNeeded(state) && !w.adapter.townPortalRestockNeeded(state) {
			w.adapter.log.Info("town waypoint handoff reused", "distance", world.Distance(state.Player.Position, waypoint.Position))
			return pathing.TownWalkResult{Status: pathing.TownWalkWaypointVisible, Done: true}
		}
	}
	result := w.adapter.Tick(ctx, state)
	if !result.Done {
		return pathing.TownWalkResult{Status: pathing.TownWalkPending}
	}
	if result.Status == "complete" {
		return pathing.TownWalkResult{Status: pathing.TownWalkWaypointVisible, Done: true}
	}
	return pathing.TownWalkResult{Status: pathing.TownWalkRouteMissing, Reason: result.Reason, Done: true}
}

func (w *layoutTownWaypointWalker) Reset() {
	if w != nil && w.adapter != nil {
		w.adapter.Reset()
	}
}

func newTownPreparationAdapter(log *slog.Logger, controller townPreparationController, pathCfg pathing.Config, cfg *config.Config, runID string, layoutPin *townLayoutPin, telemetry town.ExecutorTelemetry, services bool) (*townPreparationAdapter, error) {
	profileID, err := resolveActiveCombatProfileID(cfg, nil, cfg.Session.Character, "")
	if err != nil {
		return nil, err
	}
	return newTownPreparationAdapterWithProfile(log, controller, pathCfg, cfg, runID, profileID, layoutPin, telemetry, services)
}

func newTownPreparationAdapterWithProfile(log *slog.Logger, controller townPreparationController, pathCfg pathing.Config, cfg *config.Config, runID string, profileID string, layoutPin *townLayoutPin, telemetry town.ExecutorTelemetry, services bool) (*townPreparationAdapter, error) {
	directory := cfg.ResolvePath(cfg.Town.Hub.RoutesDirectory)
	graph, err := town.LoadServiceGraph(filepath.Join(directory, "graph.yaml"))
	if err != nil {
		return nil, fmt.Errorf("load central town graph: %w", err)
	}
	profileCfg, ok := cfg.Profiles[strings.TrimSpace(profileID)]
	if !ok {
		return nil, fmt.Errorf("town preparation combat profile %q is unavailable", profileID)
	}
	profile := profileCfg.Resources
	return &townPreparationAdapter{log: log, driver: controller, controller: controller, pathCfg: pathCfg, graph: graph, directory: directory, thresholds: cfg.Town.Thresholds, layoutPin: layoutPin, townCfg: cfg.Town, profile: profile, telemetry: telemetry, services: services, nextRunID: runID, startAnchor: town.AnchorStash}, nil
}

func (a *townPreparationAdapter) Tick(ctx context.Context, state world.State) tasks.TownPreparationResult {
	if a == nil || a.driver == nil || !state.Valid || state.Area.ID != world.RogueEncampment || state.UI.StashOpen || (!a.started && (state.UI.NPCInteractOpen || state.UI.NPCShopOpen)) {
		return tasks.TownPreparationResult{Status: "failed", Reason: "town_preparation_state_invalid", Done: true}
	}
	if a.done {
		return tasks.TownPreparationResult{Status: "complete", Done: true}
	}
	if a.layoutPin == nil {
		a.layoutPin = &townLayoutPin{}
	}
	fingerprint, layoutReason, _ := a.layoutPin.Resolve(state)
	if layoutReason != "" {
		// Cold start (layout pin not yet established) may briefly see an
		// uninspectable layout right after a portal arrival or fresh attach. Two
		// bounded fail-closed cases are distinguished below; once a pin exists, a
		// real identity or layout change (ReasonTownLayoutMismatch) always fails
		// closed on the outer return.
		if !a.started && layoutReason == town.ReasonTownLayoutUnavailable {
			stashCount := countObjectKind(state, world.ObjectKindPersonalStash)
			waypointCount := countObjectKind(state, world.ObjectKindWaypoint)
			// The engine only instantiates units in cells active around the player, so
			// a town-portal landing can leave the Waypoint just outside the loaded set
			// while the Stash is already visible. Rogue Encampment rolls per game, so
			// the Waypoint direction is not a fixed constant and a short bounded
			// activation nudge walks probe tiles to force the cell to load. Movement
			// only: the full InspectTownLayout and hash gate still must pass before
			// a.start() sends any interaction. Any other gap keeps the passive grace.
			activating := stashCount == 1 && waypointCount == 0
			grace := townLayoutColdStartGrace
			if activating {
				grace = townActivateGrace
			}
			if a.layoutSettleSince.IsZero() {
				a.layoutSettleSince = stateClock(state)
				a.log.Warn("town layout not yet inspectable at cold start, retrying briefly",
					"valid", state.Valid, "phase", state.Phase, "area_id", state.Area.ID,
					"stash_count", stashCount, "waypoint_count", waypointCount,
					"activating", activating, "grace_ms", grace.Milliseconds(),
					"objects", describeLiveObjects(state))
			} else if stateClock(state).Sub(a.layoutSettleSince) > grace {
				a.log.Error("town layout could not be established within cold-start grace",
					"valid", state.Valid, "phase", state.Phase, "area_id", state.Area.ID,
					"stash_count", stashCount, "waypoint_count", waypointCount,
					"probe_step", a.probeIdx)
				return tasks.TownPreparationResult{Status: "failed", Reason: string(town.ReasonTownLayoutUnavailable), Done: true}
			}
			if activating {
				a.tickActivateProbe(ctx, state)
			}
			return tasks.TownPreparationResult{Status: "pending"}
		}
		return tasks.TownPreparationResult{Status: "failed", Reason: string(layoutReason), Done: true}
	}
	if a.layout != "" && a.layout != fingerprint.Hash {
		return tasks.TownPreparationResult{Status: "failed", Reason: string(town.ReasonTownLayoutMismatch), Done: true}
	}
	if !a.started {
		// Freeze the preset and translation origin before planning. Every later
		// tick still revalidates the shared pin before it can send more input.
		a.layout = fingerprint.Hash
		a.layoutOrigin = world.Position{X: fingerprint.StashX, Y: fingerprint.StashY}
		if reason := a.start(state); reason != "" {
			return tasks.TownPreparationResult{Status: "failed", Reason: reason, Done: true}
		}
	}
	// Post-activation straight egress. The cold-start nudge deliberately marched the
	// character toward the Stash and stopped as soon as the Waypoint became enumerable,
	// so the character can still stand just outside click range. A forced landing-portal
	// origin (the candidate-test default) would otherwise replay the far
	// portal→cain→akara→waypoint detour. While the Waypoint is visible but not yet in
	// range, march straight to the live object instead; once it is in range, skip the
	// recorded graph and hand off. This is the operator-requested direct route and only
	// applies to a pure waypoint handoff (no service executor driving its own navigation).
	if a.probeEngaged && a.executor == nil && a.handoffAnchor() == town.AnchorWaypoint {
		if waypoint, ok := state.NearestObject(world.ObjectKindWaypoint); ok {
			if world.Distance(state.Player.Position, waypoint.Position) > a.handoffTolerance(town.AnchorWaypoint) {
				a.tickWaypointEgress(ctx, state, waypoint.Position)
				return tasks.TownPreparationResult{Status: "pending"}
			}
			// In click range after the straight march: bypass the recorded traversals and
			// fall through to the handoff-ready completion below.
			a.index = len(a.traversals)
		}
	}
	if a.executor != nil {
		// Service plans own their navigation inside the handler so graph progress
		// survives the executor's per-step reset boundary.
		status := a.controller.Status()
		result := a.executor.Tick(ctx, state, status.Paused, status.Stopped)
		if result.Done && result.Status == town.InteractionComplete {
			a.done = true
			a.log.Info("central town preparation completed", "anchor", "waypoint", "next_run", a.nextRunID)
			return tasks.TownPreparationResult{Status: "complete", Done: true}
		}
		if result.Done {
			return tasks.TownPreparationResult{Status: "failed", Reason: string(result.Reason), Done: true}
		}
		return tasks.TownPreparationResult{Status: "pending"}
	}
	if a.index >= len(a.traversals) {
		// Finishing route samples is insufficient: the handoff requires the live
		// target anchor to remain visible and within interaction distance.
		// Akara wanders off the recorded tent tile. A visible Akara beyond that
		// distance is walked in here; Cain, Charsi, Kashya, and objects still
		// fail the handoff immediately.
		target := a.handoffAnchor()
		if target == town.AnchorAkara {
			ready, reason := a.tickAkaraApproach(state, a.handoffTolerance(target))
			if reason != "" {
				return tasks.TownPreparationResult{Status: "failed", Reason: reason, Done: true}
			}
			if !ready {
				return tasks.TownPreparationResult{Status: "pending"}
			}
		}
		if !townPreparationHandoffReady(state, target, a.handoffTolerance(target)) {
			reason := "town_anchor_handoff_unconfirmed"
			if target == town.AnchorWaypoint {
				reason = "waypoint_handoff_unconfirmed"
			}
			return tasks.TownPreparationResult{Status: "failed", Reason: reason, Done: true}
		}
		a.done = true
		a.log.Info("central town preparation completed", "anchor", target, "next_run", a.nextRunID)
		return tasks.TownPreparationResult{Status: "complete", Done: true}
	}
	if a.walker == nil {
		traversal := a.traversals[a.index]
		points, err := pathing.LoadLayoutBoundTownRoute(filepath.Join(a.directory, traversal.Edge.Route), traversal.Edge.ID, a.layout, a.layoutOrigin)
		if err != nil {
			a.log.Error("Stadtroute konnte nicht geladen werden", "edge", traversal.Edge.ID, "error", err)
			return tasks.TownPreparationResult{Status: "failed", Reason: string(town.ReasonTownLayoutUnavailable), Done: true}
		}
		if traversal.Reverse {
			reversePositions(points)
		}
		// A portal arrival varies within the portal's interaction radius, so its
		// Memory-confirmed entity is the authoritative external-anchor proof. Other
		// origins retain the stricter first-point check. The walker may safely close
		// the small gap from a confirmed portal arrival to the recorded first point.
		if a.index == 0 && !a.externalStartConfirmed(state, points[0]) {
			return tasks.TownPreparationResult{Status: "failed", Reason: "town_edge_start_unconfirmed", Done: true}
		}
		a.walker = pathing.NewTownRouteWalker(a.log, a.driver, a.pathCfg, points)
		a.log.Info("central town edge started", "edge", traversal.Edge.ID, "index", a.index)
	}
	result := a.walker.TickRoute(ctx, state)
	if !result.Done {
		return tasks.TownPreparationResult{Status: "pending"}
	}
	if result.Status != pathing.TownWalkArrived {
		return tasks.TownPreparationResult{Status: "failed", Reason: result.Reason, Done: true}
	}
	a.log.Info("central town edge completed", "edge", a.traversals[a.index].Edge.ID, "index", a.index)
	a.index++
	a.walker = nil
	return tasks.TownPreparationResult{Status: "pending"}
}

func (a *townPreparationAdapter) handoffTolerance(anchor town.Anchor) float64 {
	if anchor == town.AnchorWaypoint {
		return a.pathCfg.Waypoint.MaxClickDistance
	}
	return townRecordingAnchorDistance
}

func (a *townPreparationAdapter) handoffAnchor() town.Anchor {
	if a.targetAnchor != "" {
		return a.targetAnchor
	}
	return town.AnchorWaypoint
}

func townPreparationHandoffReady(state world.State, anchor town.Anchor, tolerance float64) bool {
	if tolerance <= 0 {
		return false
	}
	position, ok := townRecordingEndpointPosition(anchor, state)
	return ok && world.Distance(state.Player.Position, position) <= tolerance
}

func (a *townPreparationAdapter) planningStartAnchor(state world.State) town.Anchor {
	if live := a.resolveLiveStartAnchor(state); live != "" {
		return live
	}
	if a.startAnchor != "" {
		return a.startAnchor
	}
	return town.AnchorStash
}

// resolveLiveStartAnchor prefers Memory-confirmed Act-1 anchors so queue
// handoffs already standing at the Waypoint (or portal/stash) plan from there
// instead of forcing the configured Stash default.
func (a *townPreparationAdapter) resolveLiveStartAnchor(state world.State) town.Anchor {
	if a == nil {
		return ""
	}
	// A landing Town Portal is normally the authoritative start because the character
	// arrives within its interaction radius. The cold-start activation nudge is the
	// exception: it deliberately marched the character away from that landing toward
	// the Stash/Waypoint, so resolving from the portal would replay the far
	// portal-to-waypoint edge and visibly walk backwards. Skip the portal branch once
	// the nudge engaged and resolve from the Stash or Waypoint the character now stands at.
	if !a.probeEngaged && townObjectArrivalReady(state, world.ObjectKindTownPortal, a.pathCfg.TownPortal.MaxClickDistance) {
		return town.AnchorPortalArrival
	}
	if townObjectArrivalReady(state, world.ObjectKindPersonalStash, a.pathCfg.Waypoint.MaxClickDistance) {
		return town.AnchorStash
	}
	if townObjectArrivalReady(state, world.ObjectKindWaypoint, a.pathCfg.Waypoint.MaxClickDistance) {
		return town.AnchorWaypoint
	}
	return ""
}

func (a *townPreparationAdapter) effectiveStartAnchor() town.Anchor {
	if a != nil && a.resolvedStart != "" {
		return a.resolvedStart
	}
	if a != nil && a.startAnchor != "" {
		return a.startAnchor
	}
	return town.AnchorStash
}

func (a *townPreparationAdapter) externalStartConfirmed(state world.State, firstPoint world.Position) bool {
	switch a.effectiveStartAnchor() {
	case town.AnchorPortalArrival:
		return townObjectArrivalReady(state, world.ObjectKindTownPortal, a.pathCfg.TownPortal.MaxClickDistance)
	case town.AnchorStash:
		// Post-run personal-stash transfer leaves the character within stash click
		// range, not necessarily on the recorded first walk sample of stash→*.
		return townObjectArrivalReady(state, world.ObjectKindPersonalStash, a.pathCfg.Waypoint.MaxClickDistance)
	case town.AnchorWaypoint:
		return townObjectArrivalReady(state, world.ObjectKindWaypoint, a.pathCfg.Waypoint.MaxClickDistance)
	default:
		return world.Distance(state.Player.Position, firstPoint) <= a.pathCfg.TownWalk.ArrivalDistance
	}
}

func townObjectArrivalReady(state world.State, kind world.ObjectKind, tolerance float64) bool {
	if !state.Valid || state.Phase != world.GamePhaseInGame || !state.Area.ID.IsTown() || tolerance <= 0 {
		return false
	}
	object, visible := state.NearestObject(kind)
	return visible && world.Distance(state.Player.Position, object.Position) <= tolerance
}

func townPortalArrivalReady(state world.State, tolerance float64) bool {
	return townObjectArrivalReady(state, world.ObjectKindTownPortal, tolerance)
}

// townLayoutColdStartGrace bounds how long the town walk waits for Stash and
// Waypoint to become uniquely enumerable after a portal arrival or a fresh
// process attach before it fails closed. The grace absorbs load-time jitter;
// the bound prevents a permanently uninspectable layout from hanging silently.
const townLayoutColdStartGrace = 6 * time.Second

// countObjectKind counts live objects of one kind in the snapshot. Used only for
// cold-start diagnostics to distinguish a missing anchor from a duplicate.
func countObjectKind(state world.State, kind world.ObjectKind) int {
	count := 0
	for _, object := range state.Objects {
		if object.Kind == kind {
			count++
		}
	}
	return count
}

// describeLiveObjects renders every enumerated object as id/kind/name/x/y. It is
// a cold-start diagnostic only: when a town anchor is not recognized it reveals
// whether the object is present but carries a different TxtFileNo (for example a
// MOD renumbered objects.txt, so the catalog no longer maps it) or is absent
// from the snapshot entirely. Kind/id come from the authoritative object catalog.
func describeLiveObjects(state world.State) string {
	if len(state.Objects) == 0 {
		return "<none>"
	}
	parts := make([]string, 0, len(state.Objects))
	for _, object := range state.Objects {
		name := object.Name
		if name == "" {
			name = "-"
		}
		parts = append(parts, fmt.Sprintf("id=%d kind=%s name=%s x=%d y=%d", object.ID, object.Kind, name, object.Position.X, object.Position.Y))
	}
	return strings.Join(parts, "; ")
}

func (a *townPreparationAdapter) Reset() {
	if a == nil {
		return
	}
	if a.walker != nil {
		a.walker.Reset()
	}
	a.traversals, a.walker = nil, nil
	a.index, a.started, a.done, a.layout, a.layoutOrigin = 0, false, false, "", world.Position{}
	a.layoutSettleSince = time.Time{}
	a.probeTargets, a.probeIdx, a.probeWalker = nil, 0, nil
	a.probeEngaged = false
	a.egressTargets, a.egressIdx, a.egressWalker = nil, 0, nil
	a.resolvedStart = ""
	if a.executor != nil {
		a.executor.Reset()
	}
	a.executor, a.handler = nil, nil
	a.resetAkaraApproach()
}

// tickAkaraApproach force-moves toward the live Akara until she is within
// arrival tiles. The recorded edge can end at her tent while she stands
// farther away. A snapshot without Akara fails closed because there is no
// position to follow. Other anchors do not call this.
func (a *townPreparationAdapter) tickAkaraApproach(state world.State, arrival float64) (bool, string) {
	if a == nil || arrival <= 0 {
		return false, akaraApproachFailedReason
	}
	npc, ok := state.FindNPC(world.Akara)
	if !ok || npc.UnitID == 0 {
		a.log.Warn("Akara fehlt im Snapshot", "reason", akaraNotInSnapshotReason)
		return false, akaraNotInSnapshotReason
	}
	distance := world.Distance(state.Player.Position, npc.Position)
	if distance <= arrival {
		a.resetAkaraApproach()
		return true, ""
	}
	now := state.At
	if now.IsZero() {
		now = time.Now()
	}
	if a.akaraApproachStarted.IsZero() {
		a.akaraApproachStarted = now
		a.akaraApproachLastPos = state.Player.Position
		a.akaraApproachProgress = now
		a.log.Info("Akara wird vor dem Öffnen angenähert", "unit_id", npc.UnitID, "distance", distance)
	}
	if now.Sub(a.akaraApproachStarted) >= akaraApproachTimeout {
		a.log.Warn("Akara-Annäherung zeitüberschritten", "unit_id", npc.UnitID, "distance", distance)
		return false, akaraApproachFailedReason
	}
	if world.Distance(a.akaraApproachLastPos, state.Player.Position) >= 1 {
		a.akaraApproachProgress = now
		a.akaraApproachLastPos = state.Player.Position
	}
	if a.pathCfg.TownWalk.StuckTimeout > 0 && now.Sub(a.akaraApproachProgress) >= a.pathCfg.TownWalk.StuckTimeout {
		a.log.Warn("Akara-Annäherung ohne Fortschritt", "unit_id", npc.UnitID, "distance", distance)
		return false, akaraApproachFailedReason
	}
	if !a.akaraApproachLastMove.IsZero() && now.Sub(a.akaraApproachLastMove) < a.pathCfg.TownWalk.MoveInterval {
		return false, ""
	}
	driver := a.driver
	if driver == nil {
		driver = a.controller
	}
	if driver == nil {
		return false, akaraApproachFailedReason
	}
	win, ok := driver.Window()
	if !ok {
		a.log.Warn("Akara-Annäherung ohne Spielfenster", "unit_id", npc.UnitID, "distance", distance)
		return false, akaraApproachFailedReason
	}
	clientX, clientY, ok := a.pathCfg.Projector().Project(state.Player.Position, npc.Position, win)
	if !ok {
		a.log.Warn("Akara-Annäherung nicht projizierbar", "unit_id", npc.UnitID, "distance", distance)
		return false, akaraApproachFailedReason
	}
	if err := driver.MoveTo(clientX, clientY); err != nil {
		a.log.Warn("Akara-Annäherung konnte nicht bewegen", "error", err, "distance", distance)
		return false, akaraApproachFailedReason
	}
	if err := driver.PressKey(a.pathCfg.TownWalk.ForceMoveKey); err != nil {
		a.log.Warn("Akara-Annäherung konnte Force Move nicht senden", "error", err, "distance", distance)
		return false, akaraApproachFailedReason
	}
	a.akaraApproachLastMove = now
	return false, ""
}

func (a *townPreparationAdapter) resetAkaraApproach() {
	if a == nil {
		return
	}
	a.akaraApproachStarted = time.Time{}
	a.akaraApproachLastMove = time.Time{}
	a.akaraApproachLastPos = world.Position{}
	a.akaraApproachProgress = time.Time{}
}
