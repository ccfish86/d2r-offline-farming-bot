package app

import (
	"fmt"
	"log/slog"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/memory"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// remoteTelekinesis opens a hovered chest, rack or town waypoint with
// Telekinesis on the right mouse slot instead of walking into left-click
// range.
//
// The skill needs the shared select/confirm round trip, so one cast costs one
// extra tick: the first confirmed hover only presses the Telekinesis select
// key, and the next snapshot with `RightSkillID` confirmed casts the right
// click on the still hovered sprite. Telekinesis stays on the right slot
// afterwards; teleport and combat select their own skill whenever they cast.
type remoteTelekinesis struct {
	log         *slog.Logger
	selector    *RightSkillSelector
	driver      pathing.InputDriver
	maxDistance float64
}

// newRemoteTelekinesis wires the ranged Telekinesis open for sorceress
// profiles. It returns nil for every other class and for a disabled distance,
// which keeps the walking click path unchanged.
func newRemoteTelekinesis(log *slog.Logger, profileClass string, cfg config.PathingChestConfig, selector *RightSkillSelector, driver pathing.InputDriver) *remoteTelekinesis {
	if profileClass != "sorceress" || selector == nil || driver == nil || cfg.TelekinesisDistanceTiles <= 0 {
		return nil
	}
	return &remoteTelekinesis{
		log:         log.With("component", "app.telekinesis"),
		selector:    selector,
		driver:      driver,
		maxDistance: cfg.TelekinesisDistanceTiles,
	}
}

// CastRangeTiles reports the configured Telekinesis range in tiles. Zero means
// the opener is disabled.
func (t *remoteTelekinesis) CastRangeTiles() float64 {
	if t == nil {
		return 0
	}
	return t.maxDistance
}

// CastWaypoint implements [pathing.WaypointCaster] for the town waypoint. The
// menu then opens exactly like after a left click, so the following
// waypoint-destination step stays unchanged.
func (t *remoteTelekinesis) CastWaypoint(state world.State) (sent bool, err error) {
	return t.confirm(state)
}

// confirm prepares and casts Telekinesis on the hovered target. The first call
// only sends the select key and reports sent=false; a select key never
// authorizes a cast from the same tick. The caller keeps the confirmed hover
// alive until a fresh snapshot confirms `RightSkillID`.
func (t *remoteTelekinesis) confirm(state world.State) (sent bool, err error) {
	if t == nil {
		return false, fmt.Errorf("telekinesis not wired")
	}
	sent, err = t.selector.EnsureAndCast(memory.SkillTelekinesis, state.Player.RightSkillID, state.At, func() error {
		// The cursor still rests on the confirmed sprite, so the cast only
		// needs the right click.
		if clickErr := t.driver.Click(input.MouseRight); clickErr != nil {
			return fmt.Errorf("telekinesis right click: %w", clickErr)
		}
		t.log.Info("telekinesis cast",
			"right_skill_id", state.Player.RightSkillID,
			"player_x", state.Player.Position.X,
			"player_y", state.Player.Position.Y,
		)
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("telekinesis cast: %w", err)
	}
	return sent, nil
}
