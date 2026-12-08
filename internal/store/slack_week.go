package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// 되긁기 글의 주 단위 뽑기(결정 18, 2026-12-03). 되긁기 묶음 pull 은 글을 저장만 하고 뽑기를 미룬다
// (extraction_state 'deferred'). 한 주(7일)를 다 받으면 그 주의 미룬 글을 새 '주 pull'(trigger 'week')로
// 옮겨 담아 그 pull 로 한 번 뽑는다 — 승인·원문 찾기·보존 정리는 지금처럼 pull 의 글로 한다.
// 8주면 8번. 한 번에 넣는 글이 SlackWeekMaxRunes 를 넘으면 그 주를 여러 주 pull 로 나눈다.

const (
	// TriggerWeek: a pull that holds one week of backfilled messages for one extraction.
	TriggerWeek = "week"
	// ExtractionDeferred: a backfill chunk pull whose messages wait for their week's extraction.
	ExtractionDeferred = "deferred"
	// SlackWeekMaxRunes [제안값]: the most message text one extraction takes. 실측 평균 79자 × 한 주 약 430건
	// ≈ 3만 4천 자가 한 번에 들어간다; 넘으면 나눈다(모델 입력 한도 안쪽, 6만 자).
	SlackWeekMaxRunes = 60000
)

// DeferSlackPull marks a backfill chunk pull: its extraction waits for the week.
func (s *SQLiteStore) DeferSlackPull(ctx context.Context, pullID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE slack_pulls SET extraction_state = ? WHERE id = ?`, ExtractionDeferred, pullID)
	return wrapErr("defer slack pull", err)
}

// LastSlackBackfill is the member's newest backfill range, open or finished
// (nil = none). DoneAt is set once it was read to the end.
func (s *SQLiteStore) LastSlackBackfill(ctx context.Context, memberID string) (*SlackResume, *string, error) {
	r := SlackResume{MemberID: memberID}
	var before, beforeTS, done sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT reason, days, read_before, read_before_ts, opened_at, done_at FROM slack_resume
		WHERE member_id = ? AND reason = ?`, memberID, ResumeBackfill).Scan(&r.Reason, &r.Days, &before, &beforeTS, &r.OpenedAt, &done)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, wrapErr("last slack backfill", err)
	}
	if before.Valid {
		r.ReadBefore = &before.String
	}
	if beforeTS.Valid {
		r.ReadBeforeTS = &beforeTS.String
	}
	if done.Valid {
		return &r, &done.String, nil
	}
	return &r, nil, nil
}

// MakeSlackWeek moves the member's deferred messages posted in [from, to)
// (zero = open end) into new week pulls of runID, at most SlackWeekMaxRunes
// of text each, and returns their ids (none when the week has no deferred
// message). When the week needs more pulls than maxParts, nothing is moved
// (the daily cap has no room yet; it is tried again later).
func (s *SQLiteStore) MakeSlackWeek(ctx context.Context, memberID, runID string, from, to time.Time, maxParts int) ([]string, error) {
	var ids []string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		q := `SELECT m.id, COALESCE(m.text, '') FROM slack_messages m JOIN slack_pulls p ON p.id = m.pull_id
			WHERE m.member_id = ? AND p.extraction_state = ? AND m.posted_at >= ?`
		args := []any{memberID, ExtractionDeferred, formatTime(from)}
		if !to.IsZero() {
			q += ` AND m.posted_at < ?`
			args = append(args, formatTime(to))
		}
		rows, err := tx.QueryContext(ctx, q+` ORDER BY m.posted_at, m.ts`, args...)
		if err != nil {
			return fmt.Errorf("week messages: %w", err)
		}
		var parts [][]string
		size := 0
		for rows.Next() {
			var id, text string
			if err := rows.Scan(&id, &text); err != nil {
				rows.Close()
				return fmt.Errorf("scan week message: %w", err)
			}
			n := utf8.RuneCountInString(text) + 2 // the separator
			if len(parts) == 0 || size > 0 && size+n > SlackWeekMaxRunes {
				parts, size = append(parts, nil), 0
			}
			parts[len(parts)-1] = append(parts[len(parts)-1], id)
			size += n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("week messages: %w", err)
		}
		if len(parts) == 0 || len(parts) > maxParts {
			return nil
		}
		at := formatTime(s.now())
		for _, part := range parts {
			id := NewID(s.now())
			if _, err := tx.ExecContext(ctx, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, fetched, new_count, started_at, finished_at)
				VALUES (?, ?, ?, ?, 7, ?, ?, ?, ?)`, id, runID, memberID, TriggerWeek, len(part), len(part), at, at); err != nil {
				return wrapErr("week pull", err)
			}
			for _, mid := range part {
				if _, err := tx.ExecContext(ctx, `UPDATE slack_messages SET pull_id = ? WHERE id = ?`, id, mid); err != nil {
					return wrapErr("week message", err)
				}
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}
