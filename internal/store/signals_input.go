package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/signals"
)

// This file assembles signals.Input from the tables.
// Only user-approved or user-confirmed rows go in: evidence (approved table),
// state_checks (the user's checks) and hypotheses recomputed. AI
// candidates (evidence_candidates, state_candidates) are never read here
// (상태 자동 판정 금지).

// LoadSignalConfig reads the sensitivity settings from signal_rules (written
// by the settings screen, S6.5-3): member_id NULL rows are the base, the
// others per member overrides. With no rows it is signals.DefaultConfig; a
// rule without a base row falls back to the 보통 preset (signals.RuleFor).
func (s *SQLiteStore) LoadSignalConfig(ctx context.Context) (signals.Config, error) {
	return loadSignalConfig(ctx, s.db)
}

func loadSignalConfig(ctx context.Context, q queryer) (signals.Config, error) {
	cfg := signals.DefaultConfig()
	rows, err := q.QueryContext(ctx, `SELECT rule_key, member_id, enabled, params, reason FROM signal_rules ORDER BY rule_key, member_id`)
	if err != nil {
		return cfg, fmt.Errorf("load signal rules: %w", err)
	}
	defer rows.Close()
	known := map[signals.RuleKey]bool{}
	for _, k := range signals.AllRules {
		known[k] = true
	}
	for rows.Next() {
		var key, params string
		var memberID, reason *string
		var enabled bool
		if err := rows.Scan(&key, &memberID, &enabled, &params, &reason); err != nil {
			return cfg, fmt.Errorf("scan signal rule: %w", err)
		}
		if !known[signals.RuleKey(key)] {
			log.Printf("signal_rules: unknown rule %q ignored", key)
			continue
		}
		rule := signals.Rule{Enabled: enabled}
		if err := json.Unmarshal([]byte(params), &rule.Params); err != nil {
			return cfg, fmt.Errorf("signal rule %s params: %w", key, err)
		}
		addRule(&cfg, signals.RuleKey(key), memberID, rule, deref(reason))
	}
	if err := rows.Err(); err != nil {
		return cfg, err
	}
	return cfg, stateRecency(ctx, q, &cfg)
}

// stateRecency reads settings 'state_recency_days' (written by 설정 › 축 가중치,
// '상태 최근성'); missing means signals.DefaultStateRecencyDays.
func stateRecency(ctx context.Context, q queryer, cfg *signals.Config) error {
	v, ok, err := getSetting(ctx, q, "state_recency_days")
	if err != nil || !ok {
		return err
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return fmt.Errorf("setting state_recency_days %q: not a day count", v)
	}
	cfg.StateRecencyDays = n
	return nil
}

func addRule(cfg *signals.Config, k signals.RuleKey, memberID *string, r signals.Rule, reason string) {
	if memberID == nil {
		cfg.Base[k] = r
		return
	}
	if cfg.Members == nil {
		cfg.Members = map[string]map[signals.RuleKey]signals.Override{}
	}
	if cfg.Members[*memberID] == nil {
		cfg.Members[*memberID] = map[signals.RuleKey]signals.Override{}
	}
	cfg.Members[*memberID][k] = signals.Override{Rule: r, Reason: reason}
}

// SignalInputs builds one MemberInput per member still working with the user
// (archived members get no signals — [추정] gives them the delete notice
// instead), in name order. It also records conflict changes seen now.
func (s *SQLiteStore) SignalInputs(ctx context.Context, now time.Time) ([]signals.MemberInput, error) {
	var out []signals.MemberInput
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		members, err := activeMembers(ctx, tx)
		if err != nil {
			return err
		}
		for _, m := range members {
			in, err := memberSignalInput(ctx, tx, m, now)
			if err != nil {
				return fmt.Errorf("signal input %s: %w", m.ID, err)
			}
			out = append(out, in)
		}
		return nil
	})
	return out, err
}

func activeMembers(ctx context.Context, q queryer) ([]Member, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+memberColumns+` FROM members WHERE archived_at IS NULL ORDER BY display_name, id`)
	if err != nil {
		return nil, fmt.Errorf("list active members: %w", err)
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func memberSignalInput(ctx context.Context, q queryer, m Member, now time.Time) (signals.MemberInput, error) {
	in := signals.MemberInput{MemberID: m.ID, MeetingCadenceDays: m.MeetingCadenceDays}
	if m.StartedWithAt != nil {
		in.StartedWithAt = parseStoredTime(*m.StartedWithAt)
	}
	var err error
	steps := []func() error{
		func() error { in.Meetings, err = signalMeetings(ctx, q, m.ID); return err },
		func() error { in.Work, err = signalWork(ctx, q, m.ID, now); return err },
		func() error { in.Interruptions, err = signalInterruptions(ctx, q, m.ID); return err },
		func() error { return traitInputs(ctx, q, m.ID, now, &in) },
		func() error { in.StateChecks, err = signalStateChecks(ctx, q, m.ID); return err },
		func() error { in.Interventions, err = signalInterventions(ctx, q, m.ID); return err },
		func() error { in.Acks, err = signalAcks(ctx, q, m.ID); return err },
		func() error { return latelyInputs(ctx, q, m.ID, now, &in) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return in, err
		}
	}
	return in, nil
}

// parseStoredTime reads the stored layout, a bare day or RFC 3339; zero when
// unreadable (callers treat zero as "없음").
func parseStoredTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{TimeLayout, "2006-01-02", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func optTime(s *string) time.Time {
	if s == nil {
		return time.Time{}
	}
	return parseStoredTime(*s)
}

// signalMeetings: held or recorded meetings with the axes of the questions asked.
func signalMeetings(ctx context.Context, q queryer, memberID string) ([]signals.Meeting, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.id, m.held_at, s.axis_key FROM meetings m
		LEFT JOIN meeting_items mi ON mi.meeting_id = m.id AND mi.outcome = 'asked'
		LEFT JOIN scenarios s ON s.id = mi.scenario_id
		WHERE m.member_id = ? AND m.status IN ('held', 'recorded') AND m.held_at IS NOT NULL
		ORDER BY m.held_at, m.id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("signal meetings: %w", err)
	}
	defer rows.Close()
	var out []signals.Meeting
	for rows.Next() {
		var id, heldAt string
		var axis *string
		if err := rows.Scan(&id, &heldAt, &axis); err != nil {
			return nil, fmt.Errorf("scan signal meeting: %w", err)
		}
		if n := len(out); n == 0 || out[n-1].ID != id {
			out = append(out, signals.Meeting{ID: id, HeldAt: parseStoredTime(heldAt)})
		}
		if axis != nil {
			out[len(out)-1].AskedAxes = append(out[len(out)-1].AskedAxes, *axis)
		}
	}
	return out, rows.Err()
}

// signalWork: work items with the first forecast fixed for them — the same
// "시작 전 고정한" snapshot D2 checks (ListCheckedForecasts). Items finished
// more than WorkCalcDays ago are left out (계산 제외), and so is every
// item of a member who is not dev (배분·속도는 개발 직군만, 직군).
func signalWork(ctx context.Context, q queryer, memberID string, now time.Time) ([]signals.WorkItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT w.id, w.title, w.status, w.started_at, w.finished_at, w.actual_hours,
		f.p05_hours, f.p95_hours, f.p90_date FROM work_items w
		LEFT JOIN forecasts f ON f.id = (SELECT f2.id FROM forecasts f2 WHERE f2.work_item_id = w.id ORDER BY f2.made_at, f2.id LIMIT 1)
		JOIN members m ON m.id = w.member_id AND m.job_family = 'dev'
		WHERE w.member_id = ? ORDER BY w.created_at, w.id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("signal work: %w", err)
	}
	defer rows.Close()
	var out []signals.WorkItem
	for rows.Next() {
		var w signals.WorkItem
		var status string
		var started, finished, p90 *string
		var actual, p05, p95 *float64
		if err := rows.Scan(&w.ID, &w.Title, &status, &started, &finished, &actual, &p05, &p95, &p90); err != nil {
			return nil, fmt.Errorf("scan signal work: %w", err)
		}
		if WorkCalcExcluded(status, finished, now) {
			continue
		}
		w.Status, w.StartedAt, w.FinishedAt = signals.WorkStatus(status), optTime(started), optTime(finished)
		if actual != nil {
			w.ActualHours = *actual
		}
		if p05 != nil && p95 != nil {
			w.Forecast = &signals.FixedForecast{P05Hours: *p05, P95Hours: *p95, P90Date: optTime(p90)}
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func signalInterruptions(ctx context.Context, q queryer, memberID string) ([]signals.Interruption, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, kind, starts_on, ends_on, hours, planned FROM work_interruptions
		WHERE member_id = ? ORDER BY starts_on, id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("signal interruptions: %w", err)
	}
	defer rows.Close()
	var out []signals.Interruption
	for rows.Next() {
		var in signals.Interruption
		var starts string
		var ends *string
		var hours *float64
		if err := rows.Scan(&in.ID, &in.Kind, &starts, &ends, &hours, &in.Planned); err != nil {
			return nil, fmt.Errorf("scan signal interruption: %w", err)
		}
		in.StartsOn, in.EndsOn = parseStoredTime(starts), optTime(ends)
		if hours != nil {
			in.Hours = *hours
		}
		out = append(out, in)
	}
	return out, rows.Err()
}
