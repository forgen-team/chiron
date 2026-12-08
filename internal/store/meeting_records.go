package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Meeting is one meetings row as the record screen sees it.
type Meeting struct {
	ID              string          `json:"id"`
	MemberID        string          `json:"memberId"`
	ScheduledAt     *string         `json:"scheduledAt"`
	HeldAt          *string         `json:"heldAt"`
	Status          string          `json:"status"`
	RawNote         *string         `json:"rawNote"`
	ExtractionState *string         `json:"extractionState"`
	ExtractionNotes json.RawMessage `json:"extractionNotes"`
	CreatedAt       string          `json:"createdAt"`
	UpdatedAt       string          `json:"updatedAt"`
}

// MeetingItem is a prepared question or task of the meeting with its outcome.
type MeetingItem struct {
	ScenarioID string  `json:"scenarioId"`
	Position   int     `json:"position"`
	Kind       string  `json:"kind"`
	AxisKey    string  `json:"axisKey"`
	Text       string  `json:"text"`
	Reason     string  `json:"reason"`
	PickedBy   string  `json:"pickedBy"`
	Outcome    *string `json:"outcome"`
	AnswerNote *string `json:"answerNote"`
}

// MeetingPatch changes only the non-nil fields.
type MeetingPatch struct {
	HeldAt  *string
	RawNote *string
	Status  *string
}

// Meeting statuses.
const (
	MeetingPlanned  = "planned"
	MeetingHeld     = "held"
	MeetingRecorded = "recorded"
)

// Extraction states (meetings.extraction_state).
const (
	ExtractionNone    = "none"
	ExtractionPending = "pending"
	ExtractionDone    = "done"
	ExtractionFailed  = "failed"
)

const meetingColumns = `id, member_id, scheduled_at, held_at, status, raw_note, extraction_state, extraction_notes, created_at, updated_at`

func scanMeeting(row rowScanner) (Meeting, error) {
	var m Meeting
	var notes sql.NullString
	err := row.Scan(&m.ID, &m.MemberID, &m.ScheduledAt, &m.HeldAt, &m.Status, &m.RawNote, &m.ExtractionState, &notes, &m.CreatedAt, &m.UpdatedAt)
	if notes.Valid && notes.String != "" {
		m.ExtractionNotes = json.RawMessage(notes.String)
	}
	return m, err
}

// CreateMeetingRecord records a held meeting with its free note (면담 후 기록).
// When the member has an open planned meeting (made by the 1:1 prep screen,
// stage 2), that row becomes the record, so the prepared questions carry
// over and count toward the next prep's cooldown; otherwise a new row is made.
func (s *SQLiteStore) CreateMeetingRecord(ctx context.Context, memberID, heldAt, rawNote string) (Meeting, error) {
	var id string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, memberID); err != nil {
			return err
		}
		now := s.now()
		ts := formatTime(now)
		err := tx.QueryRowContext(ctx, `SELECT id FROM meetings WHERE member_id = ? AND status = ?
			ORDER BY created_at DESC, rowid DESC LIMIT 1`, memberID, MeetingPlanned).Scan(&id)
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE meetings SET status = ?, held_at = ?, raw_note = ?, updated_at = ? WHERE id = ?`,
				MeetingHeld, heldAt, rawNote, ts, id)
			return wrapErr("record planned meeting", err)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find planned meeting: %w", err)
		}
		id = NewID(now)
		_, err = tx.ExecContext(ctx, `INSERT INTO meetings (id, member_id, held_at, status, raw_note, extraction_state, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, memberID, heldAt, MeetingHeld, rawNote, ExtractionNone, ts, ts)
		return wrapErr("create meeting", err)
	})
	if err != nil {
		return Meeting{}, err
	}
	return s.GetMeeting(ctx, id)
}

func wrapErr(op string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (s *SQLiteStore) GetMeeting(ctx context.Context, id string) (Meeting, error) {
	m, err := scanMeeting(s.db.QueryRowContext(ctx, `SELECT `+meetingColumns+` FROM meetings WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Meeting{}, ErrNotFound
	}
	if err != nil {
		return Meeting{}, fmt.Errorf("get meeting: %w", err)
	}
	return m, nil
}

// ListMeetings returns a member's meetings, newest first.
func (s *SQLiteStore) ListMeetings(ctx context.Context, memberID string) ([]Meeting, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+meetingColumns+` FROM meetings WHERE member_id = ?
		ORDER BY COALESCE(held_at, scheduled_at, created_at) DESC, id DESC`, memberID)
	if err != nil {
		return nil, fmt.Errorf("list meetings: %w", err)
	}
	defer rows.Close()
	out := []Meeting{}
	for rows.Next() {
		m, err := scanMeeting(rows)
		if err != nil {
			return nil, fmt.Errorf("scan meeting: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// UpdateMeetingRecord applies the patch.
func (s *SQLiteStore) UpdateMeetingRecord(ctx context.Context, id string, p MeetingPatch) (Meeting, error) {
	sets, args := []string{}, []any{}
	if p.HeldAt != nil {
		sets, args = append(sets, "held_at = ?"), append(args, *p.HeldAt)
	}
	if p.RawNote != nil {
		sets, args = append(sets, "raw_note = ?"), append(args, *p.RawNote)
	}
	if p.Status != nil {
		sets, args = append(sets, "status = ?"), append(args, *p.Status)
	}
	sets, args = append(sets, "updated_at = ?"), append(args, formatTime(s.now()), id)
	res, err := s.db.ExecContext(ctx, `UPDATE meetings SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return Meeting{}, fmt.Errorf("update meeting: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return Meeting{}, ErrNotFound
	}
	return s.GetMeeting(ctx, id)
}

// SetMeetingExtraction records the extraction state and notes (JSON, may be nil).
func (s *SQLiteStore) SetMeetingExtraction(ctx context.Context, id, state string, notes []byte) error {
	var v any
	if notes != nil {
		v = string(notes)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE meetings SET extraction_state = ?, extraction_notes = COALESCE(?, extraction_notes), updated_at = ? WHERE id = ?`,
		state, v, formatTime(s.now()), id)
	if err != nil {
		return fmt.Errorf("set extraction: %w", err)
	}
	return nil
}

// DeleteMeeting removes the meeting with its items and candidates. Evidence
// already approved from it stays: it belongs to the member.
func (s *SQLiteStore) DeleteMeeting(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM evidence_candidates WHERE source_kind = 'meeting' AND source_id = ?`, id); err != nil {
			return fmt.Errorf("delete candidates: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM state_candidates WHERE source_kind = 'meeting' AND source_id = ?`, id); err != nil {
			return fmt.Errorf("delete state candidates: %w", err)
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM meetings WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("delete meeting: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListMeetingItems returns the prepared questions/tasks (stage 2 fills them).
func (s *SQLiteStore) ListMeetingItems(ctx context.Context, meetingID string) ([]MeetingItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.scenario_id, i.position, sc.kind, sc.axis_key, sc.text, i.reason, i.picked_by, i.outcome, i.answer_note
		FROM meeting_items i JOIN scenarios sc ON sc.id = i.scenario_id WHERE i.meeting_id = ? ORDER BY i.position`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("list meeting items: %w", err)
	}
	defer rows.Close()
	out := []MeetingItem{}
	for rows.Next() {
		var it MeetingItem
		if err := rows.Scan(&it.ScenarioID, &it.Position, &it.Kind, &it.AxisKey, &it.Text, &it.Reason, &it.PickedBy, &it.Outcome, &it.AnswerNote); err != nil {
			return nil, fmt.Errorf("scan meeting item: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// meetingOutcomes are the meeting_items.outcome values.
var meetingOutcomes = map[string]bool{"asked": true, "not_asked": true, "declined": true, "observed": true, "not_observed": true}

// ItemPatch changes a prepared item's outcome and/or answer note; nil keeps
// the value and "" clears it.
type ItemPatch struct {
	Outcome    *string
	AnswerNote *string
}

// UpdateMeetingItem records 물었음/못 물음/답하기 싫어함 (observed for D tasks)
// and the one-line answer note.
func (s *SQLiteStore) UpdateMeetingItem(ctx context.Context, meetingID, scenarioID string, p ItemPatch) error {
	if p.Outcome != nil && *p.Outcome != "" && !meetingOutcomes[*p.Outcome] {
		return invalid("meeting.bad_outcome")
	}
	sets, args := []string{}, []any{}
	if p.Outcome != nil {
		sets, args = append(sets, "outcome = ?"), append(args, nullIfEmpty(*p.Outcome))
	}
	if p.AnswerNote != nil {
		sets, args = append(sets, "answer_note = ?"), append(args, nullIfEmpty(*p.AnswerNote))
	}
	if len(sets) == 0 {
		return invalid("meeting.nothing_to_change")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE meeting_items SET `+strings.Join(sets, ", ")+` WHERE meeting_id = ? AND scenario_id = ?`,
		append(args, meetingID, scenarioID)...)
	if err != nil {
		return fmt.Errorf("update meeting item: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// ActiveHypotheses returns the member's active hypotheses (extraction input).
func (s *SQLiteStore) ActiveHypotheses(ctx context.Context, memberID string) ([]Hypothesis, error) {
	return listHypotheses(ctx, s.db, memberID)
}

// SituationTags are the situations already used in the member's evidence and
// hypotheses (situation_tags: 사용자가 고른 상황 태그).
func (s *SQLiteStore) SituationTags(ctx context.Context, memberID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT situation FROM evidence WHERE member_id = ? AND situation IS NOT NULL AND excluded_at IS NULL
		UNION SELECT situation FROM hypotheses WHERE member_id = ? AND situation IS NOT NULL AND status = 'active' ORDER BY 1`, memberID, memberID)
	if err != nil {
		return nil, fmt.Errorf("list situations: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("scan situation: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
