package sorceressblizzard

import (
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile/sorceressboss"
)

// ApproachActions und EncounterExecutor nutzen die profilneutrale
// Sorceress-Begegnung. Die Statikfeld-Annäherung an Mephisto ist nicht
// Blizzard-spezifisch und liegt deshalb in [sorceressboss]; diese Aliase
// halten die Blizzard-API stabil.
type (
	// ApproachActions ist die bestätigte Kampf-Teleportaktion für die Annäherung.
	ApproachActions = sorceressboss.ApproachActions
	// EncounterExecutor führt die Statikfeld-Annäherung an Mephisto aus.
	EncounterExecutor = sorceressboss.EncounterExecutor
)

// NewEncounterExecutor bindet die gemeinsame Statikfeld-Annäherung an den Executor.
func NewEncounterExecutor(exec *profile.Executor, approach ApproachActions) *EncounterExecutor {
	return sorceressboss.NewEncounterExecutor(exec, approach)
}
