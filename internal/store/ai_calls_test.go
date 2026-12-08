package store

import (
	"context"
	"errors"
	"testing"
)

// pending 행만 결과로 바뀌고(끝난 행은 다시 못 바꾼다), 시작 때 남은 pending 은 interrupted 가 된다.
func TestAICallPendingFinishAndInterrupt(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	done, err := st.RecordAICall(ctx, AICall{Purpose: "extract", SentText: "⟦P1⟧ 기록", LeakCheck: "{}", Status: AICallPending})
	if err != nil {
		t.Fatal(err)
	}
	left, err := st.RecordAICall(ctx, AICall{Purpose: "extract", SentText: "⟦P1⟧ 기록 2", LeakCheck: "{}", Status: AICallPending})
	if err != nil {
		t.Fatal(err)
	}
	reply := "{}"
	if err := st.FinishAICall(ctx, done, AICall{Status: AICallOK, ResponseText: &reply}); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAICall(ctx, done, AICall{Status: AICallFailed}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finished twice: %v", err)
	}
	n, err := st.InterruptPendingAICalls(ctx)
	if err != nil || n != 1 {
		t.Fatalf("interrupted %d, %v", n, err)
	}
	got := map[string]string{}
	for _, id := range []string{done, left} {
		c, err := st.GetAICall(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		got[id] = c.Status
	}
	if got[done] != AICallOK || got[left] != AICallInterrupted {
		t.Fatalf("statuses %v", got)
	}
	if err := st.FinishAICall(ctx, left, AICall{Status: AICallOK}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finished an interrupted row: %v", err)
	}
}
