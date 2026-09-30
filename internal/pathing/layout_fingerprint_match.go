package pathing

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// SystemEgressLayoutAnchorToleranceTiles absorbs small Memory coordinate jitter
// on the same stable Town object. Live Lut Gholein evidence showed Personal Stash
// Y drifting by three tiles between an accepted Egress binding and a later game.
const SystemEgressLayoutAnchorToleranceTiles = 4.0

// FieldRouteAnchorToleranceTiles absorbs the same coordinate jitter on the
// structural anchors of a field route start (the waypoint pad and nearby
// entrances). map_seed already pins the whole world layout, so this only guards
// against acting at the wrong place.
const FieldRouteAnchorToleranceTiles = 4.0

// routeAnchorClass is the field-route verification weight of a canonical anchor.
type routeAnchorClass int

const (
	// routeAnchorDrop is a volatile member (lootable chest, stash, cast portal)
	// that must never participate in the field-route layout gate because its
	// presence changes between runs in the same game.
	routeAnchorDrop routeAnchorClass = iota
	// routeAnchorRequired is the waypoint object at the teleport pad; it is
	// always enumerable when standing on the pad, so a missing one is a hard fail.
	routeAnchorRequired
	// routeAnchorOptional is an entrance that defines the route path; it may not
	// be loaded at the sampling frame, so it is verified only when present.
	routeAnchorOptional
)

// classifyRouteAnchor maps a canonical anchor string to its field-route weight.
func classifyRouteAnchor(raw string) routeAnchorClass {
	parts := strings.Split(raw, ":")
	switch {
	case len(parts) == 3 && parts[0] == "o":
		id, err := strconv.ParseUint(parts[1], 10, 32)
		if err != nil {
			return routeAnchorDrop
		}
		if world.LookupObjectKind(uint32(id)) == world.ObjectKindWaypoint {
			return routeAnchorRequired
		}
		return routeAnchorDrop
	case len(parts) == 4 && parts[0] == "e":
		return routeAnchorOptional
	default:
		return routeAnchorDrop
	}
}

// StructuralRouteAnchors filters a full fingerprint anchor list down to the
// stable structural anchors used for field-route matching: waypoint objects and
// entrances. Lootable chests, personal stashes and cast portals are dropped so
// membership changes between runs no longer break the layout gate.
func StructuralRouteAnchors(anchors []string) []string {
	filtered := make([]string, 0, len(anchors))
	for _, raw := range anchors {
		if class := classifyRouteAnchor(raw); class != routeAnchorDrop {
			filtered = append(filtered, raw)
		}
	}
	return filtered
}

// MatchRouteStructuralAnchors verifies recorded structural anchors against the
// live anchor set for a field route. Every recorded waypoint anchor must be
// present within tolerance (fail-closed); recorded entrances are verified only
// when the live snapshot loaded them, and extra live anchors are ignored. This
// tolerates the load-timing membership churn that exact whole-snapshot hashing
// could not, while still requiring the same map_seed at the call site.
func MatchRouteStructuralAnchors(live, expected []string, toleranceTiles float64) error {
	liveByKey := make(map[string]layoutAnchor, len(live))
	for _, raw := range live {
		anchor, err := parseLayoutAnchor(raw)
		if err != nil {
			return err
		}
		liveByKey[anchor.key] = anchor
	}
	for _, raw := range expected {
		class := classifyRouteAnchor(raw)
		if class == routeAnchorDrop {
			continue
		}
		want, err := parseLayoutAnchor(raw)
		if err != nil {
			return err
		}
		got, present := liveByKey[want.key]
		if class == routeAnchorOptional && !present {
			// Entrance not loaded this frame: map_seed already pins the world, so
			// tolerate the absence instead of failing on load timing.
			continue
		}
		if !present {
			return fmt.Errorf("missing required waypoint anchor %s", want.key)
		}
		distance := world.Distance(world.Position{X: got.x, Y: got.y}, world.Position{X: want.x, Y: want.y})
		if distance > toleranceTiles {
			return fmt.Errorf("anchor %s distance %.1f exceeds %.1f", want.key, distance, toleranceTiles)
		}
	}
	return nil
}

// MatchSystemEgressLayout compares a live fingerprint to a persisted system-egress binding.
// When boundAnchors is non-empty, identity and coordinate tolerance are authoritative and
// Hash is ignored. Legacy files without anchors keep exact Hash equality.
func MatchSystemEgressLayout(live LayoutFingerprint, version int, areaID world.AreaID, anchorCount int, hash string, boundAnchors []string) error {
	if live.Version != version || live.AreaID != areaID {
		return fmt.Errorf("%w: version/area live=%d/%d bound=%d/%d", ErrRouteLayoutMismatch, live.Version, live.AreaID, version, areaID)
	}
	if len(boundAnchors) > 0 {
		if live.AnchorCount != len(boundAnchors) || anchorCount != len(boundAnchors) {
			return fmt.Errorf("%w: anchor_count live=%d bound=%d anchors=%d", ErrRouteLayoutMismatch, live.AnchorCount, anchorCount, len(boundAnchors))
		}
		if err := matchLayoutAnchorsWithin(live.Anchors, boundAnchors, SystemEgressLayoutAnchorToleranceTiles); err != nil {
			return fmt.Errorf("%w: %v", ErrRouteLayoutMismatch, err)
		}
		return nil
	}
	if live.AnchorCount != anchorCount || live.Hash != hash {
		return fmt.Errorf("%w: active=%s route=%s", ErrRouteLayoutMismatch, live.Hash, hash)
	}
	return nil
}

type layoutAnchor struct {
	key string
	x   uint32
	y   uint32
}

func matchLayoutAnchorsWithin(live, expected []string, maxTileDelta float64) error {
	if len(live) != len(expected) {
		return fmt.Errorf("anchor count live=%d expected=%d", len(live), len(expected))
	}
	liveByKey := make(map[string]layoutAnchor, len(live))
	for _, raw := range live {
		anchor, err := parseLayoutAnchor(raw)
		if err != nil {
			return err
		}
		if _, exists := liveByKey[anchor.key]; exists {
			return fmt.Errorf("duplicate live anchor %s", anchor.key)
		}
		liveByKey[anchor.key] = anchor
	}
	for _, raw := range expected {
		want, err := parseLayoutAnchor(raw)
		if err != nil {
			return err
		}
		got, ok := liveByKey[want.key]
		if !ok {
			return fmt.Errorf("missing live anchor %s", want.key)
		}
		distance := world.Distance(world.Position{X: got.x, Y: got.y}, world.Position{X: want.x, Y: want.y})
		if distance > maxTileDelta {
			return fmt.Errorf("anchor %s distance %.1f exceeds %.1f", want.key, distance, maxTileDelta)
		}
	}
	return nil
}

func parseLayoutAnchor(raw string) (layoutAnchor, error) {
	parts := strings.Split(raw, ":")
	switch {
	case len(parts) == 3 && parts[0] == "o":
		x, y, err := parseAnchorXY(parts[2])
		if err != nil {
			return layoutAnchor{}, fmt.Errorf("object anchor %q: %w", raw, err)
		}
		return layoutAnchor{key: "o:" + parts[1], x: x, y: y}, nil
	case len(parts) == 4 && parts[0] == "e":
		x, y, err := parseAnchorXY(parts[3])
		if err != nil {
			return layoutAnchor{}, fmt.Errorf("entrance anchor %q: %w", raw, err)
		}
		return layoutAnchor{key: "e:" + parts[1] + ":" + parts[2], x: x, y: y}, nil
	default:
		return layoutAnchor{}, fmt.Errorf("unsupported layout anchor %q", raw)
	}
}

func parseAnchorXY(value string) (uint32, uint32, error) {
	coords := strings.Split(value, ",")
	if len(coords) != 2 {
		return 0, 0, fmt.Errorf("expected x,y got %q", value)
	}
	x, err := strconv.ParseUint(coords[0], 10, 32)
	if err != nil {
		return 0, 0, err
	}
	y, err := strconv.ParseUint(coords[1], 10, 32)
	if err != nil {
		return 0, 0, err
	}
	return uint32(x), uint32(y), nil
}
