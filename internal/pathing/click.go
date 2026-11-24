package pathing

import (
	"log/slog"
	"math"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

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
	Attempt int // Mouse positions tried so far for the current target.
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
	// probeX/probeY keep the reference-pixel offset of the last mouse move so
	// a hover confirmation can log the offset that actually worked. probeScale
	// and the client size record the resolution that measurement was taken at.
	probeX            int
	probeY            int
	probeScale        float64
	probeClientW      int
	probeClientH      int
	lastBlockerUnitID uint32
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
	c.target = ClickTarget{}
	c.probeX = 0
	c.probeY = 0
	c.probeScale = 0
	c.probeClientW = 0
	c.probeClientH = 0
	c.lastBlockerUnitID = 0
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
				return ClickTickResult{Status: ClickPending, Attempt: c.attempt, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, confirmErr
			}
			if !sent {
				return ClickTickResult{Status: ClickPending, Attempt: c.attempt, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, nil
			}
		} else if err := c.input.Click(input.MouseLeft); err != nil {
			return ClickTickResult{Status: ClickPending, Attempt: c.attempt, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, err
		}
		attempts := c.attempt
		blockerUnitID := c.lastBlockerUnitID
		clickKind := "left_click"
		if target.Confirm != nil {
			clickKind = "confirm"
		}
		// The confirmed offset is the calibration measurement: it is logged in
		// reference pixels so 1280×720 and 1920×1080 runs can be compared and
		// fed back into `pathing.click.preferred_offsets`.
		c.log.Info("entity click confirmed",
			"target", target.Name,
			"unit_id", target.UnitID,
			"unit_type", target.UnitType.String(),
			"hover_attempt", attempts,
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

	if c.active && c.attempt >= c.cfg.MaxHoverAttempts {
		attempts := c.attempt
		blockerUnitID := c.lastBlockerUnitID
		c.log.Warn("entity click hover not found",
			"target", target.Name,
			"unit_id", target.UnitID,
			"unit_type", target.UnitType.String(),
			"attempts", attempts,
			"last_offset_ref_x", c.probeX,
			"last_offset_ref_y", c.probeY,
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

	clientX, clientY, offsetX, offsetY, ok := projectHoverProbe(c.projector, state.Player.Position, target.Position, win, c.cfg, c.attempt)
	if !ok {
		c.Reset()
		return ClickTickResult{Status: ClickProjectionFailed, Done: true, TargetUnitID: target.UnitID}, nil
	}

	if err := c.input.MoveTo(clientX, clientY); err != nil {
		return ClickTickResult{Status: ClickPending, Attempt: c.attempt, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, err
	}

	c.target = target
	c.active = true
	c.attempt++
	c.probeX = offsetX
	c.probeY = offsetY
	c.probeScale = probeScale(win)
	c.probeClientW = win.ClientWidth
	c.probeClientH = win.ClientHeight
	c.log.Debug("entity click probe",
		"target", target.Name,
		"unit_id", target.UnitID,
		"hover_attempt", c.attempt,
		"offset_ref_x", offsetX,
		"offset_ref_y", offsetY,
		"client_x", clientX,
		"client_y", clientY,
	)
	return ClickTickResult{Status: ClickPending, Attempt: c.attempt, TargetUnitID: target.UnitID, BlockerUnitID: c.lastBlockerUnitID}, nil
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
	if projector == nil || attempt < 0 {
		return 0, 0, 0, 0, false
	}
	anchor := anchoredPosition(target, cfg.AnchorOffsetTiles)
	baseX, baseY, projected := projector.Project(player, anchor, win)
	if !projected {
		return 0, 0, 0, 0, false
	}
	dx, dy := probeOffset(cfg, attempt)
	scale := probeScale(win)
	clientX = baseX + int(math.Round(float64(dx)*scale))
	clientY = baseY + int(math.Round(float64(dy)*scale))
	return clientX, clientY, dx, dy, isPlayableClientPoint(clientX, clientY, win)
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
