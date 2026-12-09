package pathing

import (
	"fmt"
	"log/slog"
	"math"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// maxProbeTrajectory begrenzt die für die Fehlerdiagnose gespeicherten
// Mauspositionen. Mehr Punkte wären in einer Logzeile nicht mehr lesbar.
const maxProbeTrajectory = 16

// ClickStatus is the per-tick outcome of the entity click loop.
type ClickStatus string

// ClickStatus values. Terminal outcomes are hit, hover_not_found, too_far,
// and projection_failed; pending means the mouse moved and the next tick
// checks the hover buffer.
const (
	ClickPending          ClickStatus = "pending"
	ClickHit              ClickStatus = "hit"
	ClickTooFar           ClickStatus = "too_far"
	ClickHoverNotFound    ClickStatus = "hover_not_found"
	ClickProjectionFailed ClickStatus = "projection_failed"
)

// ClickOffset is one hover-probe offset in reference pixels at
// [projectionReferenceWidth]. It is resolution independent because
// [ProjectHoverProbe] scales it with the live client width like the spiral.
// Values normally come from the `offset_ref_x`/`offset_ref_y` fields of a
// confirmed `entity click confirmed` log line.
type ClickOffset struct {
	X int
	Y int
}

// ClickTarget identifies the entity to click via hover confirmation.
type ClickTarget struct {
	UnitID   uint32
	UnitType world.HoverUnitType
	Position world.Position
	Name     string
	// Confirm replaces the default left click for the hovered target. It is
	// used where the terminal action needs a skill, e.g. the sorceress
	// Telekinesis chest open on the right mouse slot. A nil Confirm keeps the
	// plain left click.
	Confirm ClickConfirm
	// ProbeBudget begrenzt die Suche auf wenige Mauspositionen und schaltet
	// die zusätzlichen Anker-Phasen ab. Er gilt für einen erneuten Klick auf
	// ein bereits bedientes Objekt: Dessen Körper ist meist schon geöffnet und
	// damit nicht mehr anhoverbar, ein voller Sweep kostet nur Sekunden. Null
	// behält das konfigurierte Probe-Budget.
	ProbeBudget int
}

// ClickConfirm performs the terminal action for a hovered target.
//
// It reports sent=false with a nil error while the action is still being
// prepared, for example an in-flight mouse-slot skill selection. The clicker
// then stays on the hovered position, does not move the mouse, and retries on
// the next tick; pending confirms do not consume hover attempts, so a slow
// selection cannot end as hover_not_found. A returned error aborts the loop.
type ClickConfirm func() (sent bool, err error)

// ClickTickResult reports the click-loop state after one Tick.
type ClickTickResult struct {
	Status  ClickStatus
	Attempt int // Mouse positions tried so far for the current target, all anchor phases.
	Done    bool
	// TargetUnitID identifies the entity pinned for this bounded click search.
	TargetUnitID uint32
	// BlockerUnitID is the last monster Memory confirmed under a hover probe.
	BlockerUnitID uint32
}

// EntityClicker moves the mouse to a projected entity position and clicks
// only after memory hover data confirms the target unit is under the cursor.
// It never clicks blindly: without a hover match the loop ends in
// hover_not_found after Config.Click.MaxHoverAttempts positions.
//
// The loop is tick-based so stop/pause hotkeys stay responsive: each Tick
// first checks the hover state produced by the previous mouse move, then
// either clicks (hit) or moves to the next spiral offset.
type EntityClicker struct {
	log       *slog.Logger
	input     InputDriver
	projector Projector
	cfg       ClickConfig

	target  ClickTarget
	active  bool
	attempt int
	// phase ist der aktuelle Anker-Index: 0 nutzt AnchorOffsetTiles, jeder
	// weitere Eintrag nutzt AnchorOffsetTilesSweep[phase-1]. totalProbes zählt
	// alle Mauspositionen über alle Phasen, damit die Abschlussdiagnose die
	// tatsächlich abgedeckte Fläche zeigt.
	phase       int
	totalProbes int
	// probeX/probeY keep the reference-pixel offset of the last mouse move so
	// a hover confirmation can log the offset that actually worked. probeScale
	// and the client size record the resolution that measurement was taken at.
	probeX            int
	probeY            int
	probeScale        float64
	probeClientW      int
	probeClientH      int
	baseClientX       int
	baseClientY       int
	trajectory        []string
	lastBlockerUnitID uint32
	// hitKnown/hitUnitID/hitOffsetX/hitOffsetY/hitAnchorTiles halten den
	// bestätigten Klickpunkt fest. Reset() lässt sie stehen, damit der nächste
	// Suchlauf auf demselben Objekt genau dort beginnt, wo der Klick saß.
	hitKnown       bool
	hitUnitID      uint32
	hitOffsetX     int
	hitOffsetY     int
	hitAnchorTiles float64
}

// NewEntityClicker wires the click loop to input, a projector, and click tuning.
func NewEntityClicker(log *slog.Logger, in InputDriver, projector Projector, cfg ClickConfig) *EntityClicker {
	return &EntityClicker{
		log:       log.With("component", "pathing.clicker"),
		input:     in,
		projector: projector,
		cfg:       cfg,
	}
}

// Reset clears the attempt state, e.g. when the navigator switches targets.
func (c *EntityClicker) Reset() {
	c.active = false
	c.attempt = 0
	c.phase = 0
	c.totalProbes = 0
	c.target = ClickTarget{}
	c.probeX = 0
	c.probeY = 0
	c.probeScale = 0
	c.probeClientW = 0
	c.probeClientH = 0
	c.baseClientX = 0
	c.baseClientY = 0
	c.trajectory = nil
	c.lastBlockerUnitID = 0
}

// totalPhases zählt die Anker-Phasen für dieses Ziel. Nur object-Ziele
// erhalten die zusätzlichen Sweep-Anker; alle anderen Ziele verhalten sich
// unverändert.
func (c *EntityClicker) totalPhases(target ClickTarget) int {
	if target.UnitType != world.HoverUnitTypeObject {
		return 1
	}
	return 1 + len(c.cfg.AnchorOffsetTilesSweep)
}

// currentAnchorOffset liefert den Anker-Versatz der aktuellen Phase.
func (c *EntityClicker) currentAnchorOffset() float64 {
	if c.phase <= 0 || c.phase > len(c.cfg.AnchorOffsetTilesSweep) {
		return c.cfg.AnchorOffsetTiles
	}
	return c.cfg.AnchorOffsetTilesSweep[c.phase-1]
}

// advancePhase wechselt auf den nächsten Sweep-Anker und meldet false, wenn
// alle Phasen verbraucht sind. Jede Phase erhält ein eigenes Probe-Budget.
func (c *EntityClicker) advancePhase(target ClickTarget) bool {
	if c.phase >= c.totalPhases(target)-1 {
		return false
	}
	c.phase++
	c.attempt = 0
	c.log.Info("entity click anchor sweep",
		"target", target.Name,
		"unit_id", target.UnitID,
		"unit_type", target.UnitType.String(),
		"phase", c.phase,
		"anchor_offset_tiles", c.currentAnchorOffset(),
		"total_probes", c.totalProbes,
	)
	return true
}

// noteTrajectory hält die letzten Mauspositionen für die Fehlerdiagnose fest.
func (c *EntityClicker) noteTrajectory(clientX, clientY int) {
	c.trajectory = append(c.trajectory, fmt.Sprintf("%d,%d", clientX, clientY))
	if len(c.trajectory) > maxProbeTrajectory {
		c.trajectory = c.trajectory[len(c.trajectory)-maxProbeTrajectory:]
	}
}

// Tick advances the hover-feedback loop by one step. maxDistance gates how far
// the target may be from the player (0 disables the gate). The returned error
// covers input failures (disabled/paused/stopped); loop outcomes are reported
// via ClickTickResult.
func (c *EntityClicker) Tick(state world.State, target ClickTarget, maxDistance float64) (ClickTickResult, error) {
	if c.active && c.target.UnitID != target.UnitID {
		c.Reset()
	}

	if maxDistance > 0 {
		if d := world.Distance(state.Player.Position, target.Position); d > maxDistance {
			c.log.Warn("entity click too far",
				"target", target.Name,
				"unit_id", target.UnitID,
				"distance", d,
				"max_distance", maxDistance,
			)
			c.Reset()
			return ClickTickResult{Status: ClickTooFar, Done: true, TargetUnitID: target.UnitID}, nil
		}
	}
	if c.active && state.Hover.IsHovered && state.Hover.UnitType == world.HoverUnitTypeMonster {
		c.lastBlockerUnitID = state.Hover.UnitID
	}

	// Hover confirmed from the previous mouse move: click and finish.
	if c.active && state.Hover.Matches(target.UnitType, target.UnitID) {
		if target.Confirm != nil {
			// The confirm hook owns the terminal action. An unprepared hook keeps
			// the confirmed hover alive instead of moving on to the next probe.
			sent, confirmErr := target.Confirm()
			if confirmErr != nil {
				return ClickTickResult{Status: ClickPending, Attempt: c.totalProbes, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, confirmErr
			}
			if !sent {
				return ClickTickResult{Status: ClickPending, Attempt: c.totalProbes, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, nil
			}
		} else if err := c.input.Click(input.MouseLeft); err != nil {
			return ClickTickResult{Status: ClickPending, Attempt: c.totalProbes, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, err
		}
		attempts := c.totalProbes
		blockerUnitID := c.lastBlockerUnitID
		clickKind := "left_click"
		if target.Confirm != nil {
			clickKind = "confirm"
		}
		// The confirmed offset is the calibration measurement: it is logged in
		// reference pixels so 1280×720 and 1920×1080 runs can be compared and
		// fed back into `pathing.click.preferred_offsets`.
		// Der bestätigte Versatz ist der Anker für einen erneuten Klick auf
		// dasselbe Objekt. Er überlebt das folgende Reset.
		c.hitKnown = true
		c.hitUnitID = target.UnitID
		c.hitOffsetX = c.probeX
		c.hitOffsetY = c.probeY
		c.hitAnchorTiles = c.currentAnchorOffset()
		c.log.Info("entity click confirmed",
			"target", target.Name,
			"unit_id", target.UnitID,
			"unit_type", target.UnitType.String(),
			"hover_attempt", c.attempt,
			"phase", c.phase,
			"total_probes", attempts,
			"anchor_offset_tiles", c.currentAnchorOffset(),
			"click", clickKind,
			"offset_ref_x", c.probeX,
			"offset_ref_y", c.probeY,
			"probe_scale", c.probeScale,
			"client_width", c.probeClientW,
			"client_height", c.probeClientH,
		)
		c.Reset()
		return ClickTickResult{Status: ClickHit, Attempt: attempts, Done: true, TargetUnitID: target.UnitID, BlockerUnitID: blockerUnitID}, nil
	}

	limit := c.cfg.MaxHoverAttempts
	budgeted := target.ProbeBudget > 0 && target.ProbeBudget < limit
	if budgeted {
		limit = target.ProbeBudget
	}
	if c.active && c.attempt >= limit && (budgeted || !c.advancePhase(target)) {
		attempts := c.totalProbes
		blockerUnitID := c.lastBlockerUnitID
		c.log.Warn("entity click hover not found",
			"target", target.Name,
			"unit_id", target.UnitID,
			"unit_type", target.UnitType.String(),
			"attempts", c.attempt,
			"total_probes", attempts,
			"sweep_phases", c.totalPhases(target),
			"anchor_offset_tiles", c.currentAnchorOffset(),
			"last_offset_ref_x", c.probeX,
			"last_offset_ref_y", c.probeY,
			"base_client_x", c.baseClientX,
			"base_client_y", c.baseClientY,
			"probe_trajectory", c.trajectory,
			"client_width", c.probeClientW,
			"client_height", c.probeClientH,
			"hovered", state.Hover.IsHovered,
			"hover_unit_type", state.Hover.UnitType.String(),
			"hover_unit_id", state.Hover.UnitID,
		)
		c.Reset()
		return ClickTickResult{Status: ClickHoverNotFound, Attempt: attempts, Done: true, TargetUnitID: target.UnitID, BlockerUnitID: blockerUnitID}, nil
	}

	win, ok := c.input.Window()
	if !ok {
		c.Reset()
		return ClickTickResult{Status: ClickProjectionFailed, Done: true, TargetUnitID: target.UnitID}, nil
	}

	anchorTiles := c.currentAnchorOffset()
	var probe hoverProbe
	if c.hitKnown && c.hitUnitID == target.UnitID && c.phase == 0 && c.attempt == 0 {
		anchorTiles = c.hitAnchorTiles
		probe, ok = projectHoverProbeOffset(c.projector, state.Player.Position, target.Position, win, anchorTiles, c.hitOffsetX, c.hitOffsetY)
	} else {
		probe, ok = projectHoverProbeAt(c.projector, state.Player.Position, target.Position, win, c.cfg, c.attempt, anchorTiles)
	}
	if !ok {
		c.Reset()
		return ClickTickResult{Status: ClickProjectionFailed, Done: true, TargetUnitID: target.UnitID}, nil
	}

	if err := c.input.MoveTo(probe.ClientX, probe.ClientY); err != nil {
		return ClickTickResult{Status: ClickPending, Attempt: c.totalProbes, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, err
	}

	c.target = target
	c.active = true
	c.attempt++
	c.totalProbes++
	c.probeX = probe.OffsetX
	c.probeY = probe.OffsetY
	c.probeScale = probeScale(win)
	c.probeClientW = win.ClientWidth
	c.probeClientH = win.ClientHeight
	c.baseClientX = probe.BaseX
	c.baseClientY = probe.BaseY
	c.noteTrajectory(probe.ClientX, probe.ClientY)
	c.log.Debug("entity click probe",
		"target", target.Name,
		"unit_id", target.UnitID,
		"hover_attempt", c.attempt,
		"phase", c.phase,
		"anchor_offset_tiles", anchorTiles,
		"total_probes", c.totalProbes,
		"offset_ref_x", probe.OffsetX,
		"offset_ref_y", probe.OffsetY,
		"client_x", probe.ClientX,
		"client_y", probe.ClientY,
	)
	return ClickTickResult{Status: ClickPending, Attempt: c.totalProbes, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, nil
}

// ProjectHoverProbe projects an entity's visible-body anchor and applies one
// deterministic hover probe. It is shared by click and combat hover loops so
// callers never need a blind per-monster pixel offset.
//
// Calibrated [ClickConfig.PreferredOffsets] are tried first; later attempts use
// the spiral. Both are reference pixels at [projectionReferenceWidth] and are
// scaled with the live client width, so 1280×720 keeps factor 1.0 while
// 1920×1080 keeps the probe sweep proportionate to the equally scaled sprites.
// A fixed 720p spiral covers only ~44 % of the sprite area at 1080p, which made
// tall hut chests end in hover_not_found there.
func ProjectHoverProbe(projector Projector, player, target world.Position, win input.WindowInfo, cfg ClickConfig, attempt int) (clientX, clientY int, ok bool) {
	clientX, clientY, _, _, ok = projectHoverProbe(projector, player, target, win, cfg, attempt)
	return clientX, clientY, ok
}

// projectHoverProbe additionally reports the applied reference-pixel offset so
// the click loop can log the measurement that fed [ClickConfig.PreferredOffsets].
func projectHoverProbe(projector Projector, player, target world.Position, win input.WindowInfo, cfg ClickConfig, attempt int) (clientX, clientY, offsetX, offsetY int, ok bool) {
	probe, ok := projectHoverProbeAt(projector, player, target, win, cfg, attempt, cfg.AnchorOffsetTiles)
	return probe.ClientX, probe.ClientY, probe.OffsetX, probe.OffsetY, ok
}

// hoverProbe ist eine projizierte Mausposition samt Diagnosedaten.
type hoverProbe struct {
	ClientX int
	ClientY int
	OffsetX int
	OffsetY int
	BaseX   int
	BaseY   int
}

// projectHoverProbeAt projiziert einen Anker und wendet einen Probe-Versatz an.
// Der Anker-Versatz ist Parameter, damit der Klick-Loop seine Sweep-Phasen
// durchlaufen kann, ohne die Konfiguration zu verändern.
func projectHoverProbeAt(projector Projector, player, target world.Position, win input.WindowInfo, cfg ClickConfig, attempt int, anchorOffsetTiles float64) (hoverProbe, bool) {
	if projector == nil || attempt < 0 {
		return hoverProbe{}, false
	}
	dx, dy := probeOffset(cfg, attempt)
	return projectHoverProbeOffset(projector, player, target, win, anchorOffsetTiles, dx, dy)
}

// projectHoverProbeOffset projiziert den Anker mit einem bereits bekannten
// Referenzpixel-Versatz, etwa dem bestätigten Klickpunkt eines früheren
// Versuchs. Anker-Versatz und Versatz werden wie im Spirallauf skaliert.
func projectHoverProbeOffset(projector Projector, player, target world.Position, win input.WindowInfo, anchorOffsetTiles float64, dx, dy int) (hoverProbe, bool) {
	if projector == nil {
		return hoverProbe{}, false
	}
	anchor := anchoredPosition(target, anchorOffsetTiles)
	baseX, baseY, projected := projector.Project(player, anchor, win)
	if !projected {
		return hoverProbe{}, false
	}
	scale := probeScale(win)
	clientX := baseX + int(math.Round(float64(dx)*scale))
	clientY := baseY + int(math.Round(float64(dy)*scale))
	probe := hoverProbe{ClientX: clientX, ClientY: clientY, OffsetX: dx, OffsetY: dy, BaseX: baseX, BaseY: baseY}
	return probe, isPlayableClientPoint(clientX, clientY, win)
}

// probeOffset returns calibrated offsets before falling back to the spiral.
// The attempt index is not shifted, so a configured table only replaces the
// first probe points and leaves the remaining spiral coverage unchanged.
func probeOffset(cfg ClickConfig, attempt int) (dx, dy int) {
	if attempt < len(cfg.PreferredOffsets) {
		offset := cfg.PreferredOffsets[attempt]
		return offset.X, offset.Y
	}
	return spiralOffset(attempt, cfg.SpiralStepDegrees)
}

// probeScale converts reference pixels into live client pixels.
func probeScale(win input.WindowInfo) float64 {
	if win.ClientWidth <= 0 {
		return 1
	}
	return float64(win.ClientWidth) / projectionReferenceWidth
}

// anchoredPosition shifts the ground tile toward the visible entity body.
// Entrances and objects render "above" their tile in screen space, which in
// world coordinates means smaller X and Y (Koolo subtracts ~2 tiles).
func anchoredPosition(pos world.Position, offsetTiles float64) world.Position {
	off := uint32(math.Round(offsetTiles))
	out := pos
	if out.X > off {
		out.X -= off
	}
	if out.Y > off {
		out.Y -= off
	}
	return out
}

// spiralOffset returns deterministic pixel offsets on an archimedean spiral
// (Koolo helper.Spiral): attempt 0 starts near the projected point and later
// attempts sweep outward around it. Radii are reference pixels at
// [projectionReferenceWidth]; [ProjectHoverProbe] scales them per client.
func spiralOffset(attempt int, stepDegrees float64) (dx, dy int) {
	const (
		spiralA = 4.0
		spiralB = -2.0
	)
	t := float64(attempt) * stepDegrees * math.Pi / 180.0
	x := (spiralA + spiralB*t) * math.Cos(t)
	y := (spiralA + spiralB*t) * math.Sin(t)
	return int(x), int(y)
}
