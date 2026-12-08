package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

// 되긁기(024, v5 ④): 팀원을 추가하면 슬랙·GitHub·Jira 에서 지난 BackfillDays(8주)를 한 번 읽고, 슬랙 글에서
// '확인할 초안'(근거 후보)을 뽑는다. 팀원 추가 창이 네 줄로 진행을 보인다.
// GitHub·Jira 는 backfill_requests 에 상태를 두고(수집기가 올리면 닫힘), 슬랙은 이어 받기(slack_resume,
// 028)가 범위를 맡아 한 실행에 다 못 읽으면 다음 실행이 이어 읽는다. 슬랙과 초안의 진행은
// slack_pulls·slack_resume·evidence_candidates 에서 읽을 때 계산한다.

// Backfill step states.
const (
	BackfillPending = "pending" // 아직(수집기 대기)
	BackfillRunning = "running" // 읽는 중
	BackfillDone    = "done"
	BackfillFailed  = "failed"
	BackfillOff     = "off" // 연결 안 됨·계정 없음 — 읽지 않음
)

// backfillWindow: a waiting backfill step gives up after this long (the
// collector's pending 2h + running 30m of '지금 가져오기', slackpull).
const backfillWindow = 150 * time.Minute

// slackUserID is slackpull.ValidUserID (store cannot import slackpull).
var slackUserID = regexp.MustCompile(`^[UW][A-Z0-9]{6,20}$`)

func validSlackUserID(id string) bool { return slackUserID.MatchString(strings.TrimSpace(id)) }

func waiting(state string) bool { return state == BackfillPending || state == BackfillRunning }

// BackfillStep is one line of the progress.
type BackfillStep struct {
	Key     string `json:"key"` // slack | github | jira | drafts
	State   string `json:"state"`
	Count   int    `json:"count"`             // 글·PR·이슈·초안 수
	Reviews int    `json:"reviews,omitempty"` // github: 리뷰 수
	Error   string `json:"error,omitempty"`
}

// Backfill is GET /v1/members/{id}/backfill. State "none" = never requested.
type Backfill struct {
	State       string         `json:"state"` // none | running | done
	Days        int            `json:"days"`
	RequestedAt *string        `json:"requestedAt"`
	Steps       []BackfillStep `json:"steps"`
}

// StartBackfill records the BackfillDays read of a new member. Sources without a
// reading scope or without an account (or an e-mail to find one) are off.
// Slack runs through '지금 가져오기' (the caller requests it).
func (s *SQLiteStore) StartBackfill(ctx context.Context, memberID string) error {
	set, err := s.ActivitySettings(ctx)
	if err != nil {
		return err
	}
	members, err := activityMembers(ctx, s.db)
	if err != nil {
		return err
	}
	gh, jira := BackfillOff, BackfillOff
	for _, m := range members {
		if m.id != memberID {
			continue
		}
		if set.GitHubOn() && (m.github != "" || m.email != "") {
			gh = BackfillPending
		}
		if set.JiraOn() && (m.jira != "" || m.email != "") {
			jira = BackfillPending
		}
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		_, err := tx.ExecContext(ctx, `INSERT INTO backfill_requests (member_id, days, requested_at, github_state, jira_state)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (member_id) DO UPDATE SET days = excluded.days, requested_at = excluded.requested_at,
			github_state = excluded.github_state, jira_state = excluded.jira_state, github_prs = 0, github_reviews = 0, jira_count = 0, error = NULL`,
			memberID, BackfillDays, formatTime(now), gh, jira)
		if err != nil {
			return wrapErr("start backfill", err)
		}
		return openSlackResume(ctx, tx, memberID, ResumeBackfill, BackfillDays, nil, "", now)
	})
}

// closeBackfillSource closes the waiting GitHub or Jira step with the counts
// read so far (or the error code).
func closeBackfillSource(ctx context.Context, tx *sql.Tx, memberID, src, code string, now time.Time) error {
	col := map[string]string{"g": "github_state", "j": "jira_state"}[src]
	var state string
	err := tx.QueryRowContext(ctx, `SELECT `+col+` FROM backfill_requests WHERE member_id = ?`, memberID).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !waiting(state) {
		return nil
	}
	if err != nil {
		return wrapErr("backfill state", err)
	}
	next := BackfillDone
	if code != "" {
		next = BackfillFailed
	}
	from := formatTime(now.AddDate(0, 0, -BackfillDays))
	if src == "g" {
		_, err = tx.ExecContext(ctx, `UPDATE backfill_requests SET github_state = ?, error = COALESCE(NULLIF(?, ''), error),
			github_prs = (SELECT COUNT(DISTINCT place || ext_key) FROM activity_events WHERE member_id = ? AND source = 'g'
				AND kind IN ('pr_opened', 'pr_merged', 'pr_closed') AND at >= ?),
			github_reviews = (SELECT COUNT(*) FROM activity_events WHERE member_id = ? AND source = 'g' AND kind = 'review' AND at >= ?)
			WHERE member_id = ?`, next, code, memberID, from, memberID, from, memberID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE backfill_requests SET jira_state = ?, error = COALESCE(NULLIF(?, ''), error),
			jira_count = (SELECT COUNT(DISTINCT ext_key) FROM activity_events WHERE member_id = ? AND source = 'j' AND at >= ?)
			WHERE member_id = ?`, next, code, memberID, from, memberID)
	}
	return wrapErr("close backfill", err)
}

// MemberBackfill is the progress of the member's backfill (none = never requested).
func (s *SQLiteStore) MemberBackfill(ctx context.Context, memberID string) (Backfill, error) {
	if err := memberExists(ctx, s.db, memberID); err != nil {
		return Backfill{}, err
	}
	var b Backfill
	var requested string
	gh := BackfillStep{Key: "github"}
	jira := BackfillStep{Key: "jira"}
	var code sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT days, requested_at, github_state, github_prs, github_reviews, jira_state, jira_count, error
		FROM backfill_requests WHERE member_id = ?`, memberID).
		Scan(&b.Days, &requested, &gh.State, &gh.Count, &gh.Reviews, &jira.State, &jira.Count, &code)
	if errors.Is(err, sql.ErrNoRows) {
		return Backfill{State: "none", Days: BackfillDays, Steps: []BackfillStep{}}, nil
	}
	if err != nil {
		return Backfill{}, wrapErr("member backfill", err)
	}
	b.RequestedAt = &requested
	at, _ := time.Parse(TimeLayout, requested)
	expired := s.now().Sub(at) > backfillWindow
	for _, st := range []*BackfillStep{&gh, &jira} {
		if st.State == BackfillFailed {
			st.Error = code.String
		}
		if waiting(st.State) && expired {
			st.State, st.Error = BackfillFailed, "collector_no_pickup"
		}
	}
	// 꺼짐: 읽는 범위가 없으면 '연결 안 됨', 범위는 있는데 계정·이메일이 없으면 no_account('계정 없음').
	set, err := s.ActivitySettings(ctx)
	if err != nil {
		return Backfill{}, err
	}
	members, err := activityMembers(ctx, s.db)
	if err != nil {
		return Backfill{}, err
	}
	for _, m := range members {
		if m.id != memberID {
			continue
		}
		if gh.State == BackfillOff && set.GitHubOn() && m.github == "" && m.email == "" {
			gh.Error = "no_account"
		}
		if jira.State == BackfillOff && set.JiraOn() && m.jira == "" && m.email == "" {
			jira.Error = "no_account"
		}
	}
	slack, drafts, err := s.slackBackfillSteps(ctx, memberID, requested, expired)
	if err != nil {
		return Backfill{}, err
	}
	b.Steps = []BackfillStep{slack, gh, jira, drafts}
	b.State = BackfillDone
	for _, st := range b.Steps {
		if waiting(st.State) {
			b.State = BackfillRunning
		}
	}
	return b, nil
}

// slackBackfillSteps reads the Slack and drafts lines from the member's first
// collector pull since the request.
func (s *SQLiteStore) slackBackfillSteps(ctx context.Context, memberID, requested string, expired bool) (BackfillStep, BackfillStep, error) {
	slack := BackfillStep{Key: "slack", State: BackfillOff}
	drafts := BackfillStep{Key: "drafts", State: BackfillOff}
	set, err := s.SlackSettings(ctx)
	if err != nil {
		return slack, drafts, err
	}
	var slackID sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT slack_name FROM members WHERE id = ?`, memberID).Scan(&slackID); err != nil {
		return slack, drafts, wrapErr("backfill slack id", err)
	}
	if !set.Enabled || !validSlackUserID(slackID.String) {
		return slack, drafts, nil
	}
	slack.State, drafts.State = BackfillPending, BackfillPending
	var p struct {
		id                 string
		fetched, newCount  int
		called             bool
		finished, code, ex sql.NullString
	}
	err = s.db.QueryRowContext(ctx, `SELECT id, fetched, new_count, called, finished_at, error_code, extraction_state FROM slack_pulls
		WHERE member_id = ? AND trigger = ? AND started_at >= ? ORDER BY started_at, id LIMIT 1`, memberID, TriggerCollector, requested).
		Scan(&p.id, &p.fetched, &p.newCount, &p.called, &p.finished, &p.code, &p.ex)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if expired {
			slack.State, slack.Error = BackfillFailed, "collector_no_pickup"
			drafts.State = BackfillOff
		}
		return slack, drafts, nil
	case err != nil:
		return slack, drafts, wrapErr("backfill pull", err)
	}
	// 이어 받기: 첫 실행 뒤에도 범위가 열려 있으면(상한·실패) 읽는 중이고, 수는 그동안 받은 글을 모두 센다.
	var total int
	var open bool
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(fetched), 0), EXISTS (SELECT 1 FROM slack_resume r WHERE r.member_id = ?
			AND r.reason = ? AND r.done_at IS NULL AND r.opened_at >= ? AND r.opened_at >= ?)
		FROM slack_pulls WHERE member_id = ? AND trigger = ? AND started_at >= ?`,
		memberID, ResumeBackfill, requested, formatTime(s.now().Add(-SlackResumeWindow)), memberID, TriggerCollector, requested).Scan(&total, &open); err != nil {
		return slack, drafts, wrapErr("backfill slack total", err)
	}
	slack.Count = total
	switch {
	case !p.finished.Valid || open:
		slack.State = BackfillRunning
		return slack, drafts, nil
	case p.code.Valid:
		slack.State, slack.Error = BackfillFailed, p.code.String
		drafts.State = BackfillOff
		return slack, drafts, nil
	}
	slack.State = BackfillDone
	if p.ex.String == ExtractionDeferred {
		drafts, err = s.weekDraftsStep(ctx, memberID, requested)
		return slack, drafts, err
	}
	drafts, err = s.draftsStep(ctx, p.id, p.newCount, p.called, p.ex.String)
	return slack, drafts, err
}

// weekDraftsStep: the week extractions of the backfill (주 단위 뽑기) — running
// while deferred messages wait or a week is being extracted, done with the
// candidates of all weeks. A week that failed, was held or hit the daily cap shows as failed.
func (s *SQLiteStore) weekDraftsStep(ctx context.Context, memberID, requested string) (BackfillStep, error) {
	st := BackfillStep{Key: "drafts"}
	var waiting, open, failed int
	err := s.db.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM slack_messages m JOIN slack_pulls p ON p.id = m.pull_id WHERE m.member_id = ? AND p.extraction_state = ?),
			(SELECT COUNT(*) FROM slack_pulls WHERE member_id = ? AND trigger = ? AND started_at >= ? AND error_code IS NULL AND COALESCE(extraction_state, '') NOT IN (?, ?, ?)),
			(SELECT COUNT(*) FROM slack_pulls WHERE member_id = ? AND trigger = ? AND started_at >= ? AND (error_code IS NOT NULL OR extraction_state IN (?, ?))),
			(SELECT COUNT(*) FROM evidence_candidates c JOIN slack_pulls p ON c.source_kind = ? AND c.source_id = p.id
				WHERE p.member_id = ? AND p.trigger = ? AND p.started_at >= ?)`,
		memberID, ExtractionDeferred,
		memberID, TriggerWeek, requested, ExtractionDone, ExtractionFailed, SlackExtractionHeld,
		memberID, TriggerWeek, requested, ExtractionFailed, SlackExtractionHeld,
		SourceSlack, memberID, TriggerWeek, requested).Scan(&waiting, &open, &failed, &st.Count)
	if err != nil {
		return st, wrapErr("backfill week drafts", err)
	}
	switch {
	case waiting > 0 || open > 0:
		st.State = BackfillRunning
	case failed > 0:
		st.State, st.Error = BackfillFailed, ExtractionFailed
	default:
		st.State = BackfillDone
	}
	return st, nil
}

// draftsStep: the extraction of the backfill pull — done with the candidates it made.
func (s *SQLiteStore) draftsStep(ctx context.Context, pullID string, newCount int, called bool, extraction string) (BackfillStep, error) {
	st := BackfillStep{Key: "drafts"}
	switch {
	case newCount == 0:
		st.State = BackfillDone
	case extraction == ExtractionDone:
		st.State = BackfillDone
		err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM evidence_candidates WHERE source_kind = ? AND source_id = ?`,
			SourceSlack, pullID).Scan(&st.Count)
		if err != nil {
			return st, wrapErr("backfill drafts", err)
		}
	case extraction == ExtractionFailed || extraction == SlackExtractionHeld:
		st.State, st.Error = BackfillFailed, extraction
	case !called:
		st.State, st.Error = BackfillFailed, "daily_cap" // 하루 상한 — 나중에 '다시 뽑기'
	default:
		st.State = BackfillRunning
	}
	return st, nil
}
