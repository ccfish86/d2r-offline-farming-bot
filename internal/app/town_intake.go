package app

import (
	"log/slog"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/loot"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/pathing"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/telemetry"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/town"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	// townIntakeMaxDistance begrenzt den Cain-Klick. Der Stadt-Wegpunkt liegt in
	// Kurast Docks weiter entfernt; außerhalb dieser Distanz läuft die Passage
	// per Force Move zu Cain, statt den Klick ohne Hover abzusetzen.
	townIntakeMaxDistance   float64 = 15
	townIntakeNPCTimeout            = 8 * time.Second
	townIntakeDialogTimeout         = 8 * time.Second
	// townIntakeVerifyTimeout ist die begrenzte Wartezeit darauf, dass Cains
	// "Gegenstände identifizieren" den ganzen Bestand umschaltet.
	townIntakeVerifyTimeout = 3 * time.Second
	townIntakeCloseTimeout  = 3 * time.Second
	// townIntakeVendorMaxDistance begrenzt den Händlerklick. Ormus steht in
	// Kurast Docks nicht zwingend neben dem Stadt-Wegpunkt; außerhalb dieser
	// Distanz läuft die Passage zu ihm und endet erst danach fail-closed.
	townIntakeVendorMaxDistance float64 = 15
	townIntakeShopTimeout               = 8 * time.Second
	// townIntakeApproachTimeout begrenzt den Force-Move-Weg zu einem NPC außerhalb
	// der Klickdistanz. In Kurast Docks liegt der Stadt-Wegpunkt rund 20 Kacheln
	// vom Lagerplatz entfernt, an dem Cain steht.
	townIntakeApproachTimeout = 10 * time.Second
)

type townIntakeStage string

const (
	townIntakeIdle        townIntakeStage = "idle"
	townIntakeWalk        townIntakeStage = "npc_approach"
	townIntakeNPC         townIntakeStage = "cain_click"
	townIntakeIdentify    townIntakeStage = "cain_identify"
	townIntakeVerify      townIntakeStage = "verify_identified"
	townIntakeClose       townIntakeStage = "close_dialog"
	townIntakeVendor      townIntakeStage = "vendor_click"
	townIntakeShop        townIntakeStage = "vendor_open"
	townIntakeSell        townIntakeStage = "vendor_sell"
	townIntakeVendorClose townIntakeStage = "vendor_close"
	townIntakeDrop        townIntakeStage = "drop_trash"
	townIntakeDone        townIntakeStage = "done"
)

// townIntakeWalking hält den Force-Move-Weg zu einem NPC, der außerhalb der
// Klickdistanz steht. Der Wegpunkt in Kurast Docks liegt rund 20 Kacheln vom
// Lagerplatz entfernt, an dem Cain steht; ohne eigenen Weg endet die Passage
// sofort mit `town_intake_cain_too_far`.
type townIntakeWalking struct {
	vendor bool
	// npcID ist die zuletzt gesehene NPC-Variante. 0 bedeutet: Der Weg folgt
	// ausschließlich der gemerkten Cache-Kachel, weil die Enumeration den NPC
	// noch nicht liefert. Erst ein einmal gesehener NPC darf den Weg
	// fail-closed beenden, wenn er wieder verschwindet.
	npcID      uint32
	target     world.Position
	startedAt  time.Time
	lastMoveAt time.Time
	progressAt time.Time
	lastPos    world.Position
}

// townIntakeAdapter lässt Cain beim Spielstart in Kurast Docks das getragene
// Inventar identifizieren, sobald zu wenige Zellen frei sind, verkauft danach
// die ausdrücklichen Verkaufs-Treffer beim Akt-3-Händler und legt als letzten
// Ausweg ab, was nicht verkauft werden konnte. Das Einlagern der bestätigten
// Keep-Treffer übernimmt die Task-Ebene über den regulären Stash-Schritt.
//
// Der Ablauf ist bewusst linear und fail-closed: Jeder Schritt endet die
// Passage, wenn Cain, Dialog, Händler oder Inventar nicht bestätigt sind.
// Stehen Cain oder Ormus außerhalb der Klickdistanz, läuft die Passage vorher
// per Force Move zu ihnen; der Weg ist zeitlich und auf Fortschritt begrenzt.
// Unbekannte Items ohne Regel bleiben liegen, damit kein wertvoller Fund
// verloren geht. Gesperrte Zellen werden weder verkauft noch abgelegt.
type townIntakeAdapter struct {
	log        *slog.Logger
	controller townPreparationController
	pathCfg    pathing.Config
	cfg        town.EntryIntakeConfig
	stashCfg   config.LootStashConfig
	filter     *loot.Filter
	drop       *loot.InventoryDrop
	items      *townItemServiceInput
	// cache merkt sich NPC-Kacheln je Karten-Seed. Er ersetzt keine
	// Enumeration: Er liefert nur das Ziel des Force-Move-Wegs, solange der
	// NPC im Snapshot noch nicht aufgetaucht ist.
	cache *MapCacheStore
	// telemetry schreibt Verkauf und Ablegen in die Lauf-Statistik. Ein
	// fehlender Sink deaktiviert nur die Zähler, nie die Passage.
	telemetry town.ExecutorTelemetry

	stage   townIntakeStage
	stageAt time.Time
	// bound hält die vor der Identifikation unbekannten UnitIDs. Nur diese
	// Items werden nach Cains Antwort neu bewertet.
	bound   []uint32
	escSent bool
	// walk hält den laufenden Force-Move-Weg zu Cain oder Ormus, solange der
	// Charakter außerhalb der Klickdistanz steht.
	walk *townIntakeWalking
	// cainLookup und vendorLookup markieren einen Weg, der ausschließlich aus
	// dem Cache stammt. Trifft der Charakter dort keinen NPC an, endet die
	// Passage fail-closed, statt erneut zur selben Kachel zu laufen.
	cainLookup   bool
	vendorLookup bool
	npc          *town.NPCInteractor
	menu         *town.MenuSelector
	// shop öffnet den Händlerdialog, sellQueue hält die gepinnten UnitIDs und
	// sellExec verifiziert genau einen Verkauf über die Memory-Snapshots.
	shop      *town.ShopOpener
	sellQueue []uint32
	sellIndex int
	sellExec  *town.ItemServiceExecutor
	// sellItem und sellPolicy pinnen das laufende Verkaufsstück samt der
	// Pickit-Bewertung, die den Verkauf freigegeben hat. Erst der bestätigte
	// Inventar-Austritt wird zum Telemetrie-Ereignis.
	sellItem   world.Item
	sellPolicy loot.PickitResult
	sold       int
	// dropItems hält die vor dem Ablegen gepinnten Stücke. Nach dem Ablegen
	// zählt jede UnitID, die das Inventar verlassen hat, als verworfen.
	dropItems []world.Item
	// pendingReason merkt sich einen Händler-Fehlschlag, damit das abschließende
	// Ablegen die Passage trotzdem mit dem ursprünglichen Grund beendet.
	pendingReason string
}

func newTownIntakeAdapter(log *slog.Logger, controller townPreparationController, pathCfg pathing.Config, cfg town.EntryIntakeConfig, stashCfg config.LootStashConfig, filter *loot.Filter, cache *MapCacheStore, telemetry town.ExecutorTelemetry) (*townIntakeAdapter, error) {
	geometry := inventoryGeometrySet(stashCfg)
	drop, err := loot.NewInventoryDrop(log, controller, loot.InventoryDropConfig{Geometry: geometry})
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
		items:      &townItemServiceInput{controller: controller, geometry: geometry},
		cache:      cache,
		telemetry:  telemetry,
		stage:      townIntakeIdle,
	}, nil
}

// Pending meldet die Startbedingung: Akt 3, zu wenige freie Zellen und
// mindestens ein Stück, das die Passage verarbeiten kann — ein noch unbekanntes
// Item (Identifikationskette) oder ein bereits identifiziertes Stück, das
// verkauft oder eingelagert werden kann.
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
	// Ein volles Inventar aus bereits identifizierten Stücken darf die Passage
	// nicht blockieren: Verkaufstreffer übernimmt der Akt-3-Händler, bestätigte
	// Keep-Treffer die Einlagerung der Task-Ebene.
	return len(a.processableItems(state)) > 0
}

// Tick treibt die Passage um einen Schritt. Das Ergebnis ist immer terminal
// gemeint, sobald Done gesetzt ist; die Task-Ebene startet danach den Stash.
func (a *townIntakeAdapter) Tick(state world.State) tasks.TownIntakeResult {
	if a == nil || a.controller == nil || a.drop == nil || a.items == nil {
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
	if a.cache != nil && state.Area.ID == world.KurastDocks {
		// Nur diese Passage sieht Cain und Ormus in der Stadt; der Cache lernt
		// ihre Kachel für Läufe, in denen die Enumeration sie nicht liefert.
		a.cache.LearnAnchors(state)
	}
	switch a.stage {
	case townIntakeWalk:
		return a.tickWalk(state, now)
	case townIntakeNPC:
		return a.tickCainClick(state)
	case townIntakeIdentify:
		return a.tickCainIdentify(state)
	case townIntakeVerify:
		return a.tickVerify(state, now)
	case townIntakeClose:
		return a.tickCloseDialog(state, now)
	case townIntakeVendor:
		return a.tickVendorClick(state)
	case townIntakeShop:
		return a.tickVendorShop(state)
	case townIntakeSell:
		return a.tickVendorSell(state)
	case townIntakeVendorClose:
		return a.tickVendorClose(state, now)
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
	a.npc, a.menu, a.shop, a.sellExec = nil, nil, nil, nil
	a.bound = nil
	a.walk = nil
	a.cainLookup, a.vendorLookup = false, false
	a.sellQueue, a.sellIndex, a.sold = nil, 0, 0
	a.sellItem, a.sellPolicy = world.Item{}, loot.PickitResult{}
	a.dropItems = nil
	a.pendingReason = ""
	a.escSent = false
	a.stage = townIntakeIdle
	a.stageAt = time.Time{}
}

// start armt die Passage über den ersten Tick nach dem Stadt-Wegpunkt: Es
// merkt sich alle noch unbekannten UnitIDs und pinnt Cain. Ohne unbekanntes
// Stück springt die Passage direkt zum Händler.
func (a *townIntakeAdapter) start(state world.State) tasks.TownIntakeResult {
	bound := make([]uint32, 0, 4)
	for _, item := range state.InventoryItems() {
		if item.UnitID != 0 && !item.Identified {
			bound = append(bound, item.UnitID)
		}
	}
	if len(bound) == 0 {
		return a.armVendor(state)
	}
	a.bound = bound
	npc, ok := state.FindCain()
	if !ok {
		if a.cainLookup {
			// Der Weg folgte einer gemerkten Kachel; dort steht jetzt kein Cain.
			return a.end("town_intake_cain_not_found")
		}
		position, remembered := a.rememberedNPC(state, world.CainAct3)
		if !remembered {
			return a.end("town_intake_cain_not_found")
		}
		a.cainLookup = true
		return a.beginWalk(state, position, 0, false)
	}
	if world.Distance(state.Player.Position, npc.Position) > townIntakeMaxDistance {
		// Der Stadt-Wegpunkt liegt weiter als die Klickdistanz von Cain entfernt.
		// Ohne eigenen Weg würde die Passage hier mit `cain_too_far` enden.
		return a.beginWalk(state, npc.Position, npc.NPCID, false)
	}
	clickCfg := a.pathCfg.Click
	// Cain wird als Monster-Einheit gehovered; der Bodenanker der Spiralen
	// liegt sonst unter dem Sprite.
	clickCfg.AnchorOffsetTiles = 0
	clicker := pathing.NewEntityClicker(a.log, a.controller, a.pathCfg.Projector(), clickCfg)
	// Jede Stadt spawnt eine eigene Cain-Variante; der Interaktor prüft den
	// Hover gegen genau die gefundene Variante statt gegen `cain5`.
	a.npc = town.NewNPCInteractor(townNPCClickerAdapter{clicker: clicker}, world.KurastDocks, npc.NPCID, townIntakeMaxDistance, townIntakeNPCTimeout)
	a.menu = town.NewMenuSelector(a.controller, townIntakeDialogTimeout)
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
		return a.armVendor(state)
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

// armVendor bewertet den Bestand neu und öffnet den Akt-3-Händler, sobald
// mindestens ein ausdrücklicher Verkaufstreffer wartet. Ohne Händler in
// Reichweite bleibt das Ablegen der letzte Ausweg.
func (a *townIntakeAdapter) armVendor(state world.State) tasks.TownIntakeResult {
	queue := a.sellCandidates(state)
	if len(queue) == 0 {
		return a.armDrop(state)
	}
	npc, ok := state.FindNPC(world.Ormus)
	if !ok {
		if a.vendorLookup {
			// Der Weg folgte einer gemerkten Kachel; dort steht jetzt kein Ormus.
			return a.vendorFailed("town_intake_vendor_not_found")
		}
		position, remembered := a.rememberedNPC(state, world.Ormus)
		if !remembered {
			return a.vendorFailed("town_intake_vendor_not_found")
		}
		a.vendorLookup = true
		return a.beginWalk(state, position, 0, true)
	}
	if world.Distance(state.Player.Position, npc.Position) > townIntakeVendorMaxDistance {
		// Ormus steht in Kurast Docks nicht am Wegpunkt; der Weg gehört zur
		// Passage und endet fail-closed über [townIntakeAdapter.walkFailed].
		return a.beginWalk(state, npc.Position, npc.NPCID, true)
	}
	clickCfg := a.pathCfg.Click
	// Ormus wird wie Cain als Monster-Einheit gehovered.
	clickCfg.AnchorOffsetTiles = 0
	clicker := pathing.NewEntityClicker(a.log, a.controller, a.pathCfg.Projector(), clickCfg)
	a.npc = town.NewNPCInteractor(townNPCClickerAdapter{clicker: clicker}, world.KurastDocks, world.Ormus, townIntakeVendorMaxDistance, townIntakeNPCTimeout)
	a.shop = town.NewShopOpener(a.controller, townIntakeShopTimeout)
	a.sellQueue, a.sellIndex, a.sellExec, a.sold = queue, 0, nil, 0
	a.escSent = false
	a.stage, a.stageAt = townIntakeVendor, time.Time{}
	a.log.Info("Akt-3-Händler wird geöffnet", "vendor", world.LookupNPCName(world.Ormus), "items", len(queue))
	return tasks.TownIntakeResult{}
}

// rememberedNPC liefert die gemerkte Kachel eines Stadt-NPCs, sofern ein
// Karten-Cache angeschlossen ist. Ohne Cache bleibt die Passage unverändert.
func (a *townIntakeAdapter) rememberedNPC(state world.State, npcID uint32) (world.Position, bool) {
	if a.cache == nil {
		return world.Position{}, false
	}
	return a.cache.RememberedNPC(state, npcID)
}

// beginWalk startet den Force-Move-Weg zu einem NPC außerhalb der Klickdistanz.
// npcID ist 0, wenn nur die gemerkte Cache-Kachel bekannt ist.
func (a *townIntakeAdapter) beginWalk(state world.State, target world.Position, npcID uint32, vendor bool) tasks.TownIntakeResult {
	now := state.At
	if now.IsZero() {
		now = time.Now()
	}
	a.walk = &townIntakeWalking{
		vendor:     vendor,
		npcID:      npcID,
		target:     target,
		startedAt:  now,
		progressAt: now,
		lastPos:    state.Player.Position,
	}
	a.stage, a.stageAt = townIntakeWalk, now
	a.log.Info("Startidentifikation läuft zum NPC",
		"vendor", vendor,
		"npc", world.LookupNPCName(npcID),
		"cached", npcID == 0,
		"distance", world.Distance(state.Player.Position, target),
		"player_x", state.Player.Position.X,
		"player_y", state.Player.Position.Y,
	)
	return tasks.TownIntakeResult{}
}

// tickWalk bewegt den Charakter per Force Move zum gepinnten NPC. Der Weg endet
// entweder in Klickdistanz (dann übernimmt der reguläre Klickpfad), nach
// [townIntakeApproachTimeout] oder festgefahren.
func (a *townIntakeAdapter) tickWalk(state world.State, now time.Time) tasks.TownIntakeResult {
	walk := a.walk
	if walk == nil {
		a.stage = townIntakeIdle
		return a.start(state)
	}
	if state.Area.ID != world.KurastDocks {
		// Ein Gebietswechsel beendet den Weg, statt in einer anderen Karte
		// weiterzulaufen.
		return a.end("town_intake_area_changed")
	}
	var npc world.Monster
	var ok bool
	if walk.vendor {
		npc, ok = state.FindNPC(world.Ormus)
	} else {
		npc, ok = state.FindCain()
	}
	if ok {
		walk.target = npc.Position
		walk.npcID = npc.NPCID
	} else if walk.npcID != 0 {
		// Der NPC war schon einmal sichtbar und ist wieder verschwunden.
		if walk.vendor {
			return a.vendorFailed("town_intake_vendor_not_found")
		}
		return a.end("town_intake_cain_not_found")
	}
	// Ohne Enumeration bleibt die gemerkte Kachel das Ziel; am Ziel entscheidet
	// `start`/`armVendor` erneut und endet dort fail-closed.
	limit := townIntakeMaxDistance
	if walk.vendor {
		limit = townIntakeVendorMaxDistance
	}
	if world.Distance(state.Player.Position, walk.target) <= limit {
		a.walk = nil
		a.stage = townIntakeIdle
		if walk.vendor {
			return a.armVendor(state)
		}
		return a.start(state)
	}
	if now.Sub(walk.startedAt) >= townIntakeApproachTimeout {
		return a.walkFailed(walk, "timeout")
	}
	if world.Distance(walk.lastPos, state.Player.Position) >= 1 {
		walk.lastPos, walk.progressAt = state.Player.Position, now
	}
	if now.Sub(walk.progressAt) >= a.pathCfg.TownWalk.StuckTimeout {
		return a.walkFailed(walk, "stuck")
	}
	if !walk.lastMoveAt.IsZero() && now.Sub(walk.lastMoveAt) < a.pathCfg.TownWalk.MoveInterval {
		return tasks.TownIntakeResult{}
	}
	return a.forceMoveToNPC(state, now, walk)
}

// forceMoveToNPC sendet genau einen Force-Move-Schritt zum NPC-Ziel.
func (a *townIntakeAdapter) forceMoveToNPC(state world.State, now time.Time, walk *townIntakeWalking) tasks.TownIntakeResult {
	win, ok := a.controller.Window()
	if !ok {
		return a.walkFailed(walk, "window_missing")
	}
	clientX, clientY, ok := a.pathCfg.Projector().Project(state.Player.Position, walk.target, win)
	if !ok {
		return a.walkFailed(walk, "projection_failed")
	}
	if err := a.controller.MoveTo(clientX, clientY); err != nil {
		a.log.Warn("Startidentifikation konnte den Weg nicht setzen", "error", err)
		return a.walkFailed(walk, "move_failed")
	}
	if err := a.controller.PressKey(a.pathCfg.TownWalk.ForceMoveKey); err != nil {
		a.log.Warn("Startidentifikation konnte Force Move nicht auslösen", "error", err)
		return a.walkFailed(walk, "force_move_failed")
	}
	walk.lastMoveAt = now
	a.log.Debug("Startidentifikation Wegschritt",
		"vendor", walk.vendor,
		"player_x", state.Player.Position.X,
		"player_y", state.Player.Position.Y,
		"target_x", walk.target.X,
		"target_y", walk.target.Y,
		"client_x", clientX,
		"client_y", clientY,
	)
	return tasks.TownIntakeResult{}
}

// walkFailed beendet den Weg fail-closed. Beim Händler bleibt es bei der
// bestehenden Semantik: Die Verkaufsware läuft in das Ablegen.
func (a *townIntakeAdapter) walkFailed(walk *townIntakeWalking, suffix string) tasks.TownIntakeResult {
	a.walk = nil
	if walk.vendor {
		return a.vendorFailed("town_intake_vendor_approach_" + suffix)
	}
	return a.end("town_intake_cain_approach_" + suffix)
}

func (a *townIntakeAdapter) tickVendorClick(state world.State) tasks.TownIntakeResult {
	res := a.npc.Tick(state)
	switch res.Status {
	case town.InteractionComplete:
		a.stage, a.stageAt = townIntakeShop, time.Time{}
		return tasks.TownIntakeResult{}
	case town.InteractionFailed:
		return a.vendorFailed("town_intake_" + res.Reason)
	default:
		return tasks.TownIntakeResult{}
	}
}

func (a *townIntakeAdapter) tickVendorShop(state world.State) tasks.TownIntakeResult {
	res := a.shop.Tick(state)
	switch res.Status {
	case town.InteractionComplete:
		a.stage, a.stageAt = townIntakeSell, time.Time{}
		return tasks.TownIntakeResult{}
	case town.InteractionFailed:
		return a.vendorFailed("town_intake_" + res.Reason)
	default:
		return tasks.TownIntakeResult{}
	}
}

// tickVendorSell verkauft höchstens ein Stück pro Tick. Vor jeder Eingabe
// entscheidet die Pickit-Kette erneut: Ein Stück, das nach der Identifikation
// zum Keep wird, wird nicht verkauft. Der Verkauf gilt erst als abgeschlossen,
// wenn ein kohärenter Snapshot beweist, dass die gepinnte UnitID das Inventar
// verlassen hat.
func (a *townIntakeAdapter) tickVendorSell(state world.State) tasks.TownIntakeResult {
	if !state.UI.NPCShopOpen {
		return a.vendorFailed("town_intake_shop_not_open")
	}
	if a.sellExec == nil {
		if a.sellIndex >= len(a.sellQueue) {
			a.log.Info("Akt-3-Händler hat die Verkaufsware übernommen", "sold", a.sold)
			a.escSent = false
			a.stage, a.stageAt = townIntakeVendorClose, time.Time{}
			return tasks.TownIntakeResult{}
		}
		unitID := a.sellQueue[a.sellIndex]
		item, ok := state.FindItemByUnitID(unitID)
		if !ok || item.Location != world.ItemLocationInventory || !item.Identified || !a.filter.StashEligible(item) {
			a.sellIndex++
			return tasks.TownIntakeResult{}
		}
		result := a.filter.Evaluate(item)
		if !result.Matched || result.Action != loot.ActionSell {
			a.log.Info("Verkauf vor der Eingabe widerrufen", "unit_id", unitID, "code", item.Code, "matched", result.Matched, "action", result.Action, "profile_id", result.ProfileID, "rule_id", result.RuleID)
			a.sellIndex++
			return tasks.TownIntakeResult{}
		}
		executor, err := town.NewItemServiceExecutor(a.items, town.ItemServiceOrder{
			Kind: town.ItemServiceSell, UnitID: unitID, Code: item.Code, Name: item.Name, Quality: item.Quality,
			IdentityKind: item.IdentityKind, IdentityKey: item.IdentityKey, IdentityValid: item.IdentityValid,
		}, townRestockVerifyTicks)
		if err != nil {
			a.log.Error("Akt-3-Verkauf konnte nicht vorbereitet werden", "unit_id", unitID, "error", err)
			return a.vendorFailed("town_intake_sell_executor_invalid")
		}
		a.sellItem, a.sellPolicy = item, result
		a.sellExec = executor
	}
	a.items.bind(state)
	res := a.sellExec.Tick(state)
	switch res.Status {
	case town.InteractionComplete:
		a.sold++
		a.emitSoldItem()
		a.sellIndex++
		a.sellExec = nil
		a.sellItem, a.sellPolicy = world.Item{}, loot.PickitResult{}
		return tasks.TownIntakeResult{}
	case town.InteractionFailed:
		return a.vendorFailed("town_intake_" + res.Reason)
	default:
		return tasks.TownIntakeResult{}
	}
}

// vendorFailed bricht den Händlerweg ab, schließt ein eventuell offenes
// Händlerfenster und überlässt die verbliebene Verkaufsware dem Ablegen.
func (a *townIntakeAdapter) vendorFailed(reason string) tasks.TownIntakeResult {
	a.log.Warn("Akt-3-Händler nicht nutzbar", "reason", reason)
	a.pendingReason = reason
	if a.npc != nil {
		a.npc.Reset()
	}
	a.npc, a.shop, a.sellExec, a.sellQueue = nil, nil, nil, nil
	a.escSent = false
	a.stage, a.stageAt = townIntakeVendorClose, time.Time{}
	return tasks.TownIntakeResult{}
}

func (a *townIntakeAdapter) tickVendorClose(state world.State, now time.Time) tasks.TownIntakeResult {
	if !state.UI.NPCShopOpen && !state.UI.NPCInteractOpen {
		return a.armDrop(state)
	}
	if now.Sub(a.stageAt) >= townIntakeCloseTimeout {
		return a.end("town_intake_vendor_close_timeout")
	}
	if !a.escSent {
		if err := a.controller.PressKey("esc"); err != nil {
			return a.end("town_intake_vendor_close_failed")
		}
		a.escSent = true
	}
	return tasks.TownIntakeResult{}
}

// armDrop ist der letzte Ausweg der Passage: Was nach dem Händler noch als
// ausdrücklicher Verkaufstreffer im Inventar liegt, wird abgelegt. Keep-Treffer
// und Items ohne Regel bleiben im Inventar und laufen in die normale
// Einlagerung.
func (a *townIntakeAdapter) armDrop(state world.State) tasks.TownIntakeResult {
	trash := a.sellCandidates(state)
	if len(trash) == 0 {
		return a.end(a.pendingReason)
	}
	if err := a.drop.Drop(trash); err != nil {
		a.log.Warn("Startidentifikation konnte das Ablegen nicht starten", "error", err)
		return a.end("town_intake_drop_failed")
	}
	a.dropItems = a.dropItems[:0]
	for _, unitID := range trash {
		if item, ok := state.FindItemByUnitID(unitID); ok {
			a.dropItems = append(a.dropItems, item)
		}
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
	dropped := a.emitDroppedItems(state)
	a.log.Info("Startidentifikation abgeschlossen", "identified", len(a.bound), "kept", a.countKept(state), "sold", a.sold, "dropped", dropped)
	reason := res.Reason
	if reason == "" {
		reason = a.pendingReason
	}
	return a.end(reason)
}

// emitSoldItem protokolliert genau den Verkauf, dessen Inventar-Austritt der
// Executor bestätigt hat. Die Pickit-Kontextfelder stammen aus der Bewertung,
// die den Verkauf freigegeben hat; der Verkauf wird beim Händler abgebrochen,
// sobald die Neubewertung nicht mehr `sell` ergibt.
func (a *townIntakeAdapter) emitSoldItem() {
	item, policy := a.sellItem, a.sellPolicy
	if item.UnitID == 0 {
		return
	}
	a.emitTown(town.ExecutorEvent{
		Event: string(telemetry.SellSuccess), VendorUnitID: item.UnitID,
		Code: item.Code, Name: item.Name, Quality: item.Quality,
		IdentityKind: item.IdentityKind, IdentityKey: item.IdentityKey, IdentityValid: item.IdentityValid,
		ProfileID: policy.ProfileID, RuleID: policy.RuleID, PickitAction: string(policy.Action),
		ProfileRevision: policy.ProfileRevision, AssignmentRevision: policy.AssignmentRevision,
	})
}

// emitDroppedItems protokolliert jedes gepinnte Stück, das nach dem Ablegen
// nicht mehr im Inventar liegt, und liefert die bestätigte Anzahl. Ein
// fehlgeschlagenes Ablegen zählt nicht als verworfen.
func (a *townIntakeAdapter) emitDroppedItems(state world.State) int {
	dropped := 0
	for _, item := range a.dropItems {
		if current, ok := state.FindItemByUnitID(item.UnitID); ok && current.Location == world.ItemLocationInventory {
			continue
		}
		dropped++
		a.emitTown(town.ExecutorEvent{
			Event: string(telemetry.ItemDropped), VendorUnitID: item.UnitID,
			Code: item.Code, Name: item.Name, Quality: item.Quality,
			IdentityKind: item.IdentityKind, IdentityKey: item.IdentityKey, IdentityValid: item.IdentityValid,
		})
	}
	return dropped
}

// countKept zählt bestätigte Keep-Treffer, die nach der Passage im Inventar
// bleiben und in die reguläre Einlagerung laufen.
func (a *townIntakeAdapter) countKept(state world.State) int {
	kept := 0
	for _, item := range state.InventoryItems() {
		if item.UnitID == 0 || !item.Identified || !a.filter.StashEligible(item) {
			continue
		}
		if result := a.filter.Evaluate(item); result.Matched && result.Action == loot.ActionKeep {
			kept++
		}
	}
	return kept
}

// emitTown schreibt genau ein Statistik-Ereignis in den laufenden Recorder.
// Ein fehlender oder fehlschlagender Sink beendet die Passage nicht: Die
// Aktionen sind bereits bestätigt, die Zähler sind reine Beobachtung.
func (a *townIntakeAdapter) emitTown(event town.ExecutorEvent) {
	if a.telemetry == nil {
		return
	}
	if err := a.telemetry.EmitTown(event); err != nil {
		a.log.Warn("Startidentifikation konnte das Ereignis nicht protokollieren", "event", event.Event, "error", err)
	}
}

// sellCandidates liefert die UnitIDs, die der Händler kaufen soll: bereits
// identifizierte, ungeschützte Inventarstücke mit einem ausdrücklichen
// Pickit-Verkaufstreffer.
func (a *townIntakeAdapter) sellCandidates(state world.State) []uint32 {
	out := make([]uint32, 0, 4)
	for _, item := range state.InventoryItems() {
		if item.UnitID == 0 || !item.Identified || !a.filter.StashEligible(item) {
			continue
		}
		result := a.filter.Evaluate(item)
		if result.Matched && result.Action == loot.ActionSell {
			out = append(out, item.UnitID)
		}
	}
	return out
}

// processableItems liefert die bereits identifizierten, ungeschützten
// Inventarstücke, die die Pickit-Kette eindeutig als Verkauf oder als
// einlagerbaren Keep einstuft.
func (a *townIntakeAdapter) processableItems(state world.State) []uint32 {
	out := make([]uint32, 0, 4)
	for _, item := range state.InventoryItems() {
		if item.UnitID == 0 || !item.Identified || !a.filter.StashEligible(item) {
			continue
		}
		result := a.filter.Evaluate(item)
		if !result.Matched {
			continue
		}
		if result.Action == loot.ActionSell || (result.Action == loot.ActionKeep && !loot.RequiresIdentificationForKeep(item)) {
			out = append(out, item.UnitID)
		}
	}
	return out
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
