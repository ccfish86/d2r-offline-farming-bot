package app

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
	"gopkg.in/yaml.v3"
)

const (
	// campfireLandmarkSchemaVersion steuert das Dateiformat der Landmark-Datei.
	campfireLandmarkSchemaVersion = 1
	// campfireLandmarkDedupTiles hält wiederholte Beobachtungen desselben
	// Feuers zusammen. Der Sweep landet einige Kacheln neben dem Feuer;
	// kleinere Abstände würden dasselbe Camp doppelt anfliegen.
	campfireLandmarkDedupTiles float64 = 8
)

// CampfireLandmarkPoint ist eine gemerkte Feuerkachel in Weltkoordinaten.
type CampfireLandmarkPoint struct {
	X uint32 `yaml:"x"`
	Y uint32 `yaml:"y"`
}

// CampfireLandmarkMap bündelt die Feuer einer Kartenbindung. Der Schlüssel ist
// Charakter, Schwierigkeit, Spielversion, Karten-Seed und Area: Ein neuer Seed
// macht gemerkte Koordinaten ungültig und erzwingt eine neue Erkundung.
type CampfireLandmarkMap struct {
	Character   string                  `yaml:"character"`
	Difficulty  string                  `yaml:"difficulty"`
	GameVersion string                  `yaml:"game_version"`
	MapSeed     uint32                  `yaml:"map_seed"`
	AreaID      world.AreaID            `yaml:"area_id"`
	Fires       []CampfireLandmarkPoint `yaml:"fires"`
	UpdatedAt   time.Time               `yaml:"updated_at"`
}

// CampfireLandmarkManifest ist der vollständige Inhalt der Landmark-Datei.
type CampfireLandmarkManifest struct {
	SchemaVersion int                   `yaml:"schema_version"`
	Maps          []CampfireLandmarkMap `yaml:"maps"`
}

// Fires returns the remembered fires of one map binding. A nil seed matches
// every seed of the binding, which is what a static availability check without
// live memory evidence can evaluate.
func (m CampfireLandmarkManifest) Fires(character, difficulty, gameVersion string, seed *uint32, area world.AreaID) []world.Position {
	for _, entry := range m.Maps {
		if !strings.EqualFold(strings.TrimSpace(entry.Character), strings.TrimSpace(character)) ||
			!strings.EqualFold(entry.Difficulty, difficulty) ||
			(gameVersion != "" && !strings.EqualFold(entry.GameVersion, gameVersion)) ||
			entry.AreaID != area {
			continue
		}
		if seed != nil && entry.MapSeed != *seed {
			continue
		}
		fires := make([]world.Position, 0, len(entry.Fires))
		for _, fire := range entry.Fires {
			fires = append(fires, world.Position{X: fire.X, Y: fire.Y})
		}
		return fires
	}
	return nil
}

// LoadCampfireLandmarks reads the landmark file. A missing file is the empty
// initial state; a malformed document is an error so an interrupted write is
// never silently replaced by an empty map list.
func LoadCampfireLandmarks(path string) (CampfireLandmarkManifest, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return CampfireLandmarkManifest{SchemaVersion: campfireLandmarkSchemaVersion}, nil
	}
	if err != nil {
		return CampfireLandmarkManifest{}, fmt.Errorf("read campfire landmarks %q: %w", path, err)
	}
	var manifest CampfireLandmarkManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return CampfireLandmarkManifest{}, fmt.Errorf("decode campfire landmarks %q: %w", path, err)
	}
	if manifest.SchemaVersion != campfireLandmarkSchemaVersion {
		return CampfireLandmarkManifest{}, fmt.Errorf("campfire landmarks %q: schema_version must be %d", path, campfireLandmarkSchemaVersion)
	}
	return manifest, nil
}

// campfireLandmarkFileLocks serialisiert mehrere Stores auf derselben Datei.
var campfireLandmarkFileLocks sync.Map

// CampfireLandmarkStore merkt sich Lagerfeuer je Kartenbindung und ist der
// einzige Schreibzugang zur Landmark-Datei. Lower Kurast nutzt die Feuer als
// Anker: Nach dem ersten Lauf auf einer Karte braucht der Sweep keine
// aufgezeichnete Route mehr.
type CampfireLandmarkStore struct {
	mu          *sync.Mutex
	log         *slog.Logger
	path        string
	character   string
	difficulty  string
	gameVersion string
	manifest    CampfireLandmarkManifest
	loaded      bool
	loadErr     error
}

// NewCampfireLandmarkStore erstellt den Store aus der Config. Die Datei wird
// erst beim ersten Zugriff gelesen, damit der Core auch ohne Operator-Datei
// startet.
func NewCampfireLandmarkStore(cfg *config.Config, log *slog.Logger) (*CampfireLandmarkStore, error) {
	if cfg == nil {
		return nil, fmt.Errorf("campfire landmarks require config")
	}
	path := cfg.ResolvePath(cfg.Routes.CampfireFile)
	lock, _ := campfireLandmarkFileLocks.LoadOrStore(filepath.Clean(path), &sync.Mutex{})
	return &CampfireLandmarkStore{
		mu: lock.(*sync.Mutex), log: log, path: path,
		character: cfg.Session.Character, difficulty: strings.ToLower(strings.TrimSpace(cfg.Session.Difficulty)),
		gameVersion: cfg.Memory.GameVersion,
	}, nil
}

// Campfires returns the fires remembered for the map the snapshot belongs to.
// Without a confirmed identity or map seed the store answers empty: a guessed
// binding could fly the character into a different layout.
func (s *CampfireLandmarkStore) Campfires(state world.State) []world.Position {
	s.mu.Lock()
	defer s.mu.Unlock()
	binding, ok := campfireStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok {
		return nil
	}
	s.loadLocked()
	if s.loadErr != nil {
		return nil
	}
	return s.manifest.Fires(binding.character, binding.difficulty, binding.gameVersion, &binding.seed, binding.area)
}

// LearnCampfires merges visible camp fires into the remembered map. Only the
// active in-game area with a confirmed identity is learned; the write happens
// once per new fire, so a stable map costs no further disk access.
func (s *CampfireLandmarkStore) LearnCampfires(state world.State) {
	binding, ok := campfireStateBinding(state, s.character, s.difficulty, s.gameVersion)
	if !ok {
		return
	}
	observed := campfireObservedFires(state.Objects)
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
	entry := s.manifest.Maps[index]
	changed := false
	for _, fire := range observed {
		if campfireKnown(entry.Fires, fire) {
			continue
		}
		entry.Fires = append(entry.Fires, CampfireLandmarkPoint{X: fire.X, Y: fire.Y})
		changed = true
	}
	if !changed {
		return
	}
	entry.UpdatedAt = time.Now().UTC()
	s.manifest.Maps[index] = entry
	if err := s.writeLocked(); err != nil && s.log != nil {
		s.log.Warn("campfire landmarks not persisted", "path", s.path, "error", err)
	}
}

type campfireBinding struct {
	character   string
	difficulty  string
	gameVersion string
	seed        uint32
	area        world.AreaID
}

func campfireStateBinding(state world.State, character, difficulty, gameVersion string) (campfireBinding, bool) {
	if !state.Valid || state.Phase != world.GamePhaseInGame || !state.Identity.Valid {
		return campfireBinding{}, false
	}
	name := strings.TrimSpace(state.Identity.CharacterName)
	if name == "" {
		name = strings.TrimSpace(character)
	}
	if name == "" || state.Area.ID == world.None {
		return campfireBinding{}, false
	}
	return campfireBinding{character: name, difficulty: difficulty, gameVersion: gameVersion, seed: state.Identity.MapSeed, area: state.Area.ID}, true
}

func campfireObservedFires(objects []world.Object) []world.Position {
	var fires []world.Position
	for _, object := range objects {
		if object.Kind == world.ObjectKindCampFire {
			fires = append(fires, object.Position)
		}
	}
	return fires
}

func campfireKnown(fires []CampfireLandmarkPoint, position world.Position) bool {
	for _, fire := range fires {
		if world.Distance(world.Position{X: fire.X, Y: fire.Y}, position) <= campfireLandmarkDedupTiles {
			return true
		}
	}
	return false
}

func (s *CampfireLandmarkStore) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	manifest, err := LoadCampfireLandmarks(s.path)
	if err != nil {
		s.loadErr = err
		if s.log != nil {
			s.log.Warn("campfire landmarks unreadable", "path", s.path, "error", err)
		}
		return
	}
	if manifest.SchemaVersion == 0 {
		manifest.SchemaVersion = campfireLandmarkSchemaVersion
	}
	s.manifest = manifest
}

func (s *CampfireLandmarkStore) upsertLocked(binding campfireBinding) int {
	for index, entry := range s.manifest.Maps {
		if strings.EqualFold(strings.TrimSpace(entry.Character), binding.character) &&
			strings.EqualFold(entry.Difficulty, binding.difficulty) &&
			strings.EqualFold(entry.GameVersion, binding.gameVersion) &&
			entry.MapSeed == binding.seed && entry.AreaID == binding.area {
			return index
		}
	}
	s.manifest.Maps = append(s.manifest.Maps, CampfireLandmarkMap{
		Character: binding.character, Difficulty: binding.difficulty, GameVersion: binding.gameVersion,
		MapSeed: binding.seed, AreaID: binding.area,
	})
	return len(s.manifest.Maps) - 1
}

func (s *CampfireLandmarkStore) writeLocked() error {
	data, err := yaml.Marshal(s.manifest)
	if err != nil {
		return fmt.Errorf("encode campfire landmarks: %w", err)
	}
	return writeAtomicYAML(s.path, data, "campfire-landmarks")
}

// campfireAnchoredRun meldet, ob ein Lauf ohne aufgezeichnete Route startbar
// ist, weil für diese Kartenbindung bereits Feuer gemerkt wurden. Das ersetzt
// nur Runs mit Camp-Sweep: Alle anderen Runs brauchen ihre Route.
func campfireAnchoredRun(cfg *config.Config, runID tasks.RunID, character, difficulty, gameVersion string, seed *uint32) bool {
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
	manifest, err := LoadCampfireLandmarks(cfg.ResolvePath(cfg.Routes.CampfireFile))
	if err != nil {
		return false
	}
	return len(manifest.Fires(character, difficulty, gameVersion, seed, definition.RouteTerminalArea)) > 0
}
