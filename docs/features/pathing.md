# Pathing (Teleport-Navigation)

## Überblick

Phase 4.3: Bewegung **ausschließlich per Teleport** nach dem Koolo-Modell — eine feste, spieler-zentrierte isometrische Projektion liefert grobe Bildschirmkoordinaten; **Präzision** für Entity-Klicks kommt aus einem geschlossenen **Hover-Feedback-Loop** aus dem Speicher. Zielerreichung wird primär über den Area-Wechsel (`world.State.Area.ID`) erkannt; Stuck-Detection bricht festgefahrene Navigation ab.

**Kein Memory-Camera-Ansatz:** Der frühere Plan, die Viewport-Origin per Reverse Engineering aus dem Speicher zu lesen, ist verworfen. Keine öffentliche Referenz (d2go, MapAssist, Koolo) liest eine Kamera aus dem Speicher, und manuelles RE pro D2R-Patch ist für dieses Projekt nicht leistbar. Koolo beweist, dass es ohne geht.

## Ort im Code

- **Paket:** `internal/pathing/`
- **Einstieg:** `app.New()` → `pathing.NewNavigator(log, pathing.Deps{Input, Bindings, Config})`; CLI `--pathing-test` in [`internal/app/pathing_test_mode.go`](../../internal/app/pathing_test_mode.go)
- **Wichtige Dateien:**
  - `transform.go` — `Projector`-Interface, `RelativeProjector` (Koolo-Formel)
  - `click.go` — `EntityClicker` (Spiral + Hover-Feedback-Loop)
  - `teleport.go` — `TeleportMover` via `CastSkillAt(Teleport)` aus YAML-Bindings
  - `stuck.go` — `StuckDetector` (Positions-/Area-Fortschritt, Timeout)
  - `explore.go` — `ExplorePlanner` (bearing-first, entity nur nah)
  - `navigator.go` — `Navigator`-State-Machine (`Start`/`Tick`/`Active`/`LastResult`/`Reset`)
  - `types.go` — `Goal`, `GoalKind`, `NavStatus`, `NavResult`, `NavTickResult`
  - `config.go` — `pathing.Config` mit `Validate()` und Defaults
  - `internal/memory/hover.go` — `HoverState`, 12-Byte-Hover-Read
  - `internal/world/hover.go` — `HoverInfo`, `Matches(unitType, unitID)`
  - `internal/world/area_parse.go` — `ParseAreaSpec` für CLI-Specs
- **Config:** `configs/config.example.yaml` → Abschnitt `pathing:`

## Funktionalität

### Relative Projektion (Koolo-Modell)

```text
dx = targetX − playerX;  dy = targetY − playerY   (signed)
clientX = playable_center_x·W + (dx − dy)·tile_width
clientY = playable_center_y·H + (dx + dy)·tile_height
```

Defaults `19.8` / `9.9` und `playable_center 0.5/0.52` sind für **1280×720 windowed** kalibriert. Bei abweichender Client-Größe loggt der Bot beim Fenster-Bind eine Warnung (kein Hard-Fail). Teleport-Casts von `TeleportMover` und Combat-`TeleportToward` klemmen die Client-Y auf höchstens 74 % der Fensterhöhe, damit RMB nicht ins untere HUD (Gürtel) fällt. Hammer-Aim und Force-Move nutzen diesen Clamp nicht.

### Hover-Feedback-Loop (EntityClicker)

Die Projektion liefert nur den **Startpunkt** — geklickt wird erst nach Bestätigung aus dem Speicher:

1. Distanz-Gate: Ziel weiter als `max_entrance_click_distance` → `too_far` (Navigator nähert erst an)
2. Projektion von `target.Position − anchor_offset_tiles` (Klickpunkt = sichtbarer Körper, nicht Boden-Tile)
3. Probe-Offset für Versuch N: zuerst die kalibrierten `preferred_offsets`, danach die archimedische Spirale (`spiral_step` Grad pro Versuch)
4. `MoveTo(clientX, clientY)`
5. Nächster Tick: `state.Hover` matcht **UnitID und UnitType** → `Click(left)` → `hit`
6. Nach `max_hover_attempts` ohne Match → `hover_not_found` — **kein blinder Klick**. Für `unit_type=object` wechselt der Loop vorher auf den nächsten Anker aus `anchor_offset_tiles_sweep` und erhält dort erneut ein volles `max_hover_attempts`-Budget; erst wenn alle Phasen verbraucht sind, endet er als `hover_not_found`. Das Warn-Log nennt `hovered`, `hover_unit_type`, `hover_unit_id`, `attempts`, `total_probes`, `sweep_phases`, `anchor_offset_tiles`, `base_client_x/y`, den zuletzt versuchten Offset und die letzten 16 Probe-Punkte (`probe_trajectory`), damit ein verdeckter Sprite von einem reinen Miss unterscheidbar ist und die tatsächlich abgedeckte Fläche nachvollzogen werden kann.

**Anker-Sweep nur für Objekte.** `anchor_offset_tiles_sweep` (Default `[0, 4]`, maximal 4 Einträge à `0..8` Tiles) verschiebt die Projektionsbasis vor der Spirale. Es gilt ausschließlich für Ziele mit `unit_type=object`; Monster-, Item- und Entrance-Ziele behalten das bisherige Budget. Jede Phase startet mit `entity click anchor sweep` (INFO) und wird im Abschluss-Log mitgezählt.

**Nachprobe nach bestätigtem Klick.** `ClickTarget.ProbeBudget` begrenzt den Loop auf dieses Budget und schaltet die Anker-Phasen ab; der erste Probe startet dabei exakt auf dem zuletzt bestätigten Klickpunkt (`hitOffsetX/Y`, `hitAnchorTiles`). Der Truhen-Adapter setzt es für jeden erneuten Klick auf ein bereits bedientes Objekt: Dessen Körper ist nach dem Öffnen meist nicht mehr anhoverbar, ein voller 3×15-Sweep kostet nur Sekunden ohne neue Information. Ohne Budget (`0`) bleibt das konfigurierte Verhalten unverändert.

**Begrenzte Erholung am Stadt-Wegpunkt.** Meldet der Klick-Loop `hover_not_found`, läuft `TickTownWaypoint` bis zu zweimal näher an das Objekt heran (`waypointCloseInTiles = 4`), setzt den Clicker zurück und versucht den Klick erneut (`town waypoint hover recovery`, WARN). Erst nach erschöpftem Budget endet der Schritt wie bisher als `hover_not_found`.

**Alternativer Abschluss (Confirm-Hook):** `ClickTarget.Confirm` ersetzt in Schritt 5 den Linksklick, wenn die Zielaktion einen Skill braucht — derzeit Telekinese der Zauberin an Truhen und Gestellen. Der Hook läuft nur bei bestätigtem Hover und darf das Cursor-Ziel nicht verändern. Liefert er `sent=false` ohne Fehler (z. B. Skill-Auswahl noch nicht bestätigt), bleibt der bestätigte Hover stehen, das Mausziel wird **nicht** neu gesucht und der Versuch **nicht** verbraucht; der Tick liefert `pending`. Ein Fehler bricht den Loop als Fehler ab; das Log führt dann `click=confirm` statt `click=left_click`.

### Kalibrierte Hover-Offsets

Ein bestätigter Klick loggt den Offset, der tatsächlich funktioniert hat:

```text
entity click confirmed target="Jungle Chest" unit_id=1234 offset_ref_x=7 offset_ref_y=-13
                        probe_scale=1.5 client_width=1920 client_height=1080 hover_attempt=2
```

- `offset_ref_x/y` ist der **Referenzpixel-Offset** zum projizierten Anker bei 1280 px Client-Breite; `offset_ref_x * probe_scale` ergibt den gesendeten Client-Pixel-Offset. Damit sind 720p- und 1080p-Messungen direkt vergleichbar.
- Die Werte gehen in `pathing.click.preferred_offsets` (`{x, y}`-Liste, maximal `max_hover_attempts` Einträge, Betrag ≤ 128 Referenzpixel). Der Click-Loop versucht sie vor der Spirale und skaliert sie mit der Client-Breite wie die Spirale; eine leere Liste behält das reine Spiralverhalten.
- Gilt nur für Objektklicks. `newCombatAdapter` verwirft die Liste für Monster-Zielen, weil bewegte Sprites bei Versuch 0 auf den projizierten Anker zielen.
- Kandidaten aus dem Log nach Offset gruppieren (gleicher `target`/`unit_type`), nicht den Einzelwert eines Ausreißers übernehmen.

Der Hover-Offset kommt — wie UnitTable und UI — per **Signature-Scan** (d2go-Pattern) aus `ScanProbeOffsets`. Schlägt der Scan fehl, bleibt `Hover=0`: Lesen ist fail-open (`HoverState` leer), Klicken fail-closed (nie ohne Bestätigung).

### Hover-Datenfluss

`memory.HoverState` (12-Byte-Buffer bei `moduleBase+Hover`: uint16 `is_hovered`, `+0x04` `unit_type`, `+0x08` `unit_id`) → `Snapshot.Hover` → `world.State.Hover` (`HoverInfo`). Entities (Objects/Entrances/Monsters) tragen zusätzlich `IsHovered`, gematcht über UnitID **und** UnitType (1=monster, 2=object, 5=entrance — wie d2go).

### Gebietswechsel — zwei Mechanismen

| Übergang | Beispiel | Strategie | Präzision |
|----------|----------|-----------|-----------|
| **Outdoor-Grenze** | Blood Moor → Black Marsh | Bearing Richtung Rand; Erfolg = `Area.ID` | grob (Projektion genügt) |
| **Town-Ausgang** | Rogue Encampment → Blood Moor | Bearing zum Ausgang | grob |
| **Entrance-Unit** | Marsh → Tower (ID 10), Catacombs Up/Down | annähern bis `distance ≤ max_entrance_click_distance`, dann EntityClicker | präzise via Hover |
| **Waypoint-Object** | Town → Marsh (Object-Klick) | `NearestObject(Waypoint)` → EntityClicker | präzise via Hover |

### Navigator-State-Machine

`NavStatus`: `idle` → `moving`/`exploring` → `clicking` → `arrived` | `stuck` | `failed`.
`NavResult.Reason`: leer (Erfolg) | `stuck` | `hover_not_found` | `cancelled` | `invalid_goal` | `projection_failed`.

- **Explore bearing-first:** rotierende Kompass-Richtungen (`bearing_count`, Default 8) mit `step_distance_tiles`; Area-Wechsel resettet den Bearing-Index
- **Cast-Auswertung mit Settle-Zeit:** Nach einem Teleport-Cast wartet der Navigator bis zu 500 ms (`teleportSettleTimeout`) auf die Positionsänderung im Speicher (Cast-Animation ist FCR-abhängig). Fortschritt ≥ `stuck_progress_tiles` wird sofort bestätigt (schnelles Cast-Chaining); erst nach Ablauf der Settle-Zeit ohne Bewegung gilt der Cast als blockiert und die Richtung rotiert. Ohne diese Wartezeit würde jeder Cast fälschlich als blockiert gewertet und der Bot teleportiert im Kreis
- **Entity-Modus** nur, wenn `goal.ViaEntrance` gesetzt ist und die Entrance näher als `max_entrance_click_distance` liegt; sichtbare, aber noch zu entfernte Entrances werden als `entity_approach` priorisiert und per Teleport angenähert
- **Stuck:** weder Positions-Delta ≥ `stuck_progress_tiles` noch Area-Wechsel innerhalb `stuck_timeout_ms` → `reason=stuck`; das Log enthält `player_mana` (Teleport ohne Mana erkennbar)
- Ticks bei `Phase != in_game` (Loading) werden übersprungen; Pausen zählen nicht als Stuck-Zeit
- Teleport-Casts sind über `move_interval_ms` gedrosselt (Default 200 ms). Werte unter der Cast-Frame-Zeit des Spiels sind unschädlich: Das Spiel verwirft den überzähligen Klick, der Charakter bewegt sich mit dem letzten akzeptierten Cast weiter.

## Datenmodell

### YAML-Config (`pathing:`)

```yaml
pathing:
  stuck_timeout_ms: 8000
  stuck_progress_tiles: 3
  move_interval_ms: 200
  arrival_distance: 15
  projection:
    playable_center_x: 0.5
    playable_center_y: 0.52
    tile_width: 19.8
    tile_height: 9.9
  click:
    max_hover_attempts: 15
    spiral_step: 40
    anchor_offset_tiles: 2
    anchor_offset_tiles_sweep: [0, 4]   # nur object-Ziele, je 0..8 Tiles, max. 4
    # preferred_offsets:
    #   - {x: 7, y: -13}
  chest:
    telekinesis_distance_tiles: 18   # 0 = 18, negativ = aus
  explore:
    bearing_count: 8
    step_distance_tiles: 25
    max_entrance_click_distance: 15
```

Fehlende Keys erhalten die obigen Defaults (`applyDefaults`); ungültige Werte brechen den Start ab (`validate` in config + `pathing.Config.Validate()`).

### Skill-Bindings (Abhängigkeit Phase 3.6)

Teleport wird über den Charakter-Loadout (`profile_bindings` → Teleport-F-Key) gecastet — keine Kalibrierung, keine Sorc-Hardcodierung. `BindingsPrecheck` erzwingt beim Start: Teleport im Loadout und Cast auf RMB (Hard-Stop), Town Portal nur Warnung. Für `hover:watch` (read-only) entfällt der Precheck.

Telekinese (`Telekinesis`, Skill-ID 43) ist kein Start-Gate: Der Truhen-Adapter in `internal/app` nutzt sie nur bei `character_class: sorceress`, wenn der Charakter-Loadout einen Rechtsklick-Slot dafür hat. Fehlt die Bindung, schaltet der Adapter den Hook beim ersten Fehlversuch ab und öffnet weiter mit Hinlaufen plus Linksklick.

Derselbe Adapter (`app.remoteTelekinesis`) hängt seit der Wegpunkt-Erweiterung auch an `pathing.WaypointActions` (`SetCaster`). Liegt der Stadt-Wegpunkt jenseits von `pathing.waypoint.max_click_distance`, aber innerhalb von `pathing.chest.telekinesis_distance_tiles`, bestätigt der Executor erst den Hover und triggert das Menü dann per Rechtsklick-Skill statt hinzulaufen. Solange die Skill-Auswahl noch läuft, bleibt der Hover bestehen und es wird kein Klick gesendet; der erste fehlgeschlagene Cast lässt den Executor einmalig auf Hinlaufen plus Hover-Linksklick zurückfallen (Feld `casterMissed`, von `Reset()` gelöscht).

Bleibt der Anlauf zum Stadt-Wegpunkt hängen — etwa am Beckenrand der Kurast-Docks, wo Force Move wiederholt auf dieselbe unpassierbare Stelle zeigt —, endet der Schritt nicht mehr sofort mit `too_far`: Der Executor tippt einmalig das sichtbare Wegpunkt-Objekt ohne Distanz-Gate an (Felder `farClickTried`/`farClickAt`). Ein Objektklick lässt den Charakter zum Wegpunkt laufen und ihn ansprechen; die anschließenden Ticks warten über `town_walk.settle_timeout_ms` auf stabile Memory-Positionen und öffnen das Menü danach im normalen Hover-Gate. Erst wenn der Klick den Charakter nachweislich nicht in Klick-Reichweite bringt (`town waypoint walk-to-object click did not arrive`), bleibt `too_far` der Abschluss.

## Operator / CLI

```powershell
# Kalibrier-Hilfe: einmaliger Teleport auf Weltkoordinate, loggt client_x/y
go run ./cmd/d2rbot --pathing-test teleport:5000,5000

# Slice-2-Validierung: Hover-Wechsel beim manuellen Mausführen loggen (read-only)
go run ./cmd/d2rbot --pathing-test hover:watch

# Stufe A: Bearing-Explore bis Area-Wechsel
go run ./cmd/d2rbot --pathing-test move-area:black_marsh

# Stufe B: Hover-Loop-Klick auf Waypoint/Entrance
go run ./cmd/d2rbot --pathing-test click-entity:waypoint
go run ./cmd/d2rbot --pathing-test click-entity:entrance

# Act-1-Town-Graph: layoutgebundene Kante aufnehmen und wiedergeben
go run ./cmd/d2rbot --pathing-test record-town-edge:stash-waypoint
go run ./cmd/d2rbot --pathing-test play-town-graph:stash,waypoint

# Phase 5.5: Hover-confirmed Pickup eines Pickit-Kandidaten
go run ./cmd/d2rbot --pathing-test pickup:item --probe --verbose
```

Ab Phase 5.7 verwendet `pathing.TownPortalActions` einen eigenen fail-closed Entity-Clicker für den Eintritt in ein selbst gecastetes Town Portal. Die Portal-ID stammt aus dem lokalen `objects.txt`-Generator; der Baustein wartet `pathing.town_portal.appear_timeout_ms` auf das Objekt. Nach dem ersten Fund müssen dieselbe UnitID und Position 500 ms stabil bleiben, damit die während der Öffnungsanimation noch nicht interaktive Portalfläche nicht unnötig Hover-Budget verbraucht. Ein Unit- oder Positionswechsel startet dieses Gate neu. Erst danach gelten die unveränderten Hover-Versuche; `max_click_distance` bleibt verpflichtend und nur eine passende Object-`UnitID` im Hover-Buffer erlaubt den Klick. Das kurze Gate begrenzt die Standzeit unter Gegnerdruck, insbesondere auf Hell.

Ab Phase 5.8 läuft `pathing.PersonalStashActions` in jeder Stadt mit persönlicher Truhe ohne Teleport zum lokal generierten `Bank`-Objekt. Zwei relative Detour-Anker am Memory-Stash umgehen die live validierte Town-Geometrie. Der erste Stuck läuft einmal zum Portal- oder Waypoint-Anker zurück und wiederholt den Anlauf; der zweite Stuck ist `stash_approach_failed` und retryfähig. Vor dem Hover-Loop bestätigt eine über `town_walk.settle_timeout_ms` stabile Memory-Position, dass der letzte Force-Move beendet ist; Bewegung setzt dieses Gate zurück. Der finale Linksklick erfolgt ausschließlich nach Object-Hover-Bestätigung. Das Inventar-Raster für die Transferklicks kommt aus `loot.stash.inventory_geometry` und ist an exakte Client-Auflösungen gebunden (fehlt der Eintrag für die laufende Client-Größe, endet der Schritt vor der ersten Eingabe fail-closed mit `inventory_geometry_unavailable`), die Zeilenzahl aus `loot.stash.inventory_rows` (4 Vanilla bis 8 für Big-Inventory-Mods).

Der Act-1-Town-Walker erhält ausschließlich bereits validierte Punkte einer Graph-Kante. Auswahl und Laden erfolgen über den aktuellen `TownLayoutFingerprint`; unbekannte Layouts oder fehlende Varianten brechen vor Bewegungsinput ab. Character und Difficulty wählen keine Town-Route aus.

- `--pathing-test-timeout-ms` (Default 120000) begrenzt die Testdauer
- `--pathing-test` ist mutual exclusive mit `--run` und `--input-test`
- `input.enabled: true` erforderlich (außer `hover:watch`)
- Ready-Wait wie im Input-Test: attached, Fenster gebunden, `Valid && Phase=in_game`
- Stop/Pause-Hotkeys und Process-Lost-Behandlung wie im Input-Test
- Area-Spec: Katalogname (`black_marsh`, `Black Marsh`) oder numerische ID (`6`)

### Generische Waypoint-Ziele (Phase 10.7)

`WaypointTargetRegistry` registriert die auf 1280×720 gebundenen Ziele (Black Marsh, Durance of Hate Level 2, Lower Kurast, Arcane Sanctuary, Halls of Pain, Rogue Encampment). Jede Aktion enthält Akt-Tab, Zielzeile, 200-ms-Settle und erwartete Ziel-Area. Tab- und Zeilenklicks erfordern zusätzlich zu `world.UIState.WaypointOpen` eine post-open-Evidenz aus unserem eigenen hover-bestätigten Waypoint-Objektklick: mindestens 500 ms sowie ein Positions-Settle (`pathing.town_walk.settle_timeout_ms`). Sticky `WaypointOpen` allein reicht nicht — auf dem aktuellen Build bleibt das Bit nach Reisen oft gesetzt, obwohl das Panel geschlossen ist; UI-Koordinaten würden sonst in die Welt fallen und die Figur am Waypoint vorbeischieben. `beginStep` setzt Waypoint-State beim Eintritt in `select_run_waypoint` / `select_hub_waypoint` deshalb nicht zurück. Ein Tick führt höchstens einen Klick aus; nach dem Zielklick wird niemals erneut geklickt. Falsche Auflösung, unbekanntes Ziel, fehlendes UI-Gate, falsche Ziel-Area und Timeout enden fail-closed.

Die frühere konfigurierbare Black-Marsh-Sonderaktion wurde vollständig entfernt. Die autoritative read-only Kalibrierung ist abrufbar mit:

```powershell
go run ./cmd/d2rbot --config configs/config.yaml --waypoint-targets-inspect
```

Sie liefert für 1280×720: Act-1-Tab `(159,148)`, Act-3-Tab `(273,148)`, Black Marsh `(200,342)`, Lower Kurast `(200,342)`, Durance Level 2 `(200,506)` und Rogue Encampment `(200,178)`. Der Befehl attachiert keinen Prozess, registriert keine Hotkeys und sendet keinen Input.

Der isolierte Live-Pfad für Unteres Kurast öffnet den Stadt-Wegpunkt, wählt `WaypointTargetLowerKurast` mit demselben Executor wie Durance und wartet auf Area 79:

```powershell
$dataRoot = Join-Path $env:LOCALAPPDATA 'D2ROfflineFarmingBot'
go run ./cmd/d2rbot --data-root $dataRoot --town-test waypoint:lower_kurast
```

### Kalibrierung

1. `--pathing-test teleport:TX,TY` mit bekannter Zielkoordinate ausführen
2. Log `pathing test teleport cast` (`client_x/y`) mit der tatsächlichen Landeposition (`pos_x_delta/pos_y_delta`) vergleichen
3. `pathing.projection.playable_center_x/y` bzw. `tile_width`/`tile_height` anpassen
4. Empfehlung: D2R **1280×720 windowed**, Fenster nicht resizen

### Manuelle Validierung (Stufe A + B)

| Szenario | Mechanismus | Erwartung |
|----------|-------------|-----------|
| `hover:watch` über Waypoint | Hover-Read | Log zeigt UnitID des enumerierten Waypoint-Objects |
| `move-area:black_marsh` | bearing | `status=arrived`, Area Black Marsh (**Stufe A**) |
| `click-entity:waypoint` in Town | Hover-Loop | Klick erst nach Hover-Match (**Stufe B**) |
| Entity zu weit | Distanz-Gate | `too_far`, kein Klickversuch |
| Hover nie bestätigt | Fail-closed | `reason=hover_not_found`, kein blinder Klick |
| Ecke/Stuck | Stuck-Detector | `reason=stuck`, Log mit `player_mana` |
| Loading | Phase-Gate | kein Pathing-Tick |

## Abhängigkeiten

- [Input Controller](input-controller.md) — `MoveTo`, `Click`, `CastSkillAt`, Fenster-Geometrie, YAML-Bindings, Safety
- [State Probe](state-probe.md) — Hover-Read, Entity-Enumeration, GamePhase
- [World Model](world-model.md) — `State`, `NearestObject`/`NearestEntrance`, `Distance`, Area-Katalog
- Recherche: Koolo (`GameCoordsToScreenCords`, `helper.Spiral`), d2go (`HoveredData`, Hover-Pattern) — keine Runtime-Dependency

## Grenzen (explizit nicht in 4.3)

- **Bearing-Explore ist ungerichtet (WIP):** Der Planner kennt die Richtung des Zielgebiets nicht — er hält eine Kompass-Richtung, bis sie blockiert, und rotiert dann weiter. Für lange Strecken (z. B. Blood Moor → Black Marsh über mehrere Zonen) ist das funktional, aber langsam und ineffizient
- **Tower-Dungeon-Traversal bleibt im Phase-5-Stand best-effort:** Der generische Navigator nutzt Entrance-Priorisierung und Hover-Feedback, bleibt auf zufälligen Tower-Layouts aber störanfällig. Phase 6 implementiert deshalb run-unabhängiges Route Recording und Playback mit Countess als erstem Use Case; der Navigator wird dort zur Hilfslogik für lokale Korrekturen und Interaktionen.
- **Outdoor-Zonenübergänge werden nicht gezielt angesteuert (Testlauf 2026-07-02):** Bearing-Explore deckt den Kartenrand ab, teleportiert aber nie gezielt **in** den schmalen Übergangsbereich zwischen zwei Outdoor-Zonen hinein. Die verbindliche Abhilfe ist Phase 6: Der Spieler zeichnet den Run einmal manuell auf, der Bot spielt die Route ab. Entrance-Übergänge (Tower, Treppen) bleiben über den Hover-Loop verifiziert. Koolos Alternative (lokaler Map-Server aus D2-LoD-1.13c-DLLs + Seed-Read) bleibt zurückgestellt — Begründung im Backlog unter „Verworfene Alternative: Map-Server-Navigation“.
- Countess-Run-Travel-Steps (Phase 4.4+), Route-Cache ([`docs/backlog.md`](../backlog.md))
- Allgemeines Laufen ohne Teleport ausserhalb des Act-1-Town-Walkers, Klassen-Erkennung, Pickit
- Perspective-Mode; Memory-Camera (verworfen)

## Verwandte Features

- [Task Runner](task-runner.md) — nutzt `tasks.Navigator` (Start/Tick/Active) ab Phase 4.4
- [Input Controller](input-controller.md) — führt alle Maus-/Tastatur-Aktionen aus

---
*Zuletzt aktualisiert: 2026-11-24*
