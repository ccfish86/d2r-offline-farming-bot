# Inventory Model und Lock Grid

## Überblick

Phase 5.2 erweitert das read-only Item-Modell um persönliche Inventarplätze und ein konfigurierbares Lock-Grid mit 10 Spalten. Ziel ist Schutz vor versehentlichem Verschieben: gelockte Slots zählen nie als Pickup-Kapazität und werden in späteren Stash-/Drop-Flows nicht als Quelle verwendet. Die Zeilenanzahl ist konfigurationsgesteuert: Vanilla nutzt 4 Zeilen, ein Big-Inventory-Mod bis zu 8 (siehe unten).

Die Implementierung bleibt konservativ. Unklare Items bleiben im World Model sichtbar, erzeugen aber keine optimistische freie Kapazität.

## Ort im Code

- **Pakete:** `internal/config/`, `internal/memory/`, `internal/world/`, `internal/loot/`, `internal/app/`
- **Einstieg:** `internal/app/run_tick.go` aktualisiert den World State; `Runtime.logWorldState` ergänzt verbose Inventory-Diagnostik
- **Wichtige Dateien:** `internal/memory/items.go`, `internal/world/item.go`, `internal/loot/inventory.go`
- **Config:** OperatorSettings Schema 3 `characters.*.inventory_lock` (presence-sensitiv). Globales `loot.inventory_lock` ist entfernt. Die effektive Inventarhöhe stammt aus `loot.stash.inventory_rows` (siehe unten).

## Funktionalität

### Inventory-Lock

Ab Phase 21.4 ist das Schutzraster (10 Spalten, Zeilenanzahl konfigurierbar) charakterbezogen in OperatorSettings gespeichert. Fehlt der Block, ist der Charakter nicht farmbereit und die Runtime behandelt das Inventar effektiv als vollständig geschützt (null Lootkapazität). Ein explizit gespeichertes Raster mit lauter Einsen in konfigurierter Höhe ist valide und hebt nur den Readiness-Block auf.

```yaml
characters:
  mrbones:
    inventory_lock:
      grid:
        - [1, 1, 1, 1, 0, 0, 0, 0, 0, 0]
        - [1, 1, 1, 1, 0, 0, 0, 0, 0, 0]
        - [1, 1, 1, 1, 0, 0, 0, 0, 0, 0]
        - [1, 1, 1, 1, 0, 0, 0, 0, 0, 0]
```

Semantik:

- `1` = geschützt, nicht benutzen
- `0` = grundsätzlich für Loot verfügbar
- `reserved` ist noch nicht implementiert
- Statische Cow-Warnung prüft geschütztes 2×2 plus freien Platz für 1×3 und 1×2; sie blockiert Countess nicht.

### Memory- und World-Modell

Items werden nicht mehr nur als Ground-Drops gelesen. Der Reader behält die bestehende Ground-Regel bei: Ground-/Dropping-Items brauchen eine lesbare Weltposition. Inventar-Items brauchen lesbare Grid-/Page-Felder.

Die persönliche Inventar-Kapazität folgt dieser zentralen Mapping-Tabelle:

| Rohdaten | World Location | Kapazität |
|----------|----------------|-----------|
| `RawLocation=0`, player-owned, `Page=0` | `inventory` | ja |
| `RawLocation=0`, player-owned, `Page=3` | `cube` | nein |
| `RawLocation=0`, player-owned, andere Page | `stash` | nein |
| `RawLocation=1`, player-owned | `equipped` | nein |
| `RawLocation=2`, player-owned | `belt` | nein |
| `RawLocation=3` oder `5` | `ground` | nein |
| `RawLocation=4` | `cursor` | nein |
| `RawLocation=6` | `socket` | nein |
| unbekannter Owner/Page/Location | `unknown` | nein |

`GridX` ist die Spalte `0..9`, `GridY` die Zeile `0..3` (Vanilla) bzw. `0..7` mit Big-Inventory-Mod. `Width` erweitert über Spalten, `Height` über Zeilen.

Für den Cow-Preflight gilt zusätzlich ein enger Rezept-Sicherheitsvertrag: Genau ein leerer 2×2-Horadrimwürfel muss im persönlichen Inventar liegen, und jede seiner vier Zellen muss im Lock-Grid geschützt sein. Außerhalb der gesperrten oder bereits belegten Zellen müssen gleichzeitig zwei disjunkte Rechtecke für Wirt's Leg (1×3) und das neue Stadtportalbuch (1×2) platzierbar sein. Zwei Formen, die nur denselben freien Korridor verwenden könnten, bestehen den Test nicht. Der Preflight verschiebt keine Items und reserviert keine neuen allgemeinen Slot-Zustände.

Phase 20.4 verwendet danach ausschließlich die drei eingefrorenen UnitIDs. Bein und neues Tome wechseln je einmal per Ctrl+Linksklick aus ihrem erneut bestätigten persönlichen Inventarslot nach `ItemLocationCube`. Der Cube-Inhalt muss in einem frischeren Snapshot exakt aus diesen beiden Items bestehen; ein drittes oder fremdes Item stoppt vor Transmute. Diese Sonderregel erweitert weder die allgemeine Lock-Grid-Kapazitätsrechnung noch den Stash-Executor.

### Konfigurationsgesteuerte Zeilenanzahl (Big-Inventory-Mod)

Die effektive Inventarhöhe ist eine Einzelentscheidung pro Charakterinstallation und wird von `loot.stash.inventory_rows` getragen (Default `4`, validiert `1..8`). Der Bot leitet keine Höhe aus den Memory-Daten ab; die Konfiguration ist die autoritative Quelle, damit die Spieler-Installation (Vanilla mit 4 Zeilen oder ein Mod mit 8 Zeilen) eindeutig bestimmt bleibt und die Geometrie-Kalibrierung dazu passt.

Vertrag:

- **Grid-Länge trägt die Zeilenzahl.** `loot.InventoryLock.rows` entspricht `len(cells)` des gespeicherten Rasters; `InventoryCowSuitable` und die Kapazitäts-/Bereichsuberschreitungsprüfung leiten die Höhe aus `len(grid)` bzw. `lock.Rows()` ab. Das Backing-Array ist statisch `[8][10]`, die nutzbare Höhe bleibt aber konfigurationsgesteuert.
- **Fail-closed ohne Loadout.** Haben Charaktere kein bestätigtes Raster, baut `allLockedInventoryGrid(cfg.Loot.Stash.InventoryRows)` ein vollständig geschütztes Raster in konfigurierter Höhe. Bei einem 8-Zeilen-Mod werden die Zeilen 5–8 dadurch nicht mehr als `out_of_bounds` fehlinterpretiert; `rows < 1` fällt auf 4 zurück, `rows > 8` wird auf 8 begrenzt.
- **Pickup-Geometrie ist an exakte Client-Auflösungen gebunden.** `loot.stash.inventory_geometry` hält je `<breite>x<höhe>` einen eigenen Eintrag (`left`, `top`, `cell_width`, `cell_height`). Es wird nie skaliert und nie aus einer anderen Auflösung abgeleitet. Fehlt der Eintrag für die laufende Client-Größe oder ist er nicht unterstützt, endet jede Inventaraktion vor der ersten Eingabe fail-closed mit `unsupported_resolution` bzw. `inventory_geometry_unavailable`. Eine Zelle außerhalb des Clients endet mit `inventory_geometry_outside_client`, ebenfalls ohne Eingabe. Eine 1080p-Plus-Mod-Kalibrierung (z. B. `left=1216, top=440, cell=49×49, rows=8`) ist ein eigener Eintrag neben der 720p-Geometrie. Die 720p-Mod-Werte (`left=807`, `top=290`, Zellen `33×33`, `rows=8`) stammen aus einem Pixel-Scan der Gitterlinien bei Client-x 809/842/874/906/940/973/1004/1038/1074/1103 und Client-y 291/323/356/389/421/454/487/519/552; das Raster liegt bei ~32.6 px (49 × 2/3) und wird auf 33 gerundet, sodass die Zellmitten höchstens ~2 px vom realen Raster abweichen.
- **Die 16×16-Mod-Truhe braucht keinen Code.** Die Ablage erfolgt per `Ctrl+Klick` auf ein Inventaritem; das Spiel platziert selbst, der Bot klickt nie auf Truhenslots.
- **UI/API.** `StatusDTO.inventory_rows` (`internal/api`) spiegelt die konfigurierte Höhe; der React-`InventoryLockEditor` zeichnet Canvas und Alle-schützen-Preset zeilenanzahlsensitiv.

```yaml
loot:
  stash:
    inventory_rows: 8        # Vanilla 4, Big-Inventory-Mod bis 8
    inventory_geometry:
      "1280x720": {left: 807, top: 290, cell_width: 33, cell_height: 33}
      "1920x1080": {left: 1216, top: 440, cell_width: 49, cell_height: 49}
      # Vanilla und weitere Auflösungen am eigenen Client kalibrieren:
      # "1280x720": {left: 0, top: 0, cell_width: 0, cell_height: 0}
```

### Kapazität

`internal/loot` berechnet Kapazität aus `State.InventoryItems()` und dem Lock-Grid:

```go
type InventoryCapacity struct {
    FreeSlots   int
    LockedSlots int
    Unsafe      bool
    Reason      string
}
```

Stabile `Reason`-Werte:

- `unknown_size`
- `out_of_bounds`
- `overlap`

Wenn Kapazität unsafe ist, ist `FreeSlots=0` und `CanFit` liefert immer `false`. Items mit unbekannten Dimensionen bleiben im World Model, machen aber persönliche Inventar-Kapazität unsafe.

### Item-Katalog

`internal/world/item_catalog_data.go` enthält zusätzlich Inventar-Dimensionen. Die Daten können über das manuelle Tool neu erzeugt werden:

```powershell
go run ./tools/generate-item-catalog -src .tmp/d2r-excel -version 3.2.92777 -out internal/world/item_catalog_data.go
```

Das Tool erwartet lokal extrahierte D2R-Dateien:

- `weapons.txt`
- `armor.txt`
- `misc.txt`

Normale Tests hängen nicht von `.tmp/d2r-excel` oder einer lokalen D2R-Installation ab.

## Operator / CLI

Validierung bleibt read-only:

```powershell
go run ./cmd/d2rbot --probe --verbose
```

Normale `world state`-Logs ignorieren Inventar-Churn. Mit `--probe --verbose` erscheinen zusätzlich Inventar-Hints und Kapazitätsfelder:

- `inventory_item_count`
- `inventory_free_slots`
- `inventory_locked_slots`
- `inventory_capacity_unsafe`
- `inventory_capacity_reason`
- `inventory_items_hint`

## Abhängigkeiten

- [Item Enumeration Read-Only](item-enumeration.md) - liefert Items in das World Model
- [Loot- und Recovery-Loop](loot-recovery-loop.md) - nutzt das Lock-Grid in späteren Pickup-/Stash-Slices
- [Character Loadouts](character-loadouts.md) - speichert das charakterbezogene Schutzraster
- [Cow-Level-Run](cow-level-run.md) - Preflight prüft Rezept-Platzierung in konfigurierter Höhe
- [World Model](world-model.md) - hält semantische Items und Query-Helfer

## Verwandte Features

- [Countess-Run](countess-run.md)
- [Input Controller](input-controller.md)

---
*Zuletzt aktualisiert: 2026-09-30*
