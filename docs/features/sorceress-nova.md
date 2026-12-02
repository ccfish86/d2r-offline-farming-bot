# Zauberin mit Nova

## Überblick

`sorceress_nova` ist das zweite Zauberin-Profil und dem Blizzard-Profil vollständig gleichwertig. Es nutzt dieselbe Task-Pipeline, Skill-Bestätigung, Ressourcenpolicy, Routenwiedergabe sowie denselben gemeinsamen Mephisto-Begegnungs-Executor. Unterstützt sind Gräfin, Mephisto, Beschwörer, Nihlathak, Lower Kurast und Kuh-Level. Der Standardangriff ist Nova, ein selbstzentrierter Flächenzauber; die Angriffspause ist eine allgemeine, in-game abstimmbare Frist ohne aus `skills.txt` abgeleiteten Mindestwert. Nova hat keine echte Zauberverzögerung und wird deshalb ohne Brückenskill gespielt. Eisrüstung und Energieschild wirkt ein field-ready Prebuff beim Betreten des ersten Außengebiets, optional mit einem Call-to-Arms-Skillorn (Battle Command/Battle Orders) für das +1-Skillfenster.

## Ort im Code

- Paket: `internal/profile/sorceressnova/`
- Gemeinsame Begegnung: `internal/profile/sorceressboss/` (von Blizzard und Nova geteilt)
- Einstieg: `NewFactory` und `NewEncounterExecutor`
- Verdrahtung: `internal/app/combat_strategy_registry.go`, `internal/app/app.go`
- Angriffe: `internal/app/combat.go`, `internal/profile/executor.go`
- Config: `combat_profiles.sorceress_nova` in `configs/config.example.yaml`, Defaults in `internal/config/profile.go`

## Funktionalität

### Pflichtskills und Standardangriff

| Skill | Aufgabe | Maustaste |
|---|---|---|
| Nova | Standardangriff, selbstzentrierte Flächenentladung | Rechts |
| Teleport | Routenwiedergabe und Kampfannäherung | Rechts |
| Stadtportal | Gemeinsame Rückkehr- und Recovery-Abläufe | Rechts |

Diese drei Skills benötigen eine eigene gültige Tastenbelegung.

### Optionale Skills

Es gibt nur acht F-Tasten, und ein CTA-Paar belegt zwei davon. Eisrüstung, Energieschild, Statikfeld und Telekinese stehen deshalb in `optional_skills` und dürfen leer bleiben:

| Skill | Aufgabe | Ohne Taste |
|---|---|---|
| Eisrüstung | Verteidigungs-Buff im Field-Ready-Prebuff | Der Prebuff überspringt den Cast und stellt Nova wieder her |
| Energieschild | Zweiter Verteidigungs-Buff im Field-Ready-Prebuff | Der Prebuff überspringt den Cast und stellt Nova wieder her |
| Statikfeld | Drei Casts gegen Mephisto vor Nova | Der Mephisto-Hook entfällt vollständig, auch die Annäherung auf drei Tiles; Nova greift direkt an |
| Telekinese | Supertruhen und Gestelle aus der Entfernung öffnen | Truhen werden nach Hinlaufen mit Linksklick geöffnet |

Diese Skills dürfen weiterhin in `required_skills` stehen (ältere Configs) oder ganz fehlen; der Vertrag verlangt nur die drei Basisskills und prüft bei deklarierten optionalen Skills den Rechtsklick-Slot. Ein nicht deklarierter optionaler Skill gilt einfach als unbelegt. Eine bestehende Config, die Eisrüstung, Energieschild oder Statikfeld noch in `required_skills` führt, stuft der Loader beim Start automatisch nach `optional_skills` herab.

Nova ist kein Brückenskill mehr: Kettenblitz (ein unverteilter linker Einzelschlussangriff) wurde entfernt. Die optionale Paarung Battle Command/Battle Orders (CTA-Offhand) kommt nicht zu den Pflichtskills hinzu; sie wird nur für das Waffenwechsel-Prebuff-Skillorn belegt und ist im Profil als `optional_skill_pairs` erklärt. Die vorhandene Skill-Auswahl wartet auf die Bestätigung im Memory, bevor sie klickt. Nova ist ein selbstzentrierter Flächenangriff; das Profil führt keine eigene Gruppen- oder Routenplanung ein und nutzt den Einzelziel-Clear: Ein autorisiertes lebendes Ziel löst nur die Castberechtigung aus, der Zauber wirkt um die eigene Figur.

Nova verwendet die allgemeine `attack_interval_ms`; der Default beträgt 1000 ms. Anders als Blizzard (`Blizzard.localdelay=45` Frames) erzwingt das Profil keinen CASC-abgeleiteten Mindestwert, weil für Nova kein geprüfter `localdelay` vorliegt. Die Config akzeptiert deshalb auch kürzere Intervalle; die tatsächliche Zauberrate hängt von Spielanimation, Ausrüstung und Polling ab und wird im Spiel abgestimmt.

Nova hat keine echte Zauberverzögerung und keine Brücke mehr: Ist Nova noch nicht fällig, wartet der Angriff schlicht bis zum nächsten `attack_interval_ms` und schiebt keinen Kettenblitz nach. Jeder Tick bewertet das vom Task im aktuellen Snapshot gewählte lebende Ziel neu; eine Burst-Sequenz speichert kein möglicherweise inzwischen totes Monster. Nur ein gesendeter Nova-Cast startet dessen Frist; Teleport und Skillauswahl starten sie nicht erneut, und ein Route-Clear-Reset hebt das Angriffsintervall nicht auf. Nova verursacht Blitzschaden.

### Zielwahl, Recovery und Statikfeld

Die anvisierbare Zielwahl, der Zwei-Sekunden-Untätigkeitswächter und die begrenzte Recovery entsprechen exakt dem Blizzard-Profil; beide Profile teilen dieselbe Torbedingung (`usesSorceressAimableClear`) in `internal/tasks/pipeline_boss.go`, `internal/tasks/pipeline_travel.go` und `internal/tasks/route_threat_controller.go`.

Mephisto ist der einzige Aktboss unter den aktuellen Routen. Die Statikfeld-Annäherung und die drei selbstzentrierten Casts stammen aus dem gemeinsamen Executor in `internal/profile/sorceressboss/`, den Blizzard und Nova identisch verwenden. Gräfin, Beschwörer, Nihlathak und Kühe erhalten keinen Statikfeld-Opener. Ohne belegte Statikfeld-Taste wird der Begegnungs-Wrapper gar nicht erst aktiviert; Nova greift Mephisto dann direkt an, ohne die Annäherung auf drei Tiles.

### Field-Ready-Prebuff und optionales CTA-Skillorn

Eistrüstung und Energieschild sind keine statischen Town-Ready-Buffs; der Profilvertrag verlangt ein leeres `town_ready`. Beide Buffs wirkt ein Field-Ready-Prebuff über `HookFieldReady`, sobald die Figur das erste Außengebiet betritt und vor der aufgezeichneten Routenwiedergabe. Er teilt dieselbe klassenneutrale Zustandsmaschine wie der Hammerdin-Prebuff in `internal/app/hammerdin_prebuff.go`: ein `prebuffPlan` beschreibt nur die klassenspezifischen Abschnitte – für Nova die Tail-Casts Eistrüstung → Energieschild und die Wiederherstellung des Rechtskampf-Skills Nova. Ungebundene Verteidigungs-Buffs entfernt der Aufbau vorab aus dem Plan: Ohne Eistrüstungs- oder Energieschild-Taste entfällt nur der jeweilige Cast, der Hook läuft weiter und der Run startet.

Das CTA-Skillorn ist optional und wird rein über die Bindungen erkannt: Sind Battle Command und Battle Orders als Paar (`optional_skill_pairs`) belegt, schaltet der Prebuff auf das Sekundär-Waffenset (Taste `w`), wirkt Battle Command → Battle Orders → Battle Command, dann Eistrüstung und Energieschild auf dem Sekundär-Set, wechselt zurück auf das Primär-Set und stellt Nova wieder her. Fehlt die Paarung komplett, überspringt die Maschine alles Umschalten und bufft direkt auf dem Primär-Set; eine nur halb belegte Paarung lehnt der Core fail-closed mit `hammerdin_cta_skill_unconfirmed`-Pfad bzw. unvollständiger-Bindung-Fehler ab. Ein Bestätigungsflake wird einmalig mit verdoppelten Settle-Fristen wiederholt; schlägt auch das fehl, meldet der Prebuff `hammerdin_cta_skill_unconfirmed` und verbraucht das Session-Retry-Budget. Das Skillorn erneuert sich nach 150 Sekunden (`ctaRecastAfter`) im Feld.

### Routen und lokale Kämpfe

| Route | Verhalten |
|---|---|
| Gräfin | Kein Kampf unterwegs. Boss-Akquise mit bestehendem Superunique-Gate, Nova, drei Bestätigungsticks für den Kill, anschließend Loot. |
| Mephisto | Kein Kampf unterwegs. Einmal drei Statikfeld-Casts, danach Nova auf den gepinnten Boss; drei Bestätigungsticks für den Kill, anschließend Loot. |
| Beschwörer | Nova gegen relevante Routenblocker und den Boss; danach begrenzter Clear erlaubter Restgegner. |
| Nihlathak | Kampf vom aufgezeichneten Anker, höchstens eine Annäherung bei unspielbarer Zielprojektion; Cleanup nach dem Bosskill. |
| Lower Kurast | Gemeinsamer Truhen-Sweep. Nur ein bestätigter Objektblocker löst den lokalen Clear aus. |
| Kuh-Level | Gemeinsame Bein-/Buch-/Würfel-Vorbereitung; Cow-Sweep mit sicherer Endposition. |

Nur Beschwörer und Cow-Sweep erlauben regulären Kampf während der Routenwiedergabe. Kuh-Level nutzt keinen Fluch und keine Kadaverexplosion.

## Automatisierte Prüfung und Spielabnahme

`internal/profile/sorceressnova/` prüft Profil-ID, drei rechte Pflichtskills (ohne Kettenblitz und ohne Energieschild), vier einzeln optionale Skills (Eistrüstung, Energieschild, Statikfeld, Telekinese), selbstzentrierten Einzelziel-Clear und den Mephisto-Begegnungs-Executor gegen die CASC-Fixtur `testdata/skills.tsv`. `internal/app/sorceress_nova_test.go` prüft den echten Kampfadapter: Nova nach Teleport im lokalen Clear-Budget, Novas eigene Frist ohne Brücke (kein Cast vor `attack_interval_ms`, kein Burst aus mehrfach verarbeitetem Tick) und Vorrang nach Ablauf des Intervalls. `internal/app/sorceress_prebuff_test.go` prüft den Field-Ready-Prebuff: volles CTA-Skillorn (Waffenwechsel → BC/BO/BC → Eistrüstung → Energieschild → Rückwechsel → Nova-Wiederherstellung → Done), der No-CTA-Pfad, bei dem der Prebuff direkt auf dem Primär-Set bufft und kein `w` sendet, sowie ungebundene Verteidigungs-Buffs, die aus dem Plan fallen. `internal/tasks/sorceress_nova_test.go` prüft Novas Anteil an der geteilten Boss-Akquise, dem geteilten Statikfeld-Opener und dem Zwei-Sekunden-Recovery-Tor. `internal/config/sorceress_nova_test.go` prüft Defaults, Beispiel-Config und den Vertrag, einschließlich drei Pflichtskills, der vier optionalen Einträge, leerem `town_ready`, optionalem BC/BO-Paar und einem gültig bleibenden niedrigen Intervall.

Diese Tests ersetzen keine Spielabnahme. Trefferwirkung, Ausrüstung, Söldnerschaden und Verhalten auf den persönlichen Routenaufzeichnungen müssen im Spiel geprüft werden.

## Datenmodell

Der Profilvertrag verlangt Klasse `sorceress`, Standardangriff `nova`, die drei rechten Pflichtskills, optional Eisrüstung, Energieschild, Statikfeld und Telekinese sowie einen lebenden Söldner. Setup und Bindings werden über die bestehenden Charakter- und OperatorSettings-Daten gespeichert. Es gibt kein neues Config-Schema und keine zweite Binding-Datei.

Die Skill-IDs stammen aus dem generierten CASC-Katalog. `testdata/skills.tsv` im Profilpaket hält die verwendeten Spalten aus `.tmp/d2r-excel/skills.txt` anhand der stabilen `skill`-Zeilenschlüssel fest. Nova führt dort bewusst keine `localdelay`-Spalte, weil kein geprüfter Wert vorliegt; nur Statikfeld behält die Reichweitenannahme (`ln12`, `Param1=5`, `Param2=1`) des geteilten Executors. Eistrüstung und Energieschild sind InTown-Skills (`InTown=1`) und werden über den Field-Ready-Prebuff gewirkt.

## Operator / CLI

Im Charaktersetup die Zauberin bestätigen, Nova als Profil wählen, die drei Pflichtskills belegen und die benötigten Routenaufzeichnungen für diesen Charakter veröffentlichen. Eisrüstung, Energieschild, Statikfeld und Telekinese sind freiwillig; jede belegte Taste muss aber im Profilvertrag stehen. Für den Kuh-Level werden beide Rollen `leg_acquisition` und `cow_sweep` benötigt.

Der Profilname ist auf Deutsch, Englisch und Chinesisch verfügbar. Die Skill-Anzeigenamen für `nova` und `energy_shield` stammen wie alle Spielnamen aus dem generierten Katalog `web/src/i18n/generated/game.*.json`. Beide Schlüssel sind bereits in `productSkillKeys` von `tools/generate-item-catalog` vorgesehen, damit ein künftiger Lauf mit vollständigen Quellen die deutschen und englischen Namen automatisch übernimmt.

Ein lebender Söldner ist Voraussetzung. Blitzimmune Gegner bleiben Aufgabe der ausgerüsteten Sunder Charm und des Söldners. Der Bot prüft weder Charm noch Ausrüstung oder aufgebrochene Immunität.

## Abhängigkeiten

Lokale CASC-Extrakte und generierter Skill-/Monsterkatalog, World Model, gemeinsame Profile- und Task-Pipeline sowie der von Blizzard geteilte Begegnungs-Executor in `internal/profile/sorceressboss/`.
