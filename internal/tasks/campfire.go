package tasks

import (
	"strconv"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// campfireArrivalTiles: Ab dieser Distanz gilt der Camp als erreicht; die
	// Hütten und ihre Truhen liegen dann im Sichtbereich des Sweeps.
	campfireArrivalTiles float64 = 12
	// campfireStopTiles hält den Landepunkt neben dem Feuer. Die Feuerkachel
	// selbst ist blockiert; ein Sprung genau darauf bewegt den Charakter nicht.
	campfireStopTiles float64 = 5
	// campfireDedupTiles fasst die Live-Beobachtung und eine gemerkte Position
	// desselben Feuers zusammen.
	campfireDedupTiles float64 = 8
	// campfireStallLimit begrenzt Anflüge ohne Distanzgewinn. Danach gilt der
	// Camp als unerreichbar, damit der Sweep nicht dauerhaft hält.
	campfireStallLimit = 6
)

// observedCampfires returns the positions of currently loaded camp fires.
func observedCampfires(objects []world.Object) []world.Position {
	var fires []world.Position
	for _, object := range objects {
		if object.Kind != world.ObjectKindCampFire {
			continue
		}
		fires = append(fires, object.Position)
	}
	return fires
}

// campfireCandidates merges live fires with remembered positions. Live
// observations win: the engine only loads units in active rooms, so a live
// position is more precise than the landmark written on an earlier trip.
func campfireCandidates(state world.State, landmarks CampfireLandmarks) []world.Position {
	candidates := observedCampfires(state.Objects)
	if landmarks == nil {
		return candidates
	}
	for _, remembered := range landmarks.Campfires(state) {
		duplicate := false
		for _, known := range candidates {
			if world.Distance(known, remembered) <= campfireDedupTiles {
				duplicate = true
				break
			}
		}
		if !duplicate {
			candidates = append(candidates, remembered)
		}
	}
	return candidates
}

// nearestCampfire returns the closest candidate and its distance.
func nearestCampfire(position world.Position, fires []world.Position) (world.Position, float64, bool) {
	best := world.Position{}
	bestDistance := 0.0
	found := false
	for _, fire := range fires {
		distance := world.Distance(position, fire)
		if !found || distance < bestDistance {
			best = fire
			bestDistance = distance
			found = true
		}
	}
	return best, bestDistance, found
}

// campfireKey identifies a camp by its tile bucket. The unit ID changes with
// an area reload; the fire's tile does not.
func campfireKey(position world.Position) string {
	return strconv.FormatUint(uint64(position.X/8), 10) + ":" + strconv.FormatUint(uint64(position.Y/8), 10)
}

// tickCampfireTravel flies straight to the nearest known camp fire during
// play_bound_route. Lower Kurast has no boss and no meaningful route geometry
// beyond the huts: the fire marks where the chests stand.
//
// Only a remembered landmark takes over the step. A fire that is merely visible
// right now is learned and then ignored, so the first trip for a map still runs
// the recorded route to the end and thereby collects every camp. From the second
// trip on the remembered anchors replace the route playback entirely.
//
// The bool reports whether this tick took over the step. A false return leaves
// the ordinary route playback in charge.
func (c *runPipeline) tickCampfireTravel(deps pipelineTravelDeps, w world.State, now time.Time) (stepResult, bool) {
	if !w.Valid || w.Phase != world.GamePhaseInGame {
		return stepResult{}, false
	}
	if w.Area.ID != c.effectiveDefinition().RouteTerminalArea {
		return stepResult{}, false
	}
	if deps.Combat == nil {
		return stepResult{}, false
	}
	if deps.Campfires != nil {
		deps.Campfires.LearnCampfires(w)
	}
	if deps.Campfires == nil || len(deps.Campfires.Campfires(w)) == 0 {
		// Ohne gemerktes Feuer bleibt die aufgezeichnete Route zuständig. Fehlt
		// auch sie, gibt es keinen Anker; der Lauf endet mit eigenem Grund.
		if c.core.routeID == "" {
			return stepResult{failed: true, reason: "campfire_landmarks_missing"}, true
		}
		return stepResult{}, false
	}
	target, distance, ok := nearestCampfire(w.Player.Position, campfireCandidates(w, deps.Campfires))
	if !ok {
		return stepResult{}, false
	}
	if distance <= campfireArrivalTiles {
		return stepResult{complete: true}, true
	}
	if _, err := deps.Combat.TeleportToward(now, w.Player, target, campfireStopTiles); err != nil {
		return stepResult{failed: true, reason: "campfire_teleport_failed"}, true
	}
	return stepResult{}, true
}

// tickCampfireRelocate moves a finished sweep to the next camp fire. The huts
// of a second camp usually sit outside the current screen, so a sweep that
// only opens visible chests would stop after the first camp.
//
// State: a camp becomes visited once the player stands within
// [campfireArrivalTiles] or after [campfireStallLimit] flights without
// progress. The stall budget is the fail-closed bound for an unreachable camp
// behind a wall or the map edge.
func (c *runPipeline) tickCampfireRelocate(deps pipelineChestDeps, w world.State, now time.Time) (stepResult, bool) {
	if deps.Combat == nil {
		return stepResult{}, false
	}
	if deps.Campfires != nil {
		deps.Campfires.LearnCampfires(w)
	}
	fires := campfireCandidates(w, deps.Campfires)
	if len(fires) == 0 {
		return stepResult{}, false
	}
	if c.chest.fireVisited == nil {
		c.chest.fireVisited = make(map[string]bool)
	}
	for _, fire := range fires {
		if world.Distance(w.Player.Position, fire) <= campfireArrivalTiles {
			c.chest.fireVisited[campfireKey(fire)] = true
		}
	}
	target, distance, ok := c.nextCampfireTarget(w.Player.Position, fires)
	if !ok {
		return stepResult{}, false
	}
	if !c.chest.campfireTargetSet || world.Distance(c.chest.campfireTarget, target) > campfireDedupTiles {
		c.chest.campfireTarget = target
		c.chest.campfireTargetSet = true
		c.chest.campfireBestDistance = distance
		c.chest.campfireStalls = 0
	}
	if distance > c.chest.campfireBestDistance-1 {
		c.chest.campfireStalls++
	} else {
		c.chest.campfireBestDistance = distance
		c.chest.campfireStalls = 0
	}
	if c.chest.campfireStalls >= campfireStallLimit {
		c.chest.fireVisited[campfireKey(target)] = true
		c.chest.campfireTarget = world.Position{}
		c.chest.campfireTargetSet = false
		c.chest.campfireStalls = 0
		return stepResult{}, false
	}
	if _, err := deps.Combat.TeleportToward(now, w.Player, target, campfireStopTiles); err != nil {
		return stepResult{failed: true, reason: "campfire_teleport_failed"}, true
	}
	return stepResult{}, true
}

// nextCampfireTarget returns the closest camp the sweep has not visited yet.
func (c *runPipeline) nextCampfireTarget(position world.Position, fires []world.Position) (world.Position, float64, bool) {
	best := world.Position{}
	bestDistance := 0.0
	found := false
	for _, fire := range fires {
		if c.chest.fireVisited[campfireKey(fire)] {
			continue
		}
		distance := world.Distance(position, fire)
		if !found || distance < bestDistance {
			best = fire
			bestDistance = distance
			found = true
		}
	}
	return best, bestDistance, found
}
