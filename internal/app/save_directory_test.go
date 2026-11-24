package app

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
)

type fakeModArgumentSource struct {
	argument string
	err      error
}

func (f fakeModArgumentSource) ModArgument() (string, error) { return f.argument, f.err }

func TestSaveDirectoryResolverForPrefersConfiguredDirectory(t *testing.T) {
	cfg := &config.Config{}
	cfg.CharacterSetup.SaveDirectory = t.TempDir()
	resolver := SaveDirectoryResolverFor(cfg, fakeModArgumentSource{argument: "D2RMM"})

	directory, err := resolver()
	if err != nil {
		t.Fatal(err)
	}
	if directory != filepath.Clean(cfg.CharacterSetup.SaveDirectory) {
		t.Fatalf("directory = %q, want configured %q", directory, cfg.CharacterSetup.SaveDirectory)
	}
}

func TestSaveDirectoryResolverForUsesModArgumentBelowSavedGames(t *testing.T) {
	cfg := &config.Config{}
	resolver := SaveDirectoryResolverFor(cfg, fakeModArgumentSource{argument: "D2RMM"})

	directory, err := resolver()
	if err != nil {
		t.Fatal(err)
	}
	root, rootErr := savedGamesDirectory()
	if rootErr != nil {
		t.Fatal(rootErr)
	}
	want := filepath.Join(root, "Diablo II Resurrected", "mods", "D2RMM")
	if directory != want {
		t.Fatalf("directory = %q, want %q", directory, want)
	}
}

func TestSaveDirectoryResolverForFallsBackToStandardPath(t *testing.T) {
	sources := []fakeModArgumentSource{
		{argument: ""},
		{err: errors.New("not attached")},
	}
	for _, source := range sources {
		directory, err := SaveDirectoryResolverFor(&config.Config{}, source)()
		if err != nil {
			t.Fatal(err)
		}
		if directory != "" {
			t.Fatalf("directory = %q, want empty standard-path marker", directory)
		}
	}
}

// mutableModArgumentSource erlaubt es, den Wechsel von "Prozess angehängt" zu
// "detacht" innerhalb eines Tests zu simulieren.
type mutableModArgumentSource struct {
	mu       sync.Mutex
	argument string
	err      error
}

func (m *mutableModArgumentSource) ModArgument() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.argument, m.err
}

func (m *mutableModArgumentSource) set(argument string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.argument = argument
	m.err = err
}

// TestSaveDirectoryResolverForKeepsCachedModArgumentAfterDetach sichert den Fall ab,
// dass die Commandline nach dem Detach im Capture-Assistenten nicht mehr lesbar ist:
// Der zuletzt erfolgreich gelesene Mod-Pfad muss weiter aufgelöst werden.
func TestSaveDirectoryResolverForKeepsCachedModArgumentAfterDetach(t *testing.T) {
	root, rootErr := savedGamesDirectory()
	if rootErr != nil {
		t.Fatal(rootErr)
	}
	source := &mutableModArgumentSource{argument: "D2RMM"}
	resolver := SaveDirectoryResolverFor(&config.Config{}, source)
	want := filepath.Join(root, "Diablo II Resurrected", "mods", "D2RMM")

	directory, err := resolver()
	if err != nil {
		t.Fatal(err)
	}
	if directory != want {
		t.Fatalf("directory = %q, want %q", directory, want)
	}

	source.set("", errors.New("process not attached"))
	directory, err = resolver()
	if err != nil {
		t.Fatal(err)
	}
	if directory != want {
		t.Fatalf("directory after detach = %q, want cached %q", directory, want)
	}
}

// TestSaveDirectoryResolverForRefreshesCachedVanillaRead stellt sicher, dass ein
// erfolgreicher Vanilla-Read (`""`) den Cache überschreibt und ein späterer Fehler
// keinen veralteten Mod-Pfad zurückbringt.
func TestSaveDirectoryResolverForRefreshesCachedVanillaRead(t *testing.T) {
	source := &mutableModArgumentSource{argument: "D2RMM"}
	resolver := SaveDirectoryResolverFor(&config.Config{}, source)
	if _, err := resolver(); err != nil {
		t.Fatal(err)
	}

	source.set("", nil)
	directory, err := resolver()
	if err != nil {
		t.Fatal(err)
	}
	if directory != "" {
		t.Fatalf("directory = %q, want standard-path marker after vanilla read", directory)
	}

	source.set("", errors.New("process not attached"))
	directory, err = resolver()
	if err != nil {
		t.Fatal(err)
	}
	if directory != "" {
		t.Fatalf("directory = %q, want standard-path marker from cached vanilla read", directory)
	}
}
