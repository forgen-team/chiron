package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/i18n"
)

// Axis is one row of the axes table.
type Axis struct {
	Key          string  `json:"key"`
	Kind         string  `json:"kind"`
	Label        string  `json:"label"`
	Description  string  `json:"description"`
	ScaleLow     *string `json:"scaleLow"`
	ScaleHigh    *string `json:"scaleHigh"`
	BadDirection *string `json:"badDirection"`
	Sensitive    bool    `json:"sensitive"`
	Sort         int     `json:"sort"`
}

// Axis kinds.
const (
	AxisTrait = "trait"
	AxisState = "state"
)

// Hypothesis is a sentence about how a member tends to act (no labels, no score).
type Hypothesis struct {
	ID        string  `json:"id"`
	MemberID  string  `json:"memberId"`
	AxisKey   string  `json:"axisKey"`
	Statement string  `json:"statement"`
	Situation *string `json:"situation"`
	Status    string  `json:"status"`
	// Origin is where the hypothesis came from (010): evidence | judgment(내 판단).
	// A judgment is a hypothesis to check, never evidence itself.
	Origin string `json:"origin"`
	// Polarity (015): strength(강점) | caution(주의할 점 — 관찰된 행동으로만).
	Polarity string `json:"polarity"`
	// Judging: the statement is a sentence today's extraction rules would clear
	// (성격·감정 단정 등). Kept, not deleted; screens mark it "단정 문장 — 근거 다시 확인".
	Judging   bool   `json:"judging"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// Hypothesis origins (hypotheses.origin, migration 010).
const (
	OriginEvidence = "evidence"
	OriginJudgment = "judgment"
)

// Polarities (evidence.polarity, hypotheses.polarity, migration 015 —
// 2026-11-27 "행동 근거로만"): 성향 축마다 강점과 주의할 점(약점·위험)을 둘 다
// 근거로 남긴다. 주의할 점도 관찰된 말·행동 + 근거 등급으로만 쓴다.
const (
	PolarityStrength = "strength"
	PolarityCaution  = "caution"
)

// ValidPolarity reports a known polarity value.
func ValidPolarity(p string) bool { return p == PolarityStrength || p == PolarityCaution }

// evidence.explanation_check (021).
const (
	ExplanationPending   = "pending"
	ExplanationConfirmed = "confirmed"
)

// CountsAsCaution: 주의할 점 개수에 드는 근거 — 해명이 붙어 확인을 기다리는 것은 빼고 센다.
func (e Evidence) CountsAsCaution() bool {
	return polarityOr(e.Polarity) == PolarityCaution && !e.ExplanationPendingCheck()
}

// ExplanationPendingCheck: '사정 있음 — 확인 필요'.
func (e Evidence) ExplanationPendingCheck() bool {
	return e.ExplanationCheck != nil && *e.ExplanationCheck == ExplanationPending
}

// explanationCheck is the column value a new evidence row gets.
func explanationCheck(in NewEvidence, polarity string) any {
	if in.Explained && polarity == PolarityCaution {
		return ExplanationPending
	}
	return nil
}

// cautionCountSQL is the SQL form of Evidence.CountsAsCaution (alias e).
const cautionCountSQL = `e.polarity = 'caution' AND COALESCE(e.explanation_check, '') <> 'pending'`

// polarityOr returns p, or strength when it is empty (older callers).
func polarityOr(p string) string {
	if p == "" {
		return PolarityStrength
	}
	return p
}

// EvidenceLink is a hypothesis_evidence row seen from the evidence.
type EvidenceLink struct {
	HypothesisID string `json:"hypothesisId"`
	Stance       string `json:"stance"`
}

// Evidence is one approved piece of evidence (evidence).
type Evidence struct {
	ID         string  `json:"id"`
	MemberID   string  `json:"memberId"`
	AxisKey    string  `json:"axisKey"`
	SourceKind string  `json:"sourceKind"`
	SourceID   *string `json:"sourceId"`
	ObservedAt string  `json:"observedAt"`
	Mode       string  `json:"mode"`
	Grade      string  `json:"grade"`
	Quote      string  `json:"quote"`
	Situation  *string `json:"situation"`
	Behavior   *string `json:"behavior"`
	Polarity   string  `json:"polarity"`
	// ExplanationCheck: 해명이 붙은 주의할 점(021). ExplanationPending 이면 '사정 있음 — 확인 필요'로
	// 주의할 점 개수에 들지 않고, 팀장이 올리면 ExplanationConfirmed. 해명이 없으면 nil.
	ExplanationCheck *string `json:"explanationCheck"`
	// Judging: the behaviour line is a judging sentence by today's rules (화면 표시만).
	Judging       bool    `json:"judging"`
	ExcludedAt    *string `json:"excludedAt"`
	ExcludeReason *string `json:"excludeReason"`
	// AutoAt: 자동 수집(슬랙) 후보가 승인 없이 근거가 된 때(028). nil = 팀장이 승인·작성한 확정 근거.
	AutoAt    *string        `json:"autoAt"`
	CreatedAt string         `json:"createdAt"`
	Links     []EvidenceLink `json:"links"`
}

// NewHypothesis is a hypothesis sentence the user confirmed.
type NewHypothesis struct {
	Statement string
	Situation *string
	// Origin: "" or OriginEvidence, or OriginJudgment for 내 판단.
	Origin string
	// Polarity: "" (= strength) | PolarityStrength | PolarityCaution.
	Polarity string
}

// NewEvidence is a validated manual evidence entry. Links point at existing
// hypotheses of the same member and axis; NewHypothesis (optional) is created
// in the same transaction and linked with NewHypothesisStance.
type NewEvidence struct {
	MemberID   string
	AxisKey    string
	SourceKind string
	ObservedAt string
	Mode       string
	Grade      string
	Quote      string
	Situation  *string
	Behavior   *string
	Polarity   string // "" = strength
	// Explained: 기록에 본인 해명이 함께 적힌 주의할 점 — ExplanationPending 으로 저장한다(강점이면 무시).
	Explained           bool
	Links               []EvidenceLink
	NewHypothesis       *NewHypothesis
	NewHypothesisStance string
}

const axisColumns = `key, kind, label, description, scale_low, scale_high, bad_direction, sensitive, sort`

func scanAxis(row rowScanner) (Axis, error) {
	var a Axis
	err := row.Scan(&a.Key, &a.Kind, &a.Label, &a.Description, &a.ScaleLow, &a.ScaleHigh, &a.BadDirection, &a.Sensitive, &a.Sort)
	return a, err
}

// ListAxes returns every axis in display order.
func (s *SQLiteStore) ListAxes(ctx context.Context) ([]Axis, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+axisColumns+` FROM axes ORDER BY sort, key`)
	if err != nil {
		return nil, fmt.Errorf("list axes: %w", err)
	}
	defer rows.Close()
	axes := []Axis{}
	for rows.Next() {
		a, err := scanAxis(rows)
		if err != nil {
			return nil, fmt.Errorf("scan axis: %w", err)
		}
		axes = append(axes, a)
	}
	return axes, rows.Err()
}

// traitAxis checks that key is a trait axis (evidence and hypotheses belong to
// trait axes only; state axes use state_checks —).
func traitAxis(ctx context.Context, q queryer, key string) error {
	a, err := scanAxis(q.QueryRowContext(ctx, `SELECT `+axisColumns+` FROM axes WHERE key = ?`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return invalid("evidence.unknown_axis", i18n.P("axis", key))
	}
	if err != nil {
		return fmt.Errorf("get axis: %w", err)
	}
	if a.Kind != AxisTrait {
		return invalid("evidence.state_axis", i18n.P("axis", a.Label))
	}
	return nil
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func memberExists(ctx context.Context, q queryer, id string) error {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM members WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("check member: %w", err)
	}
	return nil
}

// AddHypothesis creates an active hypothesis on a trait axis.
func (s *SQLiteStore) AddHypothesis(ctx context.Context, memberID, axisKey string, in NewHypothesis) (Hypothesis, error) {
	return s.AddHypothesisWithEvidence(ctx, memberID, axisKey, in, nil)
}

// AddHypothesisWithEvidence creates a hypothesis and links the given evidence
// to it as support, in one transaction ("가설 세우기" on an axis that has
// evidence but no hypothesis). Each evidence must be the member's,
// on the same axis and not excluded.
func (s *SQLiteStore) AddHypothesisWithEvidence(ctx context.Context, memberID, axisKey string, in NewHypothesis, evidenceIDs []string) (Hypothesis, error) {
	var h Hypothesis
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, memberID); err != nil {
			return err
		}
		if err := traitAxis(ctx, tx, axisKey); err != nil {
			return err
		}
		if err := supportableEvidence(ctx, tx, memberID, axisKey, evidenceIDs); err != nil {
			return err
		}
		var err error
		h, err = s.insertHypothesis(ctx, tx, memberID, axisKey, in)
		if err != nil {
			return err
		}
		for _, id := range evidenceIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO hypothesis_evidence (hypothesis_id, evidence_id, stance) VALUES (?, ?, 'support')`, h.ID, id); err != nil {
				return fmt.Errorf("link evidence: %w", err)
			}
		}
		return s.refreshAxisCache(ctx, tx, memberID, axisKey)
	})
	return h, err
}

// supportableEvidence checks the evidence a new hypothesis is built from.
func supportableEvidence(ctx context.Context, tx *sql.Tx, memberID, axisKey string, ids []string) error {
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return invalid("evidence.chosen_twice")
		}
		seen[id] = true
		var owner, axis string
		var excluded sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT member_id, axis_key, excluded_at FROM evidence WHERE id = ?`, id).Scan(&owner, &axis, &excluded)
		switch {
		case errors.Is(err, sql.ErrNoRows) || (err == nil && owner != memberID):
			return invalid("evidence.not_their")
		case err != nil:
			return fmt.Errorf("get evidence: %w", err)
		case axis != axisKey:
			return invalid("evidence.other_axis")
		case excluded.Valid:
			return invalid("evidence.excluded")
		}
	}
	return nil
}

func (s *SQLiteStore) insertHypothesis(ctx context.Context, tx *sql.Tx, memberID, axisKey string, in NewHypothesis) (Hypothesis, error) {
	now := s.now()
	ts := formatTime(now)
	origin := in.Origin
	if origin != OriginJudgment {
		origin = OriginEvidence
	}
	polarity := polarityOr(in.Polarity)
	if !ValidPolarity(polarity) {
		return Hypothesis{}, invalid("evidence.polarity_required")
	}
	h := Hypothesis{ID: NewID(now), MemberID: memberID, AxisKey: axisKey, Statement: in.Statement, Situation: in.Situation,
		Status: "active", Origin: origin, Polarity: polarity, CreatedAt: ts, UpdatedAt: ts}
	_, err := tx.ExecContext(ctx, `INSERT INTO hypotheses
		(id, member_id, axis_key, statement, situation, status, origin, polarity, confidence, confidence_detail, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'active', ?, ?, 'unknown', '{}', ?, ?)`,
		h.ID, memberID, axisKey, in.Statement, in.Situation, origin, polarity, ts, ts)
	if err != nil {
		return Hypothesis{}, fmt.Errorf("insert hypothesis: %w", err)
	}
	return h, nil
}

// AddEvidence stores a manual evidence entry with its hypothesis links and
// refreshes the axis' confidence cache, all in one transaction.
func (s *SQLiteStore) AddEvidence(ctx context.Context, in NewEvidence) (Evidence, error) {
	var id string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := memberExists(ctx, tx, in.MemberID); err != nil {
			return err
		}
		if err := traitAxis(ctx, tx, in.AxisKey); err != nil {
			return err
		}
		polarity, err := evidencePolarity(in)
		if err != nil {
			return err
		}
		links, err := s.resolveLinks(ctx, tx, in)
		if err != nil {
			return err
		}
		now := s.now()
		id = NewID(now)
		if _, err := tx.ExecContext(ctx, `INSERT INTO evidence
			(id, member_id, axis_key, source_kind, observed_at, mode, grade, quote, situation, behavior, polarity, explanation_check, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.MemberID, in.AxisKey, in.SourceKind, in.ObservedAt, in.Mode, in.Grade, in.Quote, in.Situation, in.Behavior, polarity,
			explanationCheck(in, polarity), formatTime(now)); err != nil {
			return fmt.Errorf("insert evidence: %w", err)
		}
		for _, l := range links {
			if _, err := tx.ExecContext(ctx, `INSERT INTO hypothesis_evidence (hypothesis_id, evidence_id, stance) VALUES (?, ?, ?)`,
				l.HypothesisID, id, l.Stance); err != nil {
				return fmt.Errorf("link evidence: %w", err)
			}
		}
		return s.refreshAxisCache(ctx, tx, in.MemberID, in.AxisKey)
	})
	if err != nil {
		return Evidence{}, err
	}
	return s.getEvidence(ctx, s.db, in.MemberID, id)
}

// evidencePolarity checks the evidence's polarity ("" = strength). A new
// hypothesis made from the evidence takes the same polarity unless it says
// otherwise (주의할 점 근거로 세운 가설은 주의할 점).
func evidencePolarity(in NewEvidence) (string, error) {
	p := polarityOr(in.Polarity)
	if !ValidPolarity(p) {
		return "", invalid("evidence.polarity_required")
	}
	if in.NewHypothesis != nil && in.NewHypothesis.Polarity == "" {
		in.NewHypothesis.Polarity = p
	}
	return p, nil
}

// resolveLinks checks the requested links (same member, same axis, active, no
// duplicates) and creates the new hypothesis if one was given.
func (s *SQLiteStore) resolveLinks(ctx context.Context, tx *sql.Tx, in NewEvidence) ([]EvidenceLink, error) {
	seen := map[string]bool{}
	links := make([]EvidenceLink, 0, len(in.Links)+1)
	for _, l := range in.Links {
		if seen[l.HypothesisID] {
			return nil, invalid("evidence.linked_twice")
		}
		seen[l.HypothesisID] = true
		var axisKey, status string
		err := tx.QueryRowContext(ctx, `SELECT axis_key, status FROM hypotheses WHERE id = ? AND member_id = ?`, l.HypothesisID, in.MemberID).Scan(&axisKey, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, invalid("evidence.not_their_hypothesis", i18n.P("hypothesis", l.HypothesisID))
		}
		if err != nil {
			return nil, fmt.Errorf("get hypothesis: %w", err)
		}
		if axisKey != in.AxisKey || status != "active" {
			return nil, invalid("evidence.link_same_axis")
		}
		links = append(links, l)
	}
	if in.NewHypothesis != nil {
		h, err := s.insertHypothesis(ctx, tx, in.MemberID, in.AxisKey, *in.NewHypothesis)
		if err != nil {
			return nil, err
		}
		links = append(links, EvidenceLink{HypothesisID: h.ID, Stance: in.NewHypothesisStance})
	}
	return links, nil
}

// SetEvidenceExcluded excludes (with a reason) or restores a piece of evidence.
// Excluded evidence stays in the table but leaves every calculation.
func (s *SQLiteStore) SetEvidenceExcluded(ctx context.Context, memberID, evidenceID string, excluded bool, reason *string) (Evidence, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var axisKey string
		err := tx.QueryRowContext(ctx, `SELECT axis_key FROM evidence WHERE id = ? AND member_id = ?`, evidenceID, memberID).Scan(&axisKey)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get evidence: %w", err)
		}
		if excluded {
			_, err = tx.ExecContext(ctx, `UPDATE evidence SET excluded_at = COALESCE(excluded_at, ?), exclude_reason = ? WHERE id = ?`,
				formatTime(s.now()), reason, evidenceID)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE evidence SET excluded_at = NULL, exclude_reason = NULL WHERE id = ?`, evidenceID)
		}
		if err != nil {
			return fmt.Errorf("update evidence: %w", err)
		}
		return s.refreshAxisCache(ctx, tx, memberID, axisKey)
	})
	if err != nil {
		return Evidence{}, err
	}
	return s.getEvidence(ctx, s.db, memberID, evidenceID)
}

// ConfirmExplainedCaution: 팀장이 해명(사정)을 보고도 주의할 점으로 센다 — pending → confirmed.
// 이미 confirmed 면 그대로 돌려준다. 해명이 없는 근거는 evidence.no_explanation.
func (s *SQLiteStore) ConfirmExplainedCaution(ctx context.Context, memberID, evidenceID string) (Evidence, error) {
	return s.moveExplanationCheck(ctx, memberID, evidenceID, ExplanationPending, ExplanationConfirmed)
}

// UndoConfirmExplainedCaution: [주의할 점으로 올리기]의 되돌리기 — confirmed → pending(다시 개수에서 빠진다).
// 이미 pending 이면 그대로, 해명이 없는 근거는 evidence.no_explanation.
func (s *SQLiteStore) UndoConfirmExplainedCaution(ctx context.Context, memberID, evidenceID string) (Evidence, error) {
	return s.moveExplanationCheck(ctx, memberID, evidenceID, ExplanationConfirmed, ExplanationPending)
}

// moveExplanationCheck: explanation_check 를 from → to 로. 이미 to 면 그대로 둔다(두 번 눌러도 같다).
func (s *SQLiteStore) moveExplanationCheck(ctx context.Context, memberID, evidenceID, from, to string) (Evidence, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var axisKey string
		var check sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT axis_key, explanation_check FROM evidence WHERE id = ? AND member_id = ?`, evidenceID, memberID).Scan(&axisKey, &check)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get evidence: %w", err)
		}
		switch check.String {
		case to:
			return nil
		case from:
		default:
			return invalid("evidence.no_explanation")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE evidence SET explanation_check = ? WHERE id = ?`, to, evidenceID); err != nil {
			return fmt.Errorf("set explanation check: %w", err)
		}
		return s.refreshAxisCache(ctx, tx, memberID, axisKey)
	})
	if err != nil {
		return Evidence{}, err
	}
	return s.getEvidence(ctx, s.db, memberID, evidenceID)
}

const evidenceColumns = `e.id, e.member_id, e.axis_key, e.source_kind, e.source_id, e.observed_at, e.mode, e.grade, e.quote,
	e.situation, e.behavior, e.polarity, e.explanation_check, e.excluded_at, e.exclude_reason, e.auto_at, e.created_at`

func scanEvidence(row rowScanner) (Evidence, error) {
	var e Evidence
	err := row.Scan(&e.ID, &e.MemberID, &e.AxisKey, &e.SourceKind, &e.SourceID, &e.ObservedAt, &e.Mode, &e.Grade, &e.Quote,
		&e.Situation, &e.Behavior, &e.Polarity, &e.ExplanationCheck, &e.ExcludedAt, &e.ExcludeReason, &e.AutoAt, &e.CreatedAt)
	e.Links = []EvidenceLink{}
	e.Judging = e.Behavior != nil && extract.IsJudgingText(*e.Behavior)
	return e, err
}

func (s *SQLiteStore) getEvidence(ctx context.Context, q queryer, memberID, id string) (Evidence, error) {
	all, err := listEvidence(ctx, q, `WHERE e.member_id = ? AND e.id = ?`, memberID, id)
	if err != nil {
		return Evidence{}, err
	}
	if len(all) == 0 {
		return Evidence{}, ErrNotFound
	}
	return all[0], nil
}

// listEvidence loads evidence (newest observation first) with its links.
func listEvidence(ctx context.Context, q queryer, where string, args ...any) ([]Evidence, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+evidenceColumns+` FROM evidence e `+where+
		` ORDER BY e.observed_at DESC, e.created_at DESC, e.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list evidence: %w", err)
	}
	all := []Evidence{}
	index := map[string]int{}
	for rows.Next() {
		e, err := scanEvidence(rows)
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan evidence: %w", err)
		}
		index[e.ID] = len(all)
		all = append(all, e)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("list evidence: %w", err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list evidence: %w", err)
	}
	if err := attachLinks(ctx, q, all, index, where, args...); err != nil {
		return nil, err
	}
	return all, nil
}

func attachLinks(ctx context.Context, q queryer, all []Evidence, index map[string]int, where string, args ...any) error {
	if len(all) == 0 {
		return nil
	}
	rows, err := q.QueryContext(ctx, `SELECT he.evidence_id, he.hypothesis_id, he.stance FROM hypothesis_evidence he
		JOIN evidence e ON e.id = he.evidence_id `+where+` ORDER BY he.hypothesis_id`, args...)
	if err != nil {
		return fmt.Errorf("list links: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var evidenceID string
		var l EvidenceLink
		if err := rows.Scan(&evidenceID, &l.HypothesisID, &l.Stance); err != nil {
			return fmt.Errorf("scan link: %w", err)
		}
		if i, ok := index[evidenceID]; ok {
			all[i].Links = append(all[i].Links, l)
		}
	}
	return rows.Err()
}

const hypothesisColumns = `id, member_id, axis_key, statement, situation, status, origin, polarity, created_at, updated_at`

func scanHypothesis(row rowScanner) (Hypothesis, error) {
	var h Hypothesis
	err := row.Scan(&h.ID, &h.MemberID, &h.AxisKey, &h.Statement, &h.Situation, &h.Status, &h.Origin, &h.Polarity, &h.CreatedAt, &h.UpdatedAt)
	h.Judging = extract.IsJudgingText(h.Statement)
	return h, err
}

func listHypotheses(ctx context.Context, q queryer, memberID string) ([]Hypothesis, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+hypothesisColumns+`
		FROM hypotheses WHERE member_id = ? AND status = 'active' ORDER BY created_at, id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("list hypotheses: %w", err)
	}
	defer rows.Close()
	all := []Hypothesis{}
	for rows.Next() {
		h, err := scanHypothesis(rows)
		if err != nil {
			return nil, fmt.Errorf("scan hypothesis: %w", err)
		}
		all = append(all, h)
	}
	return all, rows.Err()
}

func (s *SQLiteStore) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
