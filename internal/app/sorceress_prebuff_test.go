package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/memory"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/profile"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/tasks"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

// sorceressHookBase zeichnet weitergereichte Hooks auf und bedient nur das
// Durchreichen-Verhalten des Field-Ready-Wrappers.
type sorceressHookBase struct{ hooks []profile.Hook }

func (b *sorceressHookBase) TickHook(_ context.Context, hook profile.Hook, _ world.State, _ profile.EncounterTarget, _ time.Time) profile.Result {
	b.hooks = append(b.hooks, hook)
	return profile.Result{Status: profile.StatusComplete, Hook: hook, Reason: "base_passthrough"}
}
func (b *sorceressHookBase) TickResources(_ world.State, _ profile.ResourceContext, _ time.Time) profile.Result {
	return profile.Result{}
}
func (b *sorceressHookBase) TickRouteMaintenance(_ world.State, _ time.Time) profile.Result {
	return profile.Result{}
}
func (b *sorceressHookBase) Reset() {}

// sorceressPrebuffBindings liefert die Nova-Bindungen für den Field-Ready-Prebuff.
// Nova, Frozen Armor und Energy Shield sind rechte Skills; nur bei cta werden
// Battle Command/Battle Orders zusätzlich gepaart, damit hammerdinCTAEnabled anspringt.
func sorceressPrebuffBindings(cta bool) configBindingSource {
	skills := map[uint16]input.SkillCast{}
	for _, entry := range []struct {
		name   string
		key    string
		button input.MouseButton
	}{
		{"nova", "f3", input.MouseRight},
		{"frozen_armor", "f5", input.MouseRight},
		{"energy_shield", "f6", input.MouseRight},
	} {
		id := memory.MustSkillID(entry.name)
		skills[id] = input.SkillCast{SkillID: id, SelectKey: entry.key, CastButton: entry.button}
	}
	if cta {
		for _, entry := range []struct{ name, key string }{{"battle_command", "f7"}, {"battle_orders", "f8"}} {
			id := memory.MustSkillID(entry.name)
			skills[id] = input.SkillCast{SkillID: id, SelectKey: entry.key, CastButton: input.MouseRight}
		}
	}
	return configBindingSource{skills: skills}
}

// TestSorceressCTAPrebuffSwapsWeaponAndBuffsThenRestoresNova: volles CTA-Skillorn –
// Sekundär-Set, BC -> BO -> BC, danach Frozen Armor und Energy Shield auf dem
// Sekundär-Set, Rückkehr zum Primär-Set und Nova als Rechtskampf-Skill wiederherstellen.
func TestSorceressCTAPrebuffSwapsWeaponAndBuffsThenRestoresNova(t *testing.T) {
	in := &hammerdinPrebuffInputMock{window: input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}}
	prebuff, err := newSorceressPrebuff(sorceressPrebuffBindings(true), in)
	if err != nil {
		t.Fatal(err)
	}
	if !prebuff.cta {
		t.Fatal("sorceress prebuff must infer CTA from the paired bindings")
	}
	state := hammerdinTownState(time.Unix(100, 0), 1, world.WeaponSetPrimary, 0, 0)
	tick := func() hammerdinPrebuffResult {
		t.Helper()
		state.Generation++
		state.At = state.At.Add(400 * time.Millisecond)
		result, tickErr := prebuff.tick(state, state.At)
		if tickErr != nil {
			t.Fatalf("tick state=%d: %v", prebuff.state, tickErr)
		}
		return result
	}

	tick() // Confirm Primary.
	if result := tick(); result.Action != "weapon_set_secondary" {
		t.Fatalf("secondary action=%q", result.Action)
	}
	state.Player.ActiveWeaponSet.Set = world.WeaponSetSecondary
	tick() // Confirm Secondary.

	for _, skillID := range []uint16{
		memory.MustSkillID("battle_command"), memory.MustSkillID("battle_orders"),
		memory.MustSkillID("battle_command"), memory.MustSkillID("frozen_armor"),
		memory.MustSkillID("energy_shield"),
	} {
		tick() // Select.
		state.Player.RightSkillID = skillID
		tick() // Confirm and cast.
	}
	state.At = state.At.Add(prebuffWeaponSwapSettle)

	if result := tick(); result.Action != "weapon_set_primary" {
		t.Fatalf("primary action=%q", result.Action)
	}
	state.Player.ActiveWeaponSet.Set = world.WeaponSetPrimary
	tick() // Confirm Primary and enter restore.
	tick() // Select Nova.
	state.Player.RightSkillID = memory.MustSkillID("nova")
	if result := tick(); !result.Done {
		t.Fatalf("final result=%+v state=%d", result, prebuff.state)
	}

	if got, want := strings.Join(in.keys, ","), "w,w"; got != want {
		t.Fatalf("swap keys=%q want=%q", got, want)
	}
	wantSelections := []uint16{155, 149, 155, 40, 58, 48}
	if len(in.selections) != len(wantSelections) {
		t.Fatalf("selections=%v", in.selections)
	}
	for i, want := range wantSelections {
		if in.selections[i] != want {
			t.Fatalf("selection[%d]=%d want=%d", i, in.selections[i], want)
		}
	}
	// Fünf Selbstcasts (BC/BO/BC/Frozen Armor/Energy Shield); Nova wird nur ausgewählt.
	if len(in.clicks) != 5 || len(in.moves) != 5 {
		t.Fatalf("clicks=%v moves=%v", in.clicks, in.moves)
	}
	for _, move := range in.moves {
		if move != [2]int{640, 360} {
			t.Fatalf("self-cast move=%v", move)
		}
	}
	if prebuff.ctaAnchor.due(state.At) {
		t.Fatal("CTA anchor due immediately after the confirmed second Battle Command")
	}
	if !prebuff.ctaAnchor.due(state.At.Add(ctaRecastAfter)) {
		t.Fatal("CTA anchor not due after 150 seconds")
	}
}

// TestSorceressNoCTAPrebuffBuffsInPrimaryAndRestoresNova: ohne CTA-Bindung bufft der
// Prebuff direkt auf dem Primär-Set – kein W, keine CTA-Auswahl – und stellt danach
// Nova wieder her.
func TestSorceressNoCTAPrebuffBuffsInPrimaryAndRestoresNova(t *testing.T) {
	in := &hammerdinPrebuffInputMock{window: input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}}
	prebuff, err := newSorceressPrebuff(sorceressPrebuffBindings(false), in)
	if err != nil {
		t.Fatal(err)
	}
	if prebuff.cta {
		t.Fatal("sorceress prebuff must stay off CTA without paired bindings")
	}
	state := hammerdinTownState(time.Unix(200, 0), 1, world.WeaponSetPrimary, 0, 0)
	tick := func() hammerdinPrebuffResult {
		t.Helper()
		state.Generation++
		state.At = state.At.Add(400 * time.Millisecond)
		result, tickErr := prebuff.tick(state, state.At)
		if tickErr != nil {
			t.Fatalf("tick state=%d: %v", prebuff.state, tickErr)
		}
		return result
	}

	tick() // Confirm Primary -> Tail Casts.
	tick() // Select Frozen Armor.
	state.Player.RightSkillID = memory.MustSkillID("frozen_armor")
	tick() // Cast Frozen Armor.
	tick() // Select Energy Shield.
	state.Player.RightSkillID = memory.MustSkillID("energy_shield")
	tick() // Cast Energy Shield -> Restore Selections.
	tick() // Select Nova.
	state.Player.RightSkillID = memory.MustSkillID("nova")
	if result := tick(); !result.Done {
		t.Fatalf("result=%+v state=%d", result, prebuff.state)
	}

	if len(in.keys) != 0 {
		t.Fatalf("no-CTA swap keys=%v", in.keys)
	}
	wantSelections := []uint16{40, 58, 48}
	if len(in.selections) != len(wantSelections) {
		t.Fatalf("no-CTA selections=%v", in.selections)
	}
	for i, want := range wantSelections {
		if in.selections[i] != want {
			t.Fatalf("no-CTA selection[%d]=%d want=%d", i, in.selections[i], want)
		}
	}
	if len(in.clicks) != 2 {
		t.Fatalf("no-CTA clicks=%v", in.clicks)
	}
}

// TestSorceressPrebuffSkipsUnboundDefenseBuffs: Eisrüstung und Energieschild sind
// einzeln optional. Ohne ihre Tasten entfällt nur der jeweilige Cast; der
// Field-Ready-Prebuff stellt Nova wieder her, statt den Hook scheitern zu lassen.
func TestSorceressPrebuffSkipsUnboundDefenseBuffs(t *testing.T) {
	novaID := memory.MustSkillID("nova")
	onlyNova := configBindingSource{skills: map[uint16]input.SkillCast{
		novaID: {SkillID: novaID, SelectKey: "f3", CastButton: input.MouseRight},
	}}
	in := &hammerdinPrebuffInputMock{window: input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}}
	prebuff, err := newSorceressPrebuff(onlyNova, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(prebuff.plan.tail) != 0 {
		t.Fatalf("unbound defense buffs stayed in the plan: %+v", prebuff.plan.tail)
	}
	state := hammerdinTownState(time.Unix(300, 0), 1, world.WeaponSetPrimary, 0, 0)
	state.Player.RightSkillID = novaID
	done := false
	for tick := 0; tick < 6 && !done; tick++ {
		state.Generation++
		state.At = state.At.Add(400 * time.Millisecond)
		result, tickErr := prebuff.tick(state, state.At)
		if tickErr != nil {
			t.Fatalf("tick state=%d: %v", prebuff.state, tickErr)
		}
		done = result.Done
	}
	if !done {
		t.Fatalf("prebuff did not finish without defense buffs: state=%d", prebuff.state)
	}
	if len(in.clicks) != 0 || len(in.moves) != 0 || len(in.keys) != 0 {
		t.Fatalf("clicks=%v moves=%v keys=%v", in.clicks, in.moves, in.keys)
	}

	// Nur eine der beiden Tasten belegt: genau dieser Buff bleibt im Plan.
	armorID := memory.MustSkillID("frozen_armor")
	partial := configBindingSource{skills: map[uint16]input.SkillCast{
		novaID:  {SkillID: novaID, SelectKey: "f3", CastButton: input.MouseRight},
		armorID: {SkillID: armorID, SelectKey: "f5", CastButton: input.MouseRight},
	}}
	prebuff, err = newSorceressPrebuff(partial, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(prebuff.plan.tail) != 1 || prebuff.plan.tail[0].skillID != armorID {
		t.Fatalf("partial defense buffs=%+v", prebuff.plan.tail)
	}
}

// TestAttachSorceressFieldReadyPrebuffGuardsClassTownAndPassesOtherHooks: der Wrapper
// gibt nur HookFieldReady an den Prebuff, alle anderen an den Basisträger; Klasse
// und Stadt werden fail-closed abgewiesen, Profile ohne Nova bleiben unverändert.
func TestAttachSorceressFieldReadyPrebuffGuardsClassTownAndPassesOtherHooks(t *testing.T) {
	in := &hammerdinPrebuffInputMock{window: input.WindowInfo{ClientWidth: 1280, ClientHeight: 720}}
	base := &sorceressHookBase{}

	// Fremdprofil bleibt unangerührt zurück (early return vor der Eingangsprüfung).
	passthrough, err := attachSorceressFieldReadyPrebuff("paladin_hammerdin", base, sorceressPrebuffBindings(false), nil)
	if err != nil {
		t.Fatal(err)
	}
	if passthrough != tasks.ProfileActions(base) {
		t.Fatal("non-nova profile must not be wrapped")
	}

	prebuff, err := newSorceressPrebuff(sorceressPrebuffBindings(false), in)
	if err != nil {
		t.Fatal(err)
	}
	wrapper := &fieldReadyPrebuffProfile{ProfileActions: base, prebuff: prebuff, class: world.CharacterClassSorceress}

	// Boss-Annäherung geht durchgereicht an den Basisträger (Statikfeld-Sequenz).
	state := hammerdinTownState(time.Unix(900, 0), 1, world.WeaponSetPrimary, 0, 0)
	state.Identity = world.GameIdentity{Valid: true, Class: world.CharacterClassSorceress}
	if got := wrapper.TickHook(context.Background(), profile.HookBossEngage, state, profile.EncounterTarget{}, state.At); got.Reason != "base_passthrough" || len(base.hooks) != 1 || base.hooks[0] != profile.HookBossEngage {
		t.Fatalf("boss engage passthrough=%+v hooks=%v", got, base.hooks)
	}

	// Falsche Klasse -> fail-closed.
	wrong := state
	wrong.Identity = world.GameIdentity{Valid: true, Class: world.CharacterClassPaladin}
	wrong.Generation++
	if got := wrapper.TickHook(context.Background(), profile.HookFieldReady, wrong, profile.EncounterTarget{}, wrong.At); got.Status != profile.StatusFailed || got.Reason != "profile_class_mismatch" {
		t.Fatalf("class mismatch hook=%+v", got)
	}

	// Stadtzustand -> Prebuff verlangt Feld.
	town := state
	town.Area = world.LookupArea(world.RogueEncampment)
	town.Generation++
	if got := wrapper.TickHook(context.Background(), profile.HookFieldReady, town, profile.EncounterTarget{}, town.At); got.Status != profile.StatusFailed || got.Reason != reasonPrebuffRequiresField {
		t.Fatalf("town hook=%+v", got)
	}
}
