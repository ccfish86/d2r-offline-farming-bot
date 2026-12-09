package app

import (
	"log/slog"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// chestRetryProbeBudget begrenzt den Hover-Suchlauf, wenn derselbe Behälter
// erneut bedient wird. Ein leerer Kasten ist nach dem ersten Klick geöffnet
// und nicht mehr anhoverbar; der volle Anker-Sweep (3 × 15 Probes) kostet
// dann nur Sekunden, bevor der Sweep aufgibt.
const chestRetryProbeBudget = 3

// chestOperateAdapter wraps the shared hover-confirmed entity clicker for hut
// Supertruhen and nearby racks. Approach and Mode settle stay in the task
// pipeline. Sorceress profiles open from Telekinesis range instead of walking
// into left-click range.
type chestOperateAdapter struct {
	log          *slog.Logger
	clicker      *pathing.EntityClicker
	telekinesis  *remoteTelekinesis
	targetUnitID uint32
	// clickedUnitID hält fest, für welches Objekt bereits ein bestätigter
	// Klick abgesetzt wurde. Er überlebt Reset, damit ein erneuter Tick auf
	// dasselbe Objekt als Nachprobe mit kleinem Budget läuft.
	clickedUnitID uint32
	probeActive   bool
	blockerUnitID uint32
}

func newChestOperateAdapter(log *slog.Logger, driver pathing.InputDriver, pathCfg pathing.Config, telekinesis *remoteTelekinesis) *chestOperateAdapter {
	// Supertruhen sitzen über ihrer Bodenkachel. Der normale Objekt-Anker
	// (Default 2 Kacheln) legt die Hover-Spirale auf den Sprite, nicht auf den
	// Boden; Offset 0 traf den Deckel erst bei Versuch 11–12 von 15.
	return &chestOperateAdapter{
		log:         log,
		clicker:     pathing.NewEntityClicker(log, driver, pathCfg.Projector(), pathCfg.Click),
		telekinesis: telekinesis,
	}
}

// OperateRangeTiles reports the Telekinesis open range, or 0 while chests are
// opened inside the walking click range.
func (a *chestOperateAdapter) OperateRangeTiles() float64 {
	if a == nil || a.telekinesis == nil {
		return 0
	}
	return a.telekinesis.maxDistance
}

// Tick advances one hover-confirmed object click toward target.
func (a *chestOperateAdapter) Tick(state world.State, target world.Object, maxDistance float64) tasks.ChestOperateResult {
	if a == nil || a.clicker == nil {
		return tasks.ChestOperateResult{Status: tasks.ChestOperateFailed, Done: true, Reason: "chest_not_wired"}
	}
	if a.targetUnitID != target.UnitID {
		a.Reset()
		a.targetUnitID = target.UnitID
	}
	if a.probeActive && state.Hover.IsHovered && state.Hover.UnitType == world.HoverUnitTypeMonster {
		a.blockerUnitID = state.Hover.UnitID
	}
	result, err := a.clicker.Tick(state, a.clickTarget(state, target), maxDistance)
	if err != nil {
		if a.telekinesis != nil {
			return a.degradeTelekinesis(target.UnitID, err)
		}
		if a.log != nil {
			a.log.Error("chest interaction failed", "unit_id", target.UnitID, "error", err)
		}
		return tasks.ChestOperateResult{Status: tasks.ChestOperateFailed, Done: true, Reason: "chest_operate_failed"}
	}
	status := tasks.ChestOperatePending
	reason := ""
	switch result.Status {
	case pathing.ClickHit:
		status = tasks.ChestOperateClicked
		a.clickedUnitID = target.UnitID
	case pathing.ClickTooFar:
		status = tasks.ChestOperateTooFar
	case pathing.ClickHoverNotFound:
		status = tasks.ChestOperateHoverNotFound
	case pathing.ClickProjectionFailed:
		// Ein Ziel außerhalb des anklickbaren Client-Bereichs ist von hier aus
		// nicht erreichbar. Als Hover-Fehlschlag würde die Task-Ebene die Truhe
		// endgültig überspringen; als "zu weit" nähert sie sich stattdessen an.
		status = tasks.ChestOperateTooFar
		reason = tasks.ChestProjectionFailedReason
	}
	a.probeActive = !result.Done
	return tasks.ChestOperateResult{
		Status: status, Done: result.Done, Reason: reason, Attempt: result.Attempt, BlockerUnitID: a.blockerUnitID,
	}
}

// clickTarget binds the object click and, for sorceress profiles, the
// Telekinesis confirm hook to the current snapshot.
func (a *chestOperateAdapter) clickTarget(state world.State, target world.Object) pathing.ClickTarget {
	click := pathing.ClickTarget{
		UnitID:   target.UnitID,
		UnitType: world.HoverUnitTypeObject,
		Position: target.Position,
		Name:     target.Name,
	}
	if a.telekinesis != nil {
		click.Confirm = func() (bool, error) { return a.telekinesis.confirm(state) }
	}
	if a.clickedUnitID == target.UnitID {
		click.ProbeBudget = chestRetryProbeBudget
	}
	return click
}

// degradeTelekinesis disables the skill after a failed select or click and
// reports the target as too far, so the task approaches into walking click
// range and opens it with the plain left click. Telekinesis only accelerates
// the sweep; a wrong select key must not abandon a super chest.
func (a *chestOperateAdapter) degradeTelekinesis(unitID uint32, cause error) tasks.ChestOperateResult {
	if a.log != nil {
		a.log.Warn("chest telekinesis disabled, falling back to walking click", "unit_id", unitID, "error", cause)
	}
	a.telekinesis = nil
	a.clicker.Reset()
	a.probeActive = false
	return tasks.ChestOperateResult{Status: tasks.ChestOperateTooFar, Done: true}
}

// Reset clears hover-search state between UnitIDs.
func (a *chestOperateAdapter) Reset() {
	if a != nil && a.clicker != nil {
		a.clicker.Reset()
	}
	if a != nil {
		a.targetUnitID = 0
		a.probeActive = false
		a.blockerUnitID = 0
	}
}
