package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// 캘린더 연동(019). 맥 수집기가 사용자의 구글 캘린더에서 1:1 로 보이는 일정
// (사람 참석자 2명 = 나 + 팀원 한 명)만 골라 일정 id·시작·끝·상대 팀원만 올린다. 제목·설명·장소는
// 계약에 칸이 없어 받을 수도 저장할 수도 없다. 받은 일정은 그 팀원의 준비 중 면담(planned)에 날짜를
// 채우거나 새로 만들고, 사람이 이미 정한 날짜와 다르면 사람 것을 지키고 표시만 한다.

const (
	settingCalendarEnabled   = "calendar_enabled"
	settingCalendarSyncedAt  = "calendar_synced_at"
	settingCalendarUnmatched = "calendar_unmatched"
	settingCalendarError     = "calendar_error"
	settingCalendarErrorAt   = "calendar_error_at"
	// TuningCalendar is the tuning_log target of the on/off switch.
	TuningCalendar = "calendar"
)

// [제안값] 지난 7일(끝난 1:1 의 기록 재촉) ~ 앞으로 14일(격주 1:1 한 번), 한 번에 일정 500개까지.
const (
	CalendarPastDays  = 7
	CalendarAheadDays = 14
	CalendarMaxEvents = 500
	// calendarMaxSpan: the widest window an upload may claim (a collector bug cannot wipe more).
	calendarMaxSpan = 60 * 24 * time.Hour
)

// CalendarErrors are the collector's error codes (no Google message text).
var CalendarErrors = map[string]bool{"google_auth": true, "google_rate_limited": true, "google_error": true}

var (
	// ErrCalendarOff: 캘린더 연결이 꺼져 있다(수집기에는 409).
	ErrCalendarOff = errors.New("store: calendar sync is off")
	// ErrCalendarNotTarget: an event for a member the server did not hand out (no e-mail, archived, unknown).
	ErrCalendarNotTarget = errors.New("store: calendar event for a member outside the targets")
)

var (
	calendarEmailPattern = regexp.MustCompile(`^[a-z0-9._%+'-]+@[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	calendarEventPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)
)

// ValidCalendarEmail: one lower-case address (no display name, no spaces).
func ValidCalendarEmail(s string) bool { return len(s) <= 254 && calendarEmailPattern.MatchString(s) }

// CalendarTargets is GET /v1/collect/calendar/targets: the window to read and
// the members' addresses (the collector keeps only events with exactly one of them).
type CalendarTargets struct {
	From    string           `json:"from"`
	To      string           `json:"to"`
	Members []CalendarMember `json:"members"`
}

// CalendarMember is one member's addresses: the calendar e-mail and/or the Slack directory e-mail.
type CalendarMember struct {
	MemberID string   `json:"memberId"`
	Emails   []string `json:"emails"`
}

// CalendarUpload is POST /v1/collect/calendar/events: every matched 1:1 of the
// window (the window is replaced), the number of 1:1-looking events whose
// other person is not a member, or an error code instead.
type CalendarUpload struct {
	From      string            `json:"from"`
	To        string            `json:"to"`
	Events    []CalendarEventIn `json:"events"`
	Unmatched int               `json:"unmatched"`
	Error     string            `json:"error,omitempty"`
}

// CalendarEventIn is one 1:1: metadata only (no title, description, place or attendee list).
type CalendarEventIn struct {
	EventID  string `json:"eventId"`
	MemberID string `json:"memberId"`
	Start    string `json:"start"`
	End      string `json:"end"`
}

// CalendarReceipt counts what an upload did.
type CalendarReceipt struct {
	Kept      int `json:"kept"`
	Removed   int `json:"removed"`
	Created   int `json:"created"`   // new planned meetings
	Scheduled int `json:"scheduled"` // planned meetings whose day the calendar set
	Conflicts int `json:"conflicts"` // planned meetings that keep a person's different day
}

// CalendarStatus is 설정 › 캘린더 연결.
type CalendarStatus struct {
	Enabled  bool    `json:"enabled"`
	SyncedAt *string `json:"syncedAt"`
	// Unmatched: 1:1-looking events of the last sync whose other person is not a member.
	Unmatched int     `json:"unmatched"`
	Error     *string `json:"error"`
	ErrorAt   *string `json:"errorAt"`
	// Events: stored 1:1s; MembersWithoutEmail: active members with no address to match.
	Events              int                `json:"events"`
	MembersWithoutEmail int                `json:"membersWithoutEmail"`
	Conflicts           []CalendarConflict `json:"conflicts"`
}

// CalendarConflict: the planned meeting keeps a person's day that differs from its 1:1.
type CalendarConflict struct {
	MemberID      string `json:"memberId"`
	MemberName    string `json:"memberName"`
	MeetingID     string `json:"meetingId"`
	ScheduledAt   string `json:"scheduledAt"`
	CalendarStart string `json:"calendarStart"`
}

// PrepCalendar is the 1:1 linked to the planned meeting (prep screen).
type PrepCalendar struct {
	Start string `json:"start"`
	End   string `json:"end"`
	// Conflict: the meeting keeps a person's day that differs from the event's.
	Conflict bool `json:"conflict"`
}

// CalendarEnabled reads the switch (default off).
func (s *SQLiteStore) CalendarEnabled(ctx context.Context) (bool, error) {
	v, _, err := getSetting(ctx, s.db, settingCalendarEnabled)
	return v == "1", err
}

// SetCalendarEnabled switches the sync. Off also forgets the stored 1:1s and
// the sync status (the meetings stay as they are).
func (s *SQLiteStore) SetCalendarEnabled(ctx context.Context, on bool) (CalendarStatus, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		v, _, err := getSetting(ctx, tx, settingCalendarEnabled)
		if err != nil {
			return err
		}
		before := v == "1"
		if before == on {
			return nil
		}
		if err := putSetting(ctx, tx, settingCalendarEnabled, boolText(on)); err != nil {
			return err
		}
		if !on {
			for _, q := range []string{`DELETE FROM calendar_events`, `DELETE FROM settings WHERE key IN ('` +
				strings.Join([]string{settingCalendarSyncedAt, settingCalendarUnmatched, settingCalendarError, settingCalendarErrorAt}, "', '") + `')`} {
				if _, err := tx.ExecContext(ctx, q); err != nil {
					return fmt.Errorf("calendar off: %w", err)
				}
			}
		}
		return s.logTuning(ctx, tx, TuningCalendar, map[string]bool{"enabled": before}, map[string]bool{"enabled": on}, "")
	})
	if err != nil {
		return CalendarStatus{}, err
	}
	return s.CalendarStatus(ctx)
}

// calendarEmails are the active members' addresses: the calendar e-mail, and
// the Slack directory e-mail of their Slack user (014) when different.
func calendarEmails(ctx context.Context, q queryer) (map[string][]string, []string, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.id, COALESCE(m.calendar_email, ''), COALESCE(LOWER(TRIM(p.email)), '')
		FROM members m LEFT JOIN slack_people p ON p.id = TRIM(m.slack_name)
		WHERE m.archived_at IS NULL ORDER BY m.display_name, m.id`)
	if err != nil {
		return nil, nil, fmt.Errorf("calendar members: %w", err)
	}
	defer rows.Close()
	out := map[string][]string{}
	order := []string{}
	for rows.Next() {
		var id, own, slack string
		if err := rows.Scan(&id, &own, &slack); err != nil {
			return nil, nil, fmt.Errorf("scan calendar member: %w", err)
		}
		emails := []string{}
		for _, e := range []string{own, slack} {
			if ValidCalendarEmail(e) && (len(emails) == 0 || emails[0] != e) {
				emails = append(emails, e)
			}
		}
		if _, seen := out[id]; !seen {
			order = append(order, id)
		}
		out[id] = emails
	}
	return out, order, rows.Err()
}

// CalendarTargets is the window (now −7 days … +14 days) and the members with
// an address. ErrCalendarOff when the switch is off.
func (s *SQLiteStore) CalendarTargets(ctx context.Context) (CalendarTargets, error) {
	on, err := s.CalendarEnabled(ctx)
	if err != nil {
		return CalendarTargets{}, err
	}
	if !on {
		return CalendarTargets{}, ErrCalendarOff
	}
	emails, order, err := calendarEmails(ctx, s.db)
	if err != nil {
		return CalendarTargets{}, err
	}
	now := s.now().UTC()
	out := CalendarTargets{From: now.Add(-CalendarPastDays * 24 * time.Hour).Format(time.RFC3339),
		To: now.Add(CalendarAheadDays * 24 * time.Hour).Format(time.RFC3339), Members: []CalendarMember{}}
	for _, id := range order {
		if len(emails[id]) > 0 {
			out.Members = append(out.Members, CalendarMember{MemberID: id, Emails: emails[id]})
		}
	}
	return out, nil
}

type calendarEvent struct {
	id    string
	start time.Time
}

func parseCalendarTime(v string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, v)
	return t.UTC(), err == nil
}

func validCalendarUpload(up CalendarUpload, targets map[string][]string) (from, to time.Time, err error) {
	from, ok1 := parseCalendarTime(up.From)
	to, ok2 := parseCalendarTime(up.To)
	switch {
	case !ok1 || !ok2 || !to.After(from) || to.Sub(from) > calendarMaxSpan:
		return from, to, invalid("calendar.bad_range")
	case len(up.Events) > CalendarMaxEvents:
		return from, to, invalid("calendar.too_many_events", i18n.P("max", CalendarMaxEvents))
	case up.Unmatched < 0 || up.Unmatched > 100000:
		return from, to, invalid("calendar.bad_unmatched")
	}
	seen := map[string]bool{}
	for _, e := range up.Events {
		start, okS := parseCalendarTime(e.Start)
		end, okE := parseCalendarTime(e.End)
		switch {
		case !calendarEventPattern.MatchString(e.EventID) || seen[e.EventID]:
			return from, to, invalid("calendar.bad_event_id")
		case len(targets[e.MemberID]) == 0:
			return from, to, ErrCalendarNotTarget
		case !okS || !okE || !end.After(start) || start.Before(from) || !start.Before(to):
			return from, to, invalid("calendar.bad_event_time")
		}
		seen[e.EventID] = true
	}
	return from, to, nil
}

// ReceiveCalendar stores one sync: the window's 1:1s are replaced by the
// upload, the status is updated, and every member's planned meeting is
// brought in line (applyCalendarMember). An error upload only records the code.
func (s *SQLiteStore) ReceiveCalendar(ctx context.Context, up CalendarUpload) (CalendarReceipt, error) {
	var rec CalendarReceipt
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		on, _, err := getSetting(ctx, tx, settingCalendarEnabled)
		if err != nil {
			return err
		}
		if on != "1" {
			return ErrCalendarOff
		}
		ts := formatTime(s.now())
		if up.Error != "" {
			if !CalendarErrors[up.Error] || len(up.Events) > 0 {
				return invalid("calendar.bad_error_code")
			}
			for k, v := range map[string]string{settingCalendarError: up.Error, settingCalendarErrorAt: ts} {
				if err := putSetting(ctx, tx, k, v); err != nil {
					return err
				}
			}
			return nil
		}
		targets, _, err := calendarEmails(ctx, tx)
		if err != nil {
			return err
		}
		from, to, err := validCalendarUpload(up, targets)
		if err != nil {
			return err
		}
		if rec.Removed, err = replaceCalendarWindow(ctx, tx, up.Events, from, to, ts); err != nil {
			return err
		}
		rec.Kept = len(up.Events)
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key IN (?, ?)`, settingCalendarError, settingCalendarErrorAt); err != nil {
			return fmt.Errorf("calendar status: %w", err)
		}
		for k, v := range map[string]string{settingCalendarSyncedAt: ts, settingCalendarUnmatched: strconv.Itoa(up.Unmatched)} {
			if err := putSetting(ctx, tx, k, v); err != nil {
				return err
			}
		}
		for id := range targets {
			if err := s.applyCalendarMember(ctx, tx, id, &rec); err != nil {
				return err
			}
		}
		return nil
	})
	return rec, err
}

// replaceCalendarWindow upserts the events and removes the stored ones of the
// window that did not come again (cancelled, moved out, no longer a 1:1).
func replaceCalendarWindow(ctx context.Context, tx *sql.Tx, events []CalendarEventIn, from, to time.Time, ts string) (int, error) {
	keep := map[string]bool{}
	for _, e := range events {
		keep[e.EventID] = true
		start, _ := parseCalendarTime(e.Start)
		end, _ := parseCalendarTime(e.End)
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_events (event_id, member_id, start_at, end_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(event_id) DO UPDATE SET member_id = excluded.member_id, start_at = excluded.start_at, end_at = excluded.end_at,
				updated_at = excluded.updated_at`, e.EventID, e.MemberID, formatTime(start), formatTime(end), ts, ts); err != nil {
			return 0, fmt.Errorf("save calendar event: %w", err)
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT event_id FROM calendar_events WHERE start_at >= ? AND start_at < ?`, formatTime(from), formatTime(to))
	if err != nil {
		return 0, fmt.Errorf("calendar window: %w", err)
	}
	gone := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan calendar event: %w", err)
		}
		if !keep[id] {
			gone = append(gone, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_events WHERE event_id = ?`, id); err != nil {
			return 0, fmt.Errorf("remove calendar event: %w", err)
		}
	}
	return len(gone), nil
}

// seoulDay is the owner's calendar day of t (the stored meeting day is that day as written).
func seoulDay(t time.Time) string { return t.In(cardZone).Format("2006-01-02") }

// calendarDayValue is how the calendar writes meetings.scheduled_at: the Seoul
// day in the same shape the prep screen saves ("…T00:00:00.000Z").
func calendarDayValue(t time.Time) string { return seoulDay(t) + "T00:00:00.000Z" }

// nextCalendarEvent is the member's earliest 1:1 after the last meeting that
// is no longer planned (held, recorded or skipped) — an ended one first, so a
// 1:1 without a record keeps its place until it is recorded.
func nextCalendarEvent(ctx context.Context, q queryer, memberID string) (*calendarEvent, error) {
	var last sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT MAX(substr(COALESCE(held_at, scheduled_at, created_at), 1, 10)) FROM meetings
		WHERE member_id = ? AND status <> 'planned'`, memberID).Scan(&last); err != nil {
		return nil, fmt.Errorf("last meeting day: %w", err)
	}
	rows, err := q.QueryContext(ctx, `SELECT e.event_id, e.start_at FROM calendar_events e
		LEFT JOIN meetings mt ON mt.id = e.meeting_id
		WHERE e.member_id = ? AND (e.meeting_id IS NULL OR mt.status = 'planned') ORDER BY e.start_at, e.event_id`, memberID)
	if err != nil {
		return nil, fmt.Errorf("member calendar events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e calendarEvent
		var start string
		if err := rows.Scan(&e.id, &start); err != nil {
			return nil, fmt.Errorf("scan calendar event: %w", err)
		}
		e.start, _ = time.Parse(TimeLayout, start)
		if last.Valid && seoulDay(e.start) <= last.String {
			continue
		}
		return &e, rows.Err()
	}
	return nil, rows.Err()
}

// applyCalendarMember links the member's next 1:1 to their planned meeting:
//   - no planned meeting → one is made with the 1:1's day;
//   - the meeting has no day, or the day the calendar wrote last → the 1:1's day;
//   - the meeting has the same day already → kept, now followed by the calendar;
//   - a person set another day → that day stays; the link marks the conflict.
func (s *SQLiteStore) applyCalendarMember(ctx context.Context, tx *sql.Tx, memberID string, rec *CalendarReceipt) error {
	ev, err := nextCalendarEvent(ctx, tx, memberID)
	if err != nil || ev == nil {
		return err
	}
	day := calendarDayValue(ev.start)
	meetingID, err := plannedMeeting(ctx, tx, memberID)
	if errors.Is(err, ErrNotFound) {
		if meetingID, err = s.ensurePlanned(ctx, tx, memberID); err != nil {
			return err
		}
		rec.Created++
	} else if err != nil {
		return err
	}
	var current, written sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT scheduled_at, calendar_day FROM meetings WHERE id = ?`, meetingID).Scan(&current, &written); err != nil {
		return fmt.Errorf("planned meeting day: %w", err)
	}
	switch {
	case !current.Valid || (written.Valid && written.String == current.String):
		if current.String != day {
			if _, err := tx.ExecContext(ctx, `UPDATE meetings SET scheduled_at = ?, calendar_day = ?, updated_at = ? WHERE id = ?`,
				day, day, formatTime(s.now()), meetingID); err != nil {
				return fmt.Errorf("set meeting day: %w", err)
			}
			rec.Scheduled++
		}
	case scheduledDay(current.String) == seoulDay(ev.start):
		// 사람이 같은 날을 정해 뒀다: 그 값을 캘린더가 쓴 값으로 보고 다음 변경부터 따라간다.
		if _, err := tx.ExecContext(ctx, `UPDATE meetings SET calendar_day = scheduled_at WHERE id = ?`, meetingID); err != nil {
			return fmt.Errorf("follow meeting day: %w", err)
		}
	default:
		rec.Conflicts++
	}
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_events SET meeting_id = NULL WHERE meeting_id = ? AND event_id <> ?`, meetingID, ev.id); err != nil {
		return fmt.Errorf("unlink calendar events: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_events SET meeting_id = ? WHERE event_id = ?`, meetingID, ev.id); err != nil {
		return fmt.Errorf("link calendar event: %w", err)
	}
	return nil
}

// meetingCalendar is the 1:1 linked to a planned meeting (nil when none).
func meetingCalendar(ctx context.Context, q queryer, meetingID string, scheduled *string) (*PrepCalendar, error) {
	var start, end string
	err := q.QueryRowContext(ctx, `SELECT start_at, end_at FROM calendar_events WHERE meeting_id = ? ORDER BY start_at LIMIT 1`, meetingID).Scan(&start, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("meeting calendar: %w", err)
	}
	t, _ := time.Parse(TimeLayout, start)
	return &PrepCalendar{Start: start, End: end, Conflict: scheduled != nil && scheduledDay(*scheduled) != seoulDay(t)}, nil
}

// CalendarStatus is the settings screen's state.
func (s *SQLiteStore) CalendarStatus(ctx context.Context) (CalendarStatus, error) {
	out := CalendarStatus{Conflicts: []CalendarConflict{}}
	v, _, err := getSetting(ctx, s.db, settingCalendarEnabled)
	if err != nil {
		return out, err
	}
	out.Enabled = v == "1"
	for key, dst := range map[string]**string{settingCalendarSyncedAt: &out.SyncedAt, settingCalendarError: &out.Error, settingCalendarErrorAt: &out.ErrorAt} {
		v, ok, err := getSetting(ctx, s.db, key)
		if err != nil {
			return out, err
		}
		if ok {
			val := v
			*dst = &val
		}
	}
	if v, ok, err := getSetting(ctx, s.db, settingCalendarUnmatched); err != nil {
		return out, err
	} else if n, perr := strconv.Atoi(v); ok && perr == nil {
		out.Unmatched = n
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM calendar_events`).Scan(&out.Events); err != nil {
		return out, fmt.Errorf("count calendar events: %w", err)
	}
	emails, _, err := calendarEmails(ctx, s.db)
	if err != nil {
		return out, err
	}
	for _, e := range emails {
		if len(e) == 0 {
			out.MembersWithoutEmail++
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.display_name, mt.id, mt.scheduled_at, e.start_at
		FROM calendar_events e JOIN meetings mt ON mt.id = e.meeting_id JOIN members m ON m.id = e.member_id
		WHERE mt.status = 'planned' AND mt.scheduled_at IS NOT NULL AND m.archived_at IS NULL ORDER BY m.display_name, m.id`)
	if err != nil {
		return out, fmt.Errorf("calendar conflicts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c CalendarConflict
		if err := rows.Scan(&c.MemberID, &c.MemberName, &c.MeetingID, &c.ScheduledAt, &c.CalendarStart); err != nil {
			return out, fmt.Errorf("scan calendar conflict: %w", err)
		}
		if t, err := time.Parse(TimeLayout, c.CalendarStart); err == nil && scheduledDay(c.ScheduledAt) != seoulDay(t) {
			out.Conflicts = append(out.Conflicts, c)
		}
	}
	return out, rows.Err()
}
