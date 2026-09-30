package app

import (
	"context"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// activationProbeState builds a minimal in-town Rogue Encampment snapshot with the
// supplied objects so a cold-start Tick reaches InspectTownLayout without noise.
func activationProbeState(player world.Position, objects []world.Object, at time.Time) world.State {
	return world.State{
		At:      at,
		Valid:   true,
		Phase:   world.GamePhaseInGame,
		Area:    world.LookupArea(world.RogueEncampment),
		Player:  world.Player{Position: player},
		Objects: objects,
	}
}

func TestActivationProbeTargetsMarchTowardStash(t *testing.T) {
	player := world.Position{X: 100, Y: 100}
	// The Stash sits straight "up" (smaller Y), so every target must stay on that
	// vertical ray and move progressively closer to the Stash.
	stash := world.Position{X: 100, Y: 40}
	targets := activationProbeTargets(player, stash, 10, 6)
	if len(targets) == 0 {
		t.Fatal("expected a march toward the stash")
	}
	prevY := player.Y
	for _, target := range targets {
		if target.X != player.X {
			t.Fatalf("target off the player-to-stash ray: %+v", target)
		}
		if target.Y >= prevY {
			t.Fatalf("targets must march toward the stash (decreasing Y): %+v after Y=%d", target, prevY)
		}
		prevY = target.Y
	}
	// The march stops at the Stash instead of overshooting past the anchor.
	if last := targets[len(targets)-1]; last.Y != stash.Y {
		t.Fatalf("march must stop exactly at the stash: last=%+v stash=%+v", last, stash)
	}
	// maxProbes clamps the step count and non-positive inputs yield nothing.
	if got := activationProbeTargets(player, stash, 10, 2); len(got) > 2 || len(got) == 0 {
		t.Fatalf("maxProbes clamp failed: %d", len(got))
	}
	if activationProbeTargets(player, stash, 0, 6) != nil {
		t.Fatal("non-positive step must yield no targets")
	}
	if activationProbeTargets(player, stash, 10, 0) != nil {
		t.Fatal("non-positive maxProbes must yield no targets")
	}
	// A player already standing at the Stash has nothing to march toward.
	if activationProbeTargets(stash, stash, 10, 6) != nil {
		t.Fatal("no march when already at the stash")
	}
}

func TestTownPreparationColdStartRunsActivationProbe(t *testing.T) {
	in := &preparationInputMock{}
	adapter := &townPreparationAdapter{
		log: config.NewLogger("error"), driver: in, controller: in,
		pathCfg: pathing.DefaultConfig(), layoutPin: &townLayoutPin{},
	}
	at := time.Now()
	// Stash visible but no Waypoint: the exact deadlock condition.
	objects := []world.Object{{UnitID: 1, Kind: world.ObjectKindPersonalStash, Position: world.Position{X: 100, Y: 100}}}
	state := activationProbeState(world.Position{X: 120, Y: 120}, objects, at)

	// The first tick only arms the probe walker; TownWalker consumes its start
	// point (== the player position) before it projects and force-moves, so drive
	// a bounded few ticks the way the live game loop would.
	var result tasks.TownPreparationResult
	for step := 0; step < 4 && in.moves == 0; step++ {
		result = adapter.Tick(context.Background(), state)
		if result.Done || result.Status != "pending" {
			t.Fatalf("cold-start tick %d = %+v, want pending", step, result)
		}
		state.At = at.Add(time.Duration(step) * 100 * time.Millisecond)
	}
	if result.Done || result.Status != "pending" {
		t.Fatalf("cold-start result = %+v, want pending", result)
	}
	if in.moves == 0 || in.keys == 0 {
		t.Fatalf("activation probe must force-move: moves=%d keys=%d", in.moves, in.keys)
	}
	if in.clicks != 0 || in.modified != 0 {
		t.Fatalf("activation probe must never click or interact: clicks=%d modified=%d", in.clicks, in.modified)
	}
	if adapter.started {
		t.Fatal("activation probe must not start the route before the layout is verified")
	}
	if adapter.probeWalker == nil {
		t.Fatal("activation probe walker expected to be active")
	}

	// Beyond the bounded activation grace the preparation still fails closed.
	state.At = at.Add(townActivateGrace + time.Second)
	result = adapter.Tick(context.Background(), state)
	if !result.Done || result.Status != "failed" || result.Reason != string(town.ReasonTownLayoutUnavailable) {
		t.Fatalf("expected fail-closed after activation grace, got %+v", result)
	}
}

// TestResolveLiveStartAnchorAfterActivationProbe locks the detour fix: once the
// cold-start activation nudge marched the character toward the Stash, the landing
// Town Portal must no longer win the origin race, otherwise the run replays the far
// portal-to-waypoint edge and visibly walks backwards before reaching the Waypoint.
func TestResolveLiveStartAnchorAfterActivationProbe(t *testing.T) {
	adapter := &townPreparationAdapter{log: config.NewLogger("error"), pathCfg: pathing.DefaultConfig()}
	at := time.Now()
	// Portal, Stash and Waypoint all within their interaction distance of the player.
	objects := []world.Object{
		{UnitID: 1, Kind: world.ObjectKindTownPortal, Position: world.Position{X: 120, Y: 120}},
		{UnitID: 2, Kind: world.ObjectKindPersonalStash, Position: world.Position{X: 122, Y: 122}},
		{UnitID: 3, Kind: world.ObjectKindWaypoint, Position: world.Position{X: 124, Y: 124}},
	}
	state := activationProbeState(world.Position{X: 120, Y: 120}, objects, at)

	// Without the nudge the portal stays the authoritative landing origin.
	if got := adapter.resolveLiveStartAnchor(state); got != town.AnchorPortalArrival {
		t.Fatalf("default origin = %q, want %q", got, town.AnchorPortalArrival)
	}
	// After the nudge engaged the portal branch is skipped and the character resolves
	// from the anchor it actually stands at now.
	adapter.probeEngaged = true
	if got := adapter.resolveLiveStartAnchor(state); got == town.AnchorPortalArrival || got == "" {
		t.Fatalf("post-probe origin = %q, must not fall back to the landing portal", got)
	}
}

// TestTownPreparationStraightWaypointEgressAfterActivation locks the second half of
// the detour fix. Even with the landing-portal branch skipped, the candidate test
// forces a portal origin and the character can still stand just outside the Waypoint
// click radius after the nudge. The preparation must then march straight to the live
// Waypoint (pending, egress walker active) rather than replay the far recorded
// portal-to-waypoint edge, and complete as soon as it is within click range.
func TestTownPreparationStraightWaypointEgressAfterActivation(t *testing.T) {
	cfg := pathing.DefaultConfig()

	// Waypoint (80,70) beyond the 15-tile click radius from the player: engage the
	// straight egress instead of walking graph traversals.
	in := &preparationInputMock{}
	far := &townPreparationAdapter{
		log: config.NewLogger("error"), driver: in, controller: in, pathCfg: cfg,
		layoutPin: &townLayoutPin{}, started: true, probeEngaged: true,
	}
	res := far.Tick(context.Background(), preparationState(world.Position{X: 120, Y: 120}, time.Now(), false))
	if res.Done || res.Status != "pending" {
		t.Fatalf("far egress result = %+v, want pending march toward waypoint", res)
	}
	if far.egressWalker == nil {
		t.Fatal("far egress did not start a straight march toward the waypoint")
	}
	if far.done {
		t.Fatal("far egress completed before reaching the waypoint")
	}

	// Player now within click range of the Waypoint: the recorded traversals are
	// skipped and the handoff completes directly.
	in = &preparationInputMock{}
	near := &townPreparationAdapter{
		log: config.NewLogger("error"), driver: in, controller: in, pathCfg: cfg,
		layoutPin: &townLayoutPin{}, started: true, probeEngaged: true,
	}
	res = near.Tick(context.Background(), preparationState(world.Position{X: 88, Y: 78}, time.Now(), false))
	if !res.Done || res.Status != "complete" {
		t.Fatalf("near egress result = %+v, want complete handoff", res)
	}
}

func TestTownPreparationColdStartWithoutStashDoesNotProbe(t *testing.T) {
	in := &preparationInputMock{}
	adapter := &townPreparationAdapter{
		log: config.NewLogger("error"), driver: in, controller: in,
		pathCfg: pathing.DefaultConfig(), layoutPin: &townLayoutPin{},
	}
	at := time.Now()
	// Waypoint present but no Stash: not the activation case, so no blind walking.
	objects := []world.Object{{UnitID: 2, Kind: world.ObjectKindWaypoint, Position: world.Position{X: 100, Y: 100}}}
	state := activationProbeState(world.Position{X: 120, Y: 120}, objects, at)

	result := adapter.Tick(context.Background(), state)
	if result.Done || result.Status != "pending" {
		t.Fatalf("tick = %+v, want pending", result)
	}
	if in.moves != 0 || in.keys != 0 {
		t.Fatalf("must not probe without a visible stash: moves=%d keys=%d", in.moves, in.keys)
	}
	state.At = at.Add(townLayoutColdStartGrace + time.Second)
	if result = adapter.Tick(context.Background(), state); !result.Done || result.Status != "failed" {
		t.Fatalf("expected fail-closed after passive grace, got %+v", result)
	}
}
