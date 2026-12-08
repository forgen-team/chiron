package pseudo

import (
	"strings"
	"testing"
)

// englishDict: a member shown as "Sally" whose records use the real name
// "Sarah Kim" (the surfaces store.AutoSurfaces makes for it, registered to the
// member), plus a second member "Tom Lee" and the owner.
func englishDict() Dict {
	return Dict{Entries: []Entry{
		{Kind: KindPerson, MemberID: "m1", Surface: "Sally", Token: "⟦P1⟧", Display: "Sally"},
		{Kind: KindPerson, MemberID: "m1", Surface: "Sarah Kim", Token: "⟦P1⟧", Display: "Sally"},
		{Kind: KindPerson, MemberID: "m1", Surface: "Sarah", Token: "⟦P1⟧", Display: "Sally"},
		{Kind: KindPerson, MemberID: "m1", Surface: "Kim", Token: "⟦P1⟧", Display: "Sally"},
		{Kind: KindPerson, MemberID: "m2", Surface: "Tom Lee", Token: "⟦P2⟧", Display: "Tom Lee"},
		{Kind: KindPerson, MemberID: "m2", Surface: "Tom", Token: "⟦P2⟧", Display: "Tom Lee"},
		{Kind: KindPerson, MemberID: "m2", Surface: "Lee", Token: "⟦P2⟧", Display: "Tom Lee"},
		{Kind: KindPerson, Surface: "Dana Park", Token: "⟦ME⟧"},
	}}
}

// 영어 이름: 대소문자·소유격·성 먼저 쓴 꼴·표시명과 실명이 다른 경우·이메일·슬랙 멘션이 가려지고,
// 다른 낱말("Sarahs", "Kimball", "Tomato")은 가려지지 않으며 전송도 막히지 않는다.
func TestEnglishNames(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Sarah Kim missed the standup.", "⟦P1⟧ missed the standup."},
		{"sarah fixed it", "⟦P1⟧ fixed it"},
		{"SARAH fixed it", "⟦P1⟧ fixed it"},
		{"SARAH KIM fixed it", "⟦P1⟧ fixed it"},
		{"Ask KIM first", "Ask ⟦P1⟧ first"},
		// 짧은 이름(3자 이하)도 소문자까지: 슬랙에서 흔한 꼴
		{"ask kim first, then tom and lee", "ask ⟦P1⟧ first, then ⟦P2⟧ and ⟦P2⟧"},
		{"kim's review", "⟦P1⟧'s review"},
		{"Sarah's PR and Sarah’s doc", "⟦P1⟧'s PR and ⟦P1⟧’s doc"},
		{"Kim, Sarah (reviewer)", "⟦P1⟧, ⟦P1⟧ (reviewer)"},
		{"Sally said Sarah-Kim is busy", "⟦P1⟧ said ⟦P1⟧ is busy"},
		{"mail sarah.kim@acme.example or sarah.kim", "mail ⟦EMAIL⟧ or ⟦P1⟧"},
		{"ping <@U012AB3CD> and @sarah", "ping <⟦HANDLE⟧> and ⟦HANDLE⟧"},
		{"<@U012AB3CD|sarah> joined", "<⟦HANDLE⟧|⟦P1⟧> joined"},
		{"Tom and Lee paired; Dana Park reviewed", "⟦P2⟧ and ⟦P2⟧ paired; ⟦ME⟧ reviewed"},
		// 다른 낱말은 그대로
		{"The Sarahs on the list and Kimball's tests", "The Sarahs on the list and Kimball's tests"},
		{"Tomato sauce, Leeds office, kimchi", "Tomato sauce, Leeds office, kimchi"},
	}
	for _, c := range cases {
		res, err := Pseudonymize(c.in, englishDict())
		if err != nil {
			t.Errorf("%q: %v %+v", c.in, err, res.Findings)
			continue
		}
		if res.Text != c.want {
			t.Errorf("%q → %q, want %q", c.in, res.Text, c.want)
		}
		if f, _ := Check(res.Text, englishDict()); len(f) != 0 {
			t.Errorf("%q: leak check after pseudonymizing: %+v", c.in, f)
		}
	}
}

// 돌아온 글에서는 표시명으로 되돌린다(실명 "Sarah Kim" 으로 쓰였어도 화면 이름 "Sally").
func TestEnglishNamesRestore(t *testing.T) {
	res, err := Pseudonymize("Sarah Kim and Tom paired on it", englishDict())
	if err != nil {
		t.Fatal(err)
	}
	got := Restore("⟦P1⟧ shared the doc before ⟦P2⟧'s review; ⟦ p1 ⟧ asked first", res.Table)
	if got.Text != "Sally shared the doc before Tom Lee's review; Sally asked first" {
		t.Fatalf("restore %q", got.Text)
	}
	if len(got.Issues) != 1 || got.Issues[0].Kind != IssueRepaired {
		t.Fatalf("issues %+v", got.Issues)
	}
	if strings.Contains(res.Text, "Sarah") || strings.Contains(res.Text, "Tom") {
		t.Fatalf("name left: %q", res.Text)
	}
}

// 사전에 없는 영어 이름은 보류된다(전송 안 함).
func TestEnglishUnregisteredNameHolds(t *testing.T) {
	_, err := Pseudonymize("Rachel Green reviewed it", englishDict())
	if err == nil || !strings.Contains(err.Error(), "unregistered") {
		t.Fatalf("err = %v", err)
	}
}
