package pathing

import (
	"io"
	"log/slog"
	"math"
	"testing"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testClickState(hover world.HoverInfo) world.State {
	return world.State{
		Valid:  true,
		Phase:  world.GamePhaseInGame,
		Player: world.Player{Position: world.Position{X: 5000, Y: 5000}},
		Hover:  hover,
	}
}

func testClickTarget() ClickTarget {
	return ClickTarget{
		UnitID:   42,
		UnitType: world.HoverUnitTypeObject,
		Position: world.Position{X: 5005, Y: 5005},
		Name:     "Waypoint",
	}
}

func TestEntityClickerHitAfterHoverMatch(t *testing.T) {
	in := newMockInput()
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), DefaultConfig().Click)
	target := testClickTarget()

	// First tick: no hover yet — mouse moves, no click.
	res, err := clicker.Tick(testClickState(world.HoverInfo{}), target, 0)
	if err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	if res.Status != ClickPending || res.Done {
		t.Fatalf("Tick() = %+v, want pending", res)
	}
	if len(in.moves) != 1 || len(in.clicks) != 0 {
		t.Fatalf("moves=%d clicks=%d, want 1 move and no click", len(in.moves), len(in.clicks))
	}

	// Second tick: hover confirms the target — click happens.
	hover := world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 42}
	res, err = clicker.Tick(testClickState(hover), target, 0)
	if err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	if res.Status != ClickHit || !res.Done {
		t.Fatalf("Tick() = %+v, want hit", res)
	}
	if len(in.clicks) != 1 {
		t.Fatalf("clicks=%d, want exactly 1", len(in.clicks))
	}
}

// A confirm hook owns the terminal action. It may report not-sent while a
// skill selection is still in flight; the clicker then keeps the confirmed
// hover without moving or left-clicking blindly.
func TestEntityClickerConfirmHookKeepsConfirmedHover(t *testing.T) {
	in := newMockInput()
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), DefaultConfig().Click)
	target := testClickTarget()
	confirmCalls := 0
	target.Confirm = func() (bool, error) {
		confirmCalls++
		return confirmCalls > 1, nil
	}
	if res, err := clicker.Tick(testClickState(world.HoverInfo{}), target, 0); err != nil || res.Status != ClickPending || len(in.moves) != 1 {
		t.Fatalf("probe tick=%+v err=%v moves=%d", res, err, len(in.moves))
	}
	hover := world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: target.UnitID}
	res, err := clicker.Tick(testClickState(hover), target, 0)
	if err != nil || res.Status != ClickPending || res.Done {
		t.Fatalf("preparing confirm tick=%+v err=%v", res, err)
	}
	if len(in.clicks) != 0 || len(in.moves) != 1 {
		t.Fatalf("preparing confirm clicks=%v moves=%d, want no action", in.clicks, len(in.moves))
	}
	res, err = clicker.Tick(testClickState(hover), target, 0)
	if err != nil || res.Status != ClickHit || !res.Done {
		t.Fatalf("confirm tick=%+v err=%v", res, err)
	}
	if len(in.clicks) != 0 {
		t.Fatalf("clicks=%v, the confirm hook owns the action", in.clicks)
	}
	if confirmCalls != 2 {
		t.Fatalf("confirm calls=%d, want 2", confirmCalls)
	}
}

func TestEntityClickerHoverNotFound(t *testing.T) {
	in := newMockInput()
	cfg := DefaultConfig().Click
	cfg.MaxHoverAttempts = 3
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), cfg)
	target := testClickTarget()
	// object-Ziele durchlaufen jede Anker-Phase mit eigenem Probe-Budget.
	wantProbes := cfg.MaxHoverAttempts * (1 + len(cfg.AnchorOffsetTilesSweep))

	var last ClickTickResult
	for i := 0; i <= wantProbes; i++ {
		hover := world.HoverInfo{}
		if i == 2 {
			hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeMonster, UnitID: 99}
		}
		res, err := clicker.Tick(testClickState(hover), target, 0)
		if err != nil {
			t.Fatalf("Tick() error = %v", err)
		}
		last = res
		if res.Done {
			break
		}
	}
	if last.Status != ClickHoverNotFound || !last.Done {
		t.Fatalf("final result = %+v, want hover_not_found", last)
	}
	if last.TargetUnitID != target.UnitID || last.BlockerUnitID != 99 {
		t.Fatalf("evidence = target %d blocker %d, want %d/99", last.TargetUnitID, last.BlockerUnitID, target.UnitID)
	}
	if len(in.clicks) != 0 {
		t.Fatalf("clicks=%d, want 0 (no blind click)", len(in.clicks))
	}
	if len(in.moves) != wantProbes {
		t.Fatalf("moves=%d, want %d (every anchor phase)", len(in.moves), wantProbes)
	}
	// Die Sweep-Anker verschieben die Basis: Phase 2 beginnt nicht auf dem
	// Punkt, den Phase 1 mit demselben Spiral-Index probt hat.
	if in.moves[0] == in.moves[cfg.MaxHoverAttempts] {
		t.Fatalf("sweep phase reused probe point %v, want a shifted anchor", in.moves[0])
	}
}

// Die zusätzlichen Anker-Phasen gelten nur für object-Ziele. Alle anderen
// Ziele behalten das bisherige Probe-Budget, damit ein fehlender Hover bei
// Monstern oder Items nicht länger dauert als zuvor.
func TestEntityClickerSweepOnlyForObjectTargets(t *testing.T) {
	in := newMockInput()
	cfg := DefaultConfig().Click
	cfg.MaxHoverAttempts = 3
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), cfg)
	target := testClickTarget()
	target.UnitType = world.HoverUnitTypeMonster

	var last ClickTickResult
	for i := 0; i <= cfg.MaxHoverAttempts; i++ {
		res, err := clicker.Tick(testClickState(world.HoverInfo{}), target, 0)
		if err != nil {
			t.Fatalf("Tick() error = %v", err)
		}
		last = res
		if res.Done {
			break
		}
	}
	if last.Status != ClickHoverNotFound || !last.Done {
		t.Fatalf("final result = %+v, want hover_not_found", last)
	}
	if len(in.moves) != cfg.MaxHoverAttempts {
		t.Fatalf("moves=%d, want %d (no anchor sweep)", len(in.moves), cfg.MaxHoverAttempts)
	}
}

// Ein erneuter Suchlauf auf demselben Objekt beginnt auf dem bestätigten
// Klickpunkt und endet mit dem gesetzten Budget ohne Anker-Sweep. So kostet
// eine bereits geöffnete Truhe wenige Probes statt der vollen 45.
func TestEntityClickerRepeatsConfirmedOffsetWithProbeBudget(t *testing.T) {
	in := newMockInput()
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), DefaultConfig().Click)
	target := testClickTarget()
	if _, err := clicker.Tick(testClickState(world.HoverInfo{}), target, 0); err != nil {
		t.Fatalf("probe tick error = %v", err)
	}
	hover := world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: target.UnitID}
	if res, err := clicker.Tick(testClickState(hover), target, 0); err != nil || res.Status != ClickHit {
		t.Fatalf("hit tick = %+v err=%v", res, err)
	}
	hitProbe := in.moves[0]

	target.ProbeBudget = 3
	var last ClickTickResult
	for i := 0; i < 10; i++ {
		res, err := clicker.Tick(testClickState(world.HoverInfo{}), target, 0)
		if err != nil {
			t.Fatalf("re-probe tick error = %v", err)
		}
		last = res
		if res.Done {
			break
		}
	}
	if last.Status != ClickHoverNotFound || !last.Done {
		t.Fatalf("re-probe result = %+v, want hover_not_found", last)
	}
	if got := len(in.moves) - 1; got != target.ProbeBudget {
		t.Fatalf("re-probe moves = %d, want %d without anchor sweep", got, target.ProbeBudget)
	}
	if in.moves[1] != hitProbe {
		t.Fatalf("first re-probe = %v, want the confirmed point %v", in.moves[1], hitProbe)
	}
}

func TestEntityClickerNoClickOnWrongUnit(t *testing.T) {
	in := newMockInput()
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), DefaultConfig().Click)
	target := testClickTarget()

	if _, err := clicker.Tick(testClickState(world.HoverInfo{}), target, 0); err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	// Hovering a monster with the same UnitID must not trigger a click.
	wrongType := world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeMonster, UnitID: 42}
	res, err := clicker.Tick(testClickState(wrongType), target, 0)
	if err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	if res.Status != ClickPending || len(in.clicks) != 0 {
		t.Fatalf("res=%+v clicks=%d, want pending without click", res, len(in.clicks))
	}
	// Hovering a different object must not trigger a click either.
	wrongID := world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 43}
	res, err = clicker.Tick(testClickState(wrongID), target, 0)
	if err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	if res.Status != ClickPending || len(in.clicks) != 0 {
		t.Fatalf("res=%+v clicks=%d, want pending without click", res, len(in.clicks))
	}
}

func TestEntityClickerTooFar(t *testing.T) {
	in := newMockInput()
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), DefaultConfig().Click)
	target := testClickTarget()
	target.Position = world.Position{X: 5100, Y: 5100}

	res, err := clicker.Tick(testClickState(world.HoverInfo{}), target, 15)
	if err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	if res.Status != ClickTooFar || !res.Done {
		t.Fatalf("Tick() = %+v, want too_far", res)
	}
	if len(in.moves) != 0 {
		t.Fatalf("moves=%d, want 0", len(in.moves))
	}
}

func TestEntityClickerProjectionFailedWithoutWindow(t *testing.T) {
	in := newMockInput()
	in.unbound = true
	clicker := NewEntityClicker(testLogger(), in, DefaultRelativeProjector(), DefaultConfig().Click)

	res, err := clicker.Tick(testClickState(world.HoverInfo{}), testClickTarget(), 0)
	if err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	if res.Status != ClickProjectionFailed || !res.Done {
		t.Fatalf("Tick() = %+v, want projection_failed", res)
	}
}

func TestEntityClickerProjectionFailedInsideBottomUI(t *testing.T) {
	in := newMockInput()
	clicker := NewEntityClicker(testLogger(), in, fixedProjector{x: 426, y: 800, ok: true}, DefaultConfig().Click)

	res, err := clicker.Tick(testClickState(world.HoverInfo{}), testClickTarget(), 0)
	if err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	if res.Status != ClickProjectionFailed || !res.Done {
		t.Fatalf("Tick() = %+v, want projection_failed", res)
	}
	if len(in.moves) != 0 || len(in.clicks) != 0 {
		t.Fatalf("moves=%d clicks=%d, want no UI input", len(in.moves), len(in.clicks))
	}
}

func TestSpiralOffsetDeterministic(t *testing.T) {
	x0, y0 := spiralOffset(0, 40)
	if x0 != 4 || y0 != 0 {
		t.Fatalf("spiralOffset(0) = (%d,%d), want (4,0)", x0, y0)
	}
	for attempt := 0; attempt < 5; attempt++ {
		x1, y1 := spiralOffset(attempt, 40)
		x2, y2 := spiralOffset(attempt, 40)
		if x1 != x2 || y1 != y2 {
			t.Fatalf("spiralOffset(%d) not deterministic: (%d,%d) vs (%d,%d)", attempt, x1, y1, x2, y2)
		}
	}
	// Offsets must vary across attempts so new screen positions are probed.
	x1, y1 := spiralOffset(1, 40)
	x3, y3 := spiralOffset(3, 40)
	if x1 == x3 && y1 == y3 {
		t.Fatalf("spiral offsets for attempts 1 and 3 identical: (%d,%d)", x1, y1)
	}
}

func TestAnchoredPosition(t *testing.T) {
	got := anchoredPosition(world.Position{X: 100, Y: 50}, 2)
	if got != (world.Position{X: 98, Y: 48}) {
		t.Fatalf("anchoredPosition() = %+v, want {98 48}", got)
	}
	// Near-zero coordinates must not underflow.
	got = anchoredPosition(world.Position{X: 1, Y: 0}, 2)
	if got != (world.Position{X: 1, Y: 0}) {
		t.Fatalf("anchoredPosition() low coords = %+v, want unchanged", got)
	}
}

func TestProjectHoverProbeStartsAboveGroundAndSearchesDistinctPoints(t *testing.T) {
	projector := DefaultRelativeProjector()
	cfg := DefaultConfig().Click
	win := input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}
	player := world.Position{X: 100, Y: 100}
	target := world.Position{X: 105, Y: 100}
	_, groundY, ok := projector.Project(player, target, win)
	if !ok {
		t.Fatal("ground projection failed")
	}
	firstX, firstY, ok := ProjectHoverProbe(projector, player, target, win, cfg, 0)
	if !ok {
		t.Fatal("first hover probe failed")
	}
	secondX, secondY, ok := ProjectHoverProbe(projector, player, target, win, cfg, 1)
	if !ok {
		t.Fatal("second hover probe failed")
	}
	if firstY >= groundY-30 {
		t.Fatalf("first hover probe y=%d, ground y=%d; want visible-body anchor above ground", firstY, groundY)
	}
	if firstX == secondX && firstY == secondY {
		t.Fatalf("hover probes repeated (%d,%d)", firstX, firstY)
	}
}

// Measured offsets from confirmed clicks take priority over the spiral, so a
// known sprite is reached on the first probe. The spiral must still cover the
// remaining attempts. See `entity click confirmed` -> offset_ref_x/y.
func TestProjectHoverProbePrefersCalibratedOffsets(t *testing.T) {
	projector := DefaultRelativeProjector()
	cfg := ClickConfig{
		MaxHoverAttempts:  15,
		SpiralStepDegrees: 40,
		AnchorOffsetTiles: 0,
		PreferredOffsets:  []ClickOffset{{X: 7, Y: -13}, {X: -4, Y: -18}},
	}
	player := world.Position{X: 5000, Y: 5000}
	target := world.Position{X: 5003, Y: 5000}
	win := input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}
	baseX, baseY, ok := projector.Project(player, target, win)
	if !ok {
		t.Fatal("720p projection failed")
	}

	for attempt, offset := range cfg.PreferredOffsets {
		gotX, gotY, ok := ProjectHoverProbe(projector, player, target, win, cfg, attempt)
		if !ok {
			t.Fatalf("probe %d failed", attempt)
		}
		if gotX != baseX+offset.X || gotY != baseY+offset.Y {
			t.Fatalf("probe %d = (%d,%d), want calibrated (%d,%d)",
				attempt, gotX, gotY, baseX+offset.X, baseY+offset.Y)
		}
		_, _, refX, refY, ok := projectHoverProbe(projector, player, target, win, cfg, attempt)
		if !ok || refX != offset.X || refY != offset.Y {
			t.Fatalf("probe %d reported offset (%d,%d), want (%d,%d)", attempt, refX, refY, offset.X, offset.Y)
		}
	}

	dx, dy := spiralOffset(len(cfg.PreferredOffsets), cfg.SpiralStepDegrees)
	gotX, gotY, ok := ProjectHoverProbe(projector, player, target, win, cfg, len(cfg.PreferredOffsets))
	if !ok {
		t.Fatal("spiral fallback failed")
	}
	if gotX != baseX+dx || gotY != baseY+dy {
		t.Fatalf("spiral fallback = (%d,%d), want (%d,%d)", gotX, gotY, baseX+dx, baseY+dy)
	}
}

// A calibrated offset is a reference pixel value, so it must scale exactly like
// the spiral: 1.0 at 1280×720 and 1.5 at 1920×1080.
func TestProjectHoverProbeScalesCalibratedOffsetsWithClientWidth(t *testing.T) {
	projector := DefaultRelativeProjector()
	cfg := ClickConfig{
		MaxHoverAttempts:  15,
		SpiralStepDegrees: 40,
		AnchorOffsetTiles: 0,
		PreferredOffsets:  []ClickOffset{{X: 10, Y: -6}},
	}
	player := world.Position{X: 5000, Y: 5000}
	target := world.Position{X: 5003, Y: 5000}
	win720 := input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}
	win1080 := input.WindowInfo{ClientWidth: 1920, ClientHeight: 1080}
	base720X, base720Y, ok := projector.Project(player, target, win720)
	if !ok {
		t.Fatal("720p projection failed")
	}
	base1080X, base1080Y, ok := projector.Project(player, target, win1080)
	if !ok {
		t.Fatal("1080p projection failed")
	}

	got720X, got720Y, ok := ProjectHoverProbe(projector, player, target, win720, cfg, 0)
	if !ok {
		t.Fatal("720p probe failed")
	}
	if got720X != base720X+10 || got720Y != base720Y-6 {
		t.Fatalf("720p probe = (%d,%d), want (%d,%d)", got720X, got720Y, base720X+10, base720Y-6)
	}

	want1080X := base1080X + int(math.Round(10*1.5))
	want1080Y := base1080Y + int(math.Round(-6*1.5))
	got1080X, got1080Y, ok := ProjectHoverProbe(projector, player, target, win1080, cfg, 0)
	if !ok {
		t.Fatal("1080p probe failed")
	}
	if got1080X != want1080X || got1080Y != want1080Y {
		t.Fatalf("1080p probe = (%d,%d), want scaled (%d,%d)", got1080X, got1080Y, want1080X, want1080Y)
	}
}

// Gate 23 at 1080p: the world scales 1.5× with the client, so the probe spiral
// must scale too. A fixed 720p spiral would keep probing a tiny patch of the
// taller hut chest sprite and end in hover_not_found.
func TestProjectHoverProbeScalesSpiralWithClientWidth(t *testing.T) {
	projector := DefaultRelativeProjector()
	cfg := ClickConfig{MaxHoverAttempts: 15, SpiralStepDegrees: 40, AnchorOffsetTiles: 0}
	player := world.Position{X: 5000, Y: 5000}
	target := world.Position{X: 5003, Y: 5000}

	win720 := input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}
	base720X, base720Y, ok := projector.Project(player, target, win720)
	if !ok {
		t.Fatal("720p projection failed")
	}
	win1080 := input.WindowInfo{ClientWidth: 1920, ClientHeight: 1080}
	base1080X, base1080Y, ok := projector.Project(player, target, win1080)
	if !ok {
		t.Fatal("1080p projection failed")
	}

	for attempt := 0; attempt < 5; attempt++ {
		dx, dy := spiralOffset(attempt, cfg.SpiralStepDegrees)

		got720X, got720Y, ok := ProjectHoverProbe(projector, player, target, win720, cfg, attempt)
		if !ok {
			t.Fatalf("720p probe %d failed", attempt)
		}
		if got720X != base720X+dx || got720Y != base720Y+dy {
			t.Fatalf("720p probe %d = (%d,%d), want unchanged reference offset (%d,%d)",
				attempt, got720X, got720Y, base720X+dx, base720Y+dy)
		}

		want1080X := base1080X + int(math.Round(float64(dx)*1.5))
		want1080Y := base1080Y + int(math.Round(float64(dy)*1.5))
		got1080X, got1080Y, ok := ProjectHoverProbe(projector, player, target, win1080, cfg, attempt)
		if !ok {
			t.Fatalf("1080p probe %d failed", attempt)
		}
		if got1080X != want1080X || got1080Y != want1080Y {
			t.Fatalf("1080p probe %d = (%d,%d), want scaled (%d,%d)",
				attempt, got1080X, got1080Y, want1080X, want1080Y)
		}
	}
}
