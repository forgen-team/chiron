package store

import (
	"context"
	"errors"
	"testing"
)

// 일 기록 삭제의 되돌리기: 삭제가 돌려준 묶음으로 일·고정한 예측·딸린 방해 요인·조치 연결이 그대로 돌아온다.
func TestRestoreWorkItemBringsEverythingBack(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	m, _ := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	typ, _ := st.CreateWorkType(ctx, "버그")
	w, err := st.CreateWorkItem(ctx, NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "결제 웹훅", EstimateHours: 3, EstimateBy: "me", Status: WorkPlanned})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.FixAssignment(ctx, nil, w.ID, Forecast{MemberID: m.ID, P50Hours: 3, P50Date: day(0), P90Date: day(0), ModelDetail: `{"n":1}`}); err != nil {
		t.Fatal(err)
	}
	it, err := st.CreateInterruption(ctx, NewInterruption{MemberID: m.ID, WorkItemID: &w.ID, Kind: "incident", StartsOn: day(1)})
	if err != nil {
		t.Fatal(err)
	}
	exec(t, st, `INSERT INTO interventions (id, member_id, kind, summary, started_on, related_work_item_id, created_at, updated_at)
		VALUES ('iv1', ?, 'other', '리뷰 당번 빼기', ?, ?, ?, ?)`, m.ID, day(1), w.ID, day(1), day(1))
	forecastsBefore, _ := st.ListForecasts(ctx, w.ID)

	snap, err := st.DeleteWorkItem(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Forecasts) != 1 || len(snap.InterruptionIDs) != 1 || len(snap.InterventionIDs) != 1 {
		t.Fatalf("snapshot %+v", snap)
	}
	// 삭제 뒤에는 흔적이 없다: 일·예측이 없고, 방해 요인·조치는 연결만 풀린다.
	if _, err := st.GetWorkItem(ctx, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("item must be gone: %v", err)
	}
	if fs, _ := st.ListForecasts(ctx, ""); len(fs) != 0 {
		t.Fatalf("forecasts must go with the item: %v", fs)
	}

	back, err := st.RestoreWorkItem(ctx, snap)
	if err != nil {
		t.Fatal(err)
	}
	if back.ID != w.ID || back.Title != w.Title || back.CreatedAt != w.CreatedAt || back.Status != w.Status {
		t.Fatalf("restored %+v, was %+v", back, w)
	}
	fs, _ := st.ListForecasts(ctx, w.ID)
	if len(fs) != 1 || fs[0].ID != forecastsBefore[0].ID || fs[0].MadeAt != forecastsBefore[0].MadeAt || fs[0].ModelDetail != `{"n":1}` {
		t.Fatalf("forecast back %+v, was %+v", fs, forecastsBefore)
	}
	var linkedIt, linkedIv string
	if err := st.DB().QueryRow(`SELECT work_item_id FROM work_interruptions WHERE id = ?`, it.ID).Scan(&linkedIt); err != nil || linkedIt != w.ID {
		t.Fatalf("interruption link %q %v", linkedIt, err)
	}
	if err := st.DB().QueryRow(`SELECT related_work_item_id FROM interventions WHERE id = 'iv1'`).Scan(&linkedIv); err != nil || linkedIv != w.ID {
		t.Fatalf("intervention link %q %v", linkedIv, err)
	}
}

func TestRestoreWorkItemRefusals(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	m, _ := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	typ, _ := st.CreateWorkType(ctx, "버그")
	w, _ := st.CreateWorkItem(ctx, NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "x", EstimateHours: 3, EstimateBy: "me", Status: WorkPlanned})
	snap, err := st.DeleteWorkItem(ctx, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteWorkItem(ctx, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	// 팀원을 지운 뒤에는 되살리지 않는다(데이터 지우기가 이긴다) — 아무것도 남지 않는다.
	if err := st.DeleteMember(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RestoreWorkItem(ctx, snap); !isInvalid(err) {
		t.Fatalf("restore after member delete: %v", err)
	}
	if items, _ := st.ListWorkItems(ctx, WorkItemFilter{}); len(items) != 0 {
		t.Fatalf("nothing may come back: %v", items)
	}
}

func TestRestoreWorkItemOnlyOnce(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	m, _ := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	typ, _ := st.CreateWorkType(ctx, "버그")
	w, _ := st.CreateWorkItem(ctx, NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "x", EstimateHours: 3, EstimateBy: "me", Status: WorkPlanned})
	snap, _ := st.DeleteWorkItem(ctx, w.ID)
	if _, err := st.RestoreWorkItem(ctx, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RestoreWorkItem(ctx, snap); !isInvalid(err) {
		t.Fatalf("second restore must be refused: %v", err)
	}
	// 보관한 일 종류에도 되살릴 수 있다.
	snap2, _ := st.DeleteWorkItem(ctx, w.ID)
	archived := true
	if _, err := st.UpdateWorkType(ctx, typ.Key, nil, &archived); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RestoreWorkItem(ctx, snap2); err != nil {
		t.Fatalf("restore into archived type: %v", err)
	}
}
