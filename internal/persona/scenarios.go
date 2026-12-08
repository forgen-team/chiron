package persona

import (
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// ScenarioKind is scenarios.kind: the four question/task types.
type ScenarioKind string

const (
	KindPref      ScenarioKind = "A_pref"      // A 선호
	KindPast      ScenarioKind = "B_past"      // B 과거 사례
	KindSituation ScenarioKind = "C_situation" // C 가상 상황
	KindObserve   ScenarioKind = "D_observe"   // D 관찰 과제(질문이 아니라 사용자가 볼 것)
)

// Outcome is meeting_items.outcome.
type Outcome string

const (
	OutcomeAsked       Outcome = "asked"
	OutcomeNotAsked    Outcome = "not_asked"
	OutcomeDeclined    Outcome = "declined"
	OutcomeObserved    Outcome = "observed"
	OutcomeNotObserved Outcome = "not_observed"
)

// Purpose signal keys: the same strings as signals.RuleKey, kept as plain
// strings so this package does not depend on internal/signals.
const (
	PurposeDelayStreak    = "delay_streak"
	PurposeNoMeeting      = "no_meeting"
	PurposeConflictRise   = "conflict_rise"
	PurposeStressNew      = "stress_new"
	PurposeStateDrop      = "state_drop"
	PurposeStateLowStreak = "state_low_streak"
	PurposeStateStale     = "state_stale"
	// 요즘 변화(슬랙). 축 가중은 없다 — 글의 변화로 성향·기분을 짐작하지 않는다.
	PurposePostsDrop   = "posts_drop"
	PurposeToneShorter = "tone_shorter"
	PurposeTonePlainer = "tone_plainer"
	PurposeReplySlower = "reply_slower"
	PurposeLateNight   = "late_night"
	PurposeWeekend     = "weekend"
)

// Numbers. All [제안값] unless marked 확정.
const (
	MaxQuestions         = 3   // 질문은 최대 3개 [확정 사항]
	MaxObservations      = 2   // 관찰 과제 최대 2개
	MaxSensitive         = 1   // 3단계: 민감 축은 면담당 최대 1개 (첫 면담도 같음)
	AskedCooldownDays    = 90  // 3단계: 90일 안에 물은 적 없는 것
	DeclinedCooldownDays = 180 // 3단계: declined 된 항목은 180일 제외
	StaleEvidenceDays    = 120 // U(a): 축의 최신 근거가 120일 넘음
	StaleBonus           = 0.2 // U(a): + 0.2 · [최신 근거 120일 넘음]
	SaidOnlyBonus        = 0.2 // U(a): + 0.2 · [말 근거만 있고 행동 근거 없음]
	PurposeSignalWeight  = 1.5 // I(a): 신호 목적 가중
	PurposeRehearsalW    = 1.3 // I(a): 리허설 예정 상황과 관련된 축
	DeclinedFactor       = 0.3 // F(a): 직전 면담에서 이 축 질문이 declined
	RepeatedFactor       = 0.6 // F(a): 직전 2회 연속 이 축을 물었음
	MissBonus            = 0.2 // 보정 행동 (2): 연습에서 빗나간 관련 축을 면담 준비 우선순위에 +0.2
	// JudgmentWeight [제안값 I(a) 목적 가중, '내 판단']: 확인 안 된 내 판단이 있는 축.
	// 리허설 예정 상황(1.3)과 같은 크기 — 판단은 근거가 아니라 '확인할 것'이라 신호(1.5)보다 약하게 둔다.
	JudgmentWeight = 1.3
)

// uncertainty is the base of U(a) by confidence (1단계).
var uncertainty = map[Level]float64{Unknown: 1.0, Conflict: 0.9, Low: 0.7, Medium: 0.35, High: 0.1}

// signalAxes are the axes a signal purpose weights (I(a)); conflict_rise
// weights the axes in conflict instead (handled in importance).
var signalAxes = map[string][]string{
	PurposeStressNew:      {"stress_signs", "motivation_drivers"},
	PurposeStateDrop:      {"stress_signs", "motivation_drivers"},
	PurposeStateLowStreak: {"stress_signs", "motivation_drivers"},
	PurposeDelayStreak:    {"blocked", "intake"},
}

// KnownPurpose reports whether s is a signal key knows ("" = 기본 '알기').
func KnownPurpose(s string) bool {
	switch s {
	case "", PurposeDelayStreak, PurposeNoMeeting, PurposeConflictRise, PurposeStressNew,
		PurposeStateDrop, PurposeStateLowStreak, PurposeStateStale,
		PurposePostsDrop, PurposeToneShorter, PurposeTonePlainer, PurposeReplySlower, PurposeLateNight, PurposeWeekend:
		return true
	}
	return false
}

// AxisState is one trait axis as the selection needs it (from the roll-up).
type AxisState struct {
	Key        string
	Label      string
	Sensitive  bool
	Importance float64 // importance_default with axis_weights overrides
	Sort       int
	Level      Level
	SaidN      int
	DidN       int
	NewestAt   time.Time // zero = no evidence
	// Conditional: some active hypothesis on the axis has a situation (if 조건).
	Conditional bool
	// Judgments are the axis' '내 판단' hypotheses not yet backed to medium or
	// better (statements). The prep picks questions and tasks that check them.
	Judgments []string
}

func (a AxisState) judged() bool { return len(a.Judgments) > 0 }

func (a AxisState) saidOnly() bool { return a.SaidN > 0 && a.DidN == 0 }
func (a AxisState) didOnly() bool  { return a.DidN > 0 && a.SaidN == 0 }

// Scenario is one enabled question-bank item.
type Scenario struct {
	ID               string
	AxisKey          string
	Kind             ScenarioKind
	TargetsSituation string
}

// PastItem is a meeting_items row of a held meeting.
type PastItem struct {
	ScenarioID string
	AxisKey    string
	Outcome    Outcome
}

// PastMeeting is a held or recorded meeting; History is newest first.
type PastMeeting struct {
	HeldAt time.Time
	Items  []PastItem
}

// Purpose is why the prep is made (입력): default "알기", a signal, or an
// upcoming rehearsal situation.
type Purpose struct {
	Signal        string
	RehearsalAxes []string
	Situation     string // targets_situation 이 맞는 항목 우선
}

// Pick is one chosen question or observation task with its reason.
type Pick struct {
	ScenarioID string
	AxisKey    string
	Kind       ScenarioKind
	Reason     string
}

// SelectInput is everything the rule needs. Fixed items (user-picked, or the
// ones kept on 바꾸기) count toward every constraint but not toward the slots.
type SelectInput struct {
	Axes             []AxisState
	Bank             []Scenario // in bank order
	History          []PastMeeting
	Purpose          Purpose
	Fixed            []Pick
	Exclude          []string // scenario ids not to pick (바꾸기에서 이미 본 것)
	MissedAxes       []string // 보정 행동 (2): 1순위가 연속으로 빗나간 리허설의 축(MissedAxes), MissBonus
	QuestionSlots    int
	ObservationSlots int
	Now              time.Time
}

// Selection is the result. Confirm: every axis is medium or better without a
// conflict, so the engine offers one "확인할 것" and a free topic (중단 조건).
type Selection struct {
	Questions    []Pick
	Observations []Pick
	Confirm      bool
}

// Settled reports the stop condition: all axes medium+ and no conflict.
// [추정] 확인 안 된 내 판단이 남은 축이 있으면 아직 '확인할 것'이 있으므로 멈추지 않는다.
func Settled(axes []AxisState) bool {
	for _, a := range axes {
		if a.Level == Conflict || rank[a.Level] < rank[Medium] || a.judged() {
			return false
		}
	}
	return len(axes) > 0
}

// SelectScenarios applies steps 1–3. It is pure: same input, same output.
func SelectScenarios(in SelectInput) Selection {
	ranked := rankAxes(in)
	avail := availability(in)
	if Settled(in.Axes) {
		return Selection{Confirm: true, Questions: confirmPick(in, ranked, avail)}
	}
	questions := pickQuestions(in, ranked, avail)
	return Selection{Questions: questions, Observations: pickObservations(in, ranked, avail, questions)}
}

// rankedAxis is an axis with its priority P(a) = U·I·F.
type rankedAxis struct {
	AxisState
	P        float64
	Stale    bool
	Weighted bool // purpose weight applied
	Missed   bool // 연습에서 예측이 계속 빗나간 축
}

// judgmentWeight is the I(a) weight of an axis with an unchecked 내 판단.
func judgmentWeight(a AxisState) float64 {
	if a.judged() {
		return JudgmentWeight
	}
	return 1
}

func rankAxes(in SelectInput) []rankedAxis {
	out := make([]rankedAxis, 0, len(in.Axes))
	missed := map[string]bool{}
	for _, key := range in.MissedAxes {
		missed[key] = true
	}
	for _, a := range in.Axes {
		u := uncertainty[a.Level]
		stale := !a.NewestAt.IsZero() && days(in.Now.Sub(a.NewestAt)) > StaleEvidenceDays
		if stale {
			u += StaleBonus
		}
		if a.saidOnly() {
			u += SaidOnlyBonus
		}
		// [추정] 의 "+0.2" 는 U(a) 의 다른 +0.2 항처럼 불확실성에 더한다(I·F 는 그대로 곱함).
		if missed[a.Key] {
			u += MissBonus
		}
		w := purposeWeight(a, in.Purpose)
		imp := a.Importance
		if imp <= 0 {
			imp = 1
		}
		out = append(out, rankedAxis{AxisState: a, P: u * imp * w * judgmentWeight(a) * repeatFactor(a.Key, in.History), Stale: stale, Weighted: w > 1,
			Missed: missed[a.Key]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].P != out[j].P {
			return out[i].P > out[j].P
		}
		return out[i].Sort < out[j].Sort
	})
	return out
}

// purposeWeight is the 목적 가중 of I(a).
func purposeWeight(a AxisState, p Purpose) float64 {
	w := 1.0
	if p.Signal == PurposeConflictRise && a.Level == Conflict {
		w = PurposeSignalWeight
	}
	for _, key := range signalAxes[p.Signal] {
		if key == a.Key {
			w = PurposeSignalWeight
		}
	}
	for _, key := range p.RehearsalAxes {
		if key == a.Key {
			w *= PurposeRehearsalW
		}
	}
	return w
}

// repeatFactor is F(a): declined in the last meeting → 0.3, asked in each of
// the last two meetings → 0.6, else 1.
func repeatFactor(axisKey string, history []PastMeeting) float64 {
	if len(history) > 0 && axisOutcome(history[0], axisKey, OutcomeDeclined) {
		return DeclinedFactor
	}
	if len(history) > 1 && axisAsked(history[0], axisKey) && axisAsked(history[1], axisKey) {
		return RepeatedFactor
	}
	return 1
}

func axisOutcome(m PastMeeting, axisKey string, o Outcome) bool {
	for _, it := range m.Items {
		if it.AxisKey == axisKey && it.Outcome == o {
			return true
		}
	}
	return false
}

// axisAsked: a question on the axis was put to the member (answered or declined).
func axisAsked(m PastMeeting, axisKey string) bool {
	return axisOutcome(m, axisKey, OutcomeAsked) || axisOutcome(m, axisKey, OutcomeDeclined)
}

func days(d time.Duration) float64 { return d.Hours() / 24 }

// availability returns which bank items may be picked: not excluded, not
// fixed, not asked within 90 days, not declined within 180 days (3단계).
func availability(in SelectInput) map[string]bool {
	blocked := map[string]bool{}
	for _, id := range in.Exclude {
		blocked[id] = true
	}
	for _, f := range in.Fixed {
		blocked[f.ScenarioID] = true
	}
	for _, m := range in.History {
		age := days(in.Now.Sub(m.HeldAt))
		for _, it := range m.Items {
			if (it.Outcome == OutcomeDeclined && age <= DeclinedCooldownDays) ||
				(used(it.Outcome) && age <= AskedCooldownDays) {
				blocked[it.ScenarioID] = true
			}
		}
	}
	avail := map[string]bool{}
	for _, s := range in.Bank {
		if !blocked[s.ID] {
			avail[s.ID] = true
		}
	}
	return avail
}

// used: the item was actually asked or watched. [추정] not_asked / not_observed
// items were never put to the member, so they stay available.
func used(o Outcome) bool {
	return o == OutcomeAsked || o == OutcomeDeclined || o == OutcomeObserved
}

// kindOrder is 2단계: which kinds to try for an axis, best first.
func kindOrder(a AxisState) []ScenarioKind {
	switch {
	case a.Sensitive && a.Level == Unknown:
		return []ScenarioKind{KindPref, KindSituation} // 민감 축 첫 질문: A(가벼운 표현) 또는 C
	case a.Level == Unknown && a.judged():
		// [추정] 내 판단은 "~할 때 ~한다" 꼴의 행동 가설이라, 선호(A)보다 실제 있었던 일(B)과
		// 평소 행동(D)으로 확인한다. 민감 축은 위의 규칙(캐묻지 않기)이 먼저다.
		return []ScenarioKind{KindPast, KindObserve}
	case a.Level == Unknown:
		return []ScenarioKind{KindPref, KindPast}
	case a.Level == Conflict:
		return []ScenarioKind{KindPast, KindObserve}
	case a.Level == Low && a.saidOnly():
		return []ScenarioKind{KindObserve, KindPast}
	case a.Level == Low && a.didOnly():
		return []ScenarioKind{KindPast, KindPref}
	case a.Level == Low:
		// [추정] 표에 없는 '낮음, 말·행동 둘 다': 횟수가 모자란 것이라 과거 사례로 다른 날 근거를 더 듣는다.
		return []ScenarioKind{KindPast, KindObserve}
	case a.Level == Medium && !a.Conditional:
		return []ScenarioKind{KindSituation, KindObserve}
	default:
		// [추정] 표에 없는 '중간·조건 있음'·'높음': 이미 조건을 아니 행동으로 확인하고, 질문은 조건을 바꾼 C.
		return []ScenarioKind{KindObserve, KindSituation}
	}
}

// questionKinds are the non-D kinds of kindOrder, then the other question kinds
// as a fallback when the preferred ones are used up. [추정] 표의 1·2순위가 모두
// 쿨다운이면 그 축을 비우기보다 남은 종류로 묻는다.
func questionKinds(a AxisState) []ScenarioKind {
	out := []ScenarioKind{}
	seen := map[ScenarioKind]bool{KindObserve: true}
	for _, k := range append(kindOrder(a), KindPref, KindPast, KindSituation) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// candidate returns the first available bank item for (axis, kind): a matching
// targets_situation first, then bank order.
func candidate(in SelectInput, avail map[string]bool, axisKey string, kind ScenarioKind) (Scenario, bool) {
	var first *Scenario
	for i := range in.Bank {
		s := in.Bank[i]
		if s.AxisKey != axisKey || s.Kind != kind || !avail[s.ID] {
			continue
		}
		if in.Purpose.Situation != "" && SameSituation(s.TargetsSituation, in.Purpose.Situation) {
			return s, true
		}
		if first == nil {
			first = &in.Bank[i]
		}
	}
	if first == nil {
		return Scenario{}, false
	}
	return *first, true
}

// questionBook tracks the 3단계 constraints across fixed and new questions.
type questionBook struct {
	axes      map[string]bool
	sensitive int
	kinds     []ScenarioKind
}

func newQuestionBook(in SelectInput) *questionBook {
	b := &questionBook{axes: map[string]bool{}}
	sensitive := sensitiveSet(in.Axes)
	for _, f := range in.Fixed {
		if f.Kind == KindObserve {
			continue
		}
		b.add(f, sensitive[f.AxisKey])
	}
	return b
}

func (b *questionBook) add(p Pick, sensitive bool) {
	b.axes[p.AxisKey] = true
	b.kinds = append(b.kinds, p.Kind)
	if sensitive {
		b.sensitive++
	}
}

// monotone: adding kind would make three questions of one kind (A·B·C 다양성).
func (b *questionBook) monotone(kind ScenarioKind) bool {
	if len(b.kinds) < 2 {
		return false
	}
	for _, k := range b.kinds {
		if k != kind {
			return false
		}
	}
	return true
}

func sensitiveSet(axes []AxisState) map[string]bool {
	out := map[string]bool{}
	for _, a := range axes {
		out[a.Key] = a.Sensitive
	}
	return out
}

// pickQuestions takes the highest-P axes, one question each, at most one
// sensitive axis, not three of one kind. The diversity rule is relaxed only if
// the slots cannot be filled otherwise. [추정] 다양성 때문에 질문 수를 줄이지는 않는다.
func pickQuestions(in SelectInput, ranked []rankedAxis, avail map[string]bool) []Pick {
	book := newQuestionBook(in)
	out := []Pick{}
	for _, diverse := range []bool{true, false} {
		for _, a := range ranked {
			if len(out) >= in.QuestionSlots {
				return out
			}
			if book.axes[a.Key] || (a.Sensitive && book.sensitive >= MaxSensitive) {
				continue
			}
			if p, ok := questionFor(in, a, avail, book, diverse); ok {
				book.add(p, a.Sensitive)
				avail[p.ScenarioID] = false
				out = append(out, p)
			}
		}
	}
	return out
}

func questionFor(in SelectInput, a rankedAxis, avail map[string]bool, book *questionBook, diverse bool) (Pick, bool) {
	for _, kind := range questionKinds(a.AxisState) {
		if diverse && book.monotone(kind) {
			continue
		}
		if s, ok := candidate(in, avail, a.Key, kind); ok {
			return Pick{ScenarioID: s.ID, AxisKey: a.Key, Kind: kind, Reason: reason(a, kind, in.Purpose, in.Now)}, true
		}
	}
	return Pick{}, false
}

// pickObservations: up to the slots, one per axis, axes with an unchecked 내 판단
// first (not sensitive ones), then "말 근거만 있는 축",
// then axes whose kind order has D, then [추정] the other non-sensitive axes —
// not-asked ones before the ones asked in this prep (평소 함께 일하며 보는 것만;
// 민감 축은 본인이 말한 신호가 생긴 뒤에만, D).
func pickObservations(in SelectInput, ranked []rankedAxis, avail map[string]bool, questions []Pick) []Pick {
	taken, asked := map[string]bool{}, map[string]bool{}
	for _, f := range append(append([]Pick(nil), in.Fixed...), questions...) {
		if f.Kind == KindObserve {
			taken[f.AxisKey] = true
		} else {
			asked[f.AxisKey] = true
		}
	}
	out := []Pick{}
	for _, a := range observationOrder(ranked, asked) {
		if len(out) >= in.ObservationSlots {
			break
		}
		if taken[a.Key] {
			continue
		}
		if s, ok := candidate(in, avail, a.Key, KindObserve); ok {
			taken[a.Key] = true
			avail[s.ID] = false
			out = append(out, Pick{ScenarioID: s.ID, AxisKey: a.Key, Kind: KindObserve, Reason: reason(a, KindObserve, in.Purpose, in.Now)})
		}
	}
	return out
}

// observationOrder groups the ranked axes for pickObservations (P order inside a group).
func observationOrder(ranked []rankedAxis, asked map[string]bool) []rankedAxis {
	groups := [5][]rankedAxis{}
	for _, a := range ranked {
		switch {
		case a.judged() && !a.Sensitive:
			groups[0] = append(groups[0], a) // 내 판단 확인: 평소 행동으로 먼저 본다(민감 축은 아래 규칙대로)
		case a.saidOnly():
			groups[1] = append(groups[1], a)
		case hasKind(kindOrder(a.AxisState), KindObserve):
			groups[2] = append(groups[2], a)
		case a.Sensitive:
			continue
		case !asked[a.Key]:
			groups[3] = append(groups[3], a)
		default:
			groups[4] = append(groups[4], a)
		}
	}
	out := []rankedAxis{}
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

func hasKind(kinds []ScenarioKind, k ScenarioKind) bool {
	for _, x := range kinds {
		if x == k {
			return true
		}
	}
	return false
}

// confirmPick is the stop condition: one "확인할 것" on the axis with the
// oldest newest evidence. [추정] 종류는 지금 상황을 다시 듣는 B, 없으면 C·A.
func confirmPick(in SelectInput, ranked []rankedAxis, avail map[string]bool) []Pick {
	if in.QuestionSlots <= 0 {
		return []Pick{}
	}
	axes := append([]rankedAxis(nil), ranked...)
	sort.SliceStable(axes, func(i, j int) bool { return axes[i].NewestAt.Before(axes[j].NewestAt) })
	for _, a := range axes {
		for _, kind := range []ScenarioKind{KindPast, KindSituation, KindPref} {
			if s, ok := candidate(in, avail, a.Key, kind); ok {
				return []Pick{{ScenarioID: s.ID, AxisKey: a.Key, Kind: kind, Reason: confirmReason(a, in.Now)}}
			}
		}
	}
	return []Pick{}
}

// levelKey names the on-screen word of a confidence level (글자만).
var levelKey = map[Level]string{
	Unknown: "screen.level.unknown", Low: "screen.level.low", Medium: "screen.level.medium", High: "screen.level.high", Conflict: "screen.level.conflict",
}

// LevelWord is the on-screen word of a confidence level in lang.
func LevelWord(lang string, l Level) string { return i18n.TIn(lang, levelKey[l]) }

// purposeKey names a signal purpose in a reason line.
var purposeKey = map[string]string{
	PurposeDelayStreak: "screen.persona.purpose_delay_streak", PurposeNoMeeting: "screen.persona.purpose_no_meeting",
	PurposeConflictRise: "screen.persona.purpose_conflict_rise", PurposeStressNew: "screen.persona.purpose_stress_new",
	PurposeStateDrop: "screen.persona.purpose_state_drop", PurposeStateLowStreak: "screen.persona.purpose_state_low_streak",
	PurposeStateStale:  "screen.persona.purpose_state_stale",
	PurposeToneShorter: "screen.persona.purpose_tone_shorter", PurposeTonePlainer: "screen.persona.purpose_tone_plainer",
	PurposePostsDrop: "screen.persona.purpose_posts_drop", PurposeReplySlower: "screen.persona.purpose_reply_slower",
	PurposeLateNight: "screen.persona.purpose_late_night", PurposeWeekend: "screen.persona.purpose_weekend",
}

// reason is the "왜 이 질문인지" line (3단계): axis — level(counts). why.
// It is saved with the prep, in i18n.Lang() of the time it was made.
func reason(a rankedAxis, kind ScenarioKind, p Purpose, now time.Time) string {
	lang := i18n.Lang()
	var b strings.Builder
	b.WriteString(i18n.TIn(lang, "screen.persona.reason", a.Label, LevelWord(lang, a.Level), counts(lang, a.AxisState), why(lang, a.AxisState, kind)))
	if a.Stale {
		n := int(days(now.Sub(a.NewestAt)))
		b.WriteString(i18n.TIn(lang, i18n.Plural(n, "screen.persona.stale_one", "screen.persona.stale"), n))
	}
	if a.Missed {
		b.WriteString(i18n.TIn(lang, "screen.persona.missed"))
	}
	if a.judged() {
		b.WriteString(i18n.TIn(lang, "screen.persona.judged", a.Judgments[0]))
	}
	if a.Weighted && p.Signal != "" {
		b.WriteString(i18n.TIn(lang, "screen.persona.signal", i18n.TIn(lang, purposeKey[p.Signal])))
	} else if a.Weighted {
		b.WriteString(i18n.TIn(lang, "screen.persona.rehearsal"))
	}
	return b.String()
}

func counts(lang string, a AxisState) string {
	if a.SaidN+a.DidN == 0 {
		return i18n.TIn(lang, "screen.persona.no_evidence")
	}
	return i18n.TIn(lang, "screen.persona.counts", a.SaidN, a.DidN)
}

// why explains the kind choice in the words of the 2단계 표.
func why(lang string, a AxisState, kind ScenarioKind) string {
	key := "screen.persona.why_default"
	switch {
	case kind == KindObserve && a.saidOnly():
		key = "screen.persona.why_observe_said"
	case kind == KindObserve:
		key = "screen.persona.why_observe"
	case a.Sensitive && a.Level == Unknown:
		key = "screen.persona.why_sensitive"
	case a.Level == Unknown && kind == KindPref:
		key = "screen.persona.why_pref"
	case a.Level == Conflict:
		key = "screen.persona.why_conflict"
	case a.didOnly() && kind == KindPast:
		key = "screen.persona.why_did_only"
	case kind == KindSituation:
		key = "screen.persona.why_situation"
	case kind == KindPast:
		key = "screen.persona.why_past"
	}
	return i18n.TIn(lang, key)
}

func confirmReason(a rankedAxis, now time.Time) string {
	lang := i18n.Lang()
	since := i18n.TIn(lang, "screen.persona.no_evidence_day")
	if !a.NewestAt.IsZero() {
		n := int(days(now.Sub(a.NewestAt)))
		since = i18n.TIn(lang, i18n.Plural(n, "screen.persona.latest_days_one", "screen.persona.latest_days"), n)
	}
	return i18n.TIn(lang, "screen.persona.confirm", a.Label, LevelWord(lang, a.Level), counts(lang, a.AxisState), since)
}
