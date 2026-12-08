package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/signals"
)

// AxisWeightRow is one axis_weights row (member_id NULL = 전체).
type AxisWeightRow struct {
	AxisKey      string                    `json:"axisKey"`
	MemberID     *string                   `json:"memberId"`
	MemberName   *string                   `json:"memberName"`
	Importance   *float64                  `json:"importance"`
	GradeWeights map[persona.Grade]float64 `json:"gradeWeights"`
	UpdatedAt    string                    `json:"updatedAt"`
}

// WeightSettings is the 축 가중치 screen: the defaults, the rows and the
// state recency days.
type WeightSettings struct {
	DefaultGradeWeights map[persona.Grade]float64 `json:"defaultGradeWeights"`
	Rows                []AxisWeightRow           `json:"rows"`
	StateRecencyDays    int                       `json:"stateRecencyDays"`
}

// [제안값] bounds of 상태 최근성 (default 21일).
const (
	MinStateRecencyDays = 7
	MaxStateRecencyDays = 90
)

// channelSeed is migration 001's row: "소통 채널은 G4 무게 0.8".
var channelSeed = map[persona.Grade]float64{persona.G4: 0.8}

// WeightSettings reads the screen content.
func (s *SQLiteStore) WeightSettings(ctx context.Context) (WeightSettings, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT w.axis_key, w.member_id, m.display_name, w.importance, w.grade_weights, w.updated_at
		FROM axis_weights w LEFT JOIN members m ON m.id = w.member_id
		LEFT JOIN axes a ON a.key = w.axis_key ORDER BY w.member_id IS NOT NULL, m.display_name, a.sort`)
	if err != nil {
		return WeightSettings{}, fmt.Errorf("list axis weights: %w", err)
	}
	defer rows.Close()
	out := WeightSettings{DefaultGradeWeights: persona.DefaultGradeWeights(), Rows: []AxisWeightRow{}}
	for rows.Next() {
		r, err := scanWeightRow(rows)
		if err != nil {
			return WeightSettings{}, err
		}
		out.Rows = append(out.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return WeightSettings{}, err
	}
	out.StateRecencyDays, err = s.StateRecencyDays(ctx)
	return out, err
}

func scanWeightRow(row rowScanner) (AxisWeightRow, error) {
	var r AxisWeightRow
	var grades sql.NullString
	if err := row.Scan(&r.AxisKey, &r.MemberID, &r.MemberName, &r.Importance, &grades, &r.UpdatedAt); err != nil {
		return r, fmt.Errorf("scan axis weight: %w", err)
	}
	if grades.Valid && grades.String != "" {
		if err := json.Unmarshal([]byte(grades.String), &r.GradeWeights); err != nil {
			return r, fmt.Errorf("axis weight %s: %w", r.AxisKey, err)
		}
	}
	return r, nil
}

// SetAxisWeight writes one row (memberID "" = 전체) and logs it. Only trait
// axes have importance and grade weights.
func (s *SQLiteStore) SetAxisWeight(ctx context.Context, axisKey, memberID string, w persona.AxisWeight, reason string) (WeightSettings, error) {
	if err := needReason(reason); err != nil {
		return WeightSettings{}, err
	}
	if err := w.Validate(); err != nil {
		var e *i18n.Error
		if errors.As(err, &e) {
			return WeightSettings{}, &InvalidError{Msg: e.Msg}
		}
		return WeightSettings{}, err
	}
	if w.Importance == nil && len(w.GradeWeights) == 0 {
		return WeightSettings{}, invalid("settings.nothing_to_change")
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := traitAxis(ctx, tx, axisKey); err != nil {
			return err
		}
		if memberID != "" {
			if err := memberExists(ctx, tx, memberID); err != nil {
				return err
			}
		}
		before, err := weightRow(ctx, tx, axisKey, memberID)
		if err != nil {
			return err
		}
		if err := s.writeWeight(ctx, tx, axisKey, memberID, w); err != nil {
			return err
		}
		return s.logTuning(ctx, tx, weightTarget(axisKey, memberID), before, w, reason)
	})
	if err != nil {
		return WeightSettings{}, err
	}
	return s.WeightSettings(ctx)
}

func weightRow(ctx context.Context, q queryer, axisKey, memberID string) (*AxisWeightRow, error) {
	r, err := scanWeightRow(q.QueryRowContext(ctx, `SELECT w.axis_key, w.member_id, NULL, w.importance, w.grade_weights, w.updated_at
		FROM axis_weights w WHERE w.axis_key = ? AND w.member_id IS ?`, axisKey, nullIfEmpty(memberID)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// writeWeight replaces the row (member_id NULL rows are distinct in SQLite's
// primary key, so delete then insert).
func (s *SQLiteStore) writeWeight(ctx context.Context, q queryer, axisKey, memberID string, w persona.AxisWeight) error {
	var grades any
	if len(w.GradeWeights) > 0 {
		raw, err := json.Marshal(w.GradeWeights)
		if err != nil {
			return fmt.Errorf("grade weights: %w", err)
		}
		grades = string(raw)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM axis_weights WHERE axis_key = ? AND member_id IS ?`, axisKey, nullIfEmpty(memberID)); err != nil {
		return fmt.Errorf("replace axis weight: %w", err)
	}
	_, err := q.ExecContext(ctx, `INSERT INTO axis_weights (axis_key, member_id, importance, grade_weights, updated_at) VALUES (?, ?, ?, ?, ?)`,
		axisKey, nullIfEmpty(memberID), w.Importance, grades, formatTime(s.now()))
	return wrapErr("write axis weight", err)
}

func weightTarget(axisKey, memberID string) string {
	if memberID == "" {
		return "axis_weights:" + axisKey
	}
	return "axis_weights:" + axisKey + ":" + memberID
}

// DeleteAxisWeight removes one row (that axis back to the default).
func (s *SQLiteStore) DeleteAxisWeight(ctx context.Context, axisKey, memberID, reason string) (WeightSettings, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		before, err := weightRow(ctx, tx, axisKey, memberID)
		if err != nil {
			return err
		}
		if before == nil {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM axis_weights WHERE axis_key = ? AND member_id IS ?`, axisKey, nullIfEmpty(memberID)); err != nil {
			return fmt.Errorf("delete axis weight: %w", err)
		}
		return s.logTuning(ctx, tx, weightTarget(axisKey, memberID), before, nil, reason)
	})
	if err != nil {
		return WeightSettings{}, err
	}
	return s.WeightSettings(ctx)
}

// ResetAxisWeights is "기본값으로": every row goes, the channel seed comes
// back, and the state recency returns to 21 days.
func (s *SQLiteStore) ResetAxisWeights(ctx context.Context, reason string) (WeightSettings, error) {
	before, err := s.WeightSettings(ctx)
	if err != nil {
		return WeightSettings{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM axis_weights`); err != nil {
			return fmt.Errorf("reset axis weights: %w", err)
		}
		if err := s.writeWeight(ctx, tx, "channel", "", persona.AxisWeight{GradeWeights: channelSeed}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, SettingStateRecencyDays); err != nil {
			return fmt.Errorf("reset state recency: %w", err)
		}
		return s.logTuning(ctx, tx, "axis_weights:reset", before, nil, reason)
	})
	if err != nil {
		return WeightSettings{}, err
	}
	return s.WeightSettings(ctx)
}

// StateRecencyDays reads 상태 최근성 (default 21).
func (s *SQLiteStore) StateRecencyDays(ctx context.Context) (int, error) {
	v, ok, err := getSetting(ctx, s.db, SettingStateRecencyDays)
	if err != nil || !ok {
		return signals.DefaultStateRecencyDays, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < MinStateRecencyDays || n > MaxStateRecencyDays {
		return 0, fmt.Errorf("setting %s: bad value %q", SettingStateRecencyDays, v)
	}
	return n, nil
}

// SetStateRecencyDays changes 상태 최근성 and logs it.
func (s *SQLiteStore) SetStateRecencyDays(ctx context.Context, days int, reason string) (WeightSettings, error) {
	if err := needReason(reason); err != nil {
		return WeightSettings{}, err
	}
	if days < MinStateRecencyDays || days > MaxStateRecencyDays {
		return WeightSettings{}, invalid("settings.bad_state_recency", i18n.P("min", MinStateRecencyDays), i18n.P("max", MaxStateRecencyDays))
	}
	before, err := s.StateRecencyDays(ctx)
	if err != nil {
		return WeightSettings{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := putSetting(ctx, tx, SettingStateRecencyDays, strconv.Itoa(days)); err != nil {
			return err
		}
		return s.logTuning(ctx, tx, SettingStateRecencyDays, before, days, reason)
	})
	if err != nil {
		return WeightSettings{}, err
	}
	return s.WeightSettings(ctx)
}
