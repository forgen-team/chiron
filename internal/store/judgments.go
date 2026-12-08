package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// 내 판단·판단 점검(migration 010). A judgment is a
// hypothesis with origin 'judgment': it starts at '모름' because the judgment
// itself is never evidence, and only approved evidence moves it.

// Judge-check limits [제안값 판단 점검]: how much Slack goes into one check.
const (
	JudgeSlackDays    = 60 // 최근 60일 메시지 — 슬랙 가져오기 기간(7일)보다 길게, 쌓인 것을 다시 본다
	JudgeMaxMessages  = 80 // 한 번에 보내는 메시지 상한(최근 것부터)
	JudgeMaxJudgments = 12 // 한 번에 점검하는 판단 상한
	JudgeMaxEvidence  = 60 // 판단 축의 승인 근거 상한(최근 것부터)
)

// Judge-check states (judgment_checks.state) and finding sources.
const (
	JudgeCheckDone        = "done"
	JudgeCheckFailed      = "failed"
	FindingSourceEvidence = "evidence"
	FindingSourceSlack    = "slack"
	VerdictSupports       = "supports"
	VerdictContradicts    = "contradicts"
)

// AddJudgment records 내 판단 as a hypothesis to check (origin 'judgment').
func (s *SQLiteStore) AddJudgment(ctx context.Context, memberID, axisKey string, in NewHypothesis) (Hypothesis, error) {
	in.Origin = OriginJudgment
	return s.AddHypothesis(ctx, memberID, axisKey, in)
}

// JudgeMaterial is what one judge check reads: the active judgments (with
// their current confidence), approved evidence on their axes, and the
// member's pulled Slack messages that still have their text.
type JudgeMaterial struct {
	Judgments  []HypothesisView
	AxisLabels map[string]string
	Evidence   []Evidence
	Messages   []SlackMessage
	SlackSince string
}

// JudgeCheckMaterial loads the material for the given judgments (all active
// judgments when ids is empty). Excluded evidence and evidence approved from a
// sensitive candidate are left out (as for the persona).
func (s *SQLiteStore) JudgeCheckMaterial(ctx context.Context, memberID string, ids []string) (JudgeMaterial, error) {
	axes, err := s.MemberProfile(ctx, memberID)
	if err != nil {
		return JudgeMaterial{}, err
	}
	sensitive, err := s.SensitiveEvidenceIDs(ctx, memberID)
	if err != nil {
		return JudgeMaterial{}, err
	}
	m := JudgeMaterial{AxisLabels: map[string]string{}, Judgments: []HypothesisView{}, Evidence: []Evidence{}}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for _, a := range axes {
		m.AxisLabels[a.Key] = a.Label
		if pickJudgments(&m, a, want) {
			m.Evidence = append(m.Evidence, usableEvidence(a.Evidence, sensitive)...)
		}
	}
	if len(m.Judgments) > JudgeMaxJudgments {
		m.Judgments = m.Judgments[:JudgeMaxJudgments]
	}
	if len(m.Evidence) > JudgeMaxEvidence {
		m.Evidence = m.Evidence[:JudgeMaxEvidence]
	}
	since := s.now().AddDate(0, 0, -JudgeSlackDays)
	m.SlackSince = formatTime(since)
	m.Messages, err = memberSlackTexts(ctx, s.db, memberID, since, JudgeMaxMessages)
	return m, err
}

// pickJudgments adds the axis' judgments (filtered by want) and reports whether any was added.
func pickJudgments(m *JudgeMaterial, a AxisView, want map[string]bool) bool {
	added := false
	for _, h := range a.Hypotheses {
		if h.Origin != OriginJudgment || (len(want) > 0 && !want[h.ID]) {
			continue
		}
		m.Judgments = append(m.Judgments, h)
		added = true
	}
	return added
}

func usableEvidence(all []Evidence, sensitive map[string]bool) []Evidence {
	out := []Evidence{}
	for _, e := range all {
		if e.ExcludedAt == nil && !sensitive[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

// memberSlackTexts lists the member's Slack messages since t that still have
// their text, newest first, at most limit.
func memberSlackTexts(ctx context.Context, q queryer, memberID string, since time.Time, limit int) ([]SlackMessage, error) {
	names, err := mentionNames(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, pull_id, channel, ts, permalink, text, posted_at FROM slack_messages
		WHERE member_id = ? AND text IS NOT NULL AND TRIM(text) != '' AND posted_at >= ?
		ORDER BY posted_at DESC, ts DESC LIMIT ?`, memberID, formatTime(since), limit)
	if err != nil {
		return nil, fmt.Errorf("list slack texts: %w", err)
	}
	defer rows.Close()
	out := []SlackMessage{}
	for rows.Next() {
		var m SlackMessage
		if err := rows.Scan(&m.ID, &m.PullID, &m.Channel, &m.TS, &m.Permalink, &m.Text, &m.PostedAt); err != nil {
			return nil, fmt.Errorf("scan slack text: %w", err)
		}
		m.Text = renderTextPtr(m.Text, names)
		out = append(out, m)
	}
	return out, rows.Err()
}

// JudgeScope is judgment_checks.scope: which evidence and messages were sent.
type JudgeScope struct {
	EvidenceIDs     []string `json:"evidenceIds"`
	SlackMessageIDs []string `json:"slackMessageIds"`
	SlackSince      string   `json:"slackSince"`
	SlackDays       int      `json:"slackDays"`
}

// JudgeNotes is judgment_checks.notes.
type JudgeNotes struct {
	CallID    string         `json:"callId,omitempty"`
	Rejected  map[string]int `json:"rejected"`
	ErrorCode string         `json:"errorCode,omitempty"`
	// NoSources: nothing to compare with, so nothing was sent (every judgment '근거 없음').
	NoSources bool `json:"noSources,omitempty"`
}

// NewJudgeFinding is one validated, restored quote of a check.
type NewJudgeFinding struct {
	HypothesisID   string
	Verdict        string // supports|contradicts
	SourceKind     string // evidence|slack
	EvidenceID     *string
	SlackMessageID *string
	Quote          string
	Reason         *string
}

// NewJudgeCheck is one check run to store.
type NewJudgeCheck struct {
	MemberID      string
	HypothesisIDs []string
	Scope         JudgeScope
	State         string
	Notes         JudgeNotes
	Findings      []NewJudgeFinding
}

// SaveJudgeCheck stores a check and its findings in one transaction.
func (s *SQLiteStore) SaveJudgeCheck(ctx context.Context, in NewJudgeCheck) (string, error) {
	scope, err := json.Marshal(in.Scope)
	if err != nil {
		return "", fmt.Errorf("encode scope: %w", err)
	}
	ids, err := json.Marshal(nonNilStrings(in.HypothesisIDs))
	if err != nil {
		return "", fmt.Errorf("encode ids: %w", err)
	}
	if in.Notes.Rejected == nil {
		in.Notes.Rejected = map[string]int{}
	}
	notes, err := json.Marshal(in.Notes)
	if err != nil {
		return "", fmt.Errorf("encode notes: %w", err)
	}
	now := s.now()
	id := NewID(now)
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO judgment_checks (id, member_id, hypothesis_ids, scope, state, notes, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, in.MemberID, string(ids), string(scope), in.State, string(notes), formatTime(now)); err != nil {
			return fmt.Errorf("insert judgment check: %w", err)
		}
		for i, f := range in.Findings {
			if _, err := tx.ExecContext(ctx, `INSERT INTO judgment_findings (id, check_id, member_id, hypothesis_id, verdict, source_kind,
				evidence_id, slack_message_id, quote, reason, position, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				NewID(now), id, in.MemberID, f.HypothesisID, f.Verdict, f.SourceKind, f.EvidenceID, f.SlackMessageID, f.Quote, f.Reason,
				i, formatTime(now)); err != nil {
				return fmt.Errorf("insert judgment finding: %w", err)
			}
		}
		return nil
	})
	return id, err
}

// ErrFindingTaken: the finding already became a candidate.
var ErrFindingTaken = errors.New("store: finding already queued as a candidate")
