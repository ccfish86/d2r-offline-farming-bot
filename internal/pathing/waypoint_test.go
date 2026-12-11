package pathing

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

func waypointState() world.State {
	return world.State{
		At:    time.Now(),
		Valid: true,
		Area:  world.LookupArea(world.RogueEncampment),
		Player: world.Player{
			Position: world.Position{X: 100, Y: 100},
		},
		Objects: []world.Object{
			{Kind: world.ObjectKindWaypoint, UnitID: 7, Position: world.Position{X: 105, Y: 105}, Name: "Waypoint"},
		},
	}
}

func TestWaypointActionsTickTownWaypointPendingThenClicked(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	st := waypointState()

	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.moves) != 1 {
		t.Fatalf("first tick = %+v moves=%v, want pending with move", res, in.moves)
	}

	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionClicked || !res.Done {
		t.Fatalf("second tick = %+v, want clicked done", res)
	}
	if len(in.clicks) != 1 || in.clicks[0] != input.MouseLeft {
		t.Fatalf("clicks = %v, want [left]", in.clicks)
	}
}

func TestWaypointActionsTickTownWaypointFailures(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		in := newMockInput()
		actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
		res := actions.TickTownWaypoint(context.Background(), world.State{Valid: true})
		if res.Status != WaypointActionNotFound || !res.Done {
			t.Fatalf("res = %+v, want not_found", res)
		}
	})

	t.Run("too far walks, detours, clicks the object, then fails when it does not arrive", func(t *testing.T) {
		in := newMockInput()
		cfg := DefaultConfig()
		cfg.Waypoint.MaxClickDistance = 1
		cfg.TownWalk.StuckTimeout = 3 * time.Second
		actions := NewWaypointActions(config.NewLogger("error"), in, cfg)
		st := waypointState()
		st.At = time.Unix(100, 0)
		res := actions.TickTownWaypoint(context.Background(), st)
		if res.Status != WaypointActionPending || len(in.moves) != 1 || len(in.keys) != 1 {
			t.Fatalf("approach tick = %+v moves=%v keys=%v, want one force move", res, in.moves, in.keys)
		}

		// Erster Stillstand: Detour wird ausgelöst, nicht direkt farClick.
		st.At = st.At.Add(3500 * time.Millisecond)
		res = actions.TickTownWaypoint(context.Background(), st)
		if res.Status != WaypointActionPending || !actions.detourTried || actions.farClickTried {
			t.Fatalf("detour tick = %+v detour=%v farClick=%v, want detour started", res, actions.detourTried, actions.farClickTried)
		}

		// Detour-Zeitraum vergeht ohne Fortschritt: farClick wird ausgelöst.
		st.At = st.At.Add(waypointDetourTimeout + time.Second)
		res = actions.TickTownWaypoint(context.Background(), st)
		if res.Status != WaypointActionPending || !actions.farClickTried {
			t.Fatalf("stuck tick = %+v farClick=%v, want farClick after detour", res, actions.farClickTried)
		}

		st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
		st.At = st.At.Add(50 * time.Millisecond)
		res = actions.TickTownWaypoint(context.Background(), st)
		if res.Status != WaypointActionPending || actions.farClickAt.IsZero() || len(in.clicks) != 1 {
			t.Fatalf("far click tick = %+v clicks=%v, want one object click while walking", res, in.clicks)
		}

		// Der Klick bewegte den Charakter nicht: Erst nach dem neuen Stillstand
		// ist der Wegpunkt unerreichbar.
		st.At = st.At.Add(cfg.TownWalk.SettleTimeout + time.Second)
		res = actions.TickTownWaypoint(context.Background(), st)
		if res.Status != WaypointActionTooFar || !res.Done {
			t.Fatalf("unreached tick = %+v, want too_far", res)
		}
	})

	t.Run("projection failed", func(t *testing.T) {
		in := newMockInput()
		in.unbound = true
		actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
		res := actions.TickTownWaypoint(context.Background(), waypointState())
		if res.Status != WaypointActionProjectionFailed || !res.Done {
			t.Fatalf("res = %+v, want projection_failed", res)
		}
	})

	t.Run("input error", func(t *testing.T) {
		in := newMockInput()
		in.moveErr = fmt.Errorf("move failed")
		actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
		res := actions.TickTownWaypoint(context.Background(), waypointState())
		if res.Status != WaypointActionInputError || !res.Done {
			t.Fatalf("res = %+v, want input_error", res)
		}
	})

	t.Run("hover not found after bounded recovery", func(t *testing.T) {
		in := newMockInput()
		cfg := DefaultConfig()
		cfg.Click.MaxHoverAttempts = 1
		actions := NewWaypointActions(config.NewLogger("error"), in, cfg)
		st := waypointState()
		st.At = time.Unix(100, 0)
		// Nah genug am Wegpunkt: die Erholung muss nicht erst anlaufen.
		st.Player.Position = world.Position{X: 103, Y: 103}

		var res WaypointActionResult
		for i := 0; i < 40 && !res.Done; i++ {
			st.At = st.At.Add(time.Millisecond)
			res = actions.TickTownWaypoint(context.Background(), st)
		}
		if res.Status != WaypointActionHoverNotFound || !res.Done {
			t.Fatalf("res = %+v, want hover_not_found", res)
		}
		if len(in.clicks) != 0 {
			t.Fatalf("clicks = %v, want no blind click", in.clicks)
		}
		if actions.hoverRecoveries != 0 || actions.closeIn {
			t.Fatalf("recovery state = %d closeIn=%v, want reset after the terminal result", actions.hoverRecoveries, actions.closeIn)
		}
	})

	t.Run("hover recovery closes in before retrying", func(t *testing.T) {
		in := newMockInput()
		cfg := DefaultConfig()
		cfg.Click.MaxHoverAttempts = 1
		actions := NewWaypointActions(config.NewLogger("error"), in, cfg)
		st := waypointState()
		st.At = time.Unix(100, 0)

		var res WaypointActionResult
		for i := 0; i < 40 && len(in.keys) == 0; i++ {
			st.At = st.At.Add(time.Millisecond)
			res = actions.TickTownWaypoint(context.Background(), st)
		}
		if res.Status != WaypointActionPending || len(in.keys) != 1 || len(in.clicks) != 0 {
			t.Fatalf("recovery tick = %+v keys=%v clicks=%v, want one force move", res, in.keys, in.clicks)
		}
		if actions.hoverRecoveries != 1 || !actions.closeIn {
			t.Fatalf("recovery state = %d closeIn=%v, want 1/true", actions.hoverRecoveries, actions.closeIn)
		}
	})
}

func TestWaypointActionsWalksIntoClickRangeBeforeClicking(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	st := waypointState()
	st.At = time.Unix(100, 0)
	st.Objects[0].Position = world.Position{X: 120, Y: 100}

	// 20 Felder entfernt: erst Force Move, kein Klick.
	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.moves) != 1 || len(in.clicks) != 0 {
		t.Fatalf("far tick = %+v moves=%v clicks=%v, want force move only", res, in.moves, in.clicks)
	}

	// Innerhalb der Ankunftsdistanz, aber noch in Bewegung: kein Klick.
	st.Player.Position = world.Position{X: 113, Y: 100}
	st.At = st.At.Add(100 * time.Millisecond)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.moves) != 1 {
		t.Fatalf("settling tick = %+v moves=%v, want pending without input", res, in.moves)
	}

	// Ruhe nach der Bewegung: der Hover-Klick-Loop startet.
	st.At = st.At.Add(DefaultConfig().TownWalk.SettleTimeout)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.moves) != 2 || len(in.clicks) != 0 {
		t.Fatalf("aim tick = %+v moves=%v clicks=%v", res, in.moves, in.clicks)
	}
	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionClicked || !res.Done || len(in.clicks) != 1 {
		t.Fatalf("click tick = %+v clicks=%v, want clicked", res, in.clicks)
	}
}

// Bleibt der Anlauf vor dem Wegpunkt an Wasser oder einer Kante stehen, weicht
// der Bot senkrecht aus (Detour), klickt dann das sichtbare Objekt an und öffnet
// den Wegpunkt danach aus Klick-Reichweite — statt den Lauf mit too_far zu beenden.
func TestWaypointActionsWalksInAfterStuckApproachByClickingTheObject(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	st := waypointState()
	st.At = time.Unix(100, 0)
	// Versatz wie an den Kurast-Docks: 21 Kacheln schräg oberhalb. Der
	// schräge Versatz hält die Projektion im klickbaren Bildbereich; gerade
	// nach Osten läge der Anker unter der 0.74-Höhenlinie.
	st.Objects[0].Position = world.Position{X: 119, Y: 91}

	// 21 Kacheln: außerhalb des Gates, Anlauf mit Force Move.
	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.keys) != 1 {
		t.Fatalf("approach tick = %+v keys=%v, want one force move", res, in.keys)
	}

	// Erster Stillstand: Detour wird ausgelöst.
	st.At = st.At.Add(DefaultConfig().TownWalk.StuckTimeout + 100*time.Millisecond)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || !actions.detourTried {
		t.Fatalf("detour tick = %+v detour=%v, want detour started", res, actions.detourTried)
	}

	// Detour-Zeit vergeht: farClick wird ausgelöst.
	st.At = st.At.Add(waypointDetourTimeout + 100*time.Millisecond)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || !actions.farClickTried {
		t.Fatalf("stuck tick = %+v farClick=%v, want an object click", res, actions.farClickTried)
	}
	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.clicks) != 1 {
		t.Fatalf("far click tick = %+v clicks=%v, want one object click", res, in.clicks)
	}

	// Der Charakter läuft zum Wegpunkt und steht danach in Klick-Reichweite.
	st.Player.Position = world.Position{X: 108, Y: 96}
	st.Hover = world.HoverInfo{}
	st.At = st.At.Add(2 * time.Second)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.clicks) != 1 {
		t.Fatalf("walk-in tick = %+v clicks=%v, want pending while walking", res, in.clicks)
	}

	st.At = st.At.Add(DefaultConfig().TownWalk.SettleTimeout)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.moves) == 0 {
		t.Fatalf("aim tick = %+v, want a hover probe", res)
	}
	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionClicked || !res.Done {
		t.Fatalf("click tick = %+v, want clicked", res)
	}
}

func TestWaypointActionsResetClearsHoverState(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	st := waypointState()

	_ = actions.TickTownWaypoint(context.Background(), st)
	actions.Reset()
	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending {
		t.Fatalf("res = %+v, want pending after reset", res)
	}
	if len(in.clicks) != 0 {
		t.Fatalf("clicks = %v, want none after reset", in.clicks)
	}
}

func waypointMenuState() world.State {
	return world.State{Valid: true, Phase: world.GamePhaseInGame, Area: world.LookupArea(world.RogueEncampment), UI: world.UIState{WaypointOpen: true}}
}

func TestDefaultWaypointTargetRegistryGeometryCandidates(t *testing.T) {
	registry := DefaultWaypointTargetRegistry()
	want := map[WaypointTargetID]WaypointTargetAction{
		WaypointTargetStonyField:          {Act: 1, TabX: 159, TabY: 148, RowX: 200, RowY: 260, ExpectedAreaID: world.StonyField},
		WaypointTargetBlackMarsh:          {Act: 1, TabX: 159, TabY: 148, RowX: 200, RowY: 342, ExpectedAreaID: world.BlackMarsh},
		WaypointTargetDuranceOfHateLevel2: {Act: 3, TabX: 273, TabY: 148, RowX: 200, RowY: 506, ExpectedAreaID: world.DuranceOfHateLevel2},
		WaypointTargetLowerKurast:         {Act: 3, TabX: 273, TabY: 148, RowX: 200, RowY: 342, ExpectedAreaID: world.LowerKurast},
		WaypointTargetArcaneSanctuary:     {Act: 2, TabX: 216, TabY: 148, RowX: 200, RowY: 465, ExpectedAreaID: world.ArcaneSanctuary},
		WaypointTargetHallsOfPain:         {Act: 5, TabX: 387, TabY: 148, RowX: 200, RowY: 383, ExpectedAreaID: world.HallsOfPain},
		WaypointTargetRogueEncampment:     {Act: 1, TabX: 159, TabY: 148, RowX: 200, RowY: 178, ExpectedAreaID: world.RogueEncampment},
	}
	if len(registry.Actions()) != len(want) {
		t.Fatalf("Actions = %d, want %d", len(registry.Actions()), len(want))
	}
	for id, expected := range want {
		action, ok := registry.Action(id)
		if !ok || action.Act != expected.Act || action.TabX != expected.TabX || action.TabY != expected.TabY || action.RowX != expected.RowX || action.RowY != expected.RowY || action.ExpectedAreaID != expected.ExpectedAreaID || action.ClientWidth != 1280 || action.ClientHeight != 720 || action.SettleMs != 200 {
			t.Fatalf("Action(%s) = %+v, want geometry candidate %+v", id, action, expected)
		}
	}
}

func TestWaypointActionsSelectTargetTabSettleAndRow(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	now := time.Now()
	state := waypointMenuState()
	actions.noteMenuRequested(now, world.Position{})

	res := actions.SelectWaypointTarget(context.Background(), state, WaypointTargetDuranceOfHateLevel2, now)
	if res.Status != WaypointActionPending || len(in.clicks) != 0 {
		t.Fatalf("pre-settle tick = %+v clicks=%v, want pending with no input", res, in.clicks)
	}
	readyAt := now.Add(waypointMenuOpenSettle)
	res = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetDuranceOfHateLevel2, readyAt)
	if res.Status != WaypointActionPending || len(in.moves) != 1 || in.moves[0] != [2]int{273, 148} || len(in.clicks) != 1 {
		t.Fatalf("tab tick = %+v moves=%v clicks=%v", res, in.moves, in.clicks)
	}
	res = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetDuranceOfHateLevel2, readyAt.Add(199*time.Millisecond))
	if res.Status != WaypointActionPending || len(in.clicks) != 1 {
		t.Fatalf("settle tick = %+v clicks=%v, want no input", res, in.clicks)
	}
	res = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetDuranceOfHateLevel2, readyAt.Add(200*time.Millisecond))
	if res.Status != WaypointActionClicked || !res.Done || len(in.moves) != 2 || in.moves[1] != [2]int{200, 506} || len(in.clicks) != 2 {
		t.Fatalf("row tick = %+v moves=%v clicks=%v", res, in.moves, in.clicks)
	}
	res = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetDuranceOfHateLevel2, readyAt.Add(time.Second))
	if res.Status != WaypointActionClicked || len(in.clicks) != 2 {
		t.Fatalf("completed tick = %+v clicks=%v, want no repeated click", res, in.clicks)
	}
}

func TestWaypointActionsSelectsLowerKurastAct3Row(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	now := time.Now()
	state := waypointMenuState()
	actions.noteMenuRequested(now, world.Position{})
	readyAt := now.Add(waypointMenuOpenSettle)

	res := actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, readyAt)
	if res.Status != WaypointActionPending || len(in.moves) != 1 || in.moves[0] != [2]int{273, 148} {
		t.Fatalf("tab tick = %+v moves=%v", res, in.moves)
	}
	res = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, readyAt.Add(200*time.Millisecond))
	if res.Status != WaypointActionClicked || !res.Done || len(in.moves) != 2 || in.moves[1] != [2]int{200, 342} {
		t.Fatalf("row tick = %+v moves=%v", res, in.moves)
	}
}

func TestWaypointActionsSelectTargetFailsClosed(t *testing.T) {
	t.Run("menu unconfirmed", func(t *testing.T) {
		in := newMockInput()
		actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
		res := actions.SelectWaypointTarget(context.Background(), world.State{Valid: true, Phase: world.GamePhaseInGame}, WaypointTargetBlackMarsh, time.Now())
		if res.Status != WaypointActionUIUnconfirmed || len(in.clicks) != 0 {
			t.Fatalf("res=%+v clicks=%v", res, in.clicks)
		}
	})
	t.Run("sticky open without object click", func(t *testing.T) {
		in := newMockInput()
		actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
		res := actions.SelectWaypointTarget(context.Background(), waypointMenuState(), WaypointTargetBlackMarsh, time.Now())
		if res.Status != WaypointActionUIUnconfirmed || len(in.clicks) != 0 {
			t.Fatalf("res=%+v clicks=%v, want ui_unconfirmed without our open click", res, in.clicks)
		}
	})
	t.Run("unsupported resolution", func(t *testing.T) {
		in := newMockInput()
		in.window.ClientWidth = 1920
		actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
		now := time.Now()
		actions.noteMenuRequested(now, world.Position{})
		res := actions.SelectWaypointTarget(context.Background(), waypointMenuState(), WaypointTargetBlackMarsh, now)
		if res.Status != WaypointActionUnsupportedResolution || len(in.clicks) != 0 {
			t.Fatalf("res=%+v clicks=%v", res, in.clicks)
		}
	})
	t.Run("unknown target", func(t *testing.T) {
		in := newMockInput()
		actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
		res := actions.SelectWaypointTarget(context.Background(), waypointMenuState(), WaypointTargetID("unknown"), time.Now())
		if res.Status != WaypointActionTargetUnsupported || len(in.clicks) != 0 {
			t.Fatalf("res=%+v clicks=%v", res, in.clicks)
		}
	})
}

func TestWaypointActionsSelectionResetRestartsAtActTab(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	now := time.Now()
	actions.noteMenuRequested(now, world.Position{})
	readyAt := now.Add(waypointMenuOpenSettle)
	_ = actions.SelectWaypointTarget(context.Background(), waypointMenuState(), WaypointTargetBlackMarsh, readyAt)
	actions.Reset()
	actions.noteMenuRequested(readyAt, world.Position{})
	res := actions.SelectWaypointTarget(context.Background(), waypointMenuState(), WaypointTargetBlackMarsh, readyAt.Add(waypointMenuOpenSettle))
	if res.Status != WaypointActionPending || len(in.moves) != 2 || in.moves[1] != [2]int{159, 148} || len(in.clicks) != 2 {
		t.Fatalf("res=%+v moves=%v clicks=%v", res, in.moves, in.clicks)
	}
}

func TestWaypointActionsRetryDestinationSelectionResendsMenuClicks(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	state := waypointMenuState()
	now := time.Now()
	actions.noteMenuRequested(now, world.Position{})
	readyAt := now.Add(waypointMenuOpenSettle)

	// Der reguläre Versand endet mit dem Zeilenklick.
	_ = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, readyAt)
	res := actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, readyAt.Add(200*time.Millisecond))
	if res.Status != WaypointActionClicked || len(in.clicks) != 2 {
		t.Fatalf("select res=%+v clicks=%v", res, in.clicks)
	}

	// Nach einem verlorenen Klick wiederholt der Neuversand Tab und Zeile
	// vollständig, ohne eigene Menü-Evidenz zu verlangen.
	retryAt := readyAt.Add(6 * time.Second)
	res = actions.RetryDestinationSelection(context.Background(), state, WaypointTargetLowerKurast, retryAt)
	if res.Status != WaypointActionPending || len(in.moves) != 3 || in.moves[2] != [2]int{273, 148} {
		t.Fatalf("retry tab res=%+v moves=%v", res, in.moves)
	}
	res = actions.RetryDestinationSelection(context.Background(), state, WaypointTargetLowerKurast, retryAt.Add(200*time.Millisecond))
	if res.Status != WaypointActionClicked || !res.Done || len(in.moves) != 4 || in.moves[3] != [2]int{200, 342} {
		t.Fatalf("retry row res=%+v moves=%v", res, in.moves)
	}
}

func TestWaypointActionsRetryDestinationSelectionFailsClosed(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	res := actions.RetryDestinationSelection(context.Background(), world.State{Valid: true, Phase: world.GamePhaseLoading}, WaypointTargetLowerKurast, time.Now())
	if res.Status != WaypointActionUIUnconfirmed || len(in.clicks) != 0 || len(in.moves) != 0 {
		t.Fatalf("res=%+v moves=%v clicks=%v, want no input", res, in.moves, in.clicks)
	}
}

func TestWaypointActionsReopenAllowsFreshDestinationSelection(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	state := waypointMenuState()
	state.Player.Position = world.Position{X: 100, Y: 100}
	now := time.Now()
	actions.noteMenuRequested(now, state.Player.Position)
	readyAt := now.Add(waypointMenuOpenSettle)
	_ = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, readyAt)
	_ = actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, readyAt.Add(200*time.Millisecond))

	// Ein erneut geöffnetes Panel hat keine Auswahl: der nächste Versand
	// beginnt wieder am Akt-Tab und klickt die Zeile erneut.
	town := waypointState()
	town.At = readyAt.Add(time.Second)
	_ = actions.TickTownWaypoint(context.Background(), town)
	town.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	if res := actions.TickTownWaypoint(context.Background(), town); res.Status != WaypointActionClicked {
		t.Fatalf("reopen res=%+v", res)
	}
	selectAt := town.At.Add(waypointMenuOpenSettle)
	if res := actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, selectAt); res.Status != WaypointActionPending {
		t.Fatalf("fresh tab res=%+v", res)
	}
	res := actions.SelectWaypointTarget(context.Background(), state, WaypointTargetLowerKurast, selectAt.Add(200*time.Millisecond))
	if res.Status != WaypointActionClicked || !res.Done {
		t.Fatalf("fresh row res=%+v", res)
	}
}

func TestWaypointActionsSelectWaitsPostOpenSettleAndPosition(t *testing.T) {
	in := newMockInput()
	cfg := DefaultConfig()
	cfg.TownWalk.SettleTimeout = 200 * time.Millisecond
	actions := NewWaypointActions(config.NewLogger("error"), in, cfg)
	now := time.Now()
	state := waypointMenuState()
	state.Player.Position = world.Position{X: 10, Y: 10}
	actions.noteMenuRequested(now, state.Player.Position)

	res := actions.SelectWaypointTarget(context.Background(), state, WaypointTargetBlackMarsh, now.Add(499*time.Millisecond))
	if res.Status != WaypointActionPending || len(in.clicks) != 0 {
		t.Fatalf("early tick = %+v clicks=%v", res, in.clicks)
	}

	// Still sliding after open-settle window: restart position settle.
	moved := state
	moved.Player.Position = world.Position{X: 12, Y: 10}
	at := now.Add(waypointMenuOpenSettle)
	res = actions.SelectWaypointTarget(context.Background(), moved, WaypointTargetBlackMarsh, at)
	if res.Status != WaypointActionPending || len(in.clicks) != 0 {
		t.Fatalf("sliding tick = %+v clicks=%v", res, in.clicks)
	}
	res = actions.SelectWaypointTarget(context.Background(), moved, WaypointTargetBlackMarsh, at.Add(199*time.Millisecond))
	if res.Status != WaypointActionPending || len(in.clicks) != 0 {
		t.Fatalf("pre-position-settle = %+v clicks=%v", res, in.clicks)
	}
	res = actions.SelectWaypointTarget(context.Background(), moved, WaypointTargetBlackMarsh, at.Add(200*time.Millisecond))
	if res.Status != WaypointActionPending || len(in.clicks) != 1 || in.moves[0] != [2]int{159, 148} {
		t.Fatalf("tab after settle = %+v moves=%v clicks=%v", res, in.moves, in.clicks)
	}
}

func TestWaypointActionsObjectClickArmsMenuSettle(t *testing.T) {
	in := newMockInput()
	actions := NewWaypointActions(config.NewLogger("error"), in, DefaultConfig())
	st := waypointState()
	st.At = time.Unix(100, 0)

	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending {
		t.Fatalf("aim tick = %+v", res)
	}
	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionClicked || actions.menuRequestedAt != st.At {
		t.Fatalf("click tick = %+v menuRequestedAt=%v want %v", res, actions.menuRequestedAt, st.At)
	}
}

// fakeWaypointCaster mimics the sorceress Telekinesis opener: the first
// confirmed hover only selects the skill, the next tick casts.
type fakeWaypointCaster struct {
	calls      int
	sent       bool
	rangeTiles float64
}

func (f *fakeWaypointCaster) CastWaypoint(world.State) (bool, error) {
	f.calls++
	return f.sent, nil
}

func (f *fakeWaypointCaster) CastRangeTiles() float64 { return f.rangeTiles }

func TestWaypointActionsCastsFromRangeWithoutWalking(t *testing.T) {
	in := newMockInput()
	cfg := DefaultConfig()
	actions := NewWaypointActions(config.NewLogger("error"), in, cfg)
	caster := &fakeWaypointCaster{rangeTiles: cfg.Waypoint.MaxClickDistance + 5}
	actions.SetCaster(caster)
	st := waypointState()
	st.At = time.Unix(100, 0)
	st.Objects[0].Position = world.Position{X: 100 + uint32(cfg.Waypoint.MaxClickDistance) + 2, Y: 100}

	// Hover-Probe, noch kein Zauber.
	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || caster.calls != 0 || len(in.keys) != 0 {
		t.Fatalf("probe tick = %+v cast_calls=%d keys=%v", res, caster.calls, in.keys)
	}

	// Bestätigter Hover, aber die Skill-Auswahl läuft noch: kein Klick.
	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || caster.calls != 1 || len(in.clicks) != 0 {
		t.Fatalf("select tick = %+v cast_calls=%d clicks=%v", res, caster.calls, in.clicks)
	}

	// Zauber bestätigt: Menü ist angefordert, der Charakter bleibt stehen.
	caster.sent = true
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionClicked || !res.Done || caster.calls != 2 {
		t.Fatalf("cast tick = %+v cast_calls=%d", res, caster.calls)
	}
	if len(in.keys) != 0 || len(in.clicks) != 0 {
		t.Fatalf("keys=%v clicks=%v, want no walking and no left click", in.keys, in.clicks)
	}
}

func TestWaypointActionsFallsBackToWalkingWhenCastHoverFails(t *testing.T) {
	in := newMockInput()
	cfg := DefaultConfig()
	cfg.Click.MaxHoverAttempts = 1
	actions := NewWaypointActions(config.NewLogger("error"), in, cfg)
	caster := &fakeWaypointCaster{rangeTiles: cfg.Waypoint.MaxClickDistance + 5, sent: true}
	actions.SetCaster(caster)
	st := waypointState()
	st.At = time.Unix(100, 0)
	st.Objects[0].Position = world.Position{X: 100 + uint32(cfg.Waypoint.MaxClickDistance) + 2, Y: 100}

	_ = actions.TickTownWaypoint(context.Background(), st)
	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || caster.calls != 0 {
		t.Fatalf("failed cast tick = %+v cast_calls=%d, want pending without cast", res, caster.calls)
	}

	// Nach dem Fehlversuch läuft der Charakter zu Fuß, kein zweiter Versuch.
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.keys) != 1 || caster.calls != 0 {
		t.Fatalf("walk tick = %+v keys=%v cast_calls=%d", res, in.keys, caster.calls)
	}
}

// TestWaypointActionsDetourResolvesObstacle prüft, dass der senkrechte Detour
// den Charakter am Hindernis vorbeibringt und der Wegpunkt danach normal
// geöffnet werden kann, ohne farClick oder too_far.
func TestWaypointActionsDetourResolvesObstacle(t *testing.T) {
	in := newMockInput()
	cfg := DefaultConfig()
	cfg.Waypoint.MaxClickDistance = 15
	cfg.TownWalk.StuckTimeout = 3 * time.Second
	actions := NewWaypointActions(config.NewLogger("error"), in, cfg)
	st := waypointState()
	st.At = time.Unix(200, 0)
	// Wegpunkt 20 Kacheln entfernt (außerhalb Klick-Gate).
	st.Objects[0].Position = world.Position{X: 119, Y: 91}

	// Erster Force Move zum Wegpunkt.
	res := actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.keys) != 1 {
		t.Fatalf("approach tick = %+v keys=%v, want one force move", res, in.keys)
	}

	// Stillstand: Detour startet.
	st.At = st.At.Add(cfg.TownWalk.StuckTimeout + 100*time.Millisecond)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || !actions.detourTried || actions.farClickTried {
		t.Fatalf("detour tick = %+v detour=%v farClick=%v, want detour only", res, actions.detourTried, actions.farClickTried)
	}

	// Detour bringt Charakter näher an den Wegpunkt (Hindernis umgangen).
	st.Player.Position = world.Position{X: 112, Y: 96}
	st.At = st.At.Add(cfg.TownWalk.MoveInterval + time.Millisecond)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending {
		t.Fatalf("detour progress tick = %+v, want pending", res)
	}

	// Abwarten der Stillstand-Settling.
	st.At = st.At.Add(cfg.TownWalk.SettleTimeout + time.Millisecond)
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionPending || len(in.clicks) != 0 {
		t.Fatalf("aim tick = %+v clicks=%v, want pending hover probe", res, in.clicks)
	}

	// Hover bestätigt: Klick öffnet den Wegpunkt.
	st.Hover = world.HoverInfo{IsHovered: true, UnitType: world.HoverUnitTypeObject, UnitID: 7}
	res = actions.TickTownWaypoint(context.Background(), st)
	if res.Status != WaypointActionClicked || !res.Done {
		t.Fatalf("click tick = %+v, want clicked", res)
	}
	// Kein farClick wurde jemals ausgelöst.
	if actions.farClickTried {
		t.Fatal("farClickTried should remain false after successful detour")
	}
}
