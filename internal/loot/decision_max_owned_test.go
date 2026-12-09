package loot

import (
	"testing"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// TestDecideRespectsMaxOwnedForGroundedStack prüft die Schlüssel-Obergrenze:
// Der Inventarbestand deckelt Bodenfunde desselben Codes.
func TestDecideRespectsMaxOwnedForGroundedStack(t *testing.T) {
	pickit, err := CompilePickitRules("test", []PickitRuleSpec{
		{ProfileID: "lk", RuleID: "city-keys", Action: ActionKeep, Expression: "[name] == key", MaxOwned: 12},
	})
	if err != nil {
		t.Fatalf("CompilePickitRules() error = %v", err)
	}
	owned := func(count int) world.Item {
		item := inventoryItem(2001, "key", "misc", 0, 0, 1, 1)
		item.Quantity = count
		item.QuantityKnown = true
		return item
	}
	decide := func(count int) []ItemDecision {
		filter := NewFilter(testLogger(), testLock(t, allFreeLock()), pickit)
		report := filter.Decide(world.State{Items: []world.Item{groundItem(1001, "key", "misc", 1, 1), owned(count)}})
		ground := make([]ItemDecision, 0, len(report.Decisions))
		for _, decision := range report.Decisions {
			if decision.UnitID == 1001 {
				ground = append(ground, decision)
			}
		}
		return ground
	}

	assertDecisionSequence(t, decide(11), []decisionWant{
		{unitID: 1001, stage: DecisionStageClassify, kind: DecisionKindClassifyMatch, reason: DecisionReasonPickitMatch},
		{unitID: 1001, stage: DecisionStagePickCandidate, kind: DecisionKindPickCandidate, reason: DecisionReasonPickitMatch, canFit: true},
		{unitID: 1001, stage: DecisionStagePickupAttempt, kind: DecisionKindPickupPending, reason: DecisionReasonPickupNotAttempted},
		{unitID: 1001, stage: DecisionStageVerify, kind: DecisionKindVerifyPending, reason: DecisionReasonVerifyNotAttempted},
	})

	assertDecisionSequence(t, decide(12), []decisionWant{
		{unitID: 1001, stage: DecisionStageClassify, kind: DecisionKindClassifyMatch, reason: DecisionReasonPickitMatch},
		{unitID: 1001, stage: DecisionStageClassify, kind: DecisionKindIgnore, reason: DecisionReasonPickupLimitReached},
	})
}

// TestDecideIgnoresProtectedSlotsForMaxOwned prüft, dass Stücke in geschützten
// Gitterzellen kein `max_owned`-Kontingent belegen: nur der Bestand außerhalb
// der Sperre deckelt Bodenfunde.
func TestDecideIgnoresProtectedSlotsForMaxOwned(t *testing.T) {
	pickit, err := CompilePickitRules("test", []PickitRuleSpec{
		{ProfileID: "lk", RuleID: "charm-hold", Action: ActionKeep, Expression: "[type] == scha", MaxOwned: 3},
	})
	if err != nil {
		t.Fatalf("CompilePickitRules() error = %v", err)
	}
	lock := testLock(t, [][]int{
		{0, 0, 0, 1, 1, 1, 1, 1, 1, 1},
		{0, 0, 0, 1, 1, 1, 1, 1, 1, 1},
		{0, 0, 0, 1, 1, 1, 1, 1, 1, 1},
		{0, 0, 0, 1, 1, 1, 1, 1, 1, 1},
	})
	decide := func(owned ...world.Item) []ItemDecision {
		items := append([]world.Item{groundItem(1001, "cm1", "scha", 1, 1)}, owned...)
		filter := NewFilter(testLogger(), lock, pickit)
		report := filter.Decide(world.State{Items: items})
		ground := make([]ItemDecision, 0, len(report.Decisions))
		for _, decision := range report.Decisions {
			if decision.UnitID == 1001 {
				ground = append(ground, decision)
			}
		}
		return ground
	}

	// Drei Small Charms in gesperrten Zellen erreichen die Obergrenze nicht.
	assertDecisionSequence(t, decide(
		inventoryItem(2001, "cm1", "scha", 3, 0, 1, 1),
		inventoryItem(2002, "cm1", "scha", 4, 0, 1, 1),
		inventoryItem(2003, "cm1", "scha", 5, 0, 1, 1),
	), []decisionWant{
		{unitID: 1001, stage: DecisionStageClassify, kind: DecisionKindClassifyMatch, reason: DecisionReasonPickitMatch},
		{unitID: 1001, stage: DecisionStagePickCandidate, kind: DecisionKindPickCandidate, reason: DecisionReasonPickitMatch, canFit: true},
		{unitID: 1001, stage: DecisionStagePickupAttempt, kind: DecisionKindPickupPending, reason: DecisionReasonPickupNotAttempted},
		{unitID: 1001, stage: DecisionStageVerify, kind: DecisionKindVerifyPending, reason: DecisionReasonVerifyNotAttempted},
	})

	// Drei Small Charms in freien Zellen deckeln den Bodenfund weiterhin.
	assertDecisionSequence(t, decide(
		inventoryItem(2001, "cm1", "scha", 0, 0, 1, 1),
		inventoryItem(2002, "cm1", "scha", 1, 0, 1, 1),
		inventoryItem(2003, "cm1", "scha", 2, 0, 1, 1),
	), []decisionWant{
		{unitID: 1001, stage: DecisionStageClassify, kind: DecisionKindClassifyMatch, reason: DecisionReasonPickitMatch},
		{unitID: 1001, stage: DecisionStageClassify, kind: DecisionKindIgnore, reason: DecisionReasonPickupLimitReached},
	})
}
