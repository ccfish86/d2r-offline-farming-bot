// Package sorceressnova implementiert das Nova-Profil über die gemeinsame Kampf-Pipeline.
package sorceressnova

import (
	"fmt"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/memory"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile"
)

// ID ist der stabile Profilbezeichner für die Nova-Zauberin.
const ID = "sorceress_nova"

// NewFactory registriert eine Route mit Nova als Standardangriff und lokalem Clear.
// Nur Summoner und Kuh-Level erlauben zusätzlich Kampf während der Routenwiedergabe.
func NewFactory(runID string) profile.StrategyFactory {
	return func() profile.RunStrategy { return &strategy{runID: runID} }
}

type strategy struct{ runID string }

// ProfileID liefert den stabilen Profilbezeichner.
func (s *strategy) ProfileID() string { return ID }

// RunID liefert die registrierte Route.
func (s *strategy) RunID() string { return s.runID }

// RequiredSkills liefert die Pflichtskills für Preflight und Bindings.
// Eisrüstung, Energieschild, Statikfeld und Telekinese sind einzeln optional und
// fehlen bewusst; der Field-Ready-Prebuff überspringt ungebundene Buffs.
func (s *strategy) RequiredSkills() []string {
	return []string{"teleport", "town_portal", "nova"}
}

// RequiresRouteClear erlaubt Reisekampf nur in Summoner und Kuh-Level.
func (s *strategy) RequiresRouteClear() bool { return s.runID == "summoner" || s.runID == "cows" }

// SupportsLocalRecoveryClear aktiviert die bestehende begrenzte Portal-Recovery.
func (s *strategy) SupportsLocalRecoveryClear() {}

// Configure bindet Nova als selbstzentrierter Flächenangriff ohne Fluch oder
// Kadaverexplosion an den lokalen Clear. Die Reichweite ist an die eigene Figur
// gebunden; ein autorisiertes lebendes Ziel löst nur die Castberechtigung aus.
func (s *strategy) Configure(exec *profile.Executor, standardAttackID uint16, actions profile.RouteCombatActions) error {
	if exec == nil || actions == nil || standardAttackID != memory.MustSkillID("nova") {
		return fmt.Errorf("nova strategy requires executor, local clear and Nova standard attack")
	}
	return exec.ConfigureRouteClear(profile.RouteClearSingleTarget, 0, standardAttackID, actions)
}
