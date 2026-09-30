package app

import (
	"context"
	"math"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// townActivateGrace bounds the bounded activation nudge that walks a few probe
	// tiles to force the engine to instantiate a Waypoint cell left outside the
	// active unit set by a town-portal landing. It is deliberately larger than the
	// passive townLayoutColdStartGrace because it spans several short walks; on
	// expiry the town preparation fails closed rather than hanging silently.
	townActivateGrace = 15 * time.Second
	// townActivateProbeStepTiles is the length of one force-move probe. It stays
	// inside the projected on-screen area at the supported resolutions so each
	// probe issues a ground click instead of an off-screen projection failure.
	townActivateProbeStepTiles = 14.0
	// townActivateProbeMax caps how many forward steps are precomputed along one
	// march toward the Stash before the sweep restarts from the current position,
	// bounded overall by townActivateGrace.
	townActivateProbeMax = 6
)

// stateClock returns the snapshot time, falling back to wall clock when unset. The
// cold-start graces key off the snapshot clock so a headless replay or test drives
// the same timing as a live poll instead of depending on real time.
func stateClock(state world.State) time.Time {
	if !state.At.IsZero() {
		return state.At
	}
	return time.Now()
}

// activationProbeTargets builds an ordered list of short walk targets used to bring
// an un-instantiated Waypoint into the engine's active unit set. In Rogue Encampment
// the Waypoint sits right beside the personal Stash (they are the two anchors of the
// recorded Stash-to-Waypoint edge), and the activation branch only runs when exactly
// one Stash is enumerable, so the Stash is a reliable, preset-agnostic direction cue.
// Each target advances one more stepTiles along the straight player-to-Stash ray, so
// the probe marches toward the Stash and drags the adjacent Waypoint cell into range
// instead of sweeping blindly in four directions. It is a pure geometry helper: the
// ordering is unit-testable and never depends on the unverified layout fingerprint.
func activationProbeTargets(player world.Position, stash world.Position, stepTiles float64, maxProbes int) []world.Position {
	if stepTiles <= 0 || maxProbes <= 0 {
		return nil
	}
	dx := float64(stash.X) - float64(player.X)
	dy := float64(stash.Y) - float64(player.Y)
	distance := math.Hypot(dx, dy)
	if distance <= 0 {
		return nil
	}
	unitX, unitY := dx/distance, dy/distance
	targets := make([]world.Position, 0, maxProbes)
	for step := 1; step <= maxProbes; step++ {
		traveled := stepTiles * float64(step)
		if traveled > distance {
			// Stop the march at the Stash rather than overshooting past the anchor.
			traveled = distance
		}
		targetX := float64(player.X) + unitX*traveled
		targetY := float64(player.Y) + unitY*traveled
		if targetX < 0 {
			targetX = 0
		}
		if targetY < 0 {
			targetY = 0
		}
		targets = append(targets, world.Position{X: uint32(math.Round(targetX)), Y: uint32(math.Round(targetY))})
		if traveled >= distance {
			break
		}
	}
	return targets
}

// tickActivateProbe drives one bounded force-move probe toward the next activation
// target. It reuses pathing.TownWalker so movement timing, stuck detection, and the
// input safety guards stay identical to productive town walking. When a probe ends
// (arrived, stuck, or projection failure) the following tick advances to the next
// step along the same player-to-Stash ray, rebuilding the march from the current
// position once the precomputed steps are exhausted. The probe is pure movement: it
// never clicks or opens anything, and the caller still requires a verified
// InspectTownLayout before the town preparation sends any interaction.
func (a *townPreparationAdapter) tickActivateProbe(ctx context.Context, state world.State) {
	driver := a.driver
	if driver == nil {
		driver = a.controller
	}
	if driver == nil {
		a.log.Warn("town waypoint activation probe skipped: no input driver")
		return
	}
	stash, ok := state.NearestObject(world.ObjectKindPersonalStash)
	if !ok {
		// The activation branch only runs with exactly one visible Stash. Losing it
		// mid-probe means the snapshot turned inconsistent, so stay passive and let
		// the bounded cold-start grace fail closed instead of marching blind.
		return
	}
	if a.probeWalker == nil {
		if len(a.probeTargets) == 0 || a.probeIdx >= len(a.probeTargets) {
			// Rebuild the march toward the current Stash so repeated sweeps keep closing
			// the distance until the Waypoint activates or the grace ends.
			a.probeTargets = activationProbeTargets(state.Player.Position, stash.Position, townActivateProbeStepTiles, townActivateProbeMax)
			a.probeIdx = 0
			if len(a.probeTargets) == 0 {
				return
			}
		}
		target := a.probeTargets[a.probeIdx]
		a.probeWalker = pathing.NewAreaTownRouteWalker(a.log, driver, a.pathCfg, state.Area.ID, []world.Position{state.Player.Position, target})
		// Record that the nudge moved the character. The graph origin resolution then
		// stops preferring the landing Town Portal so the run walks straight to the
		// Waypoint instead of replaying the far portal-to-waypoint edge.
		a.probeEngaged = true
		a.log.Info("town waypoint activation probe started", "probe_index", a.probeIdx, "target_x", target.X, "target_y", target.Y, "stash_x", stash.Position.X, "stash_y", stash.Position.Y)
	}
	result := a.probeWalker.TickRoute(ctx, state)
	if result.Done {
		a.log.Debug("town waypoint activation probe finished", "probe_index", a.probeIdx, "status", result.Status, "reason", result.Reason)
		a.probeWalker = nil
		a.probeIdx++
	}
}

// tickWaypointEgress drives the post-activation straight march toward the live
// Waypoint object. Unlike tickActivateProbe (which probes a ray toward the Stash
// because the Waypoint is not yet enumerable), here the Waypoint is a confirmed
// Memory object, so the march aims directly at it — the operator-requested straight
// route that avoids replaying the far recorded portal-to-waypoint edge. It reuses
// pathing.TownWalker for identical movement timing, stuck detection, and input safety,
// but keeps its own egress* state so a leftover activation Stash-ray is never reused.
// The march stops as soon as the caller observes the Waypoint within click range.
func (a *townPreparationAdapter) tickWaypointEgress(ctx context.Context, state world.State, waypoint world.Position) {
	driver := a.driver
	if driver == nil {
		driver = a.controller
	}
	if driver == nil {
		a.log.Warn("town waypoint straight egress skipped: no input driver")
		return
	}
	if a.egressWalker == nil {
		if len(a.egressTargets) == 0 || a.egressIdx >= len(a.egressTargets) {
			// Rebuild the direct march from the current position toward the Waypoint so
			// repeated steps keep closing the distance until it is within click range.
			a.egressTargets = activationProbeTargets(state.Player.Position, waypoint, townActivateProbeStepTiles, townActivateProbeMax)
			a.egressIdx = 0
			if len(a.egressTargets) == 0 {
				return
			}
		}
		target := a.egressTargets[a.egressIdx]
		a.egressWalker = pathing.NewAreaTownRouteWalker(a.log, driver, a.pathCfg, state.Area.ID, []world.Position{state.Player.Position, target})
		a.log.Info("town waypoint straight egress started", "egress_index", a.egressIdx, "target_x", target.X, "target_y", target.Y, "waypoint_x", waypoint.X, "waypoint_y", waypoint.Y)
	}
	result := a.egressWalker.TickRoute(ctx, state)
	if result.Done {
		a.egressWalker = nil
		a.egressIdx++
	}
}
