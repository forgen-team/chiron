package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// 슬랙 이어 받기(028). 수집기는 한 실행에 팀원마다 글 slackpull.MaxMessages 개까지만 읽으므로,
// 다 못 읽은 범위를 팀원마다 한 줄 남긴다. 줄이 열려 있으면 다음 실행이 주기를 기다리지 않고
// 그 범위를 이어 읽는다: 첫날은 열린 날(서버 날짜) - Days, ReadBefore 가 있으면 그 날 전까지.

// Slack resume reasons.
const (
	ResumeBackfill = "backfill" // 팀원 추가의 되긁기(BackfillDays)
	ResumeCap      = "cap"      // 한 실행의 상한에 걸려 남은 범위
	ResumeRetry    = "retry"    // 속도 제한 등으로 실패한 읽기
)

// SlackResumeWindow [제안값]: an open resume that has not finished within a
// week closes itself (a member who keeps failing is not read every hour forever).
const SlackResumeWindow = 7 * 24 * time.Hour

// SlackResume is a member's open read range.
type SlackResume struct {
	MemberID   string
	Reason     string
	Days       int
	ReadBefore *string // YYYY-MM-DD: read only days before this (nil = through today)
	// ReadBeforeTS (029): the oldest message time read so far in this range;
	// the collector skips results at or after it (nil = the day only).
	ReadBeforeTS *string
	OpenedAt     string
}

// Since is the first day to read (YYYY-MM-DD, local): the opening day - Days.
func (r SlackResume) Since() string {
	at, err := time.Parse(TimeLayout, r.OpenedAt)
	if err != nil {
		at = time.Now()
	}
	return at.Local().AddDate(0, 0, -r.Days).Format("2006-01-02")
}

// SlackResumeOf is the member's open resume (nil when none, finished or older than SlackResumeWindow).
func (s *SQLiteStore) SlackResumeOf(ctx context.Context, memberID string) (*SlackResume, error) {
	r := SlackResume{MemberID: memberID}
	var before, beforeTS sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT reason, days, read_before, read_before_ts, opened_at FROM slack_resume
		WHERE member_id = ? AND done_at IS NULL AND opened_at >= ?`, memberID, formatTime(s.now().Add(-SlackResumeWindow))).
		Scan(&r.Reason, &r.Days, &before, &beforeTS, &r.OpenedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("slack resume", err)
	}
	if before.Valid {
		r.ReadBefore = &before.String
	}
	if beforeTS.Valid {
		r.ReadBeforeTS = &beforeTS.String
	}
	return &r, nil
}

// OpenSlackResume (re)opens the member's range: days back from now, before
// readBefore (nil = through today) and, within that day, before beforeTS ("" = none).
func (s *SQLiteStore) OpenSlackResume(ctx context.Context, memberID, reason string, days int, readBefore *string, beforeTS string) error {
	return openSlackResume(ctx, s.db, memberID, reason, days, readBefore, beforeTS, s.now())
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func openSlackResume(ctx context.Context, db execer, memberID, reason string, days int, readBefore *string, beforeTS string, now time.Time) error {
	at := formatTime(now)
	_, err := db.ExecContext(ctx, `INSERT INTO slack_resume (member_id, reason, days, read_before, read_before_ts, opened_at, updated_at) VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, ?)
		ON CONFLICT (member_id) DO UPDATE SET reason = excluded.reason, days = excluded.days, read_before = excluded.read_before,
			read_before_ts = excluded.read_before_ts, opened_at = excluded.opened_at, updated_at = excluded.updated_at, done_at = NULL`,
		memberID, reason, days, readBefore, beforeTS, at, at)
	return wrapErr("open slack resume", err)
}

// AdvanceSlackResume moves the open range's end back: the next run reads days
// before readBefore and, within that day, messages before beforeTS ("" = the whole day).
func (s *SQLiteStore) AdvanceSlackResume(ctx context.Context, memberID, readBefore, beforeTS string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE slack_resume SET read_before = ?, read_before_ts = NULLIF(?, ''), updated_at = ? WHERE member_id = ? AND done_at IS NULL`,
		readBefore, beforeTS, formatTime(s.now()), memberID)
	return wrapErr("advance slack resume", err)
}

// CloseSlackResume marks the member's range read to the end.
func (s *SQLiteStore) CloseSlackResume(ctx context.Context, memberID string) error {
	at := formatTime(s.now())
	_, err := s.db.ExecContext(ctx, `UPDATE slack_resume SET done_at = ?, updated_at = ? WHERE member_id = ? AND done_at IS NULL`, at, at, memberID)
	return wrapErr("close slack resume", err)
}
