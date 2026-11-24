package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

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
//
// Das `-mod`-Argument wird über Resolver-Aufrufe hinweg zwischengespeichert, weil die
// Commandline nur bei angehängtem Prozess lesbar ist: Der Capture-Assistent detacht D2R
// nach dem Screenshot, während danach noch Katalog-Reloads anstehen. Ohne Cache fiele die
// Auflösung in diesem Moment still auf den Standardpfad zurück, obwohl der Spielstand
// unter mods\<mod> liegt. Der Cache hält den letzten erfolgreich gelesenen Wert (auch
// `""` für Vanilla); Fehler ohne jemals erfolgreichen Read bleiben der fail-safe
// Standardpfad. Der eigene Mutex ist nötig, weil der [saveDirectoryHolder] den Resolver
// bewusst außerhalb seiner Sperre aufruft.
func SaveDirectoryResolverFor(cfg *config.Config, mod ModArgumentSource) SaveDirectoryResolver {
	var (
		cacheMu    sync.Mutex
		cachedMod  string
		haveCached bool
	)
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
		cacheMu.Lock()
		argument, err := mod.ModArgument()
		if err == nil {
			cachedMod = argument
			haveCached = true
		} else if haveCached {
			argument, err = cachedMod, nil
		}
		cacheMu.Unlock()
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
