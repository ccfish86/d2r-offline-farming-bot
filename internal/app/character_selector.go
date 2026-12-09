package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	characterSelectionSettle    = 350 * time.Millisecond
	characterScreenAnchorMargin = 0.04
	// characterRowDiagnosticSteps begrenzt die Fehleraufnahmen eines
	// Auswahlversuchs. Der Fehlschlag tritt beim Durchschalten der Liste auf;
	// die ersten Schritte zeigen die markierte Zeile und damit den Grund.
	characterRowDiagnosticSteps = 6
)

type characterScreenAmbiguousError struct {
	playScore   float64
	dialogScore float64
}

func (e *characterScreenAmbiguousError) Error() string {
	return fmt.Sprintf("character_screen_unconfirmed: screen anchors are ambiguous (play=%.4f dialog=%.4f)", e.playScore, e.dialogScore)
}

type characterNavigationAction uint8

const (
	characterNavigationNone characterNavigationAction = iota
	characterNavigationHome
	characterNavigationDown
	characterNavigationComplete
)

type characterNavigationMachine struct {
	characterCount int
	homeSent       bool
	downSteps      int
	stableMatches  int
}

func (m *characterNavigationMachine) tick(targetMatched bool) (characterNavigationAction, error) {
	if !m.homeSent {
		m.homeSent = true
		return characterNavigationHome, nil
	}
	if targetMatched {
		m.stableMatches++
		if m.stableMatches >= offlineExitStableTicks {
			return characterNavigationComplete, nil
		}
		return characterNavigationNone, nil
	}
	m.stableMatches = 0
	if m.downSteps >= m.characterCount-1 {
		return characterNavigationNone, fmt.Errorf("character_selection_unconfirmed: target anchor not found after Home and %d Down steps", m.downSteps)
	}
	m.downSteps++
	return characterNavigationDown, nil
}

// CharacterSelectionRequest identifies one catalog-revision-bound UI selection.
type CharacterSelectionRequest struct {
	Character       string
	Difficulty      string
	CatalogRevision uint64
	CharacterCount  int
	AnchorPath      string
	ExpectedClass   string
}

// ApplyCharacterSelection selects a catalog character via bounded Home/Down
// navigation, then reuses the verified Play, difficulty and Memory flow.
func (rt *Runtime) ApplyCharacterSelection(ctx context.Context, request CharacterSelectionRequest) error {
	character, err := validateOfflineCharacter(request.Character)
	if err != nil {
		return err
	}
	difficulty, err := parseOfflineDifficulty(request.Difficulty)
	if err != nil {
		return err
	}
	if request.CatalogRevision == 0 {
		return fmt.Errorf("selection catalog revision is required")
	}
	if request.CharacterCount <= 0 || request.AnchorPath == "" {
		return fmt.Errorf("character selection request is incomplete")
	}
	expectedClass, ok := mapProfileClass(request.ExpectedClass)
	if !ok {
		return fmt.Errorf("character class %q is unsupported", request.ExpectedClass)
	}
	if err := rt.navigateOfflineCharacter(ctx, character, request.AnchorPath, request.CharacterCount); err != nil {
		return err
	}
	return rt.runOfflineDifficultyForCharacter(ctx, difficulty, character, expectedClass, true)
}

func (rt *Runtime) navigateOfflineCharacter(ctx context.Context, character, anchorPath string, characterCount int) error {
	ctrl, ok := rt.Input.(offlineDifficultyController)
	if !ok {
		return fmt.Errorf("character selection: controller lacks click or screenshot support")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hotkeys, err := rt.startHotkeys(ctx)
	if err != nil {
		return err
	}
	defer rt.stopHotkeys(cancel)
	state := &runState{}
	ticker := time.NewTicker(time.Duration(rt.Config.Runtime.PollIntervalMs) * time.Millisecond)
	defer ticker.Stop()
	defer func() {
		rt.Input.Unbind()
		_ = rt.Process.Detach()
	}()
	// play und dialog hängen vom Auflösungsprofil ab. Das Profil darf erst
	// nach dem ersten erfolgreichen Fenster-Bind im Loop aufgelöst werden:
	// ApplyCharacterSelection läuft ausschließlich direkt nach stopMonitor(), das
	// Input.Unbind und Process.Detach abgeschlossen hat – ein Profil-Gate vor dem
	// Loop würde daher in jedem Fall mit "input window not bound" fehlschlagen,
	// bevor runTick und ensureVisibleInputWindow im Loop das Fenster neu binden.
	// Die markierte Zeile selbst wird nicht über ein Profilraster gesucht,
	// sondern pro Screenshot aus dem goldenen Auswahlrahmen bestimmt.
	var play, dialog screenAnchor
	machine := &characterNavigationMachine{characterCount: characterCount}
	nextCapture := time.Time{}
	startedAt := time.Now()
	focused := false
	// phaseWaitLogged begrenzt die Warnung auf einen Eintrag pro Auswahlversuch:
	// ein noch offenes Spiel darf nicht 19 Sekunden lang still bleiben.
	phaseWaitLogged := false
	// Je Auswahlversuch wird für die ersten Schritte je eine Aufnahme des
	// Charakterpanels abgelegt. Der goldene Rahmen allein reicht als Beleg nicht:
	// fehlt er, entscheidet erst das Bild, ob D2R gar keine Zeile markiert hat
	// oder ob die Markierung nur anders gezeichnet wird.
	diagnosticSteps := make(map[int]bool, characterRowDiagnosticSteps)
	for {
		select {
		case <-ctx.Done():
			return canceledInputOperationError(ctx, ctrl.Status(), rt.Config.Input.StopHotkey)
		case event := <-hotkeys:
			rt.handleHotkeyEvent(event, cancel)
		case <-ticker.C:
			if time.Since(startedAt) >= offlineStartTimeout {
				current := rt.World.Current()
				rt.Log.Error("character selection timeout", "phase", current.Phase, "valid", current.Valid, "bound", rt.Input.Bound(), "focused", focused)
				if !rt.Input.Bound() {
					return fmt.Errorf("character selection timeout: d2r window has no usable client area")
				}
				if current.Phase == world.GamePhaseInGame && current.Valid {
					return fmt.Errorf("character selection timeout: a game is still open")
				}
				return fmt.Errorf("character selection timeout")
			}
			if err := rt.runTick(ctx, state); err != nil && !errors.Is(err, context.Canceled) {
				return fmt.Errorf("character selection poll: %w", err)
			}
			rt.ensureVisibleInputWindow()
			current := rt.World.Current()
			if current.Phase != world.GamePhaseMenu || current.Valid || !rt.Input.Bound() || time.Now().Before(nextCapture) {
				if current.Phase != world.GamePhaseMenu && !phaseWaitLogged {
					phaseWaitLogged = true
					rt.Log.Warn("character selection waiting for the character screen",
						"phase", current.Phase.String(),
						"valid", current.Valid,
						"bound", rt.Input.Bound(),
						"elapsed_ms", time.Since(startedAt).Milliseconds(),
					)
				}
				continue
			}
			profile, err := validateOfflineExitWindow(ctrl)
			if err != nil {
				return fmt.Errorf("character selection: %w", err)
			}
			// Config.ResolvePath uses paths.config_dir, matching the production anchor root.
			selectedAnchorPath := readableCharacterAnchorPath(rt.Config, profile, anchorPath)
			play = screenAnchor{name: "active_play", path: rt.Config.ResolvePath(filepath.Join(profile.TemplatesSubdir, "character-play.png")), rect: profile.Menu.PlayAnchorRect}
			dialog = screenAnchor{name: "difficulty_dialog", path: rt.Config.ResolvePath(filepath.Join(profile.TemplatesSubdir, "difficulty-dialog.png")), rect: profile.Menu.DiaglogRect}
			status := ctrl.Status()
			if !status.Enabled || status.Paused || status.Stopped {
				return fmt.Errorf("character selection requires enabled, unpaused input")
			}
			if !focused {
				if err := ctrl.Focus(); err != nil {
					return fmt.Errorf("focus before character screen verification: %w", err)
				}
				focused = true
				// Save & Exit reaches Memory `menu` before the character screen is
				// necessarily painted. The selector owns the first screenshot, so it
				// must apply the same render settle as the later Play verification.
				nextCapture = time.Now().Add(offlineCharacterSettleDelay)
				continue
			}
			capture, err := ctrl.CaptureClient()
			if err != nil {
				return fmt.Errorf("character selection capture: %w", err)
			}
			if verifyErr := verifyCharacterScreenCapture(capture, play, dialog); verifyErr != nil {
				var ambiguous *characterScreenAmbiguousError
				if errors.As(verifyErr, &ambiguous) {
					// Save & Exit may expose several intermediate frontend frames.
					// Retry only the ambiguous classification within the existing
					// selector timeout; a proven difficulty dialog still fails closed.
					rt.Log.Debug("offline character screen not visually stable yet", "error", verifyErr)
					nextCapture = time.Now().Add(characterSelectionSettle)
					continue
				}
				return verifyErr
			}
			targetMatched := false
			if machine.homeSent {
				// Der goldene Auswahlrahmen liefert die markierte Zeile; deren
				// Namensband wird mit der Katalogvorlage verglichen. Damit ist die
				// Erkennung unabhängig von Auflösung, Fensterskalierung und UI-Mod.
				difference, frame, differenceErr := matchSelectedCharacterRow(capture, selectedAnchorPath)
				if differenceErr != nil {
					return differenceErr
				}
				targetMatched = difference <= characterNameMaxDifference
				if !targetMatched {
					// Diagnose: der Rahmen macht unterscheidbar, ob der Bildschirm gar
					// keine markierte Zeile zeigt (image.Rectangle{} = kein Goldrahmen)
					// oder ob die markierte Zeile einen anderen Namen trägt — ohne diese
					// Angabe bleibt "character_selection_unconfirmed" nach dem Durchlauf
					// ohne Anhaltspunkt. Nur der Fehlerfall wird geloggt, damit eine
					// gelungene Auswahl keine Zeile pro Vergleich erzeugt.
					rt.Log.Info("offline character row not matched", "character", character, "anchor", selectedAnchorPath, "down_steps", machine.downSteps, "difference", difference, "frame", frame)
					if !diagnosticSteps[machine.downSteps] && machine.downSteps < characterRowDiagnosticSteps {
						diagnosticSteps[machine.downSteps] = true
						rt.storeCharacterRowDiagnostic(machine.downSteps, capture)
					}
				}
			}
			action, actionErr := machine.tick(targetMatched)
			if actionErr != nil {
				return actionErr
			}
			switch action {
			case characterNavigationHome:
				if err := ctrl.PressKey("home"); err != nil {
					return fmt.Errorf("select first offline character: %w", err)
				}
				nextCapture = time.Now().Add(characterSelectionSettle)
			case characterNavigationDown:
				if err := ctrl.PressKey("down"); err != nil {
					return fmt.Errorf("select next offline character: %w", err)
				}
				nextCapture = time.Now().Add(characterSelectionSettle)
			case characterNavigationComplete:
				rt.Log.Info("offline character selected", "character", character, "home", true, "down_steps", machine.downSteps)
				return nil
			}
		}
	}
}

// storeCharacterRowDiagnostic legt die rechte Bildhälfte ab, in der die
// Charakterliste steht. Der Ausschnitt verändert die Rahmenfarben nicht und
// bleibt klein genug für jeden fehlgeschlagenen Schritt.
func (rt *Runtime) storeCharacterRowDiagnostic(step int, capture image.Image) {
	if rt.Config.DataRoot == "" {
		return
	}
	bounds := capture.Bounds()
	crop := image.Rect(bounds.Min.X+bounds.Dx()*11/20, bounds.Min.Y, bounds.Max.X, bounds.Max.Y)
	panel := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	draw.Draw(panel, panel.Bounds(), capture, crop.Min, draw.Src)
	path, err := saveScreenAnchorPNG(filepath.Join(rt.Config.DataRoot, "diagnostics", "character-select"), fmt.Sprintf("step%02d-character-row", step), time.Now().UTC(), panel)
	if err != nil {
		rt.Log.Warn("character row diagnostic failed", "error", err, "step", step)
		return
	}
	rt.Log.Info("character row diagnostic stored", "path", path, "step", step)
}

// resolveCharacterAnchorPath bildet den Katalog-Ankerpfad auf das aktive
// Auflösungsprofil ab: der Dateiname bleibt, das Template-Verzeichnis folgt
// profile.TemplatesSubdir. Für 720p ergibt sich derselbe Pfad wie im Katalog
// (ui/characters/…); für 1080p zeigt er auf ui-1080/characters/….
//
// Der Pfad ist auch das Schreibziel einer Neuaufnahme und wird deshalb nie auf
// ein fremdes Profil umgebogen; Leser nutzen [readableCharacterAnchorPath].
func resolveCharacterAnchorPath(cfg *config.Config, profile screen.Profile, anchorPath string) string {
	if cfg == nil || anchorPath == "" {
		return anchorPath
	}
	return cfg.ResolvePath(filepath.Join(profile.TemplatesSubdir, "characters", filepath.Base(anchorPath)))
}

// readableCharacterAnchorPath liefert die Vorlage für den Namensvergleich.
// Fehlt sie im aktiven Auflösungsprofil, wird die gleichnamige Vorlage eines
// anderen Profils gelesen: der Vergleich skaliert die Vorlage auf das gemessene
// Namensband und ist damit auflösungsunabhängig; ohne diesen Rückfall endete ein
// Start, dessen Anker nur für 1080p aufgenommen wurde, im 720p-Fenster mit einem
// nackten ENOENT im ersten Startschritt. Schreibziele dürfen diese Funktion
// nicht verwenden. Fehlt die Vorlage überall, bleibt der fail-closed Pfad des
// aktiven Profils.
func readableCharacterAnchorPath(cfg *config.Config, profile screen.Profile, anchorPath string) string {
	primary := resolveCharacterAnchorPath(cfg, profile, anchorPath)
	if cfg == nil || primary == "" {
		return primary
	}
	if _, err := os.Stat(primary); err == nil {
		return primary
	}
	for _, other := range screen.Supported() {
		if other.TemplatesSubdir == profile.TemplatesSubdir {
			continue
		}
		candidate := cfg.ResolvePath(filepath.Join(other.TemplatesSubdir, "characters", filepath.Base(anchorPath)))
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return primary
}

func verifyCharacterScreenCapture(capture image.Image, play, dialog screenAnchor) error {
	playScore, err := matchScreenAnchor(capture, play)
	if err != nil {
		return err
	}
	dialogScore, err := matchScreenAnchor(capture, dialog)
	if err != nil {
		return err
	}

	// The general positive-match threshold deliberately tolerates animation and
	// rendering variance. The difficulty dialog is an overlay above the character
	// screen: the Play panel stays visible below it, so under brightness
	// normalization both anchors legitimately score low while the dialog is open
	// (measured play=0.0159 dialog=0.0000) and the margin winner model breaks
	// down. A dialog match at least as good as the Play match is therefore proof
	// of the open dialog; without the dialog its region differs structurally
	// (measured dialog>=0.26 on the bare character screen).
	if playScore <= screenAnchorMaxMeanDifference && playScore+characterScreenAnchorMargin <= dialogScore {
		return nil
	}
	if dialogScore <= screenAnchorMaxMeanDifference && dialogScore <= playScore {
		return fmt.Errorf("character_screen_unconfirmed: difficulty dialog is open (play=%.4f dialog=%.4f)", playScore, dialogScore)
	}
	return &characterScreenAmbiguousError{playScore: playScore, dialogScore: dialogScore}
}
