package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

var phase16CharacterAnchorRect = image.Rect(1035, 48, 1245, 108)

const characterCaptureMinimumGoldPixels = 80

// CaptureCharacterSelectionAnchor fokussiert ausschließlich das kompatible D2R-Fenster, prüft den Charakterbildschirm und schreibt den markierten Beleg in der Größe des aufgelösten Auflösungsprofils.
func (rt *Runtime) CaptureCharacterSelectionAnchor(parent context.Context, targetPath string) error {
	if validCharacterAnchorPNG(targetPath) {
		return &CharacterSetupError{Code: string(Phase16ReasonCharacterAnchorExists), Err: fmt.Errorf("valid character anchor already exists")}
	}
	ctrl, ok := rt.Input.(offlineDifficultyController)
	if !ok {
		return fmt.Errorf("character capture controller lacks screenshot support")
	}
	ctx, cancel := context.WithTimeout(parent, screenAnchorCaptureTimeout)
	defer cancel()
	rt.startShutdownSignals(ctx, cancel)
	hotkeys, err := rt.startHotkeys(ctx)
	if err != nil {
		return err
	}
	defer rt.stopHotkeys(cancel)
	defer func() {
		rt.Input.Unbind()
		_ = rt.Process.Detach()
	}()
	ticker := time.NewTicker(time.Duration(rt.Config.Runtime.PollIntervalMs) * time.Millisecond)
	defer ticker.Stop()
	state := &runState{}
	stableMenuTicks := 0
	focused := false
	captureAfter := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event := <-hotkeys:
			rt.handleHotkeyEvent(event, cancel)
		case <-ticker.C:
			if err := rt.runTick(ctx, state); err != nil && !errors.Is(err, context.Canceled) {
				return fmt.Errorf("character capture poll: %w", err)
			}
			current := rt.World.Current()
			if current.Phase != world.GamePhaseMenu || current.Valid || !rt.Input.Bound() {
				stableMenuTicks = 0
				continue
			}
			stableMenuTicks++
			if stableMenuTicks < offlineExitStableTicks {
				continue
			}
			profile, err := validateOfflineExitWindow(ctrl)
			if err != nil {
				return fmt.Errorf("character capture window: %w", err)
			}
			// Der Anchor wird in das Zielverzeichnis des aktiven Profils geschrieben
			// (720p: ui/characters/…, 1080p: ui-1080/characters/…).
			effectiveTarget := resolveCharacterAnchorPath(rt.Config, profile, targetPath)
			if validCharacterAnchorPNG(effectiveTarget) {
				return &CharacterSetupError{Code: string(Phase16ReasonCharacterAnchorExists), Err: fmt.Errorf("valid character anchor already exists")}
			}
			// Die Vorlagen liegen pro Auflösungsprofil im Unterverzeichnis des
			// aktiven Profils. Vor der Prüfung wird ihre Existenz und exakte Größe
			// mit demselben Kriterium wie hasGlobalAnchors validiert, damit eine
			// fehlende 1080p-Vorlage als verständlicher Hinweis und nicht als roher
			// ENOENT aus loadScreenAnchor erscheint.
			playPath := rt.Config.ResolvePath(filepath.Join(profile.TemplatesSubdir, "character-play.png"))
			dialogPath := rt.Config.ResolvePath(filepath.Join(profile.TemplatesSubdir, "difficulty-dialog.png"))
			if !validPNGSize(playPath, profile.Menu.PlayAnchorRect.Size()) || !validPNGSize(dialogPath, profile.Menu.DiaglogRect.Size()) {
				return fmt.Errorf("die benötigten Oberflächen-Vorlagen für die Fenstergröße %dx%d fehlen oder haben die falsche Größe; bitte die App neu installieren oder ein unterstütztes Fensterformat (1280×720 bzw. 1920×1080) verwenden", profile.Size.X, profile.Size.Y)
			}
			play := screenAnchor{name: "active_play", path: playPath, rect: profile.Menu.PlayAnchorRect}
			dialog := screenAnchor{name: "difficulty_dialog", path: dialogPath, rect: profile.Menu.DiaglogRect}
			status := ctrl.Status()
			if !status.Enabled || status.Paused || status.Stopped {
				return fmt.Errorf("character capture requires enabled, unpaused input")
			}
			if !focused {
				rt.Log.Info("character selection anchor focus requested", "reason", "capture_marked_offline_character")
				if err := ctrl.Focus(); err != nil {
					return fmt.Errorf("character capture focus: %w", err)
				}
				focused = true
				captureAfter = time.Now().Add(characterSelectionSettle)
				continue
			}
			if time.Now().Before(captureAfter) {
				continue
			}
			capture, err := ctrl.CaptureClient()
			if err != nil {
				return fmt.Errorf("character capture screenshot: %w", err)
			}
			if err := verifyCharacterScreenCapture(capture, play, dialog); err != nil {
				return err
			}
			selectedRect, selectionErr := selectedCharacterCaptureRect(capture, profile)
			if selectionErr != nil {
				return selectionErr
			}
			crop := capture.SubImage(selectedRect)
			if err := writeCharacterAnchorPNG(effectiveTarget, crop, profile.Menu.CharacterAnchorSize); err != nil {
				return err
			}
			if !validPNGSize(effectiveTarget, profile.Menu.CharacterAnchorSize) {
				return fmt.Errorf("character capture PNG re-read failed")
			}
			rt.Log.Info("character selection anchor published", "file", filepath.Base(effectiveTarget), "width", profile.Menu.CharacterAnchorSize.X, "height", profile.Menu.CharacterAnchorSize.Y)
			return nil
		}
	}
}

func selectedCharacterCaptureRect(capture image.Image, profile screen.Profile) (image.Rectangle, error) {
	selected, mostGold := image.Rectangle{}, 0
	for row := 0; row < profile.Menu.CharacterVisibleRows; row++ {
		rect := profile.CharacterRowRect(row)
		if rect.In(capture.Bounds()) {
			if gold := countCharacterBorderGold(capture, rect); gold > mostGold {
				selected, mostGold = rect, gold
			}
		}
	}
	if selected.Empty() || mostGold < characterCaptureMinimumGoldPixels {
		return image.Rectangle{}, fmt.Errorf("der markierte Charakter konnte nicht eindeutig gefunden werden; markiere ihn in D2R und versuche es erneut")
	}
	return selected, nil
}

func writeCharacterAnchorPNG(path string, value image.Image, expected image.Point) error {
	if value == nil || value.Bounds().Dx() != expected.X || value.Bounds().Dy() != expected.Y {
		return fmt.Errorf("character anchor must be exactly %dx%d", expected.X, expected.Y)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, value); err != nil {
		return fmt.Errorf("encode character anchor: %w", err)
	}
	if err := writeAtomicYAML(path, encoded.Bytes(), "character-anchor"); err != nil {
		return fmt.Errorf("publish character anchor: %w", err)
	}
	return nil
}
