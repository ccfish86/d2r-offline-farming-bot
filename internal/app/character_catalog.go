package app

import (
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/screen"
)

var phase16CharacterAnchorSize = image.Pt(210, 60)

const (
	// CharacterReasonSaveMissing marks a configured character without a regular save filename.
	CharacterReasonSaveMissing = string(Phase16ReasonCharacterSaveMissing)
	// CharacterReasonSaveUnreadable bezeichnet einen nicht sicher lesbaren Save.
	CharacterReasonSaveUnreadable = string(Phase16ReasonCharacterSaveUnreadable)
	// CharacterReasonSaveHeaderInvalid bezeichnet einen strukturell ungültigen begrenzten Header.
	CharacterReasonSaveHeaderInvalid = string(Phase16ReasonCharacterSaveHeaderInvalid)
	// CharacterReasonSaveVersionUnsupported bezeichnet eine Save-Version außerhalb der Allowlist.
	CharacterReasonSaveVersionUnsupported = string(Phase16ReasonCharacterSaveVersionUnsupported)
	// CharacterReasonSaveNameMismatch bezeichnet abweichende Datei- und Headernamen.
	CharacterReasonSaveNameMismatch = string(Phase16ReasonCharacterSaveNameMismatch)
	// CharacterReasonSaveNameConflict bezeichnet case-insensitiv kollidierende Save-Namen.
	CharacterReasonSaveNameConflict = string(Phase16ReasonCharacterSaveNameConflict)
	// CharacterReasonClassUnknown bezeichnet eine unbekannte D2S-Klassen-ID.
	CharacterReasonClassUnknown = string(Phase16ReasonCharacterClassUnknown)
	// CharacterReasonClassUnsupported bezeichnet eine bekannte Klasse ohne freigegebenes Setup-Profil.
	CharacterReasonClassUnsupported = string(Phase16ReasonCharacterClassUnsupported)
	// CharacterReasonProfileMissing bezeichnet eine unterstützte Klasse ohne persistiertes Charakterprofil.
	CharacterReasonProfileMissing = string(Phase16ReasonCharacterProfileMissing)
	// CharacterReasonProfileIncompatible bezeichnet ein zur Save-Klasse unpassendes persistiertes Profil.
	CharacterReasonProfileIncompatible = string(Phase16ReasonCharacterProfileIncompatible)
	// CharacterReasonAnchorMissing marks a character without a valid versioned selection anchor.
	CharacterReasonAnchorMissing = string(Phase16ReasonCharacterAnchorMissing)
)

// CharacterCatalogEntry is one immutable read-only offline character projection.
type CharacterCatalogEntry struct {
	Name          string
	Slug          string
	ExpectedClass string
	CombatProfile string
	Selectable    bool
	Reasons       []string
	AnchorPath    string
}

// CharacterCatalog contains the deterministic visible save projection and its process-local revision.
type CharacterCatalog struct {
	// Revision ändert sich pro Prozess nur bei einer fachlich neuen Projektion.
	Revision uint64
	// Characters enthält defensive, deterministisch sortierte Einträge.
	Characters []CharacterCatalogEntry
}

// CharacterCatalogError bindet einen globalen Reloadfehler an einen stabilen Reason-Code.
type CharacterCatalogError struct {
	// Reason ist der stabile globale Reload-Grund.
	Reason Phase16CharacterReasonCode
	// Err ist die technische Ursache ohne Dateiinhalte.
	Err error
}

// Error liefert Reason-Code und technische Ursache.
func (e *CharacterCatalogError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %v", e.Reason, e.Err)
}

// Unwrap erhält die technische Ursache.
func (e *CharacterCatalogError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// ResolveCharacterCatalog liest den begrenzten Header direkter regulärer lokaler Offline-Saves
// aus dem konfigurierten oder standardmäßigen Saveverzeichnis ohne Prozess-Mod-Erkennung.
func ResolveCharacterCatalog(cfg *config.Config) (CharacterCatalog, error) {
	return ResolveCharacterCatalogIn(cfg, "")
}

// ResolveCharacterCatalogIn liest den Katalog aus saveDirectory; ein leerer Pfad nutzt die
// statische Auflösung aus `character_setup.save_directory` bzw. den Saved-Games-Standardpfad.
func ResolveCharacterCatalogIn(cfg *config.Config, saveDirectory string) (CharacterCatalog, error) {
	if cfg == nil {
		return CharacterCatalog{}, fmt.Errorf("character catalog requires config")
	}
	if strings.TrimSpace(saveDirectory) == "" {
		configured, err := SaveDirectoryResolverFor(cfg, nil)()
		if err != nil {
			return CharacterCatalog{}, err
		}
		saveDirectory = configured
	}
	if strings.TrimSpace(saveDirectory) == "" {
		root, err := savedGamesDirectory()
		if err != nil {
			return CharacterCatalog{}, fmt.Errorf("resolve Windows Saved Games directory: %w", err)
		}
		saveDirectory = filepath.Join(root, "Diablo II Resurrected")
	}
	return resolveCharacterCatalogAt(cfg, saveDirectory)
}

func resolveCharacterCatalogAt(cfg *config.Config, saveDirectory string) (CharacterCatalog, error) {
	saves, err := readCharacterSaves(saveDirectory)
	if err != nil && !os.IsNotExist(err) && !savedGamesPathMissing(err) {
		return CharacterCatalog{}, err
	}
	if err != nil {
		saves = nil
	}
	configured := strings.TrimSpace(cfg.Session.Character)
	if configured != "" && !containsCharacterSave(saves, configured) {
		saves = append(saves, characterSaveCatalogItem{name: configured, reason: Phase16ReasonCharacterSaveMissing})
	}
	sort.Slice(saves, func(i, j int) bool { return strings.ToLower(saves[i].name) < strings.ToLower(saves[j].name) })
	loadedFrom, err := filepath.Abs(cfg.LoadedFrom)
	if err != nil {
		return CharacterCatalog{}, fmt.Errorf("resolve character catalog config path: %w", err)
	}
	configDirectory := filepath.Dir(loadedFrom)
	globalAnchorsValid := hasGlobalAnchors(configDirectory)
	entries := make([]CharacterCatalogEntry, 0, len(saves))
	for _, save := range saves {
		slug := characterSlug(save.name)
		entry := CharacterCatalogEntry{Name: save.name, Slug: slug, AnchorPath: filepath.Join(configDirectory, "ui", "characters", slug+"-selected.png")}
		if save.reason != "" {
			entry.Reasons = []string{string(save.reason)}
			entries = append(entries, entry)
			continue
		}
		entry.ExpectedClass = save.header.Class.String()
		if !hasEnabledSetupProfile(cfg.Profiles, entry.ExpectedClass) {
			entry.Reasons = []string{CharacterReasonClassUnsupported}
			entries = append(entries, entry)
			continue
		}

		// Der reine Save-Resolver kennt bewusst keine OperatorSettings. Erst der
		// Store projiziert das autoritative Profil; ohne diese Projektion bleibt
		// ein unterstützter Save fail-closed und erbt nichts aus einem Run.
		entry.Reasons = append(entry.Reasons, CharacterReasonProfileMissing)
		characterAnchorValid := characterAnchorExists(entry.AnchorPath)
		if !globalAnchorsValid || !characterAnchorValid {
			entry.Reasons = append(entry.Reasons, CharacterReasonAnchorMissing)
		}
		entry.Reasons = uniqueSorted(entry.Reasons)
		entries = append(entries, entry)
	}
	return CharacterCatalog{Revision: 1, Characters: entries}, nil
}

type characterSaveCatalogItem struct {
	name   string
	header characterSaveHeader
	reason Phase16CharacterReasonCode
}

func readCharacterSaves(directory string) ([]characterSaveCatalogItem, error) {
	return readCharacterSavesWith(directory, os.ReadDir, os.Lstat, readCharacterSaveHeader)
}

func readCharacterSavesWith(
	directory string,
	readDirectory func(string) ([]os.DirEntry, error),
	lstat func(string) (os.FileInfo, error),
	readHeader func(string, string) (characterSaveHeader, error),
) ([]characterSaveCatalogItem, error) {
	entries, err := readDirectory(directory)
	if err != nil {
		return nil, fmt.Errorf("read offline save directory: %w", err)
	}
	saves := make([]characterSaveCatalogItem, 0, len(entries))
	seen := make(map[string]struct{})
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".d2s") {
			continue
		}
		filenameName := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		name, validErr := validateOfflineCharacter(filenameName)
		if validErr != nil {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		info, infoErr := lstat(path)
		if infoErr != nil {
			if duplicateCharacterSave(seen, name) {
				return nil, &CharacterCatalogError{Reason: Phase16ReasonCharacterSaveNameConflict, Err: fmt.Errorf("duplicate save name %q", name)}
			}
			saves = append(saves, characterSaveCatalogItem{name: name, reason: Phase16ReasonCharacterSaveUnreadable})
			continue
		}
		if !info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0 || fileInfoIsReparsePoint(info) {
			continue
		}
		if duplicateCharacterSave(seen, name) {
			return nil, &CharacterCatalogError{Reason: Phase16ReasonCharacterSaveNameConflict, Err: fmt.Errorf("duplicate save name %q", name)}
		}
		header, readErr := readHeader(path, name)
		if readErr != nil {
			saves = append(saves, characterSaveCatalogItem{name: name, reason: characterSaveErrorReason(readErr)})
			continue
		}
		saves = append(saves, characterSaveCatalogItem{name: header.Name, header: header})
	}
	return saves, nil
}

func characterSlug(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func duplicateCharacterSave(seen map[string]struct{}, name string) bool {
	key := strings.ToLower(name)
	if _, duplicate := seen[key]; duplicate {
		return true
	}
	seen[key] = struct{}{}
	return false
}

func containsCharacterSave(saves []characterSaveCatalogItem, target string) bool {
	for _, save := range saves {
		if strings.EqualFold(save.name, target) {
			return true
		}
	}
	return false
}

func validPNGSize(path string, expected image.Point) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	metadata, err := png.DecodeConfig(file)
	return err == nil && metadata.Width == expected.X && metadata.Height == expected.Y
}

// validCharacterAnchorPNG akzeptiert ein Charakter-Anker-PNG, dessen Größe zu
// einem unterstützten Auflösungsprofil passt (720p 210×60 oder 1080p 315×90).
func validCharacterAnchorPNG(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	metadata, err := png.DecodeConfig(file)
	if err != nil {
		return false
	}
	return screen.MatchesCharacterAnchorSize(image.Pt(metadata.Width, metadata.Height))
}

// hasGlobalAnchors prüft, ob die Play-/Dialog-Vorlagen in mindestens einem
// unterstützten Template-Verzeichnis in der exakten Größe des jeweiligen
// Profil-Rechtecks vorliegen. `configDirectory` ist das Basisverzeichnis der
// Vorlagen. Die Sollgröße folgt direkt profile.Menu.PlayAnchorRect/DiaglogRect,
// damit sie nicht per unabhängiger Rundung von der Capture-Prüfung abweicht
// (z. B. Dialoghöhe 262 statt gerundeter 263 in 1080p).
func hasGlobalAnchors(configDirectory string) bool {
	for _, prof := range screen.Supported() {
		if validPNGSize(filepath.Join(configDirectory, prof.TemplatesSubdir, "character-play.png"), prof.Menu.PlayAnchorRect.Size()) &&
			validPNGSize(filepath.Join(configDirectory, prof.TemplatesSubdir, "difficulty-dialog.png"), prof.Menu.DiaglogRect.Size()) {
			return true
		}
	}
	return false
}

// characterAnchorExists prüft, ob für den Katalog-Ankerpfad in mindestens einem
// unterstützten Template-Verzeichnis ein gültiges Charakter-Anker-PNG liegt.
// So bleibt die Bereitschaftsmeldung resolutionsoffen: ein 1080p-Nutzer, der
// ui-1080/characters/… erfasst hat, gilt trotz kanonischem ui/-Pfad als bereit.
func characterAnchorExists(anchorPath string) bool {
	if anchorPath == "" {
		return false
	}
	if validCharacterAnchorPNG(anchorPath) {
		return true
	}
	charactersDir := filepath.Dir(anchorPath)
	configDirectory := filepath.Dir(filepath.Dir(charactersDir))
	base := filepath.Base(anchorPath)
	for _, prof := range screen.Supported() {
		if validCharacterAnchorPNG(filepath.Join(configDirectory, prof.TemplatesSubdir, "characters", base)) {
			return true
		}
	}
	return false
}

// CharacterCatalogStore hält genau die letzte erfolgreich veröffentlichte Katalogprojektion.
type CharacterCatalogStore struct {
	mu       sync.RWMutex
	resolve  func() (CharacterCatalog, error)
	cfg      *config.Config
	settings *OperatorSettingsStore
	current  CharacterCatalog
	// saveDir ist der austauschbare dynamische Saveverzeichnis-Resolver; nil-Resolver
	// bedeutet statische Config-/Standardauflösung.
	saveDir *saveDirectoryHolder
}

// saveDirectoryHolder hält den Saveverzeichnis-Resolver thread-safe austauschbar, weil er
// erst nach der ersten Katalogprojektion vom Desktop-Wiring gebunden wird.
type saveDirectoryHolder struct {
	mu       sync.RWMutex
	resolver SaveDirectoryResolver
}

func (h *saveDirectoryHolder) set(resolver SaveDirectoryResolver) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resolver = resolver
}

func (h *saveDirectoryHolder) directory() (string, error) {
	h.mu.RLock()
	resolver := h.resolver
	h.mu.RUnlock()
	if resolver == nil {
		return "", nil
	}
	return resolver()
}

// NewCharacterCatalogStore baut die erste Katalogprojektion mit Revision 1 auf und bindet
// die statische Saveverzeichnis-Auflösung; das Desktop-Wiring kann später über
// [CharacterCatalogStore.SetSaveDirectoryResolver] die dynamische Mod-Erkennung nachbinden.
func NewCharacterCatalogStore(cfg *config.Config) (*CharacterCatalogStore, error) {
	if cfg == nil {
		return nil, fmt.Errorf("character catalog store requires config")
	}
	holder := &saveDirectoryHolder{}
	holder.set(SaveDirectoryResolverFor(cfg, nil))
	store, err := newCharacterCatalogStore(func() (CharacterCatalog, error) {
		directory, dirErr := holder.directory()
		if dirErr != nil {
			return CharacterCatalog{}, dirErr
		}
		return ResolveCharacterCatalogIn(cfg, directory)
	})
	if err != nil {
		return nil, err
	}
	store.cfg = cfg
	store.saveDir = holder
	return store, nil
}

func newCharacterCatalogStore(resolve func() (CharacterCatalog, error)) (*CharacterCatalogStore, error) {
	if resolve == nil {
		return nil, fmt.Errorf("character catalog resolver is required")
	}
	initial, err := resolve()
	if err != nil {
		return nil, err
	}
	initial.Revision = 1
	return &CharacterCatalogStore{resolve: resolve, current: cloneCharacterCatalog(initial), saveDir: &saveDirectoryHolder{}}, nil
}

// SetSaveDirectoryResolver bindet die dynamische Saveverzeichnis-Auflösung (z. B. mit
// Prozess-Mod-Erkennung) für alle folgenden Reloads; nil stellt die statische
// Config-/Standardauflösung wieder her.
func (s *CharacterCatalogStore) SetSaveDirectoryResolver(resolver SaveDirectoryResolver) {
	s.mu.RLock()
	holder := s.saveDir
	s.mu.RUnlock()
	if holder == nil {
		return
	}
	holder.set(resolver)
}

// Snapshot liefert eine defensive Kopie der letzten erfolgreichen Projektion.
func (s *CharacterCatalogStore) Snapshot() CharacterCatalog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneCharacterCatalog(s.current)
}

// BindOperatorSettings bindet die einzige persistente Profilautorität und veröffentlicht ihre erste Projektion.
func (s *CharacterCatalogStore) BindOperatorSettings(settings *OperatorSettingsStore) (CharacterCatalog, error) {
	if settings == nil {
		return CharacterCatalog{}, fmt.Errorf("character catalog operator settings are required")
	}
	s.mu.Lock()
	s.settings = settings
	s.mu.Unlock()
	return s.Reload()
}

// Reload veröffentlicht eine vollständig neu gelesene Projektion nur bei fachlicher Änderung.
func (s *CharacterCatalogStore) Reload() (CharacterCatalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.resolve()
	if err != nil {
		return cloneCharacterCatalog(s.current), err
	}
	next, err = s.projectOperatorSettings(next)
	if err != nil {
		return cloneCharacterCatalog(s.current), err
	}
	if reflect.DeepEqual(s.current.Characters, next.Characters) {
		return cloneCharacterCatalog(s.current), nil
	}
	next.Revision = s.current.Revision + 1
	s.current = cloneCharacterCatalog(next)
	return cloneCharacterCatalog(s.current), nil
}

func (s *CharacterCatalogStore) projectOperatorSettings(catalog CharacterCatalog) (CharacterCatalog, error) {
	if s.settings == nil {
		return catalog, nil
	}
	settings, err := s.settings.Snapshot()
	if err != nil {
		return CharacterCatalog{}, fmt.Errorf("load character catalog operator settings: %w", err)
	}
	for index := range catalog.Characters {
		entry := &catalog.Characters[index]
		if entry.ExpectedClass == "" || containsCharacterReason(entry.Reasons, CharacterReasonClassUnsupported) {
			continue
		}
		reasons := make([]string, 0, len(entry.Reasons)+1)
		for _, reason := range entry.Reasons {
			if reason != CharacterReasonProfileMissing && reason != CharacterReasonProfileIncompatible {
				reasons = append(reasons, reason)
			}
		}
		stored := settings.Characters[entry.Slug]
		switch {
		case stored.CharacterClass == "" && stored.CombatProfile == "":
			reasons = append(reasons, CharacterReasonProfileMissing)
		case stored.CharacterClass != entry.ExpectedClass || !isEnabledSetupProfile(s.cfg.Profiles, entry.ExpectedClass, stored.CombatProfile):
			reasons = append(reasons, CharacterReasonProfileIncompatible)
		default:
			entry.CombatProfile = stored.CombatProfile
		}
		entry.Reasons = uniqueSorted(reasons)
		entry.Selectable = len(entry.Reasons) == 0
	}
	return catalog, nil
}

func hasEnabledSetupProfile(profiles config.ProfilesConfig, characterClass string) bool {
	for _, profile := range profiles {
		if profile.Setup.Enabled && profile.CharacterClass == characterClass {
			return true
		}
	}
	return false
}

func isEnabledSetupProfile(profiles config.ProfilesConfig, characterClass, profileID string) bool {
	profile, ok := profiles[profileID]
	return ok && profile.Setup.Enabled && profile.CharacterClass == characterClass
}

func containsCharacterReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func cloneCharacterCatalog(source CharacterCatalog) CharacterCatalog {
	result := CharacterCatalog{Revision: source.Revision, Characters: make([]CharacterCatalogEntry, len(source.Characters))}
	copy(result.Characters, source.Characters)
	for index := range result.Characters {
		result.Characters[index].Reasons = append([]string(nil), source.Characters[index].Reasons...)
	}
	return result
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
