package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// SourceSlack is the evidence / candidate source of Slack messages (009).
const SourceSlack = "slack"

// Slack pull extraction states (slack_pulls.extraction_state).
const (
	SlackExtractionHeld = "held" // 가명 처리 보류 — 아무것도 보내지 않음, 이름 정리 뒤 다시 뽑기
)

// SlackTarget is a member to pull: not archived and with a Slack name.
type SlackTarget struct {
	MemberID    string
	DisplayName string
	SlackName   string
	LastPullAt  *string // newest pull (collector upload) of the member
}

// SlackPull is one slack_pulls row (+ the member name and pending count for the screens).
type SlackPull struct {
	ID               string          `json:"id"`
	RunID            string          `json:"runId"`
	MemberID         string          `json:"memberId"`
	MemberName       string          `json:"memberName"`
	Trigger          string          `json:"trigger"`
	Days             int             `json:"days"`
	Called           bool            `json:"called"`
	Fetched          int             `json:"fetched"`
	New              int             `json:"new"`
	Skipped          int             `json:"skipped"`
	Dropped          int             `json:"dropped"`
	ErrorCode        *string         `json:"errorCode"`
	ExtractionState  *string         `json:"extractionState"`
	ExtractionNotes  json.RawMessage `json:"-"`
	Candidates       int             `json:"candidates"`
	PendingCandidate int             `json:"pendingCandidates"`
	StartedAt        string          `json:"startedAt"`
	FinishedAt       *string         `json:"finishedAt"`
}

// TriggerCollector: a pull made from a Mac collector upload (012).
const TriggerCollector = "collector"

// NewSlackPull starts a pull row.
type NewSlackPull struct {
	RunID, MemberID, Trigger string
	Days                     int
}

// SlackPullResult is what the pull got (before extraction). Called: the
// extraction model call was made for it (하루 상한).
type SlackPullResult struct {
	Called                         bool
	Fetched, New, Skipped, Dropped int
	ErrorCode                      string
}

// SlackMessage is one stored message. Text is nil once the retention rule removed it.
type SlackMessage struct {
	ID        string  `json:"id"`
	PullID    string  `json:"pullId"`
	Channel   string  `json:"channel"`
	ChannelID string  `json:"channelId,omitempty"` // C…/G… (012); the channel name for rows from before 012 (013)
	TS        string  `json:"ts"`
	Permalink string  `json:"permalink"`
	Text      *string `json:"text"`
	PostedAt  string  `json:"postedAt"`
}

const slackPullColumns = `p.id, p.run_id, p.member_id, m.display_name, p.trigger, p.days, p.called, p.fetched, p.new_count, p.skipped,
	p.dropped, p.error_code, p.extraction_state, p.extraction_notes,
	(SELECT COUNT(*) FROM evidence_candidates c WHERE c.source_kind = 'slack' AND c.source_id = p.id),
	(SELECT COUNT(*) FROM evidence_candidates c WHERE c.source_kind = 'slack' AND c.source_id = p.id AND c.state = 'pending'),
	p.started_at, p.finished_at`

func scanSlackPull(row rowScanner) (SlackPull, error) {
	var p SlackPull
	var notes sql.NullString
	err := row.Scan(&p.ID, &p.RunID, &p.MemberID, &p.MemberName, &p.Trigger, &p.Days, &p.Called, &p.Fetched, &p.New, &p.Skipped,
		&p.Dropped, &p.ErrorCode, &p.ExtractionState, &notes, &p.Candidates, &p.PendingCandidate, &p.StartedAt, &p.FinishedAt)
	if notes.Valid {
		p.ExtractionNotes = json.RawMessage(notes.String)
	}
	return p, err
}

// SlackTargets lists the members to pull, by name.
func (s *SQLiteStore) SlackTargets(ctx context.Context) ([]SlackTarget, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.display_name, m.slack_name,
		(SELECT MAX(p.started_at) FROM slack_pulls p WHERE p.member_id = m.id AND p.trigger <> ?)
		FROM members m WHERE m.archived_at IS NULL AND TRIM(COALESCE(m.slack_name, '')) <> '' ORDER BY m.display_name, m.id`, TriggerWeek)
	if err != nil {
		return nil, fmt.Errorf("slack targets: %w", err)
	}
	defer rows.Close()
	out := []SlackTarget{}
	for rows.Next() {
		var t SlackTarget
		if err := rows.Scan(&t.MemberID, &t.DisplayName, &t.SlackName, &t.LastPullAt); err != nil {
			return nil, fmt.Errorf("scan slack target: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SlackCallsSince counts the pulls whose extraction called the model since t (하루 상한).
func (s *SQLiteStore) SlackCallsSince(ctx context.Context, t time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM slack_pulls WHERE called = 1 AND started_at >= ?`, formatTime(t)).Scan(&n)
	return n, wrapErr("count slack calls", err)
}

// LastSlackRunAt is the start of the newest pull (scheduler), nil when none.
func (s *SQLiteStore) LastSlackRunAt(ctx context.Context) (*time.Time, error) {
	var at sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(started_at) FROM slack_pulls`).Scan(&at); err != nil {
		return nil, fmt.Errorf("last slack run: %w", err)
	}
	if !at.Valid {
		return nil, nil
	}
	t, err := time.Parse(TimeLayout, at.String)
	if err != nil {
		return nil, fmt.Errorf("last slack run: %w", err)
	}
	return &t, nil
}

// StartSlackPull inserts a pull row and returns its id.
func (s *SQLiteStore) StartSlackPull(ctx context.Context, in NewSlackPull) (string, error) {
	now := s.now()
	id := NewID(now)
	_, err := s.db.ExecContext(ctx, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, in.RunID, in.MemberID, in.Trigger, in.Days, formatTime(now))
	return id, wrapErr("start slack pull", err)
}

// SaveSlackMessages stores the messages not seen before ((member, channel id,
// ts) is unique, 013) and returns the new ones in order; the rest were skipped.
// A message without a channel id (none since 012) keys on its channel name.
func (s *SQLiteStore) SaveSlackMessages(ctx context.Context, pullID, memberID string, msgs []SlackMessage) ([]SlackMessage, error) {
	var fresh []SlackMessage
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, m := range msgs {
			now := s.now()
			m.ID, m.PullID = NewID(now), pullID
			res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO slack_messages (id, member_id, pull_id, channel, channel_id, ts, permalink, text, posted_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, m.ID, memberID, pullID, m.Channel, channelKey(m), m.TS, m.Permalink, m.Text, m.PostedAt, formatTime(now))
			if err != nil {
				return fmt.Errorf("insert slack message: %w", err)
			}
			if n, err := res.RowsAffected(); err != nil {
				return fmt.Errorf("insert slack message: %w", err)
			} else if n == 1 {
				fresh = append(fresh, m)
			}
		}
		return nil
	})
	return fresh, err
}

func channelKey(m SlackMessage) string {
	if m.ChannelID != "" {
		return m.ChannelID
	}
	return m.Channel
}

// AddSlackPullCounts adds one upload part's counts to a collector pull and
// records its error code (the first one wins). final closes the pull
// (finished_at); an open pull (finished_at NULL) takes more parts.
func (s *SQLiteStore) AddSlackPullCounts(ctx context.Context, pullID string, r SlackPullResult, final bool) error {
	var finished any
	if final {
		finished = formatTime(s.now())
	}
	_, err := s.db.ExecContext(ctx, `UPDATE slack_pulls SET fetched = fetched + ?, new_count = new_count + ?, skipped = skipped + ?,
		dropped = dropped + ?, error_code = COALESCE(error_code, ?), finished_at = COALESCE(finished_at, ?) WHERE id = ?`,
		r.Fetched, r.New, r.Skipped, r.Dropped, nullIfEmpty(r.ErrorCode), finished, pullID)
	return wrapErr("add slack pull counts", err)
}

// FinishSlackPull records the counts and the error code ("" = none).
func (s *SQLiteStore) FinishSlackPull(ctx context.Context, pullID string, r SlackPullResult) error {
	_, err := s.db.ExecContext(ctx, `UPDATE slack_pulls SET called = ?, fetched = ?, new_count = ?, skipped = ?, dropped = ?, error_code = ?, finished_at = ?
		WHERE id = ?`, r.Called, r.Fetched, r.New, r.Skipped, r.Dropped, nullIfEmpty(r.ErrorCode), formatTime(s.now()), pullID)
	return wrapErr("finish slack pull", err)
}

// SetSlackPullExtraction stores the extraction state and notes.
func (s *SQLiteStore) SetSlackPullExtraction(ctx context.Context, pullID, state string, notes []byte) error {
	var n any
	if notes != nil {
		n = string(notes)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE slack_pulls SET extraction_state = ?, extraction_notes = ? WHERE id = ?`, state, n, pullID)
	if err != nil {
		return fmt.Errorf("set slack extraction: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetSlackPull reads one pull.
func (s *SQLiteStore) GetSlackPull(ctx context.Context, id string) (SlackPull, error) {
	p, err := scanSlackPull(s.db.QueryRowContext(ctx, `SELECT `+slackPullColumns+` FROM slack_pulls p JOIN members m ON m.id = p.member_id WHERE p.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, wrapErr("get slack pull", err)
}

// LastSlackRun lists the pulls of the newest run, by member name.
func (s *SQLiteStore) LastSlackRun(ctx context.Context) ([]SlackPull, error) {
	return s.listSlackPulls(ctx, `p.run_id = (SELECT run_id FROM slack_pulls ORDER BY started_at DESC, id DESC LIMIT 1)
		ORDER BY m.display_name, p.id`)
}

// MemberSlackPulls lists a member's pulls that brought new messages, newest first.
func (s *SQLiteStore) MemberSlackPulls(ctx context.Context, memberID string) ([]SlackPull, error) {
	return s.listSlackPulls(ctx, `p.member_id = ? AND p.new_count > 0 ORDER BY p.started_at DESC, p.id DESC LIMIT 30`, memberID)
}

func (s *SQLiteStore) listSlackPulls(ctx context.Context, where string, args ...any) ([]SlackPull, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+slackPullColumns+` FROM slack_pulls p JOIN members m ON m.id = p.member_id WHERE `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list slack pulls: %w", err)
	}
	defer rows.Close()
	out := []SlackPull{}
	for rows.Next() {
		p, err := scanSlackPull(rows)
		if err != nil {
			return nil, fmt.Errorf("scan slack pull: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SlackPullMessages lists the messages a pull brought in, oldest first, with
// the user mentions shown as @name (what is read, sent and quoted).
func (s *SQLiteStore) SlackPullMessages(ctx context.Context, pullID string) ([]SlackMessage, error) {
	names, err := mentionNames(ctx, s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, pull_id, channel, COALESCE(channel_id, ''), ts, permalink, text, posted_at FROM slack_messages
		WHERE pull_id = ? ORDER BY posted_at, ts`, pullID)
	if err != nil {
		return nil, fmt.Errorf("list slack messages: %w", err)
	}
	defer rows.Close()
	out := []SlackMessage{}
	for rows.Next() {
		var m SlackMessage
		if err := rows.Scan(&m.ID, &m.PullID, &m.Channel, &m.ChannelID, &m.TS, &m.Permalink, &m.Text, &m.PostedAt); err != nil {
			return nil, fmt.Errorf("scan slack message: %w", err)
		}
		m.Text = renderTextPtr(m.Text, names)
		out = append(out, m)
	}
	return out, rows.Err()
}

// purgeSlackTexts is the O5 purge for Slack: with "근거 승인 후 90일 뒤 원문 삭제"
// a pull's message texts go RawNotePurgeDays after the pull once none of its
// candidates is pending ([추정] 면담과 같은 기준, 가져온 날부터 셈). Rows stay
// (channel, ts) so the same messages are not pulled again.
func purgeSlackTexts(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE slack_messages SET text = NULL WHERE text IS NOT NULL AND pull_id IN (
		SELECT p.id FROM slack_pulls p WHERE p.started_at <= ? AND NOT EXISTS (SELECT 1 FROM evidence_candidates c
			WHERE c.source_kind = 'slack' AND c.source_id = p.id AND c.state = 'pending'))`,
		formatTime(now.AddDate(0, 0, -RawNotePurgeDays)))
	if err != nil {
		return wrapErr("purge slack texts", err)
	}
	// 판단 점검이 그 메시지에서 옮겨 둔 인용도 같이 지운다(원문 조각이므로 같은 보존 규칙).
	_, err = tx.ExecContext(ctx, `UPDATE judgment_findings SET quote = '' WHERE quote != '' AND slack_message_id IN
		(SELECT id FROM slack_messages WHERE text IS NULL)`)
	return wrapErr("purge judgment quotes", err)
}
