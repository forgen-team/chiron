package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/forgen-team/chiron/internal/pseudo"
)

// Source chips of the review screen. meeting, slack and
// rehearsal are the stored source kinds (rehearsal = rehearsal_outcome);
// check is a Slack candidate the user put in from a 판단 점검 (payload.fromCheck).
const (
	ChipMeeting   = "meeting"
	ChipSlack     = "slack"
	ChipRehearsal = "rehearsal"
	ChipCheck     = "check"
)

// Review list states: pending = not decided yet, done = approved, edited or discarded.
const (
	ReviewPending = "pending"
	ReviewDone    = "done"
)

// candidateChipSQL maps an evidence_candidates row (alias c) to its chip.
const candidateChipSQL = `(CASE WHEN c.source_kind = 'slack' AND json_extract(c.payload, '$.fromCheck') IS NOT NULL THEN 'check'
	WHEN c.source_kind = 'rehearsal_outcome' THEN 'rehearsal' ELSE c.source_kind END)`

// candidateSourceAtSQL is the date of the thing a candidate came from: a
// meeting's held (else scheduled) day, a Slack pull's time, a rehearsal's result day.
const candidateSourceAtSQL = `(CASE c.source_kind
	WHEN 'meeting' THEN (SELECT COALESCE(mt.held_at, mt.scheduled_at) FROM meetings mt WHERE mt.id = c.source_id)
	WHEN 'slack' THEN (SELECT COALESCE(p.finished_at, p.started_at) FROM slack_pulls p WHERE p.id = c.source_id)
	WHEN 'rehearsal_outcome' THEN (SELECT r.outcome_at FROM rehearsals r WHERE r.id = c.source_id) END)`

// ReviewFilter narrows the review list. Empty fields mean "all"; State
// defaults to ReviewPending.
type ReviewFilter struct {
	MemberID string
	Source   string
	State    string
}

// ReviewCandidate is an evidence candidate with the member and source the
// review screen shows. SourceKind is the stored kind with rehearsal_outcome
// shortened to rehearsal; Source is the chip.
type ReviewCandidate struct {
	Candidate
	MemberName string  `json:"memberName"`
	SourceKind string  `json:"sourceKind"`
	Source     string  `json:"source"`
	SourceAt   *string `json:"sourceAt"`
}

// ReviewStateCandidate is a state candidate (always from a meeting) with its member.
type ReviewStateCandidate struct {
	StateCandidate
	MemberName string  `json:"memberName"`
	MeetingID  string  `json:"meetingId"`
	SourceAt   *string `json:"sourceAt"`
}

// ReviewList is GET /v1/candidates.
type ReviewList struct {
	Candidates      []ReviewCandidate      `json:"candidates"`
	StateCandidates []ReviewStateCandidate `json:"stateCandidates"`
	// Joins: sources whose pending candidates wait for the surname-joined
	// check (승인·자동 반영이 막힌 이유). Only on the pending list.
	Joins []ReviewJoins `json:"joins"`
}

// ReviewJoins is one meeting, Slack pull or rehearsal whose surname-joined
// spellings (extraction_notes.joined) the owner has not confirmed yet.
// Text is the real spelling — local only, like the notes it comes from.
type ReviewJoins struct {
	SourceKind string `json:"sourceKind"` // meeting | slack | rehearsal
	SourceID   string `json:"sourceId"`
	MemberID   string `json:"memberId"`
	MemberName string `json:"memberName"`
	Pending    int    `json:"pending"`
	// Auto: candidates of the source already added as AI-draft evidence
	// (자동 반영은 확인을 기다리지 않는다, 설계 결정 19 — 다른 사람이면 빼기로 고친다).
	Auto   int           `json:"auto"`
	Joined []JoinedSpell `json:"joined"`
}

// JoinedSpell is meetings.Joined (the store cannot import meetings).
type JoinedSpell struct {
	Text    string `json:"text"`
	Token   string `json:"token"`
	Display string `json:"display"`
}

// ListReviewCandidates lists candidates of every source for the review
// screen, in member name then creation order. Archived members' candidates
// are left out. Unknown source or state values are InvalidError.
func (s *SQLiteStore) ListReviewCandidates(ctx context.Context, f ReviewFilter) (ReviewList, error) {
	switch f.Source {
	case "", ChipMeeting, ChipSlack, ChipRehearsal, ChipCheck:
	default:
		return ReviewList{}, invalid("review.unknown_source")
	}
	switch f.State {
	case "":
		f.State = ReviewPending
	case ReviewPending, ReviewDone:
	default:
		return ReviewList{}, invalid("work.unknown_status")
	}
	out := ReviewList{Candidates: []ReviewCandidate{}, StateCandidates: []ReviewStateCandidate{}, Joins: []ReviewJoins{}}
	var err error
	if out.Candidates, err = s.reviewEvidence(ctx, f); err != nil {
		return out, err
	}
	if f.State == ReviewPending {
		if out.Joins, err = s.reviewJoins(ctx, f); err != nil {
			return out, err
		}
	}
	if f.Source == "" || f.Source == ChipMeeting {
		out.StateCandidates, err = s.reviewState(ctx, f)
	}
	return out, err
}

func (s *SQLiteStore) reviewEvidence(ctx context.Context, f ReviewFilter) ([]ReviewCandidate, error) {
	stateSQL := `c.state = 'pending'`
	if f.State == ReviewDone {
		stateSQL = `c.state IN ('approved', 'edited', 'discarded')`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.member_id, c.source_kind, c.source_id, c.payload, c.sensitive_flags, c.state,
		c.decided_at, c.decision, c.created_at, m.display_name, `+candidateChipSQL+`, `+candidateSourceAtSQL+`
		FROM evidence_candidates c JOIN members m ON m.id = c.member_id
		WHERE m.archived_at IS NULL AND `+stateSQL+` AND (? = '' OR c.member_id = ?) AND (? = '' OR `+candidateChipSQL+` = ?)
		ORDER BY m.display_name, m.id, c.created_at, c.rowid`, f.MemberID, f.MemberID, f.Source, f.Source)
	if err != nil {
		return nil, fmt.Errorf("list review candidates: %w", err)
	}
	defer rows.Close()
	out := []ReviewCandidate{}
	for rows.Next() {
		var rc ReviewCandidate
		c, err := scanCandidate(rows, &rc.MemberName, &rc.Source, &rc.SourceAt)
		if err != nil {
			return nil, fmt.Errorf("scan review candidate: %w", err)
		}
		rc.Candidate, rc.SourceKind = c, c.SourceKind
		if c.SourceKind == SourceRehearsalOutcome {
			rc.SourceKind = ChipRehearsal
		}
		out = append(out, rc)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) reviewState(ctx context.Context, f ReviewFilter) ([]ReviewStateCandidate, error) {
	stateSQL := `c.state = 'pending'`
	if f.State == ReviewDone {
		stateSQL = `c.state IN ('confirmed', 'discarded')`
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.member_id, c.axis_key, c.source_kind, c.source_id, c.quote, c.quote_kind, c.stated_level,
		c.state, c.decided_at, c.created_at, m.display_name,
		(SELECT COALESCE(mt.held_at, mt.scheduled_at) FROM meetings mt WHERE mt.id = c.source_id)
		FROM state_candidates c JOIN members m ON m.id = c.member_id
		WHERE m.archived_at IS NULL AND c.source_kind = 'meeting' AND `+stateSQL+` AND (? = '' OR c.member_id = ?)
		ORDER BY m.display_name, m.id, c.created_at, c.rowid`, f.MemberID, f.MemberID)
	if err != nil {
		return nil, fmt.Errorf("list review state candidates: %w", err)
	}
	defer rows.Close()
	out := []ReviewStateCandidate{}
	for rows.Next() {
		var rc ReviewStateCandidate
		c := &rc.StateCandidate
		if err := rows.Scan(&c.ID, &c.MemberID, &c.AxisKey, &c.SourceKind, &c.SourceID, &c.Quote, &c.QuoteKind, &c.StatedLevel,
			&c.State, &c.DecidedAt, &c.CreatedAt, &rc.MemberName, &rc.SourceAt); err != nil {
			return nil, fmt.Errorf("scan review state candidate: %w", err)
		}
		rc.MeetingID = c.SourceID
		out = append(out, rc)
	}
	return out, rows.Err()
}

// reviewJoins finds the sources of pending candidates (same member and chip
// filter) or of AI-draft evidence still counted, whose surname-joined spellings are not confirmed yet.
func (s *SQLiteStore) reviewJoins(ctx context.Context, f ReviewFilter) ([]ReviewJoins, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.source_kind, c.source_id, c.member_id, m.display_name,
		SUM(c.state = 'pending'), SUM(c.state <> 'pending'),
		CASE c.source_kind
			WHEN 'meeting' THEN (SELECT mt.extraction_notes FROM meetings mt WHERE mt.id = c.source_id)
			WHEN 'slack' THEN (SELECT p.extraction_notes FROM slack_pulls p WHERE p.id = c.source_id)
			WHEN 'rehearsal_outcome' THEN (SELECT r.extraction_notes FROM rehearsals r WHERE r.id = c.source_id) END
		FROM evidence_candidates c JOIN members m ON m.id = c.member_id
		WHERE m.archived_at IS NULL AND (? = '' OR c.member_id = ?) AND (? = '' OR `+candidateChipSQL+` = ?)
			AND (c.state = 'pending' OR EXISTS (SELECT 1 FROM evidence e WHERE e.from_candidate_id = c.id AND e.auto_at IS NOT NULL AND e.excluded_at IS NULL))
		GROUP BY c.source_kind, c.source_id, c.member_id
		ORDER BY m.display_name, m.id, MIN(c.created_at)`, f.MemberID, f.MemberID, f.Source, f.Source)
	if err != nil {
		return nil, fmt.Errorf("list review joins: %w", err)
	}
	defer rows.Close()
	out := []ReviewJoins{}
	for rows.Next() {
		var j ReviewJoins
		var notes sql.NullString
		if err := rows.Scan(&j.SourceKind, &j.SourceID, &j.MemberID, &j.MemberName, &j.Pending, &j.Auto, &notes); err != nil {
			return nil, fmt.Errorf("scan review joins: %w", err)
		}
		var n struct {
			Joined    []JoinedSpell `json:"joined"`
			JoinedAck bool          `json:"joinedAck"`
		}
		if !notes.Valid || json.Unmarshal([]byte(notes.String), &n) != nil || n.JoinedAck {
			continue
		}
		// 새 판정으로 낱말 + 조사("전송이")인 표기는 뺀다 — 그 규칙 전에 저장된 notes 에 남은
		// 잘못된 묶음이다. DB 는 그대로 두고 읽을 때만 거른다(승인 차단도 같은 규칙, meetings.Notes.JoinsToConfirm).
		j.Joined = []JoinedSpell{}
		for _, x := range n.Joined {
			if !pseudo.JoinedIsWord(x.Text) {
				j.Joined = append(j.Joined, x)
			}
		}
		if len(j.Joined) == 0 {
			continue
		}
		if j.SourceKind == SourceRehearsalOutcome {
			j.SourceKind = ChipRehearsal
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
