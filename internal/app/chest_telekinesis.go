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

// chestTelekinesis opens a hovered chest or rack with Telekinesis on the right
// mouse slot instead of walking into left-click range.
//
// The skill needs the shared select/confirm round trip, so one open costs one
// extra tick: the first confirmed hover only presses the Telekinesis select
// key, and the next snapshot with `RightSkillID` confirmed casts the right
// click on the still hovered sprite. Telekinesis stays on the right slot
// afterwards; teleport and combat select their own skill whenever they cast.
type chestTelekinesis struct {
	log         *slog.Logger
	selector    *RightSkillSelector
	driver      pathing.InputDriver
	maxDistance float64
}

// newChestTelekinesis wires the Telekinesis chest open for sorceress profiles.
// It returns nil for every other class and for a disabled distance, which
// keeps the walking click path unchanged.
func newChestTelekinesis(log *slog.Logger, profileClass string, cfg config.PathingChestConfig, selector *RightSkillSelector, driver pathing.InputDriver) *chestTelekinesis {
	if profileClass != "sorceress" || selector == nil || driver == nil || cfg.TelekinesisDistanceTiles <= 0 {
		return nil
	}
	return &chestTelekinesis{
		log:         log.With("component", "app.chest_telekinesis"),
		selector:    selector,
		driver:      driver,
		maxDistance: cfg.TelekinesisDistanceTiles,
	}
}

// confirm prepares and casts Telekinesis on the hovered target. The first call
// only sends the select key and reports sent=false; a select key never
// authorizes a cast from the same tick. The caller keeps the confirmed hover
// alive until a fresh snapshot confirms `RightSkillID`.
func (t *chestTelekinesis) confirm(state world.State) (sent bool, err error) {
	if t == nil {
		return false, fmt.Errorf("chest telekinesis not wired")
	}
	sent, err = t.selector.EnsureAndCast(memory.SkillTelekinesis, state.Player.RightSkillID, state.At, func() error {
		// The cursor still rests on the confirmed sprite, so the cast only
		// needs the right click.
		if clickErr := t.driver.Click(input.MouseRight); clickErr != nil {
			return fmt.Errorf("telekinesis right click: %w", clickErr)
		}
		t.log.Info("chest telekinesis cast",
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
