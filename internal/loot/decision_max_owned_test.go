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
