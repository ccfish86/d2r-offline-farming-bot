package tasks

import (
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// corpseRecoverRangeTiles is the tile distance within which a town body can
	// be clicked without an approach. Bodies reappear next to the spawn, so the
	// default only needs to cover a short walk.
	corpseRecoverRangeTiles float64 = 4
	// corpseRecoverClickLimit bounds confirmed or exhausted body clicks before
	// the run fails to the operator instead of looping the queue.
	corpseRecoverClickLimit = 4
	// corpseRecoverApproachLimit bounds sent approach inputs toward the body.
	corpseRecoverApproachLimit = 20
	// corpseRecoverApproachThrottle spaces approach inputs so one teleport or
	// force-move step can land before the next is measured.
	corpseRecoverApproachThrottle = 350 * time.Millisecond

	reasonCorpseRecoverFailed = "corpse_recover_failed"
)

// tickCorpseRecovery drives the town body recovery that precedes a rebuilt run.
//
// State machine (persisted in [pipelineCorpseState]):
//
//   - no recoverable body in a complete projection -> not handled (the run continues).
//   - body beyond the click range -> bounded approach toward it.
//   - body within range -> one hover-confirmed click.
//   - body gone from a complete projection -> recovery done.
//
// Clicked and hover-missed attempts share one finite budget; exhausted
// approach or click budgets fail the run so an operator recovers the gear.
func (c *runPipeline) tickCorpseRecovery(deps Deps, w world.State, now time.Time) (stepResult, bool) {
	if deps.Corpse == nil {
		return stepResult{}, false
	}
	corpse, found := w.NearestPlayerCorpse()
	if !found {
		// No body in a complete projection, or an incomplete projection that
		// must not pin every run. Either way the normal town flow continues.
		c.corpse = pipelineCorpseState{}
		return stepResult{}, false
	}
	if !c.corpse.active || c.corpse.targetUnitID != corpse.UnitID {
		c.corpse = pipelineCorpseState{active: true, targetUnitID: corpse.UnitID}
	}

	rangeTiles := deps.Corpse.RecoverRangeTiles()
	if rangeTiles <= 0 {
		rangeTiles = corpseRecoverRangeTiles
	}
	if world.Distance(w.Player.Position, corpse.Position) > rangeTiles {
		return c.approachPlayerCorpse(deps, w, corpse, rangeTiles, now)
	}

	if c.corpse.clicks >= corpseRecoverClickLimit {
		return stepResult{failed: true, reason: reasonCorpseRecoverFailed}, true
	}
	result := deps.Corpse.Tick(w, corpse, rangeTiles)
	switch result.Status {
	case CorpseRecoverClicked, CorpseRecoverHoverNotFound:
		c.corpse.clicks++
		return stepResult{}, true
	case CorpseRecoverPending:
		return stepResult{}, true
	case CorpseRecoverTooFar:
		return c.approachPlayerCorpse(deps, w, corpse, rangeTiles, now)
	default:
		return stepResult{failed: true, reason: reasonCorpseRecoverFailed}, true
	}
}

// approachPlayerCorpse sends one bounded approach step toward the body. Without
// a combat adapter it fails closed, because the body can never be reached.
func (c *runPipeline) approachPlayerCorpse(deps Deps, w world.State, corpse world.PlayerCorpse, rangeTiles float64, now time.Time) (stepResult, bool) {
	if deps.Combat == nil || c.corpse.approachCount >= corpseRecoverApproachLimit {
		return stepResult{failed: true, reason: reasonCorpseRecoverFailed}, true
	}
	if !c.corpse.approachSnap.IsZero() && now.Sub(c.corpse.approachSnap) < corpseRecoverApproachThrottle {
		return stepResult{}, true
	}
	c.corpse.approachCount++
	c.corpse.approachSnap = now
	desired := rangeTiles - 1
	if desired < 0 {
		desired = 0
	}
	if _, err := deps.Combat.TeleportToward(now, w.Player, corpse.Position, desired); err != nil {
		return stepResult{failed: true, reason: reasonCorpseRecoverFailed}, true
	}
	return stepResult{}, true
}
