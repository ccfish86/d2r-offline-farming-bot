package pathing

import (
	"context"
	"log/slog"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const personalStashOpenTimeout = 2500 * time.Millisecond

// personalStashDiscoveryGrace begrenzt das Warten auf die Stadtobjekte eines
// frisch geladenen Spiels. Der erste Snapshot nach dem Laden kann noch ohne
// Truhe sein; ein modifizierter Client streamt die Stadt später. Erst nach
// dieser Frist gilt die Truhe als nicht vorhanden.
const personalStashDiscoveryGrace = 6 * time.Second

var personalStashApproachOffsets = []world.Position{
	{X: 10, Y: 18},
	{X: 4, Y: 14},
}

// PersonalStashStatus is a stable per-tick outcome of walking to and opening the personal stash.
type PersonalStashStatus string

// Personal stash action statuses.
const (
	PersonalStashPending               PersonalStashStatus = "pending"
	PersonalStashOpened                PersonalStashStatus = "opened"
	PersonalStashNotFound              PersonalStashStatus = "stash_not_found"
	PersonalStashApproachFailed        PersonalStashStatus = "stash_approach_failed"
	PersonalStashOpenFailed            PersonalStashStatus = "stash_open_failed"
	PersonalStashUnsupportedResolution PersonalStashStatus = "unsupported_resolution"
	PersonalStashWrongArea             PersonalStashStatus = "wrong_area"
	PersonalStashInputError            PersonalStashStatus = "input_error"
)

// PersonalStashResult reports one transfer-free personal-stash action tick.
type PersonalStashResult struct {
	Status PersonalStashStatus
	Reason string
	Done   bool
}

// PersonalStashActions walks to the memory-discovered Act-1 stash and opens it after hover confirmation.
// It is intentionally independent from the Town service graph because post-run
// loot transfer begins at the portal or waypoint and must establish the graph's Stash origin.
// One local stuck recovery walks back to that arrival anchor and retries the detours;
// a second stuck fails closed so the session can Save & Exit.
type PersonalStashActions struct {
	log              *slog.Logger
	input            InputDriver
	projector        Projector
	clicker          *EntityClicker
	townWalk         TownWalkConfig
	maxClickDistance float64

	lastMoveAt     time.Time
	lastProgressAt time.Time
	lastPos        world.Position
	clickedAt      time.Time
	routeIndex     int
	notFoundSince  time.Time

	originSet      bool
	origin         world.Position
	retreating     bool
	reapproachUsed bool
}

// NewPersonalStashActions wires transfer-free personal-stash navigation to pathing input.
func NewPersonalStashActions(log *slog.Logger, in InputDriver, cfg Config) *PersonalStashActions {
	return &PersonalStashActions{
		log:              log.With("component", "pathing.personal_stash"),
		input:            in,
		projector:        cfg.Projector(),
		clicker:          NewEntityClicker(log, in, cfg.Projector(), cfg.Click),
		townWalk:         cfg.TownWalk,
		maxClickDistance: cfg.Waypoint.MaxClickDistance,
	}
}

// Reset clears in-flight walking, hover, origin-recovery, and open-confirmation state.
func (a *PersonalStashActions) Reset() {
	if a == nil {
		return
	}
	a.resetMotion()
	a.originSet = false
	a.origin = world.Position{}
	a.retreating = false
	a.reapproachUsed = false
}

func (a *PersonalStashActions) resetMotion() {
	if a == nil {
		return
	}
	a.lastMoveAt = time.Time{}
	a.lastProgressAt = time.Time{}
	a.lastPos = world.Position{}
	a.clickedAt = time.Time{}
	a.routeIndex = 0
	a.notFoundSince = time.Time{}
	if a.clicker != nil {
		a.clicker.Reset()
	}
}

// Tick advances direct town walking, hover-confirmed clicking, and Memory UI confirmation.
// Fehlt die Truhe im ersten Snapshot eines frisch geladenen Spiels, wartet Tick
// bis zu [personalStashDiscoveryGrace] statt sofort zu scheitern.
func (a *PersonalStashActions) Tick(ctx context.Context, state world.State) PersonalStashResult {
	if ctx.Err() != nil {
		return PersonalStashResult{Status: PersonalStashInputError, Reason: ctx.Err().Error(), Done: true}
	}
	if a == nil || a.input == nil || a.clicker == nil {
		return PersonalStashResult{Status: PersonalStashInputError, Reason: "personal stash actions not wired", Done: true}
	}
	win, ok := a.input.Window()
	if !ok || !screen.IsSupported(win.ClientWidth, win.ClientHeight) {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashUnsupportedResolution, Reason: string(PersonalStashUnsupportedResolution), Done: true}
	}
	if state.UI.StashOpen {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashOpened, Done: true}
	}
	if state.UI.InventoryOpen {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashOpenFailed, Reason: "inventory_open_without_stash", Done: true}
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame {
		// Menüs und Ladephasen dürfen die Fundfrist nicht verbrauchen.
		a.notFoundSince = time.Time{}
		return PersonalStashResult{Status: PersonalStashPending}
	}
	if !isStashTown(state.Area.ID) {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashWrongArea, Reason: "unsupported_town", Done: true}
	}

	now := state.At
	if now.IsZero() {
		now = time.Now()
	}
	stash, ok := state.NearestObject(world.ObjectKindPersonalStash)
	if !ok {
		if a.notFoundSince.IsZero() {
			a.notFoundSince = now
			a.log.Warn("personal stash missing in town snapshot",
				"area_id", uint32(state.Area.ID),
				"player_x", state.Player.Position.X,
				"player_y", state.Player.Position.Y,
				"object_count", len(state.Objects),
				"stash_count", countObjectKind(state.Objects, world.ObjectKindPersonalStash),
				"waypoint_count", countObjectKind(state.Objects, world.ObjectKindWaypoint),
				"portal_count", countObjectKind(state.Objects, world.ObjectKindTownPortal),
				"grace_ms", personalStashDiscoveryGrace.Milliseconds(),
			)
		}
		if now.Sub(a.notFoundSince) < personalStashDiscoveryGrace {
			return PersonalStashResult{Status: PersonalStashPending}
		}
		a.Reset()
		return PersonalStashResult{Status: PersonalStashNotFound, Reason: string(PersonalStashNotFound), Done: true}
	}
	a.notFoundSince = time.Time{}
	if !a.clickedAt.IsZero() {
		if now.Sub(a.clickedAt) >= personalStashOpenTimeout {
			a.Reset()
			return PersonalStashResult{Status: PersonalStashOpenFailed, Reason: string(PersonalStashOpenFailed), Done: true}
		}
		return PersonalStashResult{Status: PersonalStashPending}
	}

	if world.Distance(state.Player.Position, stash.Position) > a.maxClickDistance {
		a.captureOrigin(state)
		if a.retreating {
			return a.tickRetreat(now, state, stash)
		}
		return a.tickApproach(now, state, stash)
	}
	a.retreating = false
	if !a.approachSettled(now, state.Player.Position) {
		return PersonalStashResult{Status: PersonalStashPending}
	}
	a.lastMoveAt = time.Time{}

	res, err := a.clicker.Tick(state, ClickTarget{
		UnitID: stash.UnitID, UnitType: world.HoverUnitTypeObject,
		Position: stash.Position, Name: stash.Name,
	}, a.maxClickDistance)
	if err != nil {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashInputError, Reason: err.Error(), Done: true}
	}
	switch res.Status {
	case ClickPending:
		return PersonalStashResult{Status: PersonalStashPending}
	case ClickHit:
		a.clickedAt = now
		a.log.Info("personal stash clicked", "unit_id", stash.UnitID, "hover_attempts", res.Attempt)
		return PersonalStashResult{Status: PersonalStashPending}
	default:
		a.Reset()
		return PersonalStashResult{Status: PersonalStashOpenFailed, Reason: string(res.Status), Done: true}
	}
}

// isStashTown listet die Towns, in denen die gemeinsame persönliche Truhe als
// Memory-Objekt ([world.ObjectKindPersonalStash]) bereitsteht. Die geometrische
// Ansprache läuft ausschließlich über dieses Objekt, daher ist Act 1 keine
// Voraussetzung mehr.
func isStashTown(area world.AreaID) bool {
	switch area {
	case world.RogueEncampment, world.LutGholein, world.KurastDocks, world.ThePandemoniumFortress, world.Harrogath:
		return true
	default:
		return false
	}
}

// countObjectKind zählt Objekte eines Kinds für die Diagnose einer fehlenden
// Truhe im ersten Stadt-Snapshot.
func countObjectKind(objects []world.Object, kind world.ObjectKind) int {
	count := 0
	for _, object := range objects {
		if object.Kind == kind {
			count++
		}
	}
	return count
}

func (a *PersonalStashActions) captureOrigin(state world.State) {
	if a.originSet {
		return
	}
	a.originSet = true
	a.origin = state.Player.Position
	// Portal arrival beats waypoint because both objects can be visible in Act 1.
	// Distance is taken from the first approach tick, while the character still
	// stands at the graph anchor they arrived from.
	if portal, ok := state.NearestObject(world.ObjectKindTownPortal); ok &&
		world.Distance(state.Player.Position, portal.Position) <= a.maxClickDistance {
		a.origin = portal.Position
		return
	}
	if waypoint, ok := state.NearestObject(world.ObjectKindWaypoint); ok &&
		world.Distance(state.Player.Position, waypoint.Position) <= a.maxClickDistance {
		a.origin = waypoint.Position
	}
}

// approachSettled confirms through consecutive Memory positions that the
// force-move approach has stopped before the hover-click loop starts.
func (a *PersonalStashActions) approachSettled(now time.Time, position world.Position) bool {
	// Live validation showed that D2R can expose the correct Stash hover while
	// ignoring a click sent during residual Force-Move movement.
	if a.lastProgressAt.IsZero() {
		a.lastProgressAt = now
		a.lastPos = position
		a.clicker.Reset()
		return false
	}
	if world.Distance(a.lastPos, position) >= 1 {
		a.lastProgressAt = now
		a.lastPos = position
		a.clicker.Reset()
		return false
	}
	return now.Sub(a.lastProgressAt) >= a.townWalk.SettleTimeout
}

func (a *PersonalStashActions) tickApproach(now time.Time, state world.State, stash world.Object) PersonalStashResult {
	a.clicker.Reset()
	target := stash.Position
	for a.routeIndex < len(personalStashApproachOffsets) {
		offset := personalStashApproachOffsets[a.routeIndex]
		routeTarget := world.Position{X: stash.Position.X + offset.X, Y: stash.Position.Y + offset.Y}
		if world.Distance(state.Player.Position, routeTarget) > 3 {
			target = routeTarget
			break
		}
		a.routeIndex++
		a.lastProgressAt = now
		a.lastPos = state.Player.Position
	}
	if a.walkStuck(now, state.Player.Position) {
		return a.recoverOrFail(now, state, stash)
	}
	return a.forceMoveTo(now, state, stash, target, "personal stash approach")
}

func (a *PersonalStashActions) tickRetreat(now time.Time, state world.State, stash world.Object) PersonalStashResult {
	a.clicker.Reset()
	if world.Distance(state.Player.Position, a.origin) <= a.townWalk.ArrivalDistance {
		a.retreating = false
		a.resetMotion()
		a.log.Info("personal stash approach retry from origin",
			"origin_x", a.origin.X,
			"origin_y", a.origin.Y,
			"player_x", state.Player.Position.X,
			"player_y", state.Player.Position.Y,
		)
		return a.tickApproach(now, state, stash)
	}
	if a.walkStuck(now, state.Player.Position) {
		return a.failStuck()
	}
	return a.forceMoveTo(now, state, stash, a.origin, "personal stash origin return")
}

func (a *PersonalStashActions) walkStuck(now time.Time, position world.Position) bool {
	if a.lastProgressAt.IsZero() || world.Distance(a.lastPos, position) >= 1 {
		a.lastProgressAt = now
		a.lastPos = position
	}
	return now.Sub(a.lastProgressAt) >= a.townWalk.StuckTimeout
}

func (a *PersonalStashActions) recoverOrFail(now time.Time, state world.State, stash world.Object) PersonalStashResult {
	if a.reapproachUsed {
		return a.failStuck()
	}
	a.reapproachUsed = true
	a.retreating = true
	a.resetMotion()
	a.log.Info("personal stash approach stuck, returning to origin",
		"origin_x", a.origin.X,
		"origin_y", a.origin.Y,
		"player_x", state.Player.Position.X,
		"player_y", state.Player.Position.Y,
	)
	return a.tickRetreat(now, state, stash)
}

func (a *PersonalStashActions) failStuck() PersonalStashResult {
	a.Reset()
	return PersonalStashResult{Status: PersonalStashApproachFailed, Reason: "stuck", Done: true}
}

func (a *PersonalStashActions) forceMoveTo(now time.Time, state world.State, stash world.Object, target world.Position, event string) PersonalStashResult {
	if !a.lastMoveAt.IsZero() && now.Sub(a.lastMoveAt) < a.townWalk.MoveInterval {
		return PersonalStashResult{Status: PersonalStashPending}
	}
	win, _ := a.input.Window()
	clientX, clientY, ok := a.projector.Project(state.Player.Position, target, win)
	if !ok {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashApproachFailed, Reason: "projection_failed", Done: true}
	}
	clientX = clampInt(clientX, 0, win.ClientWidth-1)
	clientY = clampInt(clientY, 0, int(float64(win.ClientHeight)*maxTeleportClientYFraction))
	if err := a.input.MoveTo(clientX, clientY); err != nil {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashInputError, Reason: err.Error(), Done: true}
	}
	if err := a.input.PressKey(a.townWalk.ForceMoveKey); err != nil {
		a.Reset()
		return PersonalStashResult{Status: PersonalStashInputError, Reason: err.Error(), Done: true}
	}
	a.lastMoveAt = now
	a.log.Debug(event,
		"unit_id", stash.UnitID,
		"player_x", state.Player.Position.X,
		"player_y", state.Player.Position.Y,
		"stash_x", stash.Position.X,
		"stash_y", stash.Position.Y,
		"distance", world.Distance(state.Player.Position, stash.Position),
		"route_index", a.routeIndex,
		"target_x", target.X,
		"target_y", target.Y,
		"client_x", clientX,
		"client_y", clientY,
	)
	return PersonalStashResult{Status: PersonalStashPending}
}
