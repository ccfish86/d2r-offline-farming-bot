package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	offlineDifficultyClientWidth  = 1280
	offlineDifficultyClientHeight = 720
	offlineStartTimeout           = 45 * time.Second
	offlineStartStageTimeout      = 15 * time.Second
	offlineCharacterSettleDelay   = 1200 * time.Millisecond
)

// offlineCharacterNamePattern erlaubt Unicode-Buchstaben und -Ziffern, weil D2R offline
// auch nicht-ASCII Charakternamen (z. B. chinesische Saves) schreibt; Sonderzeichen bleiben
// ausgeschlossen, damit Save-Dateinamen, Slugs und Ankerpfade dateisystemsicher bleiben.
var offlineCharacterNamePattern = regexp.MustCompile(`^[\p{L}\p{N}_-]+$`)

type offlineDifficulty string

const (
	offlineDifficultyNormal    offlineDifficulty = "normal"
	offlineDifficultyNightmare offlineDifficulty = "nightmare"
	offlineDifficultyHell      offlineDifficulty = "hell"
)

type offlineDifficultyController interface {
	inputController
	Click(button input.MouseButton) error
	CaptureClient() (*image.RGBA, error)
}

type offlineStartStage uint8

const (
	offlineStartAwaitCharacter offlineStartStage = iota
	offlineStartAwaitDifficulty
	offlineStartAwaitGame
	offlineStartComplete
)

type offlineStartAction uint8

const (
	offlineStartNoAction offlineStartAction = iota
	offlineStartVerifyCharacter
	offlineStartVerifyDifficulty
)

type offlineStartMachine struct {
	stage         offlineStartStage
	stableTicks   int
	startedAt     time.Time
	stageAt       time.Time
	character     string
	expectedClass world.CharacterClass
	verifyClass   bool
}

type screenAnchorMismatchError struct {
	name       string
	difference float64
	maximum    float64
}

func (e *screenAnchorMismatchError) Error() string {
	return fmt.Sprintf("%s screen anchor mismatch: mean_difference=%.4f maximum=%.4f", e.name, e.difference, e.maximum)
}

func (m *offlineStartMachine) tick(now time.Time, state world.State) (offlineStartAction, bool, error) {
	if m.startedAt.IsZero() {
		m.startedAt, m.stageAt = now, now
	}
	if now.Sub(m.startedAt) >= offlineStartTimeout {
		return offlineStartNoAction, false, fmt.Errorf("offline game start timeout")
	}
	if now.Sub(m.stageAt) >= offlineStartStageTimeout {
		return offlineStartNoAction, false, fmt.Errorf("offline game start timeout in stage %d", m.stage)
	}
	switch m.stage {
	case offlineStartAwaitCharacter, offlineStartAwaitDifficulty:
		if state.Phase == world.GamePhaseLoading {
			m.stableTicks = 0
			return offlineStartNoAction, false, nil
		}
		if state.Phase != world.GamePhaseMenu || state.Valid {
			m.stableTicks = 0
			return offlineStartNoAction, false, nil
		}
		m.stableTicks++
		if m.stableTicks < offlineExitStableTicks {
			return offlineStartNoAction, false, nil
		}
		if m.stage == offlineStartAwaitCharacter {
			// Memory reaches `menu` before D2R has necessarily finished painting
			// the character screen after Save & Exit. Input remains fail-closed
			// until both the state and this render-settle window have elapsed.
			if now.Sub(m.stageAt) < offlineCharacterSettleDelay {
				return offlineStartNoAction, false, nil
			}
			return offlineStartVerifyCharacter, false, nil
		}
		return offlineStartVerifyDifficulty, false, nil
	case offlineStartAwaitGame:
		if state.Phase == world.GamePhaseLoading || !state.Valid {
			m.stableTicks = 0
			return offlineStartNoAction, false, nil
		}
		if state.Phase != world.GamePhaseInGame {
			return offlineStartNoAction, false, fmt.Errorf("offline game start expected in_game, got %s", state.Phase)
		}
		if !state.Identity.Valid || !strings.EqualFold(state.Identity.CharacterName, m.character) {
			m.stableTicks = 0
			return offlineStartNoAction, false, nil
		}
		if m.verifyClass && state.Identity.Class != m.expectedClass {
			return offlineStartNoAction, false, fmt.Errorf("offline game start expected class %s, got %s", m.expectedClass, state.Identity.Class)
		}
		if _, _, err := freshGameOriginAct(state.Area.ID); err != nil {
			return offlineStartNoAction, false, fmt.Errorf("offline game start expected supported town: %w", err)
		}
		m.stableTicks++
		if m.stableTicks >= offlineExitStableTicks {
			m.stage = offlineStartComplete
			return offlineStartNoAction, true, nil
		}
		return offlineStartNoAction, false, nil
	case offlineStartComplete:
		return offlineStartNoAction, true, nil
	default:
		return offlineStartNoAction, false, fmt.Errorf("offline game start unknown stage %d", m.stage)
	}
}

func (m *offlineStartMachine) advance(stage offlineStartStage, now time.Time) {
	m.stage, m.stageAt, m.stableTicks = stage, now, 0
}

func parseOfflineDifficulty(raw string) (offlineDifficulty, error) {
	switch difficulty := offlineDifficulty(strings.ToLower(strings.TrimSpace(raw))); difficulty {
	case offlineDifficultyNormal, offlineDifficultyNightmare, offlineDifficultyHell:
		return difficulty, nil
	default:
		return "", fmt.Errorf("offline difficulty must be normal, nightmare, or hell, got %q", raw)
	}
}

func validateOfflineCharacter(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if !offlineCharacterNamePattern.MatchString(name) {
		return "", fmt.Errorf("offline character must contain only letters, digits, underscore, or hyphen (unicode letters allowed), got %q", raw)
	}
	return name, nil
}

func offlineDifficultyIndex(difficulty offlineDifficulty) int {
	switch difficulty {
	case offlineDifficultyNormal:
		return 0
	case offlineDifficultyNightmare:
		return 1
	case offlineDifficultyHell:
		return 2
	default:
		return -1
	}
}

func selectOfflineDifficulty(ctrl offlineDifficultyController, difficulty offlineDifficulty) error {
	profile, err := validateOfflineExitWindow(ctrl)
	if err != nil {
		return err
	}
	index := offlineDifficultyIndex(difficulty)
	pt, ok := profile.DifficultyPoint(index)
	if !ok {
		return fmt.Errorf("offline difficulty selection: unsupported difficulty %q", difficulty)
	}
	return clickOfflinePoint(ctrl, pt.X, pt.Y, string(difficulty)+" difficulty")
}

func clickOfflinePoint(ctrl offlineDifficultyController, x, y int, label string) error {
	if _, err := validateOfflineExitWindow(ctrl); err != nil {
		return err
	}
	if err := ctrl.Focus(); err != nil {
		return fmt.Errorf("focus before %s: %w", label, err)
	}
	if err := ctrl.MoveTo(x, y); err != nil {
		return fmt.Errorf("move to %s: %w", label, err)
	}
	if err := ctrl.Click(input.MouseLeft); err != nil {
		return fmt.Errorf("click %s: %w", label, err)
	}
	return nil
}

func verifyOfflineAnchor(ctrl offlineDifficultyController, anchors ...screenAnchor) (map[string]float64, error) {
	if _, err := validateOfflineExitWindow(ctrl); err != nil {
		return nil, err
	}
	if err := ctrl.Focus(); err != nil {
		return nil, fmt.Errorf("focus before screen verification: %w", err)
	}
	img, err := ctrl.CaptureClient()
	if err != nil {
		return nil, fmt.Errorf("capture before screen verification: %w", err)
	}
	scores := make(map[string]float64, len(anchors))
	for _, anchor := range anchors {
		if anchor.characterName {
			// Die markierte Zeile wird über den goldenen Auswahlrahmen gefunden und
			// über ihr Namensband mit der Katalogvorlage verglichen. Das ist
			// unabhängig von Auflösung, Fensterskalierung und UI-Mod; ein fehlender
			// Rahmen liefert die maximale Differenz und damit eine Ablehnung.
			difference, differenceErr := matchSelectedCharacterName(img, anchor.path)
			if differenceErr != nil {
				return nil, differenceErr
			}
			scores[anchor.name] = difference
			if difference > characterNameMaxDifference {
				return scores, &screenAnchorMismatchError{name: anchor.name, difference: difference, maximum: characterNameMaxDifference}
			}
			continue
		}
		score, err := matchScreenAnchor(img, anchor)
		if err != nil {
			return nil, err
		}
		scores[anchor.name] = score
		if score > screenAnchorMaxMeanDifference {
			return scores, &screenAnchorMismatchError{name: anchor.name, difference: score, maximum: screenAnchorMaxMeanDifference}
		}
	}
	return scores, nil
}

func canceledInputOperationError(ctx context.Context, status input.Status, stopHotkey string) error {
	if status.Stopped {
		return fmt.Errorf("mit Not-Aus (%s) abgebrochen; starte die App neu und versuche es erneut", strings.ToUpper(stopHotkey))
	}
	return ctx.Err()
}

// RunOfflineDifficultyTest starts one offline game from the verified character
// screen and confirms the expected character in a supported offline town.
func (rt *Runtime) RunOfflineDifficultyTest(rawDifficulty string) error {
	err := rt.runOfflineDifficultyTest(context.Background(), rawDifficulty)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func (rt *Runtime) runOfflineDifficultyTest(parent context.Context, rawDifficulty string) error {
	difficulty, err := parseOfflineDifficulty(rawDifficulty)
	if err != nil {
		return err
	}
	character, err := validateOfflineCharacter(rt.Options.OfflineCharacter)
	if err != nil {
		return err
	}
	return rt.runOfflineDifficultyForCharacter(parent, difficulty, character, 0, false)
}

func (rt *Runtime) runOfflineDifficultyForCharacter(parent context.Context, difficulty offlineDifficulty, character string, expectedClass world.CharacterClass, verifyClass bool) error {
	ctrl, ok := rt.Input.(offlineDifficultyController)
	if !ok {
		return fmt.Errorf("offline game start: controller lacks click or screenshot support")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	rt.startShutdownSignals(ctx, cancel)
	defer func() {
		if detachErr := rt.Process.Detach(); detachErr != nil {
			rt.Log.Warn("process detach failed", "error", detachErr)
		}
	}()
	defer rt.Input.Unbind()
	hotkeys, err := rt.startHotkeys(ctx)
	if err != nil {
		return err
	}
	defer rt.stopHotkeys(cancel)
	ticker := time.NewTicker(time.Duration(rt.Config.Runtime.PollIntervalMs) * time.Millisecond)
	defer ticker.Stop()
	state := &runState{}
	machine := &offlineStartMachine{character: character, expectedClass: expectedClass, verifyClass: verifyClass}
	playClicked, difficultyClicked := false, false
	// characterAnchor, playAnchor, difficultyAnchor und playPoint hängen vom
	// Auflösungsprofil ab. Das Profil darf erst nach dem ersten erfolgreichen
	// Fenster-Bind im Loop aufgelöst werden: ApplyCharacterSelection ruft diese
	// Funktion direkt nach navigateOfflineCharacter auf, dessen defer bereits
	// Input.Unbind ausgeführt hat – ein Profil-Gate vor dem Loop würde daher in
	// jedem Fall mit "input window not bound" fehlschlagen, bevor
	// ensureVisibleInputWindow im Loop das Fenster neu bindet.
	var characterAnchor, playAnchor, difficultyAnchor screenAnchor
	var playPoint image.Point
	var anchorFallbackLogged string

	rt.Log.Info("offline game start waiting for verified character screen", "difficulty", difficulty, "character", character)
	for {
		select {
		case <-ctx.Done():
			return canceledInputOperationError(ctx, ctrl.Status(), rt.Config.Input.StopHotkey)
		case event := <-hotkeys:
			rt.handleHotkeyEvent(event, cancel)
		case <-ticker.C:
			// Selection only needs attach, window bind and world identity.
			// A full tick would run BindingsPrecheck against empty desktop dummy
			// bindings after the difficulty click enters InGame.
			if err := rt.pollQueueSnapshot(ctx, state); err != nil && !errors.Is(err, context.Canceled) {
				return fmt.Errorf("offline game start poll: %w", err)
			}
			rt.ensureVisibleInputWindow()
			if !rt.Input.Bound() {
				continue
			}
			profile, profileErr := validateOfflineExitWindow(ctrl)
			if profileErr != nil {
				return profileErr
			}
			characterSlug := strings.ToLower(character)
			primaryAnchor := rt.Config.ResolvePath(filepath.Join(profile.TemplatesSubdir, "characters", characterSlug+"-selected.png"))
			anchorPath := readableCharacterAnchorPath(rt.Config, profile, primaryAnchor)
			if anchorPath != primaryAnchor && anchorFallbackLogged != anchorPath {
				anchorFallbackLogged = anchorPath
				rt.Log.Warn("character anchor missing in the current resolution profile, using another profile",
					"profile", profile.TemplatesSubdir, "anchor", anchorPath)
			}
			characterAnchor = screenAnchor{
				name: "selected_character", path: anchorPath,
				characterName: true,
			}
			playAnchor = screenAnchor{name: "active_play", path: rt.Config.ResolvePath(filepath.Join(profile.TemplatesSubdir, "character-play.png")), rect: profile.Menu.PlayAnchorRect}
			difficultyAnchor = screenAnchor{name: "difficulty_dialog", path: rt.Config.ResolvePath(filepath.Join(profile.TemplatesSubdir, "difficulty-dialog.png")), rect: profile.Menu.DiaglogRect}
			playPoint = profile.Menu.PlayButton
			action, done, err := machine.tick(time.Now(), rt.World.Current())
			if err != nil {
				return err
			}
			switch action {
			case offlineStartVerifyCharacter:
				if playClicked {
					return fmt.Errorf("offline game start invariant: Play already clicked")
				}
				scores, err := verifyOfflineAnchor(ctrl, characterAnchor, playAnchor)
				if err != nil {
					var mismatch *screenAnchorMismatchError
					if errors.As(err, &mismatch) {
						machine.stableTicks = 0
						rt.Log.Debug("offline character screen not visually stable yet", "error", err, "anchor_scores", scores)
						continue
					}
					return err
				}
				if err := clickOfflinePoint(ctrl, playPoint.X, playPoint.Y, "Play"); err != nil {
					return err
				}
				playClicked = true
				machine.advance(offlineStartAwaitDifficulty, time.Now())
				rt.Log.Info("offline game start Play clicked", "anchor_scores", scores)
			case offlineStartVerifyDifficulty:
				if !playClicked || difficultyClicked {
					return fmt.Errorf("offline game start invariant: invalid difficulty click order")
				}
				scores, err := verifyOfflineAnchor(ctrl, difficultyAnchor)
				if err != nil {
					var mismatch *screenAnchorMismatchError
					if errors.As(err, &mismatch) {
						machine.stableTicks = 0
						rt.Log.Debug("offline difficulty dialog not visually stable yet", "error", err, "anchor_scores", scores)
						continue
					}
					return err
				}
				if err := selectOfflineDifficulty(ctrl, difficulty); err != nil {
					return err
				}
				difficultyClicked = true
				machine.advance(offlineStartAwaitGame, time.Now())
				rt.Log.Info("offline game start difficulty clicked", "difficulty", difficulty, "anchor_scores", scores)
			}
			if done {
				rt.Log.Info("offline game start completed", "difficulty", difficulty, "character", character, "play_clicks", boolCount(playClicked), "difficulty_clicks", boolCount(difficultyClicked))
				return nil
			}
		}
	}
}
