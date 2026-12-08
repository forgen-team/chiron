package store

import (
	"context"
	"testing"
	"time"
)

func TestWorkCalcExcluded(t *testing.T) {
	at := func(daysAgo float64) *string {
		s := testNow.Add(-time.Duration(daysAgo * 24 * float64(time.Hour))).Format(TimeLayout)
		return &s
	}
	cases := []struct {
		name     string
		status   string
		finished *string
		want     bool
	}{
		{"끝난 지 179일", WorkDone, at(179), false},
		{"끝난 지 딱 180일은 아직 계산", WorkDone, at(180), false},
		{"끝난 지 180일 하고 한 시간", WorkDone, at(180.05), true},
		{"끝난 지 400일", WorkDone, at(400), true},
		{"끝난 날 없음", WorkDone, nil, false},
		{"그만둔 일은 원래 계산 밖", WorkDropped, at(400), false},
		{"진행 중", WorkInProgress, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := WorkCalcExcluded(c.status, c.finished, testNow); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

// 신호(delay_streak) 입력에서 끝난 지 180일 지난 일은 빠진다(진행 중인 일·최근 일은 그대로).
func TestSignalWorkLeavesOutOldFinished(t *testing.T) {
	st := migrated(t)
	m := newMember(t, st, "지은", 400)
	exec(t, st, `UPDATE members SET job_family = 'dev' WHERE id = ?`, m.ID)
	exec(t, st, `INSERT INTO work_types (key, label) VALUES ('be', '백엔드')`)
	for _, w := range []struct {
		id, status string
		fin        any
	}{{"old", "done", day(200)}, {"recent", "done", day(10)}, {"doing", "in_progress", nil}} {
		exec(t, st, `INSERT INTO work_items (id, member_id, type_key, title, estimate_hours, estimate_by, finished_at, actual_hours, status, created_at, updated_at)
			VALUES (?, ?, 'be', ?, 4, 'me', ?, 9, ?, ?, ?)`, w.id, m.ID, w.id, w.fin, w.status, day(300), day(300))
	}
	inputs, err := st.SignalInputs(context.Background(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, w := range inputs[0].Work {
		got[w.ID] = true
	}
	if got["old"] || !got["recent"] || !got["doing"] {
		t.Fatalf("signal work %v, want recent and doing only", got)
	}
}
