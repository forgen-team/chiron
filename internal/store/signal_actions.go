package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

// SignalAction is what the user does with a signal on the home.
type SignalAction string

const (
	SignalDismiss SignalAction = "dismiss" // 이번엔 넘기기(이유 기록)
	SignalSnooze  SignalAction = "snooze"  // 7일 뒤 다시
	SignalAck     SignalAction = "ack"     // 다룸(delay_streak) / 확인함(stress_new)
	SignalReopen  SignalAction = "reopen"  // 되돌리기
)

// ActOnSignal applies one action and writes tuning_log (who/what/why of the
// adjustment, — also the first-validation record of how often signals
// were set aside). A dismiss reason is optional (이번엔 넘기기
// runs at once with an undo toast); when given it is kept for the next time.
func (s *SQLiteStore) ActOnSignal(ctx context.Context, id string, action SignalAction, reason *string) (SignalView, error) {
	var v SignalView
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		before, err := s.getSignalView(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.applySignalAction(ctx, tx, before, action, reason); err != nil {
			return err
		}
		if v, err = s.getSignalView(ctx, tx, id); err != nil {
			return err
		}
		return s.logSignalTuning(ctx, tx, before, v, action, reason)
	})
	return v, err
}

func (s *SQLiteStore) applySignalAction(ctx context.Context, tx *sql.Tx, v SignalView, action SignalAction, reason *string) error {
	ts := formatTime(s.now())
	shown := v.State == SignalOpen || v.State == SignalSnoozed
	var query string
	var args []any
	switch {
	case action == SignalDismiss && shown:
		var why any
		if reason != nil && *reason != "" {
			why = *reason
		}
		query, args = `UPDATE signals SET state = 'dismissed', dismiss_reason = ?, snooze_until = NULL, resolved_at = ? WHERE id = ?`, []any{why, ts, v.ID}
	case action == SignalSnooze && shown:
		until := formatTime(s.now().AddDate(0, 0, SnoozeDays))
		query, args = `UPDATE signals SET state = 'snoozed', snooze_until = ? WHERE id = ?`, []any{until, v.ID}
	case action == SignalAck && shown:
		if v.AckLabel == nil {
			return invalid("signal.no_ack")
		}
		query, args = `UPDATE signals SET state = 'resolved', acked_at = ?, resolved_at = ?, snooze_until = NULL WHERE id = ?`, []any{ts, ts, v.ID}
	case action == SignalReopen && !shown:
		query, args = `UPDATE signals SET state = 'open', dismiss_reason = NULL, snooze_until = NULL, acked_at = NULL, resolved_at = NULL WHERE id = ?`, []any{v.ID}
	default:
		return invalid("signal.bad_state", i18n.P("state", v.State))
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("signal %s: %w", action, err)
	}
	return nil
}

type signalTuning struct {
	State    string `json:"state"`
	Rule     string `json:"rule"`
	MemberID string `json:"member_id"`
}

func (s *SQLiteStore) logSignalTuning(ctx context.Context, tx *sql.Tx, before, after SignalView, action SignalAction, reason *string) error {
	b, err := json.Marshal(signalTuning{State: before.State, Rule: before.Rule, MemberID: before.MemberID})
	if err != nil {
		return fmt.Errorf("tuning before: %w", err)
	}
	a, err := json.Marshal(signalTuning{State: after.State, Rule: after.Rule, MemberID: after.MemberID})
	if err != nil {
		return fmt.Errorf("tuning after: %w", err)
	}
	now := s.now()
	target := fmt.Sprintf("signal:%s:%s:%s", action, signals.RuleKey(before.Rule), before.ID)
	if _, err := tx.ExecContext(ctx, `INSERT INTO tuning_log (id, target, before, after, reason, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		NewID(now), target, string(b), string(a), reason, formatTime(now)); err != nil {
		return fmt.Errorf("tuning log: %w", err)
	}
	return nil
}
