package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/forgen-team/chiron/internal/i18n"
)

// 1:1 준비 → 진행 → 후속(025, v5 ⑤). 한 면담(meetings 한 줄)에 이야깃거리(팀원 안건·이야기할 것),
// 진행의 안건 체크, 나만 보는 메모를 붙인다. 함께 보는 메모는 면담 기록(raw_note) 그대로다.
// 이야기할 것은 준비 중인 1:1 을 열 때 활동(024)·요즘 변화(023)에서 채운다 — 리드가 빼면 다시 채우지 않는다.
// 마치면 체크하지 않은 안건·적은 주제는 다음 1:1 로 넘어간다(채운 줄은 다음 1:1 에서 새로 채운다).

// Topic sections and the free-text limit.
const (
	TopicMember     = "member"
	TopicTalk       = "talk"
	topicMaxText    = 300
	privateNoteMax  = 20000
	topicReviewWait = 48 * time.Hour // [제안값] 리뷰 요청이 이만큼 기다리면 이야기할 것으로
	topicAutoMax    = 2              // [제안값] 출처마다 채우는 줄 수
	meetingSinceMax = 6              // [제안값] '그 사이' 줄 수
	meetingSinceDef = 30             // 지난 1:1 이 없으면 30일
)

// MeetingTopic is one line of 팀원 안건 or 이야기할 것.
type MeetingTopic struct {
	ID            string  `json:"id"`
	Section       string  `json:"section"` // member | talk
	Source        string  `json:"source"`  // s | g | j | m | l
	Kind          string  `json:"kind"`    // note | review_waiting | jira_moved | lately
	Text          string  `json:"text"`
	Ref           *string `json:"ref"`
	Place         *string `json:"place"`
	State         *string `json:"state"`
	URL           *string `json:"url"`
	FromMeetingID *string `json:"fromMeetingId"`
	FromDay       *string `json:"fromDay"` // 넘어온 1:1 의 날짜
	Removed       bool    `json:"removed"`
}

// MeetingFilled counts what was read since the last 1:1 (준비 맨 위 줄).
type MeetingFilled struct {
	Slack  int `json:"slack"`
	GitHub int `json:"github"`
	Jira   int `json:"jira"`
}

// MeetingTalk is GET /v1/meetings/{mid}/talk.
type MeetingTalk struct {
	MeetingID   string          `json:"meetingId"`
	Status      string          `json:"status"`
	Since       *string         `json:"since"` // 지난 1:1 날짜(없으면 null — 30일)
	Filled      MeetingFilled   `json:"filled"`
	Sources     ActivitySources `json:"sources"`
	Gaps        []string        `json:"gaps"`
	SinceItems  []ActivityItem  `json:"sinceItems"`
	Topics      []MeetingTopic  `json:"topics"`
	Checks      []string        `json:"checks"`
	PrivateNote *string         `json:"privateNote"`
}

// MeetingFinish is the result of finishing a 1:1.
type MeetingFinish struct {
	Meeting       Meeting `json:"meeting"`
	NextMeetingID string  `json:"nextMeetingId"`
	Carried       int     `json:"carried"`
}

// MeetingTalk reads the 1:1's topics, checks and private note; a planned 1:1 is filled first.
func (s *SQLiteStore) MeetingTalk(ctx context.Context, meetingID string) (MeetingTalk, error) {
	m, err := s.GetMeeting(ctx, meetingID)
	if err != nil {
		return MeetingTalk{}, err
	}
	member, err := s.GetMember(ctx, m.MemberID)
	if err != nil {
		return MeetingTalk{}, err
	}
	since, err := previousHeld(ctx, s.db, m)
	if err != nil {
		return MeetingTalk{}, err
	}
	from := formatTime(s.now().AddDate(0, 0, -meetingSinceDef))
	if since != nil {
		from = *since
	}
	if m.Status == MeetingPlanned {
		if err := s.fillTopics(ctx, m, from); err != nil {
			return MeetingTalk{}, err
		}
	}
	out := MeetingTalk{MeetingID: m.ID, Status: m.Status, Since: since, Topics: []MeetingTopic{}, Checks: []string{}, SinceItems: []ActivityItem{}}
	if out.Sources, out.Gaps, err = s.activityGaps(ctx, member); err != nil {
		return MeetingTalk{}, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT private_note FROM meetings WHERE id = ?`, m.ID).Scan(&out.PrivateNote); err != nil {
		return MeetingTalk{}, wrapErr("private note", err)
	}
	if out.Topics, err = meetingTopics(ctx, s.db, m.ID); err != nil {
		return MeetingTalk{}, err
	}
	if out.Checks, err = agendaChecks(ctx, s.db, m.ID); err != nil {
		return MeetingTalk{}, err
	}
	if err := s.sinceActivity(ctx, m.MemberID, from, &out); err != nil {
		return MeetingTalk{}, err
	}
	return out, nil
}

// previousHeld is the day of the member's last held 1:1 before this one (nil = none).
func previousHeld(ctx context.Context, q queryer, m Meeting) (*string, error) {
	var day sql.NullString
	err := q.QueryRowContext(ctx, `SELECT MAX(held_at) FROM meetings WHERE member_id = ? AND id <> ?
		AND status IN ('held', 'recorded') AND held_at IS NOT NULL AND (? IS NULL OR held_at < ?)`,
		m.MemberID, m.ID, m.HeldAt, m.HeldAt).Scan(&day)
	if err != nil {
		return nil, wrapErr("previous 1:1", err)
	}
	if !day.Valid {
		return nil, nil
	}
	return &day.String, nil
}

// sinceActivity counts the activity since the last 1:1 and keeps the notable lines
// (merged PRs, Jira status changes, opened PRs — newest first).
func (s *SQLiteStore) sinceActivity(ctx context.Context, memberID, from string, out *MeetingTalk) error {
	slack, err := s.slackItems(ctx, memberID, from)
	if err != nil {
		return err
	}
	events, err := s.eventItems(ctx, memberID, from)
	if err != nil {
		return err
	}
	out.Filled.Slack = len(slack)
	for _, it := range events {
		if it.Source == "g" {
			out.Filled.GitHub++
		} else {
			out.Filled.Jira++
		}
		if (it.Kind == "pr_merged" || it.Kind == "status" || it.Kind == "pr_opened") && len(out.SinceItems) < meetingSinceMax {
			out.SinceItems = append(out.SinceItems, it)
		}
	}
	return nil
}

type autoTopic struct {
	key, source, kind, text string
	ref, place, state, url  *string
}

// fillTopics adds the 이야기할 것 lines from activity and 요즘 변화 to a planned 1:1
// and drops the filled lines that no longer hold (a removed line stays removed).
func (s *SQLiteStore) fillTopics(ctx context.Context, m Meeting, from string) error {
	auto, err := s.autoTopics(ctx, m.MemberID, from)
	if err != nil {
		return err
	}
	now := s.now()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		keep := map[string]bool{}
		for _, a := range auto {
			keep[a.key] = true
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, auto_key FROM meeting_topics WHERE meeting_id = ? AND auto_key IS NOT NULL AND removed_at IS NULL`, m.ID)
		if err != nil {
			return wrapErr("filled topics", err)
		}
		stale := []string{}
		for rows.Next() {
			var id, key string
			if err := rows.Scan(&id, &key); err != nil {
				rows.Close()
				return wrapErr("scan filled topic", err)
			}
			if !keep[key] {
				stale = append(stale, id)
			}
		}
		rows.Close()
		for _, id := range stale {
			if _, err := tx.ExecContext(ctx, `DELETE FROM meeting_topics WHERE id = ?`, id); err != nil {
				return wrapErr("drop stale topic", err)
			}
		}
		for _, a := range auto {
			pos, err := nextTopicPosition(ctx, tx, m.ID)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO meeting_topics (id, meeting_id, section, source, kind, auto_key, text, ref, place, state, url, position, created_at)
				VALUES (?, ?, 'talk', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (meeting_id, auto_key) DO NOTHING`,
				NewID(now), m.ID, a.source, a.kind, a.key, a.text, a.ref, a.place, a.state, a.url, pos, formatTime(now)); err != nil {
				return wrapErr("fill topic", err)
			}
		}
		return nil
	})
}

// autoTopics: review requests waiting two days or more, the Jira issues whose
// status changed since the last 1:1 (latest state), and 요즘 변화 when it is flagged.
func (s *SQLiteStore) autoTopics(ctx context.Context, memberID, from string) ([]autoTopic, error) {
	out := []autoTopic{}
	waitBefore := s.now().Add(-topicReviewWait).UTC().Format(time.RFC3339)
	rows, err := s.db.QueryContext(ctx, `SELECT ext_key, title, place, state, url FROM activity_events
		WHERE member_id = ? AND source = 'g' AND kind = 'review_requested' AND state = 'open' AND at <= ?
		ORDER BY at ASC LIMIT ?`, memberID, waitBefore, topicAutoMax)
	if err != nil {
		return nil, wrapErr("waiting reviews", err)
	}
	if out, err = scanAuto(rows, out, "g", "review_waiting"); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT ext_key, title, place, state, url FROM activity_events e
		WHERE member_id = ? AND source = 'j' AND kind = 'status' AND at >= ?
		AND at = (SELECT MAX(at) FROM activity_events x WHERE x.member_id = e.member_id AND x.source = 'j' AND x.kind = 'status' AND x.ext_key = e.ext_key)
		ORDER BY at DESC LIMIT ?`, memberID, from, topicAutoMax)
	if err != nil {
		return nil, wrapErr("moved issues", err)
	}
	if out, err = scanAuto(rows, out, "j", "jira_moved"); err != nil {
		return nil, err
	}
	drift, err := s.MemberDrift(ctx, memberID)
	if err != nil {
		return nil, err
	}
	if drift.State == DriftChanged {
		out = append(out, autoTopic{key: "s:lately", source: "s", kind: "lately", text: drift.Note})
	}
	return out, nil
}

func scanAuto(rows *sql.Rows, out []autoTopic, src, kind string) ([]autoTopic, error) {
	defer rows.Close()
	for rows.Next() {
		var key, title, place, state string
		var url sql.NullString
		if err := rows.Scan(&key, &title, &place, &state, &url); err != nil {
			return nil, wrapErr("scan auto topic", err)
		}
		a := autoTopic{key: src + ":" + place + ":" + key, source: src, kind: kind, text: title, ref: &key, place: &place, state: &state}
		if kind == "jira_moved" {
			a.key += ":" + state // 상태가 또 바뀌면 새 줄
		}
		if url.Valid && url.String != "" {
			a.url = &url.String
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func nextTopicPosition(ctx context.Context, q queryer, meetingID string) (int, error) {
	var pos int
	err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM meeting_topics WHERE meeting_id = ?`, meetingID).Scan(&pos)
	return pos, wrapErr("topic position", err)
}

func meetingTopics(ctx context.Context, q queryer, meetingID string) ([]MeetingTopic, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.id, t.section, t.source, t.kind, t.text, t.ref, t.place, t.state, t.url, t.from_meeting_id, f.held_at, t.removed_at IS NOT NULL
		FROM meeting_topics t LEFT JOIN meetings f ON f.id = t.from_meeting_id WHERE t.meeting_id = ? ORDER BY t.position`, meetingID)
	if err != nil {
		return nil, wrapErr("meeting topics", err)
	}
	defer rows.Close()
	out := []MeetingTopic{}
	for rows.Next() {
		var t MeetingTopic
		if err := rows.Scan(&t.ID, &t.Section, &t.Source, &t.Kind, &t.Text, &t.Ref, &t.Place, &t.State, &t.URL, &t.FromMeetingID, &t.FromDay, &t.Removed); err != nil {
			return nil, wrapErr("scan meeting topic", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func agendaChecks(ctx context.Context, q queryer, meetingID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT item_key FROM meeting_agenda_checks WHERE meeting_id = ? ORDER BY checked_at, item_key`, meetingID)
	if err != nil {
		return nil, wrapErr("agenda checks", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, wrapErr("scan agenda check", err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func cleanTopicText(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || utf8.RuneCountInString(text) > topicMaxText {
		return "", invalid("meeting.bad_topic", i18n.P("max", topicMaxText))
	}
	return text, nil
}

// AddMeetingTopic adds a line the lead wrote: 팀원 안건(section member, source m) or 이야기할 것(talk, source l).
func (s *SQLiteStore) AddMeetingTopic(ctx context.Context, meetingID, section, text string) (MeetingTopic, error) {
	if section != TopicMember && section != TopicTalk {
		return MeetingTopic{}, invalid("meeting.bad_topic_section")
	}
	text, err := cleanTopicText(text)
	if err != nil {
		return MeetingTopic{}, err
	}
	src := "l"
	if section == TopicMember {
		src = "m"
	}
	now := s.now()
	id := NewID(now)
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := openMeeting(ctx, tx, meetingID); err != nil {
			return err
		}
		pos, err := nextTopicPosition(ctx, tx, meetingID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO meeting_topics (id, meeting_id, section, source, kind, text, position, created_at)
			VALUES (?, ?, ?, ?, 'note', ?, ?, ?)`, id, meetingID, section, src, text, pos, formatTime(now))
		return wrapErr("add topic", err)
	})
	if err != nil {
		return MeetingTopic{}, err
	}
	return MeetingTopic{ID: id, Section: section, Source: src, Kind: "note", Text: text}, nil
}

// SetTopicRemoved takes a line out of the 1:1 (or back in). A written line is deleted.
func (s *SQLiteStore) SetTopicRemoved(ctx context.Context, meetingID, topicID string, removed bool) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := openMeeting(ctx, tx, meetingID); err != nil {
			return err
		}
		var auto sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT auto_key FROM meeting_topics WHERE id = ? AND meeting_id = ?`, topicID, meetingID).Scan(&auto)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return wrapErr("get topic", err)
		}
		if !auto.Valid && removed {
			_, err = tx.ExecContext(ctx, `DELETE FROM meeting_topics WHERE id = ?`, topicID)
		} else {
			var at any
			if removed {
				at = formatTime(s.now())
			}
			_, err = tx.ExecContext(ctx, `UPDATE meeting_topics SET removed_at = ? WHERE id = ?`, at, topicID)
		}
		if err != nil {
			return wrapErr("remove topic", err)
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM meeting_agenda_checks WHERE meeting_id = ? AND item_key = ?`, meetingID, "topic:"+topicID)
		return wrapErr("uncheck topic", err)
	})
}

// validAgendaKey: topic:<id> | q:<scenario id> | promise:<id>.
func validAgendaKey(key string) bool {
	kind, id, ok := strings.Cut(key, ":")
	return ok && (kind == "topic" || kind == "q" || kind == "promise") && id != "" && len(id) <= 64 && !strings.ContainsAny(id, " \n\t")
}

// SetAgendaCheck checks or unchecks one agenda line of the 1:1 (진행).
func (s *SQLiteStore) SetAgendaCheck(ctx context.Context, meetingID, key string, checked bool) error {
	if !validAgendaKey(key) {
		return invalid("meeting.bad_agenda_key")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := meetingExists(ctx, tx, meetingID); err != nil {
			return err
		}
		var err error
		if checked {
			_, err = tx.ExecContext(ctx, `INSERT INTO meeting_agenda_checks (meeting_id, item_key, checked_at) VALUES (?, ?, ?)
				ON CONFLICT DO NOTHING`, meetingID, key, formatTime(s.now()))
		} else {
			_, err = tx.ExecContext(ctx, `DELETE FROM meeting_agenda_checks WHERE meeting_id = ? AND item_key = ?`, meetingID, key)
		}
		return wrapErr("agenda check", err)
	})
}

// SetPrivateNote saves 나만 보는 메모 (empty = none). It never leaves this table:
// no AI call, recap, promise or evidence reads it.
func (s *SQLiteStore) SetPrivateNote(ctx context.Context, meetingID, note string) error {
	if utf8.RuneCountInString(note) > privateNoteMax {
		return invalid("meeting.private_note_too_long", i18n.P("max", privateNoteMax))
	}
	var v any
	if strings.TrimSpace(note) != "" {
		v = note
	}
	res, err := s.db.ExecContext(ctx, `UPDATE meetings SET private_note = ?, updated_at = ? WHERE id = ?`, v, formatTime(s.now()), meetingID)
	if err != nil {
		return wrapErr("private note", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FinishMeeting ends a planned 1:1 (1:1 마치기): it becomes held on heldAt, the
// unchecked lines the lead or member wrote move to the member's next planned 1:1
// (made if there is none), and the next 1:1's day is set when given.
func (s *SQLiteStore) FinishMeeting(ctx context.Context, meetingID, heldAt string, nextDay *string) (MeetingFinish, error) {
	m, err := s.GetMeeting(ctx, meetingID)
	if err != nil {
		return MeetingFinish{}, err
	}
	if m.Status != MeetingPlanned {
		return MeetingFinish{}, invalid("meeting.not_planned")
	}
	out := MeetingFinish{}
	now := s.now()
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE meetings SET status = 'held', held_at = ?, updated_at = ? WHERE id = ?`, heldAt, formatTime(now), m.ID); err != nil {
			return wrapErr("finish 1:1", err)
		}
		next, err := s.ensurePlanned(ctx, tx, m.MemberID)
		if err != nil {
			return err
		}
		out.NextMeetingID = next
		if nextDay != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE meetings SET scheduled_at = ? WHERE id = ?`, *nextDay, next); err != nil {
				return wrapErr("next 1:1 day", err)
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT t.section, t.source, t.text, COALESCE(t.from_meeting_id, t.meeting_id) FROM meeting_topics t
			WHERE t.meeting_id = ? AND t.kind = 'note' AND t.removed_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM meeting_agenda_checks c WHERE c.meeting_id = t.meeting_id AND c.item_key = 'topic:' || t.id)
			ORDER BY t.position`, m.ID)
		if err != nil {
			return wrapErr("carry topics", err)
		}
		type carry struct{ section, source, text, from string }
		list := []carry{}
		for rows.Next() {
			var c carry
			if err := rows.Scan(&c.section, &c.source, &c.text, &c.from); err != nil {
				rows.Close()
				return wrapErr("scan carry", err)
			}
			list = append(list, c)
		}
		rows.Close()
		for i, c := range list {
			pos, err := nextTopicPosition(ctx, tx, next)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO meeting_topics (id, meeting_id, section, source, kind, text, from_meeting_id, position, created_at)
				VALUES (?, ?, ?, ?, 'note', ?, ?, ?, ?)`, NewID(now.Add(time.Duration(i)*time.Microsecond)), next, c.section, c.source, c.text, c.from, pos, formatTime(now)); err != nil {
				return wrapErr("carry topic", err)
			}
		}
		out.Carried = len(list)
		return nil
	})
	if err != nil {
		return MeetingFinish{}, err
	}
	out.Meeting, err = s.GetMeeting(ctx, m.ID)
	return out, err
}

func meetingExists(ctx context.Context, q queryer, meetingID string) error {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM meetings WHERE id = ?`, meetingID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return wrapErr("meeting", err)
}

// openMeeting: the 1:1 exists and is not closed yet (planned or held — topics can still be fixed after 마치기).
func openMeeting(ctx context.Context, q queryer, meetingID string) error {
	var status string
	err := q.QueryRowContext(ctx, `SELECT status FROM meetings WHERE id = ?`, meetingID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("meeting status: %w", err)
	}
	if status != MeetingPlanned && status != MeetingHeld {
		return invalid("meeting.closed")
	}
	return nil
}
