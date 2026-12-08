package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// 슬랙 사용자 목록과 '서로 부른 횟수'(014).
// 팀원 추가 화면이 슬랙 사용자를 검색하고(이름·표시명·이메일), 검색어가 없으면
// 최근 90일 서로 부른 횟수로 후보를 위에서부터 보인다. 횟수는 " 후보 목록"
// 에만 쓴다 — 팀원 비교·순위가 아니므로 팀원 화면·오늘·셸 카드·내보내기에는 내지 않는다
// (principles.TestSuggestionCountsStayOnSuggestions).

// settingSlackPeopleSyncedAt is when the collector last uploaded the whole directory.
const settingSlackPeopleSyncedAt = "slack_people_synced_at"

// settingSlackPeopleEnabled is the separate switch "슬랙 사람 목록·호출 횟수" (리드 결정
// 2026-11-28): off by default — also for an owner who already switched 팀원 글 가져오기 on.
const settingSlackPeopleEnabled = "slack_people_enabled"

// TuningSlackPeople is the tuning_log target of the switch.
const TuningSlackPeople = "slack_people"

// SlackPeopleEnabled reads the switch (false when unset).
func (s *SQLiteStore) SlackPeopleEnabled(ctx context.Context) (bool, error) {
	v, _, err := getSetting(ctx, s.db, settingSlackPeopleEnabled)
	return v == "1", err
}

// SetSlackPeopleEnabled turns the switch on or off and logs it. Turning it
// off removes the directory, the counts and the sync time at once: nothing is
// collected any more, so nothing collected is kept (모으지 않기로 하면 남기지 않는다).
func (s *SQLiteStore) SetSlackPeopleEnabled(ctx context.Context, on bool) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		v, _, err := getSetting(ctx, tx, settingSlackPeopleEnabled)
		if err != nil {
			return err
		}
		before := v == "1"
		if err := putSetting(ctx, tx, settingSlackPeopleEnabled, boolText(on)); err != nil {
			return err
		}
		if !on {
			for _, q := range []string{`DELETE FROM slack_people`, `DELETE FROM slack_mentions`, `DELETE FROM pseudonym_entries WHERE slack_user_id IS NOT NULL`, `DELETE FROM settings WHERE key = '` + settingSlackPeopleSyncedAt + `'`} {
				if _, err := tx.ExecContext(ctx, q); err != nil {
					return fmt.Errorf("slack people off: %w", err)
				}
			}
		}
		if before == on {
			return nil
		}
		return s.logTuning(ctx, tx, TuningSlackPeople, map[string]bool{"enabled": before}, map[string]bool{"enabled": on}, "")
	})
	if err != nil || on {
		return err
	}
	return s.compact(ctx) // removed rows do not linger in free pages or the WAL
}

// Mention directions (slack_mentions.direction).
const (
	MentionOut = "out" // 내가 부름: <@그 사람> 이 든 내 메시지
	MentionIn  = "in"  // 나를 부름: <@나> 가 든 그 사람 메시지
)

// SlackPerson is one workspace person of the Slack directory (no bots,
// deleted users, guests or the owner — the collector filters them).
type SlackPerson struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Title       string `json:"title,omitempty"`
	Email       string `json:"email,omitempty"`
	ImageURL    string `json:"imageUrl,omitempty"`
}

// SlackPersonView is a search result: MemberID is set when a member already
// has this Slack user id (the screen says 이미 팀원).
type SlackPersonView struct {
	SlackPerson
	MemberID *string `json:"memberId"`
}

// SlackMention is one counted pair (상대 · 방향 · 횟수). No message text.
type SlackMention struct {
	User      string `json:"user"`
	Direction string `json:"direction"`
	Times     int    `json:"times"`
}

// SlackSuggestion is a suggested person with the two counts — only the
// suggestions endpoint returns it.
type SlackSuggestion struct {
	SlackPerson
	MentionedByMe int `json:"mentionedByMe"`
	MentionedMe   int `json:"mentionedMe"`
}

// SaveSlackPeople stores one part of a directory upload of run runID. The
// final part removes the people the run did not see and records the sync time.
func (s *SQLiteStore) SaveSlackPeople(ctx context.Context, runID string, people []SlackPerson, final bool) error {
	now := formatTime(s.now())
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, p := range people {
			_, err := tx.ExecContext(ctx, `INSERT INTO slack_people (id, name, display_name, title, email, image_url, run_id, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (id) DO UPDATE SET name = excluded.name, display_name = excluded.display_name, title = excluded.title,
					email = excluded.email, image_url = excluded.image_url, run_id = excluded.run_id, updated_at = excluded.updated_at`,
				p.ID, p.Name, nullIfEmpty(p.DisplayName), nullIfEmpty(p.Title), nullIfEmpty(p.Email), nullIfEmpty(p.ImageURL), runID, now)
			if err != nil {
				return fmt.Errorf("save slack person: %w", err)
			}
		}
		if !final {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM slack_people WHERE run_id <> ?`, runID); err != nil {
			return fmt.Errorf("drop old slack people: %w", err)
		}
		// 사람 목록이 바뀐 만큼 가명 사전의 '슬랙에서 자동' 표기도 맞춘다.
		if err := syncSlackPseudonyms(ctx, tx, s); err != nil {
			return err
		}
		return putSetting(ctx, tx, settingSlackPeopleSyncedAt, now)
	})
}

// SlackPeopleSyncedAt is when the directory was last uploaded in full (nil = never).
func (s *SQLiteStore) SlackPeopleSyncedAt(ctx context.Context) (*string, error) {
	v, ok, err := getSetting(ctx, s.db, settingSlackPeopleSyncedAt)
	if err != nil || !ok {
		return nil, err
	}
	return &v, nil
}

// CountSlackPeople is how many people the directory holds.
func (s *SQLiteStore) CountSlackPeople(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM slack_people`).Scan(&n)
	return n, wrapErr("count slack people", err)
}

// ReplaceSlackMentions replaces every count with this period's counts.
func (s *SQLiteStore) ReplaceSlackMentions(ctx context.Context, since, until string, counts []SlackMention) error {
	now := formatTime(s.now())
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM slack_mentions`); err != nil {
			return fmt.Errorf("clear slack mentions: %w", err)
		}
		for _, c := range counts {
			_, err := tx.ExecContext(ctx, `INSERT INTO slack_mentions (slack_user_id, direction, times, since, until, updated_at)
				VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (slack_user_id, direction) DO UPDATE SET times = excluded.times`,
				c.User, c.Direction, c.Times, since, until, now)
			if err != nil {
				return fmt.Errorf("save slack mention: %w", err)
			}
		}
		return nil
	})
}

const slackPersonColumns = `p.id, p.name, COALESCE(p.display_name, ''), COALESCE(p.title, ''), COALESCE(p.email, ''), COALESCE(p.image_url, '')`

func scanSlackPerson(p *SlackPerson) []any {
	return []any{&p.ID, &p.Name, &p.DisplayName, &p.Title, &p.Email, &p.ImageURL}
}

// likeEscape makes q a LIKE pattern part (\ escapes % _ \).
func likeEscape(q string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
}

// SearchSlackPeople finds people by name, display name or email (by name,
// not by any count), at most limit, each with the member who has that id.
func (s *SQLiteStore) SearchSlackPeople(ctx context.Context, q string, limit int) ([]SlackPersonView, error) {
	pat := "%" + likeEscape(strings.ToLower(strings.TrimSpace(q))) + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT `+slackPersonColumns+`,
		(SELECT m.id FROM members m WHERE TRIM(m.slack_name) = p.id ORDER BY m.archived_at IS NOT NULL, m.id LIMIT 1)
		FROM slack_people p
		WHERE LOWER(p.name) LIKE ? ESCAPE '\' OR LOWER(COALESCE(p.display_name, '')) LIKE ? ESCAPE '\' OR LOWER(COALESCE(p.email, '')) LIKE ? ESCAPE '\'
		ORDER BY p.name, p.id LIMIT ?`, pat, pat, pat, limit)
	if err != nil {
		return nil, fmt.Errorf("search slack people: %w", err)
	}
	defer rows.Close()
	out := []SlackPersonView{}
	for rows.Next() {
		var v SlackPersonView
		if err := rows.Scan(append(scanSlackPerson(&v.SlackPerson), &v.MemberID)...); err != nil {
			return nil, fmt.Errorf("scan slack person: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SuggestedSlackPeople lists directory people with any count, most counts
// (both directions) first, then by name — without anyone who already is a
// member (archived members too: they come back by 되돌리기, not by adding).
func (s *SQLiteStore) SuggestedSlackPeople(ctx context.Context, limit int) ([]SlackSuggestion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+slackPersonColumns+`,
		COALESCE(SUM(CASE WHEN c.direction = 'out' THEN c.times END), 0),
		COALESCE(SUM(CASE WHEN c.direction = 'in' THEN c.times END), 0)
		FROM slack_people p JOIN slack_mentions c ON c.slack_user_id = p.id
		WHERE NOT EXISTS (SELECT 1 FROM members m WHERE TRIM(m.slack_name) = p.id)
		GROUP BY p.id
		ORDER BY SUM(c.times) DESC, p.name, p.id LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("suggested slack people: %w", err)
	}
	defer rows.Close()
	out := []SlackSuggestion{}
	for rows.Next() {
		var v SlackSuggestion
		if err := rows.Scan(append(scanSlackPerson(&v.SlackPerson), &v.MentionedByMe, &v.MentionedMe)...); err != nil {
			return nil, fmt.Errorf("scan slack suggestion: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// purgeSlackPerson removes the directory row and counts of the member's
// Slack user id (팀원 삭제: no string of the member is left; the next
// directory sync brings back only the Slack profile, nothing about the member).
func purgeSlackPerson(ctx context.Context, tx *sql.Tx, memberID string) error {
	var slackID sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT TRIM(slack_name) FROM members WHERE id = ?`, memberID).Scan(&slackID); err != nil {
		return fmt.Errorf("member slack id: %w", err)
	}
	if !slackID.Valid || slackID.String == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM slack_people WHERE id = ?`, slackID.String); err != nil {
		return fmt.Errorf("delete slack person: %w", err)
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM slack_mentions WHERE slack_user_id = ?`, slackID.String)
	return wrapErr("delete slack mentions", err)
}

// exportSkipped are tables left out of the JSON export: the Slack directory
// is a cache the collector rebuilds, and the mention counts stay on the
// suggestions screen only.
var exportSkipped = map[string]bool{"schema_migrations": true, "slack_people": true, "slack_mentions": true, "pseudonym_slack_skips": true,
	"code_host_catalog": true, "code_host_catalog_sync": true}

// exportWhere leaves the Slack directory out of tables that also hold other
// rows: the '슬랙에서 자동' dictionary entries are a copy of slack_people.
var exportWhere = map[string]string{"pseudonym_entries": "slack_user_id IS NULL"}
