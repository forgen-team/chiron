package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

// SnoozeDays: "7일 뒤 다시" [제안값].
const SnoozeDays = 7

// Signal states (signals.state).
const (
	SignalOpen      = "open"
	SignalSnoozed   = "snoozed"
	SignalDismissed = "dismissed"
	SignalResolved  = "resolved"
)

// ruleLabelKeys name the table names of the rules (screen text, shown
// in i18n.Lang() when a signal is read).
var ruleLabelKeys = map[signals.RuleKey]string{
	signals.RuleDelayStreak:    "screen.signal.delay_streak",
	signals.RuleNoMeeting:      "screen.signal.no_meeting",
	signals.RuleConflictRise:   "screen.signal.conflict_rise",
	signals.RuleStressNew:      "screen.signal.stress_new",
	signals.RuleStateDrop:      "screen.signal.state_drop",
	signals.RuleStateLowStreak: "screen.signal.state_low_streak",
	signals.RuleStateStale:     "screen.signal.state_stale",
	signals.RuleToneShorter:    "screen.signal.tone_shorter",
	signals.RuleTonePlainer:    "screen.signal.tone_plainer",
	signals.RulePostsDrop:      "screen.signal.posts_drop",
	signals.RuleReplySlower:    "screen.signal.reply_slower",
	signals.RuleLateNight:      "screen.signal.late_night",
	signals.RuleWeekend:        "screen.signal.weekend",
}

// ackLabelKeys: the rules the user can mark handled, with the word
// (delay_streak "다룸", stress_new "확인함").
var ackLabelKeys = map[signals.RuleKey]string{
	signals.RuleDelayStreak: "screen.signal.ack_handled",
	signals.RuleStressNew:   "screen.signal.ack_seen",
}

// storedBasis is signals.basis JSON: the record ids plus the screen
// lines, so the home shows exactly what the rule saw. The *_msg fields hold
// the lines as message keys and args, read in the current language; rows
// saved before them have only the text fields, shown as saved.
type storedBasis struct {
	Title      string        `json:"title"`
	Lines      []string      `json:"lines"`
	NextStep   string        `json:"next_step"`
	TitleMsg   *i18n.Stored  `json:"title_msg,omitempty"`
	LinesMsg   []i18n.Stored `json:"lines_msg,omitempty"`
	NextMsg    *i18n.Stored  `json:"next_step_msg,omitempty"`
	OccurredAt string        `json:"occurred_at"`
	Refs       signals.Refs  `json:"refs"`
}

func newStoredBasis(sig signals.Signal) storedBasis {
	b := storedBasis{Title: sig.Title, Lines: sig.Basis, NextStep: sig.NextStep,
		OccurredAt: formatTime(sig.OccurredAt), Refs: sig.Refs}
	if sig.TitleMsg.Key != "" {
		t, n := sig.TitleMsg.Stored(), sig.NextMsg.Stored()
		b.TitleMsg, b.NextMsg, b.LinesMsg = &t, &n, i18n.StoredList(sig.BasisMsgs)
	}
	return b
}

// text is the basis in the current language.
func (b storedBasis) text() (title string, lines []string, next string) {
	title, lines, next = b.Title, b.Lines, b.NextStep
	if b.TitleMsg != nil {
		title = b.TitleMsg.Text()
	}
	if b.NextMsg != nil {
		next = b.NextMsg.Text()
	}
	if b.LinesMsg != nil {
		lines = make([]string, len(b.LinesMsg))
		for i, l := range b.LinesMsg {
			lines[i] = l.Text()
		}
	}
	return title, lines, next
}

// RefreshSignals evaluates every rule now (앱을 열 때 + 하루 한 번)
// and stores the outcome: new fingerprints open, known ones keep their state
// (a dismissed basis never comes back), and stored open or snoozed signals
// the rules no longer produce are resolved. It returns the evaluation so the
// caller can show the O17 quiet notices.
func (s *SQLiteStore) RefreshSignals(ctx context.Context) (signals.Result, error) {
	now := s.now()
	// 요즘 변화: 원문이 지워지기 전에 오늘 글까지 집계해 둔다.
	if err := s.inTx(ctx, func(tx *sql.Tx) error { return refreshActivity(ctx, tx, "", now) }); err != nil {
		return signals.Result{}, err
	}
	inputs, err := s.SignalInputs(ctx, now)
	if err != nil {
		return signals.Result{}, err
	}
	cfg, err := s.LoadSignalConfig(ctx)
	if err != nil {
		return signals.Result{}, err
	}
	res, err := signals.Evaluate(signals.Input{Now: now, Members: inputs, Config: cfg})
	if err != nil {
		return signals.Result{}, fmt.Errorf("evaluate signals: %w", err)
	}
	return res, s.inTx(ctx, func(tx *sql.Tx) error { return s.syncSignals(ctx, tx, res.Signals, now) })
}

func (s *SQLiteStore) syncSignals(ctx context.Context, tx *sql.Tx, sigs []signals.Signal, now time.Time) error {
	ts := formatTime(now)
	current := map[string]bool{}
	for _, sig := range sigs {
		current[string(sig.Rule)+"|"+sig.Fingerprint] = true
		basis, err := json.Marshal(newStoredBasis(sig))
		if err != nil {
			return fmt.Errorf("signal basis: %w", err)
		}
		// A resolved (not acknowledged) basis that holds again reopens; an
		// expired snooze opens; dismissed and acknowledged stay as they are.
		if _, err := tx.ExecContext(ctx, `INSERT INTO signals (id, member_id, rule_key, fingerprint, basis, state, created_at)
			VALUES (?, ?, ?, ?, ?, 'open', ?)
			ON CONFLICT (rule_key, fingerprint) DO UPDATE SET basis = excluded.basis,
			  state = CASE WHEN signals.state = 'resolved' AND signals.acked_at IS NULL THEN 'open'
			               WHEN signals.state = 'snoozed' AND signals.snooze_until <= ? THEN 'open'
			               ELSE signals.state END,
			  resolved_at = CASE WHEN signals.state = 'resolved' AND signals.acked_at IS NULL THEN NULL ELSE signals.resolved_at END`,
			NewID(now), sig.MemberID, string(sig.Rule), sig.Fingerprint, string(basis), ts, ts); err != nil {
			return fmt.Errorf("save signal: %w", err)
		}
	}
	return resolveEnded(ctx, tx, current, ts)
}

// resolveEnded marks open or snoozed signals whose condition ended (their
// fingerprint is missing from this evaluation) as resolved.
func resolveEnded(ctx context.Context, tx *sql.Tx, current map[string]bool, ts string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, rule_key, fingerprint FROM signals WHERE state IN ('open', 'snoozed')`)
	if err != nil {
		return fmt.Errorf("list open signals: %w", err)
	}
	var ended []string
	for rows.Next() {
		var id, rule, fp string
		if err := rows.Scan(&id, &rule, &fp); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan open signal: %w", err)
		}
		if !current[rule+"|"+fp] {
			ended = append(ended, id)
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("list open signals: %w", err)
	}
	for _, id := range ended {
		if _, err := tx.ExecContext(ctx, `UPDATE signals SET state = 'resolved', resolved_at = ? WHERE id = ?`, ts, id); err != nil {
			return fmt.Errorf("resolve signal: %w", err)
		}
	}
	return nil
}

// SignalView is one stored signal as the home shows it: the rule's own
// lines and next step, never a score or an order between members.
type SignalView struct {
	ID                    string   `json:"id"`
	MemberID              string   `json:"memberId"`
	MemberName            string   `json:"memberName"`
	Rule                  string   `json:"rule"`
	RuleLabel             string   `json:"ruleLabel"`
	Title                 string   `json:"title"`
	Basis                 []string `json:"basis"`
	NextStep              string   `json:"nextStep"`
	OccurredAt            string   `json:"occurredAt"`
	State                 string   `json:"state"`
	AckLabel              *string  `json:"ackLabel"`
	PreviousDismissReason *string  `json:"previousDismissReason"`
}

const signalViewColumns = `s.id, s.member_id, m.display_name, s.rule_key, s.basis, s.state`

func scanSignalView(row rowScanner) (SignalView, error) {
	var v SignalView
	var raw string
	if err := row.Scan(&v.ID, &v.MemberID, &v.MemberName, &v.Rule, &raw, &v.State); err != nil {
		return v, err
	}
	var b storedBasis
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		return v, fmt.Errorf("signal %s basis: %w", v.ID, err)
	}
	v.Title, v.Basis, v.NextStep = b.text()
	v.OccurredAt = b.OccurredAt
	if v.Basis == nil {
		v.Basis = []string{}
	}
	if key, ok := ruleLabelKeys[signals.RuleKey(v.Rule)]; ok {
		v.RuleLabel = i18n.T(key)
	}
	if key, ok := ackLabelKeys[signals.RuleKey(v.Rule)]; ok {
		l := i18n.T(key)
		v.AckLabel = &l
	}
	return v, nil
}

// OpenSignals lists the signals to show now (open, or snoozed past their
// date) for members still working with the user: by member name, then the
// table order — a display order, not a priority.
func (s *SQLiteStore) OpenSignals(ctx context.Context) ([]SignalView, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+signalViewColumns+` FROM signals s JOIN members m ON m.id = s.member_id
		WHERE m.archived_at IS NULL AND (s.state = 'open' OR (s.state = 'snoozed' AND s.snooze_until <= ?))
		ORDER BY m.display_name, m.id, s.created_at, s.id`, formatTime(s.now()))
	if err != nil {
		return nil, fmt.Errorf("list signals: %w", err)
	}
	out := []SignalView{}
	for rows.Next() {
		v, err := scanSignalView(rows)
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan signal: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("list signals: %w", err)
	}
	sortByRuleWithinMember(out)
	return out, s.attachDismissReasons(ctx, out)
}

func sortByRuleWithinMember(vs []SignalView) {
	order := map[string]int{}
	for i, k := range signals.AllRules {
		order[string(k)] = i
	}
	for i := 1; i < len(vs); i++ {
		for j := i; j > 0 && vs[j].MemberID == vs[j-1].MemberID && order[vs[j].Rule] < order[vs[j-1].Rule]; j-- {
			vs[j], vs[j-1] = vs[j-1], vs[j]
		}
	}
}

// attachDismissReasons: "넘긴 이유는 다음 같은 신호를 띄울 때 보인다" —
// the latest reason the user gave for the same member and rule.
func (s *SQLiteStore) attachDismissReasons(ctx context.Context, vs []SignalView) error {
	for i := range vs {
		var reason *string
		err := s.db.QueryRowContext(ctx, `SELECT dismiss_reason FROM signals WHERE member_id = ? AND rule_key = ?
			AND state = 'dismissed' AND id != ? AND dismiss_reason IS NOT NULL ORDER BY resolved_at DESC, id DESC LIMIT 1`,
			vs[i].MemberID, vs[i].Rule, vs[i].ID).Scan(&reason)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("previous dismiss reason: %w", err)
		}
		vs[i].PreviousDismissReason = reason
	}
	return nil
}

func (s *SQLiteStore) getSignalView(ctx context.Context, q queryer, id string) (SignalView, error) {
	v, err := scanSignalView(q.QueryRowContext(ctx, `SELECT `+signalViewColumns+` FROM signals s
		JOIN members m ON m.id = s.member_id WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}
