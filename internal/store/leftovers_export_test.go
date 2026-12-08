package store

import (
	"context"
	"strings"
	"testing"
)

// seedEveryTable puts at least one row about the member in every table that
// holds member data (stages 1–6.5), with ids prefixed by p.
func seedEveryTable(t *testing.T, st *SQLiteStore, id, p string) {
	t.Helper()
	d := day(3)
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO scenarios (id, kind, axis_key, text, source, member_id, created_at) VALUES (?, 'A_pref', 'intake', '내가 쓴 질문', '직접', ?, ?)`, []any{p + "sc", id, d}},
		{`INSERT INTO evidence (id, member_id, axis_key, source_kind, observed_at, mode, grade, quote, created_at) VALUES (?, ?, 'intake', 'manual', ?, 'did', 'G1', '인용', ?)`, []any{p + "ev", id, d, d}},
		{`INSERT INTO hypotheses (id, member_id, axis_key, statement, confidence, confidence_detail, created_at, updated_at) VALUES (?, ?, 'intake', '가설', 'low', '{}', ?, ?)`, []any{p + "hy", id, d, d}},
		{`INSERT INTO hypothesis_evidence (hypothesis_id, evidence_id, stance) VALUES (?, ?, 'support')`, []any{p + "hy", p + "ev"}},
		{`INSERT INTO meetings (id, member_id, status, held_at, created_at, updated_at) VALUES (?, ?, 'held', ?, ?, ?)`, []any{p + "mt", id, d, d, d}},
		{`INSERT INTO meeting_items (meeting_id, scenario_id, position, reason, picked_by) VALUES (?, 'bank-intake-A1', 1, '이유', 'engine')`, []any{p + "mt"}},
		{`INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, state, created_at) VALUES (?, ?, 'meeting', ?, '{"axis_key":"intake","grade":"G2","quote":"대기 근거 후보"}', 'pending', ?)`, []any{p + "ec", id, p + "mt", d}},
		{`INSERT INTO state_checks (id, member_id, axis_key, observed_at, level, basis_note, basis_mode, source_kind, created_at) VALUES (?, ?, 'st_energy', ?, 3, '근거', 'did', 'manual', ?)`, []any{p + "ck", id, d, d}},
		{`INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, state, created_at) VALUES (?, ?, 'st_energy', 'meeting', ?, '대기 상태 후보', 'self_report', 'pending', ?)`, []any{p + "sc2", id, p + "mt", d}},
		{`INSERT INTO signals (id, member_id, rule_key, fingerprint, basis, created_at) VALUES (?, ?, 'no_meeting', ?, '{}', ?)`, []any{p + "sg", id, p + "fp", d}},
		{`INSERT INTO interventions (id, member_id, kind, summary, started_on, related_signal_id, created_at, updated_at) VALUES (?, ?, 'rest', '휴식 권유', ?, ?, ?, ?)`, []any{p + "iv", id, d[:10], p + "sg", d, d}},
		{`INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, created_at) VALUES (?, ?, '상황', '예측', ?, '{}', ?)`, []any{p + "rh", id, d, d}},
		{`INSERT INTO rehearsal_branches (id, rehearsal_id, rank, summary, sample_reply, basis) VALUES (?, ?, 1, '갈래 요약', '…', '[]')`, []any{p + "rb", p + "rh"}},
		{`INSERT INTO rehearsal_turns (id, rehearsal_id, branch_id, speaker, text, created_at) VALUES (?, ?, ?, 'me', '말', ?)`, []any{p + "rt", p + "rh", p + "rb", d}},
		{`INSERT OR IGNORE INTO work_types (key, label) VALUES ('be', '백엔드')`, nil},
		{`INSERT INTO work_items (id, member_id, type_key, title, estimate_hours, estimate_by, status, created_at, updated_at) VALUES (?, ?, 'be', '일', 4, 'me', 'planned', ?, ?)`, []any{p + "wi", id, d, d}},
		{`INSERT INTO work_interruptions (id, member_id, work_item_id, kind, starts_on, created_at) VALUES (?, ?, ?, 'incident', ?, ?)`, []any{p + "in", id, p + "wi", d[:10], d}},
		{`INSERT INTO forecasts (id, work_item_id, member_id, made_at, p05_hours, p25_hours, p50_hours, p75_hours, p95_hours, model_detail) VALUES (?, ?, ?, ?, 2, 3, 4, 5, 8, '{}')`, []any{p + "fc", p + "wi", id, d}},
		{`INSERT INTO estimate_reviews (id, member_id, type_key, shown_ratio, member_view, reviewed_at) VALUES (?, ?, 'be', 1.2, '리뷰 대기 빼면 1.1배쯤', ?)`, []any{p + "er", id, d}},
		{`INSERT INTO signal_rules (rule_key, member_id, enabled, params, reason, updated_at) VALUES ('state_drop', ?, 1, '{"step":3}', '원래 기복이 큼', ?)`, []any{id, d}},
		{`INSERT INTO axis_weights (axis_key, member_id, importance, updated_at) VALUES ('intake', ?, 1.5, ?)`, []any{id, d}},
		{`INSERT INTO tuning_log (id, target, reason, created_at) VALUES (?, ?, '사유', ?)`, []any{p + "tl", "signal_rules:" + id, d}},
		{`INSERT INTO pseudonym_entries (id, kind, member_id, surface, token) VALUES (?, 'person', ?, ?, ?)`, []any{p + "pe", id, p + "별칭", "⟦" + p + "⟧"}},
		{`INSERT INTO pseudonym_entries (id, kind, surface, token) VALUES (?, 'person', ?, ?)`, []any{p + "pe2", p + "다른표기", "⟦" + p + "⟧"}},
		{`INSERT INTO ai_calls (id, purpose, sent_text, leak_check, status, created_at, member_id) VALUES (?, 'extract', '본문', '{}', 'ok', ?, ?)`, []any{p + "ai", d, id}},
		{`INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, called, fetched, new_count, started_at) VALUES (?, 'run', ?, 'manual', 7, 1, 1, 1, ?)`, []any{p + "sp", id, d}},
		{`INSERT INTO slack_messages (id, member_id, pull_id, channel, channel_id, ts, permalink, text, posted_at, created_at) VALUES (?, ?, ?, 'dev', 'C1', ?, 'https://acme.slack.com/archives/C1/p1', '슬랙 원문', ?, ?)`, []any{p + "sm", id, p + "sp", p + "1.0", d, d}},
		{`INSERT INTO hypotheses (id, member_id, axis_key, statement, origin, confidence, confidence_detail, created_at, updated_at) VALUES (?, ?, 'blocked', '내가 본 판단', 'judgment', 'unknown', '{}', ?, ?)`, []any{p + "jh", id, d, d}},
		{`INSERT INTO judgment_checks (id, member_id, hypothesis_ids, scope, state, notes, created_at) VALUES (?, ?, '[]', '{}', 'done', '{}', ?)`, []any{p + "jc", id, d}},
		{`INSERT INTO judgment_findings (id, check_id, member_id, hypothesis_id, verdict, source_kind, slack_message_id, quote, position, created_at) VALUES (?, ?, ?, ?, 'contradicts', 'slack', ?, '슬랙 원문', 0, ?)`, []any{p + "jf", p + "jc", id, p + "jh", p + "sm", d}},
	}
	for _, s := range stmts {
		exec(t, st, s.q, s.args...)
	}
	// 019 이후 표(이전 단계 마이그레이션을 시험하는 테스트에서는 아직 없다).
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'calendar_events'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO calendar_events (event_id, member_id, start_at, end_at, meeting_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, p+"ce", id, d, d, p+"mt", d, d)
	}
	// 022 성향 표현.
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'member_portraits'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO member_portraits (member_id, line, line_origin, updated_at) VALUES (?, '막히면 바로 묻는 편', 'ai', ?)`, id, d)
		exec(t, st, `INSERT INTO portrait_items (id, member_id, kind, axis_key, text, evidence_ids, position, origin, created_at) VALUES (?, ?, 'works', 'intake', '범위를 먼저 같이 정하기', ?, 0, 'ai', ?)`,
			p+"pi", id, `["`+p+`ev"]`, d)
	}
	// 023 요즘 변화 집계.
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'activity_daily'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO activity_daily (member_id, day, posts, updated_at) VALUES (?, '2026-11-30', 3, ?)`, id, d)
	}
	// 024 GitHub·Jira 활동과 되긁기.
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'activity_events'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO activity_events (id, member_id, source, kind, ext_key, title, at, ext_id, created_at, updated_at)
			VALUES (?, ?, 'j', 'assigned', 'PAY-1', '결제 시간 초과 조사', ?, 'PAY-1:assigned', ?, ?)`, p+"ae", id, d, d, d)
		exec(t, st, `INSERT INTO activity_sync (member_id, source, synced_at) VALUES (?, 'j', ?)`, id, d)
		exec(t, st, `INSERT INTO backfill_requests (member_id, requested_at) VALUES (?, ?)`, id, d)
	}
	// 025 1:1 이야깃거리·안건 체크.
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'meeting_topics'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO meeting_topics (id, meeting_id, section, source, kind, text, position, created_at) VALUES (?, ?, 'member', 'm', 'note', '이직 고민', 1, ?)`, p+"tp", p+"mt", d)
		exec(t, st, `INSERT INTO meeting_agenda_checks (meeting_id, item_key, checked_at) VALUES (?, ?, ?)`, p+"mt", "topic:"+p+"tp", d)
	}
	// 026 약속.
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'promises'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO promises (id, member_id, owner, text, due_on, link_source, link_key, status, meeting_id, created_at, updated_at) VALUES (?, ?, 'member', '런북 쓰기', '2026-12-04', 'j', 'PAY-415', 'todo', ?, ?, ?)`,
			p+"pr", id, p+"mt", d, d)
	}
	// 028 슬랙 이어 받기.
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'slack_resume'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO slack_resume (member_id, reason, days, opened_at, updated_at) VALUES (?, 'backfill', 56, ?, ?)`, id, d, d)
	}
	// 027 성장 기록.
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'growth_goals'`).Scan(&n); err == nil && n == 1 {
		exec(t, st, `INSERT INTO growth_goals (id, member_id, quarter, title, created_at, updated_at) VALUES (?, ?, '2026-Q4', '설계 리뷰 주도', ?, ?)`, p+"gg", id, d, d)
		exec(t, st, `INSERT INTO growth_notes (id, member_id, kind, text, happened_on, created_at) VALUES (?, ?, 'thx', '받은 감사', '2026-11-20', ?)`, p+"gn", id, d)
	}
}

// memberTables are the tables memberFilter covers, from the schema.
func memberTables(t *testing.T, st *SQLiteStore) []string {
	t.Helper()
	ctx := context.Background()
	names, err := tableNames(ctx, st.DB())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range names {
		if _, ok, err := memberFilter(ctx, st.DB(), n); err != nil {
			t.Fatal(err)
		} else if ok {
			out = append(out, n)
		}
	}
	return out
}

// 팀원별 JSON 내보내기에 단계 1~6.5 의 모든 팀원 표가 들어가고(대기 후보 포함),
// 팀원 삭제 뒤에는 그 팀원 행이 어느 표에도 남지 않는다. 표 목록은 스키마에서 읽으므로
// 새 표가 생기면 이 시드에 넣을 때까지 실패한다.
func TestExportAndDeleteCoverEveryMemberTable(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a := newMember(t, st, "지은", 30)
	b := newMember(t, st, "민수", 30)
	seedEveryTable(t, st, a.ID, "a")
	seedEveryTable(t, st, b.ID, "b")
	tables := memberTables(t, st)
	for _, want := range []string{"state_checks", "state_candidates", "interventions", "rehearsals", "rehearsal_branches", "rehearsal_turns",
		"forecasts", "estimate_reviews", "evidence_candidates", "meeting_items", "signal_rules", "axis_weights", "tuning_log", "pseudonym_entries",
		"slack_pulls", "slack_messages", "judgment_checks", "judgment_findings"} {
		if !strings.Contains(","+strings.Join(tables, ",")+",", ","+want+",") {
			t.Errorf("member export does not cover %s", want)
		}
	}
	exA, err := st.ExportMember(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	exB, err := st.ExportMember(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		rows := exA.Tables[table]
		if len(rows) == 0 {
			t.Errorf("member export %s: no rows (seed it in seedEveryTable)", table)
		}
		for _, r := range rows {
			if strings.HasPrefix(str(r["id"]), "b") || str(r["member_id"]) == b.ID {
				t.Errorf("member export %s carries the other member's row %v", table, r)
			}
		}
	}
	if got := len(exA.Tables["pseudonym_entries"]); got != 2 {
		t.Errorf("pseudonym entries %d, want both spellings of the token", got)
	}
	if got := len(exA.Tables["meeting_items"]); got != 1 {
		t.Errorf("meeting items %d, want the bank question of the member's meeting", got)
	}
	if err := st.DeleteMember(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	all, err := st.ExportAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		for _, r := range all.Tables[table] {
			for col, v := range r {
				if sv := str(v); sv == a.ID || (col == "id" && strings.HasPrefix(sv, "a") && len(sv) < 6) || strings.Contains(sv, a.ID) {
					t.Errorf("after delete %s still has the member's row (%s=%s)", table, col, sv)
				}
			}
		}
		if len(exB.Tables[table]) > 0 && len(all.Tables[table]) < len(exB.Tables[table]) {
			t.Errorf("delete removed the other member's %s rows", table)
		}
	}
}

// 팀원별 Markdown: 단계 4·5·6.5 기록도 글자로 들어간다(대기 후보는 '확정 전' 표시).
func TestMarkdownCarriesLaterStages(t *testing.T) {
	st := migrated(t)
	m := newMember(t, st, "지은", 30)
	seedEveryTable(t, st, m.ID, "a")
	exec(t, st, `UPDATE rehearsals SET actual_branch_id = 'arb', actual_reaction = '실제 반응', outcome_at = ? WHERE id = 'arh'`, day(1))
	md, err := st.ExportMarkdown(context.Background(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### AI 후보(상태·근거)", "「대기 상태 후보」", "「대기 근거 후보」 — 확정 전(계산·화면에 안 씀)",
		"### 일 예측 고정본·추정 확인", "90% 2~8h", "「리뷰 대기 빼면 1.1배쯤」", "갈래 1: 갈래 요약 ← 실제와 맞은 갈래",
		"### 상태 체크", "### 조치", "휴식 권유", "a다른표기 → ⟦a⟧", "### 슬랙에서 가져온 메시지", "#dev 「슬랙 원문」",
		"- 가설(출처: 내 판단): 내가 본 판단", "### 판단 점검", "어긋남 · 슬랙 「슬랙 원문」"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
}
