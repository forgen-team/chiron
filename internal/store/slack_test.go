package store

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/forgen-team/chiron/migrations"
)

// 설정 › 슬랙 가져오기: 기본 꺼짐·제안값, 범위 밖 값은 거절, 바꾸면 tuning_log 에 남는다.
func TestSlackSettingsDefaultsAndLog(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	set, err := st.SlackSettings(ctx)
	if err != nil || set.Enabled || set.IntervalHours != 24 || set.Days != 7 || set.DailyCap != 20 || set.AckAt != nil {
		t.Fatalf("defaults %+v %v", set, err)
	}
	for _, bad := range []SlackSettings{{IntervalHours: 1, Days: 7, DailyCap: 20}, {IntervalHours: 24, Days: 31, DailyCap: 20}, {IntervalHours: 24, Days: 7, DailyCap: 0}} {
		if _, err := st.SetSlackSettings(ctx, bad, true); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	on := SlackSettings{Enabled: true, IntervalHours: 24, Days: 7, DailyCap: 20}
	if _, err := st.SetSlackSettings(ctx, on, false); err == nil {
		t.Fatal("switched on without the notice")
	}
	got, err := st.SetSlackSettings(ctx, on, true)
	if err != nil || !got.Enabled || got.AckAt == nil {
		t.Fatalf("on %+v %v", got, err)
	}
	off := on
	off.Enabled = false
	if _, err := st.SetSlackSettings(ctx, off, false); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetSlackSettings(ctx, on, false); err != nil {
		t.Fatalf("switching on again needs no second confirmation: %v", err)
	}
	log, err := st.ListTuningLog(ctx, 0)
	if err != nil || len(log) != 3 || log[0].Target != TuningSlackPull || !strings.Contains(*log[0].After, `"enabled":true`) {
		t.Fatalf("tuning log %+v %v", log, err)
	}
}

// 보존(O5 '승인 후 90일 뒤 원문 삭제'): 대기 후보가 없는 오래된 가져오기의 원문만 지우고 (channel, ts) 는 남긴다.
func TestSlackTextsFollowRawNotePolicy(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 30)
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('old', 'r1', ?, 'manual', 7, ?), ('oldp', 'r1', ?, 'manual', 7, ?), ('new', 'r2', ?, 'manual', 7, ?)`,
		m.ID, day(100), m.ID, day(100), m.ID, day(1))
	for i, pull := range []string{"old", "oldp", "new"} {
		exec(t, st, `INSERT INTO slack_messages (id, member_id, pull_id, channel, channel_id, ts, permalink, text, posted_at, created_at) VALUES (?, ?, ?, 'dev', 'C1', ?, 'https://a.slack.com/archives/C1/p1', '원문', ?, ?)`,
			pull+"m", m.ID, pull, strings.Repeat("1", 10)+"."+string(rune('1'+i)), day(100), day(100))
	}
	exec(t, st, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, state, created_at) VALUES ('c', ?, 'slack', 'oldp', '{}', 'pending', ?)`, m.ID, day(99))
	if _, err := st.RunMaintenance(ctx); err != nil {
		t.Fatal(err)
	}
	var kept int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM slack_messages WHERE text IS NOT NULL`).Scan(&kept); err != nil || kept != 3 {
		t.Fatalf("keep policy removed texts: %d %v", kept, err)
	}
	if _, err := st.SetRawNotePolicy(ctx, RawNotePurge); err != nil {
		t.Fatal(err)
	}
	rows, err := st.DB().Query(`SELECT pull_id FROM slack_messages WHERE text IS NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var gone []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		gone = append(gone, id)
	}
	if strings.Join(gone, ",") != "old" {
		t.Fatalf("purged %v, want only the old pull without pending candidates", gone)
	}
}

// 수집기 토큰(012): 해시만 저장, 새로 만들면 이전 것 폐기, 폐기 후 안 통함.
func TestCollectorTokenStoredAsHash(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	token, info, err := st.CreateCollectorToken(ctx)
	if err != nil || !strings.HasPrefix(token, CollectorTokenPrefix) || info.ID == "" {
		t.Fatalf("create %q %+v %v", token, info, err)
	}
	var stored string
	if err := st.DB().QueryRow(`SELECT token_hash FROM collector_tokens`).Scan(&stored); err != nil || stored == token || strings.Contains(stored, token[4:]) || len(stored) != 64 {
		t.Fatalf("stored %q %v", stored, err)
	}
	if ok, err := st.CheckCollectorToken(ctx, token); !ok || err != nil {
		t.Fatalf("check %v %v", ok, err)
	}
	if active, _ := st.ActiveCollectorToken(ctx); active == nil || active.LastUsedAt == nil {
		t.Fatalf("active %+v", active)
	}
	second, _, _ := st.CreateCollectorToken(ctx)
	if ok, _ := st.CheckCollectorToken(ctx, token); ok {
		t.Fatal("the replaced token still works")
	}
	if err := st.RevokeCollectorToken(ctx); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{second, "", "chc_", "x" + second} {
		if ok, _ := st.CheckCollectorToken(ctx, tok); ok {
			t.Fatalf("%q works after revoke", tok)
		}
	}
	if active, _ := st.ActiveCollectorToken(ctx); active != nil {
		t.Fatalf("active after revoke %+v", active)
	}
}

// 013(보안 검토 L6): 중복 기준이 (팀원, 채널 ID, ts). 012 이전 행은 채널 이름을 채널 ID 로 이어받고,
// 판단 점검이 가리키는 메시지도 그대로 남는다. 같은 이름의 다른 채널·다른 팀원 몫은 더 이상 버려지지 않는다.
func TestSlackMessageKeyMigration(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	upTo012 := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "013" {
			b, _ := fs.ReadFile(migrations.Files, e.Name())
			upTo012[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := st.Migrate(ctx, upTo012); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return testNow })
	// 이 시점(012)의 members 표에 맞춰 직접 넣는다(이후 마이그레이션이 더한 열은 아직 없다).
	m := Member{ID: "m-before-013"}
	exec(t, st, `INSERT INTO members (id, display_name, created_at, updated_at) VALUES (?, '지은', ?, ?)`, m.ID, day(30), day(30))
	seedEveryTable(t, st, m.ID, "a")
	exec(t, st, `UPDATE slack_messages SET channel_id = NULL WHERE id = 'asm'`)
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var channelID, finding string
	if err := st.DB().QueryRow(`SELECT channel_id FROM slack_messages WHERE id = 'asm'`).Scan(&channelID); err != nil || channelID != "dev" {
		t.Fatalf("old row channel_id %q %v", channelID, err)
	}
	if err := st.DB().QueryRow(`SELECT slack_message_id FROM judgment_findings WHERE id = 'ajf'`).Scan(&finding); err != nil || finding != "asm" {
		t.Fatalf("finding lost its message: %q %v", finding, err)
	}
	other := newMember(t, st, "민수", 30)
	text := "같은 ts"
	msg := func(chID string) SlackMessage {
		return SlackMessage{Channel: "dev", ChannelID: chID, TS: "a1.0", Permalink: "https://acme.slack.com/archives/C2/p1", Text: &text, PostedAt: day(1)}
	}
	if fresh, err := st.SaveSlackMessages(ctx, "asp", m.ID, []SlackMessage{msg("C2")}); err != nil || len(fresh) != 1 {
		t.Fatalf("same name, other channel id: %v %v", fresh, err)
	}
	pull, err := st.StartSlackPull(ctx, NewSlackPull{RunID: "r", MemberID: other.ID, Trigger: TriggerCollector, Days: 7})
	if err != nil {
		t.Fatal(err)
	}
	if fresh, err := st.SaveSlackMessages(ctx, pull, other.ID, []SlackMessage{msg("C2")}); err != nil || len(fresh) != 1 {
		t.Fatalf("other member, same message: %v %v", fresh, err)
	}
	if fresh, err := st.SaveSlackMessages(ctx, "asp", m.ID, []SlackMessage{msg("C2")}); err != nil || len(fresh) != 0 {
		t.Fatalf("a duplicate was stored again: %v %v", fresh, err)
	}
}
