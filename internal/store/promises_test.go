package store

import (
	"context"
	"errors"
	"testing"
)

// 약속(026): 추가 → 목록(기한 지남은 읽을 때 정함) → 붙인 키 따라가기(완료 후보) → 확정·아직 → 넘김 → 지움.
func TestPromisesFlow(t *testing.T) {
	st := migrated(t) // 오늘 = 2026-11-25
	ctx := context.Background()
	a := newMember(t, st, "지은", 30)
	b := newMember(t, st, "민수", 30)

	late, err := st.AddPromise(ctx, a.ID, NewPromise{Owner: PromiseMember, Text: "리뷰 주기 공유", DueOn: "2026-11-20", LinkSource: LinkJira, LinkKey: "DES-88"})
	if err != nil {
		t.Fatal(err)
	}
	if late.State != PromiseStateLate || late.Status != PromiseTodo || late.Link == nil || late.Link.Key != "DES-88" || late.MemberName != "지은" {
		t.Fatalf("late promise %+v", late)
	}
	mine, err := st.AddPromise(ctx, a.ID, NewPromise{Owner: PromiseLead, Text: "예산 묻기"})
	if err != nil {
		t.Fatal(err)
	}
	if mine.State != PromiseStateOpen || mine.DueOn != nil || mine.Link != nil {
		t.Fatalf("open promise %+v", mine)
	}
	if _, err := st.AddPromise(ctx, b.ID, NewPromise{Owner: PromiseMember, Text: "첫 PR 머지", DueOn: "2026-12-01", LinkSource: LinkGitHub, LinkKey: "#2238"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddPromise(ctx, a.ID, NewPromise{Owner: "them", Text: "x"}); invalidKey(err) != "promise.bad_owner" {
		t.Fatalf("bad owner: %v", err)
	}
	if _, err := st.AddPromise(ctx, a.ID, NewPromise{Owner: PromiseLead, Text: "x", MeetingID: "nope"}); invalidKey(err) != "promise.bad_meeting" {
		t.Fatalf("bad meeting: %v", err)
	}
	if _, err := st.AddPromise(ctx, "nope", NewPromise{Owner: PromiseLead, Text: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}

	list, err := st.ListPromises(ctx, a.ID)
	if err != nil || len(list) != 2 || list[0].ID != late.ID {
		t.Fatalf("member list %v %v (기한 있는 것이 먼저)", list, err)
	}
	all, err := st.ListPromises(ctx, "")
	if err != nil || len(all) != 3 {
		t.Fatalf("all %d %v", len(all), err)
	}

	// 수집기가 본 상태: 진행 중 → todo 가 doing 으로, 머지 → 완료 후보(같은 상태는 다시 세지 않음).
	n, err := st.ApplyLinkStates(ctx, []LinkUpdate{{MemberID: a.ID, Source: LinkJira, Key: "DES-88", State: "wip"}, {MemberID: b.ID, Source: LinkGitHub, Key: "#2238", State: "merged"}, {MemberID: a.ID, Source: LinkJira, Key: "DES-88", State: "wip"}})
	if err != nil || n != 2 {
		t.Fatalf("apply %d %v", n, err)
	}
	got, _ := st.GetPromise(ctx, late.ID)
	if got.Status != PromiseDoing || got.Link.State == nil || *got.Link.State != "wip" || got.State != PromiseStateLate {
		t.Fatalf("after wip %+v", got)
	}
	cand := all[len(all)-1]
	for _, p := range all {
		if p.MemberID == b.ID {
			cand = p
		}
	}
	got, _ = st.GetPromise(ctx, cand.ID)
	if got.State != PromiseStateCandidate || got.CandidateAt == nil {
		t.Fatalf("merged → candidate %+v", got)
	}
	// 아직이에요 → 후보가 풀린다. 확정 → 끝남.
	doing := PromiseDoing
	if got, err = st.UpdatePromise(ctx, cand.ID, PromisePatch{Status: &doing}); err != nil || got.State != PromiseStateOpen || got.CandidateAt != nil {
		t.Fatalf("not yet %+v %v", got, err)
	}
	done := PromiseDone
	if got, err = st.UpdatePromise(ctx, cand.ID, PromisePatch{Status: &done}); err != nil || got.State != PromiseStateDone || got.DoneAt == nil {
		t.Fatalf("confirm %+v %v", got, err)
	}
	// 끝난 약속은 더 따라가지 않는다.
	if n, _ := st.ApplyLinkStates(ctx, []LinkUpdate{{MemberID: b.ID, Source: LinkGitHub, Key: "#2238", State: "closed"}}); n != 0 {
		t.Fatalf("done promise followed again: %d", n)
	}
	bad := "late"
	if _, err := st.UpdatePromise(ctx, mine.ID, PromisePatch{Status: &bad}); invalidKey(err) != "promise.bad_status" {
		t.Fatalf("bad status: %v", err)
	}
	// 고치기: 기한·링크를 지우고 내용을 바꾼다.
	empty, text := "", "PM 에게 예산 묻기"
	if got, err = st.UpdatePromise(ctx, late.ID, PromisePatch{Text: &text, DueOn: &empty, LinkKey: &empty, LinkSource: &empty}); err != nil || got.Text != text || got.DueOn != nil || got.Link != nil || got.State != PromiseStateOpen {
		t.Fatalf("edit %+v %v", got, err)
	}

	if got, err = st.CarryPromise(ctx, mine.ID); err != nil || got.CarriedAt == nil {
		t.Fatalf("carry %+v %v", got, err)
	}
	first := *got.CarriedAt
	if got, _ = st.CarryPromise(ctx, mine.ID); *got.CarriedAt != first {
		t.Fatalf("carry again moved the time")
	}
	if _, err := st.CarryPromise(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("carry unknown: %v", err)
	}
	if err := st.DeletePromise(ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPromise(ctx, mine.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted still there: %v", err)
	}
}
