package store

import (
	"context"
	"errors"
	"testing"
)

func TestWorkItemStatusRules(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	m, err := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	if err != nil {
		t.Fatal(err)
	}
	typ, err := st.CreateWorkType(ctx, "리팩터링")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateWorkType(ctx, "리팩터링"); !isInvalid(err) {
		t.Fatalf("duplicate label: %v", err)
	}
	base := NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "API 정리", EstimateHours: 8, EstimateBy: "me"}

	tests := []struct {
		name    string
		status  string
		actual  *float64
		wantErr bool
		started bool
		done    bool
	}{
		{"planned has no timestamps", WorkPlanned, nil, false, false, false},
		{"in progress gets a start", WorkInProgress, nil, false, true, false},
		{"done needs actual hours", WorkDone, nil, true, false, false},
		{"done gets a finish", WorkDone, hoursPtr(9.5), false, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			in.Status, in.ActualHours = tc.status, tc.actual
			w, err := st.CreateWorkItem(ctx, in)
			if tc.wantErr {
				if !isInvalid(err) {
					t.Fatalf("want invalid, got %v", err)
				}
				return
			}
			if err != nil || (w.StartedAt != nil) != tc.started || (w.FinishedAt != nil) != tc.done {
				t.Fatalf("item %+v err %v", w, err)
			}
		})
	}

	archived := true
	if _, err := st.UpdateWorkType(ctx, typ.Key, nil, &archived); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateWorkItem(ctx, base); !isInvalid(err) {
		t.Fatalf("archived type must refuse new work: %v", err)
	}
	base.MemberID = "missing"
	if _, err := st.CreateWorkItem(ctx, base); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing member: %v", err)
	}
}

func TestFixAssignmentMovesPlannedItem(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	a, _ := st.CreateMember(ctx, NewMember{DisplayName: "가", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	b, _ := st.CreateMember(ctx, NewMember{DisplayName: "나", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	typ, _ := st.CreateWorkType(ctx, "버그")
	w, err := st.CreateWorkItem(ctx, NewWorkItem{MemberID: a.ID, TypeKey: typ.Key, Title: "x", EstimateHours: 3, EstimateBy: "me", Status: WorkPlanned})
	if err != nil {
		t.Fatal(err)
	}
	moved, f, err := st.FixAssignment(ctx, nil, w.ID, Forecast{MemberID: b.ID, P50Date: day(0), P90Date: day(0), ModelDetail: "{}"})
	if err != nil || moved.MemberID != b.ID || f.WorkItemID == nil || *f.WorkItemID != w.ID {
		t.Fatalf("moved %+v forecast %+v err %v", moved, f, err)
	}
	if err := st.DeleteMember(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if rows, err := st.ListForecasts(ctx, ""); err != nil || len(rows) != 0 {
		t.Fatalf("forecasts must go with the member: %v %v", rows, err)
	}
}

func isInvalid(err error) bool {
	var inv *InvalidError
	return errors.As(err, &inv)
}

func hoursPtr(v float64) *float64 { return &v }

// 생성·수정 응답도 목록과 같은 '계산 제외'(끝난 지 WorkCalcDays 지남)를 담는다.
func TestWorkItemCalcExcludedOnCreate(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	m, err := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	if err != nil {
		t.Fatal(err)
	}
	typ, err := st.CreateWorkType(ctx, "리팩터링")
	if err != nil {
		t.Fatal(err)
	}
	old := formatTime(st.now().AddDate(0, 0, -(WorkCalcDays + 10)))
	start := formatTime(st.now().AddDate(0, 0, -(WorkCalcDays + 12)))
	hours := 6.0
	w, err := st.CreateWorkItem(ctx, NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "옛 일", EstimateHours: 5, EstimateBy: "me",
		Status: WorkDone, StartedAt: &start, FinishedAt: &old, ActualHours: &hours})
	if err != nil {
		t.Fatal(err)
	}
	if !w.CalcExcluded {
		t.Fatalf("a done item that finished %d+ days ago must come back calcExcluded: %+v", WorkCalcDays, w)
	}
	fresh, err := st.CreateWorkItem(ctx, NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "새 일", EstimateHours: 5, EstimateBy: "me", Status: WorkPlanned})
	if err != nil || fresh.CalcExcluded {
		t.Fatalf("a new planned item is counted: %+v %v", fresh, err)
	}
}

// testDev: allocation runs on dev members only (011 직군).
var testDev = JobDev
