package store

import (
	"context"
	"testing"
	"time"
)

// 맥 수집기 작업 상태: 실행 종류별 마지막 시각(1분에 한 번만 씀), 1시간 작업이 본 5분 확인 작업,
// missing 뒤에 5분 확인이 들리면 다시 설치된 것으로 본다.
func TestCollectorStatus(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return clock })

	if got, err := st.CollectorStatus(ctx); err != nil || got.Collector || got.LastCheckAt != nil || got.CheckAgent != nil {
		t.Fatalf("empty %+v %v", got, err)
	}
	if _, _, err := st.CreateCollectorToken(ctx); err != nil {
		t.Fatal(err)
	}
	// 예전 수집기(머리글 없음)·모르는 값은 아무것도 남기지 않는다.
	for _, run := range []string{"", "weekly"} {
		if err := st.NoteCollectorRun(ctx, run, CheckAgentMissing); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := st.CollectorStatus(ctx); !got.Collector || got.LastHourlyAt != nil || got.CheckAgent != nil {
		t.Fatalf("unknown run noted %+v", got)
	}

	if err := st.NoteCollectorRun(ctx, CollectorRunHourly, CheckAgentMissing); err != nil {
		t.Fatal(err)
	}
	got, _ := st.CollectorStatus(ctx)
	if got.LastHourlyAt == nil || *got.LastHourlyAt != formatTime(clock) || got.CheckAgent == nil || *got.CheckAgent != CheckAgentMissing || got.LastCheckAt != nil {
		t.Fatalf("hourly missing %+v", got)
	}
	// 같은 분 안의 호출은 시각을 다시 쓰지 않는다.
	first := clock
	clock = clock.Add(30 * time.Second)
	_ = st.NoteCollectorRun(ctx, CollectorRunHourly, "")
	if got, _ := st.CollectorStatus(ctx); *got.LastHourlyAt != formatTime(first) || *got.CheckAgent != CheckAgentMissing {
		t.Fatalf("rewritten within a minute %+v", got)
	}

	// 다시 설치해 5분 확인이 들리면 ok.
	clock = clock.Add(5 * time.Minute)
	if err := st.NoteCollectorRun(ctx, CollectorRunCheck, CheckAgentMissing); err != nil {
		t.Fatal(err)
	}
	got, _ = st.CollectorStatus(ctx)
	if got.LastCheckAt == nil || *got.LastCheckAt != formatTime(clock) || *got.CheckAgent != CheckAgentOK {
		t.Fatalf("check heard after missing %+v", got)
	}

	// 다음 1시간 작업이 다시 missing 이라고 하면(그 뒤 5분 확인 없음) missing.
	clock = clock.Add(time.Hour)
	_ = st.NoteCollectorRun(ctx, CollectorRunHourly, CheckAgentMissing)
	if got, _ := st.CollectorStatus(ctx); *got.CheckAgent != CheckAgentMissing {
		t.Fatalf("missing again %+v", got)
	}
	clock = clock.Add(time.Hour)
	_ = st.NoteCollectorRun(ctx, CollectorRunHourly, CheckAgentOK)
	if got, _ := st.CollectorStatus(ctx); *got.CheckAgent != CheckAgentOK {
		t.Fatalf("ok %+v", got)
	}
}
