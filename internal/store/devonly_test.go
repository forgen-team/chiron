package store

import (
	"context"
	"errors"
	"testing"
)

// 배분·속도는 개발 직군만(011, 직군): 일 기록 담당자·이동·추정 확인은 dev 만, 다른 직군·미정은 400.
func TestWorkItemOwnerMustBeDev(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	typ, err := st.CreateWorkType(ctx, "백엔드")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := st.CreateMember(ctx, NewMember{DisplayName: "민수", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	if err != nil {
		t.Fatal(err)
	}
	devItem, err := st.CreateWorkItem(ctx, NewWorkItem{MemberID: dev.ID, TypeKey: typ.Key, Title: "dev 일", EstimateHours: 4, EstimateBy: "me", Status: WorkPlanned})
	if err != nil {
		t.Fatal(err)
	}
	job := func(s string) *string { return &s }
	cases := []struct {
		name string
		job  *string
		ok   bool
	}{
		{"개발", job(JobDev), true},
		{"디자인", job(JobDesign), false},
		{"기획", job(JobPM), false},
		{"CX", job(JobCX), false},
		{"기타", job(JobOther), false},
		{"미정", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := st.CreateMember(ctx, NewMember{DisplayName: c.name, MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: c.job})
			if err != nil {
				t.Fatal(err)
			}
			if m.Allocatable() != c.ok {
				t.Fatalf("Allocatable %v", m.Allocatable())
			}
			_, err = st.CreateWorkItem(ctx, NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "일", EstimateHours: 4, EstimateBy: "me", Status: WorkPlanned})
			checkDevOnly(t, "생성", err, c.ok)
			_, _, err = st.UpdateWorkItem(ctx, devItem.ID, WorkItemPatch{MemberID: &m.ID})
			checkDevOnly(t, "담당자 바꾸기", err, c.ok)
			if c.ok { // move it back for the next case
				if _, _, err := st.UpdateWorkItem(ctx, devItem.ID, WorkItemPatch{MemberID: &dev.ID}); err != nil {
					t.Fatal(err)
				}
			}
			_, err = st.CreateEstimateReview(ctx, EstimateReview{MemberID: m.ID, TypeKey: typ.Key, ShownRatio: 1.2, MemberView: "비슷해요"})
			checkDevOnly(t, "추정 확인", err, c.ok)
		})
	}
	if _, err := st.CreateWorkItem(ctx, NewWorkItem{MemberID: "missing", TypeKey: typ.Key, Title: "일", EstimateHours: 4, EstimateBy: "me", Status: WorkPlanned}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing member: %v", err)
	}
}

func checkDevOnly(t *testing.T, what string, err error, ok bool) {
	t.Helper()
	var inv *InvalidError
	switch {
	case ok && err != nil:
		t.Fatalf("%s: dev must be allowed: %v", what, err)
	case !ok && (!errors.As(err, &inv) || inv.Msg.Key != DevOnlyKey):
		t.Fatalf("%s: want %q, got %v", what, DevOnlyKey, err)
	}
}

// 직군: 저장·바꾸기·미정으로 되돌리기("").
func TestMemberJobFamily(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	m, err := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if err != nil || m.JobFamily != nil {
		t.Fatalf("new member job %v err %v", m.JobFamily, err)
	}
	design := JobDesign
	if m, err = st.UpdateMember(ctx, m.ID, MemberPatch{JobFamily: &design}); err != nil || *m.JobFamily != JobDesign {
		t.Fatalf("set job: %+v %v", m.JobFamily, err)
	}
	clear := ""
	if m, err = st.UpdateMember(ctx, m.ID, MemberPatch{JobFamily: &clear}); err != nil || m.JobFamily != nil {
		t.Fatalf("clear job: %+v %v", m.JobFamily, err)
	}
	if _, err := st.DB().Exec(`UPDATE members SET job_family = 'sales' WHERE id = ?`, m.ID); err == nil {
		t.Fatal("CHECK must refuse an unknown job family")
	}
}

// 다른 직군의 기존 일 기록은 지우지 않지만 신호(delay_streak)·D2 입력에서 빠진다.
func TestNonDevWorkLeftOutOfSignalsAndCheck(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	exec(t, st, `INSERT INTO work_types (key, label) VALUES ('be', '백엔드')`)
	for _, c := range []struct {
		name string
		job  any
		want bool
	}{{"개발", "dev", true}, {"디자인", "design", false}, {"미정", nil, false}} {
		m := newMember(t, st, c.name, 100)
		exec(t, st, `UPDATE members SET job_family = ? WHERE id = ?`, c.job, m.ID)
		id := "w-" + m.ID
		exec(t, st, `INSERT INTO work_items (id, member_id, type_key, title, estimate_hours, estimate_by, finished_at, actual_hours, status, created_at, updated_at)
			VALUES (?, ?, 'be', '일', 4, 'me', ?, 9, 'done', ?, ?)`, id, m.ID, day(5), day(10), day(10))
		exec(t, st, `INSERT INTO forecasts (id, work_item_id, member_id, made_at, p05_hours, p25_hours, p50_hours, p75_hours, p95_hours, p50_date, p90_date, model_detail)
			VALUES (?, ?, ?, ?, 1, 2, 3, 4, 5, ?, ?, '{}')`, "f-"+m.ID, id, m.ID, day(10), day(8), day(7))
	}
	inputs, err := st.SignalInputs(ctx, testNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range inputs {
		m, err := st.GetMember(ctx, in.MemberID)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(in.Work) == 1; got != m.Allocatable() {
			t.Fatalf("%s: signal work %d", m.DisplayName, len(in.Work))
		}
	}
	checked, err := st.ListCheckedForecasts(ctx)
	if err != nil || len(checked) != 1 {
		t.Fatalf("checked %d want 1 (dev only), err %v", len(checked), err)
	}
	items, err := st.ListWorkItems(ctx, WorkItemFilter{})
	if err != nil || len(items) != 3 {
		t.Fatalf("records stay: %d %v", len(items), err)
	}
}

// PR 링크(external_ref): 저장·지우기.
func TestWorkItemExternalRef(t *testing.T) {
	ctx := context.Background()
	st := migrated(t)
	typ, _ := st.CreateWorkType(ctx, "백엔드")
	m, _ := st.CreateMember(ctx, NewMember{DisplayName: "민수", MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: &testDev})
	link := "https://github.com/acme/app/pull/12"
	w, err := st.CreateWorkItem(ctx, NewWorkItem{MemberID: m.ID, TypeKey: typ.Key, Title: "일", EstimateHours: 4, EstimateBy: "me", Status: WorkPlanned, ExternalRef: &link})
	if err != nil || w.ExternalRef == nil || *w.ExternalRef != link {
		t.Fatalf("create %+v %v", w.ExternalRef, err)
	}
	clear := ""
	if _, w, err = st.UpdateWorkItem(ctx, w.ID, WorkItemPatch{ExternalRef: &clear}); err != nil || w.ExternalRef != nil {
		t.Fatalf("clear %+v %v", w.ExternalRef, err)
	}
}
