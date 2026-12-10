package tasks

import (
	"strconv"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// anchorArrivalTiles: Ab dieser Distanz gilt ein Anker als erreicht; die
	// Hütten und ihre Truhen liegen dann im Sichtbereich des Sweeps.
	anchorArrivalTiles float64 = 12
	// anchorStopTiles hält den Landepunkt neben dem Anker. Die Ankerkachel
	// selbst ist blockiert; ein Sprung genau darauf bewegt den Charakter nicht.
	anchorStopTiles float64 = 5
	// anchorDedupTiles fasst die Live-Beobachtung und eine gemerkte Position
	// desselben Ankers zusammen.
	anchorDedupTiles float64 = 8
	// anchorSettleTicks gibt dem Sweep nach dem Anflug einige ruhige Ticks,
	// bevor der Anker als besucht gilt. Ohne sie meldet ein noch nicht geladener
	// Camp "nichts zu tun" und seine Truhen bleiben zu. Zwei Ticks genügen: der
	// Snapshottakt liegt bei 100 ms, ein Camp ist damit nach ~200 ms geladen.
	anchorSettleTicks = 2
	// anchorStallTimeout begrenzt einen Anflug ohne Distanzgewinn. Zeit statt
	// Tickzahl, weil Teleport-Cooldown und blockierte Kacheln einzelne Ticks
	// ohne Bewegung erzeugen. Danach gilt der Anker als unerreichbar.
	anchorStallTimeout = 6 * time.Second
	// anchorBlockedCasts beendet einen Anflug, sobald so viele Teleports in
	// Folge gesendet wurden, ohne den Charakter zu bewegen. Ein Ziel außerhalb
	// des Sichtbereichs kürzt die Projektion auf den Fensterrand; liegt dort
	// eine Wand oder das Kartenende, wiederholt der Sweep denselben Schuss ohne
	// Fortschritt. Ein gesendeter Teleport bewegt den Charakter sofort, deshalb
	// ist ausbleibende Bewegung ein eindeutiges Scheitern — das Stau-Zeitbudget
	// muss dafür nicht abgewartet werden.
	anchorBlockedCasts = 4
	// anchorBlockedMoveTiles ist der Mindestfortschritt, den ein gesendeter
	// Teleport für einen erfolgreichen Sprung bringen muss.
	anchorBlockedMoveTiles float64 = 1
	// anchorMaxUnreachable beendet den Anflug-Teil des Sweeps nach so vielen
	// aufeinanderfolgenden unerreichbaren Ankern. Ohne diese Grenze verbraucht
	// jeder weitere Anker sein eigenes Stau-Budget, bis das Zeitlimit des
	// gesamten Schritts (`runs.step_timeout_ms`) den Lauf abbricht.
	anchorMaxUnreachable = 2
)

// observedAnchors returns the positions of currently loaded camp fires and
// super chests. Beide bleiben über Runs hinweg auf derselben Kachel: das Feuer
// markiert den Camp, die Supertruhe ist das eigentliche Ziel.
func observedAnchors(objects []world.Object) []world.Position {
	var anchors []world.Position
	for _, object := range objects {
		switch object.Kind {
		case world.ObjectKindCampFire, world.ObjectKindSuperChest:
			anchors = append(anchors, object.Position)
		}
	}
	return anchors
}

// campFireAnchors liefert die Positionen gemerkter und sichtbarer Lagerfeuer.
// Der Sweep nutzt ein Lagerfeuer nur als Einstiegspunkt in ein noch nicht
// geleertes Camp; nach der ersten geöffneten Supertruhe ist es kein Ziel mehr
// und die reine Supertruhen-Kette übernimmt.
func campFireAnchors(state world.State, anchors MapAnchors) []world.Position {
	var fires []world.Position
	for _, object := range state.Objects {
		if object.Kind == world.ObjectKindCampFire {
			fires = append(fires, object.Position)
		}
	}
	if anchors == nil {
		return fires
	}
	for _, remembered := range anchors.Anchors(state) {
		if remembered.Kind != MapAnchorCampFire {
			continue
		}
		duplicate := false
		for _, known := range fires {
			if world.Distance(known, remembered.Position) <= anchorDedupTiles {
				duplicate = true
				break
			}
		}
		if !duplicate {
			fires = append(fires, remembered.Position)
		}
	}
	return withoutBlockedAnchors(fires, anchors.Blocked(state))
}

// positionInSet reports whether position lies within [anchorDedupTiles] of any
// position in set. Anchor keys use an 8-tile bucket, so a plain position map
// would miss an anchor whose live and cached coordinates differ by a few tiles.
func positionInSet(position world.Position, set []world.Position) bool {
	for _, point := range set {
		if world.Distance(position, point) <= anchorDedupTiles {
			return true
		}
	}
	return false
}

// withoutBlockedAnchors entfernt Kacheln, die der Sweep im Flug nicht erreicht.
// Die Sperre kommt aus dem Cache und überdauert den Lauf: Ohne sie würde jeder
// Lauf dieselbe Wand erneut anfliegen, sobald die Truhe sichtbar wird.
func withoutBlockedAnchors(candidates, blocked []world.Position) []world.Position {
	if len(blocked) == 0 {
		return candidates
	}
	kept := make([]world.Position, 0, len(candidates))
	for _, candidate := range candidates {
		if !positionInSet(candidate, blocked) {
			kept = append(kept, candidate)
		}
	}
	return kept
}

// mapAnchorCandidates merges live observations with remembered positions. Live
// observations win: the engine only loads units in active rooms, so a live
// position is more precise than the cached one written on an earlier trip.
func mapAnchorCandidates(state world.State, anchors MapAnchors) []world.Position {
	candidates := observedAnchors(state.Objects)
	if anchors == nil {
		return candidates
	}
	blocked := anchors.Blocked(state)
	for _, remembered := range anchors.Anchors(state) {
		if remembered.Kind != MapAnchorCampFire && remembered.Kind != MapAnchorSuperChest {
			continue
		}
		if positionInSet(remembered.Position, blocked) {
			continue
		}
		duplicate := false
		for _, known := range candidates {
			if world.Distance(known, remembered.Position) <= anchorDedupTiles {
				duplicate = true
				break
			}
		}
		if !duplicate {
			candidates = append(candidates, remembered.Position)
		}
	}
	return withoutBlockedAnchors(candidates, blocked)
}

// anchorKey identifies an anchor by its tile bucket. The unit ID changes with
// an area reload; the tile does not.
func anchorKey(position world.Position) string {
	return strconv.FormatUint(uint64(position.X/8), 10) + ":" + strconv.FormatUint(uint64(position.Y/8), 10)
}

// loadAnchorTour reads the remembered order once per step. Der Reset des
// Schritts verwirft den Zwischenspeicher, damit ein neuer Lauf eine frisch
// gelernte Reihenfolge sieht.
func (c *runPipeline) loadAnchorTour(state world.State, anchors MapAnchors) []world.Position {
	if c.chest.anchorTourLoaded {
		return c.chest.anchorTour
	}
	c.chest.anchorTourLoaded = true
	if anchors != nil {
		c.chest.anchorTour = anchors.Tour(state)
	}
	return c.chest.anchorTour
}

// orderAnchorTargets puts the remembered tour first and appends the remaining
// anchors as a nearest-neighbour chain from the tour end. Ohne gültige Route
// beginnt die Kette beim Spieler; das reproduziert das frühere Verhalten
// "nächster Camp zuerst".
func orderAnchorTargets(player world.Position, tour, candidates []world.Position) []world.Position {
	ordered := make([]world.Position, 0, len(candidates))
	used := make([]bool, len(candidates))
	for _, point := range tour {
		best, bestDistance, found := -1, 0.0, false
		for index, candidate := range candidates {
			if used[index] {
				continue
			}
			distance := world.Distance(candidate, point)
			if distance <= anchorDedupTiles && (!found || distance < bestDistance) {
				best, bestDistance, found = index, distance, true
			}
		}
		if found {
			used[best] = true
			ordered = append(ordered, candidates[best])
		}
	}
	from := player
	if len(ordered) > 0 {
		from = ordered[len(ordered)-1]
	}
	for {
		best, bestDistance, found := -1, 0.0, false
		for index, candidate := range candidates {
			if used[index] {
				continue
			}
			distance := world.Distance(from, candidate)
			if !found || distance < bestDistance {
				best, bestDistance, found = index, distance, true
			}
		}
		if !found {
			return ordered
		}
		used[best] = true
		ordered = append(ordered, candidates[best])
		from = candidates[best]
	}
}

// tickAnchorTravel flies straight to the first remembered anchor during
// play_bound_route. Lower Kurast has no boss and no meaningful route geometry
// beyond the huts: the camp fire marks the camp, the super chest the target.
//
// Only remembered anchors take over the step. An anchor that is merely visible
// right now is learned and then ignored, so the first trip for a map still runs
// the recorded route to the end and thereby collects every camp. From the
// second trip on the cached order replaces the route playback entirely.
//
// Der gemerkte Satz wird deshalb vor dem Lernen gelesen: Sonst übernähme der
// Anker des gerade sichtbaren Camps sofort, die aufgezeichnete Route endete am
// ersten Camp und alle weiteren Anker würden nie gelernt.
//
// The bool reports whether this tick took over the step. A false return leaves
// the ordinary route playback in charge.
func (c *runPipeline) tickAnchorTravel(deps pipelineTravelDeps, w world.State, now time.Time) (stepResult, bool) {
	if !w.Valid || w.Phase != world.GamePhaseInGame {
		return stepResult{}, false
	}
	if w.Area.ID != c.effectiveDefinition().RouteTerminalArea {
		return stepResult{}, false
	}
	if deps.Combat == nil {
		return stepResult{}, false
	}
	var remembered []MapAnchor
	if deps.Anchors != nil {
		remembered = deps.Anchors.Anchors(w)
		deps.Anchors.LearnAnchors(w)
	}
	if len(remembered) == 0 {
		// Ohne gemerkten Anker bleibt die aufgezeichnete Route zuständig. Fehlt
		// auch sie, gibt es keinen Anker; der Lauf endet mit eigenem Grund.
		if c.core.routeID == "" {
			return stepResult{failed: true, reason: "map_anchors_missing"}, true
		}
		return stepResult{}, false
	}
	targets := orderAnchorTargets(w.Player.Position, c.loadAnchorTour(w, deps.Anchors), mapAnchorCandidates(w, deps.Anchors))
	if len(targets) == 0 {
		return stepResult{}, false
	}
	target := targets[0]
	if world.Distance(w.Player.Position, target) <= anchorArrivalTiles {
		return stepResult{complete: true}, true
	}
	if _, err := deps.Combat.TeleportToward(now, w.Player, target, anchorStopTiles); err != nil {
		return stepResult{failed: true, reason: "map_anchor_teleport_failed"}, true
	}
	return stepResult{}, true
}

// tickAnchorRelocate moves a finished sweep to the next cached anchor. Die
// Hütten eines zweiten Camps stehen meist außerhalb des aktuellen
// Sichtbereichs; ohne diesen Sprung endet der Sweep nach dem ersten Camp.
//
// State: an anchor becomes visited only after the sweep spent
// [anchorSettleTicks] quiet ticks within [anchorArrivalTiles]; a freshly landed
// camp therefore always gets scanned before the sweep moves on. A target
// without distance gain for [anchorStallTimeout] counts as unreachable and is
// marked visited, so a wall or the map edge cannot hold the sweep forever.
// Ebenso endet ein Anflug nach [anchorBlockedCasts] gesendeten Teleports ohne
// Bewegung: Der Charakter bleibt dann nicht wegen des Takts stehen, sondern weil
// der Klickpunkt hinter einer Wand oder dem Kartenende liegt.
// Nach [anchorMaxUnreachable] solchen Ankern in Folge beendet der Sweep seinen
// Anflug-Teil ganz ([pipelineChestState.anchorSweepClosed]).
// Beide Zweige halten den Schritt am Leben; erst ohne unbesuchten Anker
// meldet die Funktion false und der Sweep darf abschließen.
func (c *runPipeline) tickAnchorRelocate(deps pipelineChestDeps, w world.State, now time.Time) (stepResult, bool) {
	if deps.Combat == nil {
		return stepResult{}, false
	}
	if c.chest.anchorSweepClosed {
		return stepResult{}, false
	}
	if deps.Anchors != nil {
		deps.Anchors.LearnAnchors(w)
	}
	targets := orderAnchorTargets(w.Player.Position, c.loadAnchorTour(w, deps.Anchors), mapAnchorCandidates(w, deps.Anchors))
	c.retireOpenedAnchors(targets)
	target, distance, ok := c.nextAnchorTarget(w.Player.Position, targets, campFireAnchors(w, deps.Anchors))
	if !ok {
		return stepResult{}, false
	}
	if !c.chest.anchorTargetSet || world.Distance(c.chest.anchorTarget, target) > anchorDedupTiles {
		c.chest.anchorTarget = target
		c.chest.anchorTargetSet = true
		c.chest.anchorBestDistance = distance
		c.chest.anchorBestAt = now
		c.chest.anchorSettle = 0
		c.chest.anchorBlocked = 0
		c.chest.anchorCastFromSet = false
	}
	if distance <= anchorArrivalTiles {
		if c.chest.anchorSettle < anchorSettleTicks {
			c.chest.anchorSettle++
			return stepResult{}, true
		}
		for _, anchor := range targets {
			if world.Distance(w.Player.Position, anchor) <= anchorArrivalTiles {
				c.markAnchorVisited(anchor)
			}
		}
		c.chest.anchorTarget = world.Position{}
		c.chest.anchorTargetSet = false
		c.chest.anchorSettle = 0
		c.chest.anchorBlocked = 0
		c.chest.anchorCastFromSet = false
		c.chest.anchorUnreachable = 0
		return stepResult{}, true
	}
	if distance < c.chest.anchorBestDistance-1 {
		c.chest.anchorBestDistance = distance
		c.chest.anchorBestAt = now
	}
	if !c.chest.anchorBestAt.IsZero() && now.Sub(c.chest.anchorBestAt) > anchorStallTimeout {
		return c.abandonAnchorTarget(deps, w, target)
	}
	sent, err := deps.Combat.TeleportToward(now, w.Player, target, anchorStopTiles)
	if err != nil {
		return stepResult{failed: true, reason: "map_anchor_teleport_failed"}, true
	}
	if !sent {
		return stepResult{}, true
	}
	if c.chest.anchorCastFromSet && world.Distance(w.Player.Position, c.chest.anchorCastFrom) <= anchorBlockedMoveTiles {
		c.chest.anchorBlocked++
	} else {
		c.chest.anchorBlocked = 0
	}
	c.chest.anchorCastFrom = w.Player.Position
	c.chest.anchorCastFromSet = true
	if c.chest.anchorBlocked >= anchorBlockedCasts {
		return c.abandonAnchorTarget(deps, w, target)
	}
	return stepResult{}, true
}

// abandonAnchorTarget verbucht einen Anker ohne Fortschritt als unerreichbar und
// meldet die Kachel dem Karten-Cache. Dort bleibt sie gesperrt, damit weder die
// nächste Fahrt noch ein späteres Sichtbarwerden der Truhe den Anflug
// wiederholt. Nach [anchorMaxUnreachable] solchen Ankern in Folge beendet der
// Sweep seinen Anflug-Teil: Weitere Anker wären voraussichtlich ebenso
// unerreichbar und würden nur das Zeitlimit des Schritts aufbrauchen. Nicht
// geöffnete Supertruhen bleiben als offene Anker für die nächste Fahrt erhalten.
func (c *runPipeline) abandonAnchorTarget(deps pipelineChestDeps, w world.State, target world.Position) (stepResult, bool) {
	c.markAnchorVisited(target)
	if deps.Anchors != nil {
		deps.Anchors.MarkBlocked(w, target)
	}
	c.chest.anchorTarget = world.Position{}
	c.chest.anchorTargetSet = false
	c.chest.anchorSettle = 0
	c.chest.anchorBlocked = 0
	c.chest.anchorCastFromSet = false
	c.chest.anchorUnreachable++
	if c.chest.anchorUnreachable >= anchorMaxUnreachable {
		c.chest.anchorSweepClosed = true
		return stepResult{}, false
	}
	return stepResult{}, true
}

// markAnchorVisited records an anchor as done and keeps the order of first
// visits. Der Tour-Lerner akzeptiert nur eine Reihenfolge, die jeden Anker
// abdeckt; eine unvollständige Fahrt kann die gemerkte Route nicht ersetzen.
func (c *runPipeline) markAnchorVisited(position world.Position) {
	if c.chest.anchorVisited == nil {
		c.chest.anchorVisited = make(map[string]bool)
	}
	key := anchorKey(position)
	if c.chest.anchorVisited[key] {
		return
	}
	c.chest.anchorVisited[key] = true
	c.chest.anchorOrder = append(c.chest.anchorOrder, position)
}

// retireOpenedAnchors markiert Anker als besucht, deren Supertruhe dieser
// Sweep bereits geöffnet hat. Ohne diesen Schritt müsste der Charakter jede
// erledigte Truhe erneut anfliegen, nur um sie als besucht zu verbuchen. Die
// Reihenfolge der ersten Besuche bleibt dabei erhalten, damit der Tour-Lerner
// weiterhin eine vollständige Abdeckung sieht.
func (c *runPipeline) retireOpenedAnchors(targets []world.Position) {
	for _, anchor := range targets {
		if c.chest.anchorVisited[anchorKey(anchor)] {
			continue
		}
		if positionInSet(anchor, c.chest.openedChests) {
			c.markAnchorVisited(anchor)
		}
	}
}

// nextAnchorTarget wählt den nächsten unbesuchten Anker. Maßgeblich ist die
// Nähe zur aktuellen Position, nicht die gemerkte Reihenfolge: Ein Anker hinter
// dem zuletzt geleerten Camp würde sonst mehrfach quer über die Karte
// angeflogen. Supertruhen dieses Sweeps gelten als erledigt; ein Lagerfeuer
// bleibt nur Ziel, solange der Sweep noch keine Supertruhe geöffnet hat.
func (c *runPipeline) nextAnchorTarget(position world.Position, targets, campFires []world.Position) (world.Position, float64, bool) {
	allowCampFire := c.chest.openedSuperChests == 0
	best := world.Position{}
	bestDistance := 0.0
	found := false
	for _, anchor := range targets {
		if c.chest.anchorVisited[anchorKey(anchor)] || positionInSet(anchor, c.chest.openedChests) {
			continue
		}
		if !allowCampFire && positionInSet(anchor, campFires) {
			continue
		}
		distance := world.Distance(position, anchor)
		if !found || distance < bestDistance {
			best, bestDistance, found = anchor, distance, true
		}
	}
	return best, bestDistance, found
}

// learnAnchorTour offers the traversed order to the cache at the end of a
// complete sweep. Der Cache prüft Abdeckung und Kosten selbst, damit ein
// Teil-Lauf die gemerkte Reihenfolge nie überschreibt.
func (c *runPipeline) learnAnchorTour(deps pipelineChestDeps, w world.State) {
	if deps.Anchors == nil || len(c.chest.anchorOrder) < 2 {
		return
	}
	deps.Anchors.LearnTour(w, c.chest.anchorOrder)
}
