package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/persona"
)

// A 1:1 prep is the member's latest meetings row with status 'planned' and its
// meeting_items. Kind D items are observation tasks, the rest are
// questions. Stage 3 turns the planned meeting into a held/recorded one and
// fills the outcomes; held/recorded meetings are the selection history.

// PrepItem is one chosen question or observation task with its reason.
type PrepItem struct {
	ScenarioID string `json:"scenarioId"`
	Kind       string `json:"kind"`
	AxisKey    string `json:"axisKey"`
	AxisLabel  string `json:"axisLabel"`
	Sensitive  bool   `json:"sensitive"`
	Text       string `json:"text"`
	Source     string `json:"source"`
	Position   int    `json:"position"`
	Reason     string `json:"reason"`
	PickedBy   string `json:"pickedBy"` // engine|user
}

// Prep is the planned meeting with its items split by kind.
type Prep struct {
	MeetingID    string     `json:"meetingId"`
	ScheduledAt  *string    `json:"scheduledAt"`
	CreatedAt    string     `json:"createdAt"`
	Questions    []PrepItem `json:"questions"`
	Observations []PrepItem `json:"observations"`
	// Calendar is the linked calendar 1:1 (019), nil when none.
	Calendar *PrepCalendar `json:"calendar"`
}

// OpenIntervention is the latest intervention without an end date.
type OpenIntervention struct {
	Summary     string `json:"summary"`
	StartedOn   string `json:"startedOn"`
	ChecksAfter int    `json:"checksAfter"`
}

// PrepContext is the rest of the prep screen: last meeting, the
// state-check line (상태 축과 면담 준비) and the stop condition.
type PrepContext struct {
	LastMeetingAt *string `json:"lastMeetingAt"`
	// LastStateCheckAt is the newest confirmed check (state_checks only, never
	// an AI candidate; excluded and overwritten rows left out).
	LastStateCheckAt *string `json:"lastStateCheckAt"`
	// StateRecencyDays is settings 'state_recency_days' (상태 최근성, default 21).
	StateRecencyDays int `json:"stateRecencyDays"`
	// StateCheckDue: no confirmed check yet, or the last one is older than
	// StateRecencyDays → "이번 면담 뒤 상태 체크하기".
	StateCheckDue    bool              `json:"stateCheckDue"`
	OpenIntervention *OpenIntervention `json:"openIntervention"`
	// Settled: every trait axis is medium or better without a conflict — the
	// engine offers one thing to confirm and leaves room for a free topic.
	Settled bool `json:"settled"`
}

// PrepResult is GET /prep: Prep is nil until the first selection.
type PrepResult struct {
	Prep    *Prep       `json:"prep"`
	Context PrepContext `json:"context"`
}

// Picked-by values (meeting_items.picked_by).
const (
	PickedByEngine = "engine"
	PickedByUser   = "user"
)

// GetPrep returns the member's planned prep (nil if none) and its context.
func (s *SQLiteStore) GetPrep(ctx context.Context, memberID string) (PrepResult, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return PrepResult{}, err
	}
	in, err := s.selectionInput(ctx, memberID, persona.Purpose{})
	if err != nil {
		return PrepResult{}, err
	}
	return s.prepResult(ctx, memberID, persona.Settled(in.Axes))
}

func (s *SQLiteStore) prepResult(ctx context.Context, memberID string, settled bool) (PrepResult, error) {
	pc, err := s.prepContext(ctx, memberID)
	if err != nil {
		return PrepResult{}, err
	}
	pc.Settled = settled
	meetingID, err := plannedMeeting(ctx, s.db, memberID)
	if errors.Is(err, ErrNotFound) {
		return PrepResult{Context: pc}, nil
	}
	if err != nil {
		return PrepResult{}, err
	}
	prep, err := loadPrep(ctx, s.db, meetingID)
	if err != nil {
		return PrepResult{}, err
	}
	return PrepResult{Prep: &prep, Context: pc}, nil
}

// ReselectPrep (다시 고르기) creates the planned meeting if needed and replaces
// the engine's items with a fresh selection; the user's items stay and
// count toward the limits.
func (s *SQLiteStore) ReselectPrep(ctx context.Context, memberID string, purpose persona.Purpose) (PrepResult, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return PrepResult{}, err
	}
	in, err := s.selectionInput(ctx, memberID, purpose)
	if err != nil {
		return PrepResult{}, err
	}
	kept, err := s.keptUserItems(ctx, memberID)
	if err != nil {
		return PrepResult{}, err
	}
	in.Fixed = picksOf(kept)
	in.QuestionSlots = max(0, persona.MaxQuestions-len(questionsOf(kept)))
	in.ObservationSlots = max(0, persona.MaxObservations-(len(kept)-len(questionsOf(kept))))
	sel := persona.SelectScenarios(in)
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		meetingID, err := s.ensurePlanned(ctx, tx, memberID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM meeting_items WHERE meeting_id = ? AND picked_by = ?`, meetingID, PickedByEngine); err != nil {
			return fmt.Errorf("clear engine items: %w", err)
		}
		return s.writeOrder(ctx, tx, meetingID, sel, kept)
	})
	if err != nil {
		return PrepResult{}, err
	}
	return s.prepResult(ctx, memberID, sel.Confirm)
}

// keptUserItems are the user's items of the current planned prep (none if there is no prep).
func (s *SQLiteStore) keptUserItems(ctx context.Context, memberID string) ([]PrepItem, error) {
	meetingID, err := plannedMeeting(ctx, s.db, memberID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	items, err := listPrepItems(ctx, s.db, meetingID)
	if err != nil {
		return nil, err
	}
	kept := []PrepItem{}
	for _, it := range items {
		if it.PickedBy == PickedByUser {
			kept = append(kept, it)
		}
	}
	return kept, nil
}

// writeOrder inserts the engine picks and renumbers: engine questions, user
// questions, engine observations, user observations.
func (s *SQLiteStore) writeOrder(ctx context.Context, tx *sql.Tx, meetingID string, sel persona.Selection, kept []PrepItem) error {
	for _, p := range append(append([]persona.Pick(nil), sel.Questions...), sel.Observations...) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO meeting_items (meeting_id, scenario_id, position, reason, picked_by) VALUES (?, ?, 0, ?, ?)`,
			meetingID, p.ScenarioID, p.Reason, PickedByEngine); err != nil {
			return fmt.Errorf("insert prep item: %w", err)
		}
	}
	order := []string{}
	for _, group := range [][]persona.Pick{sel.Questions, picksOf(questionsOf(kept)), sel.Observations, picksOf(observationsOf(kept))} {
		for _, p := range group {
			order = append(order, p.ScenarioID)
		}
	}
	for i, id := range order {
		if _, err := tx.ExecContext(ctx, `UPDATE meeting_items SET position = ? WHERE meeting_id = ? AND scenario_id = ?`, i+1, meetingID, id); err != nil {
			return fmt.Errorf("order prep items: %w", err)
		}
	}
	return touchMeeting(ctx, tx, meetingID, s.now())
}

func (s *SQLiteStore) ensurePlanned(ctx context.Context, tx *sql.Tx, memberID string) (string, error) {
	id, err := plannedMeeting(ctx, tx, memberID)
	if err == nil || !errors.Is(err, ErrNotFound) {
		return id, err
	}
	now := s.now()
	id = NewID(now)
	ts := formatTime(now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO meetings (id, member_id, status, extraction_state, created_at, updated_at)
		VALUES (?, ?, 'planned', 'none', ?, ?)`, id, memberID, ts, ts); err != nil {
		return "", fmt.Errorf("insert meeting: %w", err)
	}
	return id, nil
}

func plannedMeeting(ctx context.Context, q queryer, memberID string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM meetings WHERE member_id = ? AND status = 'planned'
		ORDER BY created_at DESC, rowid DESC LIMIT 1`, memberID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("planned meeting: %w", err)
	}
	return id, nil
}

func touchMeeting(ctx context.Context, tx *sql.Tx, meetingID string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE meetings SET updated_at = ? WHERE id = ?`, formatTime(now), meetingID); err != nil {
		return fmt.Errorf("touch meeting: %w", err)
	}
	return nil
}

func loadPrep(ctx context.Context, q queryer, meetingID string) (Prep, error) {
	p := Prep{MeetingID: meetingID, Questions: []PrepItem{}, Observations: []PrepItem{}}
	if err := q.QueryRowContext(ctx, `SELECT scheduled_at, created_at FROM meetings WHERE id = ?`, meetingID).Scan(&p.ScheduledAt, &p.CreatedAt); err != nil {
		return Prep{}, fmt.Errorf("get meeting: %w", err)
	}
	items, err := listPrepItems(ctx, q, meetingID)
	if err != nil {
		return Prep{}, err
	}
	p.Questions = questionsOf(items)
	p.Observations = observationsOf(items)
	p.Calendar, err = meetingCalendar(ctx, q, meetingID, p.ScheduledAt)
	return p, err
}

func listPrepItems(ctx context.Context, q queryer, meetingID string) ([]PrepItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT mi.scenario_id, s.kind, s.axis_key, a.label, a.sensitive, s.text, s.source, mi.position, mi.reason, mi.picked_by
		FROM meeting_items mi JOIN scenarios s ON s.id = mi.scenario_id JOIN axes a ON a.key = s.axis_key
		WHERE mi.meeting_id = ? ORDER BY mi.position, mi.scenario_id`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("list prep items: %w", err)
	}
	defer rows.Close()
	out := []PrepItem{}
	for rows.Next() {
		var it PrepItem
		if err := rows.Scan(&it.ScenarioID, &it.Kind, &it.AxisKey, &it.AxisLabel, &it.Sensitive, &it.Text, &it.Source, &it.Position, &it.Reason, &it.PickedBy); err != nil {
			return nil, fmt.Errorf("scan prep item: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func questionsOf(items []PrepItem) []PrepItem {
	out := []PrepItem{}
	for _, it := range items {
		if it.Kind != string(persona.KindObserve) {
			out = append(out, it)
		}
	}
	return out
}

func observationsOf(items []PrepItem) []PrepItem {
	out := []PrepItem{}
	for _, it := range items {
		if it.Kind == string(persona.KindObserve) {
			out = append(out, it)
		}
	}
	return out
}

func picksOf(items []PrepItem) []persona.Pick {
	out := make([]persona.Pick, 0, len(items))
	for _, it := range items {
		out = append(out, persona.Pick{ScenarioID: it.ScenarioID, AxisKey: it.AxisKey, Kind: persona.ScenarioKind(it.Kind), Reason: it.Reason})
	}
	return out
}
