# Offline-Spieleranzahl

## Überblick

Jeder Charakter speichert eine Offline-Spieleranzahl von 1 bis 8 plus ein Opt-in, ob der Bot sie nach dem Spielstart überhaupt setzen darf. Ohne Opt-in bleibt D2Rs eigene Players-Einstellung unberührt und der Bot tippt nie in den Chat. Mit Opt-in sendet der Bot genau einmal `/players N`, damit eine in D2R gespeicherte Players-Einstellung den Farm-Wunsch nicht überstimmt. Same-Game-Folgeruns senden den Befehl nicht erneut.

## Ort im Code

- **Paket:** `internal/app/`, `internal/input/`
- **Einstieg:** `(*runtimeQueueUnit).finishVerifiedQueueGame` nach `verifyActiveQueueGame`
- **Wichtige Dateien:** `internal/app/offline_players.go`, `internal/app/operator_settings.go`, `internal/input/chat.go`, `web/src/features/settings/SettingsOverview.tsx`
- **Config:** `characters.<name>.players` und `characters.<name>.adjust_players` in `operator-settings.local.yaml` (Schema 3)

## Funktionalität

### Persistenz

`players` gehört zum Charakter, nicht zur Queue oder zum Kampfprofil. Fehlt das Feld, gilt 1. Werte außerhalb 1–8 werden abgelehnt. Ein Schema-Sprung entfällt.

`adjust_players` ist das Opt-in für den Eingriff und fehlt standardmäßig (false). Ein fehlender Wert wird ebenfalls als false gelesen; bestehende Einstellungen erhalten damit kein neues Verhalten, und der Bot öffnet künftig keinen Chat mehr, bis der Operator den Schalter ausdrücklich setzt. Die Queue friert beide Werte im Loadout ein. Eine Änderung während einer laufenden Session ist weiterhin gesperrt.

### Zeitpunkt

Der Befehl läuft erst, nachdem `verifyActiveQueueGame` ein In-Game im Rogue Encampment ohne blockierende UI bestätigt hat. Das gilt für ein neu erzeugtes Spiel und für ein übernommenes Town-Spiel. Loading, Menü und Same-Game-Fortsetzung lösen keinen Chat aus. Routenaufnahme, Kandidatentests und Town-Tests bleiben unberührt. Ohne `adjust_players`-Opt-in endet der Lifecycle-Schritt sofort: kein Drei-Sekunden-Fade-Wart, kein Chat, kein Fehler.

### Chat-Eingabe

Enter öffnet den Chat, virtuelle Tasten tippen `/players N` über das aktuelle Windows-Tastaturlayout, Enter sendet. Unicode-`SendInput` erreicht D2Rs In-Engine-Chat nicht. Der erlaubte Text ist genau `/players 1` bis `/players 8`. Nach einem neu erzeugten Spiel wartet der Bot drei Sekunden auf das Load-Fade, bevor der Chat aufgeht; ein übernommenes Town-Spiel sendet sofort. Stop, Queue-Abbruch oder ein abgelaufener Kontext beenden diese Wartezeit sofort und senden keinen Chat-Befehl mehr. Schlägt der Versand fehl, bricht der Spielstart ab. Es gibt kein Esc-Raten und keine Chat-Open-Memoryprüfung: ein frisch bestätigtes Spiel hat keinen offenen Chat.

### IME-Aussetzung

Weil der Befehl über das Tastaturlayout tippt, würde eine aktive Eingabemethode (z. B. chinesisches Pinyin) die rohen virtuellen Tasten in ein Kompositionsfenster ziehen: das Sende-Enter schließt nur die Komposition, der Chat bleibt offen, und alle späteren Gameplay-Tasten landen im Eingabefenster statt den Charakter zu bewegen. `SendChatCommand` setzt deshalb für das gebundene D2R-Fenster den IMM-Modus auf `IMECF_ALPHANUMERIC` (nur die 0x3-Modusbits, Open-/Sentence-Flags bleiben erhalten) und stellt den geretteten Zustand nach dem Senden wieder her. Fehlt ein IMM-Kontext oder ist der Modus bereits alphanumerisch, unterbleibt der Eingriff und die Tastfolge bleibt unverändert.

## Datenmodell

- `OperatorCharacterSettings.Players`: 1–8, fehlend wird als 1 gelesen
- `OperatorCharacterSettings.AdjustPlayers`: Opt-in, fehlend wird als false gelesen
- `CharacterLoadoutSnapshot.Players`: eingefrorene Kopie für die Queue-Session
- `CharacterLoadoutSnapshot.AdjustPlayers`: eingefrorenes Opt-in für dieselbe Session

## Operator / CLI

Einstellungen → Charakterkopf zeigt den Schalter „Schwierigkeit anpassen“ (aus) und daneben das Dropdown 1–8, das ohne aktiven Schalter gesperrt ist. Erst mit gesetztem Schalter sendet die Queue `/players N` nach dem Spielstart. Höhere Werte machen Gegner und Erfahrung härter. Schlägt der Befehl fehl, bleibt die Queue stehen mit dem Hinweis, dass die Spieleranzahl nicht gesetzt werden konnte.

## Abhängigkeiten

Windows `SendInput` mit virtuellen Tasten (`VkKeyScanW`) für den Befehlstext. Enter bleibt ein virtueller Key. Für die IME-Aussetzung nutzt `internal/input/chat_ime_windows.go` `ImmGetContext`, `ImmGetConversionStatus` und `ImmSetConversionStatus` aus `imm32.dll`; auf anderen Plattformen ist der Eingriff ein No-op. Nach einem neuen Spielstart gelten dieselben drei Sekunden Load-Fade wie bei `wait_entry_area`.

## Verwandte Features

- [Persistente Operator-Einstellungen](operator-settings.md)
- [Session-Lifecycle](session-lifecycle.md)
- [FarmQueue-Scheduler](farm-queue-scheduler.md)
- [Input Controller](input-controller.md)

---
*Zuletzt aktualisiert: 2026-12-11*
