package store

import (
	"context"
	"sort"
	"strings"
	"testing"
)

func slackSurfacesOf(t *testing.T, st *SQLiteStore) map[string]string {
	t.Helper()
	list, err := st.ListPseudonyms(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range list {
		if e.Slack {
			out[e.Surface] = e.Token
		}
	}
	return out
}

func keysOf(m map[string]string) string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// 설계 결정 19 ①: 슬랙 사람 목록의 실명·이름·표시명이 팀원 아닌 사람으로 사전에 들어간다('슬랙에서 자동').
// 팀원·예외 낱말·지운 표기는 넣지 않고, 사람마다 토큰 하나.
func TestSlackPeopleFillTheDictionary(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	m := newMember(t, st, "윤서", 5)
	exec(t, st, `UPDATE members SET slack_name = 'U-MEMBER' WHERE id = ?`, m.ID)
	if _, err := st.AddPseudonymException(ctx, "하늘"); err != nil {
		t.Fatal(err)
	}
	people := []SlackPerson{
		{ID: "U-A", Name: "김가람", DisplayName: "Garam"},
		{ID: "U-B", Name: "박하늘"},
		{ID: "U-MEMBER", Name: "이윤서"},
	}
	if err := st.SaveSlackPeople(ctx, "run1", people, true); err != nil {
		t.Fatal(err)
	}
	got := slackSurfacesOf(t, st)
	if keysOf(got) != "Garam,가람,김가람,박하늘" {
		t.Fatalf("slack surfaces %v", got)
	}
	if got["김가람"] != got["가람"] || got["김가람"] != got["Garam"] || got["김가람"] == got["박하늘"] {
		t.Fatalf("one token per person: %v", got)
	}
	// 지운 표기는 다음 수집에도 돌아오지 않는다.
	list, _ := st.ListPseudonyms(ctx)
	for _, e := range list {
		if e.Surface == "Garam" {
			if err := st.DeletePseudonym(ctx, e.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := st.SaveSlackPeople(ctx, "run2", people, true); err != nil {
		t.Fatal(err)
	}
	if got := slackSurfacesOf(t, st); keysOf(got) != "가람,김가람,박하늘" {
		t.Fatalf("after deleting Garam %v", got)
	}
	// 사용자가 직접 등록하면 그 표기를 가져간다(오류 없이), 예외로 돌리면 빠진다.
	if _, err := st.AddPseudonym(ctx, NewPseudonym{Kind: "person", Surface: "가람", MemberID: &m.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddPseudonymException(ctx, "박하늘"); err != nil {
		t.Fatal(err)
	}
	if got := slackSurfacesOf(t, st); keysOf(got) != "김가람" {
		t.Fatalf("after the owner's own entries %v", got)
	}
	// 목록에서 빠진 사람의 표기는 걷히고, 사람 목록을 끄면 모두 지운다.
	if err := st.SaveSlackPeople(ctx, "run3", people[1:], true); err != nil {
		t.Fatal(err)
	}
	if got := slackSurfacesOf(t, st); len(got) != 0 {
		t.Fatalf("person left the directory %v", got)
	}
	if err := st.SaveSlackPeople(ctx, "run4", people, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSlackPeopleEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := slackSurfacesOf(t, st); len(got) != 0 {
		t.Fatalf("switch off keeps %v", got)
	}
}

// 팀원이 된 사람(또는 같은 표기로 팀원을 만든 경우)은 팀원 토큰으로 바뀐다.
func TestMemberTakesASlackSurface(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if err := st.SaveSlackPeople(ctx, "run1", []SlackPerson{{ID: "U-A", Name: "김가람"}}, true); err != nil {
		t.Fatal(err)
	}
	m := newMember(t, st, "김가람", 1)
	token, err := st.MemberToken(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.PseudonymDict(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range d.Entries {
		if (e.Surface == "김가람" || e.Surface == "가람") && e.Token != token {
			t.Fatalf("%s still on the slack token %s (member %s)", e.Surface, e.Token, token)
		}
	}
}

// 설계 결정 19 ②: 가린 낱말을 모으고, 이름으로 등록하거나 예외로 돌리면 목록에서 빠진다.
func TestMaskedWords(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	for _, words := range [][]string{{"박민수", "최가람"}, {"박민수", "회의실"}} {
		if err := st.RecordMaskedWords(ctx, words); err != nil {
			t.Fatal(err)
		}
	}
	list, err := st.ListMaskedWords(ctx)
	if err != nil {
		t.Fatal(err)
	}
	times := map[string]int{}
	for _, w := range list {
		times[w.Word] = w.Times
	}
	if len(list) != 3 || times["박민수"] != 2 || times["최가람"] != 1 {
		t.Fatalf("masked %+v", list)
	}
	if _, err := st.AddPseudonym(ctx, NewPseudonym{Kind: "person", Surface: "박민수"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddPseudonymException(ctx, "회의실"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMaskedWord(ctx, "최가람"); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListMaskedWords(ctx); len(list) != 0 {
		t.Fatalf("left %+v", list)
	}
	if err := st.DeleteMaskedWord(ctx, "없는낱말"); err != ErrNotFound {
		t.Fatalf("missing word: %v", err)
	}
}

// 표시명은 첫 구분자 앞까지만, 영문은 3자 이상·소문자가 섞인 낱말만(팀·직무 약어는 넣지 않는다).
func TestSlackSurfacesSkipAbbreviations(t *testing.T) {
	for _, tc := range []struct {
		p    slackPersonName
		want string
	}{
		{slackPersonName{name: "김가람", display: "김가람 - FE DEV"}, "김가람,가람"},
		{slackPersonName{name: "Garam Kim", display: "BE"}, "Garam Kim,Garam,Kim"},
		{slackPersonName{name: "박하늘", display: "sky_park"}, "박하늘,하늘"},
		{slackPersonName{name: "Lee", display: "Jun Lee (PM)"}, "Lee,Jun Lee,Jun"},
	} {
		if got := strings.Join(slackSurfaces(tc.p), ","); got != tc.want {
			t.Fatalf("%+v: %s, want %s", tc.p, got, tc.want)
		}
	}
}
