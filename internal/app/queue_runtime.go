package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/telemetry"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

type queueLifecycleTelemetry func(telemetry.Event) error

type queueRunUnit interface {
	StartOrVerifyGame(context.Context, bool, queueLifecycleTelemetry) error
	VerifySameGame(context.Context) error
	VerifyProfileSkills(context.Context) SupervisorRunResult
	RunToTown(context.Context, SupervisorRunRequest, bool) SupervisorRunResult
	ExitGame(context.Context, SupervisorRunResult, queueLifecycleTelemetry) error
	Close()
}

type queueRunUnitFactory func(string) (queueRunUnit, error)

// CanAdoptQueueGame reports whether a queue may verify and reuse the passive
// monitor's current game instead of entering the character-screen start flow.
// `idle_in_game` after Apply is not enough: Memory must currently show an
// attached, bound game in one of `adoptAreas`. Otherwise StartGame uses the
// offline selector. [RuntimeQueueRunner.StartGame] still proves character and
// town through Memory before any run input.
func CanAdoptQueueGame(state SupervisorState, runtime UIStatusSnapshot, adoptAreas []world.AreaID) bool {
	if state != SupervisorStateIdle && state != SupervisorStateIdleInGame {
		return false
	}
	if runtime.ProcessState != "attached" ||
		!runtime.WindowBound ||
		!runtime.WorldValid ||
		runtime.WorldPhase != world.GamePhaseInGame.String() {
		return false
	}
	for _, area := range adoptAreas {
		if area != world.None && runtime.AreaID == uint32(area) {
			return true
		}
	}
	return false
}

// QueueAdoptAreas lists the towns in which a queue may reuse the already open
// game: Rogue Encampment and the home town of the first queue entry. Only the
// first entry counts, because every later entry starts from a fresh game.
func QueueAdoptAreas(runIDs []string) []world.AreaID {
	areas := []world.AreaID{world.RogueEncampment}
	if len(runIDs) == 0 {
		return areas
	}
	if origin := queueOriginTownAreaForRun(runIDs[0]); origin != world.None && origin != world.RogueEncampment {
		areas = append(areas, origin)
	}
	return areas
}

// FarmQueueLifecycleRunner extends one-run execution with supervisor-owned
// game boundaries. Save & Exit must remain outside [SupervisorRunner.Run].
type FarmQueueLifecycleRunner interface {
	SupervisorRunner
	StartGame(context.Context, SupervisorRunRequest) error
	RevalidateGame(context.Context, SupervisorRunRequest) error
	ExitGame(context.Context, SupervisorRunRequest, SupervisorRunResult) error
	CloseQueue()
}

type farmQueueLifecycleFinisher interface {
	FinishQueue(SupervisorRunResult, SupervisorState) error
}

type farmQueueSessionIdentity interface {
	SessionID() string
}

// RuntimeQueueRunner owns the production game boundary while creating fresh
// run-specific state for every queue entry. Closing one Go runtime never ends
// the D2R game; only [RuntimeQueueRunner.ExitGame] may send Save & Exit.
type RuntimeQueueRunner struct {
	mu              sync.Mutex
	controlMu       sync.RWMutex
	config          *config.Config
	log             *slog.Logger
	publish         func(UIStatusSnapshot)
	initialInGame   bool
	gameOpen        bool
	unitRunID       string
	unit            queueRunUnit
	newUnit         queueRunUnitFactory
	sessionTrace    *telemetry.SessionRecorder
	persistEvents   bool
	pauseAfterRun   func() error
	stopAfterRun    func() error
	runsInGame      int
	skillsVerified  bool
	loadoutResolver *CharacterLoadoutResolver
	frozenLoadout   *CharacterLoadoutSnapshot
	// saveDir löst das Offline-Saveverzeichnis wie der Desktop-Katalog auf
	// (Config, `-mod`-Argument des laufenden Spiels, Saved-Games-Standardpfad).
	saveDir SaveDirectoryResolver
}

// SetStopAfterRunHandler routes the configured orderly-stop hotkey to the
// supervisor without cancelling the active run or releasing input ownership.
func (r *RuntimeQueueRunner) SetStopAfterRunHandler(handler func() error) {
	if r == nil {
		return
	}
	r.controlMu.Lock()
	r.stopAfterRun = handler
	r.controlMu.Unlock()
}

// SetPauseAfterRunHandler routes the configured Pause hotkey to the long-lived
// supervisor intent while a queue worker is active. It deliberately consumes
// the key so route playback is never suspended mid-input.
func (r *RuntimeQueueRunner) SetPauseAfterRunHandler(handler func() error) {
	if r == nil {
		return
	}
	r.controlMu.Lock()
	r.pauseAfterRun = handler
	r.controlMu.Unlock()
}

func (r *RuntimeQueueRunner) requestPauseAfterRun() error {
	r.controlMu.RLock()
	handler := r.pauseAfterRun
	r.controlMu.RUnlock()
	if handler == nil {
		return fmt.Errorf("pause-after-run handler is not configured")
	}
	return handler()
}

func (r *RuntimeQueueRunner) requestStopAfterRun() error {
	r.controlMu.RLock()
	handler := r.stopAfterRun
	r.controlMu.RUnlock()
	if handler == nil {
		return fmt.Errorf("stop-after-run handler is not configured")
	}
	return handler()
}

// NewRuntimeQueueRunner creates the sole production owner for queue game and
// run boundaries. The factory never crosses the app package boundary.
func NewRuntimeQueueRunner(cfg *config.Config, publish func(UIStatusSnapshot)) (*RuntimeQueueRunner, error) {
	if cfg == nil {
		return nil, fmt.Errorf("runtime queue runner requires config")
	}
	runner := &RuntimeQueueRunner{config: cfg, publish: publish, initialInGame: true, persistEvents: true}
	runner.newUnit = runner.newRuntimeUnit
	return runner, nil
}

// SetLogger bindet den Core-Logger. Fehler beim Aufbau des Queue-Runtimes
// entstehen vor dem ersten Unit-Log und wären sonst nur als generischer
// UI-Code sichtbar. Ein nil-Logger bleibt gültig.
func (r *RuntimeQueueRunner) SetLogger(log *slog.Logger) {
	if r == nil {
		return
	}
	r.controlMu.Lock()
	r.log = log
	r.controlMu.Unlock()
}

// SetSaveDirectoryResolver bindet die autoritative Saveverzeichnis-Auflösung für
// die Katalogsuche eines Queue-Unit. Ohne die Bindung liest jeder Unit-Katalog nur
// den Vanilla-Pfad und übersieht Saves, die Mod-Manager wie D2RMM unter
// `mods\<mod>` ablegen; die Charaktersuche fiele dann auf einen synthetischen
// Platzhalter ohne Klasse zurück und der Start bräche mit
// `character class "" is unsupported` ab.
func (r *RuntimeQueueRunner) SetSaveDirectoryResolver(resolver SaveDirectoryResolver) {
	if r == nil {
		return
	}
	r.controlMu.Lock()
	r.saveDir = resolver
	r.controlMu.Unlock()
}

// saveDirectory liefert das gebundene Saveverzeichnis; ein leerer Wert bedeutet
// die statische Config-/Standardauflösung. Ein Auflösungsfehler bleibt fail-safe:
// Er wird geloggt und der Unit startet mit der statischen Auflösung.
func (r *RuntimeQueueRunner) saveDirectory() string {
	r.controlMu.RLock()
	resolver := r.saveDir
	log := r.log
	r.controlMu.RUnlock()
	if resolver == nil {
		return ""
	}
	directory, err := resolver()
	if err != nil {
		if log != nil {
			log.Warn("queue save directory unavailable", "error", err)
		}
		return ""
	}
	return directory
}

// SetLoadoutResolver binds the character loadout authority used when a queue session starts.
func (r *RuntimeQueueRunner) SetLoadoutResolver(resolver *CharacterLoadoutResolver) {
	if r == nil {
		return
	}
	r.controlMu.Lock()
	r.loadoutResolver = resolver
	r.controlMu.Unlock()
}

// BeginQueue resets the per-queue game boundary and freezes the character loadout for the session.
// Only a Memory-confirmed `idle_in_game` start may consume an already open game.
func (r *RuntimeQueueRunner) BeginQueue(initialInGame bool) error {
	if r == nil {
		return fmt.Errorf("queue runtime missing")
	}
	r.controlMu.RLock()
	resolver := r.loadoutResolver
	r.controlMu.RUnlock()
	if r.config != nil && strings.TrimSpace(r.config.Session.Character) != "" && resolver == nil {
		return fmt.Errorf("freeze queue loadout: character loadout resolver is unavailable")
	}
	var frozen *CharacterLoadoutSnapshot
	if resolver != nil {
		if r.config == nil {
			return fmt.Errorf("freeze queue loadout: runtime config is unavailable")
		}
		snapshot, err := resolver.Resolve(r.config.Session.Character)
		if err != nil {
			return fmt.Errorf("freeze queue loadout: %w", err)
		}
		clone := CloneCharacterLoadoutSnapshot(snapshot)
		frozen = &clone
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeUnitLocked()
	r.initialInGame = initialInGame
	r.gameOpen = false
	r.runsInGame = 0
	r.skillsVerified = false
	r.frozenLoadout = frozen
	return nil
}

// StartGame starts and verifies one game, or consumes exactly the confirmed
// game supplied by `idle_in_game`. It never executes a farming run.
func (r *RuntimeQueueRunner) StartGame(ctx context.Context, request SupervisorRunRequest) error {
	if r == nil {
		return fmt.Errorf("queue runtime missing")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runsInGame = 0
	unit, err := r.ensureUnitLocked(request.DefinitionID)
	if err != nil {
		r.controlMu.RLock()
		log := r.log
		r.controlMu.RUnlock()
		if log != nil {
			log.Error("queue game start failed", "run", request.DefinitionID, "stage", "unit_construction", "error", err)
		}
		return err
	}
	if r.persistEvents && r.sessionTrace == nil {
		r.sessionTrace, err = telemetry.NewSessionRecorderWithContext(r.config.Telemetry.Directory, telemetry.SessionRecorderContext{
			Mode: telemetry.HistoryModeProductiveFarming, Character: r.config.Session.Character,
			Difficulty: r.config.Session.Difficulty, GameVersion: r.config.Memory.GameVersion,
		})
		if err != nil {
			return fmt.Errorf("start queue telemetry: %w", err)
		}
		if err := r.sessionTrace.Emit(telemetry.Event{Event: telemetry.SessionStarted, MaxRuns: r.config.Session.MaxRuns, MaxDurationMs: int64(r.config.Session.MaxDurationMs)}); err != nil {
			return fmt.Errorf("emit queue session start: %w", err)
		}
	}
	if err := unit.StartOrVerifyGame(ctx, r.initialInGame, r.lifecycleTelemetry(request)); err != nil {
		return fmt.Errorf("start queue game: %w", err)
	}
	if r.sessionTrace != nil {
		if err := r.sessionTrace.Emit(queueTelemetryEvent(telemetry.GameStarted, request)); err != nil {
			return fmt.Errorf("emit queue game start: %w", err)
		}
	}
	r.initialInGame = false
	r.gameOpen = true
	return nil
}

// RevalidateGame proves that a paused queue still owns the same safe open game
// before any next-run input is allowed.
func (r *RuntimeQueueRunner) RevalidateGame(ctx context.Context, request SupervisorRunRequest) error {
	if r == nil {
		return fmt.Errorf("queue runtime missing")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.gameOpen {
		return fmt.Errorf("%s", SupervisorReasonPausedGameLost)
	}
	unit, err := r.ensureUnitLocked(request.DefinitionID)
	if err != nil {
		return err
	}
	if err := unit.VerifySameGame(ctx); err != nil {
		return fmt.Errorf("%s: %w", SupervisorReasonPausedGameLost, err)
	}
	return nil
}

// Run executes exactly one fresh run through loot and the safe Town handoff.
// Game start and Save & Exit are deliberately outside this method.
func (r *RuntimeQueueRunner) Run(ctx context.Context, request SupervisorRunRequest) SupervisorRunResult {
	if r == nil {
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: "queue_runtime_missing", ExitAuthorization: ExitAuthorizationNone}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.gameOpen {
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: "queue_game_not_active", ExitAuthorization: ExitAuthorizationNone}
	}
	unit, err := r.ensureUnitLocked(request.DefinitionID)
	if err != nil {
		return queueRuntimeTerminal(fmt.Errorf("initialize queue run %q: %w", request.DefinitionID, err))
	}
	if err := unit.VerifySameGame(ctx); err != nil {
		return queueRuntimeTerminal(fmt.Errorf("verify queue game: %w", err))
	}
	if !r.skillsVerified {
		gate := unit.VerifyProfileSkills(ctx)
		if gate.Disposition != "" {
			return gate
		}
		r.skillsVerified = true
	}
	if r.persistEvents && r.sessionTrace == nil {
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: "telemetry_failed", ExitAuthorization: ExitAuthorizationNone}
	}
	if r.sessionTrace != nil {
		request.SessionID = r.sessionTrace.SessionID()
		if err := r.sessionTrace.Emit(queueTelemetryEvent(telemetry.RunStarted, request)); err != nil {
			return SupervisorRunResult{Disposition: QueueRunStop, Reason: "telemetry_failed", ExitAuthorization: ExitAuthorizationNone}
		}
	}
	result := unit.RunToTown(ctx, request, r.runsInGame > 0)
	r.runsInGame++
	if r.sessionTrace != nil {
		terminal := queueRunTelemetryEvent(result, request)
		if result.Detail != "" {
			terminal.Name = result.Detail
		}
		if err := r.sessionTrace.Emit(terminal); err != nil {
			return SupervisorRunResult{Disposition: QueueRunStop, Reason: "telemetry_failed", ExitAuthorization: result.ExitAuthorization}
		}
	}
	return result
}

func queueRunTelemetryEvent(result SupervisorRunResult, request SupervisorRunRequest) telemetry.Event {
	event := queueTelemetryEvent(queueRunTerminalEvent(result), request)
	event.Reason = result.Reason
	event.ReasonParams = maps.Clone(result.ReasonParams)
	event.OriginalReason = result.OriginalReason
	event.RecoveryReason = result.RecoveryReason
	event.ExitAuthorization = string(result.ExitAuthorization)
	event.Retry = request.Retry
	return event
}

// ExitGame performs the one supervisor-authorized Save-&-Exit boundary. Calls
// after a confirmed exit are idempotent and send no additional input.
func (r *RuntimeQueueRunner) ExitGame(ctx context.Context, request SupervisorRunRequest, result SupervisorRunResult) error {
	if r == nil {
		return fmt.Errorf("queue runtime missing")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.gameOpen {
		return nil
	}
	unit, err := r.ensureUnitLocked(request.DefinitionID)
	if err != nil {
		return err
	}
	if err := unit.ExitGame(ctx, result, r.lifecycleTelemetry(request)); err != nil {
		return fmt.Errorf("exit queue game (%s): %w", result.Reason, err)
	}
	if r.sessionTrace != nil {
		exited := queueTelemetryEvent(telemetry.GameExited, request)
		exited.Reason = result.Reason
		exited.OriginalReason = result.OriginalReason
		exited.RecoveryReason = result.RecoveryReason
		exited.ExitAuthorization = string(result.ExitAuthorization)
		exited.Retry = request.Retry
		if err := r.sessionTrace.Emit(exited); err != nil {
			return fmt.Errorf("emit queue game exit: %w", err)
		}
	}
	r.gameOpen = false
	r.runsInGame = 0
	return nil
}

func (r *RuntimeQueueRunner) lifecycleTelemetry(request SupervisorRunRequest) queueLifecycleTelemetry {
	return func(event telemetry.Event) error {
		if r == nil || r.sessionTrace == nil {
			return nil
		}
		queueIndex, queueCycle := request.QueueIndex, request.Cycle
		event.RunID = request.ExecutionID
		event.GameID = request.GameID
		event.Run = request.DefinitionID
		event.QueueIndex = &queueIndex
		event.QueueCycle = &queueCycle
		event.Retry = request.Retry
		return r.sessionTrace.Emit(event)
	}
}

// CloseQueue releases current run resources without sending D2R input.
func (r *RuntimeQueueRunner) CloseQueue() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeUnitLocked()
	if r.sessionTrace != nil {
		_ = r.sessionTrace.Close()
		r.sessionTrace = nil
	}
	r.gameOpen = false
	r.runsInGame = 0
	r.skillsVerified = false
	r.frozenLoadout = nil
}

// FinishQueue schreibt genau ein terminales Schema-3-Sessionereignis vor dem Close.
func (r *RuntimeQueueRunner) FinishQueue(result SupervisorRunResult, state SupervisorState) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessionTrace == nil {
		return nil
	}
	event := telemetry.SessionCompleted
	if state == SupervisorStateStoppedError {
		event = telemetry.SessionFailed
	} else if result.Reason == string(SupervisorReasonEmergencyStopRequested) || result.Reason == "stop_after_run" {
		event = telemetry.SessionStopped
	}
	if err := r.sessionTrace.Emit(telemetry.Event{Event: event, Reason: result.Reason, ReasonParams: maps.Clone(result.ReasonParams)}); err != nil {
		return fmt.Errorf("emit queue session terminal: %w", err)
	}
	return nil
}

// SessionID returns the productive session identity while the recorder is open.
func (r *RuntimeQueueRunner) SessionID() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessionTrace == nil {
		return ""
	}
	return r.sessionTrace.SessionID()
}

func queueTelemetryEvent(name telemetry.EventName, request SupervisorRunRequest) telemetry.Event {
	event := telemetry.Event{Event: name, GameID: request.GameID}
	if name != telemetry.RunStarted && name != telemetry.RunCompleted && name != telemetry.RunAborted && name != telemetry.RunFailed {
		// Game-Grenzen gehören zur Session und dürfen nicht zufällig den gerade
		// verfügbaren Run-Kontext übernehmen. Nur Run-Lifecycle-Events tragen die
		// Korrelations-ID und Queueposition des konkreten Versuchs.
		return event
	}
	queueIndex, queueCycle := request.QueueIndex, request.Cycle
	event.RunID, event.Run = request.ExecutionID, request.DefinitionID
	event.QueueIndex, event.QueueCycle = &queueIndex, &queueCycle
	return event
}

func (r *RuntimeQueueRunner) ensureUnitLocked(runID string) (queueRunUnit, error) {
	if r.unit != nil && r.unitRunID == runID {
		return r.unit, nil
	}
	r.closeUnitLocked()
	if r.newUnit == nil {
		return nil, fmt.Errorf("queue run unit factory is required")
	}
	unit, err := r.newUnit(runID)
	if err != nil {
		return nil, err
	}
	if unit == nil {
		return nil, fmt.Errorf("queue run unit factory returned nil")
	}
	r.unit = unit
	r.unitRunID = runID
	return unit, nil
}

func (r *RuntimeQueueRunner) closeUnitLocked() {
	if r.unit != nil {
		r.unit.Close()
	}
	r.unit = nil
	r.unitRunID = ""
}

func (r *RuntimeQueueRunner) newRuntimeUnit(runID string) (queueRunUnit, error) {
	cfg := *r.config
	cfg.Session = r.config.Session
	cfg.Session.Enabled = true
	cfg.Session.Run = runID
	opts := Options{SaveDirectory: r.saveDirectory()}
	if r.frozenLoadout != nil {
		clone := CloneCharacterLoadoutSnapshot(*r.frozenLoadout)
		opts.Loadout = &clone
	}
	runtime, err := New(&cfg, opts)
	if err != nil {
		return nil, err
	}
	runtime.runReadinessPending = true
	runtime.SetUIStatusPublisher(r.publish)
	runtime.setPauseHotkeyHandler(r.requestPauseAfterRun)
	runtime.setStopAfterRunHotkeyHandler(r.requestStopAfterRun)
	return &runtimeQueueUnit{runtime: runtime}, nil
}

type runtimeQueueUnit struct {
	runtime *Runtime
}

const (
	queueReasonRetryReturnFailed = "retry_return_failed"
	// queuePreStartExitProbeTimeout begrenzt die Suche nach einem belegten
	// In-Game-Zustand, bevor die Queue den Charakterbildschirm erwartet. Ohne
	// belegten Zustand entscheidet der Selektor mit seiner eigenen Wartezeit.
	queuePreStartExitProbeTimeout = 3 * time.Second
)

func (u *runtimeQueueUnit) StartOrVerifyGame(ctx context.Context, alreadyActive bool, emit queueLifecycleTelemetry) error {
	u.runtime.Log.Info("queue game lifecycle start", "adopt_existing_game", alreadyActive)
	if alreadyActive {
		// Ein übernommenes Spiel bleibt in seiner Stadt: der Adopt-Pfad erlaubt
		// Rogue Encampment und die Heimatstadt des Runs. Dienste am Akt-1-Town-
		// Graphen (Merc-Rettung, Cow-Restock) lehnt die Readiness danach selbst ab.
		if err := u.runtime.verifyActiveQueueGame(ctx, true); err == nil {
			return u.finishVerifiedQueueGame(ctx, true)
		} else if !isMissingActiveQueueGame(err) {
			u.runtime.Log.Error("queue game lifecycle start failed", "stage", "active_game_verification", "error", err)
			return err
		} else {
			u.runtime.Log.Info("queue game adopt unavailable, starting from character screen", "error", err)
		}
	}
	// Ein noch offenes Spiel darf nicht stillschweigend vor dem Selektor
	// stehen bleiben: `adopt_existing_game=false` würde sonst bis zum
	// Selektor-Timeout warten, obwohl der Bot es selbst beenden kann.
	if err := u.leaveOpenGameForStart(ctx); err != nil {
		u.runtime.Log.Error("queue game lifecycle start failed", "stage", "pre_start_exit", "error", err)
		return &preStartExitError{err: err}
	}
	catalog, err := ResolveCharacterCatalogIn(u.runtime.Config, u.runtime.Options.SaveDirectory)
	if err != nil {
		return fmt.Errorf("resolve queue character selection: %w", err)
	}
	selection, err := configuredQueueCharacterSelection(u.runtime.Config, catalog)
	if err != nil {
		return err
	}
	// Queue starts must not depend on whichever offline save D2R happened to
	// leave selected. Reuse the bounded Home/Down selector that onboarding
	// already validated, then keep its visual and post-entry Memory gates.
	if err = u.runtime.ApplyCharacterSelection(ctx, selection); err != nil {
		u.runtime.Log.Error("queue game lifecycle start failed", "stage", "character_selection", "error", err)
		return err
	}
	fresh, err := u.runtime.verifyFreshQueueGame(ctx)
	if err != nil {
		u.runtime.Log.Error("queue game lifecycle start failed", "stage", "fresh_game_verification", "error", err)
		return err
	}
	if err := u.normalizeFreshQueueGame(ctx, fresh, emit); err != nil {
		u.runtime.Log.Error("queue game lifecycle start failed", "stage", "start_town_normalization", "start_area_id", fresh.AreaID, "error", err)
		return &startTownNormalizationError{err: err}
	}
	if err := u.runtime.verifyActiveQueueGame(ctx, true); err != nil {
		u.runtime.Log.Error("queue game lifecycle start failed", "stage", "active_game_verification", "error", err)
		return err
	}
	return u.finishVerifiedQueueGame(ctx, false)
}

// leaveOpenGameForStart beendet ein noch offenes Spiel, bevor die Queue den
// Charakterbildschirm erwartet. Der Lauf-Exit bleibt dabei unverändert
// fail-closed: nur ein belegter In-Game-Zustand geht in die Exit-Maschine,
// Loading und Unknown bleiben beim Selektor, und ein nicht lesbarer Snapshot
// verlagert die Entscheidung auf dessen begrenzte Wartezeit.
func (u *runtimeQueueUnit) leaveOpenGameForStart(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, queuePreStartExitProbeTimeout)
	defer cancel()
	state := &runState{}
	ticker := time.NewTicker(time.Duration(max(1, u.runtime.Config.Runtime.PollIntervalMs)) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-probeCtx.Done():
			return nil
		case <-ticker.C:
			if err := u.runtime.pollQueueSnapshot(probeCtx, state); err != nil && !errors.Is(err, context.Canceled) {
				u.runtime.Log.Info("queue start precondition probe unavailable", "error", err)
				return nil
			}
			current := u.runtime.World.Current()
			if current.Phase != world.GamePhaseInGame || !current.Valid {
				if current.Phase != world.GamePhaseUnknown {
					return nil
				}
				continue
			}
			u.runtime.Log.Info("queue start precondition: leaving open game",
				"area", current.Area.Name,
				"area_id", current.Area.ID,
				"character", current.Identity.CharacterName,
				"map_seed", current.Identity.MapSeed,
			)
			return u.runtime.runOfflineExit(ctx, offlineExitCurrentArea)
		}
	}
}

type preStartExitError struct{ err error }

func (e *preStartExitError) Error() string {
	return fmt.Sprintf("pre-start exit: %v", e.err)
}

func (e *preStartExitError) Unwrap() error { return e.err }

func (u *runtimeQueueUnit) normalizeFreshQueueGame(ctx context.Context, fresh sessionGameVerification, emit queueLifecycleTelemetry) error {
	act, normalize, err := freshGameOriginAct(fresh.AreaID)
	if err != nil || !normalize {
		return err
	}
	state := u.runtime.World.Current()
	if u.runtime.keepsFreshOriginTown(state, fresh.AreaID) {
		// Der Run startet direkt in seiner Heimatstadt: der Spawn-Egress des
		// Reise-Schritts übernimmt den Weg zum Wegpunkt, und der doppelte
		// Umweg über Rogue Encampment entfällt.
		u.runtime.Log.Info("fresh game keeps run origin town",
			"run", u.runtime.Config.Session.Run, "act", act, "area_id", fresh.AreaID)
		return nil
	}
	startedAt := time.Now()
	started := telemetry.Event{
		Event: telemetry.StartTownNormalizationStarted, Act: string(act), AreaID: uint32(fresh.AreaID),
		RouteFile: town.SystemEgressSpawnFilename, PlayerX: state.Player.Position.X, PlayerY: state.Player.Position.Y,
	}
	if err = emit(started); err != nil {
		return fmt.Errorf("emit start-town normalization start: %w", err)
	}
	u.runtime.setRecoveryStep("start_town_normalization")
	defer u.runtime.setRecoveryStep("")
	egress, _, err := u.runtime.systemEgressConfig(act)
	if err != nil {
		return emitStartTownNormalizationFailure(emit, started, startedAt, err)
	}
	route, err := town.LoadSystemEgressRoute(u.runtime.Config.ResolvePath(egress.RoutesDirectory + "/" + town.SystemEgressSpawnFilename))
	if err != nil {
		return emitStartTownNormalizationFailure(emit, started, startedAt, fmt.Errorf("load fresh game spawn egress for %s: %w", act, err))
	}
	if err := u.runtime.normalizeFreshQueueGame(ctx, fresh.AreaID); err != nil {
		return emitStartTownNormalizationFailure(emit, started, startedAt, err)
	}
	completed := started
	completed.Event = telemetry.StartTownNormalizationCompleted
	completed.RouteLayoutFingerprint = route.Contract.LayoutFingerprint.Hash
	completed.WaypointTarget = string(pathing.WaypointTargetRogueEncampment)
	completed.TargetAreaID = uint32(world.RogueEncampment)
	completed.Confirmed = true
	completed.ElapsedMs = time.Since(startedAt).Milliseconds()
	if err := emit(completed); err != nil {
		return fmt.Errorf("emit start-town normalization completion: %w", err)
	}
	return nil
}

func emitStartTownNormalizationFailure(emit queueLifecycleTelemetry, started telemetry.Event, startedAt time.Time, cause error) error {
	failed := started
	failed.Event = telemetry.StartTownNormalizationFailed
	failed.Reason = "start_town_normalization_failed"
	failed.RecoveryReason = startTownNormalizationFailureReason(cause)
	failed.ElapsedMs = time.Since(startedAt).Milliseconds()
	if emitErr := emit(failed); emitErr != nil {
		return fmt.Errorf("normalize fresh game town: %v; emit failure: %w", cause, emitErr)
	}
	return cause
}

type startTownNormalizationError struct{ err error }

func (e *startTownNormalizationError) Error() string {
	return fmt.Sprintf("start-town normalization: %v", e.err)
}

func (e *startTownNormalizationError) Unwrap() error { return e.err }

func startTownNormalizationFailureReason(err error) string {
	switch {
	case errors.Is(err, pathing.ErrRouteNotFound):
		return "spawn_route_missing"
	case errors.Is(err, pathing.ErrRouteStartMismatch):
		return "spawn_position_mismatch"
	case errors.Is(err, pathing.ErrRouteLayoutMismatch):
		return "layout_mismatch"
	case errors.Is(err, pathing.ErrLayoutAnchorsUnavailable):
		return "layout_anchors_unavailable"
	case errors.Is(err, context.DeadlineExceeded):
		return "start_town_normalization_timeout"
	default:
		return "start_town_normalization_failed"
	}
}

func (u *runtimeQueueUnit) finishVerifiedQueueGame(ctx context.Context, alreadyActive bool) error {
	// D2R carries `/players` into every later game of the same client process,
	// so a game that inherits the value skips the fade wait entirely; only a
	// fresh process or a changed loadout value pays it. A character without the
	// `adjust_players` opt-in never sends the command and never waits.
	skipPlayers := !LoadoutAdjustPlayers(u.runtime.Options.Loadout) ||
		u.runtime.offlinePlayersAlreadyApplied(LoadoutPlayers(u.runtime.Options.Loadout))
	if delay := offlinePlayersFadeDelay(alreadyActive); delay > 0 && !skipPlayers {
		u.runtime.Log.Info("offline players waiting for game fade", "settle_ms", delay.Milliseconds())
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return fmt.Errorf("wait for offline players game fade: %w", ctx.Err())
		}
	}
	if err := u.runtime.applyOfflinePlayersCommand(); err != nil {
		u.runtime.Log.Error("queue game lifecycle start failed", "stage", "offline_players", "error", err)
		return err
	}
	u.rearmRunReadinessForNewGame(alreadyActive)
	return nil
}

func isMissingActiveQueueGame(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return errors.Is(err, context.DeadlineExceeded)
	}
	msg := err.Error()
	return strings.Contains(msg, "expected in_game") || strings.Contains(msg, "context deadline exceeded")
}

func (u *runtimeQueueUnit) rearmRunReadinessForNewGame(alreadyActive bool) {
	if u == nil || u.runtime == nil || alreadyActive {
		return
	}
	// A retry may reuse the same runtime unit after Save & Exit. Rearm only
	// at the verified new-game boundary so dead-Merc recovery and Cow start
	// reserve run again without repeating preparation between same-game runs.
	u.runtime.runReadinessPending = true
	// The new game restarts the hireling cold-start grace; inheriting the failed
	// attempt would make an unreadable Merc fail instantly instead of retrying.
	u.runtime.runReadinessMercSince = time.Time{}
}

func configuredQueueCharacterSelection(cfg *config.Config, catalog CharacterCatalog) (CharacterSelectionRequest, error) {
	if cfg == nil {
		return CharacterSelectionRequest{}, fmt.Errorf("queue character selection requires config")
	}
	for _, entry := range catalog.Characters {
		if !strings.EqualFold(entry.Name, cfg.Session.Character) {
			continue
		}
		if entry.ExpectedClass == "" {
			// Ein Katalog ohne lesbaren Save (z. B. falsches Verzeichnis) liefert
			// nur einen Platzhalter mit Gründen statt einer Klasse.
			return CharacterSelectionRequest{}, fmt.Errorf("queue character %q has no readable offline save in the character catalog (reasons: %s)", cfg.Session.Character, strings.Join(entry.Reasons, ","))
		}
		return CharacterSelectionRequest{
			Character: entry.Name, Difficulty: cfg.Session.Difficulty,
			CatalogRevision: catalog.Revision, CharacterCount: len(catalog.Characters),
			AnchorPath: entry.AnchorPath, ExpectedClass: entry.ExpectedClass,
		}, nil
	}
	return CharacterSelectionRequest{}, fmt.Errorf("queue character %q is missing from the offline save catalog", cfg.Session.Character)
}

func (u *runtimeQueueUnit) VerifySameGame(ctx context.Context) error {
	// Ein frisch erzeugtes Spiel darf in Akt 1 oder in der Heimatstadt des Runs
	// stehen. Beide Startstädte sind gültig: Akt 1 nach dem Town-Handoff einer
	// Folgerunde, die Heimatstadt bei ausgelassener Akt-1-Normalisierung. Das
	// übernommene Spiel akzeptiert dieselben Startstädte, damit ein Start aus der
	// laufenden Stadt nicht erst in die Akt-1-Stadt zurückmuss.
	return u.runtime.verifyActiveQueueGame(ctx, true)
}

func (u *runtimeQueueUnit) VerifyProfileSkills(ctx context.Context) SupervisorRunResult {
	profileID, err := u.runtime.resolvedCombatProfileID()
	if err != nil {
		u.runtime.Log.Error("profile skills gate resolve failed", "error", err)
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: reasonProfileSkillsReadUnavailable, ExitAuthorization: ExitAuthorizationMemoryGatedCurrentArea}
	}
	profileCfg, ok := u.runtime.Config.Profiles[profileID]
	if !ok {
		u.runtime.Log.Error("profile skills gate missing profile", "profile", profileID)
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: reasonProfileSkillsReadUnavailable, ExitAuthorization: ExitAuthorizationMemoryGatedCurrentArea}
	}
	return u.runtime.verifyProfileSkillsOnce(ctx, profileID, profileCfg.RequiredSkills)
}

func (u *runtimeQueueUnit) RunToTown(ctx context.Context, request SupervisorRunRequest, sameGameContinuation bool) SupervisorRunResult {
	u.runtime.Tasks.Reset("queue_run_start")
	u.runtime.mercenaryDeath.reset()
	if sameGameContinuation {
		// The prior run's verified Town handoff replaces the new-game settle
		// delay. The hook action itself remains run-scoped and still executes.
		u.runtime.Profile.SkipInitialDelay(profile.HookTownReady)
	}
	if _, err := u.runtime.prepareSessionRun(request); err != nil {
		return queueRuntimeTerminal(fmt.Errorf("prepare queue run: %w", err))
	}
	u.runtime.productiveRunActive = true
	taskResult, runErr := u.runtime.runTaskToTerminal(ctx)
	u.runtime.productiveRunActive = false
	var result SupervisorRunResult
	if runErr != nil {
		var readinessErr *runReadinessError
		if errors.As(runErr, &readinessErr) {
			// Ein Readiness-Fehler stoppt die Queue. Ohne Log bliebe der Grund für
			// den Operator unsichtbar und der Bot stünde scheinbar still.
			u.runtime.Log.Error("queue run readiness failed", "run", request.DefinitionID, "reason", readinessErr.reason)
			result = SupervisorRunResult{Disposition: QueueRunStop, Reason: readinessErr.reason, ExitAuthorization: ExitAuthorizationNone}
		} else {
			result = queueRuntimeTerminal(fmt.Errorf("execute queue run: %w", runErr))
		}
	} else if taskResult.Outcome == tasks.RunOutcomeSuccess {
		result = SupervisorRunResult{Disposition: QueueRunAdvance, ExitAuthorization: u.successExitAuthorization()}
	} else {
		state := world.State{}
		if u.runtime.World != nil {
			state = u.runtime.World.Current()
		}
		var recoveryErr error
		result, recoveryErr = classifyFailedQueueRun(ctx, request.DefinitionID, taskResult.Reason, u.runtime.Config.Session.RetryClasses, state, u.runtime.runRetryReturnToTown)
		result.ReasonParams = maps.Clone(taskResult.ReasonParams)
		if recoveryErr != nil {
			u.runtime.Log.Error("controlled retry return failed", "run", request.DefinitionID, "reason", taskResult.Reason, "error", recoveryErr)
		}
	}
	if err := u.runtime.finishSessionRunTelemetry(result); err != nil {
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: "telemetry_failed", ExitAuthorization: result.ExitAuthorization}
	}
	return result
}

// successExitAuthorization liefert die Exit-Freigabe für einen erfolgreichen
// Lauf. Läufe mit fremder Heimatstadt übergeben und beenden dort; der
// Speicherbeweis aus Areal, Identität und Seed ersetzt den Akt-1-Zwang, der
// jede Runde unnötig nach Rogue Encampment führte. Ein unbestätigter Zustand
// fällt auf die strenge Freigabe zurück, damit der Supervisor den Handoff
// erneut prüft statt ihn stillschweigend zu überspringen.
func (u *runtimeQueueUnit) successExitAuthorization() ExitAuthorization {
	if u == nil || u.runtime == nil || u.runtime.World == nil {
		return ExitAuthorizationVerifiedRogueTown
	}
	return successExitAuthorizationFor(u.runtime.World.Current())
}

// successExitAuthorizationFor bewertet den Endzustand eines erfolgreichen
// Laufs. Nur ein bestätigtes In-Game-Areal mit Identität und Seed erlaubt die
// memory-gated Freigabe; alles andere fällt auf die strenge Rogue-Prüfung
// zurück.
func successExitAuthorizationFor(state world.State) ExitAuthorization {
	if !state.Valid || state.Phase != world.GamePhaseInGame || state.Area.ID == world.None ||
		!state.Identity.Valid || state.Identity.MapSeed == 0 {
		return ExitAuthorizationVerifiedRogueTown
	}
	if state.Area.ID == world.RogueEncampment {
		return ExitAuthorizationVerifiedRogueTown
	}
	return ExitAuthorizationMemoryGatedCurrentArea
}

func isMandatoryControlledExit(reason string) bool {
	return reason == reasonMercenaryDiedDuringRun || reason == "combat_resource_exhausted" || reason == string(tasks.RouteThreatReasonManaRecoveryFailed)
}

func isDirectCurrentAreaRetry(reason string) bool {
	// A death already rebuilt the world on the next run: the body waits in town
	// and the same queue index must resume there instead of stopping the session.
	// too_far from the town waypoint means the character is in town but cannot
	// reach the waypoint (terrain obstacle). Exit and re-enter spawns near it.
	return reason == "town_portal_enter_failed" || reason == "cow_return_portal_failed" || reason == "player_died" || reason == "too_far"
}

// classifyFailedQueueRun maps a productive task failure onto a supervisor
// disposition. A failed hover-confirmed Town Portal click already exhausted its
// one-shot teleport retry; recasting via retry-return would stand on the same
// loot pile. Skip straight to a memory-gated Save & Exit and the same queue index.
func classifyFailedQueueRun(ctx context.Context, _ string, reason string, retryClasses []string, state world.State, recoverToTown func(context.Context) error) (SupervisorRunResult, error) {
	if isTerminalMercenaryFailure(reason) {
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: reason, ExitAuthorization: ExitAuthorizationNone}, nil
	}
	if isDirectCurrentAreaRetry(reason) {
		return SupervisorRunResult{Disposition: QueueRunRetryCurrent, Reason: reason, ExitAuthorization: ExitAuthorizationMemoryGatedCurrentArea}, nil
	}
	if isMandatoryControlledExit(reason) || isRestartableSessionFailure(reason, retryClasses) {
		return restartableFailureResult(ctx, reason, state, recoverToTown)
	}
	return SupervisorRunResult{Disposition: QueueRunStop, Reason: reason, ExitAuthorization: ExitAuthorizationNone}, nil
}

func verifiedRogueTown(state world.State) bool {
	return state.Valid && state.Phase == world.GamePhaseInGame && state.Area.ID == world.RogueEncampment
}

// verifiedTown meldet eine bestätigte Stadt als aktuellen Aufenthaltsort. Der
// Retry-Rückweg setzt ein Feldareal voraus und bricht in jeder Stadt mit
// `unexpected_area` ab; wer bereits in einer Stadt steht, braucht kein
// Stadtportal, sondern nur den memory-gated Save & Exit in dasselbe Queue-Element.
func verifiedTown(state world.State) bool {
	return state.Valid && state.Phase == world.GamePhaseInGame && state.Area.ID.IsTown() && offlineExitContextProven(state)
}

func restartableFailureResult(ctx context.Context, reason string, state world.State, recoverToTown func(context.Context) error) (SupervisorRunResult, error) {
	// Stash-approach failures already stand in Rogue Encampment. Casting a
	// recovery Town Portal from town would be the wrong recovery and can fail
	// closed. Skip straight to the verified-town Save & Exit retry.
	if verifiedRogueTown(state) {
		return SupervisorRunResult{Disposition: QueueRunRetryCurrent, Reason: reason, ExitAuthorization: ExitAuthorizationVerifiedRogueTown}, nil
	}
	// Dasselbe gilt für jede andere bestätigte Stadt, etwa die fremde Heimatstadt
	// des Runs: Ein Stadtportal aus der Stadt heraus kann nur scheitern. Der
	// memory-gated Exit baut das Spiel neu auf, und die Readiness des neuen
	// Spiels übernimmt Merc-Rettung und Stadtdienste.
	if verifiedTown(state) {
		return SupervisorRunResult{Disposition: QueueRunRetryCurrent, Reason: reason, ExitAuthorization: ExitAuthorizationMemoryGatedCurrentArea}, nil
	}
	return controlledRetryResult(ctx, reason, recoverToTown)
}

func controlledRetryResult(ctx context.Context, reason string, recoverToTown func(context.Context) error) (SupervisorRunResult, error) {
	if recoverToTown == nil {
		return SupervisorRunResult{
			Disposition: QueueRunRetryCurrent, Reason: queueReasonRetryReturnFailed,
			OriginalReason: reason, RecoveryReason: "retry_return_not_wired", ExitAuthorization: ExitAuthorizationMemoryGatedCurrentArea,
		}, errors.New("controlled retry return is not wired")
	}
	if err := recoverToTown(ctx); err != nil {
		return SupervisorRunResult{
			Disposition: QueueRunRetryCurrent, Reason: queueReasonRetryReturnFailed,
			OriginalReason: reason, RecoveryReason: retryReturnFailureReason(err), ExitAuthorization: ExitAuthorizationMemoryGatedCurrentArea,
		}, fmt.Errorf("controlled retry return: %w", err)
	}
	return SupervisorRunResult{Disposition: QueueRunRetryCurrent, Reason: reason, ExitAuthorization: ExitAuthorizationVerifiedRogueTown}, nil
}

type retryReturnFailure struct {
	Reason string
	Err    error
}

// Error describes the stable recovery reason with its underlying cause.
func (e *retryReturnFailure) Error() string {
	if e == nil {
		return "retry return failed"
	}
	if e.Err == nil {
		return e.Reason
	}
	return fmt.Sprintf("%s: %v", e.Reason, e.Err)
}

// Unwrap exposes the underlying controlled-return failure.
func (e *retryReturnFailure) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func retryReturnFailureReason(err error) string {
	var failure *retryReturnFailure
	if errors.As(err, &failure) && failure.Reason != "" {
		return failure.Reason
	}
	return "retry_return_execution_failed"
}

func (u *runtimeQueueUnit) ExitGame(ctx context.Context, result SupervisorRunResult, emit queueLifecycleTelemetry) error {
	// Ein Fehlschlag klassifiziert seine Freigabe vor der Rettung in die
	// Heimatstadt. Endet der Lauf stattdessen in seiner fremden Heimatstadt oder
	// im Feld (letzter Eintrag ohne Stadtportal, Stop nach dem Lauf), passt der
	// Exit-Besitzer die Freigabe an den belegten Weltzustand an; sonst würde der
	// Exit auf Akt 1 warten und ablaufen.
	result.ExitAuthorization = u.resolveExitAuthorization(result.ExitAuthorization)
	mode, err := offlineExitModeForAuthorization(result.ExitAuthorization)
	if err != nil {
		return err
	}
	if result.ExitAuthorization != ExitAuthorizationMemoryGatedCurrentArea {
		return u.runtime.runOfflineExit(ctx, mode)
	}
	u.runtime.setRecoveryStep("direct_exit")
	defer u.runtime.setRecoveryStep("")
	startedAt := time.Now()
	state := u.runtime.World.Current()
	event := telemetry.Event{
		Event: telemetry.DirectExitStarted, AreaID: uint32(state.Area.ID), Reason: result.Reason,
		OriginalReason: result.OriginalReason, RecoveryReason: result.RecoveryReason,
		ExitAuthorization: string(result.ExitAuthorization),
	}
	if err := emit(event); err != nil {
		return fmt.Errorf("emit direct exit start: %w", err)
	}
	if err := u.runtime.runOfflineExit(ctx, mode); err != nil {
		failed := event
		failed.Event = telemetry.DirectExitFailed
		failed.ElapsedMs = time.Since(startedAt).Milliseconds()
		failed.Reason = "game_exit_failed"
		if emitErr := emit(failed); emitErr != nil {
			return fmt.Errorf("direct exit: %v; emit failure: %w", err, emitErr)
		}
		return err
	}
	completed := event
	completed.Event = telemetry.DirectExitCompleted
	completed.ElapsedMs = time.Since(startedAt).Milliseconds()
	completed.Confirmed = true
	if err := emit(completed); err != nil {
		return fmt.Errorf("emit direct exit completion: %w", err)
	}
	return nil
}

// resolveExitAuthorization hebt eine Rogue-Freigabe auf die memory-gated
// Freigabe an, wenn der Lauf in einem belegten In-Game-Areal endet (Heimatstadt
// oder Feldareal). Areal, Identität und Seed müssen dabei bestätigt sein; jeder
// andere Zustand behält die strenge Freigabe, damit der Exit nur bei echten
// Zweifeln fehlschließt.
func (u *runtimeQueueUnit) resolveExitAuthorization(authorization ExitAuthorization) ExitAuthorization {
	if authorization != ExitAuthorizationVerifiedRogueTown || u == nil || u.runtime == nil || u.runtime.World == nil {
		return authorization
	}
	return exitAuthorizationForState(authorization, u.runtime.World.Current())
}

// exitAuthorizationForState passt eine strenge Freigabe an den belegten
// Weltzustand an. Nur ein bestätigtes In-Game-Areal außerhalb von Rogue
// Encampment ersetzt den Akt-1-Zwang.
func exitAuthorizationForState(authorization ExitAuthorization, state world.State) ExitAuthorization {
	if authorization != ExitAuthorizationVerifiedRogueTown || !offlineExitContextProven(state) || state.Area.ID == world.RogueEncampment {
		return authorization
	}
	return ExitAuthorizationMemoryGatedCurrentArea
}

func (u *runtimeQueueUnit) Close() {
	if u == nil || u.runtime == nil {
		return
	}
	_ = u.runtime.closeSessionRunTelemetry()
	if err := u.runtime.CloseLog(); err != nil {
		u.runtime.Log.Warn("queue runtime log close failed", "error", err)
	}
}

func (rt *Runtime) verifyActiveQueueGame(parent context.Context, allowOriginTown bool) (err error) {
	expectation := sessionGameExpectation{
		Character: rt.Config.Session.Character, GameVersion: rt.Config.Memory.GameVersion, StartArea: world.RogueEncampment,
	}
	if allowOriginTown {
		if origin := rt.queueOriginTownArea(); origin != world.None && origin != world.RogueEncampment {
			expectation.AllowedStartAreas = []world.AreaID{world.RogueEncampment, origin}
		}
	}
	_, err = rt.verifyQueueGame(parent, expectation)
	return err
}

// queueOriginTownArea löst die Heimatstadt des konfigurierten Runs auf. Akt-1-
// Runs und unbekannte Runs liefern [world.None], weil ihre Starts weiterhin über
// Rogue Encampment laufen.
func (rt *Runtime) queueOriginTownArea() world.AreaID {
	return queueOriginTownAreaForRun(rt.Config.Session.Run)
}

func queueOriginTownAreaForRun(runID string) world.AreaID {
	definition, ok := tasks.DefaultRunRegistry().Definition(tasks.RunID(runID))
	if !ok {
		return world.None
	}
	area, ok := town.TownAreaForAct(definition.ReturnOrigin)
	if !ok {
		return world.None
	}
	return area
}

// keepsFreshOriginTown meldet, ob ein frisch gestartetes Spiel ohne
// Akt-1-Normalisierung direkt in der Heimatstadt des Runs beginnen darf. Nur
// diese eine Stadt qualifiziert, und nur solange kein Akt-1-Dienst fällig ist:
// Merc-Rettung und Cow-Restock brauchen weiterhin den Akt-1-Town-Graphen. Jeder
// unklare Fall fällt auf die bestehende Normalisierung zurück.
func (rt *Runtime) keepsFreshOriginTown(state world.State, startArea world.AreaID) bool {
	origin := rt.queueOriginTownArea()
	if origin == world.None || startArea != origin {
		return false
	}
	if rt.Config.Session.Run == string(tasks.RunIDCows) {
		return false
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame || !state.Identity.Valid || state.Area.ID != origin {
		return false
	}
	reason, err := rt.runMercenaryPreflight(state.Mercenary)
	if err != nil || reason != "" {
		return false
	}
	return true
}

func (rt *Runtime) verifyFreshQueueGame(parent context.Context) (sessionGameVerification, error) {
	return rt.verifyQueueGame(parent, sessionGameExpectation{
		Character: rt.Config.Session.Character, GameVersion: rt.Config.Memory.GameVersion,
		AllowedStartAreas: []world.AreaID{world.RogueEncampment, world.LutGholein, world.KurastDocks, world.ThePandemoniumFortress, world.Harrogath},
	})
}

func (rt *Runtime) verifyQueueGame(parent context.Context, expectation sessionGameExpectation) (verification sessionGameVerification, err error) {
	ctx, cancel := context.WithTimeout(parent, time.Duration(rt.Config.Session.StateTimeoutMs)*time.Millisecond)
	defer cancel()
	rt.startShutdownSignals(ctx, cancel)
	defer func() {
		if err != nil {
			rt.Input.Unbind()
			_ = rt.Process.Detach()
		}
	}()
	hotkeys, err := rt.startHotkeys(ctx)
	if err != nil {
		return sessionGameVerification{}, err
	}
	defer rt.stopHotkeys(cancel)
	verifier := newSessionGameVerifier(expectation)
	verifier.ResetForNextGame()
	state := &runState{}
	ticker := time.NewTicker(time.Duration(rt.Config.Runtime.PollIntervalMs) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return sessionGameVerification{}, ctx.Err()
		case event := <-hotkeys:
			rt.handleHotkeyEvent(event, cancel)
		case <-ticker.C:
			if pollErr := rt.pollQueueSnapshot(ctx, state); pollErr != nil && !errors.Is(pollErr, context.Canceled) {
				return sessionGameVerification{}, pollErr
			}
			rt.ensureVisibleInputWindow()
			if observed, confirmed, observeErr := verifier.Observe(rt.World.Current(), rt.Config.Memory.GameVersion); observeErr != nil {
				return sessionGameVerification{}, observeErr
			} else if confirmed {
				if focusErr := focusVerifiedQueueGame(rt.Input); focusErr != nil {
					return sessionGameVerification{}, focusErr
				}
				return observed, nil
			}
		}
	}
}

func (rt *Runtime) normalizeFreshQueueGame(parent context.Context, startArea world.AreaID) (err error) {
	if startArea == world.RogueEncampment {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(rt.Config.Session.StartTimeoutMs)*time.Millisecond)
	defer cancel()
	rt.startShutdownSignals(ctx, cancel)
	defer func() {
		if err != nil {
			rt.Input.Unbind()
			_ = rt.Process.Detach()
		}
	}()
	hotkeys, err := rt.startHotkeys(ctx)
	if err != nil {
		return err
	}
	defer rt.stopHotkeys(cancel)
	normalizer := newFreshGameNormalizer(rt.townEgress, rt.taskDeps.Waypoint)
	if done, startErr := normalizer.Start(rt.World.Current()); startErr != nil {
		return startErr
	} else if done {
		return nil
	}
	state := &runState{}
	ticker := time.NewTicker(time.Duration(rt.Config.Runtime.PollIntervalMs) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("fresh game start-town normalization deadline: %w", ctx.Err())
		case event := <-hotkeys:
			rt.handleHotkeyEvent(event, cancel)
		case <-ticker.C:
			if pollErr := rt.pollQueueSnapshot(ctx, state); pollErr != nil && !errors.Is(pollErr, context.Canceled) {
				return pollErr
			}
			rt.ensureVisibleInputWindow()
			done, tickErr := normalizer.Tick(ctx, rt.World.Current())
			if tickErr != nil {
				return tickErr
			}
			if done {
				return nil
			}
		}
	}
}

func queueGameStartDetail(err error) string {
	if err == nil {
		return "Das Spiel konnte nicht sicher gestartet werden."
	}
	msg := err.Error()
	var normalizationErr *startTownNormalizationError
	if errors.As(err, &normalizationErr) {
		return "Die Rückkehr nach Akt 1 ist fehlgeschlagen."
	}
	var preStartErr *preStartExitError
	if errors.As(err, &preStartErr) {
		return "Das noch offene Spiel konnte nicht sicher beendet werden."
	}
	if detail, ok := queueUnsupportedResolutionDetail(msg); ok {
		return detail
	}
	switch {
	case strings.Contains(msg, "expected in_game"):
		return "Kein laufendes Spiel erkannt. D2R muss im Spiel oder auf dem Offline-Charakterbildschirm stehen, damit der Bot das Spiel öffnet."
	case strings.Contains(msg, "character mismatch"):
		return "Im Spiel ist ein anderer Charakter aktiv als die bestätigte Auswahl."
	case strings.Contains(msg, "start area mismatch"):
		return "Das Spiel muss in Akt 1 oder in der Startstadt des Runs stehen, bevor die Queue startet."
	case strings.Contains(msg, "blocked by open UI"):
		return "Schließe Inventar, Händler und andere Fenster, bevor die Queue startet."
	case strings.Contains(msg, "offline players"):
		return "Die Spieleranzahl konnte nach dem Spielstart nicht gesetzt werden."
	case strings.Contains(msg, "no usable client area"):
		return fmt.Sprintf("Das D2R-Fenster hat keine nutzbare Fläche. Stelle den Fenster-Modus auf eine unterstützte Auflösung (%s) und lass das Fenster sichtbar, nicht minimiert.", screen.SupportedSizeList())
	case strings.Contains(msg, "a game is still open"):
		return "Ein Spiel ist noch geöffnet und konnte nicht sicher beendet werden. Beende es in D2R und starte die Queue erneut."
	case strings.Contains(msg, "character selection timeout"):
		return fmt.Sprintf("Der Charakterbildschirm wurde nicht sicher erkannt. D2R muss auf dem Offline-Charakterbildschirm in einer unterstützten Auflösung (%s) stehen.", screen.SupportedSizeList())
	case strings.Contains(msg, "hotkey"):
		return "Die Tastatursteuerung konnte nicht sicher gestartet werden."
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "context deadline exceeded"):
		return "Das Spiel wurde nicht rechtzeitig bestätigt."
	default:
		return "Das Spiel konnte nicht sicher gestartet werden."
	}
}

func queueUnsupportedResolutionDetail(msg string) (string, bool) {
	if !strings.Contains(msg, "unsupported resolution") {
		return "", false
	}
	supported := screen.SupportedSizeList()
	if width, height, ok := parseGotClientSize(msg); ok {
		return fmt.Sprintf("D2R läuft in %d × %d. Stelle den Fenster-Modus auf eine unterstützte Auflösung (%s). Der Bot arbeitet nur in diesen Auflösungen.", width, height, supported), true
	}
	return fmt.Sprintf("D2R läuft nicht in einer unterstützten Auflösung. Stelle den Fenster-Modus auf eine unterstützte Auflösung (%s). Der Bot arbeitet nur in diesen Auflösungen.", supported), true
}

func parseGotClientSize(msg string) (int, int, bool) {
	idx := strings.LastIndex(msg, "got ")
	if idx < 0 {
		return 0, 0, false
	}
	var width, height int
	if _, err := fmt.Sscanf(msg[idx:], "got %dx%d", &width, &height); err != nil {
		return 0, 0, false
	}
	return width, height, true
}

func focusVerifiedQueueGame(controller inputController) error {
	if err := controller.Focus(); err != nil {
		return fmt.Errorf("focus verified queue game: %w", err)
	}
	return nil
}

func queueRuntimeTerminal(err error) SupervisorRunResult {
	if errors.Is(err, context.Canceled) {
		return SupervisorRunResult{Disposition: QueueRunStop, Reason: string(SupervisorReasonEmergencyStopRequested), ExitAuthorization: ExitAuthorizationNone}
	}
	return SupervisorRunResult{Disposition: QueueRunStop, Reason: "queue_runtime_failed", ExitAuthorization: ExitAuthorizationNone}
}

func queueRunTerminalEvent(result SupervisorRunResult) telemetry.EventName {
	switch result.Disposition {
	case QueueRunAdvance:
		return telemetry.RunCompleted
	case QueueRunRetryCurrent:
		return telemetry.RunAborted
	default:
		if result.Reason == string(SupervisorReasonEmergencyStopRequested) {
			return telemetry.RunAborted
		}
		return telemetry.RunFailed
	}
}
