package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func memberSurfaces(t *testing.T, st *SQLiteStore, memberID string) []string {
	t.Helper()
	rows, err := st.DB().Query(`SELECT surface FROM pseudonym_entries WHERE member_id = ? ORDER BY surface`, memberID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func countMembers(t *testing.T, st *SQLiteStore) int {
	t.Helper()
	ms, err := st.ListMembers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(ms)
}

// X1: 성 뗀 이름과 같은 별칭은 오류 없이 넘기고, 팀원·별칭·슬랙 ID 가 한 번에 저장된다.
func TestCreateMemberSkipsAliasEqualToAutoSurface(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	slack := "U01ABCDEF"
	m, err := st.CreateMember(ctx, NewMember{DisplayName: "한도윤", MeetingCadenceDays: 14, FocusHoursPerDay: 5,
		SlackName: &slack, Aliases: []string{"도윤", " 도윤 ", "윤이", ""}})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if m.SlackName == nil || *m.SlackName != slack {
		t.Fatalf("slack name %v", m.SlackName)
	}
	if got := strings.Join(memberSurfaces(t, st, m.ID), ","); got != "도윤,윤이,한도윤" {
		t.Fatalf("surfaces %s", got)
	}
	var manual int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM pseudonym_entries WHERE member_id = ? AND auto = 0`, m.ID).Scan(&manual); err != nil || manual != 1 {
		t.Fatalf("manual entries %d %v, want only 윤이", manual, err)
	}
	// 같은 요청을 한 번 더 — 다른 팀원 표기와 겹치므로 막히고(같은 이름의 둘째 팀원은 남지 않는다), 첫 팀원은 그대로.
	if _, err := st.CreateMember(ctx, NewMember{DisplayName: "한도윤", MeetingCadenceDays: 14, FocusHoursPerDay: 5, Aliases: []string{"도윤"}}); err == nil {
		t.Fatal("same spelling of another member must be refused")
	}
	if n := countMembers(t, st); n != 1 {
		t.Fatalf("members %d, want 1 (failed create leaves nothing)", n)
	}
}

func TestCreateMemberAliasConflictLeavesNothing(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	first, err := st.CreateMember(ctx, NewMember{DisplayName: "김지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, Aliases: []string{"지은"}})
	if err != nil {
		t.Fatal(err)
	}
	tokens := func() int {
		var n int
		_ = st.DB().QueryRow(`SELECT COUNT(*) FROM pseudonym_entries`).Scan(&n)
		return n
	}
	before := tokens()
	_, err = st.CreateMember(ctx, NewMember{DisplayName: "박민수", MeetingCadenceDays: 14, FocusHoursPerDay: 5, Aliases: []string{"민수님", "지은"}})
	var inv *InvalidError
	if !errors.As(err, &inv) || inv.Msg.Key != "pseudonym.used_by_member" || inv.Msg.ParamMap()["member"] != "김지은" {
		t.Fatalf("err %v", err)
	}
	if n := countMembers(t, st); n != 1 {
		t.Fatalf("members %d, want only %s", n, first.ID)
	}
	if after := tokens(); after != before {
		t.Fatalf("dictionary entries %d → %d, the failed create left some", before, after)
	}
	// 별칭이 한 글자면 이것도 통째로 되돌린다.
	if _, err := st.CreateMember(ctx, NewMember{DisplayName: "이서연", MeetingCadenceDays: 14, FocusHoursPerDay: 5, Aliases: []string{"연"}}); err == nil {
		t.Fatal("one-letter alias must be refused")
	}
	if n := countMembers(t, st); n != 1 {
		t.Fatalf("members %d after bad alias", n)
	}
	// GitHub 로그인 중복도 같은 트랜잭션에서 되돌린다.
	login := "dup"
	if _, err := st.CreateMember(ctx, NewMember{DisplayName: "가나다", MeetingCadenceDays: 14, FocusHoursPerDay: 5, GitHubLogin: &login}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMember(ctx, NewMember{DisplayName: "라마바", MeetingCadenceDays: 14, FocusHoursPerDay: 5, GitHubLogin: &login}); err == nil {
		t.Fatal("duplicate github login")
	}
}

// 이미 같은 팀원의 표기를 다시 더하면 오류 없이 기존 항목을 돌려준다(멱등). 다른 팀원 것이면 이름을 들어 막는다.
func TestAddPseudonymIsIdempotentForOwnSurface(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a, _ := st.CreateMember(ctx, NewMember{DisplayName: "한도윤", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	b, _ := st.CreateMember(ctx, NewMember{DisplayName: "오세훈", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	e1, err := st.AddPseudonym(ctx, NewPseudonym{Kind: "person", Surface: "도윤", MemberID: &a.ID})
	if err != nil || !e1.Auto {
		t.Fatalf("own auto surface: %v %+v", err, e1)
	}
	e2, err := st.AddPseudonym(ctx, NewPseudonym{Kind: "person", Surface: "도윤", MemberID: &a.ID})
	if err != nil || e2.ID != e1.ID {
		t.Fatalf("repeat: %v %+v", err, e2)
	}
	_, err = st.AddPseudonym(ctx, NewPseudonym{Kind: "person", Surface: "도윤", MemberID: &b.ID})
	var inv *InvalidError
	if !errors.As(err, &inv) || inv.Msg.Key != "pseudonym.used_by_member" || inv.Msg.ParamMap()["member"] != "한도윤" {
		t.Fatalf("other member: %v", err)
	}
	// 팀원 없이 같은 표기를 더하는 건 기존 문구 그대로.
	if _, err := st.AddPseudonym(ctx, NewPseudonym{Kind: "org", Surface: "도윤"}); err == nil {
		t.Fatal("dictionary duplicate must be refused")
	}
	// 같은 이름의 두 번째 팀원도 '팀원을 찾을 수 없습니다' 가 아니라 자기 토큰으로 별칭을 받는다.
	dup, _ := st.CreateMember(ctx, NewMember{DisplayName: "한도윤", MeetingCadenceDays: 14, FocusHoursPerDay: 5})
	if _, err := st.AddPseudonym(ctx, NewPseudonym{Kind: "person", Surface: "윤이", MemberID: &dup.ID}); err != nil {
		t.Fatalf("namesake alias: %v", err)
	}
}
