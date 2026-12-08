package store

import (
	"context"
	"testing"

	"github.com/forgen-team/chiron/internal/persona"
)

// 팀원의 다음 1:1 을 열기만 하면 처음 고르기로 날짜 없는 준비 중 면담이 생긴다.
// 손대지 않은 그 면담은 오늘의 "기록 안 한 면담"과 돌아보기에 잡히지 않는다.
// 날짜를 넣거나, 내가 항목을 고르거나, 답을 적으면 그때부터 잡힌다.
func TestUntouchedPlannedMeetingIsNotUnrecorded(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 5)

	unrecorded := func() []PlannedMeeting {
		t.Helper()
		v, err := st.Today(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		un, up := SplitPlanned(v.Planned, testNow)
		r, err := st.Reflect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Unrecorded) != len(un) || len(up) != 0 {
			t.Fatalf("today unrecorded %+v upcoming %+v vs reflect %+v", un, up, r.Unrecorded)
		}
		return un
	}

	res, err := st.ReselectPrep(ctx, m.ID, persona.Purpose{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Prep == nil || len(res.Prep.Questions) == 0 {
		t.Fatalf("first selection %+v", res.Prep)
	}
	if un := unrecorded(); len(un) != 0 {
		t.Fatalf("an opened, untouched prep counts as unrecorded: %+v", un)
	}

	// 질문에 답 요지를 적으면 손댄 면담.
	q := res.Prep.Questions[0].ScenarioID
	note := "다음 주에 다시"
	if err := st.UpdateMeetingItem(ctx, res.Prep.MeetingID, q, ItemPatch{AnswerNote: &note}); err != nil {
		t.Fatal(err)
	}
	if un := unrecorded(); len(un) != 1 || un[0].MeetingID != res.Prep.MeetingID {
		t.Fatalf("answered prep %+v", un)
	}
	empty := ""
	if err := st.UpdateMeetingItem(ctx, res.Prep.MeetingID, q, ItemPatch{AnswerNote: &empty}); err != nil {
		t.Fatal(err)
	}
	if un := unrecorded(); len(un) != 0 {
		t.Fatalf("cleared answer %+v", un)
	}

	// 오늘 날짜를 넣으면 기록할 면담.
	if _, err := st.SetPrepSchedule(ctx, m.ID, strPtr("2026-11-25")); err != nil {
		t.Fatal(err)
	}
	if un := unrecorded(); len(un) != 1 {
		t.Fatalf("scheduled prep %+v", un)
	}
	if _, err := st.SetPrepSchedule(ctx, m.ID, nil); err != nil {
		t.Fatal(err)
	}

	// 내가 고른 항목이 있으면 날짜가 없어도 기록할 면담(지금까지와 같다).
	exec(t, st, `UPDATE meeting_items SET picked_by = 'user' WHERE meeting_id = ? AND scenario_id = ?`, res.Prep.MeetingID, q)
	if un := unrecorded(); len(un) != 1 {
		t.Fatalf("user-picked prep %+v", un)
	}
}
