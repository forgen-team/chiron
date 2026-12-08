// Package signals holds the "대화 필요 신호" rules and the
// state current-value rules that those rules need.
//
// The package is pure: no storage and no clock. Callers pass plain value
// inputs per member, the current time and the rule settings (preset + per
// member overrides); Evaluate returns the signals whose condition holds now
// and whose end condition has not been met. A stored open signal whose
// fingerprint is missing from the output has ended (the caller resolves it);
// snooze and dismiss stay with the caller.
//
// Guardrails: every signal carries the records it came from as human
// readable basis lines, never a score. Output order is member input order,
// then the table order — not a priority. Members are never compared.
// State values are only the user's confirmed checks: AI candidates have no
// way into the input (see StateCheck).
package signals

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// ErrInvalidInput marks bad inputs or settings; wrapped errors say which.
var ErrInvalidInput = errors.New("signals: invalid input")

// RuleKey is signals.rule_key / signal_rules.rule_key.
type RuleKey string

const (
	RuleDelayStreak    RuleKey = "delay_streak"
	RuleNoMeeting      RuleKey = "no_meeting"
	RuleConflictRise   RuleKey = "conflict_rise"
	RuleStressNew      RuleKey = "stress_new"
	RuleStateDrop      RuleKey = "state_drop"
	RuleStateLowStreak RuleKey = "state_low_streak"
	RuleStateStale     RuleKey = "state_stale"

	// 요즘 변화(슬랙, v5 ③): 본인의 평소(모은 과거 최대 8주)와 비교 4개 + 고정 기준 2개.
	RulePostsDrop   RuleKey = "posts_drop"
	RuleToneShorter RuleKey = "tone_shorter"
	RuleTonePlainer RuleKey = "tone_plainer"
	RuleReplySlower RuleKey = "reply_slower"
	RuleLateNight   RuleKey = "late_night"
	RuleWeekend     RuleKey = "weekend"
)

// AllRules lists the rules in the table order (display order only).
var AllRules = []RuleKey{
	RuleDelayStreak, RuleNoMeeting, RuleConflictRise, RuleStressNew,
	RuleStateDrop, RuleStateLowStreak, RuleStateStale,
	RuleToneShorter, RuleTonePlainer, RulePostsDrop, RuleReplySlower, RuleLateNight, RuleWeekend,
}

// HomeMaxOpenPerMember: at most 2 open signals per member on home, the rest
// on the member page ([제안값], applied by the UI).
const HomeMaxOpenPerMember = 2

// Refs are the record ids behind a signal, for signals.basis JSON.
type Refs struct {
	Axis            string   `json:"axis,omitempty"`
	WorkItemIDs     []string `json:"work_item_ids,omitempty"`
	InterruptionIDs []string `json:"interruption_ids,omitempty"`
	MeetingIDs      []string `json:"meeting_ids,omitempty"`
	HypothesisIDs   []string `json:"hypothesis_ids,omitempty"`
	EvidenceIDs     []string `json:"evidence_ids,omitempty"`
	CheckIDs        []string `json:"check_ids,omitempty"`
	InterventionIDs []string `json:"intervention_ids,omitempty"`
	Dates           []string `json:"dates,omitempty"`
	// MessageIDs are the slack_messages behind a 요즘 변화 signal (not part
	// of the fingerprint: the rule + ISO week is).
	MessageIDs []string `json:"message_ids,omitempty"`
}

// Signal is one "대화가 필요할 수 있는 때". TitleMsg, BasisMsgs and NextMsg
// are message keys with args, stored so the home reads them in its own
// language; Title, Basis and NextStep are the same text in i18n.Lang().
// OccurredAt is when the condition first became true.
type Signal struct {
	Rule        RuleKey
	MemberID    string
	Fingerprint string // rule + basis ids; same basis never fires twice
	Title       string
	Basis       []string // which records, in plain words
	NextStep    string   // always toward 면담 준비
	TitleMsg    i18n.Msg
	BasisMsgs   []i18n.Msg
	NextMsg     i18n.Msg
	OccurredAt  time.Time
	Refs        Refs
}

// Input is everything one evaluation needs.
type Input struct {
	Now     time.Time
	Members []MemberInput
	Config  Config
}

// Result is the evaluation output. Quiet holds the O17 notices ("21일 넘으면
// 홈에 조용히 표시"), which are not signals.
type Result struct {
	Signals []Signal
	Quiet   []QuietNotice
}

// Evaluate runs every enabled rule for every member.
func Evaluate(in Input) (Result, error) {
	if in.Now.IsZero() {
		return Result{}, fmt.Errorf("%w: now is zero", ErrInvalidInput)
	}
	if err := in.Config.Validate(); err != nil {
		return Result{}, err
	}
	var res Result
	for i := range in.Members {
		v, err := newView(&in.Members[i], in.Now, in.Config)
		if err != nil {
			return Result{}, err
		}
		sigs, err := v.evaluate()
		if err != nil {
			return Result{}, err
		}
		res.Signals = append(res.Signals, sigs...)
		if q, ok := quietNotice(v); ok {
			res.Quiet = append(res.Quiet, q)
		}
	}
	return res, nil
}

type ruleFunc func(v *view, p Params) []Signal

var ruleFuncs = map[RuleKey]ruleFunc{
	RuleDelayStreak:    delayStreak,
	RuleNoMeeting:      noMeeting,
	RuleConflictRise:   conflictRise,
	RuleStressNew:      stressNew,
	RuleStateDrop:      stateDrop,
	RuleStateLowStreak: stateLowStreak,
	RuleStateStale:     stateStale,
	RulePostsDrop:      latelyRule(RulePostsDrop),
	RuleToneShorter:    latelyRule(RuleToneShorter),
	RuleTonePlainer:    latelyRule(RuleTonePlainer),
	RuleReplySlower:    latelyRule(RuleReplySlower),
	RuleLateNight:      latelyRule(RuleLateNight),
	RuleWeekend:        latelyRule(RuleWeekend),
}

// view is one member's input plus derived values shared by the rules.
type view struct {
	m         *MemberInput
	now       time.Time
	cfg       Config
	effective []StateCheck // Effective(m.StateChecks)
}

func newView(m *MemberInput, now time.Time, cfg Config) (*view, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	return &view{m: m, now: now, cfg: cfg, effective: Effective(m.StateChecks)}, nil
}

func (v *view) evaluate() ([]Signal, error) {
	var out []Signal
	for _, k := range AllRules {
		r, err := v.cfg.RuleFor(v.m.MemberID, k)
		if err != nil {
			return nil, err
		}
		if !r.Enabled {
			continue
		}
		out = append(out, ruleFuncs[k](v, r.Params)...)
	}
	return out, nil
}

// newSignal fills the member and the fingerprint from refs.
func (v *view) newSignal(rule RuleKey, title i18n.Msg, basis []i18n.Msg, next i18n.Msg, at time.Time, refs Refs) Signal {
	lines := make([]string, len(basis))
	for i, b := range basis {
		lines[i] = b.Text()
	}
	return Signal{
		Rule: rule, MemberID: v.m.MemberID, Fingerprint: fingerprint(rule, refs),
		Title: title.Text(), Basis: lines, NextStep: next.Text(),
		TitleMsg: title, BasisMsgs: basis, NextMsg: next, OccurredAt: at, Refs: refs,
	}
}

// fingerprint hashes the rule and the sorted id set (signals.fingerprint).
// Dates are part of it only for signals without record ids (no meetings yet).
func fingerprint(rule RuleKey, r Refs) string {
	var ids []string
	add := func(kind string, xs []string) {
		for _, x := range xs {
			ids = append(ids, kind+":"+x)
		}
	}
	add("work", r.WorkItemIDs)
	add("meeting", r.MeetingIDs)
	add("hyp", r.HypothesisIDs)
	add("ev", r.EvidenceIDs)
	add("check", r.CheckIDs)
	add("act", r.InterventionIDs)
	add("date", r.Dates)
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(string(rule) + "|" + r.Axis + "|" + strings.Join(ids, ",")))
	return hex.EncodeToString(sum[:16])
}

// dayOf is the UTC calendar day of t; all day counts use calendar days.
func dayOf(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// daysBetween counts calendar days from a to b (b later → positive).
func daysBetween(a, b time.Time) int {
	return int(dayOf(b).Sub(dayOf(a)).Hours() / 24)
}

func addDays(t time.Time, n int) time.Time { return dayOf(t).AddDate(0, 0, n) }

func fmtDay(t time.Time) string { return dayOf(t).Format("2006-01-02") }

var nextStepPrepare = i18n.M("screen.signal.next.prepare")

// Message shorthands for the rules' screen text.
var (
	msg = i18n.M
	arg = i18n.P
	lbl = i18n.L
)

// day is a date arg — shown as "Nov 6" / "11월 6일" in the reader's language,
// never the raw "2026-11-06"; num1 a one-decimal number arg.
func day(name string, t time.Time) i18n.Param { return i18n.D(name, fmtDay(t)) }

func num1(name string, f float64) i18n.Param { return arg(name, fmt.Sprintf("%.1f", f)) }

// indent is a sub-line of the one above ("  …").
func indent(m i18n.Msg) i18n.Msg { return msg("screen.signal.line.indent", lbl("line", m)) }
