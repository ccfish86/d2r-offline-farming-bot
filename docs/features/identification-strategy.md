# Identification-Strategie

## Überblick

Phase 5.9 verankert die Sicherheitsgrenze: NIP-Statregeln dürfen nur identifizierte Items bewerten, während Quality-Regeln unidentifizierte Magic/Rare/Set/Unique/Crafted-Items zum Pickup auswählen können. Phase 10.6 ergänzt eine enge produktive Cain-Routine für explizite Mephisto-Sell-Kandidaten; der Cow-Town-Dump vor Preflight nutzt dieselbe Identifikation für ungeschützten Inventarmüll.

Das Countess-MVP bleibt auf Runen, Keys, Gems und Skulls fokussiert. Diese Typen benötigen keine Identifikation und können weiterhin automatisch in den Personal Stash transferiert werden.

## Ort im Code

- **Pickit:** `internal/loot/pickit.go`
- **Decision Pipeline:** `internal/loot/decision.go`
- **Stash-Gate:** `internal/loot/stash.go`
- **World-Felder:** `world.Item.Identified`, `world.Item.Quality`, `world.Item.Stats`

## Regeln

### Pickup

- `[quality] == unique`, `set`, `rare`, `magic` oder `crafted` darf ein unidentifiziertes Ground-Item matchen.
- Ein solches Match kann später als Pickup-Kandidat dienen, wenn Inventory- und Safety-Regeln erfüllt sind.
- `[stat:<id>] ...` liefert für `Identified=false` immer `false`, selbst wenn der rohe Memory-Snapshot Stat-Einträge enthält.

Damit trennt der Bot „interessant genug zum Aufheben“ von „nach Stats final behalten“.

### Keep und Stash

Für unidentifizierte Items der Qualitäten Magic, Rare, Set, Unique und Crafted erzeugt die Decision Pipeline:

```text
stage=keep kind=identify_required reason=identify_required
```

Sie erzeugt weder `keep` noch `stash`. Der Personal-Stash-Executor prüft dieselbe Policy nochmals direkt vor Input und lässt das Item im Inventory. Identifizierte Items dürfen anschließend normal über Pickit bewertet werden.

Normal-, Low-Quality- und Superior-Items werden nicht pauschal gegatet; für das aktuelle MVP sind die relevanten Runen, Keys, Gems und Skulls normale, nicht identifikationspflichtige Items.

### Keep-Kandidaten mit Wertefilter

Ein Keep-Treffer an einem unidentifizierten Magic/Rare/Set/Unique/Crafted-Item ist noch kein bestätigter Keep: `[stat:<id>]` bleibt vor der Identifikation fail-closed. `Filter.IdentifySellEligible` nimmt solche Items in die Stadtbewertung auf, sofern ihre Zellen nicht gesperrt sind und der Code kein Rezeptschutz ist. Die Stadt führt dann genau eine Cain-Identifikation aus (Cain identifiziert das gesamte Inventar) und danach denselben First-Match erneut aus:

- bestätigter `keep` bleibt im Inventar und wird im nächsten Laufstart eingelagert,
- jede andere Bewertung (`sell` oder kein Treffer) verkauft Akara.

Damit trennt das Profil „aufheben und prüfen“ von „behalten“: `charm-hold` (`[flag] != identified`) hebt unidentifizierte Zauber auf, `charm-high` (`[stat:80] >= 7`, `[stat:7] >= 20`, Resistenzen, `[stat:188] >= 1`) bestätigt den hohen Wert, `charm-trash` verkauft den Rest.

Der Pfad braucht Cain. In Rogue Encampment übernimmt das die Stadtvorbereitung, in Kurast Docks die Startidentifikation (`town_intake`, siehe unten). Ein Lauf, der in Akt 2, 4 oder 5 endet oder das Spiel ohne Stadtdurchlauf verlässt, identifiziert nichts; die Bewertung wartet dann auf den nächsten Lauf, der in einer Stadt mit Cain eine Stadtvorbereitung ausführt.

### Startidentifikation in Akt 3

Ein Lauf mit Heimatstadt Kurast Docks identifiziert das getragene Inventar direkt nach dem Stadt-Wegpunkt und vor dem Öffnen der Truhe. Der Schritt `town_intake` läuft, wenn `town.entry_intake.enabled` aktiv ist (ein fehlender Schlüssel zählt als aktiv, nur `enabled: false` schaltet ihn ab), das World Model Akt 3 bestätigt, weniger als `town.entry_intake.max_free_cells` Zellen frei sind (Default 3, gerechnet über dieselbe Inventar-Geometrie wie das Pickit) und mindestens ein verarbeitbares Item im Inventar liegt: ein unidentifiziertes Item oder ein bereits identifizierter Sell-/Keep-Treffer außerhalb der gesperrten Zellen.

Der Adapter (`internal/app/town_intake.go`) fragt Cain über jede monstats-Variante (`cain1`…`cain6`) ab, weil die Stadtzuordnung spielintern ist und Kurast Docks nicht `cain5` spawnt. Steht der gefundene Cain (oder später Ormus) außerhalb der Klickdistanz von 15 Tiles — der Stadt-Wegpunkt liegt in Kurast Docks rund 20 Tiles vom Lagerplatz entfernt —, läuft der Adapter per Force Move zu ihm; der Weg ist auf 10 Sekunden und auf Fortschritt begrenzt. Liefert der Snapshot den NPC gar nicht, nutzt der Adapter die im Karten-Cache gemerkte Kachel (`routes.campfire_file`, je Charakter, Schwierigkeit, Version, Seed und Stadt) als Wegziel und läuft dorthin; trifft er dort keinen NPC an, endet die Passage fail-closed mit `town_intake_cain_not_found` bzw. dem Händler-Grund, statt eine Klickposition zu raten. Jeder Tick in Kurast Docks lernt die gesehenen NPC-Kacheln zurück in den Cache. Danach pinnt er Cain über `town.NPCInteractor`, wählt „Gegenstände identifizieren“, wartet begrenzt darauf, dass jede zuvor gemerkte UnitID `Identified=true` meldet, und schließt den Dialog. Danach bewertet er genau diese UnitIDs erneut mit der Pickit-Kette: Nur ein explizites `sell`-Match wird per Ctrl+Linksklick auf den Boden gelegt (`loot.InventoryDrop`); Keep-Treffer und Items ohne Regel bleiben im Inventar und laufen in die normale Einlagerung.

Fail-closed: Fehlt Cain, kommt der Weg nicht in Klickdistanz, bleibt der Dialog offen oder schaltet Cain nicht den ganzen Bestand um, endet die Passage mit einer Warnung und der Lauf fährt ohne Identifikation fort. Ein Item wird nie auf einer veralteten Bewertung abgelegt. Die Passage ist zustandsbehaftet und wird bei jedem Eintritt in `town_intake` zurückgesetzt, damit jeder Lauf sie erneut versucht.

Die Passage schreibt ihre bestätigten Ergebnisse in die Lauf-Telemetrie: Jeder Verkauf, dessen Inventar-Austritt der Executor bestätigt hat, wird als `sell_success` mit der freigebenden Pickit-Bewertung geschrieben, jedes beim Ablegen bestätigte Stück als `item_dropped`. Scheitert das Ablegen, entsteht kein `item_dropped`. Die Abschlusszeile nennt `identified`, `kept`, `sold` und `dropped`; ein fehlschlagender Emit blockiert die Passage nie, weil die Aktionen zu diesem Zeitpunkt bereits bestätigt sind.

## Produktiver Mephisto-Sell-Pfad

Ein unidentifiziertes Exceptional-/Elite-Set/Unique mit `sell`-Match aus dem zugeordneten `mephisto-standard`-Profil wird anhand seiner Runtime-UnitID zu Cain geplant. Erst `Identified=true` für dieselbe UnitID gibt den anschließenden Akara-Verkauf frei. Identifizierte Kandidaten überspringen Cain. Nach einer gesendeten Aktion gibt es keinen zweiten Inputversuch; ein ausbleibender Memory-Übergang endet fail-closed. Gems, normale Set-/Unique-Basen und gelockte Items gelangen nie in diesen Pfad.

Der Cow-Town-Dump vor Preflight nutzt dieselbe Cain-dann-Akara-Reihenfolge für unidentifizierten Inventarmüll ohne Pickit-`sell`-Match. Nach der Identifikation bleibt ein Keep-Treffer unangetastet; nur weiterhin ungeschützte Items werden verkauft.

## Nicht umgesetzt

- Quantity-Management für Identify Scrolls/Tomes.
- Stadtbewertung in Akt 2, 4 und 5 ohne Cain-Anker.
- Finale Rare/Magic/Set/Unique-Stashstrategie.

Diese Funktionen sind nicht Teil von Phase 6. Sie bleiben einer späteren Town-Service-Phase vorbehalten.

## Verwandte Features

- [Pickit Engine](pickit-engine.md)
- [Loot Decision Pipeline](loot-decision-pipeline.md)
- [Personal-Stash MVP](personal-stash-mvp.md)
- [Town Services](town-services.md)
- [Cow Level / Moo Moo Farm](cow-level-run.md)

---
*Zuletzt aktualisiert: 2026-12-08*
