package work

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// 배분·속도는 개발 직군만(직군). 다른 직군·미정 팀원의 일 기록은
// 남아 있어도 후보·풀링·가용 시간·D2·추정 확인·시작 스냅숏에 들어가지 않는다.

// outsider adds a non-dev member (job nil = 미정) with work the API would
// refuse today: records kept from before 011, written straight to the table.
// Their done work is far slower than the dev history so any leak into the
// team pooling would move the dev ranges.
func (f *fixture) outsider(t *testing.T, name string, job *string) (store.Member, string, string) {
	t.Helper()
	m, err := f.st.CreateMember(f.ctx, store.NewMember{DisplayName: name, MeetingCadenceDays: 14, FocusHoursPerDay: 5, JobFamily: job})
	if err != nil {
		t.Fatal(err)
	}
	db := f.st.DB()
	ins := `INSERT INTO work_items (id, member_id, type_key, title, estimate_hours, estimate_by, finished_at, actual_hours, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, 8, 'me', ?, ?, ?, ?, ?)`
	ts := testNow.AddDate(0, 0, -20).Format(store.TimeLayout)
	for i := 0; i < 6; i++ {
		id := name + "-done-" + string(rune('a'+i))
		if _, err := db.Exec(ins, id, m.ID, f.backend.Key, "느린 일", ts, 80.0, store.WorkDone, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	planned := name + "-planned"
	if _, err := db.Exec(ins, planned, m.ID, f.backend.Key, "시작 전 일", nil, nil, store.WorkPlanned, ts, ts); err != nil {
		t.Fatal(err)
	}
	// a done item with a fixed forecast: D2 must not count it
	checked := name + "-checked"
	if _, err := db.Exec(ins, checked, m.ID, f.backend.Key, "고정했던 일", ts, 500.0, store.WorkDone, ts, ts); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.SaveForecast(f.ctx, store.Forecast{WorkItemID: &checked, MemberID: m.ID, P05Hours: 1, P25Hours: 2, P50Hours: 3,
		P75Hours: 4, P95Hours: 5, P50Date: ts, P90Date: ts, ModelDetail: "{}"}); err != nil {
		t.Fatal(err)
	}
	return m, planned, checked
}

func jobPtr(s string) *string { return &s }

func TestNonDevLeftOutOfAllocation(t *testing.T) {
	cases := []struct {
		name string
		job  *string
	}{
		{"디자인", jobPtr(store.JobDesign)},
		{"기획", jobPtr(store.JobPM)},
		{"CX", jobPtr(store.JobCX)},
		{"기타", jobPtr(store.JobOther)},
		{"미정", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			before, err := f.p.Simulate(f.ctx, f.request(11, f.minsu.ID, f.haneul.ID))
			if err != nil {
				t.Fatal(err)
			}
			beforeRatios, err := f.p.Ratios(f.ctx, f.minsu.ID)
			if err != nil {
				t.Fatal(err)
			}
			o, planned, _ := f.outsider(t, "가람", c.job)

			// dev 끼리 풀링: 다른 직군의 느린 이력이 팀 평균(하늘)·민수의 범위를 바꾸지 않는다(회귀)
			after, err := f.p.Simulate(f.ctx, f.request(11, f.minsu.ID, f.haneul.ID))
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("dev plan changed after adding a %s member: err %v\nbefore %+v\nafter  %+v", c.name, err, before, after)
			}
			if r, err := f.p.Ratios(f.ctx, f.minsu.ID); err != nil || !reflect.DeepEqual(r, beforeRatios) {
				t.Fatalf("dev ratios changed: %+v %v", r, err)
			}
			wantDevOnly(t, "후보", func() error { _, err := f.p.Simulate(f.ctx, f.request(11, f.minsu.ID, o.ID)); return err }())
			wantDevOnly(t, "추정 확인", func() error { _, err := f.p.Ratios(f.ctx, o.ID); return err }())
			seed := before.Seed
			req := Request{WorkItemID: planned, Candidates: []string{f.minsu.ID}, Seed: &seed}
			wantDevOnly(t, "그 사람의 시작 전 일", func() error { _, err := f.p.Simulate(f.ctx, req); return err }())
			bundle := BundleRequest{Tasks: []BundleTask{{WorkItemID: planned}}, Options: [][]string{{f.minsu.ID}}}
			wantDevOnly(t, "배분안에 그 사람의 일", func() error { _, err := f.p.SimulateBundle(f.ctx, bundle); return err }())
			bundle = BundleRequest{Tasks: []BundleTask{{Title: "새 일", TypeKey: f.backend.Key, EstimateHours: 4}}, Options: [][]string{{o.ID}}}
			wantDevOnly(t, "배분안 담당", func() error { _, err := f.p.SimulateBundle(f.ctx, bundle); return err }())

			avail, err := f.p.Availability(f.ctx, testNow, 7)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range avail {
				if a.MemberID == o.ID {
					t.Fatalf("가용 시간 탭에 %s 팀원이 보임", c.name)
				}
			}
			cov, err := f.p.Check(f.ctx)
			if err != nil || cov.Overall.N != 0 {
				t.Fatalf("D2 must not count non-dev work: %+v %v", cov.Overall, err)
			}
		})
	}
}

func wantDevOnly(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), i18n.T(store.DevOnlyKey)) {
		t.Fatalf("%s: want 400 %q, got %v", what, i18n.T(store.DevOnlyKey), err)
	}
}

// 다른 직군의 일이 진행 중으로 바뀌어도 D2 스냅숏을 남기지 않는다(오류도 아님).
func TestSnapshotOnStartSkipsNonDev(t *testing.T) {
	f := newFixture(t)
	o, planned, _ := f.outsider(t, "가람", jobPtr(store.JobDesign))
	saved, err := f.p.SnapshotOnStart(f.ctx, store.WorkItem{ID: planned, MemberID: o.ID, TypeKey: f.backend.Key, EstimateHours: 8})
	if saved || err != nil {
		t.Fatalf("saved=%v err=%v", saved, err)
	}
}

// 직군을 dev 로 바꾸면 그때부터 기록이 계산에 들어간다(미정은 사용자가 골라야 들어온다).
func TestChoosingDevBringsMemberIn(t *testing.T) {
	f := newFixture(t)
	o, _, _ := f.outsider(t, "가람", nil)
	dev := store.JobDev
	if _, err := f.st.UpdateMember(f.ctx, o.ID, store.MemberPatch{JobFamily: &dev}); err != nil {
		t.Fatal(err)
	}
	plan, err := f.p.Simulate(f.ctx, f.request(3, o.ID))
	if err != nil || len(plan.Rows) != 1 || plan.Rows[0].Name != "가람" {
		t.Fatalf("plan %+v err %v", plan, err)
	}
	cov, err := f.p.Check(f.ctx)
	if err != nil || cov.Overall.N != 1 {
		t.Fatalf("D2 after choosing dev: %+v %v", cov.Overall, err)
	}
}
