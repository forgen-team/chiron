package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// 요즘 변화(023): slack_messages → activity_daily → 신호·GET drift.
// testNow = 2026-11-25 09:00 UTC = 서울 11/25(수) 18:00.

func seoulAt(day string, hour, minute int) string {
	d, _ := time.ParseInLocation("2006-01-02", day, time.FixedZone("Asia/Seoul", 9*3600))
	return formatTime(d.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute))
}

func addSlack(t *testing.T, st *SQLiteStore, memberID, pull, id, ts, permalink string, text *string, postedAt string) {
	t.Helper()
	exec(t, st, `INSERT INTO slack_messages (id, member_id, pull_id, channel, channel_id, ts, permalink, text, posted_at, created_at) VALUES (?, ?, ?, 'dev', 'C1', ?, ?, ?, ?, ?)`,
		id, memberID, pull, ts, permalink, text, postedAt, postedAt)
}

func strp(s string) *string { return &s }

func TestActivityDailyFromSlackMessages(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 90)
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p', 'r', ?, 'manual', 30, ?)`, m.ID, day(1))
	// 11/24(화) 23:10 — 22시 이후, 느낌표, 스레드 답(시작 23:00 → 600초)
	addSlack(t, st, m.ID, "p", "s1", "1764000000.000200", "https://x.slack.com/archives/C1/p1764000000000200?thread_ts=1763999400.000100&cid=C1",
		strp("배포 끝났어요!"), seoulAt("2026-11-24", 23, 10))
	// 같은 날 14:00 — 평범한 글, 답 아님
	addSlack(t, st, m.ID, "p", "s2", "1763960000.000100", "https://x.slack.com/archives/C1/p1763960000000100", strp("확인했습니다"), seoulAt("2026-11-24", 14, 0))
	// 11/22(일) — 주말, 이모지 단축코드
	addSlack(t, st, m.ID, "p", "s3", "1763790000.000100", "https://x.slack.com/archives/C1/p1763790000000100", strp("고마워요 :tada:"), seoulAt("2026-11-22", 11, 0))
	if err := st.RefreshActivity(ctx, ""); err != nil {
		t.Fatal(err)
	}
	var posts, measured, chars, expressive, late, weekend int
	var replies string
	if err := st.DB().QueryRow(`SELECT posts, measured, chars_total, expressive, reply_secs, late_night, weekend FROM activity_daily WHERE member_id = ? AND day = '2026-11-24'`, m.ID).
		Scan(&posts, &measured, &chars, &expressive, &replies, &late, &weekend); err != nil {
		t.Fatal(err)
	}
	if posts != 2 || measured != 2 || chars != 14 || expressive != 1 || replies != "[600]" || late != 1 || weekend != 0 {
		t.Fatalf("11/24: posts %d measured %d chars %d expressive %d replies %s late %d weekend %d", posts, measured, chars, expressive, replies, late, weekend)
	}
	if err := st.DB().QueryRow(`SELECT expressive, weekend FROM activity_daily WHERE member_id = ? AND day = '2026-11-22'`, m.ID).Scan(&expressive, &weekend); err != nil || expressive != 1 || weekend != 1 {
		t.Fatalf("11/22: expressive %d weekend %d %v", expressive, weekend, err)
	}
	// 원문이 지워진 뒤 다시 계산해도 원문으로 잰 값이 남는다.
	exec(t, st, `UPDATE slack_messages SET text = NULL`)
	if err := st.RefreshActivity(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().QueryRow(`SELECT measured, chars_total FROM activity_daily WHERE member_id = ? AND day = '2026-11-24'`, m.ID).Scan(&measured, &chars); err != nil || measured != 2 || chars != 14 {
		t.Fatalf("after purge: measured %d chars %d %v", measured, chars, err)
	}
}

func TestMemberDriftAndSignals(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 90)
	empty, err := st.MemberDrift(ctx, m.ID)
	if err != nil || empty.State != DriftNone || len(empty.Changes) != 0 || empty.Note != "" {
		t.Fatalf("no slack: %+v %v", empty, err)
	}
	if _, err := st.MemberDrift(ctx, "nobody"); err == nil {
		t.Fatal("unknown member: no error")
	}
	// 평소: 9/24~11/18 평일마다 글 2개(60자, 하나는 느낌표). 지금: 11/19·11/20·11/24 22시 이후 글 하나씩(20자).
	for d := 0; d < 56; d++ {
		at := time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d)
		if wd := at.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		dayS := at.Format("2006-01-02")
		exec(t, st, `INSERT INTO activity_daily (member_id, day, posts, measured, chars_total, expressive, updated_at) VALUES (?, ?, 2, 2, 120, 1, ?)`, m.ID, dayS, day(0))
	}
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p', 'r', ?, 'manual', 7, ?)`, m.ID, day(1))
	for i, d := range []string{"2026-11-19", "2026-11-20", "2026-11-24"} {
		addSlack(t, st, m.ID, "p", fmt.Sprintf("n%d", i), fmt.Sprintf("17639%d.0001", i), "https://x.slack.com/archives/C1/p"+fmt.Sprint(i),
			strp("늦게까지 남아서 마무리합니다 ok"), seoulAt(d, 23, 0))
	}
	dr, err := st.MemberDrift(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]DriftChange{}
	for _, c := range dr.Changes {
		byKey[c.Key] = c
	}
	// 다른 것만 문장 하나씩: 글 수·길이·느낌표·22시 이후. 답 시간·주말은 평소와 같아 없다.
	if dr.State != DriftChanged || len(dr.Changes) != 4 || dr.Note == "" {
		t.Fatalf("drift %+v", dr)
	}
	if c := byKey["posts"]; c.Text != "최근 채널 글이 평소보다 줄었어요(최근 7일 3개 · 평소 주 10개)" || c.Rule != "posts_drop" || len(c.Posts) != 3 {
		t.Errorf("posts %+v", c)
	}
	if c := byKey["late_night"]; c.Text != "최근 7일 중 3일 22시 이후에 활동했어요 — 11/19(목) · 11/20(금) · 11/24(화)" {
		t.Errorf("late %+v", c)
	}
	if _, ok := byKey["weekend"]; ok {
		t.Error("weekend without weekend posts")
	}
	// 같은 판단이 신호로도 뜬다(근거 글 id 포함).
	if _, err := st.RefreshSignals(ctx); err != nil {
		t.Fatal(err)
	}
	var basis string
	if err := st.DB().QueryRow(`SELECT basis FROM signals WHERE member_id = ? AND rule_key = 'late_night' AND state = 'open'`, m.ID).Scan(&basis); err != nil {
		t.Fatalf("late_night signal: %v", err)
	}
	if want := `"message_ids":["n2","n1","n0"]`; !strings.Contains(basis, want) {
		t.Errorf("basis %s, want %s", basis, want)
	}
	// 기준에서 끄면 그 문장은 빠진다.
	exec(t, st, `INSERT INTO signal_rules (rule_key, member_id, enabled, params, updated_at) VALUES ('late_night', NULL, 0, '{}', ?)`, day(0))
	dr, _ = st.MemberDrift(ctx, m.ID)
	for _, c := range dr.Changes {
		if c.Key == "late_night" {
			t.Error("switched-off rule still shown")
		}
	}
}

// 평소대로면 '평소와 같아요'(same), 바뀐 것은 없다.
func TestMemberDriftSameAsUsual(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 90)
	for d := 0; d < 63; d++ {
		at := time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d)
		if wd := at.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		exec(t, st, `INSERT INTO activity_daily (member_id, day, posts, measured, chars_total, expressive, updated_at) VALUES (?, ?, 2, 2, 120, 1, ?)`, m.ID, at.Format("2006-01-02"), day(0))
	}
	dr, err := st.MemberDrift(ctx, m.ID)
	if err != nil || dr.State != DriftSame || len(dr.Changes) != 0 || dr.Note != "" {
		t.Fatalf("drift %+v %v", dr, err)
	}
}

// 모인 과거가 2주보다 짧으면 평소와 비교하지 않는다. 22시 이후·주말 기준은 바로 본다.
func TestMemberDriftWithLittlePast(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p', 'r', ?, 'manual', 30, ?)`, m.ID, day(1))
	addSlack(t, st, m.ID, "p", "a", "1.0", "https://x.slack.com/archives/C1/p1", strp("시작"), seoulAt("2026-11-12", 10, 0))
	dr, err := st.MemberDrift(ctx, m.ID)
	if err != nil || dr.State != DriftNone || len(dr.Changes) != 0 {
		t.Fatalf("7 days of the past, nothing on the lines: %+v %v", dr, err)
	}
	addSlack(t, st, m.ID, "p", "b", "2.0", "https://x.slack.com/archives/C1/p2", nil, seoulAt("2026-11-22", 10, 0))
	dr, err = st.MemberDrift(ctx, m.ID)
	if err != nil || dr.State != DriftChanged || len(dr.Changes) != 1 || dr.Changes[0].Key != "weekend" {
		t.Fatalf("weekend post: %+v %v", dr, err)
	}
	if dr.Changes[0].Posts[0].Text != nil {
		t.Error("removed text came back")
	}
}
