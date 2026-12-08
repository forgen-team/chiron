package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
)

// StateCheck is one state_checks row. Fixing a check adds
// a new row with SupersedesID; the original stays as history.
type StateCheck struct {
	ID             string  `json:"id"`
	MemberID       string  `json:"memberId"`
	AxisKey        string  `json:"axisKey"`
	ObservedAt     string  `json:"observedAt"`
	Level          *int    `json:"level"` // nil = '모름'
	BasisNote      string  `json:"basisNote"`
	BasisMode      string  `json:"basisMode"`
	SourceKind     string  `json:"sourceKind"`
	SourceID       *string `json:"sourceId"`
	CandidateID    *string `json:"candidateId"`
	SupersedesID   *string `json:"supersedesId"`
	OverrideReason *string `json:"overrideReason"`
	ExcludedAt     *string `json:"excludedAt"`
	ExcludeReason  *string `json:"excludeReason"`
	CreatedAt      string  `json:"createdAt"`
}

// NewStateCheck is one check the user entered. SourceKind is
// meeting|observation|manual; candidate rows come only from
// ConfirmStateCandidate.
type NewStateCheck struct {
	AxisKey    string
	ObservedAt string
	Level      *int
	BasisNote  string
	BasisMode  string
	SourceKind string
	SourceID   *string
}

// StateCheckEdit is an override: the new value, note and mode (observed day
// optional — the original's day by default).
type StateCheckEdit struct {
	ObservedAt *string
	Level      *int
	BasisNote  string
	BasisMode  string
	Reason     string
}

const stateCheckColumns = `id, member_id, axis_key, observed_at, level, basis_note, basis_mode, source_kind, source_id,
	candidate_id, supersedes_id, override_reason, excluded_at, exclude_reason, created_at`

func scanStateCheck(row rowScanner) (StateCheck, error) {
	var c StateCheck
	err := row.Scan(&c.ID, &c.MemberID, &c.AxisKey, &c.ObservedAt, &c.Level, &c.BasisNote, &c.BasisMode, &c.SourceKind, &c.SourceID,
		&c.CandidateID, &c.SupersedesID, &c.OverrideReason, &c.ExcludedAt, &c.ExcludeReason, &c.CreatedAt)
	return c, err
}

var userStateSources = map[string]bool{"meeting": true, "observation": true, "manual": true}

func validStateValue(level *int, note, mode string) error {
	switch {
	case level != nil && (*level < 1 || *level > 5):
		return invalid("state.bad_level")
	case strings.TrimSpace(note) == "":
		return invalid("state.basis_required")
	case mode != string(signals.ModeSaid) && mode != string(signals.ModeDid):
		return invalid("state.mode_required")
	}
	return nil
}

// stateAxisExists checks that key is a state axis (kind = state).
func stateAxisExists(ctx context.Context, q queryer, key string) error {
	var kind string
	err := q.QueryRowContext(ctx, `SELECT kind FROM axes WHERE key = ?`, key).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && kind != AxisState) {
		return invalid("state.not_state_axis", i18n.P("axis", key))
	}
	if err != nil {
		return fmt.Errorf("check axis: %w", err)
	}
	return nil
}

// CreateStateChecks stores one or more checks of a member in one
// transaction (the meeting record saves up to four at once).
func (s *SQLiteStore) CreateStateChecks(ctx context.Context, memberID string, in []NewStateCheck) ([]StateCheck, error) {
	if len(in) == 0 {
		return nil, invalid("state.axis_required")
	}
	ids := make([]string, 0, len(in))
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, memberID); err != nil {
			return err
		}
		for _, c := range in {
			id, err := s.insertUserCheck(ctx, tx, memberID, c)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.stateChecksByID(ctx, ids)
}

func (s *SQLiteStore) insertUserCheck(ctx context.Context, tx *sql.Tx, memberID string, c NewStateCheck) (string, error) {
	if !userStateSources[c.SourceKind] {
		return "", invalid("state.bad_source")
	}
	if err := validStateValue(c.Level, c.BasisNote, c.BasisMode); err != nil {
		return "", err
	}
	if err := stateAxisExists(ctx, tx, c.AxisKey); err != nil {
		return "", err
	}
	if c.SourceKind == "meeting" {
		if c.SourceID == nil {
			return "", invalid("state.meeting_id_required")
		}
		if err := meetingOfMember(ctx, tx, *c.SourceID, memberID); err != nil {
			return "", err
		}
	}
	row := stateRow{memberID: memberID, axis: c.AxisKey, observedAt: c.ObservedAt, level: c.Level, note: c.BasisNote,
		mode: c.BasisMode, sourceKind: c.SourceKind, sourceID: c.SourceID}
	return s.insertStateRow(ctx, tx, row)
}

func meetingOfMember(ctx context.Context, q queryer, meetingID, memberID string) error {
	var owner string
	err := q.QueryRowContext(ctx, `SELECT member_id FROM meetings WHERE id = ?`, meetingID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != memberID) {
		return invalid("state.not_their_meeting")
	}
	if err != nil {
		return fmt.Errorf("check meeting: %w", err)
	}
	return nil
}

// stateRow is everything one insert needs.
type stateRow struct {
	memberID, axis, observedAt, note, mode, sourceKind string
	level                                              *int
	sourceID, candidateID, supersedes, reason          *string
}

func (s *SQLiteStore) insertStateRow(ctx context.Context, tx *sql.Tx, r stateRow) (string, error) {
	now := s.now()
	id := NewID(now)
	_, err := tx.ExecContext(ctx, `INSERT INTO state_checks (`+stateCheckColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, ?)`,
		id, r.memberID, r.axis, r.observedAt, r.level, strings.TrimSpace(r.note), r.mode, r.sourceKind, r.sourceID,
		r.candidateID, r.supersedes, r.reason, formatTime(now))
	if err != nil {
		return "", fmt.Errorf("insert state check: %w", err)
	}
	return id, nil
}

func (s *SQLiteStore) stateChecksByID(ctx context.Context, ids []string) ([]StateCheck, error) {
	out := make([]StateCheck, 0, len(ids))
	for _, id := range ids {
		c, err := s.GetStateCheck(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// GetStateCheck returns one row.
func (s *SQLiteStore) GetStateCheck(ctx context.Context, id string) (StateCheck, error) {
	return getStateCheck(ctx, s.db, id)
}

func getStateCheck(ctx context.Context, q queryer, id string) (StateCheck, error) {
	c, err := scanStateCheck(q.QueryRowContext(ctx, `SELECT `+stateCheckColumns+` FROM state_checks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return StateCheck{}, ErrNotFound
	}
	if err != nil {
		return StateCheck{}, fmt.Errorf("get state check: %w", err)
	}
	return c, nil
}

// ListStateChecks returns every row of the member — history included —
// newest observed first.
func (s *SQLiteStore) ListStateChecks(ctx context.Context, memberID string) ([]StateCheck, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return nil, err
	}
	return listStateChecks(ctx, s.db, `WHERE member_id = ?`, memberID)
}

func listStateChecks(ctx context.Context, q queryer, where string, args ...any) ([]StateCheck, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+stateCheckColumns+` FROM state_checks `+where+
		` ORDER BY observed_at DESC, created_at DESC, rowid DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("list state checks: %w", err)
	}
	defer rows.Close()
	out := []StateCheck{}
	for rows.Next() {
		c, err := scanStateCheck(rows)
		if err != nil {
			return nil, fmt.Errorf("scan state check: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// OverrideStateCheck fixes a check: a new row supersedes it, with a reason.
// Only the latest row of a chain can be fixed, and not while excluded.
func (s *SQLiteStore) OverrideStateCheck(ctx context.Context, id string, e StateCheckEdit) (StateCheck, error) {
	if strings.TrimSpace(e.Reason) == "" {
		return StateCheck{}, invalid("state.edit_reason_required")
	}
	if err := validStateValue(e.Level, e.BasisNote, e.BasisMode); err != nil {
		return StateCheck{}, err
	}
	var newID string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		orig, err := overridable(ctx, tx, id)
		if err != nil {
			return err
		}
		observed := orig.ObservedAt
		if e.ObservedAt != nil {
			observed = *e.ObservedAt
		}
		reason := strings.TrimSpace(e.Reason)
		newID, err = s.insertStateRow(ctx, tx, stateRow{memberID: orig.MemberID, axis: orig.AxisKey, observedAt: observed,
			level: e.Level, note: e.BasisNote, mode: e.BasisMode, sourceKind: orig.SourceKind, sourceID: orig.SourceID,
			candidateID: orig.CandidateID, supersedes: &orig.ID, reason: &reason})
		return err
	})
	if err != nil {
		return StateCheck{}, err
	}
	return s.GetStateCheck(ctx, newID)
}

func overridable(ctx context.Context, q queryer, id string) (StateCheck, error) {
	orig, err := getStateCheck(ctx, q, id)
	if err != nil {
		return StateCheck{}, err
	}
	if orig.ExcludedAt != nil {
		return StateCheck{}, invalid("state.excluded")
	}
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM state_checks WHERE supersedes_id = ?`, id).Scan(&n); err != nil {
		return StateCheck{}, fmt.Errorf("check override chain: %w", err)
	}
	if n > 0 {
		return StateCheck{}, invalid("state.already_edited")
	}
	return orig, nil
}

// SetStateCheckExcluded excludes a check with a reason, or restores it.
func (s *SQLiteStore) SetStateCheckExcluded(ctx context.Context, id string, excluded bool, reason string) (StateCheck, error) {
	var res sql.Result
	var err error
	if excluded {
		if strings.TrimSpace(reason) == "" {
			return StateCheck{}, invalid("state.exclude_reason_required")
		}
		res, err = s.db.ExecContext(ctx, `UPDATE state_checks SET excluded_at = ?, exclude_reason = ? WHERE id = ?`,
			formatTime(s.now()), strings.TrimSpace(reason), id)
	} else {
		res, err = s.db.ExecContext(ctx, `UPDATE state_checks SET excluded_at = NULL, exclude_reason = NULL WHERE id = ?`, id)
	}
	if err != nil {
		return StateCheck{}, fmt.Errorf("exclude state check: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return StateCheck{}, ErrNotFound
	}
	return s.GetStateCheck(ctx, id)
}

// SignalChecks converts stored rows for internal/signals. Every row is a
// value the user chose; candidates never reach this table unconfirmed.
func SignalChecks(rows []StateCheck) ([]signals.StateCheck, error) {
	out := make([]signals.StateCheck, 0, len(rows))
	for _, r := range rows {
		c, err := signalCheck(r)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func signalCheck(r StateCheck) (signals.StateCheck, error) {
	observed, err := parseStateTime(r.ObservedAt)
	if err != nil {
		return signals.StateCheck{}, err
	}
	created, err := parseStateTime(r.CreatedAt)
	if err != nil {
		return signals.StateCheck{}, err
	}
	rec := signals.StateCheckRecord{ID: r.ID, MemberID: r.MemberID, Axis: signals.StateAxis(r.AxisKey), ObservedAt: observed,
		BasisNote: r.BasisNote, BasisMode: signals.Mode(r.BasisMode), CandidateID: deref(r.CandidateID),
		SupersedesID: deref(r.SupersedesID), OverrideReason: deref(r.OverrideReason), Excluded: r.ExcludedAt != nil, CreatedAt: created}
	if r.Level != nil {
		rec.Level = signals.Level(*r.Level)
	}
	return signals.NewStateCheck(rec)
}

// parseStateTime reads the stored layout (or a bare date) as UTC, with an error.
func parseStateTime(s string) (time.Time, error) {
	for _, layout := range []string{TimeLayout, "2006-01-02", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("bad stored time %q", s)
}

// dayStart is the UTC midnight of t (days are stored as UTC midnights).
func dayStart(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
