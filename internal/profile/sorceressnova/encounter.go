package sorceressnova

import (
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile/sorceressboss"
)

// ApproachActions und EncounterExecutor nutzen dieselbe profilneutrale
// Sorceress-Begegnung wie das Blizzard-Profil. Die Statikfeld-Annäherung an
// Mephisto ist nicht an einen bestimmten Standardangriff gebunden.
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
