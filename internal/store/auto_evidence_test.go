package store

import (
	"context"
	"testing"
	"time"
)

// 초안보다 새 근거가 있거나(추가) 근거가 빠졌으면(빼기) 다시 계산할 팀원이다. 초안 뒤로 바뀐 게 없으면 아니다.
func TestStalePortraitMembers(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	clock := testNow
	st.SetClock(func() time.Time { return clock })
	m := newMember(t, st, "지은", 30)
	newMember(t, st, "민수", 30) // 근거 없는 팀원은 대상이 아니다
	stale := func() []string {
		t.Helper()
		ids, err := st.StalePortraitMembers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if ids := stale(); len(ids) != 0 {
		t.Fatalf("no evidence yet: %v", ids)
	}
	day := testNow.AddDate(0, 0, -1).Format(TimeLayout)
	ev, err := st.AddEvidence(ctx, NewEvidence{MemberID: m.ID, AxisKey: "blocked", SourceKind: "manual", ObservedAt: day, Mode: "did", Grade: "G1", Quote: "막히면 바로 물어봤다"})
	if err != nil {
		t.Fatal(err)
	}
	if ev.AutoAt != nil {
		t.Fatal("manual evidence marked auto")
	}
	if ids := stale(); len(ids) != 1 || ids[0] != m.ID {
		t.Fatalf("evidence and no draft: %v", ids)
	}
	clock = clock.Add(time.Minute)
	drafted := formatTime(clock)
	if err := st.SavePortrait(ctx, PortraitRecord{MemberID: m.ID, DraftedAt: &drafted, DraftSource: "rules"}); err != nil {
		t.Fatal(err)
	}
	if ids := stale(); len(ids) != 0 {
		t.Fatalf("after the draft: %v", ids)
	}
	// 옛 계약으로 만든 AI 초안은 근거가 그대로여도 한 번 다시 만든다(왜·6축 요약을 채우려고). 새 계약이면 아니다.
	if err := st.SavePortrait(ctx, PortraitRecord{MemberID: m.ID, DraftedAt: &drafted, DraftSource: "ai"}); err != nil {
		t.Fatal(err)
	}
	if ids := stale(); len(ids) != 1 || ids[0] != m.ID {
		t.Fatalf("old-contract AI draft: %v", ids)
	}
	contract := PortraitContract
	if err := st.SavePortrait(ctx, PortraitRecord{MemberID: m.ID, DraftedAt: &drafted, DraftSource: "ai", Contract: contract}); err != nil {
		t.Fatal(err)
	}
	if ids := stale(); len(ids) != 0 {
		t.Fatalf("current-contract AI draft: %v", ids)
	}
	clock = clock.Add(time.Minute)
	if _, err := st.SetEvidenceExcluded(ctx, m.ID, ev.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if ids := stale(); len(ids) != 1 || ids[0] != m.ID {
		t.Fatalf("after 빼기: %v", ids)
	}
	yes := true
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{Archived: &yes}); err != nil {
		t.Fatal(err)
	}
	if ids := stale(); len(ids) != 0 {
		t.Fatalf("archived member: %v", ids)
	}
}
