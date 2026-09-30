package pathing

import (
	"errors"
	"testing"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

func TestMatchSystemEgressLayoutToleratesSmallAnchorDrift(t *testing.T) {
	live := LayoutFingerprint{
		Version:     1,
		AreaID:      world.LutGholein,
		AnchorCount: 1,
		Hash:        "live-hash",
		Anchors:     []string{"o:267:5121,5073"},
	}
	err := MatchSystemEgressLayout(live, 1, world.LutGholein, 1, "bound-hash", []string{"o:267:5121,5076"})
	if err != nil {
		t.Fatalf("expected stash Y±3 within tolerance: %v", err)
	}
}

func TestMatchSystemEgressLayoutRejectsLargeDriftAndIdentityChange(t *testing.T) {
	live := LayoutFingerprint{
		Version:     1,
		AreaID:      world.LutGholein,
		AnchorCount: 1,
		Hash:        "live-hash",
		Anchors:     []string{"o:267:5121,5073"},
	}
	if err := MatchSystemEgressLayout(live, 1, world.LutGholein, 1, "bound-hash", []string{"o:267:5121,5080"}); !errors.Is(err, ErrRouteLayoutMismatch) {
		t.Fatalf("large drift err = %v", err)
	}
	if err := MatchSystemEgressLayout(live, 1, world.LutGholein, 1, "bound-hash", []string{"o:156:5121,5073"}); !errors.Is(err, ErrRouteLayoutMismatch) {
		t.Fatalf("identity change err = %v", err)
	}
}

func TestMatchSystemEgressLayoutLegacyExactHash(t *testing.T) {
	live := LayoutFingerprint{Version: 1, AreaID: world.LutGholein, AnchorCount: 1, Hash: "abc", Anchors: []string{"o:267:1,1"}}
	if err := MatchSystemEgressLayout(live, 1, world.LutGholein, 1, "abc", nil); err != nil {
		t.Fatalf("exact hash should pass: %v", err)
	}
	if err := MatchSystemEgressLayout(live, 1, world.LutGholein, 1, "other", nil); !errors.Is(err, ErrRouteLayoutMismatch) {
		t.Fatalf("hash mismatch err = %v", err)
	}
}

func TestStructuralRouteAnchorsDropsVolatileMembers(t *testing.T) {
	// 119 is the Act 1 waypoint (required), 267 stash and 60 permanent portal are
	// volatile, 76/3 is an entrance (optional). Only the structural anchors survive.
	in := []string{"o:119:100,200", "o:267:150,150", "o:60:90,90", "e:76:3:120,130"}
	got := StructuralRouteAnchors(in)
	want := []string{"o:119:100,200", "e:76:3:120,130"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("StructuralRouteAnchors = %v, want %v", got, want)
	}
}

func TestMatchRouteStructuralAnchorsToleratesExtraAndMissingEntrance(t *testing.T) {
	live := []string{"o:119:100,203", "o:267:150,150"}
	expected := []string{"o:119:100,200", "e:76:3:500,500"}
	// Waypoint within tolerance, extra stash ignored, entrance not loaded this frame.
	if err := MatchRouteStructuralAnchors(live, expected, 4.0); err != nil {
		t.Fatalf("expected pass despite extra chest and unloaded entrance: %v", err)
	}
}

func TestMatchRouteStructuralAnchorsFailsClosed(t *testing.T) {
	if err := MatchRouteStructuralAnchors([]string{"o:267:150,150"}, []string{"o:119:100,200"}, 4.0); err == nil {
		t.Fatal("missing required waypoint must fail")
	}
	if err := MatchRouteStructuralAnchors([]string{"o:119:100,210"}, []string{"o:119:100,200"}, 4.0); err == nil {
		t.Fatal("waypoint drift beyond tolerance must fail")
	}
	if err := MatchRouteStructuralAnchors([]string{"e:76:3:520,500"}, []string{"e:76:3:500,500"}, 4.0); err == nil {
		t.Fatal("present entrance drifting beyond tolerance must fail")
	}
}
