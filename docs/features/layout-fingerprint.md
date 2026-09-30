# Layout-Fingerprint

## Überblick

Phase 6.1d erzeugt einen deterministischen Fingerabdruck des aktuell beobachtbaren lokalen Kartenlayouts. Eine Route darf später erst Input ausführen, wenn ihr gespeicherter Fingerprint reproduziert wurde.

## Ort im Code

- **Paket:** `internal/pathing`
- **Einstieg:** `pathing.BuildLayoutFingerprint`
- **Wichtige Dateien:** `layout_fingerprint.go`, `layout_fingerprint_test.go`, `layout_fingerprint_match.go`, `route_compatibility.go`
- **CLI-Diagnose:** `--pathing-test inspect:layout`

## Datenmodell

`LayoutFingerprint` enthält Schemaversion, Area-ID, Spielerposition als Diagnose, Anzahl stabiler Anker und SHA-256-Hash. Der kanonische Hash verwendet Area-ID sowie sortierte semantische IDs und World-Koordinaten stabiler Waypoints, Countess-Good-Chests, Stash-Objekte, Permanent Portals und Entrances. Supertruhen und Hüttengestelle sind keine Anker: Mode und Sichtbarkeit ändern sich während eines Laufs.

UnitIDs, Pointer, Zeitstempel, Monster, Items und Spielerposition werden nicht gehasht. Damit bleibt derselbe Layoutanker trotz neuer Laufzeit-IDs und kleiner manueller Bewegung stabil.

## Fehlerverhalten

- Ungültiger oder nicht In-Game befindlicher World-State: `ErrLayoutStateInvalid`.
- Keine sichtbaren stabilen Anker: `ErrLayoutAnchorsUnavailable`.
- Playback-Vertrag: fehlender Fingerprint führt zu `route_layout_unverified`, Abweichung zu `route_layout_mismatch`; beides vor dem ersten Input.

## Feldroute: tolerante Strukturanker-Prüfung

Der gesamte Snapshot-Hash ist für Feldgebiete zu fragil: lootbare Good-Chests und ferne Entrances erscheinen je nachdem, welche Zellen um den Spieler aktiv geladen sind, und wechseln so zwischen Läufen desselben Spiels. Neuaufnahmen persistieren daher im Route-Binding eine gefilterte Strukturankerliste (`RouteLayoutFingerprint.Anchors` via `StructuralRouteAnchors`: nur Waypoints und Entrances). `ValidateRoutePrecheck` prüft solche Bindings gegen denselben `map_seed`, Area und Version und verlangt über `MatchRouteStructuralAnchors`, dass jeder aufgenommene Waypoint innerhalb von `FieldRouteAnchorToleranceTiles` wiederfindbar ist; aufgenommene Entrances werden nur bei tatsächlichem Ladestatus geprüft, zusätzliche Live-Anker ignoriert. Fehlender Waypoint, abweichender Seed oder falsche Area sperren weiterhin fail-closed. Legacy-Bindings ohne `anchors` bleiben bei exakter SHA-256-Gleichheit.

## Operator / CLI

`--pathing-test inspect:layout` ist read-only. Der Modus loggt den Hash nur bei Änderung sowie Area, Spielerposition, Ankerzahl und die kanonischen Ankerzeilen (`o:<txtFileNo>:<x>,<y>` bzw. `e:<txtFileNo>:<kind>:<x>,<y>`). Für vergleichbare Messungen positioniert der Operator den Charakter an demselben stabilen Startanker.

## Live-Abnahme

Am 11.07.2026 reproduzierten zwei getrennte Nightmare-Spiele mit `MrBones` am Black-Marsh-Waypoint exakt denselben Fingerprint `c233f9b137a09e07e3b8d0d2fc02c74103bbc54e42ff89e57d9592a6024fb51c`. Das Hell-Layout ergab `c8b942fbe3c30b921caa6fdd1d9da3a2207f7934325788685ac154dc432e3b8c` und wurde damit eindeutig getrennt.

## Verwandte Features

- [Read-only Game Identity](game-identity.md)
- [Offline-Difficulty-Auswahl](offline-difficulty-selection.md)
- [Route Recording und Playback](route-recording-playback.md)

---
*Zuletzt aktualisiert: 2026-09-30*
