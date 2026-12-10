# Lower-Kurast-Run

## Überblick

`lower-kurast` farmt die Supertruhen an den Lagerfeuer-Hütten in Area 79. Es gibt keinen Boss und kein globales Route-Clear. Kämpfe gehören nicht zum Run: Blockiert ein Monster ein Objekt oder ein Pickup, weicht der Charakter per Teleport aus (`EvadeChestBlockers`), statt die Camp-Gruppe zu bekämpfen. Die gemeinsame Pipeline geht nach der gebundenen Einzelroute in `chest_sweep` statt `acquire_boss`. Rückkehr ist Act 3 wie Mephisto. Neu würfeln der Karte ist kein Produktweg: die Aufnahme gilt nur für die bestehende Offline-Karte des Charakters.

## Ort im Code

- **Paket:** `internal/tasks/`
- **Einstieg:** `cmd/d2rbot --run lower-kurast`
- **Wichtige Dateien:** `registry.go`, `chest_select.go`, `chest_sweep.go`, `run_pipeline.go`, `internal/app/chest_operate_adapter.go`, `internal/profile/hammerdin/strategy.go`, `internal/profile/necrobonespear/strategy.go`
- **Config:** `runs.definitions.lower-kurast`, `town.egress.act3`, Pickit-Default `[gems, lk-superchests]`
- **IDs:** Area 79 (`levels.txt`, `*StringName=Lower Kurast`); Objekte aus `objects.txt` Class `JungleChest` 181, `JungleChest2` 183, `ArmorStand1` 104, `WeaponRack2` 107; Stadt-Schlüssel `misc.txt` Code `key`

## Funktionalität

### Town, Schlüssel und Waypoint

Vor dem Handoff `lower-kurast` kauft Akara Stadt-Schlüssel, wenn der Inventarzähler unter 6 liegt. Ziel ist 12, Stückpreis 45 Gold. Gezählt werden persönliche Stapel mit Code `key` über Stat 70; unlesbare Quantity zählt als 0. `Uber` ist der etablierte D2R-Eigenname für Uber Tristram und die Schlüssel `pk1`–`pk3`; diese Uber-Schlüssel zählen nicht. Der Kauf bleibt Einzel-RMB. Live erhöht jeder Klick den Zähler um 2 und legt oft einen neuen 2er-Stapel an, statt einen vorhandenen 12er-Stapel zu füllen. Der Verifier stoppt, sobald die Summe das Ziel erreicht.

Ohne Schlüssel überspringt `chest_sweep` eine verschlossene Supertruhe mit `chest_locked_no_key` und beendet den Run deswegen nicht. Der produktive 0-Schlüssel-Lauf ist gestrichen, weil Town unter der Schwelle nachkauft. Zusätzlich hält das Pickit-Profil `lk-superchests` die Regel `city-keys` (`[name] == key`): auf dem Boden liegengelassene Stadt-Schlüssel werden beim Drop-Fenster mitgenommen. Die Regel trägt `max_owned: 12` (eine volle Schlüsselstapelung, deckungsgleich mit `town.KeyRestockTarget`); liegt der Bestand bereits bei 12, bleiben weitere Boden-Schlüssel mit `pickup_limit_reached` liegen. Der Akara-Nachkauf bleibt die Hauptversorgung, weil nicht jeder Hüttenblock Schlüssel fallen lässt.

Der Act-3-Waypoint wählt Lower Kurast (Tab `273,148`, Zeile 5 / `200,342` bei 1280×720) und erwartet Area 79.

Entschieden wird nur über die erreichte Area. Steht der Charakter nach dem Zielklick weiterhin in der Startstadt, wiederholt `wait_entry_area` nach 6 s einmalig den Menü-Versand (Akt-Tab plus Zielzeile), öffnet nach weiteren 3 s den Wegpunkt erneut über den Hover-Klick und wählt die Zielzeile nochmals. Grund ist die Sticky-Bit `UI.WaypointOpen`: Das Panel kann den Zeilenklick verschlucken, ohne dass der Klick selbst als Fehler auffällt. Greift auch die Wiederholung nicht, endet der Schritt wie bisher im Schritt-Timeout mit `waypoint_destination_timeout`; die Rettung fügt dem Lauf keine unbegrenzten Versuche hinzu.

Ein frisches Spiel startet direkt in Kurast Docks und läuft über den Act-3-Spawn-Egress (`routes/town/act3/egress/spawn-waypoint.yaml`) zum Wegpunkt; der Umweg über Rogue Encampment entfällt. Liegt noch Keep-Loot aus dem vorherigen Lauf im Inventar, leert der Start die Truhe in Kurast Docks: Die Truhe liegt im oberen Stadtteil, den der Client erst beim Erreichen des Wegpunkts streamt, deshalb läuft der Charakter zuerst den Wegpunkt-Weg und stasht danach, bevor er den Wegpunkt öffnet. Akt 1 bleibt nur für die Merc-Rettung Pflicht; der frühere Rückweg über Rogue Encampment am Rundenende entfällt (siehe [Loot und Rückkehr](#loot-und-rückkehr)).

### Route und Lagerfeuer

Aufnahme startet nur am LK-Wegpunkt. Der Vertragstext verlangt die Hüttenreihen bis zum Lagerfeuer: zwei rechteckige Hütten, darunter ein Feuer mit kurzer Mauer. Westliche Hütte zwei große Truhen, östliche eine; dieselben Hütten haben Rüstungs- und Waffengestell. Ein zweites Feuer derselben Anordnung darf mit aufgenommen werden. Truhen und Gestelle werden bei der Aufnahme nicht angeklickt. Ende per F9 in der Nähe der letzten Hüttengruppe.

Playback ist eine Teleport-Einzelroute in Area 79. `RequiresRouteClear()` bleibt `false`. Operate-on-sight hält die Wiedergabe erst, wenn die nächste geschlossene Hütten-Supertruhe höchstens 40 Kacheln entfernt ist. Nach dem Terminal räumt der Rest-Sweep ohne `Route.Hold`. Hover-Misses aus der Fahrt werden dort genau einmal freigegeben.

### Kartenanker je Seed

Lower Kurast merkt sich die für den Lauf nötigen Positionen je Kartenbindung: Charakter, Schwierigkeit, Game-Version, Karten-Seed und Area. Die Datei steht unter `routes.campfire_file` (Default `campfire-landmarks.local.yaml`, atomisch geschrieben, nur bei Änderungen) und führt heute Schema 4:

- `layout_anchors`: Wegpunkt der Karte im kanonischen Format `o:<id>:x,y`.
- `anchors`: `camp_fire` (Lagerfeuer `Ecfra`, ID 435), `super_chest` (nur die Hüttenklasse `JungleChest2`, ID 183, höchstens acht je Kartenbindung) und `npc` (Cain-Varianten und Ormus in Kurast Docks) mit Objekt-ID und Kachel.
- `tour` / `tour_cost`: zuletzt gelernte, günstigste Ankerreihenfolge und ihre Weglänge.
- `blocked_anchors`: Truhenkacheln, die der Sweep im Flug nicht erreicht. Die Sperre hält denselben Anker aus den Sweep-Zielen und aus dem Lernen, damit kein Lauf dieselbe Wand erneut anfliegt; ein neues Layout verwirft sie zusammen mit Ankern und Tour.

Gewöhnliche Truhen, Gestelle und Leichen werden im Camp bedient, aber nie gemerkt: Sie stehen nicht über Runs hinweg stabil und zögen die Anflugroute sonst mit jedem Lauf weiter aus dem Camp. Dasselbe gilt für `JungleChest` (181): Die Truhen dieser Klasse werden geöffnet, bilden aber keinen Anker — in einem Camp liegen davon bis zu zehn Stück, jede Kachel einzeln angesteuert sprengt `runs.step_timeout_ms`. Nur `JungleChest2` (183) wird als Anker gelernt, und davon höchstens acht je Kartenbindung (`mapCacheMaxChestAnchors`): Der Anker ist nur der Anflugpunkt, geöffnet wird jede Truhe, die beim Laden des Raums sichtbar ist. Ohne diese Grenze wächst der Satz mit jedem Lauf — mehr Anker, weiterer Flug, mehr geladene Räume, mehr gefundene Truhen der Klasse 183 —, und ein überfüllter Altbestand wird beim Laden auf die Grenze gekappt.

Anker und Tour fremder Schemata verwirft das Laden: Schema 1 und 2 konnten die erste Fahrt nach dem ersten sichtbaren Camp abbrechen und nur einen Teil der Karte merken; Schema 3 merkte jede Truhe der Supertruhen-Klassen. Beim Laden fallen die Sweep-Anker und die Tour weg, die Stadt-NPC-Anker und die Layout-Bindung bleiben. Der nächste Lauf fährt deshalb wieder die aufgezeichnete Route und lernt einen sauberen Ankersatz. Unabhängig vom Schema verwirft das Laden alle Truhen-Anker außer Klasse 183, damit auch eine Schema-4-Datei mit 181-Truhen ohne Handarbeit sauber wird; die Tour bleibt als reine Reihenfolge-Hilfe stehen, weil Punkte ohne passenden Anker beim Anordnen übersprungen werden.

Der Seed ist die Autorität: Ein neuer Seed macht alle Koordinaten ungültig und erzwingt eine neue Erkundung. Das Layout prüft zusätzlich nur den Wegpunkt (Toleranz 4 Kacheln) und fängt damit eine unter derselben Seed-Kennung neu erzeugte Karte ab; fehlt der Wegpunkt im Snapshot, fehlt die Evidenz und der Seed gilt weiter. Ein abweichendes Layout verwirft Anker und Tour beim nächsten Lern-Tick.

- **Erster Lauf einer Karte:** Die Pipeline folgt der aufgezeichneten Route, solange kein Anker gemerkt ist. Sichtbare Anker werden dabei aufgenommen; gelesen wird der gemerkte Satz vor dem Lernen, damit ein gerade sichtbarer Anker die Route nicht übernimmt. Die Route bleibt bis zum Ende zuständig, damit beide Camps eingesammelt werden.
- **Ab dem zweiten Lauf:** `play_bound_route` fliegt direkt zum ersten Anker der gelernten Reihenfolge (`anchorStopTiles` 5, Ankunft ab 12 Kacheln) und spielt keine Route mehr ab. Danach übernimmt `chest_sweep`.
- **Zweiter Camp:** Ist der aktuelle Camp abgearbeitet, fliegt `tickAnchorRelocate` das **nächstgelegene** noch nicht besuchte Ziel an — nicht das nächste Element der gelernten Reihenfolge. Die zurückgelegte Strecke bleibt so monoton, statt mehrfach an einem offenen Camp vorbeizuziehen. Ein frisch angelaufener Anker gilt nach zwei ruhigen Sweep-Ticks als besucht (`anchorSettleTicks`), damit ein noch nicht geladener Camp seine Truhen öffnen kann. Sechs Sekunden ohne Distanzgewinn (`anchorStallTimeout`) markieren den Anker als unerreichbar; derselbe Schluss gilt schneller, wenn vier gesendete Teleports (`anchorBlockedCasts`) den Charakter nicht bewegen — der Klickpunkt liegt dann hinter einer Wand oder dem Kartenende und jeder weitere Wurf trifft dieselbe Stelle. Nach zwei solchen Ankern in Folge beendet der Sweep seinen Anflug-Teil ganz (`anchorSweepClosed`), damit ein falscher Ankersatz nicht das Zeitlimit des Schritts (`runs.step_timeout_ms`) aufbraucht und den Lauf abbricht. Jeder so verworfene Anker wird dem Cache als `blocked_anchors` gemeldet: Die Truhe wird beim nächsten Anflug wieder sichtbar, erreichbar aber nicht, und ohne Sperre lernte jeder Lauf denselben toten Anker neu. Ohne unbesuchten Anker endet der Sweep wie bisher regulär.
- **Bereits geöffnete Truhen:** `markChestOpened` hält die Position jeder in diesem Sweep geöffneten Supertruhe fest. Ein Kartenanker in Toleranzweite (8 Kacheln) dazu gilt sofort als besucht, ohne dass der Charakter ihn noch einmal anfliegt. Sind alle Supertruhen-Anker abgearbeitet, zieht ein Lagerfeuer den Sweep nicht mehr zurück: `camp_fire` dient nur als Einstieg, solange der Lauf noch keine Supertruhe geöffnet hat.
- **Gelernte Reihenfolge:** Nach einem vollständigen Sweep bietet die Pipeline ihre tatsächliche Besuchsreihenfolge an. Der Cache übernimmt sie nur, wenn sie jeden Anker (Toleranz 8 Kacheln) abdeckt und kürzer ist als die gespeicherte; ein Teil-Lauf oder ein später gelernter Anker ersetzt die gemerkte Reihenfolge nicht, letzterer macht sie ungültig, bis ein vollständiger Sweep sie neu schreibt.
- **Cache entscheidet nur das Ziel:** Ob eine Truhe geöffnet wird, entscheiden weiterhin die Live-Objekte und `hutEligibleSuperChests`; der Cache liefert nur die Kachel, die angesteuert wird. Gelernt wird davon allein die Hüttenklasse 183; was der Sweep nebenbei öffnet — Klasse 181, gewöhnliche Truhen, Gestelle, Leichen — wird nicht zum Anker. Ein gesperrter Anker bleibt auch als sichtbares Live-Objekt aus den Sweep-Zielen, und das Lernen nimmt ihn nicht wieder auf.
- **Ohne Route und ohne Anker:** Der Lauf endet mit `map_anchors_missing`, statt in einen Routenfehler zu laufen. Availability meldet den Run in diesem Fall wie bisher ohne Assignment als `unavailable`.
- **Route weiterhin optional:** Ist eine gültige Route zugewiesen, bleibt sie als Rückfall verfügbar; der Betrieb liest sie in dieser Karte nur nicht mehr.

Damit braucht Lower Kurast auf einer bereits erkundeten Karte keine aufgezeichnete Route mehr und meldet sich in `--runs-inspect` auch ohne Route-Assignment als `available`, solange Anker für Charakter, Schwierigkeit, Version und Seed gemerkt sind.

### Supertruhen und Gestelle

Nur `ObjectKindSuperChest` und `ObjectKindRack` der live belegten Klassen. Andere Act-3-Kisten bleiben unbekannt. Gestelle nur neben einer Supertruhe (Nähe 34/32 Kacheln, Extra-JungleChest 181 an der Westhütte darf mitlaufen). Gestelle auf dem Weg vor dem Feuer bleiben unberührt.

Jede Objekteinheit trägt ihre Kartenmarkierung: `enumerateObjects` liest über die Level-Kette (`PathRoom1 -> Room2 -> Level -> Area`) die AreaID der Einheit und `chest_sweep` verwirft vor jedem Scan Objekte, deren Markierung nicht Area 79 ist (`objectsInArea`). Ohne lesbare Markierung bleibt das Objekt erhalten, damit ein fehlgeschlagener Level-Read den Lauf nicht blockiert.

`JungleChest2` (183) ist die Hüttenklasse selbst und wird ohne Gestell-Nachbarschaft als Supertruhe erkannt. Fehlt in einem Snapshot das Rüstungs- oder Waffengestell, öffnet der Lauf trotzdem die Runentruhe statt mit `chest_sweep_empty` zu enden. `JungleChest` (181) braucht weiterhin ein Gestell innerhalb von 34 Kacheln oder ein bereits erkanntes Seed innerhalb von 32 Kacheln.

Der Klick zielt auf den Objektkörper (`anchor_offset_tiles` Default 2), nicht auf die Bodenkachel. Fehlt der Hover, tastet `ProjectHoverProbe` die Umgebung in einer archimedischen Spirale ab; die Schrittweite ist in Referenzpixeln für 1280×720 hinterlegt und wird mit `ClientWidth / 1280` skaliert. Bei 1920×1080 deckt der Probe damit dieselbe Fläche relativ zum Sprite ab (vorher nur rund 44 %).

Scheitert der Operate an der Darstellung statt am Objekt, wird die Truhe nicht sofort endgültig übersprungen: Ein Ziel, das außerhalb des anklickbaren Client-Bereichs projiziert (`chest_projection_failed`), behandelt der Sweep wie „zu weit“; ein Hover-Miss innerhalb der Telekinese-Reichweite, aber außerhalb der walking click range (8 Kacheln), fliegt einmal näher heran und tippt erneut. Der Approach landet bewusst vier Kacheln vor der Truhe (`chestApproachStopTiles`), weil deren eigene Kachel blockiert ist und ein Teleport dorthin den Charakter nicht bewegt. Insgesamt höchstens sechs Approach-Teleports; erst danach meldet der Lauf `chest_hover_not_found` bzw. `chest_approach_exhausted`. Mode bekannt: geschlossen klicken, geöffnet nicht erneut. Ein Retry ohne Mode-Änderung, dann Skip. Ohne lesbaren Mode wird die UnitID genau einmal bedient, anschließend als erledigt markiert und nur noch das Drop-Fenster ausgewertet. Ein Hover-Miss **nach** einem bestätigten Klick beendet das Objekt ebenfalls sofort: Es folgt nur eine Nachprobe mit drei Probes auf dem bestätigten Klickpunkt (kein erneuter Anker-Sweep, keine Annäherung), danach startet das Drop-Fenster (`chest_hover_after_click`); ein leerer Kasten kostet damit rund eine Sekunde statt der früheren 14 Sekunden. Telemetrie: `chest_opened`, `rack_operated`, `chest_skipped`, `rack_skipped`; keine Boss-Kills.

Verdeckt ein Monster-Hover die Objektsuche oder das Pickup, folgt genau eine objektgebundene Recovery. Lower Kurast deklariert `EvadeChestBlockers` und weicht aus: Der Charakter springt 12 Kacheln (`chestEvadeDistanceTiles`) entlang der Fluchtlinie vom blockierenden Gegner weg (`evade_blocker`, höchstens zwei Versuche), danach läuft der Sweep an derselben Stelle weiter. Bleibt der Hover trotzdem leer, wird das Objekt einmal als `chest_blocker_evaded` übersprungen; beim Pickup entfällt dabei `ClearSkippedPickup`. Ohne Teleport-Skill degradiert `TeleportToward` auf einen Gehschritt — es fällt in dieser Recovery nie eine Attacke. Für Läufe ohne Ausweichpolitik folgt stattdessen genau ein lokaler, objektgebundener Clear im 12-Kachel-Kreis. Der Hammerdin setzt Blessed Hammer ein. Der Bone-Spear-Necro eröffnet sein Ziel einmal mit Amplify Damage und spammt danach Bone Spear wie beim Nihlathak-Trash-Clear. Sitzt der Hover auf einem Söldner oder einer Leiche, gilt der nächste lebende Gegner in dem Kreis. Ohne lebenden Gegner kein Kampf. Danach ein neuer Hover- bzw. Pickup-Versuch statt Teleport-Recovery. Beide Profile behalten `RequiresRouteClear() == false`; die gebundene Combat-Strategie ist nur für diesen lokalen Recovery-Pfad da.

### Telekinese (Zauberin)

Ist das aktive Profil eine Zauberin (`character_class: sorceress`), öffnen Supertruhen und Gestelle per Telekinese (Skill-ID 43) auf dem Rechtsklick-Slot; alle anderen Klassen laufen wie bisher heran und klicken links. Voraussetzung ist eine Telekinese-Bindung im Charakter-Loadout (`profile_bindings`, OperatorSettings); die Zauberin-Profile führen Telekinese als `optional_skills`, die Taste bleibt also freiwillig. Bestehende Blizzard-/Nova-Configs ohne jede Telekinese-Deklaration ergänzt der Loader beim Start um den optionalen Eintrag (rechter Slot); Pflichtskills und vorhandene Deklarationen bleiben unverändert.

- **Zwei-Tick-Ablauf:** Der Tick bestätigt zuerst den Hover (Cursor bleibt auf dem Objektkörper), dann wählt `EnsureAndCast` den Rechtsklick-Slot. Erst wenn der nächste Snapshot `Player.RightSkillID == 43` zeigt, geht der Rechtsklick raus. Solange die Auswahl läuft, bleibt der Hover stehen (kein neues Mausziel, kein verbrauchter Versuch).
- **Reichweite:** `pathing.chest.telekinesis_distance_tiles` (Default 18, `0` = 18, negativ = aus, Maximum 40) hebt das Distanz-Gate des Chest-Sweeps an; der Wert kommt als `ChestOperateActions.OperateRangeTiles()` aus dem Adapter, damit der Sweep zwischen Hinlaufen und Operate entscheidet, bevor der erste Klick fällt. Die Drop-Aufnahme selbst bleibt bei der normalen Pickup-Distanz — nach dem Öffnen wird also aufgesammelt wie gehabt.
- **Rückfall statt Abbruch:** Fehlt die Bindung, läuft die Skill-Auswahl in den Timeout oder schlägt der Cast fehl, loggt der Adapter einmal `chest telekinesis disabled, falling back to walking click`, schaltet Telekinese für den Rest der Session ab und meldet `ChestOperateTooFar`; die Pipeline nimmt denselben Ziel mit Approach-Teleports plus Linksklick. Kein `chest_skipped` wegen Telekinese.
- **Logs:** erfolgreicher Cast `chest telekinesis cast` (mit `right_skill_id`), erfolgreicher Abschluss `entity click confirmed` mit `click=confirm` statt `click=left_click`.
- **Replay:** `chest.operate_range` zeichnet die gemeldete Reichweite auf, weil sie die Entscheidung Hinlaufen/Operate beeinflusst; ohne den Eintrag wäre ein alter Trace nicht reproduzierbar.

### Loot und Rückkehr

Pickit-Default `[gems, lk-superchests]`: Io bis Zod (`r16`–`r33`), alle Juwelen (`[type] == jewl`), kleine und große Zauber (`[type] == scha`, `[type] == lcha`), Elite-Unique und Elite-Set sowie Stadt-Schlüssel (`[name] == key`), `keep`. Magische, seltene und Unique-Zauber sind damit abgedeckt; mittlere Zauber (`mcha`) bleiben bewusst außen vor, weil sie keinen Runen-Charm tragen. Nach jedem bestätigten Operate an einer Truhe oder einem Gestell wartet die Pipeline auf Drops und hebt Keep-Treffer auf. Bodenkandidaten zählen dabei nur innerhalb von 10 Kacheln (`chestLootRadiusTiles`) um das zuletzt geöffnete Objekt: Ein leerer Kasten beendet die Beutesuche, statt Streubeute früherer Truhen quer durch das Areal zu verfolgen. Danach setzt sie denselben Hütten-Cluster fort. Town Portal, Kurast Docks, `wait_origin_town`; dort endet der Lauf. Als letzter Queue-Eintrag vor Wrap oder Stop entfällt das Stadtportal: Der Lauf endet direkt nach dem Pickup in Lower Kurast, und Save & Exit nutzt die Freigabe im bestätigten Routengebiet. Der Stash bleibt am Rundenende zu und der Folgelauf überträgt den Bestand beim Start. Bleibt der Charakter nach dem ersten Portal-Klick stabil in Lower Kurast, räumt die gemeinsame Portal-Recovery einmal Gegner im 12-Kachel-Kreis, teleportiert zum gepinnten Portal und klickt es erneut. Nur die Memory-bestätigten Kurast Docks schließen `wait_origin_town` erfolgreich ab.

#### Runen trotz bewachender Monster

Der Lauf kämpft nicht um Truhen (`EvadeChestBlockers`), die Hütten stehen aber oft mitten in einer Monstergruppe. Der Pickup-Guard `loot.pickup.monster_abort_distance_tiles` (Default 12) lehnt ein Ziel **vor** dem ersten Klick ab, sobald ein Monster im Radius steht — die Pickit-Regel ist dann bereits erfüllt und trotzdem bleibt die Rune liegen. Drei Stellschrauben:

- Lokaler Clear: Meldet der Adapter `monster_nearby`, startet der Sweep einmal pro Gegenstand einen begrenzten Clear (`startLootThreatClear`) auf den nächsten lebenden Gegner innerhalb von `chestBlockerRadiusTiles` um die Beute. `localThreatClear` bricht nach 6 s, 12 Aktionen oder 3 s ohne Fortschritt ab; danach bietet der Sweep denselben Gegenstand erneut an und gibt ihn aus der Skip-Liste frei. Der Truhen-Klick behält die Ausweichpolitik.
- Sweep-Freigabe: `keep`-Beute, die mit `monster_nearby` abbricht, wird nach 3 s zweimal erneut angeboten (`lootThreatRetryDelay`, `lootThreatRetryMax` in `internal/tasks/chest_sweep.go`). Zieht die Gruppe weiter, greift der zweite Versuch.
- Operator: `loot.pickup.monster_abort_distance_tiles` kleiner stellen (z. B. 5), wenn der Lauf in einer dichten Gruppe farmen soll. Der Wert gilt für jeden Pickup, nicht nur für LK.

## Datenmodell

- `RunIDLowerKurast` — `lower-kurast`
- `RunCapabilityChestSweep` — ersetzt Boss-Acquire; Fake-NPC unzulässig
- `RecordingTerminalEndpoint` — Area 79, Maximaldistanz 60
- `ReturnOrigin` — `act3`
- `world.JungleChestID` / `JungleChest2ID` / `ArmorStand1ID` / `WeaponRack2ID` / `CampFireID`
- `world.Object.AreaID` / `AreaKnown` — Kartenmarkierung aus der Level-Kette; `AreaKnown == false` heißt unbekannt, nicht fremde Area
- `town.KeyRestockThreshold` 6, `KeyRestockTarget` 12, `KeyItemCode` `key`
- `app.MapCacheStore` / `MapCacheManifest` — Charakter, Schwierigkeit, Game-Version, Map-Seed, AreaID, Layout-Anker, Anker (Feuer, Supertruhe, NPC) und gelernte Reihenfolge; `routes.campfire_file`

## Operator / CLI

```powershell
go run ./cmd/d2rbot --run lower-kurast --probe --verbose
go run ./cmd/d2rbot --run lower-kurast --phase boss --probe --verbose
go run ./cmd/d2rbot --town-test waypoint:lower_kurast
```

`--phase boss` ist hier `precheck -> chest_sweep` und startet in Area 79. Vollständiger Lauf verlangt einen Start in Rogue Encampment oder Kurast Docks, Akara-Shop, LK-Wegpunkt, gebundene Route und Act-3-Egress. Sobald Kartenanker für die Karte gemerkt sind, entfällt die gebundene Route. Isoliertes `--object-inspect` bleibt die Diagnose vor Produkt-IDs.

## Live-Gate

**Status:** Phase 23 Gates 23.0–23.9 sind am 20.08.2026 abgeschlossen. Der 0-Schlüssel-Lauf ist gestrichen.

Session `session-20260820t183916999999999z-a7b983e6`, MrHammer Hell, Route `lower-kurast-mrhammer-d48622a56f`, Seed `466817790`. Fünf produktive Läufe endeten jeweils mit `run_completed`: vier Supertruhen (181/183) und die beiden Hüttengestelle (107 und 104), keine `chest_skipped`, kein lokaler Clear. Run 4 kaufte bei Akara nach (`current_count` 5, Schwelle 6, `verified_final_count` 12). Pickit-Treffer gingen in den Stash. Session-Ende per Stop (`game_start_failed`) zählt nicht gegen das Gate.

## Abhängigkeiten

- `internal/pathing` — `WaypointTargetLowerKurast`
- `internal/town` — `RestockKey`, Act-3-Egress
- `internal/loot` — Profilkette `gems` + `lk-superchests`
- `internal/world` — Objektkatalog aus `.tmp/d2r-excel/objects.txt`

## Verwandte Features

- [Task Runner](task-runner.md)
- [Run Registry](run-registry.md)
- [Town Services](town-services.md)
- [Paladin „Hammerdin“](hammerdin.md)
- [Objekt-Inspect](object-inspect.md)
- [Pickit-Profile und Assignments](pickit-profiles.md)
- [Mephisto-Run](mephisto-run.md)

---
*Zuletzt aktualisiert: 2026-12-09*
