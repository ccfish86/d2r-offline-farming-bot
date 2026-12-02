package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/input"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/memory"
	"github.com/Tyniann/d2r-offline-farming-bot/internal/world"
)

const (
	hammerdinPrebuffCTA     = "hammerdin-prebuff:cta"
	hammerdinPrebuffNoCTA   = "hammerdin-prebuff:no-cta"
	weaponSetSwitchKey      = "w"
	weaponSetTimeout        = 1500 * time.Millisecond
	prebuffCastSettle       = 300 * time.Millisecond
	prebuffWeaponSwapSettle = 1000 * time.Millisecond
	// prebuffRecastSwapSettle waits after a combat CTA recast before W.
	// D2R ignores W during the Paladin cast animation; 126 ms after releasing
	// Blessed Hammer was not enough, but a full 1000 ms leaves a Hell pack
	// unattended.
	prebuffRecastSwapSettle = 250 * time.Millisecond
	// prebuffFlakeRecoverSettle waits after a confirmation flake before the
	// one-shot restore to primary. Memory and the skill bar often lag the
	// last RMB cast by a few hundred milliseconds.
	prebuffFlakeRecoverSettle = 500 * time.Millisecond
	ctaRecastAfter            = 150 * time.Second
)

const (
	reasonCTABindingsIncomplete            = "hammerdin_cta_bindings_incomplete"
	reasonWeaponSetUnavailable             = "weapon_set_read_unavailable"
	reasonWeaponSetUnconfirmed             = "weapon_set_switch_unconfirmed"
	reasonCTASkillUnconfirmed              = "hammerdin_cta_skill_unconfirmed"
	reasonHolyShieldUnconfirmed            = "hammerdin_holy_shield_unconfirmed"
	reasonPrimaryRestoreFailed             = "hammerdin_primary_set_restore_failed"
	reasonBlessedHammerUnconfirmed         = "hammerdin_blessed_hammer_unconfirmed"
	reasonConcentrationUnconfirmed         = "hammerdin_concentration_unconfirmed"
	reasonPrebuffRequiresField             = "hammerdin_prebuff_requires_field"
	reasonSorceressFrozenArmorUnconfirmed  = "sorceress_frozen_armor_unconfirmed"
	reasonSorceressEnergyShieldUnconfirmed = "sorceress_energy_shield_unconfirmed"
	reasonSorceressNovaUnconfirmed         = "sorceress_nova_unconfirmed"
	hammerdinCTAPairRequiredMessage        = "Für Call to Arms müssen Battle Command und Battle Orders beide belegt sein."
)

type weaponSetInput interface {
	PressKey(string) error
}

// weaponSetSelector sends at most one swap key for a target set. A newer
// snapshot must confirm the target; unavailable reads never imply Primary.
type weaponSetSelector struct {
	input               weaponSetInput
	pending             bool
	target              world.WeaponSet
	requestedGeneration uint64
	requestedAt         time.Time
	timeout             time.Duration
}

func newWeaponSetSelector(in weaponSetInput) *weaponSetSelector {
	return &weaponSetSelector{input: in, timeout: weaponSetTimeout}
}

func (s *weaponSetSelector) reset() {
	s.pending = false
	s.target = world.WeaponSetPrimary
	s.requestedGeneration = 0
	s.requestedAt = time.Time{}
}

func (s *weaponSetSelector) ensure(target world.WeaponSet, current world.WeaponSetState, generation uint64, now time.Time) (confirmed, action bool, err error) {
	if s == nil || s.input == nil {
		return false, false, fmt.Errorf("%s: selector not wired", reasonWeaponSetUnavailable)
	}
	if !current.Available {
		s.reset()
		return false, false, fmt.Errorf("%s", reasonWeaponSetUnavailable)
	}
	if s.pending {
		if target != s.target {
			return false, false, fmt.Errorf("%s: pending target changed", reasonWeaponSetUnconfirmed)
		}
		if generation <= s.requestedGeneration {
			return false, false, nil
		}
		if current.Set == target {
			s.reset()
			return true, false, nil
		}
		if now.Sub(s.requestedAt) < s.timeout {
			return false, false, nil
		}
		s.reset()
		return false, false, fmt.Errorf("%s: target=%s current=%s", reasonWeaponSetUnconfirmed, target, current.Set)
	}
	if current.Set == target {
		return true, false, nil
	}
	if err := s.input.PressKey(weaponSetSwitchKey); err != nil {
		return false, false, fmt.Errorf("%s: send W: %w", reasonWeaponSetUnconfirmed, err)
	}
	s.pending = true
	s.target = target
	s.requestedGeneration = generation
	s.requestedAt = now
	return false, true, nil
}

// timedCastAnchor becomes due only after a successfully authorized cast and
// is reset at game or generation boundaries by its owner.
type timedCastAnchor struct {
	last time.Time
}

func (a *timedCastAnchor) mark(at time.Time) { a.last = at }
func (a *timedCastAnchor) reset()            { a.last = time.Time{} }
func (a timedCastAnchor) due(now time.Time) bool {
	return a.last.IsZero() || now.Sub(a.last) >= ctaRecastAfter
}

type hammerdinPrebuffInput interface {
	verifiedCombatInput
	weaponSetInput
	Focus() error
	MoveTo(int, int) error
	Window() (input.WindowInfo, bool)
}

type hammerdinPrebuffState uint8

const (
	prebuffConfirmPrimary hammerdinPrebuffState = iota
	prebuffSwitchSecondary
	prebuffBattleCommandFirst
	prebuffBattleOrders
	prebuffBattleCommandSecond
	// prebuffTailCasts spielt die klassenspezifischen Abschluss-Buffs der Plan-Tail-
	// Liste nacheinander (Hammerdin: Holy Shield; Nova: Frozen Armor, Energy Shield).
	prebuffTailCasts
	prebuffRestorePrimary
	// prebuffRestoreSelections wählt die Wiederherstellungs-Skills der Plan-Restore-
	// Liste (Hammerdin: Blessed Hammer/Concentration; Nova: Nova) slotsweise aus.
	prebuffRestoreSelections
	prebuffComplete
	prebuffRecoverPrimary
)

type hammerdinPrebuffResult struct {
	Done   bool
	Action string
}

// hammerdinPrebuff owns the complete BC -> BO -> BC -> Holy Shield sequence.
// Each Tick consumes one fresh World snapshot and sends at most one semantic
// input action. Productive consumers may call reset at every game boundary.
type hammerdinPrebuff struct {
	input        hammerdinPrebuffInput
	bindings     configBindingSource
	selector     *SkillSelector
	weapon       *weaponSetSelector
	plan         prebuffPlan
	cta          bool
	state        hammerdinPrebuffState
	tailIndex    int
	restoreIndex int
	settleUntil  time.Time
	ctaAnchor    timedCastAnchor
	flakeRetried bool
	slowSettle   bool
}

// prebuffTailStep ist ein klassenspezifischer Abschluss-Buff, der nach der CTA-
// Sequenz selbst gewirkt wird (mit CTA auf dem Sekundär-Set, sonst Primär-Set).
// reason ist der stabile Fallback-Grund bei fehlender Bestätigung.
type prebuffTailStep struct {
	skillID uint16
	reason  string
}

// prebuffRestoreStep wählt nach dem Zurückwechseln auf das Primär-Set einen
// Kampf-Slot wieder aus. slot ist SkillSlotLeft/Right, skillID der gebundene Skill.
type prebuffRestoreStep struct {
	slot    SkillSlot
	skillID uint16
	reason  string
}

// prebuffPlan beschreibt die klassenspezifischen Abschnitte des Field-Ready-Prebuffs.
// Die BC->BO->BC-CTA-Hauptkette ist für alle Klassen identisch; nur Tail und
// Restore unterscheiden sich. class wird von der wrapper-Schicht zur Gate-Prüfung genutzt.
type prebuffPlan struct {
	class   world.CharacterClass
	tail    []prebuffTailStep
	restore []prebuffRestoreStep
}

// hammerdinPrebuffPlan bildet die bisherige Hammerdin-Sequenz exakt ab:
// Holy Shield als Tail, danach Blessed Hammer (links) und Concentration (rechts).
func hammerdinPrebuffPlan() prebuffPlan {
	return prebuffPlan{
		class: world.CharacterClassPaladin,
		tail:  []prebuffTailStep{{skillID: memory.MustSkillID("holy_shield"), reason: reasonHolyShieldUnconfirmed}},
		restore: []prebuffRestoreStep{
			{slot: SkillSlotLeft, skillID: memory.MustSkillID("blessed_hammer"), reason: reasonBlessedHammerUnconfirmed},
			{slot: SkillSlotRight, skillID: memory.MustSkillID("concentration"), reason: reasonConcentrationUnconfirmed},
		},
	}
}

// sorceressPrebuffPlan lässt nach der CTA-Kette erst Frozen Armor, dann Energy
// Shield wirken und stellt danach Nova als Rechtskampf-Skill wieder her.
func sorceressPrebuffPlan() prebuffPlan {
	return prebuffPlan{
		class: world.CharacterClassSorceress,
		tail: []prebuffTailStep{
			{skillID: memory.MustSkillID("frozen_armor"), reason: reasonSorceressFrozenArmorUnconfirmed},
			{skillID: memory.MustSkillID("energy_shield"), reason: reasonSorceressEnergyShieldUnconfirmed},
		},
		restore: []prebuffRestoreStep{
			{slot: SkillSlotRight, skillID: memory.MustSkillID("nova"), reason: reasonSorceressNovaUnconfirmed},
		},
	}
}

// skipUnboundTail entfernt Abschluss-Buffs ohne Bindung aus dem Plan. Frozen
// Armor und Energy Shield sind für die Zauberin einzeln optional; ohne Taste
// entfällt nur der Buff, statt den Field-Ready-Hook scheitern zu lassen.
func (p prebuffPlan) skipUnboundTail(bindings configBindingSource) prebuffPlan {
	kept := make([]prebuffTailStep, 0, len(p.tail))
	for _, step := range p.tail {
		if _, err := bindings.Resolve(step.skillID); err != nil {
			continue
		}
		kept = append(kept, step)
	}
	p.tail = kept
	return p
}

// newPrebuff baut den klassenneutralen Field-Ready-Prebuff mit dem übergebenen Plan.
// CTA wird über die Battle-Command/Battle-Orders-Bindung erkannt (paarweise).
func newPrebuff(bindings configBindingSource, in hammerdinPrebuffInput, plan prebuffPlan) (*hammerdinPrebuff, error) {
	if in == nil {
		return nil, fmt.Errorf("field-ready prebuff input not wired")
	}
	cta, err := hammerdinCTAEnabled(bindings)
	if err != nil {
		return nil, err
	}
	return &hammerdinPrebuff{
		input: in, bindings: bindings, selector: NewSkillSelector(bindings, in),
		weapon: newWeaponSetSelector(in), plan: plan, cta: cta,
	}, nil
}

func newHammerdinPrebuff(bindings configBindingSource, in hammerdinPrebuffInput, expectCTA bool) (*hammerdinPrebuff, error) {
	prebuff, err := newInferredHammerdinPrebuff(bindings, in)
	if err != nil {
		return nil, err
	}
	if prebuff.cta != expectCTA {
		return nil, fmt.Errorf("town test %s requires CTA bindings=%t", map[bool]string{true: "cta", false: "no-cta"}[expectCTA], expectCTA)
	}
	return prebuff, nil
}

func newInferredHammerdinPrebuff(bindings configBindingSource, in hammerdinPrebuffInput) (*hammerdinPrebuff, error) {
	return newPrebuff(bindings, in, hammerdinPrebuffPlan())
}

// newSorceressPrebuff baut den Field-Ready-Prebuff für die Nova-Zauberin.
// Nicht gebundene Verteidigungs-Buffs fallen vor dem Aufbau aus dem Plan.
func newSorceressPrebuff(bindings configBindingSource, in hammerdinPrebuffInput) (*hammerdinPrebuff, error) {
	return newPrebuff(bindings, in, sorceressPrebuffPlan().skipUnboundTail(bindings))
}

func hammerdinCTAEnabled(bindings configBindingSource) (bool, error) {
	_, bcErr := bindings.Resolve(memory.MustSkillID("battle_command"))
	_, boErr := bindings.Resolve(memory.MustSkillID("battle_orders"))
	hasBC, hasBO := bcErr == nil, boErr == nil
	if hasBC != hasBO {
		return false, fmt.Errorf("%s: %s", reasonCTABindingsIncomplete, hammerdinCTAPairRequiredMessage)
	}
	return hasBC && hasBO, nil
}

func (p *hammerdinPrebuff) reset() {
	if p == nil {
		return
	}
	p.restartSequence()
	p.ctaAnchor.reset()
	p.clearFlakeRetry()
}

func (p *hammerdinPrebuff) clearFlakeRetry() {
	if p == nil {
		return
	}
	p.flakeRetried = false
	p.slowSettle = false
	p.applySettleMode()
}

func (p *hammerdinPrebuff) applySettleMode() {
	if p == nil {
		return
	}
	skillTimeout := skillSelectionTimeout
	swapTimeout := weaponSetTimeout
	if p.slowSettle {
		skillTimeout *= 2
		swapTimeout *= 2
	}
	if p.selector != nil {
		p.selector.timeout = skillTimeout
	}
	if p.weapon != nil {
		p.weapon.timeout = swapTimeout
	}
}

func (p *hammerdinPrebuff) scaled(d time.Duration) time.Duration {
	if p != nil && p.slowSettle {
		return 2 * d
	}
	return d
}

func (p *hammerdinPrebuff) restartSequence() {
	if p == nil {
		return
	}
	p.selector.Reset()
	p.weapon.reset()
	p.state = prebuffConfirmPrimary
	p.tailIndex = 0
	p.restoreIndex = 0
	p.settleUntil = time.Time{}
}

func (p *hammerdinPrebuff) tick(state world.State, now time.Time) (hammerdinPrebuffResult, error) {
	if p == nil {
		return hammerdinPrebuffResult{}, fmt.Errorf("hammerdin prebuff not wired")
	}
	if state.Phase == world.GamePhaseMenu || state.Phase == world.GamePhaseLoading {
		p.reset()
		return hammerdinPrebuffResult{}, nil
	}
	if state.Valid && state.Phase == world.GamePhaseInGame && state.Area.IsTown() {
		return hammerdinPrebuffResult{}, fmt.Errorf("%s", reasonPrebuffRequiresField)
	}
	if !state.Valid || state.Phase != world.GamePhaseInGame {
		return hammerdinPrebuffResult{}, fmt.Errorf("hammerdin prebuff requires a fresh combat-area snapshot")
	}
	if now.IsZero() {
		now = state.At
	}
	if now.IsZero() {
		now = time.Now()
	}
	if !p.settleUntil.IsZero() && now.Before(p.settleUntil) {
		return hammerdinPrebuffResult{}, nil
	}
	p.settleUntil = time.Time{}
	if p.state == prebuffComplete {
		if !p.cta || !p.ctaAnchor.due(now) {
			return hammerdinPrebuffResult{Done: true}, nil
		}
		p.clearFlakeRetry()
		p.restartSequence()
		p.settleUntil = now.Add(prebuffRecastSwapSettle)
		return hammerdinPrebuffResult{}, nil
	}

	result, err := p.step(state, now)
	if err != nil {
		return p.handleStepError(now, err)
	}
	if result.Done {
		p.clearFlakeRetry()
	}
	return result, nil
}

func (p *hammerdinPrebuff) step(state world.State, now time.Time) (hammerdinPrebuffResult, error) {
	switch p.state {
	case prebuffConfirmPrimary:
		if !state.Player.ActiveWeaponSet.Available {
			return hammerdinPrebuffResult{}, fmt.Errorf("%s", reasonWeaponSetUnavailable)
		}
		if state.Player.ActiveWeaponSet.Set != world.WeaponSetPrimary {
			return hammerdinPrebuffResult{}, fmt.Errorf("%s: prebuff must start on primary", reasonWeaponSetUnconfirmed)
		}
		if p.cta {
			p.state = prebuffSwitchSecondary
		} else {
			p.state = prebuffTailCasts
		}
		return hammerdinPrebuffResult{}, nil
	case prebuffSwitchSecondary:
		confirmed, action, err := p.weapon.ensure(world.WeaponSetSecondary, state.Player.ActiveWeaponSet, state.Generation, now)
		if err != nil {
			return hammerdinPrebuffResult{}, err
		}
		if confirmed {
			p.state = prebuffBattleCommandFirst
		}
		return hammerdinPrebuffResult{Action: actionName(action, "weapon_set_secondary")}, nil
	case prebuffBattleCommandFirst:
		res, _, err := p.castRight(state, now, memory.MustSkillID("battle_command"), prebuffBattleOrders, reasonCTASkillUnconfirmed, false)
		return res, err
	case prebuffBattleOrders:
		res, _, err := p.castRight(state, now, memory.MustSkillID("battle_orders"), prebuffBattleCommandSecond, reasonCTASkillUnconfirmed, false)
		return res, err
	case prebuffBattleCommandSecond:
		res, _, err := p.castRight(state, now, memory.MustSkillID("battle_command"), prebuffTailCasts, reasonCTASkillUnconfirmed, true)
		return res, err
	case prebuffTailCasts:
		// Tail gliedert die klassenspezifischen Abschluss-Buffs; castRight prüft
		// das erwartete Waffenset (Sekundär bei CTA, sonst Primär) selbst.
		// Ohne gebundenen Buff entfällt der Abschnitt vollständig.
		if p.tailIndex >= len(p.plan.tail) {
			if p.cta {
				// Der Waffenwechsel nach CTA wartet weiterhin die Cast-Animation ab.
				p.settleUntil = now.Add(p.scaled(prebuffWeaponSwapSettle))
			}
			p.state = p.afterTail()
			return hammerdinPrebuffResult{}, nil
		}
		step := p.plan.tail[p.tailIndex]
		last := p.tailIndex == len(p.plan.tail)-1
		next := prebuffTailCasts
		if last {
			next = p.afterTail()
		}
		res, sent, err := p.castRight(state, now, step.skillID, next, step.reason, false)
		if err != nil {
			return res, err
		}
		if sent && next == prebuffTailCasts {
			p.tailIndex++
		}
		return res, nil
	case prebuffRestorePrimary:
		confirmed, action, err := p.weapon.ensure(world.WeaponSetPrimary, state.Player.ActiveWeaponSet, state.Generation, now)
		if err != nil {
			return hammerdinPrebuffResult{}, fmt.Errorf("%s: %v", reasonPrimaryRestoreFailed, err)
		}
		if confirmed {
			p.restoreIndex = 0
			p.state = prebuffRestoreSelections
		}
		return hammerdinPrebuffResult{Action: actionName(action, "weapon_set_primary")}, nil
	case prebuffRestoreSelections:
		if p.restoreIndex >= len(p.plan.restore) {
			p.state = prebuffComplete
			return hammerdinPrebuffResult{Done: true}, nil
		}
		step := p.plan.restore[p.restoreIndex]
		confirmed, err := p.selector.EnsureSelected(step.slot, step.skillID, state.Player.LeftSkillID, state.Player.RightSkillID, now)
		if err != nil {
			return hammerdinPrebuffResult{}, fmt.Errorf("%s: %w", step.reason, err)
		}
		if confirmed {
			p.restoreIndex++
			if p.restoreIndex >= len(p.plan.restore) {
				p.state = prebuffComplete
				return hammerdinPrebuffResult{Done: true}, nil
			}
		}
		return hammerdinPrebuffResult{Action: selectionAction(p.selector, step.slot)}, nil
	case prebuffComplete:
		return hammerdinPrebuffResult{Done: true}, nil
	case prebuffRecoverPrimary:
		confirmed, action, err := p.weapon.ensure(world.WeaponSetPrimary, state.Player.ActiveWeaponSet, state.Generation, now)
		if err != nil {
			return hammerdinPrebuffResult{}, fmt.Errorf("%s: %v", reasonPrimaryRestoreFailed, err)
		}
		if confirmed {
			p.restartSequence()
			p.settleUntil = now.Add(p.scaled(prebuffCastSettle))
			return hammerdinPrebuffResult{Action: "cta_sequence_restart"}, nil
		}
		return hammerdinPrebuffResult{Action: actionName(action, "weapon_set_primary")}, nil
	default:
		return hammerdinPrebuffResult{}, fmt.Errorf("hammerdin prebuff invalid state")
	}
}

// afterTail liefert den Zustand nach dem letzten Abschluss-Buff: mit CTA zuerst
// zurück auf das Primär-Set, sonst direkt zur Kampfslot-Wiederherstellung.
func (p *hammerdinPrebuff) afterTail() hammerdinPrebuffState {
	if p.cta {
		return prebuffRestorePrimary
	}
	return prebuffRestoreSelections
}

func (p *hammerdinPrebuff) handleStepError(now time.Time, err error) (hammerdinPrebuffResult, error) {
	if !recoverableCTAFlake(err) {
		return hammerdinPrebuffResult{}, err
	}
	if p.flakeRetried {
		return hammerdinPrebuffResult{}, fmt.Errorf("%s: retry exhausted: %w", reasonCTASkillUnconfirmed, err)
	}
	p.beginFlakeRetry(now)
	return hammerdinPrebuffResult{Action: "cta_sequence_retry"}, nil
}

func (p *hammerdinPrebuff) beginFlakeRetry(now time.Time) {
	p.flakeRetried = true
	p.slowSettle = true
	p.applySettleMode()
	p.selector.Reset()
	p.weapon.reset()
	p.state = prebuffRecoverPrimary
	p.settleUntil = now.Add(p.scaled(prebuffFlakeRecoverSettle))
}

func recoverableCTAFlake(err error) bool {
	if err == nil {
		return false
	}
	switch hammerdinPrebuffReason(err) {
	case reasonCTASkillUnconfirmed, reasonWeaponSetUnconfirmed, reasonWeaponSetUnavailable,
		reasonHolyShieldUnconfirmed, reasonPrimaryRestoreFailed,
		reasonBlessedHammerUnconfirmed, reasonConcentrationUnconfirmed,
		reasonSorceressFrozenArmorUnconfirmed, reasonSorceressEnergyShieldUnconfirmed,
		reasonSorceressNovaUnconfirmed:
		return true
	default:
		return false
	}
}

func (p *hammerdinPrebuff) castRight(state world.State, now time.Time, skillID uint16, next hammerdinPrebuffState, reason string, anchor bool) (hammerdinPrebuffResult, bool, error) {
	expected := world.WeaponSetPrimary
	if p.cta {
		expected = world.WeaponSetSecondary
	}
	if err := requireWeaponSet(state.Player.ActiveWeaponSet, expected, reason); err != nil {
		return hammerdinPrebuffResult{}, false, err
	}
	pendingBefore := p.selector.pending[SkillSlotRight]
	sent, err := p.selector.EnsureAndCast(SkillSlotRight, skillID, state.Player.LeftSkillID, state.Player.RightSkillID, now, p.selfCast)
	if err != nil {
		return hammerdinPrebuffResult{}, false, fmt.Errorf("%s: %w", reason, err)
	}
	if sent {
		p.state = next
		p.settleUntil = now.Add(p.scaled(castSettleFor(next)))
		if anchor {
			p.ctaAnchor.mark(now)
		}
		return hammerdinPrebuffResult{Action: "cast_" + memory.SkillName(skillID)}, true, nil
	}
	if pendingBefore == 0 && p.selector.pending[SkillSlotRight] == skillID {
		return hammerdinPrebuffResult{Action: "select_" + memory.SkillName(skillID)}, false, nil
	}
	return hammerdinPrebuffResult{}, false, nil
}

func (p *hammerdinPrebuff) selfCast() error {
	if err := p.input.Focus(); err != nil {
		return fmt.Errorf("self cast focus: %w", err)
	}
	window, ok := p.input.Window()
	if !ok {
		return fmt.Errorf("self cast: window not bound")
	}
	if err := p.input.MoveTo(window.ClientWidth/2, window.ClientHeight/2); err != nil {
		return fmt.Errorf("self cast aim: %w", err)
	}
	if err := p.input.Click(input.MouseRight); err != nil {
		return fmt.Errorf("self cast click: %w", err)
	}
	return nil
}

func castSettleFor(next hammerdinPrebuffState) time.Duration {
	if next == prebuffRestorePrimary {
		// D2R ignores W during the Paladin cast animation. Live CTA restore
		// needs 1000 ms after Holy Shield before the one-shot swap.
		return prebuffWeaponSwapSettle
	}
	return prebuffCastSettle
}

func requireWeaponSet(current world.WeaponSetState, expected world.WeaponSet, reason string) error {
	if !current.Available {
		return fmt.Errorf("%s: %s", reasonWeaponSetUnavailable, reason)
	}
	if current.Set != expected {
		return fmt.Errorf("%s: expected=%s current=%s", reason, expected, current.Set)
	}
	return nil
}

func actionName(action bool, name string) string {
	if action {
		return name
	}
	return ""
}

func selectionAction(selector *SkillSelector, slot SkillSlot) string {
	if selector != nil && selector.pending[slot] != 0 {
		return "select_" + strings.ReplaceAll(memory.SkillName(selector.pending[slot]), " ", "_")
	}
	return ""
}

func isHammerdinPrebuffTownTest(spec string) bool {
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case hammerdinPrebuffCTA, hammerdinPrebuffNoCTA:
		return true
	default:
		return false
	}
}
