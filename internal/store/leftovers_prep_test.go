package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/persona"
)

// 상태 축과 면담 준비: 상태 체크 줄은 확정된 state_checks 만 본다(AI 후보·제외·덮어쓰인 값 빼고),
// 기준 날 수는 settings.state_recency_days(없으면 21일).
func TestPrepStateCheckLine(t *testing.T) {
	cases := []struct {
		name     string
		seed     func(t *testing.T, st *SQLiteStore, id string)
		wantDue  bool
		wantDays int
		wantAt   string // "" = no confirmed check
	}{
		{"체크 없음 → 체크하기", func(*testing.T, *SQLiteStore, string) {}, true, 21, ""},
		{"10일 전 체크 → 아직", func(t *testing.T, st *SQLiteStore, id string) { check(t, st, "c1", id, "st_energy", 10, 3, "") }, false, 21, day(10)},
		{"21일 전은 경계 안", func(t *testing.T, st *SQLiteStore, id string) { check(t, st, "c1", id, "st_energy", 21, 3, "") }, false, 21, day(21)},
		{"22일 전 → 체크하기", func(t *testing.T, st *SQLiteStore, id string) { check(t, st, "c1", id, "st_energy", 22, 3, "") }, true, 21, day(22)},
		{"설정 30일이면 22일 전은 아직", func(t *testing.T, st *SQLiteStore, id string) {
			check(t, st, "c1", id, "st_energy", 22, 3, "")
			exec(t, st, `INSERT INTO settings (key, value) VALUES ('state_recency_days', '30')`)
		}, false, 30, day(22)},
		{"AI 후보는 체크가 아님", func(t *testing.T, st *SQLiteStore, id string) {
			check(t, st, "c1", id, "st_energy", 40, 3, "")
			exec(t, st, `INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, state, created_at)
				VALUES ('sc1', ?, 'st_energy', 'meeting', 'mt1', '요즘 지쳤다고 함', 'self_report', 'pending', ?)`, id, day(1))
		}, true, 21, day(40)},
		{"제외된 체크·덮어쓰인 원래 값은 빼고", func(t *testing.T, st *SQLiteStore, id string) {
			check(t, st, "old", id, "st_energy", 30, 3, "")
			check(t, st, "gone", id, "st_energy", 2, 1, "excluded_at = '2026-11-24T00:00:00.000Z', exclude_reason = '잘못 넣음'")
			check(t, st, "orig", id, "st_stress", 3, 2, "")
			check(t, st, "fix", id, "st_stress", 25, 3, "supersedes_id = 'orig', override_reason = '날짜 고침'")
		}, true, 21, day(25)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := migrated(t)
			m := newMember(t, st, "지은", 100)
			c.seed(t, st, m.ID)
			res, err := st.GetPrep(context.Background(), m.ID)
			if err != nil {
				t.Fatal(err)
			}
			pc := res.Context
			if pc.StateCheckDue != c.wantDue || pc.StateRecencyDays != c.wantDays {
				t.Fatalf("due %v days %d, want %v %d", pc.StateCheckDue, pc.StateRecencyDays, c.wantDue, c.wantDays)
			}
			if got := deref(pc.LastStateCheckAt); got != c.wantAt {
				t.Fatalf("last check %q, want %q", got, c.wantAt)
			}
		})
	}
}

// 열린 조치가 있으면 그 시작 뒤의 확정 체크 수("조치 뒤 체크 n건").
func TestPrepChecksAfterIntervention(t *testing.T) {
	st := migrated(t)
	m := newMember(t, st, "지은", 100)
	exec(t, st, `INSERT INTO interventions (id, member_id, kind, summary, started_on, created_at, updated_at)
		VALUES ('iv', ?, 'reduce_load', '리뷰 당번 빼기', ?, ?, ?)`, m.ID, day(10)[:10], day(10), day(10))
	check(t, st, "before", m.ID, "st_energy", 12, 2, "")
	check(t, st, "after1", m.ID, "st_energy", 5, 3, "")
	check(t, st, "after2", m.ID, "st_stress", 2, 3, "excluded_at = '2026-11-24T00:00:00.000Z', exclude_reason = 'x'")
	res, err := st.GetPrep(context.Background(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	oi := res.Context.OpenIntervention
	if oi == nil || oi.Summary != "리뷰 당번 빼기" || oi.ChecksAfter != 1 {
		t.Fatalf("open intervention %+v, want 1 confirmed check after it", oi)
	}
}

// rehearsal stores one recorded rehearsal: the rank-1 branch leans on axes,
// actualRank is the matched branch (0 = none matched).
func rehearsal(t *testing.T, st *SQLiteStore, memberID string, n, daysAgo, actualRank int, axes ...string) {
	t.Helper()
	id := fmt.Sprintf("r%d", n)
	basis := []string{}
	for _, a := range axes {
		// 저장 형식은 rehearse.Basis 그대로(axisKey).
		basis = append(basis, fmt.Sprintf(`{"axisKey":%q,"hypothesisId":"h","evidenceIds":[]}`, a))
	}
	exec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, outcome_at, my_prediction_hit, created_at)
		VALUES (?, ?, '마감 당김', '미룰 것', ?, '{}', ?, 0, ?)`, id, memberID, day(daysAgo+1), day(daysAgo), day(daysAgo+1))
	exec(t, st, `INSERT INTO rehearsal_branches (id, rehearsal_id, rank, summary, sample_reply, basis) VALUES (?, ?, 1, '1순위', '…', ?), (?, ?, 2, '2순위', '…', '[]')`,
		id+"b1", id, "["+strings.Join(basis, ",")+"]", id+"b2", id)
	if actualRank > 0 {
		exec(t, st, `UPDATE rehearsals SET actual_branch_id = ? WHERE id = ?`, fmt.Sprintf("%sb%d", id, actualRank), id)
	}
}

// 보정 행동 (2): 에이전트 1순위가 연속 3번 빗나가면 그 축이 다음 준비에서 앞에 오고 이유에 적힌다.
func TestPrepRehearsalMissStreak(t *testing.T) {
	cases := []struct {
		name  string
		ranks []int // oldest first; 1 = rank 1 hit
		want  bool
	}{
		{"연속 3번 빗나감", []int{2, 0, 2}, true},
		{"2번만 빗나감", []int{2, 2}, false},
		{"마지막에 맞음", []int{2, 2, 2, 1}, false},
		{"맞은 뒤 다시 3번 빗나감", []int{1, 2, 2, 0}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := migrated(t)
			m := newMember(t, st, "지은", 100)
			for i, r := range c.ranks {
				rehearsal(t, st, m.ID, i, 20-i, r, "channel")
			}
			res, err := st.ReselectPrep(context.Background(), m.ID, persona.Purpose{})
			if err != nil {
				t.Fatal(err)
			}
			q := res.Prep.Questions
			got := len(q) > 0 && q[0].AxisKey == "channel" && strings.Contains(q[0].Reason, "연습에서 예측이 계속 빗나간 축")
			if got != c.want {
				t.Fatalf("first question %s %q, want channel with the note = %v", q[0].AxisKey, q[0].Reason, c.want)
			}
		})
	}
}

func TestBasisAxesReadsStoredForm(t *testing.T) {
	got, err := basisAxes(`[{"axisKey":"channel","evidenceIds":[]},{"axis_key":"intake"},{}]`)
	if err != nil || strings.Join(got, ",") != "channel,intake," {
		t.Fatalf("basis axes %v %v", got, err)
	}
	if _, err := basisAxes(`{`); err == nil {
		t.Fatal("broken basis accepted")
	}
}
