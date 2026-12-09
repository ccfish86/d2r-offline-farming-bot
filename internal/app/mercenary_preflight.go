package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// mercenaryStateColdStartGrace bounds how long run readiness tolerates an
// unreadable hireling right after a verified game boundary. The engine only
// instantiates the hireling unit once its cell becomes active, so the first
// in-game snapshots can report `HiredKnown`/`VitalsKnown` false although a Merc
// exists. Expiry keeps the existing fail-closed `mercenary_state_invalid`.
const mercenaryStateColdStartGrace = 6 * time.Second

type runReadinessError struct{ reason string }

func (e *runReadinessError) Error() string { return e.reason }

func failRunReadiness(reason string) error { return &runReadinessError{reason: reason} }

// failRunReadinessLogged beendet die Readiness mit einem sichtbaren Fehler. Der
// Supervisor stoppt bei einem Readiness-Fehler die Queue; ohne Log bliebe der
// Abbruch für den Operator unsichtbar und der Bot stünde scheinbar still.
func (rt *Runtime) failRunReadinessLogged(reason string, state world.State) error {
	if rt != nil && rt.Log != nil {
		rt.Log.Error("run readiness failed",
			"reason", reason,
			"run", rt.Config.Session.Run,
			"area_id", state.Area.ID,
			"gold_known", state.Player.GoldKnown,
			"carried_gold", state.Player.Gold,
		)
	}
	return failRunReadiness(reason)
}

// consumeRunReadiness runs once per queue runtime before the first productive
// task tick. It owns Merc recovery and Cow Town restock without duplicating
// either Town service implementation. An unreadable hireling is retried within
// [mercenaryStateColdStartGrace] before `mercenary_state_invalid` fails the run.
func (rt *Runtime) consumeRunReadiness(ctx context.Context, state world.State) (bool, error) {
	if rt == nil || !rt.runReadinessPending || !rt.productiveRunActive {
		return true, nil
	}
	// Offline character-select and loading share runTick with productive runs.
	// Merc memory is not authoritative until a confirmed in-game identity exists.
	if rt.Options.OfflineDifficulty != "" || rt.Options.OfflineExitTest {
		return true, nil
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame {
		return false, nil
	}
	if !state.Identity.Valid {
		return false, nil
	}
	runID := rt.Config.Session.Run
	if runID == "" {
		rt.runReadinessPending = false
		return true, nil
	}
	if _, ok := rt.Config.Runs.Run(runID); !ok {
		return false, fmt.Errorf("mercenary preflight: run %q unavailable", runID)
	}
	reason, err := rt.runMercenaryPreflight(state.Mercenary)
	if err != nil {
		return false, err
	}
	needsTownPreparation := reason == town.ReasonMercenaryDeadAtStart || runID == string(tasks.RunIDCows)
	// Seit dem Start in der Heimatstadt des Runs erreicht ein Standard-Run die
	// Readiness auch ohne Akt 1. Nur Dienste am Akt-1-Town-Graphen (Merc-Rettung,
	// Cow-Restock) verlangen weiterhin Rogue Encampment.
	if state.Area.ID != world.RogueEncampment {
		if state.Area.ID != rt.queueOriginTownArea() {
			return false, nil
		}
		if needsTownPreparation {
			return false, rt.failRunReadinessLogged("run_readiness_requires_act1", state)
		}
	}
	if reason == town.ReasonMercenaryStateInvalid {
		if rt.holdRunForUnreadableMercenary(state) {
			return false, nil
		}
	} else {
		rt.runReadinessMercSince = time.Time{}
	}
	if reason != "" && reason != town.ReasonMercenaryDeadAtStart {
		rt.runReadinessPending = false
		return false, rt.failRunReadinessLogged(string(reason), state)
	}
	if needsTownPreparation {
		if rt.taskDeps.Town == nil {
			return false, fmt.Errorf("run readiness: town preparation is not wired")
		}
		rt.taskDeps.Town.AllowIntervalRepair(false)
		result := rt.taskDeps.Town.Tick(ctx, state)
		if !result.Done {
			return false, nil
		}
		rt.taskDeps.Town.Reset()
		if result.Status != "complete" {
			return false, rt.failRunReadinessLogged(result.Reason, state)
		}
		rt.runReadinessPending = false
		return true, nil
	}
	rt.runReadinessPending = false
	return true, nil
}

// holdRunForUnreadableMercenary reports whether readiness must keep waiting for
// the bounded [mercenaryStateColdStartGrace] instead of failing the run with
// `mercenary_state_invalid` right away. Only the cold-start snapshot shape is
// retried; once the grace expires the caller fails closed unchanged. The wait
// is logged once on the first observation and once on expiry so an unresolved
// read stays diagnosable without per-tick log noise.
func (rt *Runtime) holdRunForUnreadableMercenary(state world.State) bool {
	now := stateClock(state)
	if rt.runReadinessMercSince.IsZero() {
		rt.runReadinessMercSince = now
		rt.logMercenaryStateWait(slog.LevelWarn, "hireling state not readable at run start, retrying briefly", 0, state)
		return true
	}
	if now.Before(rt.runReadinessMercSince) {
		// A replay clock or a snapshot without `At` can start behind the first
		// observation; restart the grace instead of expiring it immediately.
		rt.runReadinessMercSince = now
		return true
	}
	elapsed := now.Sub(rt.runReadinessMercSince)
	if elapsed <= mercenaryStateColdStartGrace {
		return true
	}
	rt.logMercenaryStateWait(slog.LevelError, "hireling state still not readable after cold-start grace", elapsed, state)
	return false
}

func (rt *Runtime) logMercenaryStateWait(level slog.Level, msg string, waited time.Duration, state world.State) {
	if rt.Log == nil {
		return
	}
	merc := state.Mercenary
	rt.Log.Log(context.Background(), level, msg,
		"waited_ms", waited.Milliseconds(),
		"grace_ms", mercenaryStateColdStartGrace.Milliseconds(),
		"area_id", state.Area.ID,
		"phase", state.Phase,
		"hired_known", merc.HiredKnown,
		"hired", merc.Hired,
		"alive", merc.Alive,
		"dead", merc.Dead,
		"vitals_known", merc.VitalsKnown,
		"hp", merc.HP,
		"max_hp", merc.MaxHP,
		"unit_id", merc.UnitID,
		"npc_id", merc.NPCID,
	)
}

// runMercenaryPreflight liefert den Merc-Gate des aufgelösten Combat-Profils.
// Readiness und Startstadt-Entscheidung nutzen dieselbe Auswertung, damit sie
// nicht widersprechen können.
func (rt *Runtime) runMercenaryPreflight(mercenary world.Mercenary) (town.Reason, error) {
	profileID, err := rt.resolvedCombatProfileID()
	if err != nil {
		return "", fmt.Errorf("mercenary preflight: %w", err)
	}
	profileCfg, ok := rt.Config.Profiles[profileID]
	if !ok {
		return "", fmt.Errorf("mercenary preflight: profile %q unavailable", profileID)
	}
	enabled, rule := profileCfg.Resources.Mercenary.Resolve()
	// Build-required availability is independent from the optional in-run
	// potion policy. The Hammerdin may disable Merc potions, never the Merc gate.
	enabled = enabled || profileCfg.RequiresMercenary
	return town.EvaluateMercenaryPreflight(town.MercenaryPolicy{
		Enabled: enabled, ThresholdPercent: rule.UseBelowPercent,
	}, mercenary), nil
}

// isTerminalMercenaryFailure reports queue-terminal Merc reasons that must never
// enter a controlled retry or Save-and-Exit recovery path.
func isTerminalMercenaryFailure(reason string) bool {
	switch town.Reason(reason) {
	case town.ReasonMercenaryNotHired,
		town.ReasonMercenaryStateInvalid,
		town.ReasonMercenaryReviveInsufficientGold,
		town.ReasonMercenaryReviveVerifyTimeout,
		town.ReasonMercenaryHealVerifyTimeout,
		town.ReasonMercenaryHealStateInvalid,
		town.ReasonMercenaryReviveStateInvalid:
		return true
	default:
		return false
	}
}
