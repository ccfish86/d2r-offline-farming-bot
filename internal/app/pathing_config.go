package app

import (
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
)

// warnPathingResolution meldet eine Warnung, wenn das gebundene Fenster keine
// unterstützte Auflösung ist. Für unterstützte Profile (720p/1080p) wird nicht
// gewarnt; die Projektions-Kalibrierung bleibt je Auflösung konfigurierbar.
func (rt *Runtime) warnPathingResolution() {
	ctrl, ok := rt.Input.(interface {
		Window() (input.WindowInfo, bool)
	})
	if !ok {
		return
	}
	win, ok := ctrl.Window()
	if !ok {
		return
	}
	if screen.IsSupported(win.ClientWidth, win.ClientHeight) {
		return
	}
	rt.Log.Warn("Fenstergröße ist keine unterstützte Auflösung — Bot-Klicks ggf. ungenau",
		"client_width", win.ClientWidth,
		"client_height", win.ClientHeight,
		"unterstützt", screen.SupportedSizeList(),
		"hinweis", "windowed 1280×720 oder 1920×1080; tile_width/tile_height und playable_center in pathing.projection je Auflösung kalibrieren",
	)
}

// mapPathingConfig converts YAML pathing settings into the pathing package config.
func mapPathingConfig(cfg config.PathingConfig) pathing.Config {
	return pathing.Config{
		StuckTimeout:       time.Duration(cfg.StuckTimeoutMs) * time.Millisecond,
		StuckProgressTiles: cfg.StuckProgressTiles,
		MoveInterval:       time.Duration(cfg.MoveIntervalMs) * time.Millisecond,
		ArrivalDistance:    cfg.ArrivalDistance,
		Projection: pathing.ProjectionConfig{
			PlayableCenterX: cfg.Projection.PlayableCenterX,
			PlayableCenterY: cfg.Projection.PlayableCenterY,
			TileWidth:       cfg.Projection.TileWidth,
			TileHeight:      cfg.Projection.TileHeight,
		},
		Click: pathing.ClickConfig{
			MaxHoverAttempts:       cfg.Click.MaxHoverAttempts,
			SpiralStepDegrees:      cfg.Click.SpiralStep,
			AnchorOffsetTiles:      cfg.Click.AnchorOffsetTiles,
			AnchorOffsetTilesSweep: append([]float64(nil), cfg.Click.AnchorOffsetTilesSweep...),
			PreferredOffsets:       mapPreferredOffsets(cfg.Click.PreferredOffsets),
		},
		Explore: pathing.ExploreConfig{
			BearingCount:             cfg.Explore.BearingCount,
			StepDistanceTiles:        cfg.Explore.StepDistanceTiles,
			MaxEntranceClickDistance: cfg.Explore.MaxEntranceClickDistance,
		},
		Waypoint: pathing.WaypointConfig{
			MaxClickDistance: cfg.Waypoint.MaxClickDistance,
		},
		TownPortal: pathing.TownPortalConfig{
			AppearTimeout:    time.Duration(cfg.TownPortal.AppearTimeoutMs) * time.Millisecond,
			MaxClickDistance: cfg.TownPortal.MaxClickDistance,
		},
		TownWalk: pathing.TownWalkConfig{
			ForceMoveKey:    cfg.TownWalk.ForceMoveKey,
			MoveInterval:    time.Duration(cfg.TownWalk.MoveIntervalMs) * time.Millisecond,
			SettleTimeout:   time.Duration(cfg.TownWalk.SettleTimeoutMs) * time.Millisecond,
			StuckTimeout:    time.Duration(cfg.TownWalk.StuckTimeoutMs) * time.Millisecond,
			ArrivalDistance: cfg.TownWalk.ArrivalDistance,
		},
	}
}

// mapPreferredOffsets copies calibrated hover offsets into the click config.
func mapPreferredOffsets(offsets []config.PathingClickOffset) []pathing.ClickOffset {
	if len(offsets) == 0 {
		return nil
	}
	out := make([]pathing.ClickOffset, 0, len(offsets))
	for _, offset := range offsets {
		out = append(out, pathing.ClickOffset{X: offset.X, Y: offset.Y})
	}
	return out
}
