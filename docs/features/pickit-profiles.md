# Pickit-Profile und Assignments

## Überblick

Abschnitt 13.4 ersetzt die drei routenspezifischen NIP-Dateien durch globale, revisionierte YAML-Profile und genau eine lokale Assignment-Autorität pro Charakter und Route. Profile enthalten geordnete Regeln mit stabilen IDs und den Aktionen `keep` oder `sell`; die geordnete Assignment-Kette bleibt First-Match-autoritativ.

## Ort im Code

- **Paket:** `internal/app/`
- **Einstieg:** `NewPickitProfileService`, `NewPickitAssignmentStore`
- **Wichtige Dateien:** `pickit_store.go`, `phase13_contract.go`
- **Profile:** `configs/pickit/profiles/*.yaml`
- **Assignment:** `configs/pickit-assignments.local.yaml`
- **Schema-Beispiel:** `configs/pickit-assignments.example.yaml`

## Funktionalität

### Profilservice

`PickitProfileService` lädt YAML mit strikter Feldprüfung und validiert Schema, positive Revision, unveränderliche Slug-ID, eindeutige Regel-IDs, Aktionen, ein nicht negatives `max_owned`, Parserausdruck und Katalogreferenzen vor jedem Schreiben. Create, Update, Duplicate und Delete verwenden dieselbe Validierung. Neue und duplizierte Profile beginnen bei Revision `1`; eine echte Änderung erhöht genau um eins. Eine idempotent wiederholte, bereits bestätigte Änderung erzeugt keine weitere Revision.

Schreiben erfolgt im Zielverzeichnis über temporäre Datei, Flush, Close, atomischen Replace und anschließendes Re-Read. Ein Fehler vor dem Replace lässt die vorige Datei unverändert. Eine Profil-ID kann nicht umbenannt werden. Ohne bestätigte Kaskade ist Delete nur möglich, wenn keine Assignment-Liste die ID referenziert. Die bestätigte Kaskade entfernt alle Referenzen in einer Revision und stellt das vorherige Manifest wieder her, falls das anschließende Profil-Löschen fehlschlägt.

### Regelzeile im Editor

Jede Regelzeile zeigt Titel und Kurzzeile. Regeln, die der Regelbauer nicht beschreiben kann (etwa `[stat:80] >= 7`), zeigen den Pickit-Text als Kurzzeile; ein gesetztes `max_owned` erscheint bei jeder Regel als Zusatz. Die Detail-Schaltfläche der Zeile öffnet Pickit-Text und Höchstmenge direkt in der Regel und ersetzt damit den Umweg über „Pickit-Text bearbeiten“. Änderungen bleiben Entwurf bis „Profil speichern“, und ein bearbeiteter Text verliert bis zum nächsten Laden seine Kurzbeschreibung.

### Assignment-Store

`PickitAssignmentStore` persistiert eine globale positive Revision und pro `(character, route)` eine nicht leere, geordnete, duplikatfreie Profilliste. Charaktere sind case-insensitiv eindeutig; die intern weiterhin als Run-IDs bezeichneten Routenschlüssel stammen aus der Registry und jede Profilreferenz muss beim Laden und Schreiben existieren. Replace ist revisionsgebunden, atomisch und bei bereits erreichtem Zielzustand idempotent.

Abschnitt 16.2 ergänzt `EnsureMissingDefaults`. Die Operation lädt und validiert das Manifest genau einmal unter dem Storelock, verwendet einen vorhandenen Charakterschlüssel case-insensitiv oder legt die bestätigte Header-Schreibweise neu an und kopiert ausschließlich vollständig fehlende Run-Ketten. Jede vorhandene nicht leere Benutzerkette bleibt strukturell und in ihrer Reihenfolge unverändert. Mehrere Ergänzungen erhöhen die globale Revision zusammen exakt einmal; ohne Ergänzung bleibt auch bei einem idempotenten Retry die Revision unverändert. Ein bereits ungültiges Manifest mit leerer Kette wird nicht repariert.

`Resolve` kompiliert die Profil- und YAML-Regelreihenfolge zu genau einer gemeinsamen Action Policy. Pickup, Stash und Cain/Akara werten denselben First-Match-Gewinner und dessen `keep`- oder `sell`-Aktion aus; eine zweite Sell-Teilpolicy existiert nicht.

Eine Regel kann optional `max_owned` tragen: Erreicht der Inventarbestand des passenden Codes diese Menge, verwirft `Filter.Decide` den Bodenfund mit dem Decision-Grund `pickup_limit_reached`, statt einen Pickup-Kandidaten zu bilden; `0` bleibt unbegrenzt. Stücke in geschützten Gitterzellen (`inventory_lock`) zählen nicht in diesen Bestand: sie sind vom Operator bewusst gesperrt und dürfen eine Obergrenze nicht erreichen, nur der Bestand außerhalb der Sperre deckelt Bodenfunde. Das Profil `lk-superchests` deckelt damit Stadt-Schlüssel (`city-keys`) auf 4, die Zauber-Puffer (`charm-high`, `charm-hold`) auf je 3 und den Juwelen-Puffer (`jewel-hold`) auf 4; die Nachkaufmenge der Schlüssel bleibt `town.KeyRestockTarget`.

### Einmalige Migration

Die versionierten Startprofile sind:

- `gems`: makellose/perfekte Gems und Schädel, `keep`
- `keys`: Key of Terror (`pk1`), Key of Hate (`pk2`) und Key of Destruction (`pk3`), jeweils `keep`
- `countess-standard`: Runen und Rejuvenation Potions, `keep`
- `mephisto-standard`: Exceptional-/Elite-Set/Unique, `sell`
- `lk-superchests`: Io bis Zod (`r16`–`r33`), Eliteset/-Unique sowie kleine und große Zauber (`scha`, `lcha`) mit Wertefilter (`charm-high`, inkl. +4 auf alle Resistenzen und +3 maximaler Schaden), `keep`; `charm-trash` verkauft identifizierte Zauber ohne hohen Wert, `charm-hold` hebt unidentifizierte Zauber bis zur Stadtbewertung auf. Juwelen (`jewl`) folgen demselben Muster: `jewel-high` behält 15 % Angriffstempo, 40 % erhöhten Schaden, 10 % auf alle Resistenzen oder 10 % Tempo mit 25 % Schaden, `jewel-hold` hebt unidentifizierte Juwelen auf, `jewel-trash` verkauft den Rest.
- Das optionale Abnahmeprofil `tal-rasha` ist nach Phase 13 nicht Teil der versionierten Produktprofile. Es kann bei Bedarf über den Editor neu angelegt werden.

Die Entwickler-Defaults für `MrBones` lauten Countess `[gems, keys, countess-standard]`, Mephisto `[gems, mephisto-standard]`, Lower Kurast `[gems, lk-superchests]` sowie Summoner und Nihlathak jeweils `[gems, keys]`. Damit bleibt die charakterisierte Pickup-/Keep-/Sell-Matrix der bestehenden Runs erhalten und beide Key-Runs verwenden dasselbe Profil für `pk1`/`pk2`/`pk3`. `Uber` bleibt als etablierter D2R-Eigenname für Uber Tristram und dessen Schlüssel unübersetzt; Lower Kurast hält keine Uber-Schlüssel. Das versionierte Beispiel referenziert ausschließlich vorhandene Produktprofile.

`runs.definitions.*.loot.pickup_file`, `sell_file` und die drei alten NIP-Policy-Dateien sind entfernt. Ein altes `loot`-Run-Schema wird mit einem konkreten Migrationshinweis abgelehnt und niemals still als Fallback gelesen.

### Stat-Vergleich in Regeln

`[stat:<id>]` vergleicht den **angezeigten** Wert einer itemstatcost-Zeile, nicht den Rohwert der Stat-Liste. Die Zeilen mit `ValShift = 8` (`hitpoints` 6, `maxhp` 7, `mana` 8, `maxmana` 9, `stamina` 10, `maxstamina` 11, `item_hp_perlevel` 216, `item_mana_perlevel` 217) liegen im Speicher als 8.8-Festkommazahl vor und werden vor dem Vergleich um acht Bit verschoben; alle übrigen Zeilen bleiben unverändert. `[stat:7] >= 20` verlangt damit tatsächlich 20 Leben. Vor dieser Korrektur traf die Regel jeden kleinen Zauber mit mindestens 1 Leben, weil der Rohwert dem 256-fachen entsprach. Die Tabelle `statFixedPointShift` wird durch `TestStatFixedPointShiftMatchesItemStatCost` gegen `.tmp/d2r-excel/itemstatcost.txt` belegt; fehlt der Extrakt, bleibt der Test aus.

## Datenmodell

| Typ | Rolle |
|---|---|
| `PickitProfileDocument` | Persistentes Profil mit Schema, Revision, ID, Name und Regeln |
| `PickitProfileRuleDocument` | Stabile Regel-ID, Aktion, kanonischer Ausdruck und optionales `max_owned`-Limit |
| `PickitAssignmentManifest` | Globale Revision und geordnete Zuordnungen |
| `EffectivePickitPolicy` | Eine kompilierte Action Policy plus Assignment-Revision, Profilrevisionen und Profilreihenfolge |

## Operator / CLI

Die lokale Core-API besitzt CRUD, Validierung, Vorschau, Assignment sowie Import/Export. Vor jeder Session-Run-Generation wird eine neue Policy vollständig kompiliert und erst danach atomar aktiviert; ein Reload-Fehler lässt den vorherigen Snapshot unverändert und stoppt den nächsten Run fail-closed. Passive Diagnosemodi ohne bestätigten Charakterkontext erhalten weiterhin eine leere Policy und lesen keine Legacy-Datei.

Die Desktop-Oberfläche verwendet eine gemeinsame Pickit-Arbeitsfläche für Profilbibliothek, Regeln und Zuordnungen. Der Regel-Builder bietet Katalogsuche, Schnellregeln und eine durchsuchbare Itemtyp-Mehrfachauswahl; vollständige Pickit-Ausdrücke bleiben unter „Erweitert“ einzeln editierbar. Profile können angelegt, umbenannt und dupliziert werden, Regeln lassen sich ordnen und nach dem letzten Entfernen lokal wiederherstellen. Profilzuordnungen werden pro Charakter und Route geordnet. Nicht zugeordnete Profile werden ohne zusätzlichen Dialog gelöscht. Beim Löschen eines verwendeten Profils nennt ein Bestätigungsdialog alle betroffenen Zuordnungen und entfernt sie nach ausdrücklicher Zustimmung automatisch. Eine Item-Vorschau und ein Regeltest-Dialog sind nicht Teil der Oberfläche.

## Abhängigkeiten

- `internal/loot` für Parser, Aktionen und Trace
- `internal/world` indirekt über kataloggebundene Parserreferenzen
- `gopkg.in/yaml.v3` für striktes YAML
- vorhandenes Windows-sicheres `writeAtomicYAML`/`replaceFile`

## Grenzen

- Ein laufender Run übernimmt keine Profiländerung; Aktivierung erfolgt ausschließlich an der nächsten validierten Run-Grenze.
- NIP-Import/-Export ist ein begrenzter Transport für unterstützte Ausdrücke und niemals eine persistente zweite Autorität.
- Persistente Profilhistorie, ein sitzungsübergreifendes Undo, Cloud-Sync und Queue-Positions-spezifische Overrides sind nicht Bestandteil von Phase 13. Die Oberfläche kann ausschließlich das zuletzt lokal entfernte Regelobjekt vor dem Speichern wiederherstellen.

## Verwandte Features

- [Phase-13-Core-Vertrag](phase-13-core-contract.md)
- [Pickit Engine](pickit-engine.md)
- [Pickit-API und sichere Run-Grenze](pickit-api.md)
- [Loot Decision Pipeline](loot-decision-pipeline.md)
- [Session-Lifecycle](session-lifecycle.md)
- [Charaktereinrichtung](character-setup.md)

---
*Zuletzt aktualisiert: 23. August 2026*
