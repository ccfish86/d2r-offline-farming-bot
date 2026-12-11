package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/process"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

type recordingChatSender struct {
	command string
	err     error
}

func (s *recordingChatSender) SendChatCommand(command string) error {
	s.command = command
	return s.err
}

func TestEffectivePlayersDefaultsMissingToOne(t *testing.T) {
	if got := EffectivePlayers(0); got != 1 {
		t.Fatalf("missing = %d", got)
	}
	if got := EffectivePlayers(8); got != 8 {
		t.Fatalf("explicit = %d", got)
	}
	if got := LoadoutPlayers(nil); got != 1 {
		t.Fatalf("nil loadout = %d", got)
	}
	if got := LoadoutPlayers(&CharacterLoadoutSnapshot{Players: 5}); got != 5 {
		t.Fatalf("frozen = %d", got)
	}
	if LoadoutAdjustPlayers(nil) || LoadoutAdjustPlayers(&CharacterLoadoutSnapshot{Players: 5}) {
		t.Fatal("missing opt-in must default to no players adjustment")
	}
	if !LoadoutAdjustPlayers(&CharacterLoadoutSnapshot{AdjustPlayers: true}) {
		t.Fatal("frozen opt-in lost")
	}
}

func TestApplyOfflinePlayersCommandSendsAfterCertifiedGame(t *testing.T) {
	sender := &recordingChatSender{}
	state := world.State{Valid: true, Phase: world.GamePhaseInGame}
	if err := applyOfflinePlayersCommand(state, sender, 8); err != nil {
		t.Fatal(err)
	}
	if sender.command != "/players 8" {
		t.Fatalf("command = %q", sender.command)
	}
}

func TestApplyOfflinePlayersCommandSendsDefaultOne(t *testing.T) {
	sender := &recordingChatSender{}
	state := world.State{Valid: true, Phase: world.GamePhaseInGame}
	if err := applyOfflinePlayersCommand(state, sender, 0); err != nil {
		t.Fatal(err)
	}
	if sender.command != "/players 1" {
		t.Fatalf("command = %q", sender.command)
	}
}

func TestApplyOfflinePlayersCommandRejectsUncertifiedOrBlockedGame(t *testing.T) {
	sender := &recordingChatSender{}
	if err := applyOfflinePlayersCommand(world.State{Phase: world.GamePhaseLoading}, sender, 3); err == nil {
		t.Fatal("expected loading rejection")
	}
	if sender.command != "" {
		t.Fatalf("sent %q during loading", sender.command)
	}
	blocked := world.State{Valid: true, Phase: world.GamePhaseInGame, UI: world.UIState{StashOpen: true}}
	if err := applyOfflinePlayersCommand(blocked, sender, 3); err == nil || !strings.Contains(err.Error(), "open UI") {
		t.Fatalf("stash error = %v", err)
	}
	if sender.command != "" {
		t.Fatalf("sent %q with stash open", sender.command)
	}
}

func TestApplyOfflinePlayersCommandPropagatesSendFailure(t *testing.T) {
	sender := &recordingChatSender{err: errors.New("focus lost")}
	state := world.State{Valid: true, Phase: world.GamePhaseInGame}
	if err := applyOfflinePlayersCommand(state, sender, 2); err == nil || !strings.Contains(err.Error(), "focus lost") {
		t.Fatalf("error = %v", err)
	}
}

func TestValidateOfflinePlayersRange(t *testing.T) {
	if err := validateOfflinePlayers(1); err != nil {
		t.Fatal(err)
	}
	if err := validateOfflinePlayers(9); err == nil {
		t.Fatal("expected 9 to fail")
	}
	if _, err := offlinePlayersCommand(0); err == nil {
		t.Fatal("expected raw 0 command to fail")
	}
}

func TestOfflinePlayersFadeDelayWaitsAfterNewGameOnly(t *testing.T) {
	if got := offlinePlayersFadeDelay(false); got != 3*time.Second {
		t.Fatalf("new game delay = %s", got)
	}
	if got := offlinePlayersFadeDelay(true); got != 0 {
		t.Fatalf("adopted game delay = %s", got)
	}
}

func TestApplyOfflinePlayersCommandSendsOncePerProcess(t *testing.T) {
	proc := &mockProcess{status: process.Status{State: process.StateAttached, PID: 42}}
	in := &mockInput{}
	rt := testRuntimeWithInput(proc, &mockProbe{}, in, Options{Loadout: &CharacterLoadoutSnapshot{Players: 5, AdjustPlayers: true}})
	rt.World.Update(validSnapshot(100))
	if err := rt.applyOfflinePlayersCommand(); err != nil {
		t.Fatal(err)
	}
	if in.chatCalls != 1 {
		t.Fatalf("chat calls = %d, want the first game to send /players", in.chatCalls)
	}
	// D2R carries the value into every later game of the same process.
	if err := rt.applyOfflinePlayersCommand(); err != nil {
		t.Fatal(err)
	}
	if in.chatCalls != 1 {
		t.Fatalf("chat calls = %d, want the second game to inherit /players", in.chatCalls)
	}
	// A changed loadout value must be reapplied.
	rt.Options.Loadout = &CharacterLoadoutSnapshot{Players: 3, AdjustPlayers: true}
	if err := rt.applyOfflinePlayersCommand(); err != nil {
		t.Fatal(err)
	}
	if in.chatCalls != 2 {
		t.Fatalf("chat calls = %d, want a resend after the value changed", in.chatCalls)
	}
	// A restarted client process starts without the setting again.
	rt.Options.Loadout = &CharacterLoadoutSnapshot{Players: 3, AdjustPlayers: true}
	proc.status = process.Status{State: process.StateAttached, PID: 43}
	if err := rt.applyOfflinePlayersCommand(); err != nil {
		t.Fatal(err)
	}
	if in.chatCalls != 3 {
		t.Fatalf("chat calls = %d, want a resend after the process restarted", in.chatCalls)
	}
}

func TestFinishVerifiedQueueGameCancelsDuringFadeWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	time.AfterFunc(10*time.Millisecond, cancel)
	proc := &mockProcess{status: process.Status{State: process.StateAttached, PID: 42}}
	in := &mockInput{}
	rt := testRuntimeWithInput(proc, &mockProbe{}, in, Options{Loadout: &CharacterLoadoutSnapshot{Players: 5, AdjustPlayers: true}})
	unit := &runtimeQueueUnit{runtime: rt}
	started := time.Now()
	err := unit.finishVerifiedQueueGame(ctx, false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("finishVerifiedQueueGame() error = %v, want context canceled", err)
	}
	if elapsed := time.Since(started); elapsed >= time.Second {
		t.Fatalf("canceled fade wait took %s", elapsed)
	}
}

func TestFinishVerifiedQueueGameSkipsFadeWaitWithoutAdjustOptIn(t *testing.T) {
	proc := &mockProcess{status: process.Status{State: process.StateAttached, PID: 42}}
	in := &mockInput{}
	rt := testRuntimeWithInput(proc, &mockProbe{}, in, Options{Loadout: &CharacterLoadoutSnapshot{Players: 5}})
	unit := &runtimeQueueUnit{runtime: rt}
	started := time.Now()
	if err := unit.finishVerifiedQueueGame(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed >= time.Second {
		t.Fatalf("disabled adjustment still waited %s for the fade", elapsed)
	}
	if in.chatCalls != 0 {
		t.Fatalf("chat calls = %d, want no /players without the opt-in", in.chatCalls)
	}
}
