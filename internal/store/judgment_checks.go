package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// JudgeCheck is one stored judge check with its findings (as stored, in the
// order the model gave them; internal/judgecheck groups and orders them).
type JudgeCheck struct {
	ID            string         `json:"id"`
	MemberID      string         `json:"memberId"`
	HypothesisIDs []string       `json:"hypothesisIds"`
	Scope         JudgeScope     `json:"scope"`
	State         string         `json:"state"`
	Notes         JudgeNotes     `json:"notes"`
	CreatedAt     string         `json:"createdAt"`
	Findings      []JudgeFinding `json:"findings"`
}

// JudgeFinding is a stored finding with where its quote came from.
type JudgeFinding struct {
	ID           string  `json:"id"`
	HypothesisID string  `json:"hypothesisId"`
	Verdict      string  `json:"verdict"`
	SourceKind   string  `json:"sourceKind"`
	Quote        string  `json:"quote"`
	Reason       *string `json:"reason"`
	// Evidence: the approved evidence quoted (nil for Slack or once deleted).
	EvidenceID     *string `json:"evidenceId"`
	EvidenceDay    *string `json:"evidenceDay"`
	EvidenceGrade  *string `json:"evidenceGrade"`
	EvidenceMode   *string `json:"evidenceMode"`
	SlackMessageID *string `json:"slackMessageId"`
	SlackChannel   *string `json:"slackChannel"`
	SlackPostedAt  *string `json:"slackPostedAt"`
	SlackPermalink *string `json:"slackPermalink"`
	// CandidateID / CandidateState: the evidence candidate made from this Slack quote.
	CandidateID    *string `json:"candidateId"`
	CandidateState *string `json:"candidateState"`
}

const judgeCheckColumns = `id, member_id, hypothesis_ids, scope, state, notes, created_at`

func scanJudgeCheck(row rowScanner) (JudgeCheck, error) {
	var c JudgeCheck
	var ids, scope string
	var notes sql.NullString
	if err := row.Scan(&c.ID, &c.MemberID, &ids, &scope, &c.State, &notes, &c.CreatedAt); err != nil {
		return c, err
	}
	if err := json.Unmarshal([]byte(ids), &c.HypothesisIDs); err != nil {
		return c, fmt.Errorf("decode judgment ids: %w", err)
	}
	if err := json.Unmarshal([]byte(scope), &c.Scope); err != nil {
		return c, fmt.Errorf("decode judgment scope: %w", err)
	}
	if notes.Valid && notes.String != "" {
		if err := json.Unmarshal([]byte(notes.String), &c.Notes); err != nil {
			return c, fmt.Errorf("decode judgment notes: %w", err)
		}
	}
	if c.Notes.Rejected == nil {
		c.Notes.Rejected = map[string]int{}
	}
	c.Findings = []JudgeFinding{}
	return c, nil
}

// ListJudgeChecks lists the member's checks, newest first, without findings.
func (s *SQLiteStore) ListJudgeChecks(ctx context.Context, memberID string) ([]JudgeCheck, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+judgeCheckColumns+` FROM judgment_checks WHERE member_id = ?
		ORDER BY created_at DESC, id DESC`, memberID)
	if err != nil {
		return nil, fmt.Errorf("list judgment checks: %w", err)
	}
	defer rows.Close()
	out := []JudgeCheck{}
	for rows.Next() {
		c, err := scanJudgeCheck(rows)
		if err != nil {
			return nil, fmt.Errorf("scan judgment check: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetJudgeCheck reads one of the member's checks with its findings.
func (s *SQLiteStore) GetJudgeCheck(ctx context.Context, memberID, checkID string) (JudgeCheck, error) {
	c, err := scanJudgeCheck(s.db.QueryRowContext(ctx, `SELECT `+judgeCheckColumns+` FROM judgment_checks
		WHERE id = ? AND member_id = ?`, checkID, memberID))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("get judgment check: %w", err)
	}
	c.Findings, err = judgeFindings(ctx, s.db, `f.check_id = ?`, checkID)
	return c, err
}

// GetJudgeFinding reads one finding of the member's check.
func (s *SQLiteStore) GetJudgeFinding(ctx context.Context, memberID, checkID, findingID string) (JudgeFinding, error) {
	all, err := judgeFindings(ctx, s.db, `f.check_id = ? AND f.id = ? AND f.member_id = ?`, checkID, findingID, memberID)
	if err != nil {
		return JudgeFinding{}, err
	}
	if len(all) == 0 {
		return JudgeFinding{}, ErrNotFound
	}
	return all[0], nil
}

func judgeFindings(ctx context.Context, q queryer, where string, args ...any) ([]JudgeFinding, error) {
	rows, err := q.QueryContext(ctx, `SELECT f.id, f.hypothesis_id, f.verdict, f.source_kind, f.quote, f.reason,
		e.id, e.observed_at, e.grade, e.mode, m.id, m.channel, m.posted_at, m.permalink, c.id, c.state
		FROM judgment_findings f LEFT JOIN evidence e ON e.id = f.evidence_id
		LEFT JOIN slack_messages m ON m.id = f.slack_message_id LEFT JOIN evidence_candidates c ON c.id = f.candidate_id
		WHERE `+where+` ORDER BY f.position, f.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list judgment findings: %w", err)
	}
	defer rows.Close()
	out := []JudgeFinding{}
	for rows.Next() {
		var f JudgeFinding
		if err := rows.Scan(&f.ID, &f.HypothesisID, &f.Verdict, &f.SourceKind, &f.Quote, &f.Reason,
			&f.EvidenceID, &f.EvidenceDay, &f.EvidenceGrade, &f.EvidenceMode,
			&f.SlackMessageID, &f.SlackChannel, &f.SlackPostedAt, &f.SlackPermalink, &f.CandidateID, &f.CandidateState); err != nil {
			return nil, fmt.Errorf("scan judgment finding: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// JudgeFindingSource is what a Slack finding needs to become a candidate.
type JudgeFindingSource struct {
	Finding    JudgeFinding
	PullID     string
	Text       *string // nil once the retention rule removed it
	Hypothesis Hypothesis
}

// JudgeFindingForCandidate reads a Slack finding with its message and judgment.
func (s *SQLiteStore) JudgeFindingForCandidate(ctx context.Context, memberID, checkID, findingID string) (JudgeFindingSource, error) {
	f, err := s.GetJudgeFinding(ctx, memberID, checkID, findingID)
	if err != nil {
		return JudgeFindingSource{}, err
	}
	src := JudgeFindingSource{Finding: f}
	if f.SourceKind != FindingSourceSlack || f.SlackMessageID == nil {
		return src, nil
	}
	err = s.db.QueryRowContext(ctx, `SELECT pull_id, text FROM slack_messages WHERE id = ?`, *f.SlackMessageID).Scan(&src.PullID, &src.Text)
	if err != nil {
		return src, fmt.Errorf("get slack message: %w", err)
	}
	names, err := mentionNames(ctx, s.db)
	if err != nil {
		return src, err
	}
	src.Text = renderTextPtr(src.Text, names)
	src.Hypothesis, err = getHypothesis(ctx, s.db, f.HypothesisID)
	return src, err
}

// AddFindingCandidate queues a Slack finding as an evidence candidate (source
// slack, the message's pull) and marks the finding, in one transaction. It
// fails with ErrFindingTaken when the finding already has a candidate.
func (s *SQLiteStore) AddFindingCandidate(ctx context.Context, memberID, findingID, pullID string, payload []byte) (Candidate, error) {
	now := s.now()
	id := NewID(now)
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE judgment_findings SET candidate_id = ? WHERE id = ? AND member_id = ? AND candidate_id IS NULL`,
			id, findingID, memberID)
		if err != nil {
			return fmt.Errorf("mark finding: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(ErrFindingTaken, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, sensitive_flags, state, created_at)
			VALUES (?, ?, ?, ?, ?, '[]', ?, ?)`, id, memberID, SourceSlack, pullID, string(payload), CandidatePending, formatTime(now)); err != nil {
			return fmt.Errorf("insert candidate: %w", err)
		}
		return nil
	})
	if err != nil {
		return Candidate{}, err
	}
	return s.GetCandidate(ctx, id)
}
