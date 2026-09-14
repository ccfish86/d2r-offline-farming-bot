package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/config"
)

// ModArgumentSource liefert das `-mod`-Startargument des laufenden D2R-Prozesses.
// Ein leerer Wert bei fehlendem Fehler bedeutet: kein Mod-Argument (Vanilla-Savepfad).
// Implementierungen müssen unsichere Werte (Pfad-Separatoren, "." , "..") bereits
// verwerfen, weil das Ergebnis als einzelnes Unterverzeichnis des Saved-Games-Roots
// joined wird.
type ModArgumentSource interface {
	ModArgument() (string, error)
}

// SaveDirectoryResolver bestimmt pro Katalog-Reload das Offline-Saveverzeichnis.
// Ein leerer Pfad bedeutet Standardauflösung über den Saved-Games-Known-Folder.
type SaveDirectoryResolver func() (string, error)

// SaveDirectoryResolverFor bündelt die autoritative Priorität der Saveverzeichnis-Auflösung:
// eine explizite Config-Angabe (`character_setup.save_directory`) gewinnt, danach das
// `-mod`-Argument des laufenden Prozesses, weil Mod-Manager wie D2RMM Offline-Saves unter
// mods\<mod> ablegen, sonst der Saved-Games-Standardpfad. Fehler der Mod-Erkennung sind
// bewusst kein Fehlerfall: Die Prozess-Commandline ist nur ein Best-Effort-Hinweis, und
// ohne ihn bleibt der fail-safe Standardpfad autoritativ; die Config bleibt der explizite
// Eskapeweg für nicht erkennbare Layouts.
func SaveDirectoryResolverFor(cfg *config.Config, mod ModArgumentSource) SaveDirectoryResolver {
	return func() (string, error) {
		if configured := strings.TrimSpace(cfg.CharacterSetup.SaveDirectory); configured != "" {
			absolute, err := filepath.Abs(configured)
			if err != nil {
				return "", fmt.Errorf("resolve configured character save directory: %w", err)
			}
			return absolute, nil
		}
		if mod == nil {
			return "", nil
		}
		argument, err := mod.ModArgument()
		if err != nil || argument == "" {
			return "", nil
		}
		root, err := savedGamesDirectory()
		if err != nil {
			return "", fmt.Errorf("resolve Windows Saved Games directory: %w", err)
		}
		return filepath.Join(root, "Diablo II Resurrected", "mods", argument), nil
	}
}
