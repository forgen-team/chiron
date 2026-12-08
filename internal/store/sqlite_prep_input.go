package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/signals"
)

// selectionInput loads what persona.SelectScenarios needs (all reads, outside
// any transaction: the store has a single connection). Slots default to the
// maxima; callers lower them.
func (s *SQLiteStore) selectionInput(ctx context.Context, memberID string, purpose persona.Purpose) (persona.SelectInput, error) {
	axes, err := s.axisStates(ctx, memberID)
	if err != nil {
		return persona.SelectInput{}, err
	}
	bank, err := enabledBank(ctx, s.db)
	if err != nil {
		return persona.SelectInput{}, err
	}
	history, err := meetingHistory(ctx, s.db, memberID)
	if err != nil {
		return persona.SelectInput{}, err
	}
	missed, err := missedAxes(ctx, s.db, memberID)
	if err != nil {
		return persona.SelectInput{}, err
	}
	return persona.SelectInput{Axes: axes, Bank: bank, History: history, Purpose: purpose, MissedAxes: missed,
		QuestionSlots: persona.MaxQuestions, ObservationSlots: persona.MaxObservations, Now: s.now()}, nil
}

// axisStates turns the trait-axis cards into selection input, with the
// importance I(a) from axes.importance_default and axis_weights overrides.
func (s *SQLiteStore) axisStates(ctx context.Context, memberID string) ([]persona.AxisState, error) {
	cards, err := s.MemberProfile(ctx, memberID)
	if err != nil {
		return nil, err
	}
	imp, err := importances(ctx, s.db, memberID)
	if err != nil {
		return nil, err
	}
	sorts, err := axisSorts(ctx, s.db)
	if err != nil {
		return nil, err
	}
	out := make([]persona.AxisState, 0, len(cards))
	for _, c := range cards {
		a := persona.AxisState{Key: c.Key, Label: c.Label, Sensitive: c.Sensitive, Importance: imp[c.Key], Sort: sorts[c.Key],
			Level: c.Confidence, SaidN: c.SaidCount, DidN: c.DidCount}
		if c.NewestAt != nil {
			if a.NewestAt, err = time.Parse(TimeLayout, *c.NewestAt); err != nil {
				return nil, fmt.Errorf("axis %s newest: %w", c.Key, err)
			}
		}
		for _, h := range c.Hypotheses {
			a.Conditional = a.Conditional || deref(h.Situation) != ""
			if UncheckedJudgment(h) {
				a.Judgments = append(a.Judgments, h.Statement)
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// UncheckedJudgment: a 내 판단 hypothesis whose evidence has not (yet) backed
// it to medium or better — low, conflict, or still '모름' because the
// judgment itself never counts.
func UncheckedJudgment(h HypothesisView) bool {
	if h.Origin != OriginJudgment {
		return false
	}
	return h.Confidence != persona.Medium && h.Confidence != persona.High
}

// importances: importance_default, then the global axis_weights row, then the member's.
func importances(ctx context.Context, q queryer, memberID string) (map[string]float64, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, importance_default, 0 AS layer FROM axes
		UNION ALL SELECT axis_key, importance, CASE WHEN member_id IS NULL THEN 1 ELSE 2 END FROM axis_weights
		WHERE importance IS NOT NULL AND (member_id IS NULL OR member_id = ?)
		ORDER BY layer`, memberID)
	if err != nil {
		return nil, fmt.Errorf("load importance: %w", err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var key string
		var v float64
		var layer int
		if err := rows.Scan(&key, &v, &layer); err != nil {
			return nil, fmt.Errorf("scan importance: %w", err)
		}
		if v >= 0 {
			out[key] = v
		}
	}
	return out, rows.Err()
}

func axisSorts(ctx context.Context, q queryer) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, sort FROM axes`)
	if err != nil {
		return nil, fmt.Errorf("load axis order: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var key string
		var sort int
		if err := rows.Scan(&key, &sort); err != nil {
			return nil, fmt.Errorf("scan axis order: %w", err)
		}
		out[key] = sort
	}
	return out, rows.Err()
}

// meetingHistory is the member's held/recorded meetings, newest first, with
// their items' outcomes (the 90/180-day cooldowns and F(a)).
func meetingHistory(ctx context.Context, q queryer, memberID string) ([]persona.PastMeeting, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.id, COALESCE(m.held_at, m.scheduled_at, m.created_at), mi.scenario_id, s.axis_key, COALESCE(mi.outcome, '')
		FROM meetings m LEFT JOIN meeting_items mi ON mi.meeting_id = m.id LEFT JOIN scenarios s ON s.id = mi.scenario_id
		WHERE m.member_id = ? AND m.status IN ('held', 'recorded')
		ORDER BY COALESCE(m.held_at, m.scheduled_at, m.created_at) DESC, m.id DESC, mi.position`, memberID)
	if err != nil {
		return nil, fmt.Errorf("meeting history: %w", err)
	}
	defer rows.Close()
	out := []persona.PastMeeting{}
	last := ""
	for rows.Next() {
		var id, at string
		var scenarioID, axisKey sql.NullString
		var outcome string
		if err := rows.Scan(&id, &at, &scenarioID, &axisKey, &outcome); err != nil {
			return nil, fmt.Errorf("scan history: %w", err)
		}
		if id != last {
			held, err := time.Parse(TimeLayout, at)
			if err != nil {
				return nil, fmt.Errorf("meeting %s time %q: %w", id, at, err)
			}
			out = append(out, persona.PastMeeting{HeldAt: held})
			last = id
		}
		if scenarioID.Valid {
			cur := &out[len(out)-1]
			cur.Items = append(cur.Items, persona.PastItem{ScenarioID: scenarioID.String, AxisKey: axisKey.String, Outcome: persona.Outcome(outcome)})
		}
	}
	return out, rows.Err()
}

// prepContext reads the last meeting and the state-check line (상태 축과 면담 준비).
func (s *SQLiteStore) prepContext(ctx context.Context, memberID string) (PrepContext, error) {
	var pc PrepContext
	var err error
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(COALESCE(held_at, scheduled_at, created_at)) FROM meetings
		WHERE member_id = ? AND status IN ('held', 'recorded')`, memberID).Scan(&pc.LastMeetingAt); err != nil {
		return pc, fmt.Errorf("last meeting: %w", err)
	}
	// 확정된 체크만(제외·덮어쓰인 원래 값 빼고) — 과 같은 기준.
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(observed_at) FROM state_checks c WHERE member_id = ? AND excluded_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM state_checks n WHERE n.supersedes_id = c.id)`, memberID).Scan(&pc.LastStateCheckAt); err != nil {
		return pc, fmt.Errorf("last state check: %w", err)
	}
	if pc.StateRecencyDays, err = stateRecencyDays(ctx, s.db); err != nil {
		return pc, err
	}
	pc.StateCheckDue = pc.LastStateCheckAt == nil || daysSinceStored(*pc.LastStateCheckAt, s.now()) > pc.StateRecencyDays
	oi, err := openIntervention(ctx, s.db, memberID)
	if err != nil {
		return pc, err
	}
	pc.OpenIntervention = oi
	return pc, nil
}

// stateRecencyDays is the '상태 최근성' setting, or its default.
func stateRecencyDays(ctx context.Context, q queryer) (int, error) {
	var cfg signals.Config
	if err := stateRecency(ctx, q, &cfg); err != nil {
		return 0, err
	}
	if cfg.StateRecencyDays <= 0 {
		return signals.DefaultStateRecencyDays, nil
	}
	return cfg.StateRecencyDays, nil
}

// daysSinceStored counts calendar days (UTC) from a stored time to now; an
// unreadable value counts as long ago.
func daysSinceStored(stored string, now time.Time) int {
	t := parseStoredTime(stored)
	if t.IsZero() {
		return math.MaxInt32
	}
	day := func(x time.Time) time.Time {
		y, m, d := x.UTC().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return int(day(now).Sub(day(t)).Hours() / 24)
}

func openIntervention(ctx context.Context, q queryer, memberID string) (*OpenIntervention, error) {
	var oi OpenIntervention
	err := q.QueryRowContext(ctx, `SELECT i.summary, i.started_on,
		(SELECT COUNT(*) FROM state_checks c WHERE c.member_id = i.member_id AND c.excluded_at IS NULL AND c.observed_at >= i.started_on
		 AND NOT EXISTS (SELECT 1 FROM state_checks n WHERE n.supersedes_id = c.id))
		FROM interventions i WHERE i.member_id = ? AND i.ended_on IS NULL ORDER BY i.started_on DESC, i.id DESC LIMIT 1`, memberID).
		Scan(&oi.Summary, &oi.StartedOn, &oi.ChecksAfter)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open intervention: %w", err)
	}
	return &oi, nil
}
