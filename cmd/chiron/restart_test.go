package main

import (
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
)

// 보내는 도중 프로세스가 죽으면(기록은 먼저 썼고 결과는 못 씀) 다시 시작했을 때 그 행이
// "결과 모름(중단됨)" = interrupted 로 보인다. 결과가 있는 행은 그대로다.
func TestRestartShowsPendingSendAsInterrupted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chiron.db")
	st, err := openStore(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.RecordAICall(t.Context(), store.AICall{Purpose: "extract", SentText: "⟦P1⟧ 기록", LeakCheck: "{}", Status: store.AICallPending})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordAICall(t.Context(), store.AICall{Purpose: "extract", LeakCheck: "{}", Status: store.AICallHeld}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close() // 결과를 쓰기 전에 끝난 실행

	st, err = openStore(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	calls, err := st.ListAICalls(t.Context(), 10)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range calls {
		got[c.Status] = c.ID
	}
	if len(calls) != 2 || got[store.AICallInterrupted] != pending || got[store.AICallHeld] == "" || got[store.AICallPending] != "" {
		t.Fatalf("after restart %+v", calls)
	}
}
