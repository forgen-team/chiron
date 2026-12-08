package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
)

// Scenario is one scenarios row: a question-bank item (MemberID
// nil) or a question the user wrote for one member.
type Scenario struct {
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	AxisKey          string  `json:"axisKey"`
	AxisLabel        string  `json:"axisLabel"`
	Text             string  `json:"text"`
	TargetsSituation *string `json:"targetsSituation"`
	Source           string  `json:"source"`
	MemberID         *string `json:"memberId"`
	Enabled          bool    `json:"enabled"`
	CreatedAt        string  `json:"createdAt"`
}

// NewScenario is a validated hand-written question or observation task.
type NewScenario struct {
	AxisKey string
	Kind    string
	Text    string
}

// Sources written by the user (scenarios.source is the 출처 표기): message
// keys, saved as their text in i18n.Lang() when the item is made.
const (
	sourceUserBankKey   = "screen.source.user_bank"
	sourceUserMemberKey = "screen.source.user_member"
)

// ValidKind reports a scenarios.kind value.
func ValidKind(k string) bool {
	switch persona.ScenarioKind(k) {
	case persona.KindPref, persona.KindPast, persona.KindSituation, persona.KindObserve:
		return true
	}
	return false
}

const scenarioColumns = `s.id, s.kind, s.axis_key, a.label, s.text, s.targets_situation, s.source, s.member_id, s.enabled, s.created_at`

func scanScenario(row rowScanner) (Scenario, error) {
	var sc Scenario
	err := row.Scan(&sc.ID, &sc.Kind, &sc.AxisKey, &sc.AxisLabel, &sc.Text, &sc.TargetsSituation, &sc.Source, &sc.MemberID, &sc.Enabled, &sc.CreatedAt)
	return sc, err
}

// bankOrder is axis order, then kind, then seed order (created_at, id).
const bankOrder = ` ORDER BY a.sort, s.kind, s.created_at, s.id`

func listScenarios(ctx context.Context, q queryer, where string, args ...any) ([]Scenario, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+scenarioColumns+` FROM scenarios s JOIN axes a ON a.key = s.axis_key `+where+bankOrder, args...)
	if err != nil {
		return nil, fmt.Errorf("list scenarios: %w", err)
	}
	defer rows.Close()
	out := []Scenario{}
	for rows.Next() {
		sc, err := scanScenario(rows)
		if err != nil {
			return nil, fmt.Errorf("scan scenario: %w", err)
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// ListBank returns the question bank (enabled and disabled), optionally one axis.
func (s *SQLiteStore) ListBank(ctx context.Context, axisKey string) ([]Scenario, error) {
	if axisKey == "" {
		return listScenarios(ctx, s.db, `WHERE s.member_id IS NULL AND s.bank_id IS NULL`)
	}
	return listScenarios(ctx, s.db, `WHERE s.member_id IS NULL AND s.bank_id IS NULL AND s.axis_key = ?`, axisKey)
}

func getScenario(ctx context.Context, q queryer, id string) (Scenario, error) {
	all, err := listScenarios(ctx, q, `WHERE s.id = ?`, id)
	if err != nil {
		return Scenario{}, err
	}
	if len(all) == 0 {
		return Scenario{}, ErrNotFound
	}
	return all[0], nil
}

// AddBankScenario adds a hand-written item to the bank (설정 › 질문 은행 › 직접 추가).
func (s *SQLiteStore) AddBankScenario(ctx context.Context, in NewScenario) (Scenario, error) {
	var id string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = s.insertScenario(ctx, tx, in, i18n.T(sourceUserBankKey), nil)
		return err
	})
	if err != nil {
		return Scenario{}, err
	}
	return getScenario(ctx, s.db, id)
}

func (s *SQLiteStore) insertScenario(ctx context.Context, tx *sql.Tx, in NewScenario, source string, memberID *string) (string, error) {
	if err := traitAxis(ctx, tx, in.AxisKey); err != nil {
		return "", err
	}
	if !ValidKind(in.Kind) {
		return "", invalid("scenario.bad_kind")
	}
	now := s.now()
	id := NewID(now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO scenarios (id, kind, axis_key, text, source, member_id, enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?)`, id, in.Kind, in.AxisKey, in.Text, source, memberID, formatTime(now)); err != nil {
		return "", fmt.Errorf("insert scenario: %w", err)
	}
	return id, nil
}

// SetScenarioEnabled turns a bank item off or back on. A turned-off item is
// never picked again; preps that already hold it keep it (the user chose it then).
func (s *SQLiteStore) SetScenarioEnabled(ctx context.Context, id string, enabled bool) (Scenario, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE scenarios SET enabled = ? WHERE id = ? AND member_id IS NULL AND bank_id IS NULL`, enabled, id)
	if err != nil {
		return Scenario{}, fmt.Errorf("update scenario: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return Scenario{}, fmt.Errorf("update scenario: %w", err)
	} else if n == 0 {
		return Scenario{}, ErrNotFound
	}
	return getScenario(ctx, s.db, id)
}

// enabledBank is the engine's candidate list (bank order). Member-written
// questions are never picked by the engine. [추정] 사용자가 한 팀원에게 쓴 질문을
// 엔진이 다른 때 다시 고르면 '엔진 추천 vs 직접 고른 질문' 수율 비교(D3)가 섞인다.
func enabledBank(ctx context.Context, q queryer) ([]persona.Scenario, error) {
	rows, err := listScenarios(ctx, q, `WHERE s.member_id IS NULL AND s.bank_id IS NULL AND s.enabled = 1 AND a.kind = 'trait'`)
	if err != nil {
		return nil, err
	}
	out := make([]persona.Scenario, 0, len(rows))
	for _, r := range rows {
		out = append(out, persona.Scenario{ID: r.ID, AxisKey: r.AxisKey, Kind: persona.ScenarioKind(r.Kind), TargetsSituation: deref(r.TargetsSituation)})
	}
	return out, nil
}

// pickableScenario checks a scenario the user picks for a member's prep: an
// enabled bank item or that member's own question.
func pickableScenario(ctx context.Context, q queryer, memberID, id string) (Scenario, error) {
	sc, err := getScenario(ctx, q, id)
	if errors.Is(err, ErrNotFound) {
		return Scenario{}, invalid("scenario.not_found_id", i18n.P("id", id))
	}
	if err != nil {
		return Scenario{}, err
	}
	if sc.MemberID != nil && *sc.MemberID != memberID {
		return Scenario{}, invalid("scenario.other_member")
	}
	if sc.MemberID == nil && !sc.Enabled {
		return Scenario{}, invalid("scenario.disabled")
	}
	return sc, nil
}
