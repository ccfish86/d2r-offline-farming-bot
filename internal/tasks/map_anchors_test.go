package tasks

import (
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// fakeMapAnchors is the remembered anchor list for one map binding.
type fakeMapAnchors struct {
	anchors []MapAnchor
	tour    []world.Position
	learned int
	tours   [][]world.Position
	// observed bildet den Store nach: Was in diesem Tick sichtbar ist, landet
	// beim Lernen im gemerkten Satz.
	observed []MapAnchor
	// blocked bildet die Sperrliste des Stores nach: Anker, die der Sweep im
	// Flug nicht erreicht und deshalb nicht mehr anfliegt.
	blocked []world.Position
}

func (f *fakeMapAnchors) Anchors(world.State) []MapAnchor {
	return append([]MapAnchor(nil), f.anchors...)
}

func (f *fakeMapAnchors) Tour(world.State) []world.Position {
	return append([]world.Position(nil), f.tour...)
}

func (f *fakeMapAnchors) LearnAnchors(world.State) {
	f.learned++
	f.anchors = append(f.anchors, f.observed...)
	f.observed = nil
}

func (f *fakeMapAnchors) LearnTour(_ world.State, order []world.Position) {
	f.tours = append(f.tours, append([]world.Position(nil), order...))
}

func (f *fakeMapAnchors) Blocked(world.State) []world.Position {
	return append([]world.Position(nil), f.blocked...)
}

func (f *fakeMapAnchors) MarkBlocked(_ world.State, position world.Position) {
	f.blocked = append(f.blocked, position)
}

func anchorRun(t *testing.T) *runPipeline {
	t.Helper()
	definition, ok := DefaultRunRegistry().Definition(RunIDLowerKurast)
	if !ok {
		t.Fatal("lower-kurast definition missing")
	}
	return &runPipeline{definition: definition}
}

func anchorState(player world.Position, objects ...world.Object) world.State {
	return world.State{
		At: time.Now(), Valid: true, Phase: world.GamePhaseInGame,
		Area: world.LookupArea(world.LowerKurast), Player: world.Player{Position: player},
		Objects: objects,
	}
}

func campFireAt(unitID uint32, position world.Position) world.Object {
	return world.Object{Kind: world.ObjectKindCampFire, ID: world.CampFireID, UnitID: unitID, Position: position}
}

func superChestAt(unitID uint32, position world.Position) world.Object {
	return world.Object{Kind: world.ObjectKindSuperChest, ID: world.JungleChest2ID, UnitID: unitID, Position: position}
}

func TestMapAnchorCandidatesMergeLiveAndRememberedAnchors(t *testing.T) {
	state := anchorState(world.Position{X: 100, Y: 100}, campFireAt(900, world.Position{X: 5000, Y: 3000}))
	anchors := &fakeMapAnchors{anchors: []MapAnchor{
		{Kind: MapAnchorCampFire, ObjectID: world.CampFireID, Position: world.Position{X: 5002, Y: 3001}},
		{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: world.Position{X: 5400, Y: 3000}},
		{Kind: MapAnchorNPC, ObjectID: world.CainAct3, Position: world.Position{X: 5200, Y: 3000}},
	}}

	got := mapAnchorCandidates(state, anchors)
	if len(got) != 2 {
		t.Fatalf("candidates = %v, want the live fire plus the remembered chest", got)
	}
	if got[1] != (world.Position{X: 5400, Y: 3000}) {
		t.Fatalf("sweep anchor = %+v, want the remembered super chest", got[1])
	}
}

func TestMapAnchorCandidatesSkipBlockedChests(t *testing.T) {
	chest := world.Position{X: 5400, Y: 3000}
	state := anchorState(world.Position{X: 5000, Y: 3000}, superChestAt(901, chest))
	anchors := &fakeMapAnchors{
		anchors: []MapAnchor{{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: chest}},
		blocked: []world.Position{chest},
	}

	if got := mapAnchorCandidates(state, anchors); len(got) != 0 {
		t.Fatalf("candidates = %v, want none for a blocked chest", got)
	}
}

func TestAnchorRelocateBlocksUnreachableAnchorInCache(t *testing.T) {
	pipeline := anchorRun(t)
	far := world.Position{X: 5600, Y: 3000}
	player := world.Position{X: 5000, Y: 3000}
	anchors := &fakeMapAnchors{anchors: []MapAnchor{
		{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: far},
	}}
	combat := &mockCombatActions{}
	now := time.Now()
	// Der Charakter bleibt stehen: Jeder gesendete Teleport trifft dieselbe Wand.
	for cast := 0; cast <= anchorBlockedCasts; cast++ {
		now = now.Add(250 * time.Millisecond)
		pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat, Anchors: anchors}, anchorState(player), now)
	}
	if !positionInSet(far, anchors.blocked) {
		t.Fatalf("blocked anchors = %v, want the unreachable target", anchors.blocked)
	}
}

func TestAnchorTravelFliesToRememberedAnchor(t *testing.T) {
	pipeline := anchorRun(t)
	state := anchorState(world.Position{X: 5000, Y: 3000})
	anchors := &fakeMapAnchors{anchors: []MapAnchor{
		{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: world.Position{X: 5400, Y: 3000}},
	}}
	combat := &mockCombatActions{}

	result, handled := pipeline.tickAnchorTravel(pipelineTravelDeps{Combat: combat, Anchors: anchors}, state, time.Now())
	if !handled || result.failed || result.complete {
		t.Fatalf("remembered anchor = %+v handled=%t, want pending", result, handled)
	}
	if combat.teleportCalls != 1 || combat.lastTeleportTarget != (world.Position{X: 5400, Y: 3000}) {
		t.Fatalf("teleports = %d target = %+v", combat.teleportCalls, combat.lastTeleportTarget)
	}
	if anchors.learned == 0 {
		t.Fatal("travel must record visible anchors")
	}
}

func TestAnchorTravelLeavesPlaybackInChargeWithoutAnchor(t *testing.T) {
	pipeline := anchorRun(t)
	pipeline.core.routeID = "lower-kurast-route"
	state := anchorState(world.Position{X: 5000, Y: 3000})
	if _, handled := pipeline.tickAnchorTravel(pipelineTravelDeps{Combat: &mockCombatActions{}, Anchors: &fakeMapAnchors{}}, state, time.Now()); handled {
		t.Fatal("a map without remembered anchor must keep the recorded route in charge")
	}
}

// Die erste Fahrt für eine Karte lernt den sichtbaren Anker, folgt aber weiter
// der aufgezeichneten Route. Nur so werden beide Camps eingesammelt; würde der
// frisch gelernte Anker sofort übernehmen, endet die Route am ersten Camp.
func TestAnchorTravelLearnsVisibleAnchorWithoutTakingOverPlayback(t *testing.T) {
	pipeline := anchorRun(t)
	pipeline.core.routeID = "lower-kurast-route"
	near := world.Position{X: 5400, Y: 3000}
	state := anchorState(world.Position{X: 5000, Y: 3000}, campFireAt(900, near))
	anchors := &fakeMapAnchors{observed: []MapAnchor{
		{Kind: MapAnchorCampFire, ObjectID: world.CampFireID, Position: near},
	}}
	combat := &mockCombatActions{}

	if _, handled := pipeline.tickAnchorTravel(pipelineTravelDeps{Combat: combat, Anchors: anchors}, state, time.Now()); handled {
		t.Fatal("a visible but unremembered anchor must not replace the first recorded trip")
	}
	if anchors.learned == 0 || len(anchors.anchors) != 1 {
		t.Fatalf("learned = %d anchors = %v, want the visible anchor recorded", anchors.learned, anchors.anchors)
	}
	if combat.teleportCalls != 0 {
		t.Fatal("the first trip must leave the route playback in charge")
	}

	// Ab dem zweiten Tick ist der Anker gemerkt und übernimmt den Schritt.
	if _, handled := pipeline.tickAnchorTravel(pipelineTravelDeps{Combat: combat, Anchors: anchors}, state, time.Now()); !handled {
		t.Fatal("a remembered anchor must take over the step")
	}
	if combat.lastTeleportTarget != near {
		t.Fatalf("target = %+v, want the remembered anchor", combat.lastTeleportTarget)
	}
}

func TestAnchorTravelFailsWithoutRouteOrAnchor(t *testing.T) {
	pipeline := anchorRun(t)
	state := anchorState(world.Position{X: 5000, Y: 3000})

	result, handled := pipeline.tickAnchorTravel(pipelineTravelDeps{Combat: &mockCombatActions{}, Anchors: &fakeMapAnchors{}}, state, time.Now())
	if !handled || !result.failed || result.reason != "map_anchors_missing" {
		t.Fatalf("missing anchors = %+v handled=%t, want map_anchors_missing", result, handled)
	}
}

func TestAnchorTravelCompletesOnArrival(t *testing.T) {
	pipeline := anchorRun(t)
	target := world.Position{X: 5005, Y: 3000}
	state := anchorState(world.Position{X: 5000, Y: 3000}, superChestAt(901, target))
	anchors := &fakeMapAnchors{anchors: []MapAnchor{
		{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: target},
	}}

	result, handled := pipeline.tickAnchorTravel(pipelineTravelDeps{Combat: &mockCombatActions{}, Anchors: anchors}, state, time.Now())
	if !handled || !result.complete || result.failed {
		t.Fatalf("arrival = %+v handled=%t, want complete", result, handled)
	}
}

// Die gemerkte Reihenfolge schlägt die reine Nähe: Ein Lauf mit günstigerer
// Route darf den näheren Anker später anfliegen.
func TestAnchorTravelFollowsRememberedTourOrder(t *testing.T) {
	pipeline := anchorRun(t)
	near := world.Position{X: 5010, Y: 3000}
	far := world.Position{X: 5600, Y: 3000}
	state := anchorState(world.Position{X: 5000, Y: 3000})
	anchors := &fakeMapAnchors{
		anchors: []MapAnchor{
			{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: near},
			{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: far},
		},
		tour: []world.Position{far, near},
	}
	combat := &mockCombatActions{}

	if _, handled := pipeline.tickAnchorTravel(pipelineTravelDeps{Combat: combat, Anchors: anchors}, state, time.Now()); !handled {
		t.Fatal("remembered anchors must take over the step")
	}
	if combat.lastTeleportTarget != far {
		t.Fatalf("target = %+v, want the first remembered tour point", combat.lastTeleportTarget)
	}
}

// Ein neu angelaufener Camp gilt erst nach einigen ruhigen Sweep-Ticks als
// besucht; vorher darf der Sweep nicht zum nächsten Anker springen, sonst
// bleiben die Truhen eines noch nicht geladenen Camps ungeöffnet.
func TestAnchorRelocateSettlesBeforeFlyingToNextCamp(t *testing.T) {
	pipeline := anchorRun(t)
	first := world.Position{X: 5000, Y: 3000}
	second := world.Position{X: 5500, Y: 3000}
	state := anchorState(first, campFireAt(900, first), campFireAt(901, second))
	combat := &mockCombatActions{}
	now := time.Now()

	for tick := 0; tick < anchorSettleTicks; tick++ {
		if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, state, now); !moved {
			t.Fatal("settling at a landed camp must keep the sweep alive")
		}
		if combat.teleportCalls != 0 {
			t.Fatal("settling must not fly on")
		}
	}
	if pipeline.chest.anchorVisited[anchorKey(first)] {
		t.Fatal("a landed camp must not count as visited before the settle ticks")
	}
	if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, state, now); !moved {
		t.Fatal("relocate must stay in charge after settling")
	}
	if !pipeline.chest.anchorVisited[anchorKey(first)] {
		t.Fatalf("visited = %v, want the settled camp", pipeline.chest.anchorVisited)
	}

	// Der nächste ruhige Tick fliegt zum zweiten Camp.
	if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, state, now); !moved {
		t.Fatal("the second camp must be approached")
	}
	if combat.lastTeleportTarget != second {
		t.Fatalf("target = %+v, want the unvisited camp", combat.lastTeleportTarget)
	}
}

func TestAnchorRelocateAbandonsUnreachableAnchor(t *testing.T) {
	pipeline := anchorRun(t)
	first := world.Position{X: 5000, Y: 3000}
	second := world.Position{X: 5500, Y: 3000}
	state := anchorState(first, campFireAt(900, first), campFireAt(901, second))
	combat := &mockCombatActions{}
	now := time.Now()

	for tick := 0; tick < anchorSettleTicks+1; tick++ {
		pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, state, now)
	}
	if !pipeline.chest.anchorVisited[anchorKey(first)] {
		t.Fatalf("visited = %v, want the settled camp", pipeline.chest.anchorVisited)
	}

	// Der zweite Anker ist hinter einer Wand: kein Distanzgewinn. Nach dem
	// Zeitbudget gilt er als besucht und der Sweep darf abschließen.
	finished := false
	for step := 0; step < 20; step++ {
		now = now.Add(anchorStallTimeout / 4)
		if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, state, now); !moved {
			finished = true
			break
		}
	}
	if !pipeline.chest.anchorVisited[anchorKey(second)] {
		t.Fatalf("unreachable anchor must be abandoned, visited=%v", pipeline.chest.anchorVisited)
	}
	if !finished {
		t.Fatal("without an unvisited anchor the sweep must be allowed to finish")
	}
}

// Ein gesendeter Teleport bewegt den Charakter sofort. Bleibt die Bewegung aus,
// liegt hinter dem gekürzten Klickpunkt eine Wand oder das Kartenende; der
// Sweep darf dafür nicht das Stau-Zeitbudget abwarten, sonst kostet jeder
// unerreichbare Anker sechs Sekunden stehender Klicks.
func TestAnchorRelocateGivesUpAfterTeleportsWithoutMovement(t *testing.T) {
	pipeline := anchorRun(t)
	far := world.Position{X: 5600, Y: 3000}
	player := world.Position{X: 5000, Y: 3000}
	combat := &mockCombatActions{}
	start := time.Now()
	now := start

	// Springende Anflüge: Jeder Wurf bringt Distanz, der Anker bleibt Ziel.
	for cast := 0; cast < anchorBlockedCasts; cast++ {
		player.X += 10
		now = now.Add(250 * time.Millisecond)
		if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, anchorState(player, campFireAt(900, far)), now); !moved {
			t.Fatal("a moving approach must keep the sweep alive")
		}
	}
	if pipeline.chest.anchorVisited[anchorKey(far)] {
		t.Fatalf("visited = %v, want the approaching anchor kept", pipeline.chest.anchorVisited)
	}

	// Stehender Charakter: Derselbe Schuss wiederholt sich ohne Fortschritt.
	for cast := 0; cast < anchorBlockedCasts+1; cast++ {
		now = now.Add(250 * time.Millisecond)
		pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, anchorState(player, campFireAt(900, far)), now)
	}
	if !pipeline.chest.anchorVisited[anchorKey(far)] {
		t.Fatalf("visited = %v, want the anchor abandoned", pipeline.chest.anchorVisited)
	}
	if elapsed := now.Sub(start); elapsed >= anchorStallTimeout {
		t.Fatalf("elapsed = %v, want the cast budget to end the approach before the stall timeout", elapsed)
	}
}

// Der Tour-Lerner sieht nur die tatsächlich gelaufene Reihenfolge; die
// Abdeckungsprüfung macht der Cache, nicht die Task-Ebene.
func TestLearnAnchorTourForwardsVisitOrder(t *testing.T) {
	pipeline := anchorRun(t)
	anchors := &fakeMapAnchors{}
	pipeline.chest.anchorOrder = []world.Position{{X: 5000, Y: 3000}, {X: 5500, Y: 3000}}

	pipeline.learnAnchorTour(pipelineChestDeps{Anchors: anchors}, anchorState(world.Position{X: 5000, Y: 3000}))
	if len(anchors.tours) != 1 || len(anchors.tours[0]) != 2 {
		t.Fatalf("learned tours = %v, want the two visited anchors", anchors.tours)
	}

	pipeline.chest.anchorOrder = pipeline.chest.anchorOrder[:1]
	pipeline.learnAnchorTour(pipelineChestDeps{Anchors: anchors}, anchorState(world.Position{X: 5000, Y: 3000}))
	if len(anchors.tours) != 1 {
		t.Fatalf("a single anchor must not replace the remembered order, tours=%v", anchors.tours)
	}
}

// Der Sweep arbeitet den nächstgelegenen Anker zuerst ab, auch wenn die
// gemerkte Tour zuerst einen weiter entfernten nennt. Sonst fliegt der
// Charakter an einem offenen Camp vorbei und später wieder zurück.
func TestAnchorRelocatePrefersNearestUnvisitedAnchor(t *testing.T) {
	pipeline := anchorRun(t)
	near := world.Position{X: 5020, Y: 3000}
	far := world.Position{X: 5600, Y: 3000}
	state := anchorState(world.Position{X: 5000, Y: 3000})
	anchors := &fakeMapAnchors{
		anchors: []MapAnchor{
			{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: near},
			{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: far},
		},
		tour: []world.Position{far, near},
	}
	combat := &mockCombatActions{}

	if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat, Anchors: anchors}, state, time.Now()); !moved {
		t.Fatal("relocate must keep the sweep alive")
	}
	if combat.lastTeleportTarget != near {
		t.Fatalf("target = %+v, want the nearest anchor", combat.lastTeleportTarget)
	}
}

// Eine Supertruhe, die dieser Sweep bereits geöffnet hat, darf keinen erneuten
// Anflug kosten.
func TestAnchorRelocateSkipsAnchorsCoveredByOpenedChests(t *testing.T) {
	pipeline := anchorRun(t)
	// Der Anker liegt leicht versetzt zur Truhe, damit die Kachel
	// (8-Tile-Bucket) nicht allein als Treffer gilt.
	openedAt := world.Position{X: 5500, Y: 3000}
	anchorAt := world.Position{X: 5504, Y: 3003}
	state := anchorState(world.Position{X: 5000, Y: 3000})
	anchors := &fakeMapAnchors{anchors: []MapAnchor{
		{Kind: MapAnchorSuperChest, ObjectID: world.JungleChest2ID, Position: anchorAt},
	}}
	combat := &mockCombatActions{}
	pipeline.chest.openedChests = []world.Position{openedAt}

	if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat, Anchors: anchors}, state, time.Now()); moved {
		t.Fatal("an anchor whose chest is already open must not be approached")
	}
	if combat.teleportCalls != 0 {
		t.Fatalf("teleports = %d, want none", combat.teleportCalls)
	}
	if !pipeline.chest.anchorVisited[anchorKey(anchorAt)] {
		t.Fatalf("visited = %v, want the opened anchor retired", pipeline.chest.anchorVisited)
	}
}

// Nach der ersten geöffneten Supertruhe bleibt ein Lagerfeuer ohne unbesuchte
// Truhenkette kein Ziel mehr; der Sweep pendelt nicht zwischen Camp und Truhen.
func TestAnchorRelocateStopsTargetingCampFiresAfterFirstChest(t *testing.T) {
	pipeline := anchorRun(t)
	fire := world.Position{X: 5300, Y: 3000}
	state := anchorState(world.Position{X: 5000, Y: 3000}, campFireAt(900, fire))
	anchors := &fakeMapAnchors{anchors: []MapAnchor{
		{Kind: MapAnchorCampFire, ObjectID: world.CampFireID, Position: fire},
	}}
	combat := &mockCombatActions{}
	pipeline.chest.openedSuperChests = 1

	if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat, Anchors: anchors}, state, time.Now()); moved {
		t.Fatal("a camp fire must not pull the sweep back after the first chest")
	}
	if combat.teleportCalls != 0 {
		t.Fatalf("teleports = %d, want none", combat.teleportCalls)
	}
}

// Zwei unerreichbare Anker in Folge beenden den Anflug-Teil des Sweeps. Ohne
// diese Grenze verbraucht jeder weitere Anker sein eigenes Stau-Budget, bis das
// Zeitlimit des gesamten Schritts den Lauf abbricht.
func TestAnchorRelocateClosesSweepAfterRepeatedUnreachableAnchors(t *testing.T) {
	pipeline := anchorRun(t)
	start := world.Position{X: 5000, Y: 3000}
	far1 := world.Position{X: 6000, Y: 3000}
	far2 := world.Position{X: 7000, Y: 3000}
	far3 := world.Position{X: 8000, Y: 3000}
	state := anchorState(start, campFireAt(900, far1), campFireAt(901, far2), campFireAt(902, far3))
	combat := &mockCombatActions{}
	now := time.Now()

	closed := false
	for step := 0; step < 4*anchorMaxUnreachable; step++ {
		now = now.Add(anchorStallTimeout / 2)
		if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, state, now); !moved {
			closed = true
			break
		}
	}
	if !closed || !pipeline.chest.anchorSweepClosed {
		t.Fatalf("closed = %t flag = %t, want the relocate phase to end", closed, pipeline.chest.anchorSweepClosed)
	}
	if pipeline.chest.anchorVisited[anchorKey(far3)] {
		t.Fatalf("visited = %v, want the leftover anchor not booked", pipeline.chest.anchorVisited)
	}
	teleports := combat.teleportCalls
	if _, moved := pipeline.tickAnchorRelocate(pipelineChestDeps{Combat: combat}, state, now.Add(time.Hour)); moved {
		t.Fatal("a closed sweep must not fly on")
	}
	if combat.teleportCalls != teleports {
		t.Fatal("a closed sweep must not send another teleport")
	}
}

// markChestOpened hält die Truhenposition fest, damit [retireOpenedAnchors]
// den zugehörigen Kartenanker ohne Anflug als erledigt markieren kann.
func TestMarkChestOpenedRemembersPositionForAnchorRetirement(t *testing.T) {
	pipeline := anchorRun(t)
	chest := superChestAt(901, world.Position{X: 5500, Y: 3000})

	if err := pipeline.markChestOpened(pipelineChestDeps{}, chest); err != nil {
		t.Fatalf("markChestOpened err = %v", err)
	}
	if len(pipeline.chest.openedChests) != 1 || pipeline.chest.openedChests[0] != chest.Position {
		t.Fatalf("openedChests = %v, want the chest position", pipeline.chest.openedChests)
	}
}
