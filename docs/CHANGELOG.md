# Changelog

Alle wesentlichen Änderungen am **D2R Offline Farming Bot** werden hier dokumentiert.

Format basiert auf [Keep a Changelog](https://keepachangelog.com/),
Versionierung nach [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added
- Add a per-character `adjust_players` opt-in (default off) with an „Adjust difficulty“ switch next to the player-count field: without the switch the bot never opens the D2R chat on game entry, skips the three-second fade wait and leaves the player count the game itself stores, so an active Chinese input method can no longer interfere with the start of a farm session
- Add rings and amulets to the item type selection of the Pickit rule builder; both types roll no item tier, sockets or ethereal state, so the builder skips those filters for them just as it does for charms and jewels
- Record kept, sold and dropped item counts for the Act-3 start intake: every vendor sale whose inventory exit the executor confirmed emits `sell_success` with the Pickit context that allowed it, every confirmed drop emits `item_dropped`, and the closing line logs `identified`, `kept`, `sold` and `dropped`; a failing telemetry sink only logs a warning because the actions are already confirmed
- Cache the positions a Lower-Kurast run needs per map seed, so a second run on the same map needs no recorded route: `routes.campfire_file` (now schema 4) stores camp fires, the hut super chests the sweep approves and the Kurast Docks NPCs Cain and Ormus next to the map's waypoint layout anchors, and the sweep flies the remembered anchors instead of replaying the route
- Learn the sweep order automatically: a completed sweep offers the order it actually visited, the cache replaces the stored order only when it covers every anchor and costs less distance, and a newly learned anchor invalidates the old order until a complete sweep writes a new one

### Changed
- Send `/players` only once per D2R client session: D2R carries the value into every later game of the same process, so subsequent games skip the chat command and its fade wait entirely; the setting is reapplied after a client restart or when the character loadout requests a different player count
- Cap the remembered Lower-Kurast chest anchors at eight per map: every learning tick adds each newly visible `JungleChest2` chest, so the set kept growing (more anchors, longer flights, more loaded rooms, more chests found) and `chest_sweep` ran into its step limit; an already oversized file is trimmed on load
- Count dropped items as their own history figure: the funnel, item table, run list, comparison table, run drill-down and both CSV exports carry `dropped`, a dropped keep item no longer counts as lost after pickup, and the item endpoint also accepts `item_disposition=kept_sold_dropped`
- Show a separate dropped-items block in the session summary dialog and the dropped count next to the sold count on the history cards
- Compare the cached waypoint against the live one within four tiles instead of requiring an unchanged map hash: a layout regenerated under the same seed discards its anchors and order on the next learning tick, a snapshot without a loaded waypoint keeps trusting the seed, and a run without route and without anchors ends with `map_anchors_missing`
- Walk the Act-3 start intake to the remembered Cain and Ormus tile when the snapshot does not enumerate them yet, and end fail-closed at that tile instead of skipping the passage immediately; every tick in Kurast Docks learns the seen NPC tiles back into the cache
- Prefer the nearest unvisited map anchor when a finished Lower-Kurast camp relocates, retire an anchor whose super chest this sweep already opened without flying there, and stop targeting a camp fire once a super chest opened: a sweep no longer crosses the map back and forth between chests it already cleared
- Cast faster between teleports: `move_interval_ms` defaults to 200 ms, a teleport counts as blocked after 500 ms instead of 700 ms, an approach retry waits 250 ms instead of 500 ms, and a freshly landed anchor settles after two sweep ticks instead of three

### Fixed
- Fix the chat command being typed into an active input method instead of D2R: with a Chinese IME selected, the layout-mapped virtual keys of `/players N` landed in the pinyin composition window, the submit Enter only committed that composition, and the still-open chat box swallowed every following movement key; the bot now switches the bound game window to alphanumeric IME mode while typing and restores the previous mode afterwards
- Fix the chat input box staying open after the `/players` command on game entry: the submit Enter could arrive while D2R was still registering the typed text and got dropped, so the following force-move keys were typed into the chat box (`eeee`) instead of moving the character; the send key now waits for a text-settle and the command returns only after a close-settle handed focus back to gameplay
- Fix `[stat:<id>]` Pickit rules comparing the raw stat-list value: life, mana and stamina rows are stored as 8.8 fixed point (`ValShift = 8` in `itemstatcost.txt`), so `[stat:7] >= 20` matched every small charm with at least 1 life and stashed them; rules now compare the displayed value
- Fix a Lower-Kurast run ending in `too_far` when the town waypoint lies behind water or a ledge: a stalled force-move approach now tries a perpendicular detour around the obstacle, clicks the visible waypoint object once as second fallback, and only returns `too_far` after both recoveries fail; `too_far` itself no longer interrupts the session but triggers a supervisor exit-and-retry so the character respawns near the waypoint
- Fix a Lower-Kurast sweep flying to the same unreachable chest anchor in every run: an abandoned anchor is now remembered as `blocked_anchors` in the map cache and stays out of the sweep targets, even when the chest becomes visible again; the block stays until a regenerated layout discards it
- Fix a Lower-Kurast sweep standing still for up to twenty seconds at the end of a run: a teleport that leaves the character in place now counts as failed after four casts, so an unreachable chest anchor is dropped in about a second instead of waiting out the six-second stall budget
- Fix the Lower-Kurast map cache filling up with ordinary hut chests: only `JungleChest2` (183) becomes a chest anchor now, `JungleChest` (181) chests are still opened but never cached, and loading drops 181 anchors from existing files so a polluted cache cleans itself
- Fix a Lower-Kurast run aborting with `timeout` right after the last chest: the relocate phase kept flying to unreachable cached anchors until the 45-second step limit expired; an approach without distance gain now gives up after six seconds, two unreachable anchors in a row end the relocate phase so the sweep closes normally, and an expired step reports the stable code `step_timeout` instead of a bare `timeout`
- Fix the dashboard reporting an aborted run as "Farming could not be started": a `last_error` left by a stopped run now appears as "Farming was interrupted"
- Fix operator-facing error banners exposing internal reason codes such as "Unknown error (timeout)": an unmapped code now falls back to one plain message while the code stays in the history detail, and the remaining runtime reasons of the chest sweeps and the local threat clearing have German, English and Chinese texts
- Fix `[stat:<id>]` Pickit rules never matching item affixes on D2R 3.2.92777: items keep their full stat list at `statsListEx + 0xE8` (`unit.stats_list_item_full`, default `0xE8`) while the d2go active list `0xA8` is empty for items, so `charm-high`, `jewel-high` and every other stat rule fell through to the trash rules and a 7 % MF small charm or a lightning skiller grand charm was sold or dropped; item stats now come from the full list, player vitals, gold and hirelings keep `0x30`/`0xA8`, and the storage diagnostic reads the same full list
- Fix the history view showing no kept or sold items for runs whose carried inventory was sold or dropped by the Act-3 start intake: the passage counted sales and drops only in its own log and emitted no item events at all, so the funnel stayed at zero
- Fix a cached Lower-Kurast run skipping one camp while flying only to the other: the travel step read the remembered anchors after learning, so the first trip on a map left the recorded route as soon as the first camp became visible and the cache only ever kept that camp; the remembered set is now read before learning, so the first trip finishes the route and learns every camp
- Fix a relocated Lower-Kurast sweep leaving a freshly reached camp unopened: an anchor counted as visited on the first idle tick after the flight, so a camp whose units were not loaded yet was skipped; an anchor now needs three quiet sweep ticks before it counts as visited, an approach without distance gain is abandoned after ten seconds instead of six ticks (teleport cooldown ticks no longer consume the budget), and an abandoned anchor keeps the sweep running to the next target
- Fix a cached Lower-Kurast run straying further from the camps on every run: learning stored every object of the super chest classes, so ordinary hut chests beside the runes chests and the same tile read under both classes became anchors the sweep then flew to one by one; the cache now learns only the super chests the sweep approves plus the camp fires, ordinary chests, racks and corpses stay open-only, a tile forms at most one anchor, and loading a schema-3 file drops its sweep anchors and order while keeping the town NPCs and the layout binding
- Discard anchors and sweep orders written under cache schema 1 and 2 on load: they could be cut off at the first camp, so the next run replays the recorded route once and learns the full anchor set; the waypoint layout binding stays
- Fix the Act-3 entry intake never running in Kurast Docks: the monster enumeration dropped every Kurast Docks town NPC, so Cain was never found and the step ended after about 100 ms with `town_intake_cain_not_found`; the runtime filter now enumerates `cain1`…`cain6` plus the Act-3 vendors, Cain is resolved across all variants, and the passage resets on every `town_intake` entry instead of staying done for the rest of the core session
- Walk to Cain and Ormus when they are outside click range in Kurast Docks: the town waypoint sits about 20 tiles from the stash where Cain stands, so the intake force-moves to the NPC (bounded to 10 seconds and to visible progress) instead of skipping the whole identification with `cain_too_far`
- Stop retrying an emptied chest with a full hover sweep: after a confirmed click a second hover miss means the body is opened (an empty chest delivers no drops and no readable mode), so the sweep now re-probes the confirmed click point with a small probe budget instead of three anchor phases, opens the drop window and moves on, which removes about 14 seconds per affected Lower-Kurast run
- Fix a run aborting with `route_playback_start_failed` and marking every route of the character stale when the map seed was unreadable for a few ticks right after an area change: an active seed of `0` is now a retryable condition that waits up to five seconds without input instead of counting as proof of another world, so the run continues and no route binding is invalidated

## [0.29.0] - 2026-12-09

### Added
- Identify and sell the carried inventory at the start of an Act-3 run: right after the Kurast Docks town waypoint and before the stash transfer, the intake starts when fewer than `town.entry_intake.max_free_cells` cells are free (default 3, `town.entry_intake.enabled` defaults to on and only `enabled: false` switches it off) and at least one carried item is processable — an unidentified item or an already identified sell/keep match outside the locked cells; Cain identifies every unidentified item, the Pickit chain re-evaluates the carried inventory, explicit `sell` matches are sold at the Act-3 vendor Ormus (monstats `ormus` / 255, with `hratli` / 253 and `alkor` / 254 now available as IDs) with a Pickit re-check before every single input and a sale counted only after the pinned unit left the inventory, and only what the vendor could not take is dropped on the ground with Ctrl+left click while keep matches, unruled items and locked cells stay untouched; a missing Cain, an unconfirmed dialog, an incomplete identification or an unavailable vendor skips the vendor path with a warning instead of blocking the run
- Add Lower-Kurast campfire landmarks so a run flies to the remembered camp fires instead of replaying a recorded route: the fires (`Ecfra`, ID 435) are stored per character, difficulty, game version, map seed and area 79 in `routes.campfire_file` (default `campfire-landmarks.local.yaml`), the first run still follows the route to learn both camps, and every later run teleports straight to the nearest remembered fire and relocates to the second camp after the sweep
- Detect a confirmed player death and rebuild the same queue entry instead of stopping: three consecutive zero-life snapshots fail the run with `player_died`, the dropped main-player body is projected from the player unit segment, and after the rebuild the body reappears in the starting town where it is reclaimed with one hover-confirmed click (bounded approach, finite click budget) before the normal pipeline continues; death detection runs before potion ticks so a dead character never spams healing potions
- Start the configured farm queue right after applying the character in D2R: the dashboard waits up to twelve seconds for the adoptable in-game snapshot after `apply_selection` and starts the queue without a second click on start, and the same pre-start queue validation (including the cow inventory warning) still runs
- Open the town waypoint with Telekinesis on sorceress profiles: a waypoint beyond the click gate but inside `pathing.chest.telekinesis_distance_tiles` is opened through the confirmed hover with the right-mouse skill, and a failed cast falls back once to walking plus left click
- Keep city keys (`[name] == key`) in the `lk-superchests` Pickit profile, so keys left on the ground in Lower Kurast are picked up when a locked super chest drops one; the Akara restock before the run stays the primary supply and the `pk1`–`pk3` Uber keys stay in the `keys` profile
- Keep Ort (`r09`) in the `lk-superchests` Pickit profile through its own `ort` rule, so the rune stays in the inventory while the Io-through-Zod rule keeps covering the high runes; the rule can be disabled on its own
- Add a config-driven inventory height (`loot.stash.inventory_rows`, default 4, validated 1–8) so a big-inventory mod (up to 10×8) is picked up, capacity-checked, cow-preflighted and lock-edited correctly without misdetecting rows 5–8 as out of bounds; vanilla 4-row inventories and 720p stash geometry stay unchanged, and the row count is surfaced to the UI via `inventory_rows` in the status API
- Persist structural layout anchors (waypoint and entrances) in newly recorded route bindings, so field-route playback can match the live layout tolerantly instead of by an exact whole-snapshot hash
- Buff the Nova Sorceress with Energy Shield alongside Frozen Armor, cast through a field-ready prebuff on entering the first outdoor area, and support an optional Call to Arms offhand (Battle Command/Battle Orders) for the +1 skill window
- Add official Simplified-Chinese D2R names for areas, skills, base items, uniques and sets: the catalog generator reads the `zhCN` strings column, `go generate ./internal/world` emits `web/src/i18n/generated/game.zh.json`, and the UI resolves Chinese names instead of the English fallback
- Add an object area marker (`AreaID`/`AreaKnown`, read through the unit's `path → room → level → area` chain) to the World model, so the Lower-Kurast chest sweep only targets objects whose map marker still belongs to the live area instead of stale units from a room the character just left
- Add jewels and small/grand charms to the `lk-superchests` Pickit profile, so Lower-Kurast runs also keep `jewl`, `scha` and `lcha` drops
- Log the confirmed hover offset (`offset_ref_x`/`offset_ref_y`, reference pixels at 1280 px client width) with every `entity click confirmed` line, and add `pathing.click.preferred_offsets` so those measured offsets are tried before the spiral, scaled with the client width like the world projection; object clicks reach a known sprite on the first probe while monster aiming keeps the plain projected anchor
- Open Lower-Kurast superchests and racks with Telekinesis on sorceress profiles: the chest operator casts the bound right-mouse skill (ID 43) on the confirmed hover without moving the cursor, the sweep raises its approach gate to `pathing.chest.telekinesis_distance_tiles` (default 18, negative disables, max 40), and a missing binding or failed cast falls back once to walking plus left click instead of skipping the object
- Add an optional `max_owned` cap to Pickit rules and limit the `lk-superchests` `city-keys` rule to 4 keys, so grounded city keys are only picked up while the inventory stack stays below the cap instead of filling the inventory
- List small, large and grand charms in the Pickit type picker (`scha`, `mcha`, `lcha`) under their game names, so an existing charm rule reads as a real summary instead of "selected items"; a charms-only selection drops the item-tier, socket and ethereal filters that charms cannot have instead of writing a rule that never matches
- Identify unconfirmed Pickit keep candidates in town: an unidentified magic/rare/set/unique/crafted keep match is queued for Cain and re-evaluated with the same rule chain, so a keep confirmed by `[stat]` waits for the next run start to be stashed while a rejected or unmatched result is sold at Akara instead of occupying an inventory cell forever
- Judge Lower-Kurast charms by their rolls: `charm-high` keeps 7 % MF, +life, resistance and skiller values, `charm-trash` sells identified low rolls, `charm-hold` picks up unidentified charms only until the town evaluation, and `max_owned` caps both charm rules at three plus `city-keys` at four
- Add a valuable-attribute multi-select for charms and jewels in the Pickit rule builder: a charms/jewels-only type selection offers the curated attribute list the core delivers in the Pickit catalog (`valuable_stats`, every ID verified against `itemstatcost.txt`), each attribute carries an editable minimum, all IDs of one attribute must be met while selected attributes are alternatives, and a keep selection also appends a sell rule for identified items without those attributes
- Bind the inventory and transmute click geometry to exact client resolutions: `loot.stash.inventory_geometry` and `loot.cow_portal_recipe.transmute` hold one entry per `<width>x<height>` client size, a missing or unsupported entry ends the step before the first input with `inventory_geometry_unavailable`, `cow_transmute_geometry_unavailable` or `unsupported_resolution`, and a cell outside the client ends with `inventory_geometry_outside_client`
- Add an anchor sweep for object targets: `pathing.click.anchor_offset_tiles_sweep` (default `[0, 4]`, at most 4 entries of 0–8 tiles) gives every object target one extra full `max_hover_attempts` budget per anchor, and a failed click now logs the anchor, sweep phases, total probes, base client position and the last 16 probe points
- Add German, English and Chinese texts for `hover_not_found`, `unsupported_resolution`, `inventory_geometry_unavailable`, `cow_transmute_geometry_unavailable` and `pre_start_exit_failed`, so these reasons no longer surface as raw codes

### Changed
- Re-evaluate the stash backlog after the Act-3 start intake: the precheck decided while the carried inventory was still unidentified, so freshly identified keep matches never reached the stash in the same start; the decision is now refreshed against the current inventory when the passage ends
- Judge jewels by their rolls like charms: `jewel-high` keeps 15 % faster attack rate, 40 % enhanced damage, 10 % resist all or 10 % attack speed with 25 % enhanced damage, `jewel-trash` sells identified low rolls and `jewel-hold` picks up unidentified jewels up to four, while small charms with +4 resist all or +3 maximum damage now count as valuable
- Show rules the builder cannot describe (e.g. `[stat:80] >= 7`) with their raw Pickit text and the configured `max_owned` cap in the rule list, and edit both inline through a detail toggle on the rule instead of only through the advanced Pickit text editor
- Accept Lower Kurast without a route assignment once fires are remembered for the map: the run reports `available` in `--runs-inspect` with an empty `route_id`, the session plan no longer demands a binding, and a run without route and without landmark ends with `campfire_landmarks_missing` instead of a route error; an assigned route stays available as a fallback
- Classify `player_died` as a direct current-area retry (same queue index, `memory_gated_current_area` exit) and keep the offline exit write-free while the death screen is shown: the death area is not pinned as a lock context, so the handoff after the town respawn still matches and no evasion teleport heads toward the body
- Stop Lower-Kurast chest sweeps from starting a fight: a monster that blocks a super chest, rack or pickup is now left behind with one bounded retreat teleport (12 tiles away from the attacker, at most two attempts, `chest_blocker_evaded`) instead of the object-bound local clear, so the camp group is avoided and no attack input is ever sent; other chest-sweep runs keep the local clear
- Accept an already running game in the run's own home town when the farm queue starts: starting the queue while the character stands in the first entry's town (e.g. Kurast Docks for Lower Kurast) continues in place instead of demanding the Act-1 camp, and when the stored start position does not match the run's spawn egress the travel step hands off to the town waypoint instead of aborting
- End a Lower-Kurast run in its own home town: a run whose return origin is Act 3 completes right after `wait_origin_town` confirms Kurast Docks instead of replaying the town egress and the Act-1 waypoint handoff, and the successful exit resolves its authorization at the home town the run actually ended in (area plus character identity and seed), so Save & Exit and the restart loop both happen where the run finished
- Leave picked loot in the inventory and stash it at the start of the next run: a finished run no longer detours to the personal stash after `wait_origin_town`, the next start transfers the carried keep items before it walks to the waypoint, and only a real backlog opens the stash
- Open the personal stash in every town (Rogue Encampment, Lut Gholein, Kurast Docks, Pandemonium Fortress, Harrogath) because the stash is addressed through its memory object; the Akara restock and the waypoint handoff stay tied to the runs that return to Rogue Encampment
- Skip city keys (`key`) in the personal-stash transfer so they stay in the inventory for locked Lower-Kurast super chests
- Start a fresh Lower-Kurast game directly in Kurast Docks: a run whose return origin is Act 3 now keeps its home town instead of detouring through Rogue Encampment first, and the travel step replays the Act-3 spawn egress to the waypoint; Act 1 stays required for Merc rescue, and adopting an already running game still requires the Act-1 camp
- Accept the run's home town as a queue start area in the session verification and the game-start hint, so Act 3 runs no longer report "D2R must be in the Rogue Encampment" while standing at a valid Kurast Docks start
- Detect the highlighted offline character row from the screenshot itself: the closed golden selection frame gives its position and size, its name band is located structurally and compared scale-free against the catalog anchor, so the selection no longer depends on a fixed row grid and a fixed name sub-region and keeps working across resolutions, window scaling and UI mods
- Make Frozen Armor, Energy Shield and Static Field optional on both sorceress profiles: `required_skills` keeps only the base duty skills (Blizzard: Teleport, Town Portal, Blizzard, Ice Blast; Nova: Teleport, Town Portal, Nova), an unbound Frozen Armor drops the Blizzard town-ready buff, unbound defense buffs are filtered out of the Nova field-ready prebuff so the hook still completes, and a stored config that still lists those skills under `required_skills` is demoted to `optional_skills` on load
- Make Static Field and Telekinesis optional skills on both sorceress profiles, so the eight F-keys can hold the CTA pair next to the character's real skills: `required_skills` drops to the base duty skills, an unbound Static Field removes the Mephisto opener including its three-tile approach, an unbound Telekinesis falls back to walking plus left click, and hook actions whose skill has no binding are dropped at executor construction with a warning instead of failing the run
- Generalize the character setup's optional-skill block, which still described itself as Teleport/Enigma-only, to plain optional skills that the bot skips when their key stays empty
- Verify a field-route start layout against `map_seed` plus structural anchors (waypoint required, entrances checked only when loaded, chests and portals ignored) instead of requiring the exact whole-snapshot SHA-256, so re-teleporting into the same game no longer fails with `route_layout_mismatch` just because lootable chests or far entrances were loaded differently; legacy bindings without anchors keep exact hash matching
- Generalize the Hammerdin weapon-swap CTA prebuff into a class-agnostic plan (tail buffs and combat-slot restore) and attach it to the Nova Sorceress, so both classes share one BC → BO → BC → buff → restore state machine that skips the swap when CTA bindings are absent
- Make the Hammerdin's Teleport an optional skill so characters without the Enigma runeword can farm anyway: Teleport moves into `optional_skills` on all four Hammerdin profiles, a missing Teleport key no longer blocks run readiness or the farm queue, teleport approaches degrade to bounded walk steps, and only real teleports count against the engage budget; the character setup shows Teleport as an optional block, and the Cow preflight keeps its separate Teleport requirement
- Drop the Chain Lightning bridge from Nova combat: Nova has no real cast delay, so the attack simply waits for the next `attack_interval_ms` instead of weaving an unspent left-click skill
- Identify Lower-Kurast `JungleChest2` superchests from the hut class alone instead of requiring an armoury or weapon rack in the same snapshot, because those stands are ordinary objects that a scan can miss entirely; `JungleChest` still needs a nearby rack or an already seeded chest
- Complete the last farm-queue entry of a run with a foreign home town (Act 2–5, e.g. Lower Kurast) in place instead of casting a town portal: when the supervisor leaves the game right afterwards (queue wrap or stop-after-run), the run ends after its loot phase in the current area and Save & Exit handles the handoff; Act-1 runs keep the Town return because that handoff restocks potions and scrolls for the following game, and every earlier entry keeps it for the next run in the same game
- Drop the flat `loot.stash.inventory_left/top/cell_width/cell_height` and `loot.cow_portal_recipe.transmute_x/transmute_y` keys together with their defaults: the config is parsed strictly, so an existing file with the old keys now fails to load instead of silently clicking outside the inventory, and geometry is never derived from another resolution

### Fixed
- Fix the start intake never running on an existing config: a `town.entry_intake` block without an `enabled` key defaulted to off, so a nearly full inventory was never identified or sold in town even though the run logged `inventory_full`; a missing key now counts as on and only `enabled: false` disables the intake
- Fix loot blocked by a monster staying on the ground in Lower Kurast: the pickup safeguard rejects the item before the first click, so the chest sweep now fights the guarding monster once inside a ten-tile radius of the drop and re-offers the same item afterwards, while the chest click itself keeps the configured evade policy
- Fix a chest sweep wandering off after an empty chest: pickup candidates are now limited to ten tiles around the last opened object, so leftover loot from an earlier chest no longer pulls the character across the area
- Fix route playback standing still for several seconds on an unreachable waypoint: a point without any progress is now skipped after 2.5 s instead of waiting for two confirmed inputs
- Fix the session stopping with `game_exit_failed` after a single unreadable snapshot: a pinned exit context now tolerates an incomplete read for six seconds, clears the grace on a fully read snapshot and fails closed only when a readable snapshot proves a different area
- Log a rejected route playback with its point index, drift distance and local correction count, so a `route_drift_exceeded` abort can be told apart from an impassable route instead of leaving only the reason code
- Fix carried gold being reported as unknown when the player probe falls back to the active stat list: gold is a base stat, so the snapshot now reads the base list first and only falls back to the active list, and an unavailable or too low gold amount no longer ends the optional town restock — the restock is skipped with a warning while the mercenary rescue and the run continue
- Fix the farm queue stopping silently when run readiness fails: the concrete reason is now logged as an error both by the readiness check and by the queue unit, so an aborted start is visible in the log instead of looking like a hang
- Fix a failed run never restarting when the character already stands in a town: the recovery town portal can only fail with `unexpected_area` from inside a town, so a confirmed town now retries the same queue entry with a memory-gated Save & Exit and lets the new game's readiness handle the mercenary rescue
- Fix runs aborting with `telemetry_failed` right after the Act-3 town waypoint: the `town_intake` step had no history stage, so the fail-closed telemetry emit ended the run before the route started; a regression test now covers every pipeline and cow step
- Fix `max_owned` counting pieces in protected inventory cells: the cap now only counts the stock outside the `inventory_lock` grid, so charms and keys the operator deliberately parked in locked cells no longer block further ground pickups of the same code
- Fix kept runes staying on the ground when a monster is nearby: the pickup guard rejects an item before the first click, so the chest sweep now re-offers `keep` loot blocked by `monster_nearby` after three seconds (twice per item and sweep) and keeps the pickup phase open for a pending release, instead of skipping the drop for the rest of the area
- Fix runs stalling with `waypoint_destination_timeout` when the waypoint panel swallows the destination row click: a run that is still in the start town replays the act tab plus row click once after 6 s, reopens the waypoint with the hover-confirmed object click and selects the row again, and only fails closed with `waypoint_destination_timeout` when the entry area stays unreached
- Fix the farm queue failing at `character_selection` in a 720p client when the character anchor was only captured for 1080p: the name comparison scales the template to the measured name band and is resolution-independent, so a missing anchor in the active template profile now falls back to the same-named anchor of the other profile, while a capture still writes into the active profile and an anchor missing everywhere keeps failing closed
- Fix the farm queue ending the session with `mercenary_state_invalid` right after adopting an already running game: the first in-game snapshots can still report the hireling as unknown while D2R activates its unit, so run readiness now retries an unreadable hireling for up to six seconds (one warning with the raw Merc fields, an error on expiry) and keeps the fail-closed outcome afterwards instead of killing the session within a second
- Fix the session stopping with `game_exit_failed` (“无法安全退出游戏”) when a run ended outside Rogue Encampment: Save & Exit now accepts any memory-proven in-game area, retreats up to 12 tiles away from the nearest hostile first (at most two attempts, never an attack) and then exits on the spot instead of aborting the session
- Fix `too_far` aborting the run right after stashing in a foreign town: the stash detour leaves the character at the far end of Kurast Docks, so opening the town waypoint now walks there with Force Move when it sits beyond the click gate and waits for the character to settle before the hover click; the failure message for an unreachable waypoint is translated in all three UI languages
- Fix `stash_not_found` aborting an Act-3 run at the start of a fresh game: the personal stash sits in the upper Kurast Docks area, which D2R only streams once the character walks up, so a run that carries keep loot now walks the town waypoint egress first and stashes afterwards instead of waiting for an object the World model cannot see yet; Act 1 keeps stashing before the waypoint because the character starts next to the chest
- Fix Save & Exit failing right after a town portal: the first `Esc` went out only ~0.5 s after the portal, while D2R still ignored keyboard input during the fade-in, and the single 1.5 s retry plus 5 s menu timeout ended the session with `game_exit_failed` in the home town (character left standing in Act 3). The input settle is now 1.2 s, the `Esc` repeats up to four times three seconds apart while Memory still reports the menu as closed, and the menu confirmation waits 15 s (overall 45 s)
- Fix Lower-Kurast superchests ending as `chest_skipped` when the operate fails on presentation instead of on the object: a target that projects outside the clickable client area (`chest_projection_failed`) is now treated like "too far", and a hover miss from Telekinesis range but outside the 8-tile walking click range flies once closer and retries, so both cases end in `chest_opened` instead of a skipped chest; the approach lands four tiles in front of the blocked chest tile and stays inside the six-teleport budget, and `chest_hover_not_found` / `chest_approach_exhausted` is only reported after it
- Fix the run aborting with `town_portal_failed` one tick after the cast key when that snapshot read an empty right-mouse slot: an unreadable slot (0) no longer counts as a proven wrong selection, the skill selector keeps waiting for a confirmed skill or its timeout, and a failed cast now logs the live skill id plus the selector cause instead of leaving only the generic operator message
- Fix runs aborting with `town_restock_state_invalid` when the operator belt layout has no mana column: an empty belt column now means "no refill need" instead of an invalid fill target, and a contradictory restock state is logged with its resource levels and skipped for that run instead of ending the session
- Fix high runes below Pul being left on the ground in Lower Kurast: the `lk-superchests` Pickit profile now keeps Io through Zod (`r16`–`r33`) instead of starting at Pul (`r21`), so `r16`–`r20` (Io, Lum, Ko, Fal, Lem) are picked up
- Fix the farm queue failing on the character screen with the operator message "cannot start the game safely" while D2R was waiting at a valid offline character selection: the queue unit looked for the character's save under the vanilla `Saved Games\Diablo II Resurrected` folder instead of the mod manager's `mods\D2RMM`, so the catalog held only a placeholder without a class and the start aborted with `character class "" is unsupported`; the queue now uses the same `-mod`-aware save directory resolution as the character list (cached while the passive monitor still holds D2R attached), and a placeholder entry reports its save reason instead of an empty class
- Fix the farm queue refusing to start with `game_start_failed` although D2R was in a valid state: the session plan demanded the character anchor, the Play template and the difficulty dialog under `configs/ui` only, so a character whose anchor was recorded for 1920×1080 (kept in `configs/ui-1080`) failed the check within milliseconds and the queue runtime was never built; the templates are now looked up in every supported resolution profile, and a failed queue-unit construction is logged with its cause instead of surfacing only as the generic operator message
- Fix the offline character selection failing with `character_selection_unconfirmed` although the configured character is marked: the highlighted row at the top of the list sits directly under the golden tab bar, and the list's left edge is a semi-transparent line over the moving scene whose brightness hovers around the gold threshold (measured 44–100 % coverage, the right edge stays at 93 %), so demanding both vertical edges rejected a clearly marked row; the above/below check now only looks at the four rows next to the frame, one golden side column is enough, and a frame is ranked by how completely its side column is golden before its position and size, so a scene light that happens to form a line pair no longer wins over the closed selection frame. A text row now needs only a fiftieth instead of a thirtieth of the row width in bright pixels, because a two-letter name yields 6–8 per row at a 306-px row and used to be split into fragments that no longer counted as a name band; the name difference threshold drops from 0.45 to 0.30 because a marked `ws` row measures 0.00–0.15 while another character measures 0.42–1.00, and a frame without a readable name band counts as a miss instead of aborting the whole selection. Every unmatched row is logged at info level with its difference, the detected frame and the down steps, and the panel crop of each of the first six down steps is stored under `diagnostics/character-select` so a still failing screen can be inspected instead of guessed
- Fix the loot phase ending on an unreadable item walk: an item unit skipped after a failed field read now marks the scan as unverified, so a missing candidate no longer counts as proof of an empty floor and the run keeps scanning for about one second before it continues to the town portal; container truncation alone never delays looting because it cannot hide a ground item, and the `run loot scan` log now carries `item_units_unreadable`
- Fix guided route recording still failing with `recording_town_portal_missing` while the Tome of Town Portal sits in the inventory: an item unit skipped after a failed field read now marks the walk as incomplete (`State.ItemsTruncated`) instead of only disappearing from the list, and the recording preflight keeps waiting up to five seconds for the book, logging the observed inventory codes, before it rejects the start
- Fix existing sorceress configs never offering a Telekinesis key in the character setup: the optional `telekinesis` entry was only seeded for new configs, so a stored Blizzard/Nova profile that still listed Static Field as required and knew no Telekinesis kept opening super chests by walking into left-click range; loading now adds the missing optional entry on the right slot without touching required skills, skill pairs or an existing declaration
- Fix inventory items vanishing from the world model when the item segment holds more units than the snapshot bound (a large shared stash): the walk stopped at the first 512 accepted units, so tomes, scrolls and the cube appeared or disappeared depending on hash-bucket order, and a recording could be refused as `recording_town_portal_missing` although the tome sat in the inventory; every container item of the player is now kept (bounded to 2048 with an explicit truncation flag) while ground and foreign units are reduced to the 256 nearest, and a truncated read no longer counts as proof of a missing tome
- Fix the recorded-route failure screen showing only “this action is currently unavailable”: the routes API overwrote every failed recording with `route_workflow_failed`, so the coordinator's concrete reason never reached the UI; the workflow reason now carries that code, and `route_workflow_failed`, `route_workflow_cancelled` plus the new `recording_town_portal_missing` have German, English and Chinese texts
- Fix the post-recording safety return discarding a frozen candidate when the town-portal select key was not confirmed within 1.5 s: the selection is retried up to three times and the concrete cause (`right_skill_selection_unconfirmed` with wanted and observed skill) is logged; a recording also refuses to start with `recording_town_portal_missing` when a readable inventory holds no Tome of Town Portal, because the promised return could never be cast; a truncated inventory read never proves that absence and stays permissive
- Fix guided route recording aborting with the generic “this action is currently unavailable” hint: pressing the finish key where the recording started never produces a route segment, which was folded into `route_candidate_invalid`; that case now reports its own reason `recording_route_too_short` (“move a few tiles away from the start before you finish”), and the remaining unmapped reasons (`route_candidate_invalid`, `recording_timeout`, `recording_conflict`) have German, English and Chinese texts instead of the fallback
- Fix the route candidate list failing with `route_candidates_unavailable` while a freeze was still being written: listing now serialises against the freeze and skips candidate directories that do not have `candidate.yaml` yet, instead of leaving the routes page on its previous state
- Log an aborted guided recording as `guided route workflow failed safe` with reason, run, role and character, so the rejected gate is visible in the log file instead of only in the snapshot
- Fix the desktop app failing to start after the upgrade with `core_start_failed` for existing installs: the sorceress profile validators demanded exactly five `required_skills`, so a stored config that still lists Static Field there (and no Telekinesis at all) was rejected at boot; the contract now requires only the five base duty skills, accepts Static Field and Telekinesis in either list, and treats an undeclared optional skill as simply unbound
- Fix spurious `chest_hover_not_found` skips on the large Lower-Kurast superchests at 1080p: the hover-search spiral was kept at its 1280×720 pixel steps while the world projection already scaled by 1.5, so the probe covered only about 44 % of the sprite area; the spiral now scales with `ClientWidth / 1280` and 1280×720 keeps an identical step size
- Backfill the Chinese catalog with the storage-compaction session-summary banner, Pickit keep/sell labels and the v0.28.0 stash and storage error texts, so the Chinese UI no longer renders raw keys for the new storage flows
- Add the missing German and English translations for the crash screen and the Chinese language name, and complete the Chinese catalog with the Blizzard profile, character-unlock, route-conflict, and Cow recovery texts, so all three locales stay key-identical and the UI never renders raw keys
- Fix idle deadlock after town-portal arrival when the waypoint tile is not yet activated: a bounded force-move probe marches toward the personal stash (which sits right beside the waypoint in Rogue Encampment) to force the engine to instantiate the waypoint cell, while the full layout and hash gate still must pass before any interaction, and it fails closed on budget expiry instead of hanging silently
- Scale the world-to-screen projection tile size linearly with the live window so 1080p aim and Force-Move distances reach their targets instead of landing short of center: the tile pixel scale was calibrated for 1280×720 and applied unchanged at 1920×1080, which made waypoint clicks, town-portal placement, and town walking all move the cursor a too-small range; 1280×720 keeps an identical factor of 1.0
- Stop the town route from replaying the far landing-portal-to-waypoint edge after the cold-start activation nudge: once the nudge has marched the character, the graph origin no longer prefers the still-in-range town portal, and when the waypoint is visible but still outside click range the preparation marches straight to the live waypoint object and hands off there instead of walking the recorded portal→cain→akara→waypoint route; this also overrides the route test's forced portal-arrival origin so the run goes directly to the waypoint
- Fix the dashboard "use in D2R" character selection and its difficulty-entry follow-up failing with "input window not bound": the offline window/profile gate ran before the selector and difficulty loops, but stopping the passive monitor releases the input binding first, so resolve the resolution profile inside each loop after the window is rebound instead of up front
- Fix the character-capture wizard failing permanently with `screen anchors are ambiguous` at 1080p while the selected character's scene lighting differed from the calibration screenshot: the anchor comparison now normalizes the mean brightness of the checked region, so day and night variants of the character screen are both accepted while an open difficulty dialog or a covered window is still rejected
- Fix the character catalog losing its D2RMM characters right after a successful capture: the save-directory resolver now remembers the last successfully read `-mod` argument, because D2R is detached after the screenshot and the then-unreadable command line silently fell back to the standard save path
- Fix "unable to stash" on a client size that was never calibrated: the stash geometry was a single 1080p-calibrated value that `screen.IsSupported` let through at 1280×720, so the click was clamped to the client edge and landed outside the inventory; geometry is now resolved per exact client size and an uncalibrated size ends fail-closed with zero input
- Fix `hover_not_found` on the small town waypoint: all probes stayed inside a 22×16 px patch with no unit under the cursor and there was no close-in retry, so the click loop now sweeps additional anchors for object targets and the town waypoint walks up to two bounded times to within 4 tiles before it fails, and the terminal log carries the full probe trajectory
- Fix "unable to exit" on a transient `MapSeed == 0`: the offline exit machine failed hard on the first incomplete context, so it now waits up to three seconds (one warning, no input at all) when no context was ever bound and keeps the fail-closed outcome afterwards; its log now carries `map_seed` and `map_seed_valid`
- Fix the farm queue not starting when a game is still open: with `adopt_existing_game=false` the character selector waited silently for 19 seconds, so the queue now leaves the open game first through the same fail-closed exit machine (`stage=pre_start_exit`, reason `pre_start_exit_failed`), and the selector logs its wait once per attempt and distinguishes "a game is still open" from "window unavailable" on timeout

## [0.28.0] - 2026-10-01

### Added
- Add automatic compaction of normal and flawless gems, skulls and El–Ort runes after confirmed stash overflow, then resume the original item transfer
- Add isolated one-recipe acceptance commands with an optional pause before transmute
- Show confirmed storage compaction results as a separate expandable category in the session summary
- Add a CASC-backed catalog of 23 storage recipes and a read-only `--storage-inspect` diagnostic for manual collection research
- Add verified shared gem, skull and rune inventory counts and active material tabs to the World model and runtime traces
- Add atomic Ctrl+Shift clicks and guarded embedded stash Cube actions with live-verified gem and rune transfers and tab timing
- Add isolated `storage-transfer:gsr` and `storage-transfer:r01` input tests for tab timing and one verified stash-to-Cube round trip
- Add a bounded storage recipe planner and executor with one-click ingredient loading and verified Cube results
- Add an item-quality filter to the Pickit rule builder, including normal unsocketed bases, and show the selected quality in saved rules

### Fixed
- Reposition Blizzard Sorceress after two seconds of casts without observed clear progress, retaining safe Cow landings and bounded recovery instead of treating every click as effective combat
- Check Sorceress target projection before skill selection so an unreachable target does not trigger a Blizzard selection immediately replaced by Teleport
- Allow storage compaction to select its material tab from Personal, Shared or Materials instead of requiring a material tab to be open already
- Preserve storage-compaction item context in session errors and history, and show clear localized stash failure messages
- Let operators choose keep or sell when creating Pickit rules and change the action of existing rules in the editor
- Dismiss Pickit success messages after five seconds so they no longer cover editor controls
- Preserve the complete run configuration and external stop decisions in diagnostic traces so Cow preflight and mercenary aborts can be replayed correctly
- Apply session mercenary-death protection and controlled failure return to standalone diagnostic runs, saving traces after recovery instead of blocking in combat
- Prevent Blizzard Sorceress attacks from interrupting recovery teleport selection or delaying it with Blizzard's cooldown
- Prefer aimable living route-clear targets and recover after two seconds without Sorceress attacks, independently of mercenary kills, with bounded retargeting and safe repositioning

## [0.27.0] - 2026-09-28

### Added
- Add a separate sidebar character-unlock flow with resumable setup, selection capture, and skill bindings without repeating onboarding
- Add Blizzard Sorceress for all six routes, with Ice Blast bursts between Blizzard casts, Frozen Armor town prebuff, three Static Field casts against Mephisto, and mercenary support
- Zoom the desktop window with Ctrl+mouse wheel, Ctrl++ / Ctrl+- and Ctrl+0, and keep the last factor between 50% and 200%
- Add interval equipment repair at Charsi during post-run town handoff

### Changed
- Retry a Hammerdin CTA confirmation flake once in place, then Save & Exit and consume the session retry budget instead of stopping the session
- Show only stashed or sold identities in the session summary item lists so cow trash no longer pushes kept gems off the first page
- Verify the committed embedded UI bundle and a clean working tree before building release artifacts

### Removed
- Remove unused durability-gated `PlanRepair` so interval Charsi repair stays the only repair path

### Fixed
- Refresh dashboard statistics and their date range when closing the session summary, preserving the selected period
- Recognize an empty Town Portal tome when D2R omits the quantity stat and uses an unallocated empty stat array, so Akara restock is not skipped
- Allow deleting route drafts from another character or difficulty without changing the active selection
- Refill a known low Town Portal tome at Akara before the first run and during town handoff, and verify the full tome after one bulk purchase
- Fix route recording to carry the selected difficulty, reject conflicting confirmed character contexts before recording, and explain candidate test conflicts
- Fix the mercenary requirement hint to name the selected combat profile in character setup and settings
- Retry a Wirt's Leg pickup miss with Save & Exit instead of failing the session
- Walk a visible Akara in from beyond the fifteen-tile town gate before the Cow tome buy and every other Akara service, instead of aborting at the tent
- Stamp route playback start with the tick clock so a route-clear event in the same tick cannot drop the run from history
- Count item keep lines from completed keep chains so a stash without a pickup in the same run is not shown as picked up
- Keep a transient unreadable map seed from aborting an active route clear as `route_threat_state_invalid`, and log the concrete route-hold error
- Retry a dead Tristram return-portal click once on the same UnitID, then Save & Exit and retry the same Cow queue index
- Drop a leftover personal-inventory Wirt's Leg before Cow setup instead of stopping the session
- Retry a Wirt body hover miss with Save & Exit instead of failing the session
- Retry a Cow portal hover miss after transmute with Save & Exit instead of failing the session
- Identify unmatched Cow town-dump items at Cain before selling them so unidentified junk is cleared without selling a later keep-match
- Build the history index after the Core handshake path so a cold start with accumulated telemetry does not enter desktop recovery
- Keep a registered custom installation directory unchanged during interactive installer upgrades

## [0.26.0] - 2026-09-09

### Added
- Add class portraits and build badges to the README so GitHub visitors can see supported classes at a glance
- Sell unlocked non-keep inventory junk in Rogue Encampment before Cow preflight when a Wirt's Leg and Town Portal tome would not fit

### Changed
- Restock Cow Level healing and mana from character belt layout and refill targets instead of requiring leftover seed potions in each column
- Retry Hammerdin boss combat that makes no confirmed progress within 25 seconds instead of stopping the session
- Replace the tabbed settings page with a single overview of character, bot and system settings, a build-badge character bar, direct fields for frequent values and modal focus panels for route order, key bindings, inventory protection and maintenance

### Fixed
- Approach a wandering Akara within eight tiles before the Cow recipe-tome click instead of aborting at the fifteen-tile hover gate
- Allow combined Pickit filters with any socket count or no sockets, and treat readable unsocketed items as known zero sockets
- Keep an active route-loot pickup across reconciled route-point advances instead of aborting the session with a duplicate pickup start

## [0.25.1] - 2026-08-28

### Added
- Show a session-end dialog with wall-clock duration and expandable kept/sold item aggregates
- Let character settings set Akara healing and mana restock thresholds per combat profile

### Changed
- Recover a stuck Act-1 stash approach by walking back to the portal or waypoint once, then Save & Exit and retry instead of stopping the session
- Retry a failed Town Portal click with a direct current-area Save & Exit instead of ending the session

### Fixed
- Keep Battle-Orders life and mana percentages honest after damage drops below the unbuffed stat cap
- Drink a healing potion at critical HP when the rejuvenation column is empty
- Keep the stabilized retry-return source area valid while a Town Portal transition still exposes the pre-load snapshot
- Show Resume on the dashboard when a session is paused between routes, instead of the Pause hotkey chip
- Load the session-end summary without a page limit on the history summary endpoint
- Keep session history readable after a direct current-area Save & Exit or start-town normalization so the session summary still counts kept and sold items

## [0.25.0] - 2026-08-27

### Added
- Add a 2026-08-23 follow-up repo effort evaluation (same eight criteria as 2026-07-31) under `docs/reviews/`
- Add bounded emergency run recovery with a local portal clear, one portal retry, direct current-area exit, and same-index restart
- Add fresh-game Act 2–5 spawn normalization through global system Egress routes
- Add correlated recovery lifecycle telemetry and live recovery status to the Core API and dashboard

### Fixed
- Allow fresh queue games that start in supported Act 2–5 towns to reach spawn normalization and tolerate the transient unknown area during waypoint loading

### Removed
- Remove Cursor canvas snapshots from `docs/reviews/`; the Markdown evaluations are the git-readable record

## [0.24.0] - 2026-08-23

### Added
- Add a source-available license, public README, installer note, and screenshot slots for a public GitHub listing
- Add language-neutral Pickit rule summaries and confirmed profile deletion that removes every character-route assignment atomically

### Changed
- Show session route-execution progress beside the queue position on the active dashboard run panel
- Drop duplicate queue-size copy from the dashboard header and farming panel
- Replace the Pickit editor with the approved responsive profile workspace, searchable multi-select rule builder, manual expression editing, keyboard-accessible assignments, and automatic assignment cleanup on confirmed profile deletion
- Delete unassigned Pickit profiles immediately and reserve the confirmation dialog for profiles assigned to at least one route

### Fixed
- Keep long failure reasons from overlapping route names in dashboard recent executions
- Align Pickit profile header actions with the profile name
- Fix visible terminology so routes, route recordings, route executions, queue cycles, and sessions are no longer conflated as runs
- Include normal Lower Kurast hostile classes in runtime snapshots so chest-blocker recovery can start its local combat clear
- Confirm Mercenary death and retry-return arrival across fresh, area-stable snapshots before aborting a run or casting a recovery portal, reject an authoritatively empty active portal tome before RMB input, and preserve both failure reasons when recovery fails

## [0.23.0] - 2026-08-22

### Added
- Add dynamic German and English switching across React, Electron, Recovery, and the Windows installer
- Add route-purpose hints before recording with recommended loot targets and a direct link to Pickit configuration

### Changed
- Replace localized Core and API presentation fields with stable codes and structured parameters for renderer-side translation
- Show a German or English language selector when the Windows installer starts interactively
- Darken the app shell, cards, sidebar, and warm gradients while retaining ember orange as the primary fire accent
- Redesign the dashboard around app-wide selection, persistent queues, shared-period history statistics, and Core-projected active-run stages

### Fixed
- Reduce the global verified-town delay before Save & Exit from three seconds to 500 milliseconds
- Match dashboard chart tooltips to the dark prototype, round route rates to one decimal place, and remove the duplicate visible route-value list
- Verify Town Portal destinations and retry one blocked entry through bounded local clear, teleport, and hover-confirmed click
- Send `/players N` with layout-mapped virtual keys and wait three seconds after a new game start so D2R chat actually receives the command
- Cancel the post-start `/players N` fade wait immediately when the queue context stops
- Operate Lower Kurast objects with unreadable Mode exactly once and still wait for delayed drops
- Preserve chest blocker UnitIDs and probe attempts in runtime traces so local clear and retry replay deterministically
- Give Bone-Spear Necromancers a bounded Lower Kurast blocker clear using Amplify Damage followed by Bone Spear
- Wait for drops and run pickup after every operated Lower Kurast chest or rack, then resume the same hut cluster
- Report failed hut racks as `rack_skipped` without splitting their shared blocker-recovery state machine from chests

## [0.22.0] - 2026-08-20

### Added
- Add a per-character offline players setting (1–8, default 1) and send `/players N` once after each certified game start
- Add read-only `--object-inspect` to capture object IDs, modes, catalog names, and key-stack quantity stat 70 before Lower Kurast product IDs are committed
- Catalog live Lower Kurast Supertruhe and hut-rack classes (`JungleChest` 181, `JungleChest2` 183, `ArmorStand1` 104, `WeaponRack2` 107) with object Mode and Base-first item quantity
- Add `WaypointTargetLowerKurast` (Act 3 row 5, Area 79) to the 1280×720 waypoint registry and an isolated `--town-test waypoint:lower_kurast` acceptance path
- Add Akara city-key restock (`key`, threshold 6, target 12, 45 gold) only when the next run is Lower Kurast
- Add a Lower Kurast chest-sweep run (`lower-kurast`) to the registry without a boss, with `RecordingTerminalEndpoint` in Area 79 and Act-3 return
- Add Lower Kurast chest-sweep execution on the shared run pipeline: hut proximity filter, hover-confirmed open, skip without keys, one retry, leftover sweep, and `chest_sweep_empty` when the recorded path shows no Supertruhe
- Add Lower Kurast pickit profile `lk-superchests` (Pul through Ber, elite unique/set) with default chain `gems, lk-superchests`, German route labels, recording thumbnails, and chest/rack telemetry without fake boss kills
- Document the Lower Kurast Supertruhe run: city keys, hut chests and racks, campfire recording contract, and live `objects.txt` IDs
- Add one bounded Lower Kurast local clear when a hover probe confirms a monster blocking a hut object, then retry the same chest or rack once

### Changed
- Report Active and Base item stat lists separately on `--object-inspect` key stacks so a Base-only quantity stat is visible
- Mark Phase 23 Gates 23.0–23.9 complete after the productive Lower Kurast cycle
- Align embedded, README, handoff, and packaging metadata with version `0.22.0`

### Fixed
- Keep Lower Kurast leftover chest sweep from holding a finished route, which aborted the run with `route_threat_state_invalid` after playback reached the campfire
- Open Lower Kurast Supertruhen during route playback without requiring route-clear, and keep both west hut Supertruhen eligible (~33 tiles from the armor stand)
- Delay Lower Kurast operate-on-sight until a hut chest is within 40 tiles and give chest approaches six bounded teleports, preventing visible but distant Supertruhen from exhausting the ordinary loot retry budget
- Aim Lower Kurast Supertruhe clicks at the object body instead of the ground tile, log the last hover identity on miss, and retry hover misses once during leftover sweep
- Fight the nearest living hostile within 12 tiles when a Lower Kurast hover names a hireling or corpse, and clear that pack before retrying a blocked pickup instead of looping hover probes


## [0.21.0] - 2026-08-19

### Added
- Register Hammerdin Summoner with route-clear combat during playback using the Blessed Hammer standard-attack hold
- Register Hammerdin Cow Level with the shared Wirt/cube setup pipeline and Blessed Hammer sweep combat, without Corpse Explosion
- Expose per-character belt potion columns in Settings → Characters so operators can assign healing, mana, or rejuvenation to slots 1–4 without editing combat-profile YAML
- Register Hammerdin Countess and Nihlathak on the shared Blessed Hammer standard-attack path and skip Nihlathak post-boss cleanup

### Changed
- Replace the abstract portal glyph with a Town Portal stone-tile app icon for the Windows package, tray, notifications, and in-app brand mark
- Mark Phase 22 Gates 22.8 and the Definition of Done complete after the `v0.20.0` release
- Align embedded, README, handoff, and packaging metadata with version `0.21.0`

### Fixed
- Wait 250 ms after releasing Blessed Hammer before a mid-combat CTA weapon swap so D2R accepts `W` without pausing a Hell pack for a full second
- Clamp combat teleport aims to the same 74% playable client height used by route teleports so RMB does not open the belt panel
- Keep the mouse 48 px above the bottom client edge so non-teleport gameplay clicks stay out of the belt hover strip
- Reset observed max life and mana when Battle Orders expires, so a full life globe is not treated as missing HP
- Recast Hammerdin CTA and Holy Shield during long route playback when the 150-second anchor is due
- Keep Cow sweep on the unplayed recorded loop instead of snapping combat at the portal onto the return path
- Show a clear German queue-start error when D2R is not 1280 × 720 instead of the generic game-start failure
- Settle Cow Stony Field and Moo Moo Farm arrivals like other runs before Hammerdin field-ready, so CTA does not send an unconfirmed weapon swap during the load fade
- Reposition Hammerdin toward a nearby monster while keeping the surviving attack target pinned, fall back to a bounded route-forward teleport when none is nearby, attack from the new position before any return approach, confirm successful teleports without a fixed settle delay, overlap Concentration selection with cursor aim, and keep no-progress termination finite
- Derive Cow preflight skills, character class, corpse-explosion wrapping, and combat approach from the selected profile/run strategy instead of inheriting Necromancer behavior
- Validate route-combat openers from the selected profile/run strategy so Hammerdin Summoner no longer requires the Necromancer `amplify_damage` binding
- Restore the recording start action after a failed or emergency-cancelled route workflow for any run instead of leaving the panel stuck on the error
- Resolve farm-queue and settings run availability from the character's stored combat profile or class default instead of the classless Necromancer fallback
- Bind dashboard and settings run cards to `GET /api/v1/runs` for the selected character, keep unsupported saves out of the selection card, and disable start when a queue entry is not startable
- Initialize the dashboard character dropdown from the confirmed D2R selection
- Load the stored farm queue and run cards for the Memory-confirmed character after Apply, and keep dropdown changes from showing a different character's queue
- Bind the D2R window with a usable client area during character apply, restoring a 0×0/minimized HWND instead of waiting 45 seconds without ever capturing the character screen
- Start the farm queue from the character screen after Apply unless Memory currently shows Rogue Encampment, keep the German start failure visible, and stop treating the brief monitor handoff as missing game control
- Carry the frozen character profile through session preflight and per-run context creation so Hammerdin queues are not rejected against the classless Necromancer fallback
- Extract the NSIS payload with ZIP so Chromium, `app.asar` and Core actually land on disk; a 7-Zip store archive was aborting silently and the installed app died before any window

## [0.20.0] - 2026-08-16

### Added
- Wire Hammerdin Mephisto standard attack as confirmed LMB Blessed Hammer after a close teleport, with Concentration restored on RMB and a finite no-progress budget
- Add an isolated fail-closed Hammerdin CTA/Holy Shield prebuff with one-shot weapon swaps, confirmed RMB skills, no-CTA path, and Town acceptance commands
- Add a responsive Hammerdin binding UI with Core-owned readiness, fixed LMB/RMB roles, optional second-weapon-set CTA pair, and keyboard-accessible controls
- Add the `paladin_hammerdin` profile with CASC-backed skill slots, optional Battle Command/Battle Orders pair, required Mercenary preflight, and Mephisto-only strategy registration
- Add Hammerdin Schema-3 binding validation and Core-owned setup/API readiness projection with generated slot and optional-pair web types
- Add a slot-aware skill selector and one-lease foreground-verified modified click for safe left-mouse skills
- Add a read-only CASC-backed primary/secondary weapon-set probe and fail-closed `ActiveWeaponSet` snapshot/World evidence
- Add canonical Phase-22 pipeline golden traces and a minimized real Offline-D2R Mephisto `hard_stuck` replay fixture
- Add a headless runtime replayer with fake monotonic time, transcript-backed dependencies, intent comparison, and deterministic first-divergence reports
- Add opt-in versioned runtime failure traces with semantic World snapshots, immutable contracts, dependency results, input intents, redaction, atomic publication, and bounded retention
- Add revision-bound deletion for unpublished route drafts with state and immutable-content revalidation

### Changed
- Complete Phase 22 after Gates 22.0a–22.7, including live Hammerdin Mephisto combat on Blessed Hammer LMB hold
- Align embedded, README, handoff, packaging, and Git tag release metadata with version `0.20.0`
- Hold Hammerdin Blessed Hammer as LMB on the boss sprite from 1 tile, accepting an overlaying hover ID, until a 3-snapshot distance recheck fails or the boss dies
- Tighten Hammerdin engage and reposition distances to 1 and 3 tiles so Blessed Hammer stays glued to the boss
- Validate Hammerdin Blessed Hammer against the profile-declared LMB slot instead of requiring RMB
- Wire the Hammerdin CTA/Holy Shield sequence to recorded-route start in a combat area, because Battle Command and Battle Orders cannot be cast in town
- Show the planned Call-to-Arms operator copy and map Hammerdin fail-closed reasons to German history text
- Group standard pipeline state by core, travel, boss, loot, and return ownership and narrow each domain's dependency surface
- Split the standard run pipeline into flow, state, travel, boss, loot, and return files without changing steps, timings, reasons, or input ordering
- Redesign the Electron routes UI around “Meine Routen”, “Route aufnehmen”, and “Entwürfe” with grouped Cow routes, contextual hotkeys, responsive master-detail recording, and user-facing German status labels
- Remove system Egress, raw identifiers, hashes, workflow generations, and backend status codes from the routes product surface
- Allow failed route drafts to be tested again from the routes UI
- Store immutable run context once in Schema-4 JSONL telemetry and show raw history as shared context plus filterable compact events

### Fixed
- Record the approved `wait_entry_area` settle divergence on the Phase-22 live hard-stuck fixture and extend the waypoint-settle replay capture to the 3-second arrival
- Treat area 0 and a zero map seed during the Act-1 hub waypoint fade as pending so Mephisto return does not fail as unexpected_area
- Delay Hammerdin teleport until the snapshot after LMB release so a dying Mephisto does not trigger a walk away from the corpse
- Ignore sticky waypoint-open while settling the run entry area so field-ready can start after a real Durance arrival
- Wait for a settled InGame arrival after the run waypoint so Hammerdin field-ready does not send weapon-swap during the load fade
- Fix publishing a tested route draft after confirming a character, which previously treated the catalog revision bump as a stale draft
- Fix character confirmation after an offline difficulty click so the idle desktop poll does not require a Teleport loadout
- Fix route draft testing and publication to use the draft's character and difficulty when no lifecycle confirmation exists yet
- Fix desktop Core startup when the last character has no Countess pickit or strategy for the idle dummy carrier
- Fix route recording prerequisites and start to use the selected character's Schema-3 bindings, pickit, and last difficulty when no lifecycle confirmation exists yet
- Wait 1000 ms after Holy Shield before restoring the Hammerdin primary weapon set, so the one-shot `W` is not ignored
- Fix runtime trace publication rejecting compressible full-World histories by separating compressed and bounded expansion limits
- Fix Nihlathak engaging a randomly hovered monster before first aiming at the pinned boss while preserving an occluding sprite as a Bone Spear attack surface after fresh boss-directed aim
- Fix history deletion remaining blocked after a terminal route workflow and keep repeated zero-file deletion previews available
- Fix desktop route recording and candidate testing to use the selected character's frozen Schema-3 loadout and surface actionable loadout errors
- Skip one nearby non-progressing generic route point after two settled movement attempts while preserving the terminal endpoint and existing drift corridor
- Fix Nihlathak post-boss `clear_nearby_hostiles` failing immediately with `combat_action_failed` by wiring Amplify Damage / Bone Spear RouteClear on the Nihlathak strategy without enabling travel `route_clear`
- Fix Act-1 town preparation (including Cow readiness with or without potion demand) to plan from a Memory-confirmed Waypoint, Stash, or portal start instead of forcing the Stash graph edge
- Fix post-kill / boss-loot `too_far` to retry once via the existing item teleport recovery instead of permanently soft-skipping keep candidates after a single miss
- Fix Cow combat stalls that only spam ineffective casts by staging retarget → approach before the soft `cow_combat_no_progress` exit that consumes the session retry budget
- Fix shared RightSkillSelector preempting an in-flight Amplify Damage selection with Teleport, which left the character idle while the mercenary burned healing potions

## [0.19.0] - 2026-08-10

### Added
- Add CASC-generated skill catalog from local `skills.txt` with canonical keys and product aliases
- Add profile `combat` metadata and ordered `required_skills` with catalog-backed validation for Teleport, Town Portal, and dependency skills
- Add `docs/features/character-loadouts.md` and `docs/features/phase-21-core-contract.md` for Gate 21.0
- Add Bone-Spear Strategy Registry covering Countess, Mephisto, Summoner, Nihlathak, and Cows
- Add `profile_run_strategy_unavailable` for missing `(profile, run)` strategies in availability and desktop setup
- Add complete PlayerSkills linked-list evidence with World clone projection
- Add once-per-queue-session SkillsKnown gate with Save & Exit on missing skills
- Add shared RightSkillSelector for confirmed RMB casts across combat, profile, teleport, and town portal
- Add read-only Setup/API projection of profile `standard_attack`, ordered `required_skills`, and registry `supported_runs`
- Add OperatorSettings Schema 3 with per-character `profile_bindings` and presence-sensitive `inventory_lock`
- Add `CharacterLoadoutResolver` queue freeze and static `profile_bindings_incomplete` gate
- Add Settings Charaktere tab with shared BindingEditor, catalog `farm_ready`, and Onboarding “Später” for deferred bindings
- Add per-character inventory lock gate, InventoryLockEditor, and static cow-layout warning without blocking Countess
- Add reusable CharacterSetupWizard for Onboarding, Dashboard, and Charaktere profile setup/switch
- Add Future backlog entries for multi-profile growth, binding copy, and live key verification

### Changed
- Complete Phase 21 after Gates 21.0–21.6, including manual Responsive Visual acceptance and an installed Countess success cycle with MrBones
- Resolve Bone-Spear skill IDs exclusively through the generated catalog adapter instead of a hand-maintained switch list
- Resolve combat profile and standard attack from the character combat profile instead of per-run YAML combat keys
- Ignore legacy route `profile_id` for compatibility and omit it from new recordings
- Use a snapshot-only queue poller for game verification and skill gating so bindings, readiness, and tasks cannot run first
- Confirm Teleport and combat skill switches with F-key then fresh RightSkillID before RMB; skip redundant F-keys when already selected
- Require a RightSkillClicker for pathing Teleports; reject unconfirmed `CastSkillAt` as a productive fallback
- Surface missing required skills with a German operator Detail on the terminal queue result
- Build Runtime BindingSource and inventory lock from frozen character loadouts instead of global config fields
- Project recording Teleport/Town Portal readiness from OperatorSettings Schema 3 profile bindings
- Align embedded, README, handoff, packaging, and Git tag release metadata with version `0.19.0`

### Fixed
- Fix the SkillsKnown gate and RightSkillSelector treating tome- or Sling-granted Town Portal evidence (skills 220 and 411) as missing or unconfirmed for the configured Town Portal action (skill 359)
- Fix productive Runtime strategy, resource policy, availability, and SkillsKnown gates to use the frozen loadout profile instead of the config default
- Reject productive queue start when its character loadout resolver is unavailable
- Fix queue StartQueue freeze failures being misreported as `profile_bindings_incomplete`
- Fix Settings restart banner being cleared when a late initial settings load finishes after save
- Fix web Vitest races with explicit readiness awaits while retaining four parallel isolated workers

### Removed
- Remove productive run-definition combat profile and attack-skill authority from `runs.definitions.*.combat`
- Remove global `loot.inventory_lock` from the config schema and example/default bundles
- Remove global `input.bindings` from the config schema and example; recording prerequisites use Schema 3 loadouts

## [0.18.0] - 2026-08-09

### Added
- Add Phase 20.0 CASC-backed Cow, portal, Wirt, area, skill, and recipe-item identity contracts
- Add a strictly read-only `--cow-probe` artifact for portal transitions, Cow life/corpse evidence, Cube UI research, and item-location confirmation
- Add `docs/features/cow-level-run.md` with the open Gate-20.0 live evidence matrix
- Add Phase 20.1 direct Cow-corpse snapshots, fail-closed `CubeOpen`, and task-authorized position-bound Corpse Explosion with live-validated settle/freshness gates
- Add Phase 20.2 fixed `leg_acquisition` and `cow_sweep` route roles, object-portal playback, role-bound recording/testing, and schema-v2 route-set assignments
- Add separate Cow route workflows and operator guidance to the local API and dashboard
- Add Phase 20.3 strict Cow preflight, combat-free Act-1 setup playback, UnitID-bound Wirt/Leg pickup, safe return, and exactly-one-tome purchase
- Add Phase 20.4 one-shot Cow portal recipe with bound-item, exact-content, ingredient-consumption, stable-portal, hover-entry, and Area-39 gates
- Add Phase 20.5 Cow sweep playback with one AD opener, direct-corpse CE chains, Cow King priority, objective-progress watchdog, and three-snapshot terminal safety
- Add Phase 20.6 Cow return, personal stash, and central Town handoff to the same queue, budget, and history lifecycle
- Add Phase 20.7 Bone Armor route maintenance, Cow full-belt readiness, and controlled Merc/resource exhaustion recovery
- Add Cow group-anchor, local density, corpse distance, and corpse coverage context to existing route-clear action telemetry
- Add opportunistic combat-route belt refill for exact Super Healing, Super Mana, and Full Rejuvenation Potion drops after normal route Pickit

### Changed
- Complete Phase 20 after the live stability matrix and one full productive Cow run through terminal safety, stash, Town handoff, and `run_completed`
- Expand Cow active-group membership, corpse eligibility, and Corpse Explosion coverage from 10 to 12 tiles
- Separate offensive monster hover confirmation from playable world projection and reserve run termination for the shared no-progress watchdog
- Replace d2go provenance for Phase-20 skill and area identities with local D2R `3.2.92777` TXT evidence
- Require foreground confirmation and playable client projection for profile world-target casts
- Require both compatible lifecycle-valid Cow route roles before Cow availability can proceed
- Default the Necromancer Corpse Explosion binding to F2 and reserve setup inventory capacity by suppressing incidental route loot
- Disable route combat during Cow leg acquisition because the setup route has no authoritative line-of-sight model
- Continue Cow sweep route playback when route Pickit reports full inventory, and make `cow_combat_no_progress` retryable for exact prior default retry lists
- Use the standard Amplify Damage and Bone Spear clear below five nearby Cows, and reserve Corpse Explosion for denser groups
- Reduce the live-backed Corpse Explosion settle to 900 ms, continue the chain in the confirming tick, and skip redundant right-skill selection
- Use explicit density, Corpse Explosion, and cleanup phases so the first worthwhile CE cannot be displaced while one to four scattered survivors return to Bone Spear
- Anchor Cow density and Corpse Explosion targets to the nearest ten-tile living group and prefer the corpse covering the most group members
- Pin each Cow group to its initial ten-tile origin and keep its current anchor through ordinary movement until death, projection exclusion, or emergency preemption
- Allow an immediate Cow outside the pinned group to preempt a remote anchor with four-tile hysteresis
- Translate stable Cow setup, recipe, portal, and combat failures into concise German dashboard guidance
- Recover a dead hired mercenary through the existing Kashya Town plan before the next required run instead of stopping the queue at preflight
- Require Cow readiness to fill the configured Healing/Mana columns and prove one usable Rejuvenation Potion before leaving Town
- Default missing Necromancer Bone Armor maintenance in memory for existing installed profiles while preserving explicit disablement
- Lower the default mercenary combat heal threshold from 75% to 50%

### Fixed
- Prevent Cow combat recovery from chasing a remote pinned group member past an immediate threat or teleporting to a projected landing point without complete ten-tile clearance from every living Cow
- Clear stale combat skill confirmation after an authorized profile cast so post-Corpse-Explosion Bone Spear cleanup does not abort as `route_threat_state_invalid`
- Reconcile authorized combat and loot movement with the first matching forward route edge instead of returning to stale checkpoints and aborting on self-induced drift
- Retry a threat-free combat-route `too_far` pickup once within the existing 30-tile route scan instead of permanently skipping the selected drop
- Prevent a single transient route-progress projection loss from immediately aborting combat routes with `route_threat_state_invalid`
- Accept any measurable forward route-approach movement despite integer-grid rounding while retaining bounded retries for lateral or backward movement
- Refresh the route-segment timeout after every Memory-confirmed route point so long healthy Cow sweeps do not exhaust one cumulative 30-second movement budget
- Rearm Merc and Cow run readiness after every verified new game while leaving same-game handoffs unchanged
- Cap living-monster Combat hover searches at five fresh probes while preserving the configured static entity-click budget
- Allow Cow projection recovery to teleport toward its concrete blocker even while route playback reports a recovery target
- Retry ambiguous post-exit character-screen render frames within the existing selector timeout instead of failing the next queue game immediately
- Bound living-monster hover search to the configured attempt budget instead of repeating its probe pattern indefinitely
- Stop active route combat and use controlled restock retry when a required mercenary heal has no permitted potion
- Preserve a successful Cow projection-approach proof until its fresh settled movement snapshot restores the local target set
- Wait for the character screen to render before the productive queue selector captures it after Save & Exit
- Teleport toward the executor-selected Cow when projection recovery is required instead of force-moving past the blocked pack along later route points
- Reject latched Corpse Explosion candidates covering fewer than four living group members and return shrunken packs to Bone Spear cleanup
- Resolve Cow retry-return areas from the primary `cow_sweep` recording contract instead of the intentionally empty single-route contract
- Reacquire a moving Town NPC once when a hover-confirmed click does not open its dialog
- Route Cow controlled retries through the shared portal-to-Town pipeline and terminalize invalid runner initialization instead of waiting indefinitely
- Complete the Cow leg step on the verified pickup executor's terminal `picked_up` result so neither an active nor an already-cleared executor can fail later setup
- Decode D2R's flattened belt positions for Cow start reserve so full belts do not trigger vendor input and partial belts retain normal verification
- Map the Cow portal-recipe and recipe-gate steps to the travel history stage so fail-closed telemetry can start the recipe before any Cube input
- Allow only the UnitID-bound Wirt's Leg pickup to retain hover-confirmed input when nearby monsters would abort ordinary farming loot
- Approach the dynamic Cow portal through the existing layout-bound Town graph before strict UnitID- and hover-confirmed isolated candidate entry
- Preserve the hover-confirmed waypoint-open evidence across Cow target selection so the existing menu confirmation can reach the Stony Field input
- Keep `cow_sweep` as the immutable history route while emitting `leg_acquisition` playback through additive setup-route and route-role telemetry
- Keep role-bound route Hold/Clear telemetry on the immutable primary route while identifying the active member by route role
- Prevent a new Cow pack from consuming corpses left behind by the previous route hold by latching a per-hold fresh-corpse boundary
- Try alternate Cow targets after projection loss and reuse bounded route approach when every local density target is unprojectable
- Confirm route approach along the commanded movement vector so overshooting a short point near moving Cow targets does not falsely exhaust recovery
- Reuse the bounded catalog-backed Home/Down character selector for productive queue starts instead of requiring the configured character to be preselected in D2R
- Capture the Cow pack-corpse boundary at the AD opener so early Bone Spear kills cannot be misclassified as stale corpses
- Approach the pinned Wirt's Body within eight tiles before hover-clicking so a visible body beyond reliable interaction range cannot consume both spawn attempts
- Stop offensive input immediately on a living-to-dead mercenary transition and route the failed attempt through controlled Town return
- Stop route combat when an already-needed player potion is exhausted instead of continuing without the required resource

## [0.17.0] - 2026-07-31

### Added
- Add fail-closed socket Pickit (`[sockets]`, `[flag] socketed`) with memory/world decode from Stat 194 and flag `0x800`
- Add Phase 19 guided Pickit editor for searchable equipment-type groups, optional tiers, socket comparisons, and ethereal flags
- Add controlled Pickit preview fixtures for `base_tier` and socket availability
- Add `docs/features/socket-pickit.md` and the Phase 19 implementation plan with live gate evidence through 19.5
- Finalize Phase 19.4 cross-feature documentation for engine, editor, API, and item enumeration
- Add `docs/reviews/` with the 2026-07-31 repo effort evaluation and archived Cursor canvas snapshot

### Fixed
- Fix Phase 19.3 type label for catalog `grim` to Hexenmeister Grimoires (not Necromancer); Warlock has no separate weapon type in the base catalog
- Fix shadowed `err` in mercenary telemetry unit test so `golangci-lint` passes
- Align embedded, README, handoff, packaging, and Git tag release metadata with version `0.17.0`

## [0.16.0] - 2026-07-31

### Added
- Add `mercenary_died` run telemetry on Alive→Dead hireling edges with last known HP percent
- Add the Phase 18 implementation plan for fail-closed mercenary vitals, combat healing, Akara recovery, and Kashya revival
- Add Phase 18.0 read-only hireling evidence probe with local `hireling.txt` class IDs and Gate-18.0 capture labels
- Add Phase 18.1 fail-closed mercenary state to memory snapshots, world mapping, transition logs, and diagnostic artifacts
- Add Phase 18.2 presence-default mercenary resource policy, atomic Shift+Belt input, and post-player combat healing in engage/route-clear/cleanup
- Add Phase 18.3 town mercenary heal/revive demand, Akara dialog reuse, Kashya Home/Down/Enter revive, session preflight, and non-retryable queue stops
- Add Phase 18.4 recording prep for draft `waypoint-kashya` (Kashya endpoint, fail-closed missing variants, no overwrite of layout-bound town routes)
- Add four layout-bound `waypoint-kashya` Act-1 town routes and activate their graph variants
- Add `docs/features/mercenary-support.md` for Phase 18 combat/town mercenary contracts
- Add German history mapping for `town_layout_route_missing` when Kashya/layout town routes are absent

### Changed
- Raise default mercenary combat heal threshold from 50% to 75% (`use_below_percent`)
- Cap post-kill and route loot chase teleports at 20 tiles so far drops are skipped as `too_far` instead of yanking the character before town portal
- Record Gate 18.6 product acceptance: controlled merc cases, town heal/revive/gold-stop, one full run each of Countess/Mephisto/Summoner/Nihlathak, and 10 consecutive Summoner Hell runs (`session-20260731t012648…`, 10/10 completed)
- Raise the Phase-12 town-graph baseline hash after activating the four `waypoint-kashya` variants
- Raise the App selection-error vitest timeout so the Live-Refresh assertion can finish under load
- Disable Countess post-boss `clear_nearby_hostiles`; kill confirm goes straight to loot reposition because cellar hostiles are often behind walls

### Fixed
- Fix route mana-hold (`MobilityCritical`) so it no longer blocks mercenary Shift+Belt healing
- Fix mercenary session preflight so it does not abort offline game start while character select or loading still shares the poll loop
- Fix isolated `--town-test` / merc diagnostics so they no longer require a published farming route assignment
- Fix town mercenary heal/revive so the dialog opened by our own click is not rejected as `npc_ui_preopened`
- Fix premature waypoint Act-tab clicks that trusted sticky `WaypointOpen` and shoved the character past the waypoint before the menu was really open
- Fix Settings queue reorder drag-and-drop so it uses `move` instead of the catalog `copy` drop effect
- Fix Akara potion shopping rejecting the dialog opened by our own NPC click as `npc_ui_preopened`

## [0.14.4] - 2026-07-30

### Added
- Add retryable `boss_combat_unprojectable` so Nihlathak engage projection loss after the one approach teleport triggers controlled Town Portal return, Save & Exit, and same-entry retry instead of a cold queue abort

### Changed
- Redesign the Settings page into Farming / App / Wartung scope tabs with a sticky Core save bar, German change summaries, two-pane queue editor with drag-and-drop, and desktop autostart auto-save
- Space Settings form fields so adjacent inputs no longer visually fuse, and allow dragging catalog runs into the active queue

### Fixed
- Fix Pickit Neu, Duplizieren, Löschen and unsaved-discard flows in Electron by replacing unsupported `window.prompt`/`confirm` with in-app dialogs
- Fix Dashboard queue staying stale after operator-settings save by listening for `operator_settings_changed` and refreshing status immediately
- Fix leaving Settings with an unsaved queue by guarding hash navigation and requiring Speichern or explicit discard

## [0.14.1] - 2026-07-30

### Added
- Add a bounded Nihlathak post-boss clear that opens with Amplify Damage and removes nearby living monsters with hover-confirmed Bone Spear before loot and Town Portal
- Add read-only effective route progress and deadline-safe route holds without advancing navigation or transitions
- Add Summoner-only route-clear configuration, a 512-monster coverage reservoir, and allocation-free Immediate/Landing/Corridor threat assessment
- Add stationary profile-driven Summoner route clear with stable-clear, density-relief, out-of-range, and objective no-progress gates
- Add Summoner route mana hysteresis, threat-aware emergency potions, non-blocking passive verification, and finite mana recovery
- Add threat-guarded route recovery with confirmed movement-input projection and prevention of repeated ineffective teleports
- Add transition-bounded route-threat telemetry, German failure messages, and a read-only projection of effective route-combat settings
- Add threat-prioritized route Pickit that uses the player's active policy to collect every nearby `keep` match with bounded teleport-to-loot reuse before route movement
- Add one hover-confirmed Amplify Damage opener on the first route blocker before the Bone Spear clear sequence

### Changed
- Replace the generic runtime-route validation message with a recording tip that asks ranged characters to finish at a suitable distance from the boss

### Fixed
- Prevent Nihlathak post-boss cleanup from parking indefinitely on an unprojectable hostile by skipping that UnitID and completing after three seconds without a combat input
- Preserve Nihlathak's recorded route endpoint as the preferred combat anchor and allow only one projection-driven approach teleport followed by a fresh 700 ms settle
- Enumerate the complete Halls of Vaught hostile roster for Nihlathak post-boss cleanup instead of falsely declaring the area clear before loot and Town Portal
- Fire Nihlathak Bone Spear immediately through any Memory-confirmed living monster under the cursor while retaining boss-kill confirmation on Nihlathak's pinned UnitID
- Prefer refillable mana potions over Rejuvenation potions during route-only mana emergencies while preserving Rejuvenation as the fallback and for critical HP
- Attack any Memory-confirmed living monster already under the cursor during an active Summoner route clear instead of restarting an endless aim loop for the originally selected blocker
- Treat an absent Summoner immediately after completed route playback as already killed, allowing cleanup and loot when the mercenary or a piercing route-clear attack killed the boss
- Aim route-clear attacks at a visible-body anchor and probe deterministic nearby hover points instead of repeatedly targeting a monster's ground tile
- Approach a repeatedly unprojectable route blocker with up to three measured Force-Move steps toward the validated next route point before reporting `route_threat_out_of_range`
- Return through a town portal, normalize to Act 1, and verify the handoff before Save & Exit retries a recoverable route failure instead of stopping the farming queue
- Retry an ignored quit-menu Escape once after Memory still confirms the menu closed, allowing the existing Save & Exit lifecycle to finish after controlled Act-1 return
- Start one non-resetting three-second Save & Exit settle window after the first confirmed Rogue Encampment snapshot instead of waiting indefinitely for a stationary player and closed town UI
- Commit Memory-confirmed route points during combat holds so post-clear playback cannot recover backward to a stale point
- Persist installed-Core runtime logs under the product data root and report the complete offline-exit state once per second
- Accept an overlapping hovered monster immediately when the fresh threat assessment proves it is living, allowlisted, in attack range, and blocking the active route geometry
- Wait for the navigator's teleport-settle deadline before classifying post-loot route recovery as ineffective

## [0.13.0] - 2026-07-28

### Added
- Add Summoner and Nihlathak key runs to the shared pipeline (Arcane Sanctuary / Halls of Pain→Vaught, empty boss engage, Act-2/Act-5 egress, pickit defaults `[gems, keys]`)
- Extend the shared `keys` pickit profile to keep Key of Hate (`pk2`) and Key of Destruction (`pk3`) alongside Key of Terror
- Register Act-2/Act-5 waypoint tab geometry and Arcane Sanctuary / Halls of Pain targets; classify Act-5 halls warps `76`/`77`/`78` from `levels.txt`
- Generalize the monstats boss catalog generator for Mephisto, Summoner (`250`), and Nihlathak (`526`)
- Add bounded post-boss hostile cleanup for Countess and Summoner using each run's standard combat attack before loot repositioning
- Add the Phase 17 implementation plan for Arcane Sanctuary route-threat combat and mana-burn recovery

### Changed
- Allow an empty `BossEngageSequence` so key bosses can skip Bone Prison and open with Bone Spear
- Drive onboarding first-route choices from the Core recording/catalog options instead of hard-coded Countess/Mephisto radios
- Resolve Act-5 Halls recording transitions from the confirmed area pair and fail closed instead of selecting a nearer opposite-direction entrance
- Confirm Act-1 town-graph starts at stash/portal/waypoint via Memory object proximity instead of the first recorded walk sample
- Confirm system-egress playback start by Memory-visible Town Portal proximity instead of distance to the first walk sample
- Match system-egress layouts by persisted anchors with a 4-tile coordinate tolerance so Personal Stash Memory jitter cannot block Act-2 playback
- Log canonical layout anchor lines from `--pathing-test inspect:layout` for mismatch diagnosis

### Fixed
- Prevent crowded cleanup-monster snapshots from exhausting the entity cap before Summoner or another priority boss is enumerated
- Retarget post-boss cleanup from each current living snapshot and require exact monster hover confirmation before firing Bone Spear
- Run post-boss hostile cleanup before teleporting to the retained boss position for loot
- Prevent `session.enabled` from swallowing `--pathing-test` and other specialized CLI modes before they run
- Recover town-portal entry once via TeleportToward after `too_far` or `hover_not_found` so Bone-Prison blockers cannot abort the return
- Close an open telemetry step on emergency cancel, map `emergency_stop_requested` to `run_aborted`, and isolate corrupt history runs in AnalyzeHistory so one bad file cannot blank the whole Historie
- Serialize cleared queue `entries` as an empty JSON array and null-guard the Dashboard Core-Queue render so F11 no longer crashes the UI

## [0.12.0] - 2026-07-28

### Added
- Add the Phase 16 core contract with a locally characterized bounded D2R v105 save prefix, canonical Warlock class, character-setup ownership, stable reason codes, Pickit defaults, and explicit non-goals
- Add a reparse-safe read-only D2R v105 character-save prefix reader and revisioned catalog with isolated failures, canonical class projection, and no run-profile fallback
- Add developer-approved combat-profile setup metadata, exact validated Pickit defaults, OperatorSettings schema 2 with protected character profile pairs, and idempotent missing-assignment creation
- Add the Core-owned character-setup preview/confirm/capture API, atomic selection-image capture, generated React contracts, inline onboarding flow, and exact catalog invalidation

### Changed
- Require freshly matched save class, persisted compatible combat profile, requested-run profile, and run-scoped Pickit assignment before desktop selection, queue start, or run input
- Raise the default run `step_timeout_ms` from 30s to 45s so longer Hell boss engages like Mephisto are less likely to abort at kill confirmation

### Fixed
- Refresh the Dashboard immediately after saved operator settings, project the new idle queue and budgets consistently, and replace raw run-availability codes with clear German guidance.
- Resolve Act 1 to Rogue Encampment when preparing isolated Countess candidate playback instead of passing it through the foreign-act-only egress registry.
- Capture the visibly selected D2R roster row instead of always storing the first row as character-specific selection evidence.
- Exclude character-specific selection evidence from fresh installed defaults so first-run setup always requires the explicit user-confirmed capture.
- Follow the currently navigated D2R roster row and require both its stable character name and selected gold border so level changes cannot stale the evidence and another character cannot be started.
- Keep an unchanged ready character catalog revision-stable so Core selection preview can proceed, and explain the next confirmation action inline
- Keep operator-settings fields disabled together with a clear lock notice whenever the Core is not fully inactive
- Retry one distance-ignoring item teleport after `hover_not_found` or `pickup_failed` so Bone-Prison and similar blockers cannot skip reachable loot
- Keep Act-1 town waypoint handoff reuse as a cold-start skip only, so mid-walk Force Move cannot open or select the waypoint while still sliding past it

## [0.11.0] - 2026-07-27

### Added
- Add the Phase 15 core contract with compile-tested desktop ownership, data-root boundaries, lifecycle states, version and settings gates, retention defaults, stable reason codes, pinned desktop dependencies, and a reproducible 10,000-run history performance baseline
- Add an explicit installed Core data root with hash-bound defaults, reparse-safe staging import, productive-loader validation, atomic publication, and a separate strict Electron desktop-settings store
- Add revisioned Core-owned operator settings with per-character queues and difficulty, finite budgets, input and hotkeys, retention defaults, atomic re-read, ten backups, restart projection, and guarded generated API clients
- Add a hardened single-instance Electron shell with a private PID-bound Core handshake, per-data-root ownership lock, minimal sender-validated IPC bridge, and bounded inactive crash recovery
- Add a PID- and image-bound Windows D2R version gate with exact build/expected/offset/actual compatibility, path-free API and SSE projection, and pre-hotkey input/workflow blocking
- Add a responsive single React app shell with five stable hash targets, an original portal mark, Ember/Gold/Crimson design tokens, accessible shared controls, and unchanged Core-driven route, Pickit, history, and session flows
- Add Core-revisioned settings UI and an eight-state native desktop lifecycle with persisted visible window bounds, opt-in autostart, guarded tray controls, unfocused notifications, and generation-bound quit and command safety
- Add a pre-Core provisioning mode in the same React app, one-shot Go-owned data import, a nine-step Core-driven first-run assistant, route prerequisite projection, safe skip semantics, and handoff to the existing recording workflow
- Add IANA-local Core day buckets with embedded timezone data, DST-safe boundaries, parity-preserving API/JSON transport, and four table-backed non-animated history charts
- Add daily idle-only retention for complete terminal session bundles and a token-, generation-, metadata-, and active-set-bound delete-all workflow for direct history JSONL
- Add a Core-owned local diagnostic ZIP with fixed allowlists, token and user-path redaction, explicit telemetry and route opt-ins, and a path-free reveal contract
- Add one packaged-start GitHub latest-release check with stable SemVer comparison, neutral network failures, manual retry, and one compiled release-page link without download or installation
- Add a per-user Windows x64 NSIS package with one release-version parameter, fixed App ID and icon, minimal Core/default resources, preserved uninstall data by default, and SHA-256 output
- Add a frozen local release pipeline with ASAR/content audits and temporary install, packaged App/Core/sidebar version, upgrade, and default-uninstall data-preservation smoke tests

### Changed
- Reduce the confirmed-boss-to-Bone-Prison lead-in from 750 ms to 250 ms and its post-cast settle from 1.5 seconds to 1 second while retaining target pinning
- Make the Dashboard project and start the persistent per-character queue while keeping all queue mutations in the revisioned Core settings editor

### Fixed
- Preserve a valid completed onboarding state across data-root import before starting the productive renderer without importing autostart or window bounds
- Recover post-kill loot positioning with actual-input-aware bounded retries and candidate-specific teleports before hover-confirmed pickup
- Use the standard D2R belt hotkeys `1` through `4` in fresh installed data roots instead of stale developer-specific punctuation bindings
- Persist the last Core-confirmed character together with its difficulty, and migrate one unambiguous lifecycle-confirmed context so an installed restart does not lock route recording and candidate testing
- Keep isolated route-candidate travel in the run's origin act and select its registered start waypoint directly instead of detouring Mephisto through Rogue Encampment
- Recompute and live-refresh run availability after route publication, and finish first-route onboarding once any run has a published runtime-validatable route instead of requiring every optional run
- Place unfinished first-route setup first on the Dashboard and preserve an explicit return from the routed recording, test, and publish workflow to the matching onboarding step
- Refresh route-recording prerequisites immediately after confirmed character selection, translate missing Pickit readiness for users, and explain that the recording button starts while F9 only finishes an active recording
- Preserve the current onboarding step across an input-triggered controlled Core restart, and resolve every installed character-selection anchor from the absolute loaded Core configuration directory
- Explain unsupported or unprepared local characters with user-facing class and setup reasons, avoid assigning an unconfigured save the current run class, require effective runtime input before character selection, and exclude stale renderer bundles from rebuilt installers
- Allow an anchored local character to be selected from a fresh empty-session onboarding context, order Safety and Input opt-in before controlled D2R selection, and isolate onboarding steppers and prose lists from the global three-column list layout
- Keep Electron's disposable Chromium runtime profile and pre-Core window state outside an unpublished data root so first-run provisioning can atomically publish a truly fresh target
- Allow the passive installed desktop UI to start against a freshly provisioned root before the first Farming route assignment exists, while concrete run and session paths remain fail-closed

### Removed
- Remove the public `--ui` browser product mode, OS browser launchers, browser fallback text, and the Dashboard-only runtime queue draft after Electron parity

## [0.10.0] - 2026-07-22

### Added
- Add the Phase 14 baseline and core contract with schema-3 fixture characterization, farming metrics, denominators, funnel, stages, filters, pagination, exports, and stable history reason codes
- Add globally unique run IDs and schema-3 session/run streams with immutable productive context, explicit diagnostic mode, exact cross-stream correlation, and duplicate-terminal/context-drift rejection
- Add memory-confirmed boss-kill and vendor-sale milestones, complete run-stage classification, and stable item/Pickit correlation across the loot funnel
- Add a bounded schema-3 history reader and race-safe rebuildable in-memory index with strict cross-stream correlation, content fingerprints, incomplete/active projection, and isolated file diagnostics
- Add the canonical history analyzer with UTC filters, terminal duration statistics, stage time, item funnels, failure loss, and boss/route yields per run, kill, and active hour
- Add the read-only history API with canonical filters, generation-bound pagination, German reason projections, parity-preserving JSON/CSV exports, generated TypeScript contracts, and bounded SSE invalidation
- Add the accessible responsive React run-history feature with visible filters, Core-sorted route comparisons, item and run pagination, semantic drill-downs, diagnostics, and filtered downloads
- Complete the Phase 14 live provenance and deterministic Countess/Mephisto product-parity gates across history, API, JSON, CSV, and React

### Fixed
- Remove deleted Phase 13 acceptance profiles from the example assignment and stale profile characterization so the repository baseline is reproducible
- Write the correlated terminal event to productive run telemetry before closing it so completed queue runs appear in strict history views
- Prevent stale post-kill Memory snapshots from triggering a second teleport away from the boss-drop position
- Isolate route-assignment test fixtures from the real ignored operator manifest so the test suite cannot restore an archived farming route
- Keep run IDs off session-level game boundary events so productive session files satisfy the strict history-reader contract
- Separate supervisor run definitions from globally unique execution IDs and remove derived aggregate arithmetic from the history UI
- Show the immutable Pickit profile, rule, action, revisions, failure reason code, and last step in the history run drill-down
- Publish `history_changed` only when the correlated terminal history population changes, not for each flushed in-progress event
- Reuse fully validated history projections when their SHA-256 content fingerprint is unchanged instead of reparsing every file on each refresh

## [0.9.0] - 2026-07-21

### Added
- Add the Phase 13 baseline and core contract with Countess/Mephisto policy characterization, strict parser non-goals, profile and assignment schemas, actions, revisions, ownership, reason codes, and a fallback-free migration matrix
- Add a deterministic D2R `3.2.92777` Set/Unique identity catalog with 140 Set rows, 433 Unique rows, English names, collision-safe stable keys, source validation, and Tal Rasha coverage
- Add fail-closed Set/Unique identity transport and World resolution with quality/base validation and read-only Ground/Inventory diagnostics
- Add exact `[setitem]`/`[uniqueitem]` Pickit fields, canonical escaped expressions, `keep`/`sell` rule metadata, and ordered First-Match evaluation traces
- Add atomic revisioned Pickit profile and assignment stores with CRUD, duplicate/delete guards, strict references, and migrated Countess/Mephisto policies
- Add the complete Pickit Core API, generated TypeScript client, serialized revision-safe mutations, queue preflight, and immutable per-run policy snapshots
- Add the accessible React Pickit profile library and guided catalog editor with set expansion, ethereal base rules, advanced import, conflict handling, and assignments
- Add Core-backed Pickit decision previews and enforce effective keep/sell actions with fail-closed identity rechecks and revision-correlated logs and JSONL telemetry
- Add an unassigned low-risk arrow-quiver acceptance profile for the isolated Phase 13 GUI-to-loot gate
- Complete the Phase 13 GUI-to-loot acceptance with revision-correlated match, hover-confirmed pickup, portal return, stash transfer, and successful JSONL completion

### Fixed
- Allow only the isolated `loot-and-return` phase to start when an unrelated Farming-route lifecycle entry is unavailable, while leaving every other run mode and all loot/input gates unchanged
- Store stable Excel codes rather than English display names when guided base-item rules are created

### Removed
- Remove run-level `pickup_file`/`sell_file` configuration and the three legacy NIP policy authorities after equivalent profile migration
- Remove the unused separately compiled Pickit sell subset and its dead Stash/Town wiring after all consumers switched to the single First-Match action policy
- Remove the temporary synthetic decision-preview controls and their UI-only state from the Pickit editor after the Phase 13 live acceptance

## [0.8.0] - 2026-07-18

### Added
- Add the Phase 12 baseline and core contract with typed recording metadata, assignment and candidate schemas, global system-egress boundaries, workflow transitions, lock ownership, recovery checkpoints, DTO shapes, and productive-route characterization
- Add an atomic revisioned route-assignment authority per character and run with idempotent legacy migration and lifecycle management metadata
- Add global walk-only system Egress contracts, setup commands, validation, and playback for Acts 2–5
- Add an exclusive guided recording coordinator with immutable hash-checked candidate storage, F9 finish semantics, terminal boss validation, and safe TP return states
- Add the global F9 recording-finish hotkey and separate it from F10 stop-after-run and F11 emergency stop
- Add isolated candidate-only playback and revision-bound publish, replace, archive, restore, and delete management with startup recovery
- Add a path-free versioned route API and React route library with character/archive views, guided recording, candidate review, system-Egress setup, accessible confirmations, and Core-backed hotkey help

### Changed
- Migrate the productive Act-3 Egress points to the global `portal-waypoint.yaml` format without character, difficulty, or map-seed bindings
- Reuse the existing Runtime recorder and navigation components for dashboard recording, API finish, candidate playback, and system-Egress setup instead of introducing a parallel input architecture
- Bind guided recording to the confirmed character and class, enforce finite recording timeouts, and project Core workflow area, segment, progress, and state through SSE
- Enforce the exact Phase-12 route API paths, workflow-wide selection/queue/session/mutation exclusion, and live character/difficulty revalidation before candidate test or publish
- Require portal proximity at system-Egress recording start and waypoint proximity at finish, and atomically replace malformed drafts without overwriting a valid ready route
- Guide farming recording, candidate playback, and route management with state-specific German instructions, workflow-wide action locks, and explicit predecessor and delete confirmations
- Complete the Phase 12 live route-management acceptance with global Act 2–5 Egress assets and an atomic Countess candidate replacement that preserves the previous route as an archive

### Fixed
- Fix system-Egress recording preflight to use the configured Memory-confirmed portal and waypoint interaction distances and keep the affected Act's waiting, recording, and failure state visible in the dashboard
- Fix explicit route CLI commands being preempted by the configured automatic farming session
- Fix guided farming recording starting from anywhere in the waypoint area by requiring configured Memory-confirmed proximity to the start waypoint
- Fix guided recording remaining in preflight because D2R retains the waypoint UI flag after a completed waypoint transfer
- Fix guided-recording safety return failing when living monsters occlude the cast Town Portal by widening only its bounded, Memory-confirmed hover search
- Keep same-character and same-difficulty lifecycle confirmation revision-idempotent so frozen route candidates survive a Core restart
- Fix the dashboard candidate review staying empty when the confirmed character arrives after the route feature's initial mount
- Mark candidates with failed post-freeze safety returns as non-testable while retaining their immutable diagnostic route
- Reject candidate playback outside a Memory-confirmed Town portal-arrival handoff without invalidating the retryable candidate
- Fix candidate playback rejecting a valid portal arrival when its variable landing position is outside the Town graph's narrower first-point tolerance, and log the exact playback failure
- Characterize the newly assigned Countess route alongside its unchanged archived predecessor and the existing Mephisto route

## [0.7.0] - 2026-07-18

### Added
- Add a configurable global F10 stop-after-run hotkey that preserves D2R focus and completes the active run before the supervisor-owned exit
- Correlate queue session, game, and run boundaries in status, SSE, and synchronously flushed session JSONL telemetry
- Add the Phase 11 core contract with immutable supervisor states, command transitions, queue semantics, stable reason codes, characterization coverage, and a one-shot runtime migration matrix
- Add a thread-safe long-lived session supervisor with immutable snapshots, monotonic generations, idempotent commands, between-run intents, panic containment, and immediate cancellation
- Add a versioned loopback-only Core API, fail-closed host/origin/token envelope, OpenAPI-generated TypeScript client, pinned React/Vite build, and embedded dashboard assets
- Add a read-only live dashboard with Core, D2R, input and World projections, bounded monotonic SSE events, replay, reconnect, deduplication, and slow-client isolation
- Add a filename-only offline character catalog and bounded screenshot-gated Home/Down selector with Play, difficulty-dialog, class, name, and in-game verification
- Add a recursive Farming RouteCatalog with an atomically persisted lifecycle manifest, bootstrap protection, precise difficulty/layout invalidation, and file-fingerprint correlation
- Add revision-bound selection previews, explicit route-impact confirmation, and post-Memory lifecycle commits for safe difficulty changes
- Add a cyclic runtime FarmQueue scheduler with full-queue preflight, unique per-game run entries, retry-same-index, between-run revalidation, and YAML-authoritative safety budgets
- Add an accessible runtime Queue Builder with unique-entry/reorder/remove/reset operations and Core-backed start, pause-after-run, resume, stop-after-run, and confirmed emergency-stop controls

### Changed
- Complete the Phase 11 live queue acceptance for same-game pause/resume, natural wrap, global stop-after-run, and one supervisor-owned exit
- Reposition every registered boss run at the last Memory-confirmed boss position before scanning and picking loot
- Run unique queued farms sequentially within one verified offline game and move Save & Exit to the supervisor-owned wrap, stop, budget, or recovery boundary
- Keep pause-after-run in the open game, revalidate the same game on resume, and reject duplicate queue runs before attach or input
- Route CLI autonomous queues through the same `RuntimeQueueRunner`, supervisor, game lifecycle, run executor, recovery budgets, and Countess/Mephisto plan validation as the dashboard
- Make `--ui` an explicit passive mode that never starts YAML session or run defaults and prints only the token-free loopback URL
- Replace the single `routes.directory` authority with `routes.farming_root`, `routes.lifecycle_file`, and context-derived resolver/recorder paths
- Show confirmed and draft selection contexts separately and require an accessible modal before a difficulty change can invalidate Farming routes
- Project queue index, cycle, retry counters and hard budgets through the versioned Core API
- Execute each dashboard queue entry with fresh run-specific state while retaining one verified game context until wrap, stop, budget, or safe recovery

### Fixed
- Remove the data race in the app probe mock used by world-delta observation tests
- Respect the validated `session.retry_classes` allowlist before restarting a failed queue entry
- Refresh run-scoped Bone Armor on every same-game queue entry without repeating the new-game five-second settle delay
- Reuse the confirmed Waypoint handoff when a fresh same-game queue run starts instead of incorrectly replaying the Stash-to-Waypoint edge
- Focus and verify the bound D2R window through the shared guarded input controller before dashboard queue start or resume continues
- Reuse a passively Memory-confirmed Rogue Encampment game when starting a dashboard queue after a Core restart instead of incorrectly waiting for the offline character screen
- Reposition at the last Memory-confirmed Countess position after kill confirmation before scanning and picking loot
- Route the dashboard queue Pause hotkey to pause-after-run without suspending active route input or requiring browser focus
- Retry visually unstable post-exit character and difficulty screens within a bounded settle window before starting the next queued game
- Classify the character screen by a decisive Play-versus-dialog anchor margin instead of misusing the tolerant positive-match threshold as an absence check
- Retry D2R foreground activation through bounded Windows GUI input-queue attachment when the dashboard owns the foreground lock
- Refresh the dashboard status projection after every serialized live delta so D2R attach, window binding, resolution and World changes no longer remain hidden behind the initial snapshot
- Restore the process-local control token through a same-origin custom-header bootstrap after browser refresh without persisting it in browser storage, cookies, files, history, or logs
- Focus D2R and wait for UI settle before the first character-screen capture, and keep selection failures visible across subsequent live status refreshes

### Removed
- Remove the superseded per-run `sessionCycleOrchestrator`, `sessionMultiRunner`, recovery stack, and duplicate CLI session lifecycle after the Phase 11 ownership audit

## [0.6.0] - 2026-07-15

### Added
- Add the productive Mephisto definition flow with its bound Durance route, two indexed boss actions, run-specific loot policies, and Act-3 return normalization
- Add isolated read-only inspect, walk recording, structural validation, and Kurast-to-Rogue playback commands for the Act-3 egress acceptance gate
- Add a read-only waypoint-target calibration report and registered 1280×720 actions for Black Marsh, Durance of Hate Level 2, and Rogue Encampment
- Add bound Act-3 egress playback from Kurast portal arrival through the local waypoint and registered Rogue Encampment transfer
- Add typed Countess and Mephisto run definitions, immutable registry metadata, capability validation, shared lifecycle contracts, and a fail-closed definition resolver
- Add a definition-driven run pipeline with indexed encounter actions, centralized generation resets, and fail-closed step telemetry
- Add deterministic read-only run availability, stable blocking reasons, generic session preflight, and `--runs-inspect` JSON output
- Complete the live Countess regression gate with one successful run, one indexed boss hook, and one Save & Exit
- Add version-bound Mephisto monster data, Durance semantics, generated equipment base tiers, and the read-only Pickit `[tier]` predicate
- Add run-specific Mephisto pickup/sell policies and a productive UnitID-pinned Cain-to-Akara item-service acceptance flow
- Complete the live Phase 10.6 item-service acceptance with verified Cain identification, Akara sale, shop close, and Town handoff

### Changed
- Bind Town handoff planning and telemetry to the selected Run ID instead of a hard-coded Countess target
- Move Bone Spear combat to interval-paced right-clicks and require Memory confirmation that F8 selected Bone Spear on the right skill slot before the first attack
- Replace the Black-Marsh-only waypoint selector with a Memory-gated generic executor that selects act tab and destination on separate ticks and never repeats the destination click
- Require a complete route contract and stable route ID for foreign-Town egress instead of accepting a non-playable format placeholder
- Replace the Countess-only run and global Pickit configuration with one ID-keyed run schema containing route, combat, pickup, and optional sell policies
- Replace Countess-specific CLI phase names and task-step identifiers with generic run phases and definition-neutral pipeline steps
- Keep explicit sell candidates out of personal-stash transfers and order Cain identification before combined Akara restock/sell work

### Fixed
- Reject left-mouse attack bindings before runtime input and fail closed without clicking when the configured hotkey does not produce the expected right-side skill selection
- Acquire Mephisto by his exact generated act-boss NPC ID instead of incorrectly requiring Countess's super-unique type flag
- Preserve the definition action index through the real profile executor so Mephisto casts both Bone Prisons while retries of either action remain idempotent
- Fail closed with `boss_pin_lost` when a boss disappears before its encounter sequence completes or reappears under a different UnitID
- Exit explicit CLI runs automatically after their terminal task result instead of requiring the F11 stop hotkey after successful playback
- Resolve registered Durance entrance kinds during route playback instead of truncating conversion at the former Act-1 enum boundary
- Keep waypoint travel pending across transient Area-0 loading snapshots instead of aborting before the confirmed destination appears
- Wait for the stable read-only game identity before starting isolated Act-3 egress playback
- Accept route name and difficulty options for the dedicated Act-3 egress recorder
- Force Act-3 egress playback through an area-bound walking executor instead of delegating a `walk` route to the teleport navigator
- Bind each session run recorder to shared pipeline telemetry before the first transition, preventing a false `telemetry_failed` abort in Town
- Select Cain's second dialog entry before confirming Identify Items instead of activating Talk
- Preserve the pending sell order across the Cain service boundary and reject isolated item-service tests without exactly one unidentified candidate before movement

### Removed
- Remove the legacy `SelectBlackMarsh` action and `pathing.waypoint_ui` Black-Marsh coordinate schema

## [0.5.0] - 2026-07-13

### Changed
- Wire the validated Akara restock planner, Town graph, NPC/shop gates, conservative table-derived prices, quantity verification, executor budgets, and run telemetry into the productive post-Countess handoff
- Replace and live-validate the invalidated Nightmare Countess route with the newly recorded seven-segment `560356…19e37` Black-Marsh layout
- Remove the obsolete difficulty-selected Act-1 Town walker, recorder, playback command, and runtime wiring; Town movement now accepts only layout-bound graph edges
- Bind the previously recorded Act-1 service edges to their confirmed right-Waypoint Town fingerprint and Stash origin

### Fixed
- Preserve the complete Town Portal hover budget until the newly cast portal has a stable Memory identity and position for its observed activation period
- Wait for a Memory-confirmed stationary period after the force-move stash approach before starting the hover-confirmed click
- Complete an already executed vendor purchase without recalculating a now-zero missing quantity, allowing the verified shop-close and Akara-to-Waypoint gates to run
- Expose and live-validate carried and private-stash gold from the player stat list instead of unconditionally aborting Town demand inspection with an unavailable gold source
- Preserve the game-scoped Act-1 Town layout pin while Stash and Waypoint units are regionally unloaded, wait for confirmed game identity before persisting or restoring it, revalidate it when anchors return, and safely bridge isolated graph-test processes
- Replace all remaining pre-fix south Town assets with continuous, endpoint-confirmed recordings
- Re-record the south-layout `akara-cain` edge with eight preserved samples and live-confirmed Cain ID `265`
- Use live hover-validated Rogue Encampment Cain ID `265` (`cain5`) and remove temporary multi-variant discovery
- Pin the declared endpoint entity throughout Town recording so a transiently missing NPC in the F11 snapshot can be validated against its last position from the same recording
- Buffer valid Town positions before the fingerprint becomes observable, clear that buffer across pre-pin invalid states, and bind it once the same Town layout anchors appear
- Log Town recording rejection reasons structurally instead of exposing them only on stderr
- Withdraw every unaccepted south-layout service variant recorded before the anchor-unloading fix; retain only separately live-validated edges
- Re-record the south-layout `stash-akara` edge with all nine detour samples preserved after fixing fingerprint-anchor unloading
- Continue sampling a pinned Town edge while Stash and Waypoint temporarily leave the enumerated region; revalidate the fingerprint whenever both anchors return and never skip Stop handling
- Reject Town edge recordings unless the final player position is Memory-confirmed within interaction distance of the declared NPC, Waypoint, or Stash endpoint
- Re-record and reactivate the south-layout `stash-akara` edge at the confirmed Akara boundary; retain isolated visual acceptance before combined use
- Withdraw the south-layout `stash-akara` variant after visual acceptance exposed an inconsistent fourteen-tile Akara boundary despite technical graph completion
- Replace the incompatible migrated `charsi-waypoint` path with a separately recorded edge sharing the confirmed Charsi boundary
- Disable the incompatible migrated `charsi-waypoint` variant after strict edge composition exposed an eleven-tile Charsi anchor mismatch
- Allow later Town graph edges to approach their own recorded boundary point after the preceding edge reaches the shared NPC anchor, while retaining strict start confirmation for the first edge
- Replace the obstructed right-layout `cain-charsi` path with a separately recorded and layout-bound route
- Disable the right-layout `cain-charsi` variant after live playback exposed an obstructed path; require a separate replacement recording before routing it again
- Correct Act-1 Town routing to account for the randomly rolled Town preset instead of treating character or difficulty as the route binding
- Remove unrecorded placeholder edges from the Act-1 service graph so production routing selects only existing route assets
- Fix dropped back-to-back vendor inputs with a bounded 500 ms settle interval between Phase 9.5 purchases
- Fix Phase 9.5 vendor purchases blocking on the world-entity hover buffer, which does not reliably expose shop UI items

### Added
- Complete and live-validate the Phase 9 central post-Countess flow through portal return, stash, demand-driven Akara restock, verified shop close, Waypoint handoff, and Save & Exit
- Add and live-validate the complete separately recorded west-exit `4ad7f3…33f30` Town graph variant set
- Add and live-validate the complete separately recorded north-exit `768769…17381` Town graph variant set
- Log the raw monster `npc_id` in read-only hover-watch mode for live catalog validation
- Complete the south-exit `5f6354…60f17` Town graph with separately recorded `stash-waypoint` and `portal-cain` variants
- Add five separately recorded service-edge variants for the newly observed `(-7,-30)` left-Waypoint Town fingerprint
- Migrate the read-only confirmed right-Waypoint Town preset to an exact `stash-waypoint` graph variant
- Migrate the first read-only confirmed left-Waypoint preset to a stash-relative direct `stash-waypoint` graph variant
- Add Town graph schema v2 with Memory-derived layout fingerprints, exact route variants, layout-bound recording/loading, and fail-closed runtime resolution
- Add a non-routable `stash-waypoint` recording draft so the direct edge can be captured before production graph activation
- Add the Phase 9.10 central post-Countess stash-to-waypoint handoff with Memory-confirmed endpoint and a one-run session override for manual acceptance
- Add Phase 9.9 finite Town plan execution, sticky telemetry safety, reset semantics, and detailed Town JSONL fields
- Add Phase 9.8 fail-closed repair evidence and one-shot, area-verified hub/Countess waypoint transfer contracts
- Add Phase 9.7 protected item-service planning with UnitID-pinned identify/sell actions and finite state/location verification
- Add Phase 9.6 threshold-triggered restock orders with gold gates, one-shot bulk mode, bounded single-buy fallback, and finite quantity verification
- Add fail-closed Phase 9.0 Town contracts, normalization phases, reason codes, and execution budgets
- Add read-only Town research, validated central-hub and egress configuration, demand planning, and selective edge-based Town graph routing for Phase 9.1–9.4
- Record and live-validate the central Act-1 service graph through Stash, Akara, Cain, Charsi, and Waypoint
- Add and live-validate Phase 9.5 UnitID-pinned Town NPC interaction, Memory-confirmed dialog/shop and vendor-item gates, and atomic bulk/single purchase primitives

- Pick up Rejuvenation Potions as Countess loot because Town vendors cannot replenish them
- Add the detailed Phase 9 implementation plan for act-aware, demand-driven Town Services with three combined manual gates
- Complete and live-validate Phase 8.7 with visible Bone Armor and Bone Prison casts in one autonomous Countess cycle
- Complete Phase 8.6 with run-scoped profile JSONL events, fail-closed telemetry errors, and reset coverage for hooks, potion verification, and cooldown state
- Complete Phase 8.5 with a UnitID-pinned Bone Prison boss hook before the first Countess attack and live-validate the ordered full run
- Add Phase 8.0–8.4 generic profile contracts, Bone Armor skill/config, resettable hook executor, prioritized verified resource policy, and Town-ready Countess integration
- Add the Phase 8 implementation plan for generic character and encounter hooks with three focused manual acceptance runs
- Complete Phase 7.8 with three consecutive autonomous Nightmare Countess cycles covering start, navigation, kill, loot, stash, and Save & Exit
- Add terminal route segments so recorded navigation can end at the Countess room without a synthetic area transition
- Re-record and validate the active `MrBones` Nightmare town walk and six-segment Countess route after invalidating stale Countess layouts
- Validate one complete playback of the new Nightmare route from Black Marsh to Tower Cellar Level 5
- Add the route-independent Phase 7.8 finite multi-run core with cooldown, duration/run limits, unique game/run IDs, recovery decisions, and terminal summaries
- Cover three successful cycles, one budgeted hard-stuck restart, and terminal unknown failure without relying on invalidated route recordings
- Add Phase 7.7 exact sentinel-based recovery classification with hard consecutive-failure and total-restart budgets
- Add schema-v2 session lifecycle JSONL with correlated session, game, and run IDs plus terminal summaries
- Add structured hard-stuck route, segment, point, drift, target, and local-recovery context
- Add fail-closed hard-stuck ordering from `stuck_detected` through `run_aborted` to one recovery decision
- Add Phase 7.6 per-game verification with generation-bound fresh snapshots for character, version, town, and closed UI
- Add a mandatory cycle reset barrier for World, Navigator, Route, Loot, Combat, Stash, Waypoint, Portal, and Town-Walk state
- Rebuild and validate the authoritative route layout at every Black Marsh route start before RoutePlayer or navigation activation
- Add Phase 7.5 autonomous-session YAML with explicit opt-in, finite budgets, retry classes, and restrictive zero-value support
- Add mutually exclusive `--session-inspect` JSON plan resolution before Runtime creation, process attach, hotkeys, or input
- Add static session preflight for full-run registration, route binding, character anchors, difficulty, game version, and input opt-in
- Add the Phase 7.4 generic single-cycle session orchestrator with a fresh run executor per cycle
- Add fail-closed lifecycle action gates, reset-before-exit ordering, and canonical run outcome events
- Cover three successful fake cycles, run failure, hard-stuck reset, pause, stop, loading timeout, and telemetry failure
- Add the Phase 7.3 screen- and Memory-gated offline game start with explicit character verification
- Add versioned narrow character, Play, and difficulty-dialog anchors for the supported 1280x720 frontend
- Add read-only D2R client capture through `github.com/kbinani/screenshot`
- Validate three complete Phase 7.3 Nightmare starts with exactly one Play and one difficulty click each
- Add the Phase 7.2 isolated Memory-gated offline Save & Exit test with single-action invariants
- Add stable town, quit-menu, geometry, and menu-arrival gates for offline game exit
- Add a verified D2R foreground-focus guard for keyboard-sensitive lifecycle actions
- Validate three complete Phase 7.2 offline exits with exactly one Escape press and one Save & Exit click each
- Add and live-validate the Phase 7.1 read-only `QuitMenuOpen` flag at `UI-0xB`
- Validate the Phase 7.1 UI-state matrix and select Memory plus narrow screen anchors for offline frontend control
- Add the Phase 7.1 read-only UI-state capture CLI with stable and volatile byte classification
- Add atomically published local UI-buffer research artifacts with raw samples, known state, and SHA-256 fingerprint
- Define the Phase 7.0 session lifecycle contract with finite run, time, retry, and restart budgets
- Define fail-closed lifecycle states, hard-stuck abort semantics, correlated session telemetry, and UI input invariants
- Add Phase 6.7 Countess route adapter and `runs.countess.route_id` without a best-effort Explorer fallback
- Validate the Phase 6.7 Countess adapter live across all six recorded segments from Black Marsh to Tower Cellar Level 5
- Validate ten complete Phase 6 route playbacks in the bound Nightmare layout, including one Countess adapter run
- Add Phase 6.6 full route playback in one verified session with correlated route, segment, point, transition, stop, and failure telemetry
- Add Phase 6.5 strict route transitions with semantic entrance selection, runtime UnitID pinning, bounded recovery, and Area-only success
- Add Phase 6.4 isolated route segment playback with Memory-confirmed waypoints, drift limits, bounded corrections, and strict transitions
- Add Phase 6.3 read-only route recorder with World-coordinate sampling, confirmed area transitions, pause, and Stop-only publication
- Record and validate the first six-segment `MrBones` Nightmare route from Black Marsh to Tower Cellar Level 5
- Add Phase 6.2 generic Route Contract v1 types, YAML storage, registry, validator, compatibility precheck, and read-only route CLI
- Add Phase 6.1b three-snapshot character identity stabilization and confirmed World Model mapping
- Add Phase 6.1c isolated controlled offline difficulty selection for the prepared 1280×720 character screen
- Add Phase 6.1d deterministic layout fingerprints and read-only `--pathing-test inspect:layout` diagnostics
- Validate controlled Hell/Nightmare selection and stable cross-game Nightmare layout fingerprints against a distinct Hell layout
- Add Phase 6.1a read-only identity research probe for validated character name, class ID, and reconstructed offline map seed sources
- Define Phase 6.0 generic Route Contract v1 with stable route IDs, Memory-confirmed game-identity binding, segment invariants, sampling rules, failure classes, and a future CLI contract
- Plan Phase 6.1 read-only Game Identity for character name, class, and actual difficulty before route recording or playback
- Add Phase 5.10 fail-closed per-run JSONL telemetry for drop, Pickit, pickup, inventory-full, and stash events
- Add Phase 5.9 identification policy with stat-rule gating and explicit `identify_required` Keep/Stash decisions
- Add Phase 5.8 Personal Stash automation with Memory-gated town walking, protected Ctrl+LMB transfers, per-item verification, and clean UI close
- Add live-calibrated Inventory/Stash UI flags and an isolated `--phase stash-personal` E2E workflow
- Add generated inventory dimensions for every local item-catalog entry and enforce `1x1` for all local gem and skull rows
- Add Phase 5.7 inventory-full recovery with hover-confirmed Town Portal entry and verified Rogue Encampment arrival
- Add a versioned local `objects.txt` generator for synchronized Memory and World object IDs
- Add Phase 5.6 Countess loot phase with `wait_for_drops`, `scan_loot`, `pick_loot`, and isolated `--phase loot-and-return`
- Add Phase 5.5 hover-confirmed item pickup with `loot.pickup` safety limits and `--pathing-test pickup:item`
- Add Phase 5.4 Loot Decision Pipeline with read-only stage decisions for Pickit matches, pickup candidates, Keep/Stash, and failure reasons
- Add Phase 5.3 Pickit MVP with a small NIP subset, `loot.pickit_file`, and Countess default rules
- Add Phase 5.2 read-only inventory model and `loot.inventory_lock` capacity guard
- Add read-only item enumeration from memory into the world model
- Add Phase 5.0 loot and recovery concept documentation covering Ground-Loot, Pickit, Inventory-Lock, Stash safety, and recovery slices

### Changed
- Treat the Act-1 spawn as a navigation-free stash alias in the Town service graph
- Use combat-profile belt assignments, configurable restock thresholds, Shift-right-click bulk refill, and single-buy fallback for incomplete layouts in the Phase 9 plan
- Exclude Rejuvenation buying, crafting, and 99-slot stash withdrawal from Phase 9 Town replenishment
- Simplify Phase 9 to one central Act-1 stash/service hub with minimal per-act waypoint egress adapters and next-run handoff
- Separate permanent Town route assets under `configs/routes/town/` from invalidatable character/difficulty Farming routes under `configs/routes/farming/`
- Document planned `internal/profile`, `internal/town`, `internal/api`, and `web` boundaries without pre-creating packages or moving the stable Phase 7 runtime
- Extend the Phase 8 plan with a profile-driven HP, mana, and rejuvenation resource policy while keeping manual acceptance at three combined live runs
- Insert act-aware Town Services as Phase 9 with service discovery, anchor-route graphs, validated waypoint act changes, demand-driven preparation, and fail-closed unknown-town handling; renumber later roadmap phases through Phase 15
- Update the central roadmap through Phase 15 with separate goals, scope, and acceptance gates for character profiles, Town Services, a second farm target, GUI, route management, Pickit editing, telemetry, and packaging
- Extend the Phase 6.1c difficulty selector into the canonical Phase 7.3 full offline-start flow without duplicating its click primitive
- Set the Phase 7 live acceptance baseline to three successful repetitions per isolated flow and three complete multi-run cycles
- Select the Act-1 town waypoint route by configured difficulty and fail safely when its recording is unavailable
- Rename the implemented stash decision reason from `stash_not_implemented` to `stash_candidate`
- Extend `loot-and-return` and the full Countess run from verified town arrival through Personal Stash completion
- Expand read-only item probe diagnostics with generated item catalog type data and filtered verbose ground-item hints
- Regenerate the item catalog from local D2R `3.2.92777` data so current Countess drops resolve correctly

### Fixed
- Wait five seconds of stable town state before the first profile input because Memory can report in-game before D2R is visibly input-ready
- Hold profile execution for 1.5 seconds after hook clicks to protect the complete in-game cast animation
- Cast self-targeted profile skills at the neutral client center instead of the player anchor that D2R can interpret as movement
- Delay profile hooks until the character is stable after game entry or route teleport before requesting the skill cast
- Start profile skill settle windows after the blocking click completes so immediate town or attack inputs cannot cancel the cast animation
- Omit misleading skill names from resource-only profile telemetry events
- Prevent healing and mana potion spam by honoring their gradual four-second effect window while retaining a shorter rejuvenation cooldown
- Prevent explicit `--run` phases and probes from falling through into an enabled autonomous session after their own runtime completes
- Keep Windows global hotkey registration, message polling, and unregistration on one OS thread and wait for release between session stages
- Allow explicit diagnostic and route-recording modes while an enabled Phase-7 session remains execution-gated
- Block offline lifecycle input when D2R foreground activation is not confirmed
- Recover bounded route drift by returning to the last confirmed recorded point without widening the drift limit
- Prevent repeated entrance clicks while waiting for Loading or the expected Area transition
- Align navigator goals with per-route waypoint tolerance to prevent repeated arrival at a stricter playback waypoint
- Require three stable no-target loot scans so transient item reads cannot leave a second Pickit match behind
- Fix the Countess good-chest object ID by generating `PlaceUniqueChest` from local D2R `3.2.92777` data
- Increase the item snapshot cap so Countess ground drops are not hidden behind inventory/history item units

## [0.4.0] - 2026-07-04

### Added
- Add Countess run orchestration 4.7: full `--run countess` flow from Act-1 town through Countess kill, safety potion guard, and Town Portal completion
- Add Countess kill phase 4.6: `--run countess --phase boss`, Necro Bone Spear combat, Good Chest position fallback, and defensive kill confirmation without loot pickup
- Add automatic runtime log files under `logs/` so verbose manual test runs remain inspectable after the terminal buffer scrolls away
- Add read-only `--pathing-test inspect:entrances` to capture player position, hover state, and visible entrance coordinates during manual calibration
- Add Countess tower traversal phase 4.5: `--run countess --phase play-route`, best-effort Forgotten Tower search, and hover-confirmed cellar transitions through Tower Cellar Level 5
- Add Act-1 town waypoint acquisition (Phase 4.5): Force Move town walking from Rogue Encampment stash/spawn toward the waypoint, optional route record/play pathing tests, and Countess `acquire_town_waypoint` step
- Add Countess travel phase 4.4: `--run countess --phase travel-entry`, hover-confirmed Town-Waypoint click, fixed Black-Marsh waypoint UI selection, and loading-safe arrival wait
- Add teleport-based pathing (Phase 4.3): player-relative isometric projection, `Navigator` state machine with bearing explore and stuck detection, and `TeleportMover` using YAML teleport bindings
- Add memory hover read via d2go signature scan (`HoverState` in snapshot, `Hover` in world state, per-entity `IsHovered` matching)
- Add `EntityClicker` hover-feedback click loop: spiral search around the projected point, click only after confirmed hover match (fail-closed, no blind clicks)
- Add `--pathing-test` CLI mode (`teleport:TX,TY`, `hover:watch`, `move-area:<id|name>`, `click-entity:waypoint|entrance`) with `--pathing-test-timeout-ms`
- Add `pathing` config section (stuck, projection, click, explore tuning) with defaults and validation; warn when the window deviates from the recommended 1280×720
- Add `world.ParseAreaSpec` for resolving area names or numeric IDs from CLI specs
- Add YAML-driven skill, town portal, and belt bindings with `CastSkillAt`/`SelectSkill`/`CastBelt` and teleport precheck
- Add minimal unit enumeration (objects, entrances, monsters) and GamePhase to memory probe and world model (Phase 4.2)
- Add entity fingerprint world logging with object/entrance/monster counts; block task ticks during loading phase
- Add task runner framework with lazy run start, step timeouts, and Countess stub run (Phase 4.1)
- Add `--run` CLI flag and `runs` config section (`active`, `step_timeout_ms`)

### Changed
- Mark Countess phase 4.5 tower traversal as MVP-complete but intentionally best-effort until route recording/playback provides deterministic paths
- Replace memory-read keybindings with explicit `input.bindings` YAML for skills, town portal, and belt slots
- Remove keybinding offset scanning, cache validation, diagnostics, and hotkey calibration from the runtime path

### Fixed
- Ignore implausibly distant route entrances so stale cellar transition units from the previous area do not stop the next traversal step
- Clamp teleport casts to the playable client area and reject entity-click projections inside the bottom UI panel
- Fall back from a blocked visible-entrance approach to hover-clicking that entrance so Tower Cellar down exits are not ignored behind room geometry
- Enumerate unknown entrance units and make `enter_cellar_1` prefer the hidden Forgotten Tower antechamber entrance instead of known back-to-surface entrances
- Classify observed Tower Cellar entrance IDs `8`/`9` as up/down so cellar traversal approaches the visible down exit instead of continuing bearing exploration
- Allow `play-route` to resume from Black Marsh, Forgotten Tower, or Tower Cellar route areas during manual testing instead of requiring a town start every time
- Prioritize visible Countess-route entrances before bearing exploration and stop `find_tower` when it leaves Black Marsh for an unexpected area
- Fix bearing explore spinning in circles: judge a teleport cast as blocked only after a settle timeout (cast animation delays the memory position update), confirm progress immediately for fast cast chaining
- Fix entity enumeration: walk entrances and monsters before the large object segment; do not require `unitData` for entrances (aligned with d2go); treat unreadable unit-table segments as empty instead of discarding already-enumerated entities
- Fix unreliable offset pattern scan on bot restart: page-wise module image read for signatures, scan retries, persisted `configs/offsets.scanned.yaml` cache, and no permanent fallback lock-in on failed scans
- Improve Countess detection: enumerate super-unique monsters (flag 10) regardless of NPC id; use remaining visit budget for monster segment walk

## [0.3.0] - 2026-06-26

### Added
- Add manual CLI input-test mode for validating keyboard and mouse primitives in-game (Phase 3.5)
- Add input safety controls, global pause/stop hotkeys, and action logging (Phase 3.4)
- Add client-relative mouse movement and click primitives for the input controller (Phase 3.3)
- Add configurable keyboard primitives for the input controller using Windows SendInput (Phase 3.2)
- Add D2R window binding for the input controller using PID and client-area discovery (Phase 3.1)

### Fixed
- Avoid defaulting town portal to `t`, which opens the D2R skill tree.

### Removed
- Remove GitHub Actions release workflow; releases are built locally via `scripts/build-release.ps1`

## [0.2.0] - 2026-06-25

Erstes veröffentlichtes Release: Phase 1 (read-only Memory/Probe) und Phase 2 (World Model) abgeschlossen. Validiert mit D2R `3.2.92777`.

### Added
- Add world-state logging for named areas, player percentages, and position (Phase 2.3)
- Add snapshot-to-world-state mapper and current world model state storage (Phase 2.2)
- Add world domain types and embedded area catalog in `internal/world` (Phase 2.1)
- Add `memory` config section with `game_version` and `offsets_file` for optional YAML offset overrides
- Add `process.attach_timeout_ms` to limit initial wait for first D2R attach (`0` = unlimited)
- Add `configs/offsets.example.yaml` and `internal/memory/offsets_file.go` (hex YAML overlay on `DefaultOffsetSet`)
- Add `--probe` and `--verbose` CLI flags for Phase-1 state probing
- Add `memory.Snapshot` as the raw Phase-1 probe data model
- Add runtime d2go pattern scan for probe module offsets (UnitTable, UI, Expansion) to fix patch-specific static offset mismatches
- Add read-only state probe in `internal/memory` with versioned `OffsetSet`, `ProbeReader`, and minimal Life/Mana stat parsing via UnitTable (d2go reference `16d248a53591`)
- Add sparse CLI probe logging in `internal/app` with change detection, 5s heartbeat, and reset on process lost
- Add low-level read-only memory reader in `internal/memory` with `ReadBytes`, `ReadUint32`, `ReadUint64`, and pointer-chain resolution
- Add `process.Service.ReadAt` backed by `ReadProcessMemory` with typed read errors and mutex-protected handle access
- Add read-only D2R process detection in `internal/process` with attach/poll/detach lifecycle
- Add `golang.org/x/sys/windows` dependency for Windows process and module enumeration
- Add Go project scaffold with `cmd/d2rbot` and `internal/*` package layout
- Add YAML config loading and structured logging (`slog`)
- Add Cursor project rules and feature documentation structure

### Changed
- Update app loop to refresh world state on every attached poll and make `--probe` control world-state logging (Phase 2.3)
- Remove raw `StatsSource` from operator world logs; logs use semantic `world.State` fields instead
- Complete Phase 2: manual World Model validation for Countess route (Sessions A–C)
- Add release build script and embedded app version (`--version`)
- Complete Phase 1: config-driven offsets, attach timeout, startup logging for offset set and game version
- Prefer `BaseStats` for probe HP/Mana values; suppress position-only probe Info logs unless `--verbose` (Debug)

---

## [0.1.0] - 2026-06-25

### Added
- Initial repository scaffold (Phase 0)
