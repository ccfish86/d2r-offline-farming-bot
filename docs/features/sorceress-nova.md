# Zauberin mit Nova

## Überblick

`sorceress_nova` ist das zweite Zauberin-Profil und dem Blizzard-Profil vollständig gleichwertig. Es nutzt dieselbe Task-Pipeline, Skill-Bestätigung, Ressourcenpolicy, Routenwiedergabe sowie denselben gemeinsamen Mephisto-Begegnungs-Executor. Unterstützt sind Gräfin, Mephisto, Beschwörer, Nihlathak, Lower Kurast und Kuh-Level. Der Standardangriff ist Nova, ein selbstzentrierter Flächenzauber; die Angriffspause ist eine allgemeine, in-game abstimmbare Frist ohne aus `skills.txt` abgeleiteten Mindestwert.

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
| Kettenblitz | Einzelschlussangriff während Novas Cooldown | Rechts |
| Teleport | Routenwiedergabe und Kampfannäherung | Rechts |
| Statikfeld | Drei Casts gegen Mephisto vor Nova | Rechts |
| Stadtportal | Gemeinsame Rückkehr- und Recovery-Abläufe | Rechts |
| Eisrüstung | Prebuff beim Town-Ready-Schritt | Rechts |

Alle sechs Skills benötigen eine eigene gültige Tastenbelegung. Die vorhandene Skill-Auswahl wartet auf die Bestätigung im Memory, bevor sie klickt. Nova ist ein selbstzentrierter Flächenangriff; das Profil führt keine eigene Gruppen- oder Routenplanung ein und nutzt den Einzelziel-Clear: Ein autorisiertes lebendes Ziel löst nur die Castberechtigung aus, der Zauber wirkt um die eigene Figur.

Nova verwendet die allgemeine `attack_interval_ms`; der Default beträgt 1000 ms. Anders als Blizzard (`Blizzard.localdelay=45` Frames) erzwingt das Profil keinen CASC-abgeleiteten Mindestwert, weil für Nova und Kettenblitz kein geprüfter `localdelay` vorliegt. Die Config akzeptiert deshalb auch kürzere Intervalle; die tatsächliche Zauberrate hängt von Spielanimation, Ausrüstung und Polling ab und wird im Spiel abgestimmt.

Während des Cooldowns greift Kettenblitz das vom Task im aktuellen Snapshot gewählte lebende Ziel an. Jeder Tick bewertet dieses Ziel neu; eine Burst-Sequenz speichert kein möglicherweise inzwischen totes Monster. Auswahl und erster Zielversuch können im selben Tick erfolgen. Sobald Nova bereit ist, erhält es Vorrang, auch vor einer noch unbestätigten Kettenblitz-Auswahl. Nur ein gesendeter Nova-Cast startet dessen Cooldown; Teleport und Skillauswahl starten ihn nicht erneut, und ein Route-Clear-Reset hebt das Angriffsintervall nicht auf. Nova und Kettenblitz verursachen Blitzschaden.

### Zielwahl, Recovery und Statikfeld

Die anvisierbare Zielwahl, der Zwei-Sekunden-Untätigkeitswächter und die begrenzte Recovery entsprechen exakt dem Blizzard-Profil; beide Profile teilen dieselbe Torbedingung (`usesSorceressAimableClear`) in `internal/tasks/pipeline_boss.go`, `internal/tasks/pipeline_travel.go` und `internal/tasks/route_threat_controller.go`.

Mephisto ist der einzige Aktboss unter den aktuellen Routen. Die Statikfeld-Annäherung und die drei selbstzentrierten Casts stammen aus dem gemeinsamen Executor in `internal/profile/sorceressboss/`, den Blizzard und Nova identisch verwenden. Gräfin, Beschwörer, Nihlathak und Kühe erhalten keinen Statikfeld-Opener. Eisrüstung nutzt denselben `town_ready`-Hook mit 5000 ms Wartezeit, selbstzentriertem Cast und 1500 ms Settle.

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

`internal/profile/sorceressnova/` prüft Profil-ID, sechs rechte Pflichtskills, Town-Cast, selbstzentrierten Einzelziel-Clear und den Mephisto-Begegnungs-Executor gegen die CASC-Fixtur `testdata/skills.tsv`. `internal/app/sorceress_nova_test.go` prüft den echten Kampfadapter: Nova nach Teleport im lokalen Clear-Budget, Kettenblitz-Bursts mit wechselnden Zielen und Novas Vorrang nach Ablauf des Intervalls. `internal/tasks/sorceress_nova_test.go` prüft Novas Anteil an der geteilten Boss-Akquise, dem geteilten Statikfeld-Opener und dem Zwei-Sekunden-Recovery-Tor. `internal/config/sorceress_nova_test.go` prüft Defaults, Beispiel-Config und den Vertrag, einschließlich, dass ein niedriges Intervall gültig bleibt.

Diese Tests ersetzen keine Spielabnahme. Trefferwirkung, Ausrüstung, Söldnerschaden und Verhalten auf den persönlichen Routenaufzeichnungen müssen im Spiel geprüft werden.

## Datenmodell

Der Profilvertrag verlangt Klasse `sorceress`, Standardangriff `nova`, die sechs rechten Pflichtskills und einen lebenden Söldner. Setup und Bindings werden über die bestehenden Charakter- und OperatorSettings-Daten gespeichert. Es gibt kein neues Config-Schema und keine zweite Binding-Datei.

Die Skill-IDs stammen aus dem generierten CASC-Katalog. `testdata/skills.tsv` im Profilpaket hält die verwendeten Spalten aus `.tmp/d2r-excel/skills.txt` anhand der stabilen `skill`-Zeilenschlüssel fest. Nova und Kettenblitz führen dort bewusst keine `localdelay`-Spalte, weil kein geprüfter Wert vorliegt; nur Statikfeld behält die Reichweitenannahme (`ln12`, `Param1=5`, `Param2=1`) des geteilten Executors.

## Operator / CLI

Im Charaktersetup die Zauberin bestätigen, Nova als Profil wählen, alle sechs Skills belegen und die benötigten Routenaufzeichnungen für diesen Charakter veröffentlichen. Für den Kuh-Level werden beide Rollen `leg_acquisition` und `cow_sweep` benötigt.

Der Profilname ist auf Deutsch, Englisch und Chinesisch verfügbar. Die Skill-Anzeigenamen für `nova` und `chain_lightning` stammen wie alle Spielnamen aus dem generierten Katalog `web/src/i18n/generated/game.*.json`. Diese beiden Einträge fehlen noch im eingecheckten Artefakt, weil die zugehörigen Quelldateien (`skills.txt`, `skilldesc.txt`, `skills.json`) nicht im lokalen Extrakt vorhanden sind; bis zur erneuten Generierung zeigt der Wizard behelfsmäßig die stabilen Skill-Schlüssel. Beide Schlüssel sind bereits in `productSkillKeys` von `tools/generate-item-catalog` vorgesehen, damit ein künftiger Lauf mit vollständigen Quellen die deutschen und englischen Namen automatisch übernimmt.

Ein lebender Söldner ist Voraussetzung. Blitzimmune Gegner bleiben Aufgabe der ausgerüsteten Sunder Charm und des Söldners. Der Bot prüft weder Charm noch Ausrüstung oder aufgebrochene Immunität.

## Abhängigkeiten

Lokale CASC-Extrakte und generierter Skill-/Monsterkatalog, World Model, gemeinsame Profile- und Task-Pipeline sowie der von Blizzard geteilte Begegnungs-Executor in `internal/profile/sorceressboss/`.
