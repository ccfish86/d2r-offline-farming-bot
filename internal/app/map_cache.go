package app

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
	"gopkg.in/yaml.v3"
)

const (
	// mapCacheSchemaVersion steuert das Dateiformat der Karten-Cache-Datei.
	// Version 4 verwirft Sweep-Anker aus älteren Schemata: Bis Version 3 wurde
	// jede Truhe der Supertruhen-Klassen gemerkt, also auch gewöhnliche
	// Hüttentruhen ohne Gestell-Nachbarschaft und doppelt gelesene Klassen.
	// Der Sweep flog sie danach einzeln an und die Route wanderte mit jedem
	// Lauf weiter. Seit Version 4 bilden nur freigegebene Supertruhen und
	// Lagerfeuer Anker. Anchors und Tour aus den Schemata 1 und 2 verwirft das
	// Laden vollständig, weil die erste Fahrt dort nach dem ersten sichtbaren
	// Camp abbrechen konnte.
	mapCacheSchemaVersion = 4
	// mapCacheDedupTiles hält wiederholte Beobachtungen desselben Ankers
	// zusammen. Der Sweep landet einige Kacheln neben dem Ziel; kleinere
	// Abstände würden denselben Anker doppelt anfliegen.
	mapCacheDedupTiles float64 = 8
	// mapCacheLayoutToleranceTiles ist die erlaubte Koordinatenabweichung des
	// Wegpunkt-Ankers. Der Seed bindet die Karte; diese Prüfung fängt nur ein
	// neu erzeugtes Layout unter derselben Seed-Kennung ab.
	mapCacheLayoutToleranceTiles float64 = 4
	// mapCacheMaxChestAnchors begrenzt die Truhen-Anker je Kartenbindung. Der
	// Anker ist nur der Anflugpunkt: Geöffnet wird jede Truhe, die beim Laden
	// des Raums sichtbar ist. Ohne Grenze wächst der Satz mit jedem Lauf weiter
	// (mehr Anker -> weiterer Flug -> mehr geladene Räume -> mehr gefundene
	// Truhen der Klasse 183), und `chest_sweep` läuft ins Zeitlimit. Zwei Camps
	// mit je zwei Hütten brauchen deutlich weniger als acht Anflugpunkte.
	mapCacheMaxChestAnchors = 8
)

// MapCachePoint ist eine gemerkte Kachel in Weltkoordinaten.
type MapCachePoint struct {
	X uint32 `yaml:"x"`
	Y uint32 `yaml:"y"`
}

// MapCacheAnchor ist eine gemerkte Position mit Herkunft. Der Cache speichert
// bewusst keine UnitID: Sie wechselt mit jedem Area-Reload, die Kachel nicht.
type MapCacheAnchor struct {
	Kind     string `yaml:"kind"`
	ObjectID uint32 `yaml:"object_id,omitempty"`
	X        uint32 `yaml:"x"`
	Y        uint32 `yaml:"y"`
}

// MapCacheMap bündelt die Anker einer Kartenbindung. Der Schlüssel ist
// Charakter, Schwierigkeit, Spielversion, Karten-Seed und Area: Ein neuer Seed
// macht gemerkte Koordinaten ungültig und erzwingt eine neue Erkundung.
// LayoutAnchors verschärft die Bindung gegen ein neu erzeugtes Layout, Tour
// hält die zuletzt günstigste Reihenfolge der Anker.
type MapCacheMap struct {
	Character     string           `yaml:"character"`
	Difficulty    string           `yaml:"difficulty"`
	GameVersion   string           `yaml:"game_version"`
	MapSeed       uint32           `yaml:"map_seed"`
	AreaID        world.AreaID     `yaml:"area_id"`
	LayoutAnchors []string         `yaml:"layout_anchors,omitempty"`
	Anchors       []MapCacheAnchor `yaml:"anchors,omitempty"`
	Tour          []MapCachePoint  `yaml:"tour,omitempty"`
	TourCost      float64          `yaml:"tour_cost,omitempty"`
	// Blocked hält Truhenkacheln, die der Sweep im Flug nicht erreicht: Hinter
	// dem gekürzten Klickpunkt liegt eine Wand oder das Kartenende. Die Kachel
	// bleibt als Sperre stehen, damit derselbe sichtbare Kasten nicht in jedem
	// Lauf erneut angeflogen wird; als Ziel wird sie nie mehr angeboten.
	Blocked []MapCachePoint `yaml:"blocked_anchors,omitempty"`
	// Fires liest ausschließlich eine Datei im Schema 1. Jeder Schreibvorgang
	// lässt das Feld leer.
	Fires     []MapCachePoint `yaml:"fires,omitempty"`
	UpdatedAt time.Time       `yaml:"updated_at"`
}

// MapCacheManifest ist der vollständige Inhalt der Karten-Cache-Datei.
type MapCacheManifest struct {
	SchemaVersion int           `yaml:"schema_version"`
	Maps          []MapCacheMap `yaml:"maps"`
}

// AnchorsOf liefert die gemerkten Anker einer Kartenbindung. Ein nil-Seed
// passt auf jeden Seed der Bindung; das ist die statische Verfügbarkeitsprüfung
// ohne laufende Memory-Evidenz.
func (m MapCacheManifest) AnchorsOf(character, difficulty, gameVersion string, seed *uint32, area world.AreaID) []tasks.MapAnchor {
	index := m.find(character, difficulty, gameVersion, seed, area)
	if index < 0 {
		return nil
	}
	entry := m.Maps[index]
	anchors := make([]tasks.MapAnchor, 0, len(entry.Anchors))
	for _, anchor := range entry.Anchors {
		if mapCacheAnchorBlocked(entry, anchor) {
			continue
		}
		anchors = append(anchors, tasks.MapAnchor{
			Kind: tasks.MapAnchorKind(anchor.Kind), ObjectID: anchor.ObjectID,
			Position: world.Position{X: anchor.X, Y: anchor.Y},
		})
	}
	return anchors
}

func (m MapCacheManifest) find(character, difficulty, gameVersion string, seed *uint32, area world.AreaID) int {
	for index, entry := range m.Maps {
		if !strings.EqualFold(strings.TrimSpace(entry.Character), strings.TrimSpace(character)) ||
			!strings.EqualFold(entry.Difficulty, difficulty) ||
			(gameVersion != "" && !strings.EqualFold(entry.GameVersion, gameVersion)) ||
			entry.AreaID != area {
			continue
		}
		if seed != nil && entry.MapSeed != *seed {
			continue
		}
		return index
	}
	return -1
}

// LoadMapCache reads the map-cache file. A missing file is the empty initial
// state; a malformed document is an error so an interrupted write is never
// silently replaced by an empty map list. Ältere Schemata werden beim Laden auf
// das aktuelle Format gebracht; der nächste Schreibvorgang speichert es.
func LoadMapCache(path string) (MapCacheManifest, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return MapCacheManifest{SchemaVersion: mapCacheSchemaVersion}, nil
	}
	if err != nil {
		return MapCacheManifest{}, fmt.Errorf("read map cache %q: %w", path, err)
	}
	var manifest MapCacheManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return MapCacheManifest{}, fmt.Errorf("decode map cache %q: %w", path, err)
	}
	switch manifest.SchemaVersion {
	case 0, 1, 2:
		manifest.discardCutOffAnchors()
		manifest.SchemaVersion = mapCacheSchemaVersion
	case 3:
		manifest.discardUnconfirmedSweepAnchors()
		manifest.SchemaVersion = mapCacheSchemaVersion
	case mapCacheSchemaVersion:
	default:
		return MapCacheManifest{}, fmt.Errorf("map cache %q: schema_version must be %d", path, mapCacheSchemaVersion)
	}
	manifest.trimChestAnchors()
	return manifest, nil
}

// discardCutOffAnchors verwirft Anker und Reihenfolgen aus älteren Schemata,
// weil sie während einer abgebrochenen ersten Fahrt nur teilweise gelernt sein
// können. Die Layout-Anker bleiben: Sie binden die Karte weiterhin an den Seed
// und lassen den nächsten Lauf ein neu erzeugtes Layout erkennen.
func (m *MapCacheManifest) discardCutOffAnchors() {
	for index := range m.Maps {
		entry := &m.Maps[index]
		entry.Anchors, entry.Tour, entry.TourCost, entry.Fires = nil, nil, 0, nil
	}
}

// discardUnconfirmedSweepAnchors verwirft aus Schema 3 alle Anker außer den
// Stadt-NPCs: Dort wurde jede Truhe der Supertruhen-Klassen gemerkt, also auch
// gewöhnliche Hüttentruhen und dieselbe Kachel unter zwei Klassen. Die
// NPC-Anker gehören zur Stadtpassage und bleiben gültig; die Tour verfällt,
// weil sie sich auf den alten Ankersatz bezieht.
func (m *MapCacheManifest) discardUnconfirmedSweepAnchors() {
	for index := range m.Maps {
		entry := &m.Maps[index]
		kept := make([]MapCacheAnchor, 0, len(entry.Anchors))
		for _, anchor := range entry.Anchors {
			if anchor.Kind == string(tasks.MapAnchorNPC) {
				kept = append(kept, anchor)
			}
		}
		entry.Anchors = kept
		entry.Tour, entry.TourCost, entry.Fires = nil, 0, nil
	}
}

// trimChestAnchors verwirft Truhen-Anker, die nicht zur Hüttenklasse
// [world.JungleChest2ID] gehören, und kappt den Rest bei
// [mapCacheMaxChestAnchors]. Ältere Dateien führen auch Klasse 181 als
// Supertruhe; diese Truhen ziehen die Anflugroute in jede Ecke des Camps und
// machen `chest_sweep` zum Zeitlimit-Fall. Die Tour bleibt als reine
// Reihenfolge-Hilfe stehen: Punkte ohne passenden Anker werden beim Anordnen
// übersprungen.
func (m *MapCacheManifest) trimChestAnchors() {
	for index := range m.Maps {
		entry := &m.Maps[index]
		kept := make([]MapCacheAnchor, 0, len(entry.Anchors))
		chests := 0
		for _, anchor := range entry.Anchors {
			if anchor.Kind != string(tasks.MapAnchorSuperChest) {
				kept = append(kept, anchor)
				continue
			}
			if anchor.ObjectID != world.JungleChest2ID || chests >= mapCacheMaxChestAnchors {
				continue
			}
			chests++
			kept = append(kept, anchor)
		}
		if len(kept) != len(entry.Anchors) {
			entry.Anchors = kept
		}
	}
}

// mapCacheChestAnchorCount zählt die gelernten Truhen-Anker einer Bindung.
func mapCacheChestAnchorCount(anchors []MapCacheAnchor) int {
	count := 0
	for _, anchor := range anchors {
		if anchor.Kind == string(tasks.MapAnchorSuperChest) {
			count++
		}
	}
	return count
}

// mapCacheFileLocks serialisiert mehrere Stores auf derselben Datei.
var mapCacheFileLocks sync.Map

// MapCacheStore merkt sich die Anker einer Kartenbindung und ist der einzige
// Schreibzugang zur Cache-Datei. Lower Kurast nutzt Supertruhen und Lagerfeuer
// als Sweep-Ziele: Nach dem ersten Lauf auf einer Karte braucht der Sweep keine
// aufgezeichnete Route mehr.
type MapCacheStore struct {
	mu          *sync.Mutex
	log         *slog.Logger
	path        string
	character   string
	difficulty  string
	gameVersion string
	manifest    MapCacheManifest
	loaded      bool
	loadErr     error
}

// NewMapCacheStore erstellt den Store aus der Config. Die Datei wird erst beim
// ersten Zugriff gelesen, damit der Core auch ohne Operator-Datei startet.
func NewMapCacheStore(cfg *config.Config, log *slog.Logger) (*MapCacheStore, error) {
	if cfg == nil {
		return nil, fmt.Errorf("map cache requires config")
	}
	path := cfg.ResolvePath(cfg.Routes.CampfireFile)
	lock, _ := mapCacheFileLocks.LoadOrStore(filepath.Clean(path), &sync.Mutex{})
	return &MapCacheStore{
		mu: lock.(*sync.Mutex), log: log, path: path,
		character: cfg.Session.Character, difficulty: strings.ToLower(strings.TrimSpace(cfg.Session.Difficulty)),
		gameVersion: cfg.Memory.GameVersion,
	}, nil
}

// Anchors returns the anchors remembered for the map the snapshot belongs to.
// Without a confirmed identity, map seed, or with a layout that no longer
// matches the cached waypoint, the store answers empty.
func (s *MapCacheStore) Anchors(state world.State) []tasks.MapAnchor {
	s.mu.Lock()
	defer s.mu.Unlock()
	binding, ok := mapCacheStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok {
		return nil
	}
	s.loadLocked()
	if s.loadErr != nil {
		return nil
	}
	index := s.manifest.find(binding.character, binding.difficulty, binding.gameVersion, &binding.seed, binding.area)
	if index < 0 {
		return nil
	}
	entry := s.manifest.Maps[index]
	if !mapCacheLayoutMatches(entry.LayoutAnchors, state) {
		return nil
	}
	return mapCacheEntryAnchors(entry)
}

// Blocked liefert die Truhenkacheln dieser Kartenbindung, die der Sweep im Flug
// nicht erreicht. Der Sweep führt sie nicht als Ziel, auch wenn die Truhe beim
// Laden des Raums sichtbar wird.
func (s *MapCacheStore) Blocked(state world.State) []world.Position {
	s.mu.Lock()
	defer s.mu.Unlock()
	binding, ok := mapCacheStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok {
		return nil
	}
	s.loadLocked()
	if s.loadErr != nil {
		return nil
	}
	index := s.manifest.find(binding.character, binding.difficulty, binding.gameVersion, &binding.seed, binding.area)
	if index < 0 {
		return nil
	}
	entry := s.manifest.Maps[index]
	if !mapCacheLayoutMatches(entry.LayoutAnchors, state) {
		return nil
	}
	points := make([]world.Position, 0, len(entry.Blocked))
	for _, point := range entry.Blocked {
		points = append(points, world.Position{X: point.X, Y: point.Y})
	}
	return points
}

// MarkBlocked merkt eine Truhenkachel als im Flug unerreichbar und entfernt sie
// aus den gemerkten Ankern. Die Sperre bleibt bestehen, damit das Lernen
// dieselbe Truhe nicht im nächsten Tick wieder aufnimmt; die gelernte
// Reihenfolge bleibt als Hinweis stehen, weil das Anordnen Punkte ohne
// passenden Anker überspringt.
func (s *MapCacheStore) MarkBlocked(state world.State, position world.Position) {
	binding, ok := mapCacheStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.loadErr != nil {
		return
	}
	index := s.manifest.find(binding.character, binding.difficulty, binding.gameVersion, &binding.seed, binding.area)
	if index < 0 {
		return
	}
	entry := &s.manifest.Maps[index]
	if !mapCacheLayoutMatches(entry.LayoutAnchors, state) || mapCachePositionBlocked(entry.Blocked, position) {
		return
	}
	entry.Blocked = append(entry.Blocked, MapCachePoint{X: position.X, Y: position.Y})
	kept := make([]MapCacheAnchor, 0, len(entry.Anchors))
	for _, anchor := range entry.Anchors {
		if anchor.Kind == string(tasks.MapAnchorSuperChest) &&
			world.Distance(world.Position{X: anchor.X, Y: anchor.Y}, position) <= mapCacheDedupTiles {
			continue
		}
		kept = append(kept, anchor)
	}
	if len(kept) != len(entry.Anchors) {
		entry.Anchors = kept
	}
	entry.UpdatedAt = time.Now().UTC()
	if err := s.writeLocked(); err != nil && s.log != nil {
		s.log.Warn("map cache not persisted", "path", s.path, "error", err)
	}
}

// Tour returns the remembered sweep order. The order is only offered while it
// still covers every remembered anchor; a newly learned anchor invalidates it
// until a complete sweep writes a new one.
func (s *MapCacheStore) Tour(state world.State) []world.Position {
	s.mu.Lock()
	defer s.mu.Unlock()
	binding, ok := mapCacheStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok {
		return nil
	}
	s.loadLocked()
	if s.loadErr != nil {
		return nil
	}
	index := s.manifest.find(binding.character, binding.difficulty, binding.gameVersion, &binding.seed, binding.area)
	if index < 0 {
		return nil
	}
	entry := s.manifest.Maps[index]
	if !mapCacheLayoutMatches(entry.LayoutAnchors, state) || !mapCacheTourCovers(entry) {
		return nil
	}
	points := make([]world.Position, 0, len(entry.Tour))
	for _, point := range entry.Tour {
		points = append(points, world.Position{X: point.X, Y: point.Y})
	}
	return points
}

// RememberedNPC liefert die gemerkte Position eines Stadt-NPCs. Der Cache
// ersetzt keine Enumeration: Er sagt der Passage nur, wohin sie laufen soll,
// solange der NPC im Snapshot noch nicht aufgetaucht ist. Für Cain passt jede
// gespeicherte Cain-Variante, weil die Stadt nicht immer dieselbe Unit spawnt.
func (s *MapCacheStore) RememberedNPC(state world.State, npcID uint32) (world.Position, bool) {
	for _, anchor := range s.Anchors(state) {
		if anchor.Kind != tasks.MapAnchorNPC {
			continue
		}
		if anchor.ObjectID != npcID && !(world.IsCainNPCID(npcID) && world.IsCainNPCID(anchor.ObjectID)) {
			continue
		}
		return anchor.Position, true
	}
	return world.Position{}, false
}

// LearnAnchors merges visible anchors into the remembered map. Only the active
// in-game area with a confirmed identity is learned; the write happens once per
// new anchor, so a stable map costs no further disk access. Ein abweichendes
// Layout unter derselben Seed-Kennung verwirft Anker und Route, damit der Cache
// nie in eine neu erzeugte Karte springt.
func (s *MapCacheStore) LearnAnchors(state world.State) {
	binding, ok := mapCacheStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok {
		return
	}
	observed := mapCacheObservedAnchors(state)
	if len(observed) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.loadErr != nil {
		return
	}
	index := s.upsertLocked(binding)
	entry := &s.manifest.Maps[index]
	changed := false
	if len(entry.LayoutAnchors) > 0 && !mapCacheLayoutMatches(entry.LayoutAnchors, state) {
		if live := mapCacheWaypointAnchors(state); len(live) > 0 {
			entry.Anchors, entry.Tour, entry.TourCost, entry.LayoutAnchors = nil, nil, 0, nil
			// Neues Layout, neue Geometrie: Alte Sperren gelten nicht mehr.
			entry.Blocked = nil
			changed = true
		}
	}
	if len(entry.LayoutAnchors) == 0 {
		if live := mapCacheWaypointAnchors(state); len(live) > 0 {
			entry.LayoutAnchors = live
			changed = true
		}
	}
	for _, anchor := range observed {
		if mapCacheAnchorBlocked(*entry, anchor) {
			// Die Truhe ist sichtbar, aber der Sweep kommt im Flug nicht an sie
			// heran. Ohne diese Sperre lernte jeder Lauf denselben toten Anker neu.
			continue
		}
		if mapCacheAnchorKnown(entry.Anchors, anchor) {
			continue
		}
		if anchor.Kind == string(tasks.MapAnchorSuperChest) && mapCacheChestAnchorCount(entry.Anchors) >= mapCacheMaxChestAnchors {
			// Über der Grenze nur die Truhen öffnen, die der Raum beim Anflug auf
			// einen bestehenden Anker ohnehin lädt: Ein weiterer Anker verlängert
			// die Flugroute, ohne einen zusätzlichen Runenfund zu bringen.
			continue
		}
		entry.Anchors = append(entry.Anchors, anchor)
		changed = true
	}
	if !changed {
		return
	}
	entry.UpdatedAt = time.Now().UTC()
	if err := s.writeLocked(); err != nil && s.log != nil {
		s.log.Warn("map cache not persisted", "path", s.path, "error", err)
	}
}

// LearnTour übernimmt die in diesem Lauf gelaufene Reihenfolge, wenn sie jeden
// gemerkten Sweep-Anker abdeckt und günstiger ist als die gespeicherte Route.
// Ein Teil-Lauf kann die gemerkte Reihenfolge damit nie überschreiben.
func (s *MapCacheStore) LearnTour(state world.State, order []world.Position) {
	binding, ok := mapCacheStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok || len(order) < 2 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.loadErr != nil {
		return
	}
	index := s.manifest.find(binding.character, binding.difficulty, binding.gameVersion, &binding.seed, binding.area)
	if index < 0 {
		return
	}
	entry := &s.manifest.Maps[index]
	if !mapCacheLayoutMatches(entry.LayoutAnchors, state) || !mapCacheTourCoversOrder(*entry, order) {
		return
	}
	cost := mapCacheOrderCost(order)
	if len(entry.Tour) > 0 && entry.TourCost > 0 && cost >= entry.TourCost {
		return
	}
	entry.Tour = make([]MapCachePoint, 0, len(order))
	for _, point := range order {
		entry.Tour = append(entry.Tour, MapCachePoint{X: point.X, Y: point.Y})
	}
	entry.TourCost = cost
	entry.UpdatedAt = time.Now().UTC()
	if err := s.writeLocked(); err != nil && s.log != nil {
		s.log.Warn("map cache not persisted", "path", s.path, "error", err)
	}
}

type mapCacheBinding struct {
	character   string
	difficulty  string
	gameVersion string
	seed        uint32
	area        world.AreaID
}

func mapCacheStateBinding(state world.State, character, difficulty, gameVersion string) (mapCacheBinding, bool) {
	if !state.Valid || state.Phase != world.GamePhaseInGame || !state.Identity.Valid {
		return mapCacheBinding{}, false
	}
	name := strings.TrimSpace(state.Identity.CharacterName)
	if name == "" {
		name = strings.TrimSpace(character)
	}
	if name == "" || state.Area.ID == world.None {
		return mapCacheBinding{}, false
	}
	return mapCacheBinding{character: name, difficulty: difficulty, gameVersion: gameVersion, seed: state.Identity.MapSeed, area: state.Area.ID}, true
}

// mapCacheObservedAnchors liest die für den Lauf notwendigen Positionen aus dem
// Snapshot: Lagerfeuer der aktiven Area, Supertruhen der Hüttenklasse
// [world.JungleChest2ID] sowie die Stadt-NPCs der Passage (alle Cain-Varianten
// und Ormus). Nur die Klasse 183 bildet einen Truhen-Anker: Klasse 181 und
// gewöhnliche Truhen werden im Camp geöffnet, stehen aber nicht über Runs
// hinweg stabil und zögen die Anflugroute sonst mit jedem Lauf weiter aus dem
// Camp.
func mapCacheObservedAnchors(state world.State) []MapCacheAnchor {
	var anchors []MapCacheAnchor
	objects := make([]world.Object, 0, len(state.Objects))
	for _, object := range state.Objects {
		if object.AreaKnown && object.AreaID != uint32(state.Area.ID) {
			continue
		}
		objects = append(objects, object)
		if object.Kind != world.ObjectKindCampFire {
			continue
		}
		anchors = append(anchors, MapCacheAnchor{
			Kind: string(tasks.MapAnchorCampFire), ObjectID: object.ID, X: object.Position.X, Y: object.Position.Y,
		})
	}
	for _, chest := range tasks.EligibleSuperChests(objects) {
		if chest.ID != world.JungleChest2ID {
			continue
		}
		anchors = append(anchors, MapCacheAnchor{
			Kind: string(tasks.MapAnchorSuperChest), ObjectID: chest.ID, X: chest.Position.X, Y: chest.Position.Y,
		})
	}
	for _, monster := range state.Monsters {
		if monster.UnitID == 0 {
			continue
		}
		if !world.IsCainNPCID(monster.NPCID) && monster.NPCID != world.Ormus {
			continue
		}
		anchors = append(anchors, MapCacheAnchor{
			Kind: string(tasks.MapAnchorNPC), ObjectID: monster.NPCID, X: monster.Position.X, Y: monster.Position.Y,
		})
	}
	return anchors
}

// mapCacheAnchorKnown hält wiederholte Beobachtungen desselben Ankers zusammen.
// Die Objekt-ID wird für Sweep-Anker bewusst nicht verglichen: Dieselbe Hütte
// kann von Lauf zu Lauf als andere Supertruhen-Klasse gelesen werden, und zwei
// Kacheln im Sweep-Radius sind ohnehin ein Ziel. Stadt-NPCs bleiben getrennt,
// weil Cain als verschiedene Units spawnt.
func mapCacheAnchorKnown(anchors []MapCacheAnchor, want MapCacheAnchor) bool {
	for _, anchor := range anchors {
		if anchor.Kind != want.Kind {
			continue
		}
		if anchor.Kind == string(tasks.MapAnchorNPC) && anchor.ObjectID != want.ObjectID {
			continue
		}
		if world.Distance(world.Position{X: anchor.X, Y: anchor.Y}, world.Position{X: want.X, Y: want.Y}) <= mapCacheDedupTiles {
			return true
		}
	}
	return false
}

// mapCacheEntryAnchors liefert die fliegbaren Anker einer Bindung.
func mapCacheEntryAnchors(entry MapCacheMap) []tasks.MapAnchor {
	anchors := make([]tasks.MapAnchor, 0, len(entry.Anchors))
	for _, anchor := range entry.Anchors {
		if mapCacheAnchorBlocked(entry, anchor) {
			continue
		}
		anchors = append(anchors, tasks.MapAnchor{
			Kind: tasks.MapAnchorKind(anchor.Kind), ObjectID: anchor.ObjectID,
			Position: world.Position{X: anchor.X, Y: anchor.Y},
		})
	}
	return anchors
}

// mapCacheAnchorBlocked meldet, ob eine Truhenkachel als im Flug unerreichbar
// gilt. Nur Truhen-Anker können sperren: Lagerfeuer und Stadt-NPCs liegen weit
// genug entfernt, und ihre Bedeutung hängt nicht am Anflug auf die Hütte.
func mapCacheAnchorBlocked(entry MapCacheMap, anchor MapCacheAnchor) bool {
	if anchor.Kind != string(tasks.MapAnchorSuperChest) {
		return false
	}
	return mapCachePositionBlocked(entry.Blocked, world.Position{X: anchor.X, Y: anchor.Y})
}

// mapCachePositionBlocked prueft eine Position gegen die Sperrliste derselben
// Kartenbindung. Der Radius entspricht der Anker-Toleranz: Dieselbe Truhe wird
// über Läufe hinweg als dieselbe Kachel gelesen.
func mapCachePositionBlocked(blocked []MapCachePoint, position world.Position) bool {
	for _, point := range blocked {
		if world.Distance(position, world.Position{X: point.X, Y: point.Y}) <= mapCacheDedupTiles {
			return true
		}
	}
	return false
}

// mapCacheTourCovers meldet, ob die gespeicherte Reihenfolge noch jeden Anker
// erreicht. Ein später gelernter Anker macht die Reihenfolge ungültig, bis ein
// vollständiger Sweep sie neu schreibt.
func mapCacheTourCovers(entry MapCacheMap) bool {
	if len(entry.Tour) == 0 {
		return false
	}
	points := make([]world.Position, 0, len(entry.Tour))
	for _, point := range entry.Tour {
		points = append(points, world.Position{X: point.X, Y: point.Y})
	}
	return mapCacheTourCoversOrder(entry, points)
}

// mapCacheTourCoversOrder prüft die Abdeckung gegen eine tatsächlich gelaufene
// Reihenfolge. NPC-Anker gehören zur Stadtpassage und nicht zur Sweep-Route.
func mapCacheTourCoversOrder(entry MapCacheMap, order []world.Position) bool {
	for _, anchor := range entry.Anchors {
		if anchor.Kind == string(tasks.MapAnchorNPC) {
			continue
		}
		covered := false
		for _, point := range order {
			if world.Distance(world.Position{X: anchor.X, Y: anchor.Y}, point) <= mapCacheDedupTiles {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func mapCacheOrderCost(order []world.Position) float64 {
	cost := 0.0
	for index := 1; index < len(order); index++ {
		cost += world.Distance(order[index-1], order[index])
	}
	return cost
}

// mapCacheWaypointAnchors liefert die Wegpunkt-Anker des Snapshots im
// kanonischen Format der Feldrouten-Prüfung (`o:<id>:x,y`). Nur sie bleiben
// über Runs stabil; Truhen und Lager können sich zwischen Runs leeren.
func mapCacheWaypointAnchors(state world.State) []string {
	var anchors []string
	for _, object := range state.Objects {
		if object.Kind != world.ObjectKindWaypoint {
			continue
		}
		anchors = append(anchors, fmt.Sprintf("o:%d:%d,%d", object.ID, object.Position.X, object.Position.Y))
	}
	return anchors
}

// mapCacheLayoutMatches prüft gemerkte Wegpunkt-Anker gegen den Snapshot.
// Fehlt der Wegpunkt im Snapshot, fehlt die Evidenz; dann bleibt der Seed die
// autoritative Bindung und der Cache gilt weiter.
func mapCacheLayoutMatches(expected []string, state world.State) bool {
	if len(expected) == 0 {
		return true
	}
	live := mapCacheWaypointAnchors(state)
	if len(live) == 0 {
		return true
	}
	for _, raw := range expected {
		id, x, y, ok := parseMapCacheAnchor(raw)
		if !ok {
			return false
		}
		found := false
		for _, liveRaw := range live {
			liveID, liveX, liveY, ok := parseMapCacheAnchor(liveRaw)
			if !ok || liveID != id {
				continue
			}
			if world.Distance(world.Position{X: x, Y: y}, world.Position{X: liveX, Y: liveY}) <= mapCacheLayoutToleranceTiles {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func parseMapCacheAnchor(raw string) (uint32, uint32, uint32, bool) {
	parts := strings.Split(raw, ":")
	if len(parts) != 3 || parts[0] != "o" {
		return 0, 0, 0, false
	}
	id, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	coords := strings.Split(parts[2], ",")
	if len(coords) != 2 {
		return 0, 0, 0, false
	}
	x, err := strconv.ParseUint(coords[0], 10, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	y, err := strconv.ParseUint(coords[1], 10, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint32(id), uint32(x), uint32(y), true
}

func (s *MapCacheStore) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	manifest, err := LoadMapCache(s.path)
	if err != nil {
		s.loadErr = err
		if s.log != nil {
			s.log.Warn("map cache unreadable", "path", s.path, "error", err)
		}
		return
	}
	s.manifest = manifest
}

func (s *MapCacheStore) upsertLocked(binding mapCacheBinding) int {
	if index := s.manifest.find(binding.character, binding.difficulty, binding.gameVersion, &binding.seed, binding.area); index >= 0 {
		return index
	}
	s.manifest.Maps = append(s.manifest.Maps, MapCacheMap{
		Character: binding.character, Difficulty: binding.difficulty, GameVersion: binding.gameVersion,
		MapSeed: binding.seed, AreaID: binding.area,
	})
	return len(s.manifest.Maps) - 1
}

func (s *MapCacheStore) writeLocked() error {
	s.manifest.SchemaVersion = mapCacheSchemaVersion
	data, err := yaml.Marshal(s.manifest)
	if err != nil {
		return fmt.Errorf("encode map cache: %w", err)
	}
	return writeAtomicYAML(s.path, data, "map-cache")
}

// mapCacheAnchoredRun meldet, ob ein Lauf ohne aufgezeichnete Route startbar
// ist, weil für diese Kartenbindung bereits Anker gemerkt wurden. Das ersetzt
// nur Runs mit Camp-Sweep: Alle anderen Runs brauchen ihre Route.
func mapCacheAnchoredRun(cfg *config.Config, runID tasks.RunID, character, difficulty, gameVersion string, seed *uint32) bool {
	if cfg == nil {
		return false
	}
	definition, ok := tasks.DefaultRunRegistry().Definition(runID)
	if !ok || !definition.HasCapability(tasks.RunCapabilityChestSweep) {
		return false
	}
	if character == "" {
		character = cfg.Session.Character
	}
	if difficulty == "" {
		difficulty = cfg.Session.Difficulty
	}
	if gameVersion == "" {
		gameVersion = cfg.Memory.GameVersion
	}
	manifest, err := LoadMapCache(cfg.ResolvePath(cfg.Routes.CampfireFile))
	if err != nil {
		return false
	}
	return len(manifest.AnchorsOf(character, difficulty, gameVersion, seed, definition.RouteTerminalArea)) > 0
}
