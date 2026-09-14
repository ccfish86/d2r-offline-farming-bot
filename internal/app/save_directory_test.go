package app

import (
	"errors"
	"path/filepath"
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
