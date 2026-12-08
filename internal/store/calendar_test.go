package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// 캘린더 연결(019). testNow = 11/25 09:00 UTC = 서울 11/25 18:00.

func calendarOn(t *testing.T, st *SQLiteStore) {
	t.Helper()
	if _, err := st.SetCalendarEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
}

func withEmail(t *testing.T, st *SQLiteStore, name, email string) Member {
	t.Helper()
	m := newMember(t, st, name, 30)
	if _, err := st.UpdateMember(context.Background(), m.ID, MemberPatch{CalendarEmail: &email}); err != nil {
		t.Fatal(err)
	}
	return m
}

// seoul builds a time in Seoul (UTC+9).
func seoul(month time.Month, d, h, min int) time.Time {
	return time.Date(2026, month, d, h, min, 0, 0, cardZone)
}

func event(id, member string, start time.Time, minutes int) CalendarEventIn {
	return CalendarEventIn{EventID: id, MemberID: member, Start: start.UTC().Format(time.RFC3339), End: start.Add(time.Duration(minutes) * time.Minute).UTC().Format(time.RFC3339)}
}

func syncCalendar(t *testing.T, st *SQLiteStore, unmatched int, events ...CalendarEventIn) CalendarReceipt {
	t.Helper()
	tg, err := st.CalendarTargets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if events == nil {
		events = []CalendarEventIn{}
	}
	rec, err := st.ReceiveCalendar(context.Background(), CalendarUpload{From: tg.From, To: tg.To, Events: events, Unmatched: unmatched})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func plannedOf(t *testing.T, st *SQLiteStore, memberID string) (string, *string) {
	t.Helper()
	p, err := st.GetPrep(context.Background(), memberID)
	if err != nil || p.Prep == nil {
		t.Fatalf("no planned meeting for %s: %v", memberID, err)
	}
	return p.Prep.MeetingID, p.Prep.ScheduledAt
}

// 기본 꺼짐, 켜면 기간(지난 7일~앞으로 14일)과 이메일 있는 활성 팀원만 — 캘린더 이메일 또는 슬랙 사람 목록 이메일.
func TestCalendarTargets(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if _, err := st.CalendarTargets(ctx); !errors.Is(err, ErrCalendarOff) {
		t.Fatalf("off by default: %v", err)
	}
	if _, err := st.ReceiveCalendar(ctx, CalendarUpload{}); !errors.Is(err, ErrCalendarOff) {
		t.Fatalf("receive while off: %v", err)
	}
	a := withEmail(t, st, "지은", "jieun@acme.example")
	b := newMember(t, st, "민수", 30)
	exec(t, st, `INSERT INTO slack_people (id, name, email, run_id, updated_at) VALUES ('U0MINSU01', '민수', 'Minsu@Acme.Example', 'r', ?)`, day(1))
	slackID := "U0MINSU01"
	if _, err := st.UpdateMember(ctx, b.ID, MemberPatch{SlackName: &slackID}); err != nil {
		t.Fatal(err)
	}
	newMember(t, st, "다인", 30) // 이메일 없음
	gone := withEmail(t, st, "하늘", "sky@acme.example")
	archived := true
	if _, err := st.UpdateMember(ctx, gone.ID, MemberPatch{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateMember(ctx, newMember(t, st, "중복", 30).ID, MemberPatch{CalendarEmail: strPtr("jieun@acme.example")}); invalidKey(err) != "member.calendar_email_taken" {
		t.Fatalf("duplicate calendar e-mail: %v", err)
	}
	calendarOn(t, st)
	tg, err := st.CalendarTargets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tg.From != "2026-11-18T09:00:00Z" || tg.To != "2026-12-09T09:00:00Z" {
		t.Fatalf("window %s ~ %s", tg.From, tg.To)
	}
	if len(tg.Members) != 2 || tg.Members[0].MemberID != b.ID || tg.Members[0].Emails[0] != "minsu@acme.example" ||
		tg.Members[1].MemberID != a.ID || tg.Members[1].Emails[0] != "jieun@acme.example" {
		t.Fatalf("members %+v", tg.Members)
	}
	st2, err := st.CalendarStatus(ctx)
	if err != nil || !st2.Enabled || st2.SyncedAt != nil || st2.MembersWithoutEmail != 2 { // 다인·중복
		t.Fatalf("status %+v %v", st2, err)
	}
}

func strPtr(s string) *string { return &s }

// 일정 반영: 준비 중 면담이 없으면 새로 만들고, 날짜 없는 면담은 채우고, 캘린더가 쓴 날짜는 일정이 옮겨지면 따라간다.
func TestReceiveCalendarFillsPlannedMeetings(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a := withEmail(t, st, "지은", "jieun@acme.example")
	b := withEmail(t, st, "민수", "minsu@acme.example")
	if _, err := st.SetPrepSchedule(ctx, b.ID, strPtr("2026-12-01T00:00:00.000Z")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPrepSchedule(ctx, b.ID, nil); err != nil { // 날짜 없는 준비 중 면담
		t.Fatal(err)
	}
	bMeeting, _ := plannedOf(t, st, b.ID)
	calendarOn(t, st)
	rec := syncCalendar(t, st, 3, event("evA1", a.ID, seoul(11, 27, 14, 0), 30), event("evB1", b.ID, seoul(11, 28, 10, 0), 60))
	if rec.Kept != 2 || rec.Created != 1 || rec.Scheduled != 2 || rec.Conflicts != 0 {
		t.Fatalf("receipt %+v", rec)
	}
	aMeeting, aDay := plannedOf(t, st, a.ID)
	if aDay == nil || *aDay != "2026-11-27T00:00:00.000Z" {
		t.Fatalf("created meeting day %v", aDay)
	}
	if id, d := plannedOf(t, st, b.ID); id != bMeeting || d == nil || *d != "2026-11-28T00:00:00.000Z" {
		t.Fatalf("filled meeting %s %v", id, d)
	}
	p, _ := st.GetPrep(ctx, a.ID)
	if p.Prep.Calendar == nil || p.Prep.Calendar.Conflict || p.Prep.Calendar.Start != "2026-11-27T05:00:00.000Z" || p.Prep.Calendar.End != "2026-11-27T05:30:00.000Z" {
		t.Fatalf("prep calendar %+v", p.Prep.Calendar)
	}
	// 일정이 옮겨지면(같은 id) 캘린더가 쓴 날짜도 따라간다. 새로 만들지 않는다.
	rec = syncCalendar(t, st, 0, event("evA1", a.ID, seoul(11, 29, 9, 0), 30), event("evB1", b.ID, seoul(11, 28, 10, 0), 60))
	if id, d := plannedOf(t, st, a.ID); id != aMeeting || *d != "2026-11-29T00:00:00.000Z" || rec.Created != 0 || rec.Scheduled != 1 {
		t.Fatalf("moved: %s %v %+v", id, *d, rec)
	}
	// 기간 안에서 다시 오지 않은 일정(취소)은 지운다. 면담과 날짜는 그대로 둔다.
	rec = syncCalendar(t, st, 0, event("evA1", a.ID, seoul(11, 29, 9, 0), 30))
	if rec.Removed != 1 {
		t.Fatalf("removed %+v", rec)
	}
	if _, d := plannedOf(t, st, b.ID); *d != "2026-11-28T00:00:00.000Z" {
		t.Fatalf("meeting day after cancel %v", *d)
	}
	status, _ := st.CalendarStatus(ctx)
	if status.Events != 1 || status.Unmatched != 0 || status.SyncedAt == nil || len(status.Conflicts) != 0 {
		t.Fatalf("status %+v", status)
	}
}

// 사람이 이미 정한 다른 날짜는 지키고 충돌로 표시만 한다. 같은 날을 정해 뒀으면 그 뒤로는 캘린더를 따른다.
func TestReceiveCalendarKeepsThePersonsDay(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a := withEmail(t, st, "지은", "jieun@acme.example")
	b := withEmail(t, st, "민수", "minsu@acme.example")
	if _, err := st.SetPrepSchedule(ctx, a.ID, strPtr("2026-11-30T00:00:00.000Z")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetPrepSchedule(ctx, b.ID, strPtr("2026-11-28T00:00:00.000Z")); err != nil {
		t.Fatal(err)
	}
	calendarOn(t, st)
	rec := syncCalendar(t, st, 0, event("evA1", a.ID, seoul(11, 27, 14, 0), 30), event("evB1", b.ID, seoul(11, 28, 10, 0), 30))
	if rec.Conflicts != 1 || rec.Scheduled != 0 || rec.Created != 0 {
		t.Fatalf("receipt %+v", rec)
	}
	if _, d := plannedOf(t, st, a.ID); *d != "2026-11-30T00:00:00.000Z" {
		t.Fatalf("the person's day changed: %s", *d)
	}
	p, _ := st.GetPrep(ctx, a.ID)
	if p.Prep.Calendar == nil || !p.Prep.Calendar.Conflict {
		t.Fatalf("conflict not marked %+v", p.Prep.Calendar)
	}
	status, _ := st.CalendarStatus(ctx)
	if len(status.Conflicts) != 1 || status.Conflicts[0].MemberID != a.ID || status.Conflicts[0].ScheduledAt != "2026-11-30T00:00:00.000Z" {
		t.Fatalf("conflicts %+v", status.Conflicts)
	}
	// 오늘 화면: 충돌한 면담은 사람이 정한 날짜 규칙 그대로(캘린더 시각 없음).
	v, _ := st.Today(ctx, "")
	for _, pm := range v.Planned {
		if pm.MemberID == a.ID && pm.CalendarEnd != nil {
			t.Fatalf("conflicting meeting carries the calendar time %+v", pm)
		}
	}
	// 민수는 같은 날을 정해 뒀다 → 일정이 옮겨지면 따라간다.
	syncCalendar(t, st, 0, event("evA1", a.ID, seoul(11, 27, 14, 0), 30), event("evB1", b.ID, seoul(12, 2, 10, 0), 30))
	if _, d := plannedOf(t, st, b.ID); *d != "2026-12-02T00:00:00.000Z" {
		t.Fatalf("same-day meeting did not follow: %s", *d)
	}
	// 사람이 날짜를 지우면 다시 캘린더 날짜로 채운다.
	if _, err := st.SetPrepSchedule(ctx, a.ID, nil); err != nil {
		t.Fatal(err)
	}
	syncCalendar(t, st, 0, event("evA1", a.ID, seoul(11, 27, 14, 0), 30), event("evB1", b.ID, seoul(12, 2, 10, 0), 30))
	if _, d := plannedOf(t, st, a.ID); *d != "2026-11-27T00:00:00.000Z" {
		t.Fatalf("cleared day not filled: %v", d)
	}
}

// 하루 전부터 '다가오는 면담', 끝나기 전까지 재촉하지 않고, 끝난 뒤 기록이 없으면 '기록 안 한 면담'.
// 기록하면 그 일정은 지난 것이 되고 다음 1:1 이 새 준비 중 면담이 된다.
func TestCalendarMeetingOnTodayAndAfterIt(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a := withEmail(t, st, "지은", "jieun@acme.example")
	calendarOn(t, st)
	syncCalendar(t, st, 0, event("evA1", a.ID, seoul(11, 27, 14, 0), 60), event("evA2", a.ID, seoul(12, 4, 14, 0), 60))
	meetingID, _ := plannedOf(t, st, a.ID)
	split := func(at time.Time) (un, up []PlannedMeeting) {
		st.SetClock(func() time.Time { return at })
		v, err := st.Today(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return SplitPlanned(v.Planned, at)
	}
	if un, up := split(seoul(11, 25, 18, 0)); len(un)+len(up) != 0 { // 이틀 전: 오늘에 없다
		t.Fatalf("two days before: %+v %+v", un, up)
	}
	if un, up := split(seoul(11, 26, 0, 30)); len(un) != 0 || len(up) != 1 || up[0].MeetingID != meetingID || up[0].CalendarStart == nil {
		t.Fatalf("day before: %+v %+v", un, up)
	}
	if un, up := split(seoul(11, 27, 14, 30)); len(un) != 0 || len(up) != 1 { // 진행 중: 아직 재촉하지 않는다
		t.Fatalf("during: %+v %+v", un, up)
	}
	un, up := split(seoul(11, 27, 15, 0))
	if len(un) != 1 || len(up) != 0 || un[0].MeetingID != meetingID {
		t.Fatalf("after the end: %+v %+v", un, up)
	}
	cards, err := st.TodayCards(ctx)
	if err != nil || len(cards) != 1 || cards[0].ID != "todo" || !strings.Contains(rowTitles(cards[0].Rows), "지은 · 11/27 면담 기록 전") {
		t.Fatalf("home cards %+v %v", cards, err)
	}
	// 기록 → 다음 동기화에서 다음 1:1(12/4)로 새 준비 중 면담. 기록한 11/27 일정은 다시 붙지 않는다.
	if _, err := st.CreateMeetingRecord(ctx, a.ID, "2026-11-27T05:00:00.000Z", "기록"); err != nil {
		t.Fatal(err)
	}
	rec := syncCalendar(t, st, 0, event("evA1", a.ID, seoul(11, 27, 14, 0), 60), event("evA2", a.ID, seoul(12, 4, 14, 0), 60))
	next, d := plannedOf(t, st, a.ID)
	if rec.Created != 1 || next == meetingID || *d != "2026-12-04T00:00:00.000Z" {
		t.Fatalf("next 1:1: %+v %s %v", rec, next, *d)
	}
	if un, up := split(seoul(11, 28, 9, 0)); len(un)+len(up) != 0 {
		t.Fatalf("recorded meeting still asked: %+v %+v", un, up)
	}
}

// 업로드 검사: 대상 아닌 팀원·기간 밖·잘못된 id 는 통째로 거절, 오류 코드는 상태에만, 끄면 받은 일정을 지운다.
func TestReceiveCalendarChecks(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a := withEmail(t, st, "지은", "jieun@acme.example")
	noEmail := newMember(t, st, "다인", 30)
	calendarOn(t, st)
	tg, _ := st.CalendarTargets(ctx)
	bad := []CalendarUpload{
		{From: tg.From, To: tg.To, Events: []CalendarEventIn{event("ev1", noEmail.ID, seoul(11, 27, 14, 0), 30)}},
		{From: tg.From, To: tg.To, Events: []CalendarEventIn{event("ev1", a.ID, seoul(12, 30, 14, 0), 30)}},
		{From: tg.From, To: tg.To, Events: []CalendarEventIn{event("ev/1", a.ID, seoul(11, 27, 14, 0), 30)}},
		{From: tg.From, To: tg.To, Events: []CalendarEventIn{event("ev1", a.ID, seoul(11, 27, 14, 0), 0)}},
		{From: "2026-01-01T00:00:00Z", To: tg.To, Events: []CalendarEventIn{}},
		{From: tg.From, To: tg.To, Events: []CalendarEventIn{}, Error: "something_else"},
	}
	for i, up := range bad {
		if _, err := st.ReceiveCalendar(ctx, up); err == nil {
			t.Errorf("upload %d accepted", i)
		}
	}
	if s, _ := st.CalendarStatus(ctx); s.Events != 0 || s.SyncedAt != nil {
		t.Fatalf("a refused upload left rows: %+v", s)
	}
	if _, err := st.ReceiveCalendar(ctx, CalendarUpload{From: tg.From, To: tg.To, Events: []CalendarEventIn{}, Error: "google_auth"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := st.CalendarStatus(ctx); s.Error == nil || *s.Error != "google_auth" || s.ErrorAt == nil {
		t.Fatalf("error not recorded %+v", s)
	}
	syncCalendar(t, st, 2, event("ev1", a.ID, seoul(11, 27, 14, 0), 30))
	if s, _ := st.CalendarStatus(ctx); s.Error != nil || s.Unmatched != 2 || s.Events != 1 {
		t.Fatalf("sync did not clear the error %+v", s)
	}
	off, err := st.SetCalendarEnabled(ctx, false)
	if err != nil || off.Enabled || off.Events != 0 || off.SyncedAt != nil || off.Unmatched != 0 {
		t.Fatalf("off %+v %v", off, err)
	}
	if _, d := plannedOf(t, st, a.ID); d == nil { // 면담은 그대로
		t.Fatal("off removed the meeting day")
	}
}

// 본문 미저장: calendar_events 표에는 일정 id·시각·팀원·면담 연결만 있다.
func TestCalendarStoresNoEventText(t *testing.T) {
	st := migrated(t)
	rows, err := st.DB().Query(`SELECT name FROM pragma_table_info('calendar_events') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols := []string{}
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		cols = append(cols, c)
	}
	if got := strings.Join(cols, ","); got != "event_id,member_id,start_at,end_at,meeting_id,created_at,updated_at" {
		t.Fatalf("calendar_events columns %s", got)
	}
}

func rowTitles(rows []TodayRow) string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Title)
	}
	return strings.Join(out, "|")
}
