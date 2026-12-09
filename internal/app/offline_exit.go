package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	offlineExitStableTicks = 3
	// `offlineExitTownSettle` deckt die Portalblende ab: Memory meldet die
	// Zielstadt schon nach wenigen Millisekunden, D2R nimmt Tastendrücke aber
	// erst nach dem Einblenden an. Ein Escape im Fenster davor verpufft
	// (belegt: Exit 0.55 s nach Stadtportal in Kurast Docks).
	offlineExitTownSettle      = 1200 * time.Millisecond
	offlineExitOverallTimeout  = 45 * time.Second
	offlineExitQuitMenuTimeout = 15 * time.Second
	// Der Escape für das Quit-Menü geht spürbar vor dem letzten Versuch raus
	// und bleibt so lange wiederholbar, bis das Menü nachweislich offen ist.
	offlineExitQuitMenuRetry     = 3 * time.Second
	offlineExitQuitMenuAttempts  = 4
	offlineExitCompletionTimeout = 15 * time.Second
	// `offlineExitSafeSpotRadiusTiles` ist der Kreis, in dem ein Gegner den
	// Save-&-Exit-Handoff noch stören kann. Innerhalb dieses Kreises springt
	// der Charakter vor dem Quit-Menü einmal in `offlineExitSafeSpotRetreatTiles`
	// Abstand vom nächsten Gegner weg, statt neben ihm stehen zu bleiben.
	offlineExitSafeSpotRadiusTiles  float64 = 14
	offlineExitSafeSpotRetreatTiles float64 = 12
	offlineExitSafeSpotAttempts             = 2
	offlineExitSafeSpotRetry                = 800 * time.Millisecond
	// `offlineExitContextGrace` überbrückt einen kurz unvollständigen Kontext
	// (z. B. MapSeed==0 direkt nach einem Übergang oder ein einzelner
	// fehlgeschlagener Seed-Read mitten im Feld). Während der Kulanz sendet der
	// Handoff keine Eingabe; danach bleibt er unverändert fail-closed. Das
	// Fenster muss mehrere Poll-Ticks abdecken: ein Read-Aussetzer von zwei
	// Ticks beendete sonst die ganze Sitzung.
	offlineExitContextGrace = 6 * time.Second
)

type offlineExitController interface {
	inputController
	Click(button input.MouseButton) error
}

type offlineWindowController interface {
	Window() (input.WindowInfo, bool)
}

type offlineExitStage uint8

type offlineExitMode uint8

const (
	offlineExitVerifiedRogueTown offlineExitMode = iota
	offlineExitCurrentArea
)

const (
	offlineExitAwaitSafeTown offlineExitStage = iota
	offlineExitAwaitQuitMenu
	offlineExitAwaitCompletion
	offlineExitComplete
)

type offlineExitAction uint8

const (
	offlineExitNoAction offlineExitAction = iota
	offlineExitPressEscape
	offlineExitTeleportAway
	offlineExitClickSave
)

type offlineExitMachine struct {
	mode                offlineExitMode
	stage               offlineExitStage
	stableTicks         int
	startedAt           time.Time
	stageAt             time.Time
	safeTownSince       time.Time
	quitMenuRequestedAt time.Time
	quitMenuRequests    int
	contextArea         world.AreaID
	contextCharacter    string
	contextClass        world.CharacterClass
	contextMapSeed      uint32
	contextLastAt       time.Time
	// contextGraceSince startet die begrenzte Kulanz für einen unvollständigen
	// Kontext. contextGraceLogged verhindert eine Warnung pro Tick. log ist
	// optional, damit Tests die Maschine ohne Logger aufbauen können.
	contextGraceSince  time.Time
	contextGraceLogged bool
	log                *slog.Logger
	// canEvade ist gesetzt, sobald ein Kampfadapter den Ausweichsprung
	// ausführen kann. Ohne ihn bleibt der Handoff wie bisher.
	canEvade         bool
	safeSpotAttempts int
	safeSpotAt       time.Time
}

func offlineExitModeForAuthorization(authorization ExitAuthorization) (offlineExitMode, error) {
	switch authorization {
	case ExitAuthorizationVerifiedRogueTown:
		return offlineExitVerifiedRogueTown, nil
	case ExitAuthorizationMemoryGatedCurrentArea:
		return offlineExitCurrentArea, nil
	default:
		return offlineExitVerifiedRogueTown, fmt.Errorf("offline exit authorization %q is not executable", authorization)
	}
}

func (m *offlineExitMachine) tick(now time.Time, state world.State) (offlineExitAction, bool, error) {
	if m.startedAt.IsZero() {
		m.startedAt = now
		m.stageAt = now
	}
	if now.Sub(m.startedAt) >= offlineExitOverallTimeout {
		return offlineExitNoAction, false, fmt.Errorf("offline exit timeout")
	}

	switch m.stage {
	case offlineExitAwaitSafeTown:
		if m.mode == offlineExitCurrentArea {
			return m.tickCurrentAreaPrecondition(now, state)
		}
		if state.Phase == world.GamePhaseLoading || state.Phase == world.GamePhaseUnknown {
			return offlineExitNoAction, false, nil
		}
		if state.Phase != world.GamePhaseInGame {
			return offlineExitNoAction, false, fmt.Errorf("offline exit requires in_game, got %s", state.Phase)
		}
		if !state.Valid {
			return offlineExitNoAction, false, nil
		}
		if state.Area.ID != world.RogueEncampment {
			// Ein Lauf kann im Feld enden (letzter Eintrag ohne Stadtportal,
			// Stop nach dem Lauf, unvollständiger Erfolgs-Snapshot). Der belegte
			// In-Game-Zustand erlaubt dann den memory-gated Handoff am Ort: erst
			// zum sicheren Punkt springen, dann Save & Exit, statt die Sitzung zu
			// stoppen.
			if !offlineExitContextProven(state) {
				return offlineExitNoAction, false, fmt.Errorf("offline exit requires Rogue Encampment, got %s", state.Area.Name)
			}
			m.mode = offlineExitCurrentArea
			return m.tickCurrentAreaPrecondition(now, state)
		}
		if !state.Identity.Valid {
			return offlineExitNoAction, false, nil
		}
		if state.UI.QuitMenuOpen {
			m.advance(offlineExitAwaitQuitMenu, now)
			return offlineExitNoAction, false, nil
		}
		if m.safeTownSince.IsZero() {
			// Rogue Encampment plus stable identity is the authoritative handoff
			// from egress. D2R may keep moving the player or expose stale town-UI
			// flags after a waypoint transition, so neither may restart this
			// one-time input-settle window indefinitely.
			m.safeTownSince = now
			return offlineExitNoAction, false, nil
		}
		if now.Sub(m.safeTownSince) < offlineExitTownSettle {
			return offlineExitNoAction, false, nil
		}
		m.advance(offlineExitAwaitQuitMenu, now)
		m.quitMenuRequestedAt = now
		m.quitMenuRequests = 1
		return offlineExitPressEscape, false, nil

	case offlineExitAwaitQuitMenu:
		if now.Sub(m.stageAt) >= offlineExitQuitMenuTimeout {
			return offlineExitNoAction, false, fmt.Errorf("offline exit timeout waiting for quit menu")
		}
		if !state.Valid || state.Phase == world.GamePhaseLoading {
			if m.mode == offlineExitCurrentArea {
				return offlineExitNoAction, false, fmt.Errorf("offline exit current-area context changed before quit menu confirmation")
			}
			m.stableTicks = 0
			return offlineExitNoAction, false, nil
		}
		if state.Phase != world.GamePhaseInGame || !m.matchesAuthorizedContext(state) {
			return offlineExitNoAction, false, fmt.Errorf("offline exit context changed before quit menu confirmation")
		}
		if !state.UI.QuitMenuOpen {
			m.stableTicks = 0
			// The first Escape can close a stale town surface or be dropped
			// while D2R restores focus. Retry once only while Memory still
			// proves that the quit menu is closed.
			if m.quitMenuRequests < offlineExitQuitMenuAttempts &&
				now.Sub(m.quitMenuRequestedAt) >= offlineExitQuitMenuRetry {
				m.quitMenuRequests++
				m.quitMenuRequestedAt = now
				return offlineExitPressEscape, false, nil
			}
			return offlineExitNoAction, false, nil
		}
		m.stableTicks++
		if m.stableTicks < offlineExitStableTicks {
			return offlineExitNoAction, false, nil
		}
		m.advance(offlineExitAwaitCompletion, now)
		return offlineExitClickSave, false, nil

	case offlineExitAwaitCompletion:
		if now.Sub(m.stageAt) >= offlineExitCompletionTimeout {
			return offlineExitNoAction, false, fmt.Errorf("offline exit timeout waiting for menu arrival")
		}
		if state.Phase == world.GamePhaseLoading {
			m.stableTicks = 0
			return offlineExitNoAction, false, nil
		}
		if state.Phase == world.GamePhaseMenu && !state.Valid && !state.UI.QuitMenuOpen {
			m.stableTicks++
			if m.stableTicks >= offlineExitStableTicks {
				m.stage = offlineExitComplete
				return offlineExitNoAction, true, nil
			}
			return offlineExitNoAction, false, nil
		}
		m.stableTicks = 0
		return offlineExitNoAction, false, nil

	case offlineExitComplete:
		return offlineExitNoAction, true, nil
	default:
		return offlineExitNoAction, false, fmt.Errorf("offline exit unknown stage %d", m.stage)
	}
}

func (m *offlineExitMachine) tickCurrentAreaPrecondition(now time.Time, state world.State) (offlineExitAction, bool, error) {
	if state.Phase == world.GamePhaseLoading || state.Phase == world.GamePhaseUnknown || !state.Valid {
		// Ein unvollständiger Snapshot beweist keinen Kontextwechsel: Memory
		// meldet während Übergängen kurz phase=loading oder valid=false. Die
		// Kulanz gilt deshalb auch nach dem Pinning; ein Arealwechsel wird erst
		// über einen lesbaren, abweichenden Area-ID erkannt.
		return m.tickContextGrace(now, state)
	}
	if state.Phase != world.GamePhaseInGame {
		return offlineExitNoAction, false, fmt.Errorf("offline exit requires in_game, got %s", state.Phase)
	}
	if state.Player.Dead {
		// D2R lässt den Charakter nach dem Tod in der Stadt wiederauferstehen.
		// Der Sterbeort taugt deshalb nicht als Sperr-Kontext: Wird er hier
		// festgehalten, scheitert der Handoff nach dem Respawn am Kontext-Check,
		// und ein Ausweichsprung ginge in Richtung der Leiche. Bis die Stadt
		// belegt ist, bleibt der Handoff schreibfrei und ohne gesperrten Kontext.
		m.contextArea = world.None
		m.stableTicks = 0
		m.safeTownSince = time.Time{}
		m.contextGraceSince = time.Time{}
		m.contextGraceLogged = false
		return offlineExitNoAction, false, nil
	}
	if state.Area.ID == world.None || !state.Identity.Valid || state.Identity.MapSeed == 0 {
		if m.contextArea != world.None && state.Area.ID != world.None && state.Area.ID != m.contextArea {
			// Lesbares, aber abweichendes Areal: ein belegter Wechsel und keine
			// Lücke im Snapshot. Alles andere ist eine Momentaufnahme.
			return offlineExitNoAction, false, fmt.Errorf("offline exit current-area context changed during authorization")
		}
		return m.tickContextGrace(now, state)
	}
	if state.At.IsZero() || (!m.contextLastAt.IsZero() && !state.At.After(m.contextLastAt)) {
		return offlineExitNoAction, false, fmt.Errorf("offline exit current-area authorization requires fresh snapshots")
	}
	if m.contextArea == world.None {
		m.contextArea = state.Area.ID
		m.contextCharacter = state.Identity.CharacterName
		m.contextClass = state.Identity.Class
		m.contextMapSeed = state.Identity.MapSeed
		m.contextGraceSince = time.Time{}
		m.contextGraceLogged = false
	} else if !m.matchesAuthorizedContext(state) {
		return offlineExitNoAction, false, fmt.Errorf("offline exit current-area context changed during authorization")
	}
	m.contextLastAt = state.At
	// Ein vollständiger, passender Snapshot beendet die Kulanz. Ein späterer
	// Aussetzer startet ein neues volles Fenster statt eines aufgebrauchten.
	m.contextGraceSince = time.Time{}
	m.contextGraceLogged = false
	m.stableTicks++
	if m.stableTicks < offlineExitStableTicks {
		return offlineExitNoAction, false, nil
	}
	if action, pending := m.tickSafeSpot(now, state); pending {
		return action, false, nil
	}
	// Nach dem Weg durch das Stadtportal blendet D2R noch kurz ab und
	// schluckt Tastendrücke. Ein sofortiger Escape verpufft, der Lauf endet
	// dann trotz erreichbarem Quit-Menü im Timeout. Deshalb gilt die
	// Eingabeberuhigung aus dem Rogue-Pfad auch für die Heimatstadt des Laufs.
	if m.safeTownSince.IsZero() {
		m.safeTownSince = now
		return offlineExitNoAction, false, nil
	}
	if now.Sub(m.safeTownSince) < offlineExitTownSettle {
		return offlineExitNoAction, false, nil
	}
	m.advance(offlineExitAwaitQuitMenu, now)
	if state.UI.QuitMenuOpen {
		return offlineExitNoAction, false, nil
	}
	m.quitMenuRequestedAt = now
	m.quitMenuRequests = 1
	return offlineExitPressEscape, false, nil
}

// tickContextGrace überbrückt einen kurz unvollständigen Kontext ohne Eingabe.
// Erst nach der Kulanz bleibt der Handoff fail-closed; die Warnung erfolgt
// einmal pro Kulanzfenster, damit das Log die Ursache zeigt statt zu fluten.
func (m *offlineExitMachine) tickContextGrace(now time.Time, state world.State) (offlineExitAction, bool, error) {
	if m.contextGraceSince.IsZero() {
		m.contextGraceSince = now
	}
	if !m.contextGraceLogged {
		m.contextGraceLogged = true
		if m.log != nil {
			m.log.Warn("offline exit context incomplete, retrying",
				"phase", state.Phase.String(),
				"area_id", state.Area.ID,
				"identity_valid", state.Identity.Valid,
				"map_seed", state.Identity.MapSeed,
				"grace_ms", offlineExitContextGrace.Milliseconds(),
			)
		}
	}
	if now.Sub(m.contextGraceSince) >= offlineExitContextGrace {
		return offlineExitNoAction, false, fmt.Errorf("offline exit current-area context is incomplete")
	}
	return offlineExitNoAction, false, nil
}

func (m *offlineExitMachine) matchesAuthorizedContext(state world.State) bool {
	if m.mode == offlineExitVerifiedRogueTown {
		return state.Area.ID == world.RogueEncampment
	}
	return state.Area.ID == m.contextArea && state.Identity.Valid &&
		state.Identity.CharacterName == m.contextCharacter && state.Identity.Class == m.contextClass &&
		state.Identity.MapSeed == m.contextMapSeed
}

// offlineExitContextProven meldet, ob der Snapshot den Handoff am aktuellen
// Ort trägt: In-Game-Areal plus bestätigte Identität und Map-Seed. Nur dann
// darf die strenge Rogue-Prüfung auf die memory-gated Freigabe zurückfallen.
func offlineExitContextProven(state world.State) bool {
	return state.Valid && state.Phase == world.GamePhaseInGame && state.Area.ID != world.None &&
		state.Identity.Valid && state.Identity.MapSeed != 0
}

// tickSafeSpot prüft, ob ein Gegner den Charakter beim Handoff noch bedrängt.
// Ein fälliger Ausweichsprung ersetzt für diesen Tick die Eingabeberuhigung;
// erst nach dem Sprung (oder ausgeschöpftem Budget) geht der Escape raus. Ohne
// Kampfadapter bleibt der Ablauf unverändert.
func (m *offlineExitMachine) tickSafeSpot(now time.Time, state world.State) (offlineExitAction, bool) {
	if !m.canEvade || m.safeSpotAttempts >= offlineExitSafeSpotAttempts {
		return offlineExitNoAction, false
	}
	if _, found := offlineExitNearestHostile(state, state.Player.Position, offlineExitSafeSpotRadiusTiles); !found {
		return offlineExitNoAction, false
	}
	if !m.safeSpotAt.IsZero() && now.Sub(m.safeSpotAt) < offlineExitSafeSpotRetry {
		// Der letzte Sprung ist noch nicht verdaut; ein zweites Ziel würde nur
		// die alte Gegnerposition erneut anspringen.
		return offlineExitNoAction, true
	}
	m.safeSpotAttempts++
	m.safeSpotAt = now
	return offlineExitTeleportAway, true
}

// offlineExitNearestHostile liefert den nächsten Gegner innerhalb des Kreises.
func offlineExitNearestHostile(state world.State, origin world.Position, radius float64) (world.Monster, bool) {
	var nearest world.Monster
	best := radius
	found := false
	for _, monster := range state.Monsters {
		distance := world.Distance(monster.Position, origin)
		if distance > best {
			continue
		}
		nearest = monster
		best = distance
		found = true
	}
	return nearest, found
}

// offlineExitRetreatPosition projiziert den Fluchtpunkt auf der Linie vom
// Gegner durch den Charakter. Der Clientbereich kürzt den Sprung später auf
// die sichtbare Fläche.
func offlineExitRetreatPosition(player, threat world.Position) world.Position {
	dx := float64(player.X) - float64(threat.X)
	dy := float64(player.Y) - float64(threat.Y)
	length := math.Hypot(dx, dy)
	if length == 0 {
		dx, dy, length = 1, 0, 1
	}
	return world.Position{
		X: uint32(math.Max(0, math.Round(float64(player.X)+dx/length*offlineExitSafeSpotRetreatTiles))),
		Y: uint32(math.Max(0, math.Round(float64(player.Y)+dy/length*offlineExitSafeSpotRetreatTiles))),
	}
}

func (m *offlineExitMachine) advance(stage offlineExitStage, now time.Time) {
	m.stage = stage
	m.stageAt = now
	m.stableTicks = 0
}

func (s offlineExitStage) String() string {
	switch s {
	case offlineExitAwaitSafeTown:
		return "await_safe_town"
	case offlineExitAwaitQuitMenu:
		return "await_quit_menu"
	case offlineExitAwaitCompletion:
		return "await_completion"
	case offlineExitComplete:
		return "complete"
	default:
		return fmt.Sprintf("unknown_%d", s)
	}
}

func validateOfflineExitWindow(ctrl offlineWindowController) (screen.Profile, error) {
	win, ok := ctrl.Window()
	if !ok {
		return screen.Profile{}, fmt.Errorf("offline exit: input window not bound")
	}
	profile, err := screen.Resolve(win.ClientWidth, win.ClientHeight)
	if err != nil {
		return screen.Profile{}, fmt.Errorf("offline exit: %w, got %dx%d", err, win.ClientWidth, win.ClientHeight)
	}
	return profile, nil
}

// RunOfflineExitTest performs one isolated Memory-gated Save & Exit from a
// stable Rogue Encampment state and confirms arrival in the offline menu.
func (rt *Runtime) RunOfflineExitTest() error {
	err := rt.runOfflineExitTest(context.Background())
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func (rt *Runtime) runOfflineExitTest(parent context.Context) error {
	return rt.runOfflineExit(parent, offlineExitVerifiedRogueTown)
}

func (rt *Runtime) runOfflineExit(parent context.Context, mode offlineExitMode) error {
	ctrl, ok := rt.Input.(offlineExitController)
	if !ok {
		return fmt.Errorf("offline exit: controller lacks click support")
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
	machine := &offlineExitMachine{mode: mode, canEvade: rt.taskDeps.Combat != nil, log: rt.Log}
	escapePresses := 0
	saveClicked := false
	lastDiagnosticAt := time.Time{}

	requiredArea := world.LookupArea(world.RogueEncampment).Name
	if mode == offlineExitCurrentArea {
		requiredArea = "stable_current_area"
	}
	rt.Log.Info("offline exit waiting for authorized state",
		"mode", mode.String(),
		"required_area", requiredArea,
		"supported_resolutions", screen.SupportedSizeList(),
	)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event := <-hotkeys:
			rt.handleHotkeyEvent(event, cancel)
		case <-ticker.C:
			if err := rt.runTick(ctx, state); err != nil && !errors.Is(err, context.Canceled) {
				return fmt.Errorf("offline exit poll: %w", err)
			}
			now := time.Now()
			current := rt.World.Current()
			action, done, err := machine.tick(now, current)
			if lastDiagnosticAt.IsZero() || now.Sub(lastDiagnosticAt) >= time.Second {
				rt.Log.Info("offline exit state", offlineExitLogArgs(machine, current, now, escapePresses, saveClicked)...)
				lastDiagnosticAt = now
			}
			if err != nil {
				rt.Log.Error("offline exit failed", append(offlineExitLogArgs(machine, current, now, escapePresses, saveClicked), "error", err)...)
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			switch action {
			case offlineExitPressEscape:
				if escapePresses >= offlineExitQuitMenuAttempts {
					return fmt.Errorf("offline exit invariant: escape retry budget exhausted")
				}
				if _, err := validateOfflineExitWindow(ctrl); err != nil {
					return err
				}
				if err := ctrl.Focus(); err != nil {
					return fmt.Errorf("offline exit focus before quit menu: %w", err)
				}
				if err := ctrl.PressKey("esc"); err != nil {
					return fmt.Errorf("offline exit open quit menu: %w", err)
				}
				escapePresses++
				rt.Log.Info("offline exit quit menu requested", "attempt", escapePresses)
			case offlineExitClickSave:
				if saveClicked {
					return fmt.Errorf("offline exit invariant: invalid Save & Exit click order")
				}
				profile, err := validateOfflineExitWindow(ctrl)
				if err != nil {
					return err
				}
				if err := ctrl.Focus(); err != nil {
					return fmt.Errorf("offline exit focus before Save & Exit: %w", err)
				}
				exitPoint := profile.Menu.ExitButton
				if err := ctrl.MoveTo(exitPoint.X, exitPoint.Y); err != nil {
					return fmt.Errorf("offline exit move to Save & Exit: %w", err)
				}
				if err := ctrl.Click(input.MouseLeft); err != nil {
					return fmt.Errorf("offline exit click Save & Exit: %w", err)
				}
				saveClicked = true
				rt.Log.Info("offline exit Save & Exit clicked",
					"client_x", exitPoint.X,
					"client_y", exitPoint.Y,
				)
			case offlineExitTeleportAway:
				mover := rt.taskDeps.Combat
				threat, found := offlineExitNearestHostile(current, current.Player.Position, offlineExitSafeSpotRadiusTiles)
				if mover == nil || !found {
					// Der Handoff darf an einem fehlenden Ausweich-Schritt nicht
					// scheitern: das Quit-Menü ist auch neben einem Gegner
					// erreichbar, nur weniger ruhig.
					rt.Log.Warn("offline exit safe spot skipped", "combat_wired", mover != nil, "threat_found", found)
					break
				}
				target := offlineExitRetreatPosition(current.Player.Position, threat.Position)
				sent, err := mover.TeleportToward(now, current.Player, target, 0)
				if err != nil {
					rt.Log.Warn("offline exit retreat failed", "error", err)
					break
				}
				rt.Log.Info("offline exit retreating to a safe spot",
					"attempt", machine.safeSpotAttempts,
					"threat_unit_id", threat.UnitID,
					"player_x", current.Player.Position.X,
					"player_y", current.Player.Position.Y,
					"target_x", target.X,
					"target_y", target.Y,
					"sent", sent,
				)
			}
			if done {
				rt.Log.Info("offline exit test completed",
					"escape_presses", escapePresses,
					"save_exit_clicks", boolCount(saveClicked),
				)
				return nil
			}
		}
	}
}

func (m offlineExitMode) String() string {
	switch m {
	case offlineExitVerifiedRogueTown:
		return "verified_rogue_town"
	case offlineExitCurrentArea:
		return "memory_gated_current_area"
	default:
		return fmt.Sprintf("unknown_%d", m)
	}
}

func offlineExitLogArgs(machine *offlineExitMachine, state world.State, now time.Time, escapePresses int, saveClicked bool) []any {
	startedElapsed := int64(-1)
	if !machine.startedAt.IsZero() {
		startedElapsed = now.Sub(machine.startedAt).Milliseconds()
	}
	stageElapsed := int64(-1)
	if !machine.stageAt.IsZero() {
		stageElapsed = now.Sub(machine.stageAt).Milliseconds()
	}
	safeTownElapsed := int64(-1)
	if !machine.safeTownSince.IsZero() {
		safeTownElapsed = now.Sub(machine.safeTownSince).Milliseconds()
	}
	return []any{
		"mode", machine.mode.String(),
		"stage", machine.stage.String(),
		"elapsed_ms", startedElapsed,
		"stage_elapsed_ms", stageElapsed,
		"safe_town_elapsed_ms", safeTownElapsed,
		"valid", state.Valid,
		"phase", state.Phase,
		"area_id", state.Area.ID,
		"area", state.Area.Name,
		"identity_valid", state.Identity.Valid,
		"map_seed", state.Identity.MapSeed,
		"map_seed_valid", state.Identity.MapSeed != 0,
		"player_x", state.Player.Position.X,
		"player_y", state.Player.Position.Y,
		"inventory_open", state.UI.InventoryOpen,
		"npc_interact_open", state.UI.NPCInteractOpen,
		"npc_shop_open", state.UI.NPCShopOpen,
		"waypoint_open", state.UI.WaypointOpen,
		"stash_open", state.UI.StashOpen,
		"quit_menu_open", state.UI.QuitMenuOpen,
		"safe_spot_attempts", machine.safeSpotAttempts,
		"escape_presses", escapePresses,
		"save_exit_clicked", saveClicked,
	}
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}
