package app

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

func safeOfflineExitState() world.State {
	return world.State{
		Valid:    true,
		Phase:    world.GamePhaseInGame,
		Area:     world.LookupArea(world.RogueEncampment),
		Identity: world.GameIdentity{Valid: true, CharacterName: "MrBones", Class: world.CharacterClassNecromancer},
	}
}

func TestOfflineExitMachineRequiresVerifiedSequence(t *testing.T) {
	machine := &offlineExitMachine{}
	now := time.Unix(100, 0)
	state := safeOfflineExitState()

	for i := 0; i < offlineExitStableTicks; i++ {
		action, done, err := machine.tick(now.Add(time.Duration(i)*time.Millisecond), state)
		if err != nil || done || action != offlineExitNoAction {
			t.Fatalf("safe tick %d = action %d done %v err %v", i, action, done, err)
		}
	}
	// Die Eingabe beruhigt sich erst nach der Portalblende.
	action, done, err := machine.tick(now.Add(offlineExitTownSettle), state)
	if err != nil || done || action != offlineExitPressEscape {
		t.Fatalf("escape tick = action %d done %v err %v", action, done, err)
	}

	state.UI.QuitMenuOpen = true
	for i := 0; i < offlineExitStableTicks-1; i++ {
		action, done, err = machine.tick(now.Add(offlineExitTownSettle+time.Duration(i+1)*time.Millisecond), state)
		if err != nil || done || action != offlineExitNoAction {
			t.Fatalf("quit tick %d = action %d done %v err %v", i, action, done, err)
		}
	}
	action, done, err = machine.tick(now.Add(offlineExitTownSettle+3*time.Millisecond), state)
	if err != nil || done || action != offlineExitClickSave {
		t.Fatalf("save tick = action %d done %v err %v", action, done, err)
	}

	menu := world.State{Phase: world.GamePhaseMenu, Valid: false}
	for i := 0; i < offlineExitStableTicks-1; i++ {
		action, done, err = machine.tick(now.Add(offlineExitTownSettle+time.Duration(4+i)*time.Millisecond), menu)
		if err != nil || done || action != offlineExitNoAction {
			t.Fatalf("menu tick %d = action %d done %v err %v", i, action, done, err)
		}
	}
	action, done, err = machine.tick(now.Add(offlineExitTownSettle+6*time.Millisecond), menu)
	if err != nil || !done || action != offlineExitNoAction {
		t.Fatalf("completion tick = action %d done %v err %v", action, done, err)
	}
}

func TestOfflineExitMachineRejectsUnsafeInitialStates(t *testing.T) {
	tests := []struct {
		name  string
		state world.State
		want  string
	}{
		{name: "wrong area", state: func() world.State { s := safeOfflineExitState(); s.Area = world.LookupArea(world.BlackMarsh); return s }(), want: "Rogue Encampment"},
		{name: "menu", state: world.State{Phase: world.GamePhaseMenu}, want: "requires in_game"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			machine := &offlineExitMachine{}
			_, _, err := machine.tick(time.Unix(100, 0), tc.state)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	t.Run("quit already open advances without settle", func(t *testing.T) {
		machine := &offlineExitMachine{}
		state := safeOfflineExitState()
		state.UI.QuitMenuOpen = true
		action, done, err := machine.tick(time.Unix(100, 0), state)
		if err != nil || done || action != offlineExitNoAction || machine.stage != offlineExitAwaitQuitMenu {
			t.Fatalf("action=%d done=%v stage=%s err=%v", action, done, machine.stage, err)
		}
	})
}

func TestOfflineExitMachineDirectModeAcceptsStableFieldAndForeignTown(t *testing.T) {
	for _, areaID := range []world.AreaID{world.BlackMarsh, world.KurastDocks} {
		t.Run(world.LookupArea(areaID).Name, func(t *testing.T) {
			machine := &offlineExitMachine{mode: offlineExitCurrentArea}
			base := time.Unix(100, 0)
			state := safeOfflineExitState()
			state.Area = world.LookupArea(areaID)
			state.Identity.MapSeed = 42
			for tick := 0; tick < offlineExitStableTicks; tick++ {
				state.At = base.Add(time.Duration(tick) * time.Millisecond)
				action, done, err := machine.tick(state.At, state)
				if err != nil || done || action != offlineExitNoAction {
					t.Fatalf("tick %d action=%d done=%v err=%v", tick, action, done, err)
				}
			}
			// Die Eingabe beruhigt sich erst nach der Portalblende; der Escape
			// geht deshalb nicht im letzten Stabilisierungstick raus.
			state.At = base.Add(time.Duration(offlineExitStableTicks) * time.Millisecond)
			action, done, err := machine.tick(state.At, state)
			if err != nil || done || action != offlineExitNoAction {
				t.Fatalf("settle tick action=%d done=%v err=%v", action, done, err)
			}
			state.At = base.Add(time.Duration(offlineExitStableTicks)*time.Millisecond + offlineExitTownSettle)
			action, done, err = machine.tick(state.At, state)
			if err != nil || done || action != offlineExitPressEscape {
				t.Fatalf("escape tick action=%d done=%v err=%v", action, done, err)
			}
		})
	}
}

// TestOfflineExitMachineFallsBackToCurrentAreaInField deckt den Endzustand ab,
// der bisher als `game_exit_failed` die Sitzung stoppte: Der Lauf endet im Feld,
// die Freigabe ist aber streng. Mit belegtem Areal, Identität und Seed gilt der
// Handoff am Ort.
func TestOfflineExitMachineFallsBackToCurrentAreaInField(t *testing.T) {
	machine := &offlineExitMachine{}
	base := time.Unix(100, 0)
	state := safeOfflineExitState()
	state.Area = world.LookupArea(world.BlackMarsh)
	state.Identity.MapSeed = 42
	for tick := 0; tick < offlineExitStableTicks; tick++ {
		state.At = base.Add(time.Duration(tick) * time.Millisecond)
		action, done, err := machine.tick(state.At, state)
		if err != nil || done || action != offlineExitNoAction || machine.mode != offlineExitCurrentArea {
			t.Fatalf("tick %d action=%d done=%v mode=%s err=%v", tick, action, done, machine.mode, err)
		}
	}
	state.At = base.Add(time.Duration(offlineExitStableTicks)*time.Millisecond + offlineExitTownSettle)
	if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitPressEscape {
		t.Fatalf("escape action=%d err=%v", action, err)
	}
}

// TestOfflineExitMachineRetreatsBeforeSaveExit deckt den Ausweichsprung ab:
// Solange ein Gegner im Kreis steht, geht kein Escape raus, sondern erst ein
// begrenzter Sprung weg vom Gegner.
func TestOfflineExitMachineRetreatsBeforeSaveExit(t *testing.T) {
	fieldState := func() world.State {
		state := safeOfflineExitState()
		state.Area = world.LookupArea(world.BlackMarsh)
		state.Identity.MapSeed = 42
		state.Player.Position = world.Position{X: 100, Y: 100}
		return state
	}

	t.Run("threat cleared after retreat", func(t *testing.T) {
		machine := &offlineExitMachine{mode: offlineExitCurrentArea, canEvade: true}
		base := time.Unix(100, 0)
		state := fieldState()
		state.Monsters = []world.Monster{{UnitID: 7, Position: world.Position{X: 104, Y: 100}}}
		for tick := 0; tick < offlineExitStableTicks-1; tick++ {
			state.At = base.Add(time.Duration(tick) * time.Millisecond)
			if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitNoAction {
				t.Fatalf("stable tick %d action=%d err=%v", tick, action, err)
			}
		}
		state.At = base.Add(time.Duration(offlineExitStableTicks-1) * time.Millisecond)
		action, done, err := machine.tick(state.At, state)
		if err != nil || done || action != offlineExitTeleportAway || machine.safeSpotAttempts != 1 {
			t.Fatalf("retreat action=%d attempts=%d done=%v err=%v", action, machine.safeSpotAttempts, done, err)
		}
		// Ohne neue Gegnerlage bleibt der nächste Tick ruhig.
		state.At = base.Add(time.Duration(offlineExitStableTicks)*time.Millisecond + offlineExitSafeSpotRetry/2)
		if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitNoAction {
			t.Fatalf("pending retreat action=%d err=%v", action, err)
		}
		state.Monsters = nil
		state.At = base.Add(time.Duration(offlineExitStableTicks)*time.Millisecond + offlineExitSafeSpotRetry)
		if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitNoAction {
			t.Fatalf("settle action=%d err=%v", action, err)
		}
		state.At = state.At.Add(offlineExitTownSettle)
		if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitPressEscape {
			t.Fatalf("escape action=%d err=%v", action, err)
		}
	})

	t.Run("retreat budget is bounded", func(t *testing.T) {
		machine := &offlineExitMachine{mode: offlineExitCurrentArea, canEvade: true}
		base := time.Unix(100, 0)
		state := fieldState()
		state.Monsters = []world.Monster{{UnitID: 7, Position: world.Position{X: 104, Y: 100}}}
		for tick := 0; tick < offlineExitStableTicks-1; tick++ {
			state.At = base.Add(time.Duration(tick) * time.Millisecond)
			_, _, _ = machine.tick(state.At, state)
		}
		for attempt := 1; attempt <= offlineExitSafeSpotAttempts; attempt++ {
			state.At = base.Add(time.Duration(offlineExitStableTicks-1)*time.Millisecond + time.Duration(attempt-1)*offlineExitSafeSpotRetry)
			action, _, err := machine.tick(state.At, state)
			if err != nil || action != offlineExitTeleportAway || machine.safeSpotAttempts != attempt {
				t.Fatalf("attempt %d action=%d attempts=%d err=%v", attempt, action, machine.safeSpotAttempts, err)
			}
		}
		state.At = state.At.Add(offlineExitSafeSpotRetry)
		if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitNoAction {
			t.Fatalf("settle after budget action=%d err=%v", action, err)
		}
		state.At = state.At.Add(offlineExitTownSettle)
		if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitPressEscape {
			t.Fatalf("escape after budget action=%d err=%v", action, err)
		}
	})

	t.Run("no combat adapter keeps the old flow", func(t *testing.T) {
		machine := &offlineExitMachine{mode: offlineExitCurrentArea}
		base := time.Unix(100, 0)
		state := fieldState()
		state.Monsters = []world.Monster{{UnitID: 7, Position: world.Position{X: 104, Y: 100}}}
		for tick := 0; tick < offlineExitStableTicks; tick++ {
			state.At = base.Add(time.Duration(tick) * time.Millisecond)
			_, _, _ = machine.tick(state.At, state)
		}
		state.At = state.At.Add(offlineExitTownSettle)
		if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitPressEscape {
			t.Fatalf("escape action=%d err=%v", action, err)
		}
	})
}

func TestOfflineExitRetreatPositionAwayFromThreat(t *testing.T) {
	target := offlineExitRetreatPosition(world.Position{X: 100, Y: 100}, world.Position{X: 104, Y: 100})
	if target.X != 88 || target.Y != 100 {
		t.Fatalf("target = %+v", target)
	}
	same := offlineExitRetreatPosition(world.Position{X: 10, Y: 10}, world.Position{X: 10, Y: 10})
	if same.X != 22 || same.Y != 10 {
		t.Fatalf("same-position target = %+v", same)
	}
}

func TestOfflineExitMachineDirectModeRequiresFreshStableGameContext(t *testing.T) {
	base := time.Unix(100, 0)
	valid := safeOfflineExitState()
	valid.Area = world.LookupArea(world.BlackMarsh)
	valid.Identity.MapSeed = 42
	valid.At = base

	t.Run("stale snapshot", func(t *testing.T) {
		machine := &offlineExitMachine{mode: offlineExitCurrentArea}
		_, _, _ = machine.tick(base, valid)
		_, _, err := machine.tick(base.Add(time.Millisecond), valid)
		if err == nil || !strings.Contains(err.Error(), "fresh snapshots") {
			t.Fatalf("err = %v", err)
		}
	})

	for _, tc := range []struct {
		name   string
		mutate func(*world.State)
	}{
		{name: "identity changed", mutate: func(state *world.State) { state.Identity.CharacterName = "Other" }},
		{name: "map seed changed", mutate: func(state *world.State) { state.Identity.MapSeed++ }},
		{name: "area changed", mutate: func(state *world.State) { state.Area = world.LookupArea(world.StonyField) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			machine := &offlineExitMachine{mode: offlineExitCurrentArea}
			_, _, _ = machine.tick(base, valid)
			changed := valid
			changed.At = base.Add(time.Millisecond)
			tc.mutate(&changed)
			_, _, err := machine.tick(changed.At, changed)
			if err == nil || !strings.Contains(err.Error(), "context changed") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// TestOfflineExitMachineGracesIncompleteContext deckt die begrenzte Kulanz ab:
// Ein kurz unvollständiger Kontext (z. B. MapSeed==0 direkt nach einem
// Übergang) darf den Handoff nicht sofort abbrechen, aber auch keine Eingabe
// senden. Nach der Kulanz bleibt er unverändert fail-closed.
func TestOfflineExitMachineGracesIncompleteContext(t *testing.T) {
	base := time.Unix(100, 0)
	incomplete := func() world.State {
		state := safeOfflineExitState()
		state.Area = world.LookupArea(world.BlackMarsh)
		state.Identity.MapSeed = 0
		return state
	}

	t.Run("recovers inside the grace window", func(t *testing.T) {
		machine := &offlineExitMachine{mode: offlineExitCurrentArea}
		state := incomplete()
		for tick := 0; tick < 3; tick++ {
			state.At = base.Add(time.Duration(tick) * time.Millisecond)
			action, done, err := machine.tick(state.At, state)
			if err != nil || done || action != offlineExitNoAction {
				t.Fatalf("grace tick %d action=%d done=%v err=%v", tick, action, done, err)
			}
		}
		recovered := state
		recovered.Identity.MapSeed = 42
		for tick := 0; tick < offlineExitStableTicks; tick++ {
			recovered.At = base.Add(time.Duration(10+tick) * time.Millisecond)
			action, done, err := machine.tick(recovered.At, recovered)
			if err != nil || done || action != offlineExitNoAction {
				t.Fatalf("recovered tick %d action=%d done=%v err=%v", tick, action, done, err)
			}
		}
		recovered.At = base.Add(time.Duration(10+offlineExitStableTicks)*time.Millisecond + offlineExitTownSettle)
		action, _, err := machine.tick(recovered.At, recovered)
		if err != nil || action != offlineExitPressEscape {
			t.Fatalf("escape action=%d err=%v", action, err)
		}
	})

	t.Run("pinned context survives a single seed read failure", func(t *testing.T) {
		// Ein einzelner MapSeed==0-Snapshot nach dem Pinning ist ein Read-Aussetzer
		// und kein Kontextwechsel. Er darf die Sitzung nicht beenden.
		machine := &offlineExitMachine{mode: offlineExitCurrentArea}
		pinned := safeOfflineExitState()
		pinned.Area = world.LookupArea(world.BlackMarsh)
		pinned.Identity.MapSeed = 42
		pinned.At = base
		if _, _, err := machine.tick(base, pinned); err != nil {
			t.Fatalf("pin tick err=%v", err)
		}
		glitched := pinned
		glitched.Identity.MapSeed = 0
		glitched.At = base.Add(200 * time.Millisecond)
		if _, _, err := machine.tick(glitched.At, glitched); err != nil {
			t.Fatalf("pinned grace tick err=%v", err)
		}
		recovered := pinned
		recovered.At = base.Add(400 * time.Millisecond)
		if _, _, err := machine.tick(recovered.At, recovered); err != nil {
			t.Fatalf("recovered tick err=%v", err)
		}
	})

	t.Run("pinned context still fails closed on a readable foreign area", func(t *testing.T) {
		machine := &offlineExitMachine{mode: offlineExitCurrentArea}
		pinned := safeOfflineExitState()
		pinned.Area = world.LookupArea(world.BlackMarsh)
		pinned.Identity.MapSeed = 42
		pinned.At = base
		if _, _, err := machine.tick(base, pinned); err != nil {
			t.Fatalf("pin tick err=%v", err)
		}
		moved := pinned
		moved.Area = world.LookupArea(world.StonyField)
		moved.Identity.MapSeed = 0
		moved.At = base.Add(200 * time.Millisecond)
		_, _, err := machine.tick(moved.At, moved)
		if err == nil || !strings.Contains(err.Error(), "context changed") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("fails closed after the grace window", func(t *testing.T) {
		machine := &offlineExitMachine{mode: offlineExitCurrentArea}
		state := incomplete()
		state.At = base
		if _, _, err := machine.tick(base, state); err != nil {
			t.Fatalf("first grace tick err=%v", err)
		}
		_, _, err := machine.tick(base.Add(offlineExitContextGrace), state)
		if err == nil || !strings.Contains(err.Error(), "context is incomplete") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("sends no input during the grace window", func(t *testing.T) {
		machine := &offlineExitMachine{
			mode: offlineExitCurrentArea,
			log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		state := incomplete()
		for tick := 0; tick < 8; tick++ {
			state.At = base.Add(time.Duration(tick) * 100 * time.Millisecond)
			action, done, err := machine.tick(state.At, state)
			if err != nil || done || action != offlineExitNoAction {
				t.Fatalf("tick %d action=%d done=%v err=%v", tick, action, done, err)
			}
		}
		if machine.contextArea != world.None || machine.quitMenuRequests != 0 || machine.stage != offlineExitAwaitSafeTown {
			t.Fatalf("context=%d requests=%d stage=%s", machine.contextArea, machine.quitMenuRequests, machine.stage)
		}
	})
}

func TestOfflineExitMachineStopsEscapeRetriesAtBudget(t *testing.T) {
	// Die Portalblende kann mehrere Tastendrücke schlucken. Der Escape wird
	// deshalb wiederholt, aber nie über das Budget hinaus: der Aufrufer wertet
	// eine weitere Anforderung als Invariantenbruch.
	machine := &offlineExitMachine{mode: offlineExitCurrentArea}
	base := time.Unix(100, 0)
	state := safeOfflineExitState()
	state.Area = world.LookupArea(world.BlackMarsh)
	state.Identity.MapSeed = 42
	for tick := 0; tick < offlineExitStableTicks; tick++ {
		state.At = base.Add(time.Duration(tick) * time.Millisecond)
		if _, _, err := machine.tick(state.At, state); err != nil {
			t.Fatalf("stable tick %d err=%v", tick, err)
		}
	}
	state.At = base.Add(time.Duration(offlineExitStableTicks) * time.Millisecond)
	if _, _, err := machine.tick(state.At, state); err != nil {
		t.Fatalf("settle start err=%v", err)
	}
	state.At = state.At.Add(offlineExitTownSettle)
	action, _, err := machine.tick(state.At, state)
	if err != nil || action != offlineExitPressEscape {
		t.Fatalf("first escape action=%d err=%v", action, err)
	}
	for requests := 2; requests <= offlineExitQuitMenuAttempts; requests++ {
		state.At = state.At.Add(offlineExitQuitMenuRetry + time.Millisecond)
		action, _, err = machine.tick(state.At, state)
		if err != nil || action != offlineExitPressEscape || machine.quitMenuRequests != requests {
			t.Fatalf("retry %d action=%d requests=%d err=%v", requests, action, machine.quitMenuRequests, err)
		}
	}
	state.At = state.At.Add(offlineExitQuitMenuRetry + time.Millisecond)
	action, _, err = machine.tick(state.At, state)
	if err != nil || action != offlineExitNoAction || machine.quitMenuRequests != offlineExitQuitMenuAttempts {
		t.Fatalf("budget exhausted action=%d requests=%d err=%v", action, machine.quitMenuRequests, err)
	}
}

func TestOfflineExitMachineAlreadyOpenQuitMenuNeedsNoEscape(t *testing.T) {
	machine := &offlineExitMachine{mode: offlineExitCurrentArea}
	base := time.Unix(100, 0)
	state := safeOfflineExitState()
	state.Area = world.LookupArea(world.BlackMarsh)
	state.Identity.MapSeed = 42
	state.UI.QuitMenuOpen = true
	for tick := 0; tick < offlineExitStableTicks; tick++ {
		state.At = base.Add(time.Duration(tick) * time.Millisecond)
		action, _, err := machine.tick(state.At, state)
		if err != nil || action != offlineExitNoAction {
			t.Fatalf("precondition tick %d action=%d err=%v", tick, action, err)
		}
	}
	settleAt := base.Add(time.Duration(offlineExitStableTicks) * time.Millisecond)
	state.At = settleAt
	if action, _, err := machine.tick(state.At, state); err != nil || action != offlineExitNoAction {
		t.Fatalf("settle tick action=%d err=%v", action, err)
	}
	for tick := 0; tick < offlineExitStableTicks+1; tick++ {
		state.At = settleAt.Add(offlineExitTownSettle + time.Duration(tick)*time.Millisecond)
		action, _, err := machine.tick(state.At, state)
		want := offlineExitNoAction
		if tick == offlineExitStableTicks {
			want = offlineExitClickSave
		}
		if err != nil || action != want {
			t.Fatalf("menu tick %d action=%d want=%d err=%v", tick, action, want, err)
		}
	}
	if machine.quitMenuRequests != 0 {
		t.Fatalf("Escape requests = %d", machine.quitMenuRequests)
	}
}

func TestOfflineExitMachineDoesNotExtendSettleForStaleTownUI(t *testing.T) {
	machine := &offlineExitMachine{}
	now := time.Unix(100, 0)
	state := safeOfflineExitState()
	state.UI.WaypointOpen = true
	action, done, err := machine.tick(now, state)
	if err != nil || done || action != offlineExitNoAction {
		t.Fatalf("open waypoint tick = action %d done %v err %v", action, done, err)
	}
	state.UI.WaypointOpen = false
	action, done, err = machine.tick(now.Add(offlineExitTownSettle-time.Millisecond), state)
	if err != nil || done || action != offlineExitNoAction {
		t.Fatalf("premature settle tick = action %d done %v err %v", action, done, err)
	}
	action, done, err = machine.tick(now.Add(offlineExitTownSettle), state)
	if err != nil || done || action != offlineExitPressEscape {
		t.Fatalf("closed waypoint settle = action %d done %v err %v", action, done, err)
	}
}

func TestOfflineExitMachineTimesOutWithoutQuitConfirmation(t *testing.T) {
	machine := &offlineExitMachine{}
	now := time.Unix(100, 0)
	state := safeOfflineExitState()
	for i := 0; i < offlineExitStableTicks; i++ {
		_, _, _ = machine.tick(now.Add(time.Duration(i)*time.Millisecond), state)
	}
	_, _, _ = machine.tick(now.Add(offlineExitTownSettle), state)
	_, _, err := machine.tick(now.Add(offlineExitTownSettle+offlineExitQuitMenuTimeout+time.Second), state)
	if err == nil || !strings.Contains(err.Error(), "quit menu") {
		t.Fatalf("err = %v, want quit-menu timeout", err)
	}
}

func TestOfflineExitMachineRetriesOneMemoryUnconfirmedEscape(t *testing.T) {
	machine := &offlineExitMachine{}
	now := time.Unix(100, 0)
	state := safeOfflineExitState()
	var action offlineExitAction
	for i := 0; i < offlineExitStableTicks; i++ {
		_, _, _ = machine.tick(now.Add(time.Duration(i)*time.Millisecond), state)
	}
	action, _, _ = machine.tick(now.Add(offlineExitTownSettle), state)
	if action != offlineExitPressEscape || machine.quitMenuRequests != 1 {
		t.Fatalf("first request action=%d requests=%d", action, machine.quitMenuRequests)
	}
	action, _, err := machine.tick(now.Add(offlineExitTownSettle+offlineExitQuitMenuRetry-time.Millisecond), state)
	if err != nil || action != offlineExitNoAction {
		t.Fatalf("premature retry action=%d err=%v", action, err)
	}
	action, _, err = machine.tick(now.Add(offlineExitTownSettle+offlineExitQuitMenuRetry+2*time.Millisecond), state)
	if err != nil || action != offlineExitPressEscape || machine.quitMenuRequests != 2 {
		t.Fatalf("retry action=%d requests=%d err=%v", action, machine.quitMenuRequests, err)
	}

	state.UI.QuitMenuOpen = true
	action, _, err = machine.tick(now.Add(offlineExitTownSettle+offlineExitQuitMenuRetry+3*time.Millisecond), state)
	if err != nil || action != offlineExitNoAction || machine.quitMenuRequests != 2 {
		t.Fatalf("confirmed menu action=%d requests=%d err=%v", action, machine.quitMenuRequests, err)
	}
}

func TestOfflineExitMachineRestartsSettleWhenPlayerMoves(t *testing.T) {
	machine := &offlineExitMachine{}
	now := time.Unix(100, 0)
	state := safeOfflineExitState()
	state.Player.Position = world.Position{X: 100, Y: 100}

	_, _, _ = machine.tick(now, state)
	state.Player.Position.X++
	action, done, err := machine.tick(now.Add(offlineExitTownSettle), state)
	if err != nil || done || action != offlineExitPressEscape {
		t.Fatalf("moving settle tick = action %d done %v err %v", action, done, err)
	}
}

func TestValidateOfflineExitWindow(t *testing.T) {
	valid := &offlineSelectionMock{window: input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}}
	if profile, err := validateOfflineExitWindow(valid); err != nil || profile.Size != screen.Size720 {
		t.Fatalf("720p window error = %v profile = %+v", err, profile)
	}
	valid1080 := &offlineSelectionMock{window: input.WindowInfo{ClientWidth: 1920, ClientHeight: 1080}}
	if profile, err := validateOfflineExitWindow(valid1080); err != nil || profile.Size != screen.Size1080 {
		t.Fatalf("1080p window error = %v profile = %+v", err, profile)
	}
	invalid := &offlineSelectionMock{window: input.WindowInfo{ClientWidth: 1600, ClientHeight: 900}}
	if _, err := validateOfflineExitWindow(invalid); err == nil {
		t.Fatal("expected geometry error for unsupported resolution")
	}
}

func TestOfflineExitModeForAuthorization(t *testing.T) {
	if mode, err := offlineExitModeForAuthorization(ExitAuthorizationVerifiedRogueTown); err != nil || mode != offlineExitVerifiedRogueTown {
		t.Fatalf("verified town mode=%d err=%v", mode, err)
	}
	if mode, err := offlineExitModeForAuthorization(ExitAuthorizationMemoryGatedCurrentArea); err != nil || mode != offlineExitCurrentArea {
		t.Fatalf("current area mode=%d err=%v", mode, err)
	}
	if _, err := offlineExitModeForAuthorization(ExitAuthorizationNone); err == nil {
		t.Fatal("none authorization accepted")
	}
}

func TestResolveActiveRunDisabledForOfflineExitTest(t *testing.T) {
	cfg := fullCountessConfig(t)
	cfg.Runs.Active = "countess"
	if got := resolveActiveRun(Options{OfflineExitTest: true}, cfg); got != "" {
		t.Fatalf("active run = %q, want empty", got)
	}
}
