package world

import (
	"time"
)

// GamePhase describes high-level client state for a tick.
// The zero value is GamePhaseUnknown.
type GamePhase int

// GamePhase values for menu, loading, and in-game states.
const (
	GamePhaseUnknown GamePhase = iota
	GamePhaseMenu
	GamePhaseLoading
	GamePhaseInGame
)

// String returns a stable label for structured logging.
func (p GamePhase) String() string {
	switch p {
	case GamePhaseMenu:
		return "menu"
	case GamePhaseLoading:
		return "loading"
	case GamePhaseInGame:
		return "in_game"
	default:
		return "unknown"
	}
}

// State is an immutable per-tick world snapshot.
// When Valid is false, Reason may be set and Area/Player are zero values that must not be read.
type State struct {
	At                    time.Time    // Snapshot timestamp.
	Generation            uint64       // Monotonic probe generation, including invalid snapshots.
	Phase                 GamePhase    // High-level client phase from memory probe.
	Valid                 bool         // False when Area/Player are zero values.
	Reason                string       // Short invalid reason when Valid is false; may be empty.
	Area                  Area         // Resolved area when Valid is true.
	Player                Player       // Main-player vitals when Valid is true.
	Mercenary             Mercenary    // Fail-closed hired-hireling state for this tick.
	Identity              GameIdentity // Confirmed active character; zero while unavailable or unstable.
	Objects               []Object
	Entrances             []Entrance
	Monsters              []Monster
	CowCorpses            []CowCorpse
	CowCorpsesComplete    bool
	PlayerCorpses         []PlayerCorpse
	PlayerCorpsesComplete bool
	MonsterCoverage       MonsterCoverage
	Items                 []Item
	ItemsTruncated        bool // True when the item walk was incomplete (container bound or skipped units); container contents may be missing.
	// UnreadableItemUnits counts item units whose field read failed. Container
	// truncation cannot hide a ground item, but a skipped unit can, so pickup
	// scans must not read an empty candidate list as proof of an empty floor.
	UnreadableItemUnits int
	Hover               HoverInfo       // Unit currently under the mouse cursor; zero value when none.
	UI                  UIState         // Read-only menu flags used for fail-closed UI actions.
	Collection          CollectionState // Current shared material storage, independent of item stacks.
}
