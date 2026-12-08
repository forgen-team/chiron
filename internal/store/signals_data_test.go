package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/migrations"
)

func newMember(t *testing.T, st *SQLiteStore, name string, startedDaysAgo int) Member {
	t.Helper()
	started := day(startedDaysAgo)
	m, err := st.CreateMember(context.Background(), NewMember{DisplayName: name, StartedWithAt: &started, MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func exec(t *testing.T, st *SQLiteStore, q string, args ...any) {
	t.Helper()
	if _, err := st.DB().Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func check(t *testing.T, st *SQLiteStore, id, memberID, axis string, daysAgo int, level any, extra string) {
	t.Helper()
	exec(t, st, `INSERT INTO state_checks (id, member_id, axis_key, observed_at, level, basis_note, basis_mode, source_kind, created_at)
		VALUES (?, ?, ?, ?, ?, '근거 한 줄', 'did', 'observation', ?)`, id, memberID, axis, day(daysAgo), level, day(daysAgo))
	if extra != "" {
		exec(t, st, `UPDATE state_checks SET `+extra+` WHERE id = ?`, id)
	}
}

func rulesOf(sigs []SignalView) map[string]SignalView {
	out := map[string]SignalView{}
	for _, s := range sigs {
		out[s.MemberID+"/"+s.Rule] = s
	}
	return out
}

// AI 후보(state_candidates·evidence_candidates)·제외된 체크·덮어쓰인
// 원래 값은 신호 입력에 들어가지 않는다. Only the user's effective checks count.
func TestSignalInputsNeverReadCandidates(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 5)
	check(t, st, "c1", m.ID, "st_energy", 10, 4, "")
	check(t, st, "c2", m.ID, "st_energy", 6, 1, "excluded_at = '2026-11-20T00:00:00.000Z', exclude_reason = '잘못 넣음'")
	check(t, st, "c3", m.ID, "st_energy", 5, 1, "")
	check(t, st, "c4", m.ID, "st_energy", 5, 4, "supersedes_id = 'c3', override_reason = '다시 보니 보통'")
	// AI candidates that would make a drop (and a stress signal) if they were read.
	exec(t, st, `INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, created_at)
		VALUES ('sc1', ?, 'st_energy', 'meeting', 'mt1', '에너지는 5점 중 1이라고 함', 'self_report', 1, 'pending', ?)`, m.ID, day(3))
	exec(t, st, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, state, created_at)
		VALUES ('ec1', ?, 'meeting', 'mt1', '{"axis_key":"stress_signs","grade":"G1","quote":"말수가 줄었다"}', 'pending', ?)`, m.ID, day(1))

	inputs, err := st.SignalInputs(ctx, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 1 || len(inputs[0].StateChecks) != 4 || len(inputs[0].Evidence) != 0 {
		t.Fatalf("input checks %d evidence %d, want the 4 state_checks rows and no candidate", len(inputs[0].StateChecks), len(inputs[0].Evidence))
	}
	for _, c := range inputs[0].StateChecks {
		if strings.HasPrefix(c.ID, "sc") {
			t.Fatalf("candidate %s in input", c.ID)
		}
	}
	if eff := signals.Effective(inputs[0].StateChecks); len(eff) != 2 || eff[0].ID != "c1" || eff[1].ID != "c4" {
		t.Fatalf("effective %+v, want c1, c4", eff)
	}
	open := refreshOpen(t, st)
	if _, ok := rulesOf(open)[m.ID+"/state_drop"]; ok {
		t.Fatal("state_drop from excluded/superseded/candidate values")
	}
	// Control: a real confirmed drop does fire.
	check(t, st, "c5", m.ID, "st_energy", 2, 1, "")
	if _, ok := rulesOf(refreshOpen(t, st))[m.ID+"/state_drop"]; !ok {
		t.Fatal("confirmed drop 4 → 1 did not fire")
	}
}

func refreshOpen(t *testing.T, st *SQLiteStore) []SignalView {
	t.Helper()
	v, err := st.Today(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	return v.Signals
}

// no_meeting → 넘기기 → 같은 근거로 다시 안 뜸 → 되돌리기 → 7일 뒤 다시 → 면담 기록으로 끝남.
func TestSignalLifecycle(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "민수", 40)
	sig, ok := rulesOf(refreshOpen(t, st))[m.ID+"/no_meeting"]
	if !ok || sig.RuleLabel != "오랜 무면담" || len(sig.Basis) == 0 || sig.NextStep == "" {
		t.Fatalf("no_meeting signal %+v", sig)
	}
	// 이유 없는 넘기기도 된다 — 되돌려 두고 아래에서 이유와 함께 다시 넘긴다.
	if v, err := st.ActOnSignal(ctx, sig.ID, SignalDismiss, nil); err != nil || v.State != SignalDismissed {
		t.Fatalf("dismiss without a reason: %+v %v", v, err)
	}
	if _, err := st.ActOnSignal(ctx, sig.ID, SignalReopen, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ActOnSignal(ctx, sig.ID, SignalAck, nil); err == nil {
		t.Fatal("ack on no_meeting (no 다룸/확인함 for this rule)")
	}
	reason := "다음 주 면담 잡아 둠"
	if v, err := st.ActOnSignal(ctx, sig.ID, SignalDismiss, &reason); err != nil || v.State != SignalDismissed {
		t.Fatalf("dismiss %+v %v", v, err)
	}
	if len(refreshOpen(t, st)) != 0 {
		t.Fatal("dismissed basis came back")
	}
	if _, err := st.ActOnSignal(ctx, sig.ID, SignalReopen, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ActOnSignal(ctx, sig.ID, SignalSnooze, nil); err != nil {
		t.Fatal(err)
	}
	if len(refreshOpen(t, st)) != 0 {
		t.Fatal("snoozed signal shown")
	}
	st.SetClock(func() time.Time { return testNow.AddDate(0, 0, SnoozeDays+1) })
	if len(refreshOpen(t, st)) != 1 {
		t.Fatal("snooze did not end after 7 days")
	}
	if _, err := st.CreateMeetingRecord(ctx, m.ID, day(-SnoozeDays-1), "짧은 면담"); err != nil {
		t.Fatal(err)
	}
	if len(refreshOpen(t, st)) != 0 {
		t.Fatal("meeting record did not end no_meeting")
	}
	var state string
	var logs int
	if err := st.DB().QueryRow(`SELECT state FROM signals WHERE id = ?`, sig.ID).Scan(&state); err != nil || state != SignalResolved {
		t.Fatalf("state %s (%v), want resolved", state, err)
	}
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM tuning_log WHERE target LIKE 'signal:%'`).Scan(&logs); err != nil || logs != 5 {
		t.Fatalf("tuning_log rows %d (%v), want 5 (dismiss, reopen, dismiss, reopen, snooze)", logs, err)
	}
}

// Dismiss reasons show on the next signal of the same rule, and the
// home shows at most two signals per member (signals.HomeMaxOpenPerMember).
func TestHomeCapAndPreviousReason(t *testing.T) {
	st := migrated(t)
	m := newMember(t, st, "하늘", 40)
	exec(t, st, `INSERT INTO signals (id, member_id, rule_key, fingerprint, basis, state, dismiss_reason, created_at, resolved_at)
		VALUES ('old', ?, 'no_meeting', 'older-basis', '{}', 'dismissed', '휴가 중', ?, ?)`, m.ID, day(30), day(29))
	for i, axis := range []string{"st_stress", "st_motivation", "st_energy"} {
		check(t, st, "a"+axis, m.ID, axis, 6, map[bool]int{true: 1, false: 5}[axis == "st_stress"], "")
		check(t, st, "b"+axis, m.ID, axis, 4-i, map[bool]int{true: 5, false: 1}[axis == "st_stress"], "")
	}
	v, err := st.Today(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Signals) != signals.HomeMaxOpenPerMember || len(v.More) != 1 || v.More[0].Hidden < 1 {
		t.Fatalf("home %d signals, more %+v", len(v.Signals), v.More)
	}
	if v.Signals[0].Rule != "no_meeting" || v.Signals[0].PreviousDismissReason == nil || *v.Signals[0].PreviousDismissReason != "휴가 중" {
		t.Fatalf("first signal %+v", v.Signals[0])
	}
	all, err := st.Today(context.Background(), m.ID)
	if err != nil || len(all.Signals) != 1+3 || len(all.More) != 0 {
		t.Fatalf("expanded %d signals (%v)", len(all.Signals), err)
	}
}

// conflict_rise reads the recorded conflict periods (migration 006).
func TestConflictHistoryFeedsConflictRise(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 5)
	for _, axis := range []string{"blocked", "feedback"} {
		ev, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: axis, SourceKind: "manual", ObservedAt: day(3),
			Mode: "said", Grade: "G4", Quote: axis + " 말", NewHypothesis: &NewHypothesis{Statement: axis + " 가설"}, NewHypothesisStance: "support"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: axis, SourceKind: "manual", ObservedAt: day(2),
			Mode: "did", Grade: "G1", Quote: axis + " 행동", Links: []EvidenceLink{{HypothesisID: ev.Links[0].HypothesisID, Stance: "contradict"}}}); err != nil {
			t.Fatal(err)
		}
	}
	var raw string
	if err := st.DB().QueryRow(`SELECT conflict_history FROM hypotheses WHERE axis_key = 'blocked'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var periods []ConflictPeriod
	if err := json.Unmarshal([]byte(raw), &periods); err != nil || len(periods) != 1 || periods[0].Until != nil {
		t.Fatalf("history %s (%v)", raw, err)
	}
	sig, ok := rulesOf(refreshOpen(t, st))[m.ID+"/conflict_rise"]
	if !ok || !strings.Contains(strings.Join(sig.Basis, "\n"), "말-행동 충돌") {
		t.Fatalf("conflict_rise %+v", sig)
	}
}

func TestSyncConflictHistoryOpensAndCloses(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 5)
	h, err := st.AddHypothesis(ctx, m.ID, "intake", NewHypothesis{Statement: "질문 목록부터 만든다"})
	if err != nil {
		t.Fatal(err)
	}
	for i, conflict := range []bool{true, true, false, false, true} {
		if err := syncConflictHistory(ctx, st.DB(), h.ID, conflict, testNow.AddDate(0, 0, i)); err != nil {
			t.Fatal(err)
		}
	}
	var raw string
	if err := st.DB().QueryRow(`SELECT conflict_history FROM hypotheses WHERE id = ?`, h.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	periods, err := parseConflictHistory(raw)
	if err != nil || len(periods) != 2 || periods[0].Until == nil || periods[1].Until != nil || periods[0].Since != formatTime(testNow) {
		t.Fatalf("periods %s (%v)", raw, err)
	}
}

func TestLoadSignalConfig(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	cfg, err := st.LoadSignalConfig(ctx)
	if err != nil || len(cfg.Base) != len(signals.AllRules) || cfg.Members != nil {
		t.Fatalf("empty table must be DefaultConfig: %+v %v", cfg, err)
	}
	m := newMember(t, st, "지은", 5)
	exec(t, st, `INSERT INTO signal_rules (rule_key, member_id, enabled, params, updated_at) VALUES ('no_meeting', NULL, 0, '{"factor":2}', ?)`, day(0))
	exec(t, st, `INSERT INTO signal_rules (rule_key, member_id, enabled, params, reason, updated_at) VALUES ('state_low_streak', ?, 1, '{"n":3}', '원래 기복이 큼', ?)`, m.ID, day(0))
	cfg, err = st.LoadSignalConfig(ctx)
	if err != nil || cfg.Validate() != nil {
		t.Fatal(err)
	}
	if r := cfg.Base[signals.RuleNoMeeting]; r.Enabled || r.Params.Factor != 2 {
		t.Fatalf("base no_meeting %+v", r)
	}
	if o := cfg.Members[m.ID][signals.RuleStateLowStreak]; o.Params.N != 3 || o.Reason != "원래 기복이 큼" {
		t.Fatalf("override %+v", o)
	}
	if len(refreshOpen(t, st)) != 0 {
		t.Fatal("no_meeting switched off in signal_rules still fired")
	}
	exec(t, st, `INSERT INTO settings (key, value) VALUES ('state_recency_days', '30')`)
	if cfg, err = st.LoadSignalConfig(ctx); err != nil || cfg.StateRecencyDays != 30 {
		t.Fatalf("state_recency_days: %d %v", cfg.StateRecencyDays, err)
	}
}

// 팀원 삭제 후 DB 파일·전송 기록에 그 팀원 문자열이 남지 않는다.
func TestDeleteMemberLeavesNoTrace(t *testing.T) {
	st, path := open(t)
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return testNow })
	keep := newMember(t, st, "민수", 10)
	gone := newMember(t, st, "고은비", 10)
	if err := st.SyncMemberPseudonyms(ctx); err != nil {
		t.Fatal(err)
	}
	var token string
	if err := st.DB().QueryRow(`SELECT token FROM pseudonym_entries WHERE member_id = ? LIMIT 1`, gone.ID).Scan(&token); err != nil {
		t.Fatal(err)
	}
	seedMemberRecords(t, st, gone.ID, token)
	if _, err := st.RecordAICall(ctx, AICall{Purpose: "extract", SentText: "회의 메모 " + token + " 님", LeakCheck: "{}", Status: AICallOK}); err != nil {
		t.Fatal(err)
	}
	if err := st.LaterArchivedNotice(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMember(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	marks := []string{gone.ID, "고은비", "은비", token, "은비 님 근거"}
	ex, err := st.ExportAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dump, _ := json.Marshal(ex)
	for _, mark := range marks {
		if bytes.Contains(dump, []byte(mark)) {
			t.Errorf("%q still in the database", mark)
		}
		for _, f := range []string{path, path + "-wal"} {
			if b, err := os.ReadFile(f); err == nil && bytes.Contains(b, []byte(mark)) {
				t.Errorf("%q still in %s", mark, filepath.Base(f))
			}
		}
	}
	if _, err := st.GetMember(ctx, keep.ID); err != nil {
		t.Fatalf("other member gone: %v", err)
	}
}

func seedMemberRecords(t *testing.T, st *SQLiteStore, id, token string) {
	t.Helper()
	ctx := context.Background()
	if _, err := st.AddEvidence(ctx, NewEvidence{MemberID: id, AxisKey: "intake", SourceKind: "manual", ObservedAt: day(1),
		Mode: "did", Grade: "G1", Quote: "은비 님 근거", NewHypothesis: &NewHypothesis{Statement: "은비 님 가설"}, NewHypothesisStance: "support"}); err != nil {
		t.Fatal(err)
	}
	mt, err := st.CreateMeetingRecord(ctx, id, day(2), "은비 님 근거 면담 원문")
	if err != nil {
		t.Fatal(err)
	}
	mid := id
	if _, err := st.RecordAICall(ctx, AICall{Purpose: "extract", MemberID: &mid, SourceID: &mt.ID, SentText: token + " 원문", LeakCheck: "{}", Status: AICallOK}); err != nil {
		t.Fatal(err)
	}
	check(t, st, "gone-check", id, "st_stress", 1, 4, "")
	exec(t, st, `INSERT INTO tuning_log (id, target, before, after, reason, created_at) VALUES ('t1', ?, NULL, NULL, '은비 님 근거', ?)`, "signal_rules:"+id, day(0))
}

func TestExportCarriesWarningAndMemberRows(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a := newMember(t, st, "지은", 10)
	b := newMember(t, st, "민수", 10)
	seedMemberRecords(t, st, a.ID, "⟦P9⟧")
	check(t, st, "fix", a.ID, "st_stress", 1, 3, "supersedes_id = 'gone-check', override_reason = '다시 봄'")
	ex, err := st.ExportMember(ctx, a.ID)
	if err != nil || ex.Warning != ExportWarning() {
		t.Fatalf("export %v warning %q", err, ex.Warning)
	}
	for table, want := range map[string]int{"members": 1, "evidence": 1, "hypotheses": 1, "hypothesis_evidence": 1, "meetings": 1, "state_checks": 2, "ai_calls": 1} {
		if got := len(ex.Tables[table]); got != want {
			t.Errorf("member export %s rows %d, want %d", table, got, want)
		}
	}
	dump, _ := json.Marshal(ex)
	if bytes.Contains(dump, []byte(b.ID)) {
		t.Fatal("other member's rows in a member export")
	}
	md, err := st.ExportMarkdown(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{ExportWarning(), "## 지은", "은비 님 근거", "[덮어쓰임]", "[고친 체크: gone-check, 사유: 다시 봄]", "### 가명 사전"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	all, err := st.ExportMarkdown(ctx, "")
	if err != nil || !strings.Contains(all, "## 민수") || !strings.Contains(all, "## 지은") || strings.Index(all, "## 민수") > strings.Index(all, "## 지은") {
		t.Fatalf("full markdown by name (%v)", err)
	}
}

func TestRetention(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 200)
	mt, err := st.CreateMeetingRecord(ctx, m.ID, day(120), "오래된 원문")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, st, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, state, decided_at, created_at)
		VALUES ('ok', ?, 'meeting', ?, '{}', 'approved', ?, ?)`, m.ID, mt.ID, day(100), day(110))
	exec(t, st, `INSERT INTO ai_calls (id, purpose, sent_text, leak_check, status, created_at) VALUES ('old', 'extract', 'x', '{}', 'ok', ?), ('new', 'extract', 'y', '{}', 'ok', ?)`, day(91), day(10))
	rep, err := st.RunMaintenance(ctx)
	if err != nil || rep.AICallsDeleted != 1 || rep.RawNotesPurged != 0 {
		t.Fatalf("keep policy: %+v %v", rep, err)
	}
	ret, err := st.SetRawNotePolicy(ctx, RawNotePurge)
	if err != nil || ret.RawNote != RawNotePurge {
		t.Fatalf("set policy %+v %v", ret, err)
	}
	got, err := st.GetMeeting(ctx, mt.ID)
	if err != nil || got.RawNote != nil {
		t.Fatalf("raw note approved 100 days ago kept: %v", err)
	}
	if _, err := st.SetRawNotePolicy(ctx, "forever"); err == nil {
		t.Fatal("unknown policy accepted")
	}
}

func TestArchivedNoticeRepeats(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 100)
	exec(t, st, `UPDATE members SET archived_at = ? WHERE id = ?`, day(31), m.ID)
	if n, err := st.ArchivedNotices(ctx); err != nil || len(n) != 1 || n[0].Days != 31 {
		t.Fatalf("notice after 31 days: %+v %v", n, err)
	}
	if err := st.LaterArchivedNotice(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.ArchivedNotices(ctx); len(n) != 0 {
		t.Fatal("notice shown right after 나중에")
	}
	st.SetClock(func() time.Time { return testNow.AddDate(0, 0, ArchivedNoticeDays+1) })
	if n, _ := st.ArchivedNotices(ctx); len(n) != 1 {
		t.Fatal("notice did not come back after 30 days")
	}
	if err := st.LaterArchivedNotice(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing member: %v", err)
	}
}

func TestResetAllRebuildsEmpty(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	newMember(t, st, "지은", 10)
	if err := st.ResetAll(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var members, axes int
	if err := st.DB().QueryRow(`SELECT (SELECT COUNT(*) FROM members), (SELECT COUNT(*) FROM axes)`).Scan(&members, &axes); err != nil {
		t.Fatal(err)
	}
	if members != 0 || axes != 10 {
		t.Fatalf("after reset members %d axes %d, want 0 and the 10 seeded axes", members, axes)
	}
}

// The export file is in the server language: English headings and words with
// CHIRON_LANG=en (the stored notes stay as written).
func TestExportMarkdownEnglish(t *testing.T) {
	t.Setenv(i18n.EnvLang, "en")
	st := migrated(t)
	ctx := context.Background()
	a := newMember(t, st, "Jieun", 10)
	seedMemberRecords(t, st, a.ID, "⟦P9⟧")
	check(t, st, "fix", a.ID, "st_stress", 1, 3, "supersedes_id = 'gone-check', override_reason = 'looked again'")
	md, err := st.ExportMarkdown(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# chiron export", "Caution: This file holds notes", "## Jieun", "### Traits", "[overwritten]",
		"[corrects check: gone-check, reason: looked again]", "### Pseudonym dictionary"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	for _, ko := range []string{"주의", "성향 축", "덮어쓰임", "가명 사전", "내보낸 때"} {
		if strings.Contains(md, ko) {
			t.Errorf("Korean %q in the English export", ko)
		}
	}
}
