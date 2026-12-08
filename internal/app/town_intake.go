package app

import (
	"log/slog"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/loot"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// townIntakeMaxDistance bounds the Cain click from the town waypoint. Cain
	// steht neben der persönlichen Truhe, die der Startweg bereits anläuft.
	townIntakeMaxDistance   float64 = 15
	townIntakeNPCTimeout            = 8 * time.Second
	townIntakeDialogTimeout         = 8 * time.Second
	// townIntakeVerifyTimeout ist die begrenzte Wartezeit darauf, dass Cains
	// "Gegenstände identifizieren" den ganzen Bestand umschaltet.
	townIntakeVerifyTimeout = 3 * time.Second
	townIntakeCloseTimeout  = 3 * time.Second
)

type townIntakeStage string

const (
	townIntakeIdle     townIntakeStage = "idle"
	townIntakeNPC      townIntakeStage = "cain_click"
	townIntakeIdentify townIntakeStage = "cain_identify"
	townIntakeVerify   townIntakeStage = "verify_identified"
	townIntakeClose    townIntakeStage = "close_dialog"
	townIntakeDrop     townIntakeStage = "drop_trash"
	townIntakeDone     townIntakeStage = "done"
)

// townIntakeAdapter lässt Cain beim Spielstart in Kurast Docks das getragene
// Inventar identifizieren, sobald zu wenige Zellen frei sind, und legt danach
// nur die Items ab, die die Pickit-Regeln ausdrücklich als Verkauf einstufen.
//
// Der Ablauf ist bewusst linear und fail-closed: Jeder Schritt endet die
// Passage, wenn Cain, Dialog oder Inventar nicht bestätigt sind. Unbekannte
// Items ohne Regel bleiben liegen, damit kein wertvoller Fund verloren geht.
type townIntakeAdapter struct {
	log        *slog.Logger
	controller townPreparationController
	pathCfg    pathing.Config
	cfg        town.EntryIntakeConfig
	stashCfg   config.LootStashConfig
	filter     *loot.Filter
	drop       *loot.InventoryDrop

	stage   townIntakeStage
	stageAt time.Time
	// bound hält die vor der Identifikation unbekannten UnitIDs. Nur diese
	// Items werden nach Cains Antwort neu bewertet.
	bound   []uint32
	escSent bool
	npc     *town.NPCInteractor
	menu    *town.MenuSelector
}

func newTownIntakeAdapter(log *slog.Logger, controller townPreparationController, pathCfg pathing.Config, cfg town.EntryIntakeConfig, stashCfg config.LootStashConfig, filter *loot.Filter) (*townIntakeAdapter, error) {
	drop, err := loot.NewInventoryDrop(log, controller, loot.InventoryDropConfig{
		InventoryLeft:  stashCfg.InventoryLeft,
		InventoryTop:   stashCfg.InventoryTop,
		InventoryCellW: stashCfg.InventoryCellW,
		InventoryCellH: stashCfg.InventoryCellH,
	})
	if err != nil {
		return nil, err
	}
	return &townIntakeAdapter{
		log:        log.With("component", "app.town_intake"),
		controller: controller,
		pathCfg:    pathCfg,
		cfg:        cfg,
		stashCfg:   stashCfg,
		filter:     filter,
		drop:       drop,
		stage:      townIntakeIdle,
	}, nil
}

// Pending meldet die Startbedingung: Akt 3, zu wenige freie Zellen und
// mindestens ein noch unbekanntes Item im Inventar.
func (a *townIntakeAdapter) Pending(state world.State) bool {
	if a == nil || !a.cfg.Enabled || a.filter == nil {
		return false
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame || state.Area.ID != world.KurastDocks {
		return false
	}
	free, ok := a.filter.InventoryFreeSlots(state)
	if !ok || free >= a.cfg.EffectiveMaxFreeCells() {
		return false
	}
	for _, item := range state.InventoryItems() {
		if item.UnitID != 0 && !item.Identified {
			return true
		}
	}
	return false
}

// Tick treibt die Passage um einen Schritt. Das Ergebnis ist immer terminal
// gemeint, sobald Done gesetzt ist; die Task-Ebene startet danach den Stash.
func (a *townIntakeAdapter) Tick(state world.State) tasks.TownIntakeResult {
	if a == nil || a.controller == nil || a.drop == nil {
		return tasks.TownIntakeResult{Done: true, Reason: "town_intake_not_wired"}
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame {
		return tasks.TownIntakeResult{Done: true, Reason: "town_intake_state_invalid"}
	}
	if a.stage == townIntakeDone {
		return tasks.TownIntakeResult{Done: true}
	}
	now := state.At
	if now.IsZero() {
		now = time.Now()
	}
	if a.stageAt.IsZero() {
		a.stageAt = now
	}
	switch a.stage {
	case townIntakeNPC:
		return a.tickCainClick(state)
	case townIntakeIdentify:
		return a.tickCainIdentify(state)
	case townIntakeVerify:
		return a.tickVerify(state, now)
	case townIntakeClose:
		return a.tickCloseDialog(state, now)
	case townIntakeDrop:
		return a.tickDrop(state)
	default:
		return a.start(state)
	}
}

// Reset verwirft Pinning und Teilfortschritt ohne Eingabe zu senden.
func (a *townIntakeAdapter) Reset() {
	if a == nil {
		return
	}
	if a.npc != nil {
		a.npc.Reset()
	}
	if a.drop != nil {
		a.drop.Reset()
	}
	a.npc, a.menu = nil, nil
	a.bound = nil
	a.escSent = false
	a.stage = townIntakeIdle
	a.stageAt = time.Time{}
}

// start armt die Passage über den ersten Tick nach dem Stadt-Wegpunkt: Es
// merkt sich alle noch unbekannten UnitIDs und pinnt Cain.
func (a *townIntakeAdapter) start(state world.State) tasks.TownIntakeResult {
	bound := make([]uint32, 0, 4)
	for _, item := range state.InventoryItems() {
		if item.UnitID != 0 && !item.Identified {
			bound = append(bound, item.UnitID)
		}
	}
	if len(bound) == 0 {
		return a.end("town_intake_nothing_to_identify")
	}
	npc, ok := state.FindNPC(world.DeckardCain)
	if !ok {
		return a.end("town_intake_cain_not_found")
	}
	if world.Distance(state.Player.Position, npc.Position) > townIntakeMaxDistance {
		return a.end("town_intake_cain_too_far")
	}
	clickCfg := a.pathCfg.Click
	// Cain wird als Monster-Einheit gehovered; der Bodenanker der Spiralen
	// liegt sonst unter dem Sprite.
	clickCfg.AnchorOffsetTiles = 0
	clicker := pathing.NewEntityClicker(a.log, a.controller, a.pathCfg.Projector(), clickCfg)
	a.npc = town.NewNPCInteractor(townNPCClickerAdapter{clicker: clicker}, world.KurastDocks, world.DeckardCain, townIntakeMaxDistance, townIntakeNPCTimeout)
	a.menu = town.NewMenuSelector(a.controller, townIntakeDialogTimeout)
	a.bound = bound
	a.stage, a.stageAt = townIntakeNPC, time.Time{}
	a.log.Info("Startidentifikation gestartet", "items", len(bound), "free_threshold", a.cfg.EffectiveMaxFreeCells(), "area", state.Area.Name)
	return tasks.TownIntakeResult{}
}

func (a *townIntakeAdapter) tickCainClick(state world.State) tasks.TownIntakeResult {
	res := a.npc.Tick(state)
	switch res.Status {
	case town.InteractionComplete:
		a.stage, a.stageAt = townIntakeIdentify, time.Time{}
		return tasks.TownIntakeResult{}
	case town.InteractionFailed:
		return a.end("town_intake_" + res.Reason)
	default:
		return tasks.TownIntakeResult{}
	}
}

func (a *townIntakeAdapter) tickCainIdentify(state world.State) tasks.TownIntakeResult {
	res := a.menu.Tick(state)
	switch res.Status {
	case town.InteractionComplete:
		a.stage, a.stageAt = townIntakeVerify, time.Time{}
		return tasks.TownIntakeResult{}
	case town.InteractionFailed:
		a.closeDialog()
		return a.end("town_intake_" + res.Reason)
	default:
		return tasks.TownIntakeResult{}
	}
}

func (a *townIntakeAdapter) tickVerify(state world.State, now time.Time) tasks.TownIntakeResult {
	for _, unitID := range a.bound {
		item, ok := state.FindItemByUnitID(unitID)
		if !ok || item.Location != world.ItemLocationInventory || item.Identified {
			continue
		}
		if now.Sub(a.stageAt) < townIntakeVerifyTimeout {
			return tasks.TownIntakeResult{}
		}
		// Cain hat nicht den ganzen Bestand umgeschaltet. Die Passage endet,
		// damit kein Item auf einer veralteten Bewertung abgelegt wird.
		a.closeDialog()
		return a.end("town_intake_verify_timeout")
	}
	a.stage, a.stageAt = townIntakeClose, time.Time{}
	return tasks.TownIntakeResult{}
}

func (a *townIntakeAdapter) tickCloseDialog(state world.State, now time.Time) tasks.TownIntakeResult {
	if !state.UI.NPCInteractOpen && !state.UI.NPCShopOpen {
		return a.armDrop(state)
	}
	if now.Sub(a.stageAt) >= townIntakeCloseTimeout {
		return a.end("town_intake_dialog_close_timeout")
	}
	if !a.escSent {
		if err := a.controller.PressKey("esc"); err != nil {
			return a.end("town_intake_dialog_close_failed")
		}
		a.escSent = true
	}
	return tasks.TownIntakeResult{}
}

// armDrop bewertet nach der Identifikation neu. Nur ein ausdrückliches
// Verkaufs-Urteil verwirft ein Item; Keep-Treffer und Items ohne Regel bleiben
// im Inventar und laufen in die normale Einlagerung.
func (a *townIntakeAdapter) armDrop(state world.State) tasks.TownIntakeResult {
	trash := make([]uint32, 0, len(a.bound))
	for _, unitID := range a.bound {
		item, ok := state.FindItemByUnitID(unitID)
		if !ok || item.Location != world.ItemLocationInventory || !item.Identified {
			continue
		}
		result := a.filter.Evaluate(item)
		if result.Matched && result.Action == loot.ActionSell {
			trash = append(trash, unitID)
		}
	}
	if len(trash) == 0 {
		return a.end("")
	}
	if err := a.drop.Drop(trash); err != nil {
		a.log.Warn("Startidentifikation konnte das Ablegen nicht starten", "error", err)
		return a.end("town_intake_drop_failed")
	}
	a.log.Info("Startidentifikation legt Verkaufsware ab", "items", len(trash))
	a.stage, a.stageAt = townIntakeDrop, time.Time{}
	return tasks.TownIntakeResult{}
}

func (a *townIntakeAdapter) tickDrop(state world.State) tasks.TownIntakeResult {
	res := a.drop.Tick(state, state.At)
	if !res.Done {
		return tasks.TownIntakeResult{}
	}
	a.log.Info("Startidentifikation abgeschlossen", "dropped", res.Dropped, "identified", len(a.bound))
	return a.end(res.Reason)
}

func (a *townIntakeAdapter) closeDialog() {
	if a == nil || a.controller == nil {
		return
	}
	if err := a.controller.PressKey("esc"); err != nil {
		a.log.Warn("Cain-Dialog konnte nicht geschlossen werden", "error", err)
	}
}

// end beendet die Passage. Ein leerer Grund ist der normale Abschluss; jeder
// andere Grund wird als Warnung protokolliert und blockiert den Lauf nicht.
func (a *townIntakeAdapter) end(reason string) tasks.TownIntakeResult {
	a.stage, a.stageAt = townIntakeDone, time.Time{}
	if reason != "" {
		a.log.Warn("Startidentifikation übersprungen", "reason", reason)
	}
	return tasks.TownIntakeResult{Done: true, Reason: reason}
}
