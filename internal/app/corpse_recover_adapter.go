package app

import (
	"log/slog"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// corpseRecoverAdapter wraps the shared hover-confirmed entity clicker for the
// dropped main-player body reclaimed in town after a death rebuild. The body
// hover segment is 0 (`world.HoverUnitTypePlayer`); the terminal action is a
// plain left click that transfers the equipment back to the character.
type corpseRecoverAdapter struct {
	log     *slog.Logger
	clicker *pathing.EntityClicker
}

func newCorpseRecoverAdapter(log *slog.Logger, driver pathing.InputDriver, pathCfg pathing.Config) *corpseRecoverAdapter {
	return &corpseRecoverAdapter{
		log:     log,
		clicker: pathing.NewEntityClicker(log, driver, pathCfg.Projector(), pathCfg.Click),
	}
}

// RecoverRangeTiles keeps the walking left-click range. A town body is always
// clicked in person, so no remote skill ever extends the range.
func (a *corpseRecoverAdapter) RecoverRangeTiles() float64 {
	return 0
}

// Tick advances one hover-confirmed body click toward target.
func (a *corpseRecoverAdapter) Tick(state world.State, target world.PlayerCorpse, maxDistance float64) tasks.CorpseRecoverResult {
	if a == nil || a.clicker == nil {
		return tasks.CorpseRecoverResult{Status: tasks.CorpseRecoverFailed, Done: true, Reason: "corpse_not_wired"}
	}
	result, err := a.clicker.Tick(state, a.clickTarget(target), maxDistance)
	if err != nil {
		if a.log != nil {
			a.log.Error("corpse recovery click failed", "unit_id", target.UnitID, "error", err)
		}
		return tasks.CorpseRecoverResult{Status: tasks.CorpseRecoverFailed, Done: true, Reason: "corpse_recover_failed"}
	}
	status := tasks.CorpseRecoverPending
	reason := ""
	switch result.Status {
	case pathing.ClickHit:
		status = tasks.CorpseRecoverClicked
	case pathing.ClickTooFar:
		status = tasks.CorpseRecoverTooFar
	case pathing.ClickHoverNotFound:
		status = tasks.CorpseRecoverHoverNotFound
	case pathing.ClickProjectionFailed:
		// A body outside the clickable client area is reachable by approaching,
		// not by abandoning the gear. Report it as too far so the task closes in.
		status = tasks.CorpseRecoverTooFar
		reason = tasks.CorpseProjectionFailedReason
	}
	return tasks.CorpseRecoverResult{Status: status, Done: result.Done, Reason: reason, Attempt: result.Attempt}
}

// clickTarget binds the plain left click to the body's hover identity.
func (a *corpseRecoverAdapter) clickTarget(target world.PlayerCorpse) pathing.ClickTarget {
	return pathing.ClickTarget{
		UnitID:   target.UnitID,
		UnitType: world.HoverUnitTypePlayer,
		Position: target.Position,
		Name:     "Player Corpse",
	}
}

// Reset clears hover-search state between bodies.
func (a *corpseRecoverAdapter) Reset() {
	if a != nil && a.clicker != nil {
		a.clicker.Reset()
	}
}
