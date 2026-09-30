package pathing

import (
	"fmt"
	"sort"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// WaypointTargetID identifies a registered, Memory-verified waypoint destination.
// An ID alone never authorizes UI input; the waypoint executor must resolve it
// through its resolution-bound action registry before selecting a destination.
type WaypointTargetID string

const (
	// WaypointTargetStonyField selects the Act-1 Stony Field destination.
	WaypointTargetStonyField WaypointTargetID = "stony_field"
	// WaypointTargetBlackMarsh selects the Act-1 Black Marsh destination.
	WaypointTargetBlackMarsh WaypointTargetID = "black_marsh"
	// WaypointTargetDuranceOfHateLevel2 selects the Act-3 Durance Level 2 destination.
	WaypointTargetDuranceOfHateLevel2 WaypointTargetID = "durance_of_hate_level_2"
	// WaypointTargetLowerKurast selects the Act-3 Lower Kurast destination.
	WaypointTargetLowerKurast WaypointTargetID = "lower_kurast"
	// WaypointTargetArcaneSanctuary selects the Act-2 Arcane Sanctuary destination.
	WaypointTargetArcaneSanctuary WaypointTargetID = "arcane_sanctuary"
	// WaypointTargetHallsOfPain selects the Act-5 Halls of Pain destination.
	WaypointTargetHallsOfPain WaypointTargetID = "halls_of_pain"
	// WaypointTargetRogueEncampment selects the Act-1 hub destination.
	WaypointTargetRogueEncampment WaypointTargetID = "rogue_encampment"
)

// Die Wegpunkt-Geometrie (Tab-/Zeilen-Koordinaten und Client-Größe) lebt jetzt
// zentral in internal/screen (Profile720/Profile1080). Nur die Tab-Settle-Zeit
// bleibt hier, weil sie kein räumlicher Wert ist.
const waypointTabSettle = 200 * time.Millisecond

// WaypointTargetAction is one immutable, resolution-bound waypoint menu action.
// Coordinates are client-relative and never authorize input without the
// Memory-confirmed waypoint menu gate.
type WaypointTargetAction struct {
	ID             WaypointTargetID `json:"id"`
	Name           string           `json:"name"`
	Act            int              `json:"act"`
	Row            int              `json:"row"`
	TabX           int              `json:"tab_x"`
	TabY           int              `json:"tab_y"`
	RowX           int              `json:"row_x"`
	RowY           int              `json:"row_y"`
	ClientWidth    int              `json:"client_width"`
	ClientHeight   int              `json:"client_height"`
	SettleMs       int64            `json:"settle_ms"`
	ExpectedAreaID world.AreaID     `json:"expected_area_id"`
}

// ForProfile rebuilt die Aktion-Geometrie aus dem aufgelösten Auflösungsprofil.
// Act und Row bleiben semantisch erhalten; TabX/TabY/RowX/RowY und die
// Client-Größe folgen dem Profil (720p unverändert, 1080p 1,5× abgeleitet).
func (a WaypointTargetAction) ForProfile(p screen.Profile) WaypointTargetAction {
	a.TabX = p.WaypointTabX(a.Act)
	a.TabY = p.Waypoint.TabY
	a.RowX = p.Waypoint.RowX
	a.RowY = p.WaypointRowY(a.Row)
	a.ClientWidth = p.Size.X
	a.ClientHeight = p.Size.Y
	return a
}

// WaypointTargetRegistry stores validated waypoint actions by stable target ID.
type WaypointTargetRegistry struct {
	actions map[WaypointTargetID]WaypointTargetAction
	ids     []WaypointTargetID
}

// NewWaypointTargetRegistry validates actions and rejects duplicate IDs.
func NewWaypointTargetRegistry(actions ...WaypointTargetAction) (*WaypointTargetRegistry, error) {
	r := &WaypointTargetRegistry{actions: make(map[WaypointTargetID]WaypointTargetAction, len(actions))}
	for i, action := range actions {
		if action.ID == "" || action.Name == "" || action.Act < 1 || action.Act > 5 || action.ExpectedAreaID == world.None {
			return nil, fmt.Errorf("waypoint action[%d] has incomplete identity", i)
		}
		if action.ClientWidth <= 0 || action.ClientHeight <= 0 || action.TabX < 0 || action.TabY < 0 || action.RowX < 0 || action.RowY < 0 || action.SettleMs <= 0 {
			return nil, fmt.Errorf("waypoint action[%d] has invalid geometry or settle", i)
		}
		if _, exists := r.actions[action.ID]; exists {
			return nil, fmt.Errorf("waypoint action[%d] duplicates target %q", i, action.ID)
		}
		r.actions[action.ID] = action
		r.ids = append(r.ids, action.ID)
	}
	sort.Slice(r.ids, func(i, j int) bool { return r.ids[i] < r.ids[j] })
	return r, nil
}

// DefaultWaypointTargetRegistry returns the resolution-bound 1280×720 waypoint targets.
// Act-2/5 TabX remains a linear candidate from the measured Act-1→Act-3 spacing
// until live Memory confirmation. Row indices are the live Act-tab order
// (Lower Kurast Act-3 row 5, Arcane=8, Halls of Pain=6), not a `levels.txt` derivation.
func DefaultWaypointTargetRegistry() *WaypointTargetRegistry {
	registry, err := NewWaypointTargetRegistry(
		waypointTargetAction(WaypointTargetStonyField, "Stony Field", 1, 3, world.StonyField),
		waypointTargetAction(WaypointTargetBlackMarsh, "Black Marsh", 1, 5, world.BlackMarsh),
		waypointTargetAction(WaypointTargetDuranceOfHateLevel2, "Durance of Hate Level 2", 3, 9, world.DuranceOfHateLevel2),
		waypointTargetAction(WaypointTargetLowerKurast, "Lower Kurast", 3, 5, world.LowerKurast),
		waypointTargetAction(WaypointTargetArcaneSanctuary, "Arcane Sanctuary", 2, 8, world.ArcaneSanctuary),
		waypointTargetAction(WaypointTargetHallsOfPain, "Halls of Pain", 5, 6, world.HallsOfPain),
		waypointTargetAction(WaypointTargetRogueEncampment, "Rogue Encampment", 1, 1, world.RogueEncampment),
	)
	if err != nil {
		panic(fmt.Sprintf("invalid built-in waypoint registry: %v", err))
	}
	return registry
}

func waypointTargetAction(id WaypointTargetID, name string, act, row int, area world.AreaID) WaypointTargetAction {
	base := WaypointTargetAction{
		ID: id, Name: name, Act: act, Row: row,
		SettleMs: waypointTabSettle.Milliseconds(), ExpectedAreaID: area,
	}
	return base.ForProfile(screen.Profile720())
}

// Action returns a registered target action.
func (r *WaypointTargetRegistry) Action(id WaypointTargetID) (WaypointTargetAction, bool) {
	if r == nil {
		return WaypointTargetAction{}, false
	}
	action, ok := r.actions[id]
	return action, ok
}

// Actions returns all registered actions in stable ID order.
func (r *WaypointTargetRegistry) Actions() []WaypointTargetAction {
	if r == nil {
		return nil
	}
	actions := make([]WaypointTargetAction, 0, len(r.ids))
	for _, id := range r.ids {
		actions = append(actions, r.actions[id])
	}
	return actions
}
