# Tod, Rebuild und Leichen-Reclamation

## Überblick

Der Tod des Hauptcharakters endet einen Run nicht mit einem stillen Stop, sondern führt ihn in einen kontrollierten Rebuild: Das Spiel wird via Save & Exit verlassen, derselbe Queue-Eintrag in einem neuen Spiel neu gestartet, die in der Startstadt wiederauferstandene Leiche eingesammelt und anschließend die normale Pipeline fortgesetzt. Damit geht die Ausrüstung nicht verloren und der Charakter bleibt farmfähig, ohne dass der Operator manuell eingreifen muss.

Der Slice gliedert sich in drei Teile:

1. **Todeserkennung** im Task Runner: drei aufeinanderfolgende Null-Leben-Snapshots bestätigen den Tod und beenden den Run mit `player_died`.
2. **Exit-Freigabe**: `player_died` wird als direkter aktueller-Gehege-Retry klassifiziert, und der Offline-Exit wartet während der Todesbildschirm-Phase schreibfrei auf die Stadt.
3. **Leichen-Reclamation** als erster Pipeline-Schritt nach dem Rebuild: Die Leiche projiziert sich in der Stadt, wird hover-bestätigt angeklickt und die Ausrüstung so zurückgeholt, bevor der Run weiterläuft.

## Ort im Code

- **Pakete:** `internal/memory/`, `internal/world/`, `internal/tasks/`, `internal/app/`
- **Memory:** `enumerate.go` (`enumeratePlayerCorpses`), `entities.go` (`PlayerCorpseUnit`), `probe.go` (`Snapshot.PlayerCorpses` / `PlayerCorpsesComplete`)
- **World:** `player.go` (`Player.Dead`, `PlayerCorpse`), `entity.go` (`State.NearestPlayerCorpse`), `state.go` (`State.PlayerCorpses` / `PlayerCorpsesComplete`), `mapper.go`
- **Tasks:** `runner.go` (Todeserkennung), `run_corpse.go` (`tickCorpseRecovery`, `approachPlayerCorpse`), `run_pipeline.go` (Precheck-Aufruf), `pipeline_state.go` (`pipelineCorpseState`), `deps.go` (`CorpseRecoverActions`)
- **App:** `corpse_recover_adapter.go` (`corpseRecoverAdapter`), `app.go` (Wiring), `queue_runtime.go` (`isDirectCurrentAreaRetry`), `offline_exit.go` (Todeswarte)
- **Replay:** `deps.go` (`traceCorpse`), `replay_deps.go` (`replayCorpse`), `runtime_trace.go` (`"corpse"`-Dependency)

## Funktionalität

### Todeserkennung

`Runner.Tick` prüft direkt nach dem Tick-Zähler und **vor** Ressourcen- und Trinket-Ticks, ob `w.Valid`, `w.Phase == in_game` und `w.Player.Dead` gilt. `Player.Dead` ist nur dann wahr, wenn der Snapshot ein Null-Leben bei bekanntem positivem Maximum belegt (`HP == 0 && MaxHP > 0`); ein transienter Null-Read löst wegen der Konfirmation keinen Rebuild aus.

- Bei jedem toten Tick wird `deathTicks` inkrementiert, jeder lebende/gültige Tick setzt ihn auf 0.
- Nach `playerDeathConfirmTicks = 3` aufeinanderfolgenden Todes-Ticks endet der Run mit `finishStepFailed(now, "player_died")`.
- Solange `deathTicks > 0` und noch nicht bestätigt, gibt der Tick `Running` ohne weitere Eingabe zurück; das unterdrückt Tränke- und Angriffsinput auf dem Todesbildschirm, weil sonst HP=0 die Safety-Tränke triggern würde.

### Exit-Freigabe bei Tod

`isDirectCurrentAreaRetry("player_died")` liefert `true`, sodass der Supervisor denselben Queue-Index (derselbe Run) im aktuellen Gehege autorisiert statt die Session zu stoppen. Der Offline-Exit läuft im Modus `memory_gated_current_area`.

`tickCurrentAreaPrecondition` behandelt den Todesbildschirm getrennt: Bei `state.Player.Dead` werden `contextArea`, `stableTicks` und `safeTownSince` zurückgesetzt und es wird kein Input gesendet. Der Sterbeort darf nicht als Sperr-Kontext festgehalten werden, weil der Charakter in D2R nach dem Tod in der Stadt wiederaufersteht; würde man das Feldgebiet sperren, scheiterte der Handoff nach dem Respawn am Kontext-Check und ein Ausweichsprung ginge in Richtung der Leiche. Erst wenn ein frischer In-Game-Snapshot eine Stadt belegt, wird der Kontext erneut gebunden.

### Leichen-Reclamation nach dem Rebuild

Der erste Schritt der Precheck-Phase nach `not_in_game` und vor `allowsStartArea` ist `tickCorpseRecovery`. Ein neues Spiel startet in der Heimatstadt; dort erscheint die Leiche am Spawn und bleibt klickbar, bis die Ausrüstung zurückgeholt ist.

Zustandsmaschine (persistiert in `pipelineCorpseState`):

```text
kein Körper in vollständiger Projektion   -> nicht behandelt (Run läuft weiter)
Körper außerhalb der Klick-Reichweite      -> begrenzte Annäherung
Körper innerhalb der Reichweite            -> ein hover-bestätigter Klick
Körper aus vollständiger Projektion weg    -> Reclamation fertig
```

- **Reichweite:** `RecoverRangeTiles()` des Adapters (`<= 0` nutzt Task-Default `corpseRecoverRangeTiles = 4` Kacheln). Ein Stadtkörper wird persönlich geklickt; kein Fern-Skill verlängert die Reichweite.
- **Annäherung:** `approachPlayerCorpse` sendet höchstens `corpseRecoverApproachLimit = 20` Teleport-/Force-Move-Schritte (Throttle `corpseRecoverApproachThrottle = 350 ms`), Ziel ist `rangeTiles - 1`. Ohne Combat-Adapter schlägt die Annäherung fail-closed fehl, weil der Körper nie erreichbar wäre.
- **Klick:** `deps.Corpse.Tick` bewegt die Maus auf die projizierte Position und bestätigt den Hover im nächsten Tick. Klick- und Hover-Miss-Versuche teilen ein endliches Budget `corpseRecoverClickLimit = 4`.
- **Projektionsfehler:** Ein Körper außerhalb des klickbaren Client-Bereichs (`ClickProjectionFailed`) wird als `too_far` gemeldet, damit der Task sich nähert, statt die Ausrüstung aufzugeben.
- **Fehlschlag:** Ausgeschöpfte Klick- oder Annäherungsbudgets beenden den Run mit `corpse_recover_failed`, damit ein Operator die Ausrüstung rettet, statt die Queue endlos zu wiederholen.

Der Körper verschwindet aus der vollständigen Projektion, sobald die Ausrüstung zurückgeholt ist; erst dann läuft `allowsStartArea` und die normale Pipeline weiter (Stash-Backlog, Wegpunkt, Travel).

### Fail-closed-Projektion

`NearestPlayerCorpse` liefert nur dann einen Körper, wenn `Valid && Phase == in_game && PlayerCorpsesComplete` gilt. Eine unvollständige Projektion autorisiert nie ein Reclamationsziel. `enumeratePlayerCorpses` setzt `PlayerCorpsesComplete = false` bei jedem unlesbaren Feld (Inventarzeiger, UnitID, Pfad, Position) und bei einer unlesbaren Segment-Verkettung; ein Körper an der Position `(0,0)` gilt als noch nicht platziert und wird ohne Markierung der Unvollständigkeit übersprungen. Ein Walk-Fehler im Spielersegment wird bewusst geschluckt (nur `PlayerCorpsesComplete = false`), damit eine unlesbare `NextUnit`-Verkettung nicht die gesamte Teilenummerierung der anderen Segmente verwirft.

Der Spielerleichen-Scan läuft **vor** Objekt- und Item-Segmenten, weil er sich das globale Besuchsbudget mit dem lebenden Charakter teilt und die großen Segmente es sonst zuerst verbrauchen würden.

## Datenmodell

- `memory.PlayerCorpseUnit{UnitID, PosX, PosY}` — Rohkörper aus dem Spielersegment (Corpse-Flag, Inventarzeiger, Position).
- `world.PlayerCorpse{UnitID, Position}` — projizierter Stadtkörper.
- `world.Player.Dead bool` — belegter Null-Leben-Zustand (`HP == 0 && MaxHP > 0`).
- `world.State.PlayerCorpses []PlayerCorpse` + `PlayerCorpsesComplete bool` — fail-closed Projektion.
- `tasks.CorpseRecoverActions` — `Tick(world.State, world.PlayerCorpse, float64)`, `RecoverRangeTiles()`, `Reset()`.
- `tasks.CorpseRecoverStatus` — `pending`, `clicked`, `too_far`, `hover_not_found`, `failed`.
- `tasks.pipelineCorpseState{active, targetUnitID, clicks, approachCount, approachSnap}` — endliche Budgets pro Generation.
- `world.HoverUnitTypePlayer = 0` — Hover-Segment der wiederverwendeten `pathing.EntityClicker`.

## Operator / CLI

- Ein Tod löst keinen Session-Stop mehr aus; der Run-Rebuild und die Leichen-Reclamation laufen automatisch im nächsten Spiel.
- Erscheint im Log als `task step failed` mit `reason: player_died`, gefolgt von Save & Exit, Rebuild und `corpse_recover`-Trace-Intents.
- Bleibt der Körper trotz Budgets unerreichbar, endet der Run mit `corpse_recover_failed` und der Charakter steht ohne Ausrüstung in der Stadt — dann ist eine manuelle Reclamation nötig.

## Abhängigkeiten

- `internal/pathing` — `EntityClicker` für den hover-bestätigten Klick, `Combat.TeleportToward` für die Annäherung.
- `internal/memory` — Unit-Segment-Walk für die Leichen-Projektion.
- `internal/replay` — `corpse.tick` / `corpse.recover_range` Traces und headless Replay ohne Memory oder OS-Input.

## Verwandte Features

- [Task Runner](task-runner.md) — Precheck-Phase und Todeserkennung
- [Verifiziertes Offline Save & Exit](offline-game-exit.md) — Exit-Freigabe und Todeswarte
- [Session-Lifecycle](session-lifecycle.md) — Queue-Retry und Rebuild
- [State Probe](state-probe.md) — World-Update vor dem Task-Tick
- [Runtime-Trace und Headless Replay](runtime-trace-replay.md) — `corpse`-Intents

---
*Zuletzt aktualisiert: 2026-12-07*
