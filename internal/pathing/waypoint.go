package pathing

import (
	"context"
	"log/slog"
	"math"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// WaypointActionStatus is a stable per-tick waypoint action outcome.
type WaypointActionStatus string

// Waypoint action statuses.
const (
	WaypointActionPending               WaypointActionStatus = "pending"
	WaypointActionClicked               WaypointActionStatus = "clicked"
	WaypointActionNotFound              WaypointActionStatus = "not_found"
	WaypointActionTooFar                WaypointActionStatus = "too_far"
	WaypointActionHoverNotFound         WaypointActionStatus = "hover_not_found"
	WaypointActionProjectionFailed      WaypointActionStatus = "projection_failed"
	WaypointActionInputError            WaypointActionStatus = "input_error"
	WaypointActionTargetUnsupported     WaypointActionStatus = "waypoint_target_unsupported"
	WaypointActionUIUnconfirmed         WaypointActionStatus = "waypoint_ui_unconfirmed"
	WaypointActionUnsupportedResolution WaypointActionStatus = "unsupported_resolution"
)

// WaypointActionResult reports the result of one waypoint action tick.
type WaypointActionResult struct {
	Status WaypointActionStatus
	Reason string
	Done   bool
}

// WaypointCaster opens the town waypoint from outside the hover-click gate,
// e.g. the sorceress Telekinesis on the right mouse slot. It reports
// sent=false while the skill selection still runs; the clicker then keeps the
// confirmed hover alive instead of moving on.
type WaypointCaster interface {
	CastWaypoint(state world.State) (sent bool, err error)
	CastRangeTiles() float64
}

// WaypointActions performs waypoint-object and waypoint-menu input for runs.
type WaypointActions struct {
	log             *slog.Logger
	input           InputDriver
	projector       Projector
	clicker         *EntityClicker
	cfg             Config
	registry        *WaypointTargetRegistry
	selectionTarget WaypointTargetID
	tabClickedAt    time.Time
	rowClicked      bool
	// caster opens the waypoint from range. casterMissed disables it after a
	// failed hover or projection for the current waypoint attempt, so the run
	// falls back to walking instead of repeating a broken cast.
	caster       WaypointCaster
	casterMissed bool
	// approach state for a waypoint outside the hover-click gate. After the
	// personal stash detour the character stands at the far end of a foreign
	// town; the waypoint click would be rejected as too_far.
	approachMoveAt     time.Time
	approachProgressAt time.Time
	approachPos        world.Position
	// hoverRecoveries zählt die begrenzten Neuversuche nach einem fehlenden
	// Hover. closeIn hält den engeren Zielabstand, bis der Klick erneut
	// versucht wurde.
	hoverRecoveries int
	closeIn         bool
	// farClickTried/farClickAt tragen den Objektklick aus der Distanz: Bleibt
	// der Anlauf vor dem Wegpunkt stehen (Wasser, Kante, fremdes Stadtteil),
	// beendet nicht sofort too_far den Lauf, sondern ein Klick auf das sichtbare
	// Objekt lässt den Charakter hinlaufen und den Wegpunkt ansprechen.
	// farClickTried begrenzt den Versuch auf einen Suchlauf, farClickAt merkt
	// den abgesetzten Klick für die anschließende Ankunftswarte.
	farClickTried bool
	farClickAt    time.Time
	// detourTried/detourTarget/detourUntil tragen den Richtungsausweichversuch:
	// Bleibt der Force Move vor einem Hindernis stehen, wird zuerst ein
	// senkrechter Umgehungspunkt angelaufen, bevor der weitere Klick greift.
	detourTried  bool
	detourTarget world.Position
	detourUntil  time.Time
	// menuRequestedAt is set by our hover-confirmed waypoint object click.
	// SelectWaypointTarget must not trust sticky WaypointOpen alone: on this
	// build the bit can stay true while the panel is still closed, and UI
	// clicks then land in the world and shove the character past the waypoint.
	menuRequestedAt time.Time
	menuSettlePos   world.Position
	menuSettleSince time.Time
}

const waypointMenuOpenSettle = 500 * time.Millisecond

// waypointHoverRecoveryAttempts und waypointCloseInTiles begrenzen die
// Erholung nach einem fehlenden Hover auf dem Stadt-Wegpunkt. Der Bot läuft
// dabei näher heran und versucht den Klick erneut; erst danach endet der
// Schritt wie bisher als hover_not_found.
const (
	waypointHoverRecoveryAttempts = 2
	waypointCloseInTiles          = 4
	// waypointDetourTiles ist der senkrechte Versatz zum Umgehen von Hindernissen
	// (Wasser, Klippe) auf dem direkten Weg zum Wegpunkt.
	waypointDetourTiles = 8
	// waypointDetourTimeout begrenzt den Richtungsausweichversuch.
	waypointDetourTimeout = 4 * time.Second
)

// NewWaypointActions wires waypoint actions to input and pathing config.
func NewWaypointActions(log *slog.Logger, in InputDriver, cfg Config) *WaypointActions {
	projector := cfg.Projector()
	return &WaypointActions{
		log:       log.With("component", "pathing.waypoint"),
		input:     in,
		projector: projector,
		clicker:   NewEntityClicker(log, in, projector, cfg.Click),
		cfg:       cfg,
		registry:  DefaultWaypointTargetRegistry(),
	}
}

// SetCaster wires the ranged waypoint opener. A nil caster keeps the walking
// hover click for every distance.
func (w *WaypointActions) SetCaster(caster WaypointCaster) {
	if w == nil {
		return
	}
	w.caster = caster
}

// Reset clears in-flight hover-click and menu-selection state.
func (w *WaypointActions) Reset() {
	if w == nil {
		return
	}
	if w.clicker != nil {
		w.clicker.Reset()
	}
	w.selectionTarget = ""
	w.tabClickedAt = time.Time{}
	w.rowClicked = false
	w.menuRequestedAt = time.Time{}
	w.menuSettlePos = world.Position{}
	w.menuSettleSince = time.Time{}
	w.casterMissed = false
	w.hoverRecoveries = 0
	w.closeIn = false
	w.farClickTried = false
	w.farClickAt = time.Time{}
	w.detourTried = false
	w.detourTarget = world.Position{}
	w.detourUntil = time.Time{}
	w.resetApproach()
}

func (w *WaypointActions) resetApproach() {
	w.approachMoveAt = time.Time{}
	w.approachProgressAt = time.Time{}
	w.approachPos = world.Position{}
}

// approachSettled bestätigt über aufeinanderfolgende Memory-Positionen, dass die
// Force-Move-Bewegung steht. Solange sie nachträgt, verschluckt D2R Klicks auf
// das Wegpunkt-Objekt trotz passendem Hover.
func (w *WaypointActions) approachSettled(now time.Time, position world.Position) bool {
	if w.approachProgressAt.IsZero() {
		w.approachProgressAt = now
		w.approachPos = position
		return false
	}
	if world.Distance(w.approachPos, position) >= 1 {
		w.approachProgressAt = now
		w.approachPos = position
		return false
	}
	return now.Sub(w.approachProgressAt) >= w.cfg.TownWalk.SettleTimeout
}

// TickTownWaypoint advances the hover-confirmed click on the nearest town waypoint.
func (w *WaypointActions) TickTownWaypoint(ctx context.Context, state world.State) WaypointActionResult {
	if ctx.Err() != nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: ctx.Err().Error(), Done: true}
	}
	if w == nil || w.clicker == nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: "waypoint actions not wired", Done: true}
	}
	obj, ok := state.NearestObject(world.ObjectKindWaypoint)
	if !ok {
		w.Reset()
		return WaypointActionResult{Status: WaypointActionNotFound, Reason: string(WaypointActionNotFound), Done: true}
	}
	// Außerhalb des Klick-Gates zuerst hinlaufen: ein Klick von dort wäre
	// too_far und würde den Lauf beenden. Nach dem Truhen-Besuch steht der
	// Charakter in Akt 2–5 am anderen Ende des Stadtteils. Innerhalb der
	// Zauberreichweite öffnet stattdessen der Fernöffner den Wegpunkt, ohne
	// dass der Charakter weiterlaufen muss.
	distance := world.Distance(state.Player.Position, obj.Position)
	now := state.At
	if now.IsZero() {
		now = time.Now()
	}
	// Nach einem fehlenden Hover bleibt der engere Zielabstand aktiv, bis der
	// Klick erneut versucht wurde. Sonst würde der Bot sofort wieder aus der
	// alten Distanz proben und den nächsten Neuversuch verbrauchen.
	if w.closeIn && distance > waypointCloseInTiles {
		return w.tickApproach(state, obj, waypointCloseInTiles)
	}
	if distance > w.cfg.Waypoint.MaxClickDistance {
		if w.castable(distance) {
			return w.tickCast(state, obj, distance)
		}
		if w.farClickTried {
			if w.farClickAt.IsZero() {
				// Der Klick aus der Distanz läuft noch: Der Suchlauf des Klickers
				// braucht mehrere Ticks, bis der Hover bestätigt ist.
				return w.tickFarClick(state, obj, now)
			}
			// Der Klick lief und der Charakter ist wieder stehen geblieben, ohne
			// in Klick-Reichweite zu kommen. Jetzt erst ist der Wegpunkt
			// unerreichbar.
			if !w.approachSettled(now, state.Player.Position) {
				return WaypointActionResult{Status: WaypointActionPending}
			}
			distance = world.Distance(state.Player.Position, obj.Position)
			w.log.Warn("town waypoint walk-to-object click did not arrive",
				"unit_id", obj.UnitID,
				"player_x", state.Player.Position.X,
				"player_y", state.Player.Position.Y,
				"waypoint_x", obj.Position.X,
				"waypoint_y", obj.Position.Y,
				"distance", distance,
				"max_distance", w.cfg.Waypoint.MaxClickDistance,
			)
			w.Reset()
			return WaypointActionResult{Status: WaypointActionTooFar, Reason: string(WaypointActionTooFar), Done: true}
		}
		return w.tickApproach(state, obj, w.cfg.Waypoint.MaxClickDistance)
	}
	// Force Move trägt nach; ein Klick während der Bewegung kann verschluckt
	// werden, obwohl der Hover stimmt. Gilt nur nach einem eigenen Anlauf.
	if !w.approachMoveAt.IsZero() && !w.approachSettled(now, state.Player.Position) {
		return WaypointActionResult{Status: WaypointActionPending}
	}
	target := ClickTarget{
		UnitID:   obj.UnitID,
		UnitType: world.HoverUnitTypeObject,
		Position: obj.Position,
		Name:     obj.Name,
	}
	res, err := w.clicker.Tick(state, target, w.cfg.Waypoint.MaxClickDistance)
	if err != nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: err.Error(), Done: true}
	}
	switch res.Status {
	case ClickPending:
		return WaypointActionResult{Status: WaypointActionPending}
	case ClickHit:
		w.noteMenuRequested(now, state.Player.Position)
		w.hoverRecoveries = 0
		w.closeIn = false
		w.resetApproach()
		return WaypointActionResult{Status: WaypointActionClicked, Done: true}
	case ClickTooFar:
		w.hoverRecoveries = 0
		w.closeIn = false
		return WaypointActionResult{Status: WaypointActionTooFar, Reason: string(WaypointActionTooFar), Done: true}
	case ClickHoverNotFound:
		if w.hoverRecoveries >= waypointHoverRecoveryAttempts {
			w.hoverRecoveries = 0
			w.closeIn = false
			return WaypointActionResult{Status: WaypointActionHoverNotFound, Reason: string(WaypointActionHoverNotFound), Done: true}
		}
		w.hoverRecoveries++
		w.closeIn = true
		w.clicker.Reset()
		w.resetApproach()
		w.log.Warn("town waypoint hover recovery",
			"unit_id", obj.UnitID,
			"recovery", w.hoverRecoveries,
			"max_recoveries", waypointHoverRecoveryAttempts,
			"distance", distance,
			"close_in_tiles", waypointCloseInTiles,
			"total_probes", res.Attempt,
		)
		return w.tickApproach(state, obj, waypointCloseInTiles)
	case ClickProjectionFailed:
		w.hoverRecoveries = 0
		w.closeIn = false
		return WaypointActionResult{Status: WaypointActionProjectionFailed, Reason: string(WaypointActionProjectionFailed), Done: true}
	default:
		w.hoverRecoveries = 0
		w.closeIn = false
		return WaypointActionResult{Status: WaypointActionInputError, Reason: string(res.Status), Done: true}
	}
}

// castable reports whether the ranged opener replaces the approach for this
// distance. After a failed cast the same approach runs, so the waypoint still
// opens by walking instead of ending in too_far.
func (w *WaypointActions) castable(distance float64) bool {
	return w.caster != nil && !w.casterMissed && distance <= w.caster.CastRangeTiles()
}

// tickCast öffnet den Wegpunkt aus der Distanz, während der Charakter stehen
// bleibt. Der Zauber braucht denselben Select/Confirm-Umlauf wie die Truhe,
// kostet also einen zusätzlichen Tick. Bestätigt der Hover nie oder scheitert
// die Projektion, läuft der nächste Tick den Weg stattdessen zu Fuß.
func (w *WaypointActions) tickCast(state world.State, obj world.Object, distance float64) WaypointActionResult {
	now := state.At
	if now.IsZero() {
		now = time.Now()
	}
	// Ein nachlaufender Force-Move kann den Hover verschlucken; der Zauber
	// wartet deshalb zuerst auf denselben Stillstand wie der Klick.
	if !w.approachMoveAt.IsZero() && !w.approachSettled(now, state.Player.Position) {
		return WaypointActionResult{Status: WaypointActionPending}
	}
	castRange := w.caster.CastRangeTiles()
	target := ClickTarget{
		UnitID:   obj.UnitID,
		UnitType: world.HoverUnitTypeObject,
		Position: obj.Position,
		Name:     obj.Name,
		Confirm:  func() (bool, error) { return w.caster.CastWaypoint(state) },
	}
	res, err := w.clicker.Tick(state, target, castRange)
	if err != nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: err.Error(), Done: true}
	}
	switch res.Status {
	case ClickPending:
		return WaypointActionResult{Status: WaypointActionPending}
	case ClickHit:
		w.log.Info("town waypoint cast",
			"unit_id", obj.UnitID,
			"distance", distance,
			"cast_range", castRange,
		)
		w.noteMenuRequested(now, state.Player.Position)
		w.resetApproach()
		return WaypointActionResult{Status: WaypointActionClicked, Done: true}
	default:
		// Hover oder Projektion gescheitert: ab jetzt zu Fuß, damit ein
		// falsch belegter Zauber den Lauf nicht beendet.
		w.casterMissed = true
		w.clicker.Reset()
		w.log.Warn("town waypoint cast failed, walking instead",
			"unit_id", obj.UnitID,
			"distance", distance,
			"cast_range", castRange,
			"status", string(res.Status),
		)
		return WaypointActionResult{Status: WaypointActionPending}
	}
}

// tickFarClick tippt den Wegpunkt an, obwohl er außerhalb des Hover-Gates
// liegt. Ein Objektklick lässt den Charakter zum Wegpunkt laufen und ihn
// ansprechen; die Projektion bleibt die einzige Bedingung, weil ein sichtbares
// Objekt auch jenseits des Gates anklickbar ist. Nach dem Klick wartet
// [WaypointActions.TickTownWaypoint] auf die Ankunft, statt den Lauf sofort mit
// too_far zu beenden. Der Suchlauf des Klickers läuft über mehrere Ticks; erst
// ein bestätigter Hover setzt farClickAt.
func (w *WaypointActions) tickFarClick(state world.State, obj world.Object, now time.Time) WaypointActionResult {
	distance := world.Distance(state.Player.Position, obj.Position)
	target := ClickTarget{
		UnitID:   obj.UnitID,
		UnitType: world.HoverUnitTypeObject,
		Position: obj.Position,
		Name:     obj.Name,
	}
	res, err := w.clicker.Tick(state, target, 0)
	if err != nil {
		w.Reset()
		return WaypointActionResult{Status: WaypointActionInputError, Reason: err.Error(), Done: true}
	}
	switch res.Status {
	case ClickPending:
		return WaypointActionResult{Status: WaypointActionPending}
	case ClickHit:
		w.farClickAt = now
		w.approachMoveAt = now
		w.approachProgressAt = now
		w.approachPos = state.Player.Position
		w.log.Info("town waypoint walk-to-object click",
			"unit_id", obj.UnitID,
			"distance", distance,
		)
		return WaypointActionResult{Status: WaypointActionPending}
	default:
		w.log.Warn("town waypoint walk-to-object click failed",
			"unit_id", obj.UnitID,
			"distance", distance,
			"status", string(res.Status),
		)
		w.Reset()
		return WaypointActionResult{Status: WaypointActionTooFar, Reason: string(WaypointActionTooFar), Done: true}
	}
}

// tickApproach läuft mit Force Move auf den Stadt-Wegpunkt zu, bis der
// Hover-Click wieder im erlaubten Radius liegt. Nach dem Truhen-Besuch steht
// der Charakter in Akt 2–5 am anderen Ende des Stadtteils. Bleibt der
// Fortschritt aus, weicht der Bot senkrecht aus (Detour), klickt dann das
// sichtbare Objekt aus der Distanz und gibt erst danach too_far zurück.
// stopDistance ist der Zielabstand, bei dem das Anlaufen endet.
func (w *WaypointActions) tickApproach(state world.State, obj world.Object, stopDistance float64) WaypointActionResult {
	w.clicker.Reset()
	now := state.At
	if now.IsZero() {
		now = time.Now()
	}
	if world.Distance(state.Player.Position, obj.Position) <= stopDistance {
		return WaypointActionResult{Status: WaypointActionPending}
	}
	// Detour-Phase: eigenständiger Ablauf vor der Stuck-Erkennung, damit der
	// Reset des Anlaufzustands die Stuck-Erkennung nicht zurücksetzt.
	if w.detourTried && !w.farClickTried {
		if now.Before(w.detourUntil) {
			if !w.approachMoveAt.IsZero() && now.Sub(w.approachMoveAt) < w.cfg.TownWalk.MoveInterval {
				return WaypointActionResult{Status: WaypointActionPending}
			}
			return w.forceMoveToward(state, w.detourTarget, now)
		}
		// Detour-Zeit abgelaufen: Übergang zum Distanzklick.
		w.farClickTried = true
		w.log.Warn("town waypoint detour exhausted, clicking the object instead",
			"unit_id", obj.UnitID,
			"player_x", state.Player.Position.X,
			"player_y", state.Player.Position.Y,
			"waypoint_x", obj.Position.X,
			"waypoint_y", obj.Position.Y,
			"distance", world.Distance(state.Player.Position, obj.Position),
			"max_distance", w.cfg.Waypoint.MaxClickDistance,
		)
		w.resetApproach()
		w.clicker.Reset()
		return w.tickFarClick(state, obj, now)
	}
	w.approachSettled(now, state.Player.Position)
	if now.Sub(w.approachProgressAt) >= w.cfg.TownWalk.StuckTimeout {
		// Stufe 1: Senkrechter Detour, um Hindernisse zu umgehen.
		if !w.detourTried {
			w.detourTried = true
			dx := float64(obj.Position.X) - float64(state.Player.Position.X)
			dy := float64(obj.Position.Y) - float64(state.Player.Position.Y)
			dist := math.Sqrt(dx*dx + dy*dy)
			if dist < 1 {
				dist = 1
			}
			perpX := -dy / dist * waypointDetourTiles
			perpY := dx / dist * waypointDetourTiles
			tx := float64(state.Player.Position.X) + perpX
			ty := float64(state.Player.Position.Y) + perpY
			if tx < 0 {
				tx = 0
			}
			if ty < 0 {
				ty = 0
			}
			w.detourTarget = world.Position{
				X: uint32(tx),
				Y: uint32(ty),
			}
			w.detourUntil = now.Add(waypointDetourTimeout)
			w.log.Warn("town waypoint approach stuck, detouring perpendicular",
				"unit_id", obj.UnitID,
				"player_x", state.Player.Position.X,
				"player_y", state.Player.Position.Y,
				"waypoint_x", obj.Position.X,
				"waypoint_y", obj.Position.Y,
				"detour_x", w.detourTarget.X,
				"detour_y", w.detourTarget.Y,
				"distance", world.Distance(state.Player.Position, obj.Position),
			)
			return w.forceMoveToward(state, w.detourTarget, now)
		}
		// Nach Detour + farClick aufgebraucht → too_far (Supervisor retry).
		w.log.Warn("town waypoint approach stuck",
			"unit_id", obj.UnitID,
			"player_x", state.Player.Position.X,
			"player_y", state.Player.Position.Y,
			"waypoint_x", obj.Position.X,
			"waypoint_y", obj.Position.Y,
			"distance", world.Distance(state.Player.Position, obj.Position),
			"max_distance", w.cfg.Waypoint.MaxClickDistance,
		)
		w.Reset()
		return WaypointActionResult{Status: WaypointActionTooFar, Reason: string(WaypointActionTooFar), Done: true}
	}
	if !w.approachMoveAt.IsZero() && now.Sub(w.approachMoveAt) < w.cfg.TownWalk.MoveInterval {
		return WaypointActionResult{Status: WaypointActionPending}
	}
	// Normaler Anlauf: zum Wegpunkt projizieren.
	return w.forceMoveToward(state, obj.Position, now)
}

// forceMoveToward projiziert ein Ziel und führt einen Force Move aus.
func (w *WaypointActions) forceMoveToward(state world.State, target world.Position, now time.Time) WaypointActionResult {
	win, ok := w.input.Window()
	if !ok || !screen.IsSupported(win.ClientWidth, win.ClientHeight) {
		w.Reset()
		return WaypointActionResult{Status: WaypointActionUnsupportedResolution, Reason: string(WaypointActionUnsupportedResolution), Done: true}
	}
	clientX, clientY, ok := w.projector.Project(state.Player.Position, target, win)
	if !ok {
		w.Reset()
		return WaypointActionResult{Status: WaypointActionProjectionFailed, Reason: string(WaypointActionProjectionFailed), Done: true}
	}
	clientX = clampInt(clientX, 0, win.ClientWidth-1)
	clientY = clampInt(clientY, 0, int(float64(win.ClientHeight)*maxTeleportClientYFraction))
	if err := w.input.MoveTo(clientX, clientY); err != nil {
		w.Reset()
		return WaypointActionResult{Status: WaypointActionInputError, Reason: err.Error(), Done: true}
	}
	if err := w.input.PressKey(w.cfg.TownWalk.ForceMoveKey); err != nil {
		w.Reset()
		return WaypointActionResult{Status: WaypointActionInputError, Reason: err.Error(), Done: true}
	}
	w.approachMoveAt = now
	w.log.Debug("town waypoint force move",
		"player_x", state.Player.Position.X,
		"player_y", state.Player.Position.Y,
		"target_x", target.X,
		"target_y", target.Y,
		"client_x", clientX,
		"client_y", clientY,
	)
	return WaypointActionResult{Status: WaypointActionPending}
}

// SelectWaypointTarget advances a registered waypoint selection. It sends at
// most one click per tick, requires a post-open settle after our object click
// plus Memory WaypointOpen, and never repeats the destination click.
func (w *WaypointActions) SelectWaypointTarget(ctx context.Context, state world.State, target WaypointTargetID, now time.Time) WaypointActionResult {
	if ctx.Err() != nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: ctx.Err().Error(), Done: true}
	}
	if w == nil || w.input == nil || w.registry == nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: "waypoint actions not wired", Done: true}
	}
	action, ok := w.registry.Action(target)
	if !ok {
		return WaypointActionResult{Status: WaypointActionTargetUnsupported, Reason: string(WaypointActionTargetUnsupported), Done: true}
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame {
		return WaypointActionResult{Status: WaypointActionUIUnconfirmed, Reason: string(WaypointActionUIUnconfirmed), Done: true}
	}
	// Sticky WaypointOpen alone is not enough; require our object-click evidence.
	if w.menuRequestedAt.IsZero() {
		return WaypointActionResult{Status: WaypointActionUIUnconfirmed, Reason: string(WaypointActionUIUnconfirmed), Done: true}
	}
	window, bound := w.input.Window()
	if !bound {
		return WaypointActionResult{Status: WaypointActionUnsupportedResolution, Reason: string(WaypointActionUnsupportedResolution), Done: true}
	}
	profile, profileErr := screen.Resolve(window.ClientWidth, window.ClientHeight)
	if profileErr != nil {
		return WaypointActionResult{Status: WaypointActionUnsupportedResolution, Reason: string(WaypointActionUnsupportedResolution), Done: true}
	}
	action = action.ForProfile(profile)
	if !w.menuOpenReady(state, now) {
		return WaypointActionResult{Status: WaypointActionPending}
	}
	if !state.UI.WaypointOpen {
		return WaypointActionResult{Status: WaypointActionUIUnconfirmed, Reason: string(WaypointActionUIUnconfirmed), Done: true}
	}
	if w.selectionTarget != "" && w.selectionTarget != target {
		return WaypointActionResult{Status: WaypointActionTargetUnsupported, Reason: "waypoint_target_changed", Done: true}
	}
	w.selectionTarget = target
	return w.tickDestination(action, now)
}

// RetryDestinationSelection wiederholt die Menüauswahl, ohne einen eigenen
// Objekt-Klick als Evidenz zu verlangen. Eine Reise, die nach dem Zielklick
// weiterhin in der Startstadt steht, hat den Zeilenklick verloren – ohne
// Neuversand wartet der Lauf bis zum Schritt-Timeout. Der Aufruf sendet
// höchstens einen Klick pro Tick; nach einem abgeschlossenen Versand beginnt
// der nächste Aufruf wieder am Akt-Tab.
func (w *WaypointActions) RetryDestinationSelection(ctx context.Context, state world.State, target WaypointTargetID, now time.Time) WaypointActionResult {
	if ctx.Err() != nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: ctx.Err().Error(), Done: true}
	}
	if w == nil || w.input == nil || w.registry == nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: "waypoint actions not wired", Done: true}
	}
	action, ok := w.registry.Action(target)
	if !ok {
		return WaypointActionResult{Status: WaypointActionTargetUnsupported, Reason: string(WaypointActionTargetUnsupported), Done: true}
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame {
		return WaypointActionResult{Status: WaypointActionUIUnconfirmed, Reason: string(WaypointActionUIUnconfirmed), Done: true}
	}
	window, bound := w.input.Window()
	if !bound {
		return WaypointActionResult{Status: WaypointActionUnsupportedResolution, Reason: string(WaypointActionUnsupportedResolution), Done: true}
	}
	profile, profileErr := screen.Resolve(window.ClientWidth, window.ClientHeight)
	if profileErr != nil {
		return WaypointActionResult{Status: WaypointActionUnsupportedResolution, Reason: string(WaypointActionUnsupportedResolution), Done: true}
	}
	action = action.ForProfile(profile)
	if w.selectionTarget != "" && w.selectionTarget != target {
		return WaypointActionResult{Status: WaypointActionTargetUnsupported, Reason: "waypoint_target_changed", Done: true}
	}
	if w.selectionTarget != target || w.rowClicked {
		w.selectionTarget = target
		w.tabClickedAt = time.Time{}
		w.rowClicked = false
		w.log.Info("waypoint ui destination retry",
			"target", action.Name,
			"target_id", action.ID,
			"expected_area_id", action.ExpectedAreaID,
			"client_x", action.RowX,
			"client_y", action.RowY,
		)
	}
	return w.tickDestination(action, now)
}

// tickDestination sendet höchstens einen Menü-Klick pro Tick: zuerst den
// Akt-Tab, nach dessen Settle-Zeit die Zielzeile. Beide Klick-Marker überdauern
// die Ticks, damit ein Versand genau einmal abgeschlossen wird.
func (w *WaypointActions) tickDestination(action WaypointTargetAction, now time.Time) WaypointActionResult {
	if w.rowClicked {
		return WaypointActionResult{Status: WaypointActionClicked, Done: true}
	}
	if w.tabClickedAt.IsZero() {
		if err := w.clickAt(action.TabX, action.TabY); err != nil {
			return WaypointActionResult{Status: WaypointActionInputError, Reason: err.Error(), Done: true}
		}
		w.tabClickedAt = now
		w.log.Info("waypoint ui act tab selected", "target", action.Name, "act", action.Act, "client_x", action.TabX, "client_y", action.TabY)
		return WaypointActionResult{Status: WaypointActionPending}
	}
	if now.Sub(w.tabClickedAt) < time.Duration(action.SettleMs)*time.Millisecond {
		return WaypointActionResult{Status: WaypointActionPending}
	}
	if err := w.clickAt(action.RowX, action.RowY); err != nil {
		return WaypointActionResult{Status: WaypointActionInputError, Reason: err.Error(), Done: true}
	}
	w.rowClicked = true
	w.log.Info("waypoint ui selected",
		"target", action.Name,
		"target_id", action.ID,
		"expected_area_id", action.ExpectedAreaID,
		"client_x", action.RowX,
		"client_y", action.RowY,
	)
	return WaypointActionResult{Status: WaypointActionClicked, Done: true}
}

func (w *WaypointActions) noteMenuRequested(now time.Time, pos world.Position) {
	w.menuRequestedAt = now
	w.menuSettlePos = pos
	w.menuSettleSince = now
	// Ein frisch geöffnetes Panel hat keine vorherige Zielauswahl; alte
	// Klick-Marker würden eine erneute Auswahl fälschlich als fertig melden.
	w.selectionTarget = ""
	w.tabClickedAt = time.Time{}
	w.rowClicked = false
}

// menuOpenReady reports whether enough time has passed since our object click
// and the player has stopped sliding before UI coordinates may be clicked.
func (w *WaypointActions) menuOpenReady(state world.State, now time.Time) bool {
	if w == nil || w.menuRequestedAt.IsZero() {
		return false
	}
	if now.Sub(w.menuRequestedAt) < waypointMenuOpenSettle {
		return false
	}
	pos := state.Player.Position
	if w.menuSettleSince.IsZero() {
		w.menuSettleSince = now
		w.menuSettlePos = pos
		return false
	}
	if world.Distance(w.menuSettlePos, pos) >= 1 {
		w.menuSettleSince = now
		w.menuSettlePos = pos
		return false
	}
	settle := w.cfg.TownWalk.SettleTimeout
	if settle <= 0 {
		settle = 350 * time.Millisecond
	}
	return now.Sub(w.menuSettleSince) >= settle
}

func (w *WaypointActions) clickAt(x, y int) error {
	if err := w.input.MoveTo(x, y); err != nil {
		return err
	}
	return w.input.Click(input.MouseLeft)
}
