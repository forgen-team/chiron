package pseudo

import (
	"errors"
	"reflect"
	"testing"
)

// notNameDict: 이름만 등록된 가짜 팀원("송이", "산이")과 전체 이름("한송이").
// "전송이"·"배송이"는 '전송'·'배송' + 조사 '이' 인데, 예전에는 성 '전'·'배' + 이름 '송이'로
// 읽어 같은 사람으로 묶었다(오너 제보).
func notNameDict() Dict {
	return Dict{Entries: []Entry{
		{Kind: KindPerson, MemberID: "m1", Surface: "한송이", Token: "⟦P1⟧", Display: "한송이"},
		{Kind: KindPerson, MemberID: "m1", Surface: "송이", Token: "⟦P1⟧"},
		{Kind: KindPerson, MemberID: "m2", Surface: "도산이", Token: "⟦P2⟧", Display: "도산이"},
		{Kind: KindPerson, MemberID: "m2", Surface: "산이", Token: "⟦P2⟧"},
		{Kind: KindPerson, MemberID: "m3", Surface: "김지은", Token: "⟦P3⟧", Display: "김지은"},
		{Kind: KindPerson, MemberID: "m3", Surface: "지은", Token: "⟦P3⟧"},
	}}
}

func TestWordPlusParticleIsNotAName(t *testing.T) {
	cases := []struct {
		in, want   string
		exceptions []string
		kinds      []FindingKind
		err        error
	}{
		// 낱말 + 조사: 이름이 아니다 — 바꾸지 않고, 같은 사람으로 묶지도 않는다.
		{"전송이 안 돼요", "전송이 안 돼요", nil, nil, nil},
		{"배송이 늦어요", "배송이 늦어요", nil, nil, nil},
		{"이송이 끝났고 방송이 나갔다", "이송이 끝났고 방송이 나갔다", nil, nil, nil},
		{"반송이 많다", "반송이 많다", nil, nil, nil},
		{"발송이 밀림", "발송이 밀림", nil, nil, nil}, // 성이 아닌 글자 앞: 예전에는 보류
		{"수송이랑 운송이 문제", "수송이랑 운송이 문제", nil, nil, nil},
		{"파일 전송이에요", "파일 전송이에요", nil, nil, nil},
		{"(전송이) 실패", "(전송이) 실패", nil, nil, nil},
		// 사전에 없는 낱말이어도 같은 글에서 따로 쓰이면("정산했는데") 같은 사람으로 묶지 않고 확인 필요(보류).
		{"정산했는데 정산이 안 맞아요", "정산했는데 정산이 안 맞아요", nil, []FindingKind{FindingGlued}, ErrHold},
		{"정산 끝. 정산이 늦음", "정산 끝. 정산이 늦음", nil, []FindingKind{FindingGlued}, ErrHold},
		{"정산했는데 정산이 안 맞아요", "정산했는데 정산이 안 맞아요", []string{"정산이"}, nil, nil}, // "이름이 아니에요"로 등록하면 통과
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			d := notNameDict()
			d.Exceptions = tc.exceptions
			got, err := Pseudonymize(tc.in, d)
			if got.Text != tc.want {
				t.Fatalf("text = %q, want %q", got.Text, tc.want)
			}
			var kinds []FindingKind
			for _, f := range got.Findings {
				kinds = append(kinds, f.Kind)
			}
			if !reflect.DeepEqual(kinds, tc.kinds) {
				t.Fatalf("findings = %+v, want kinds %v", got.Findings, tc.kinds)
			}
			if (tc.err == nil && err != nil) || (tc.err != nil && !errors.Is(err, tc.err)) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
		})
	}
}

// 진짜 이름은 그대로 잡힌다: 전체 이름, 이름+호칭, 성+이름(낱말로 볼 근거가 없을 때).
func TestRealNamesStillCaught(t *testing.T) {
	cases := []struct {
		in, want string
		kinds    []FindingKind
	}{
		{"한송이 의견", "⟦P1⟧ 의견", nil},
		{"한송이가 정리", "⟦P1⟧가 정리", nil},
		{"송이님이 왔다", "⟦P1⟧님이 왔다", nil},
		{"송이 씨에게 물었다", "⟦P1⟧ 씨에게 물었다", nil},
		{"송이가 맡음", "⟦P1⟧가 맡음", nil},
		{"박송이 의견", "⟦P1⟧ 의견", []FindingKind{FindingSurnameJoined}},
		{"박송이가 맡음", "⟦P1⟧가 맡음", []FindingKind{FindingSurnameJoined}},
		// 낱말 사전에 있어도 호칭이 붙으면 사람이다.
		{"전송이님 확인 부탁", "⟦P1⟧님 확인 부탁", []FindingKind{FindingSurnameJoined}},
		{"전송이 씨가 왔다", "⟦P1⟧ 씨가 왔다", []FindingKind{FindingSurnameJoined}},
		// '은'은 받침 뒤에만 붙는다: "박지"+"은"으로 나뉘지 않으니 이름.
		{"박지은 의견", "⟦P3⟧ 의견", []FindingKind{FindingSurnameJoined}},
		{"최지은이 정리", "⟦P3⟧이 정리", []FindingKind{FindingSurnameJoined}},
		// 사전에 없고 같은 글에 낱말로 쓰인 적도 없으면 예전처럼 성+이름으로 묶고 확인을 받는다.
		{"정산이 안 맞아요", "⟦P2⟧ 안 맞아요", []FindingKind{FindingSurnameJoined}},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := Pseudonymize(tc.in, notNameDict())
			if err != nil {
				t.Fatalf("unexpected error: %v (findings %+v)", err, got.Findings)
			}
			if got.Text != tc.want {
				t.Fatalf("text = %q, want %q", got.Text, tc.want)
			}
			var kinds []FindingKind
			for _, f := range got.Findings {
				kinds = append(kinds, f.Kind)
			}
			if !reflect.DeepEqual(kinds, tc.kinds) {
				t.Fatalf("findings = %+v, want kinds %v", got.Findings, tc.kinds)
			}
		})
	}
}

// 보내기 직전 누락 검사(Check)도 같은 판정을 쓴다: 낱말은 걸리지 않고, 성+이름 원문은 여전히 막는다.
func TestCheckWordPlusParticle(t *testing.T) {
	for _, clean := range []string{"전송이 안 돼요", "배송이 늦어요", "발송이 밀림"} {
		if f, err := Check(clean, notNameDict()); err != nil || len(f) != 0 {
			t.Errorf("%q: findings %+v (%v), want none", clean, f, err)
		}
	}
	for _, leak := range []string{"박송이 의견", "전송이님 확인"} {
		f, _ := Check(leak, notNameDict())
		if !errors.Is(Gate(f), ErrLeak) {
			t.Errorf("%q: findings %+v, want a leak", leak, f)
		}
	}
	f, _ := Check("정산했는데 정산이 안 맞아요", notNameDict())
	if len(f) != 1 || f[0].Kind != FindingGlued {
		t.Errorf("정산이: findings %+v, want one glued", f)
	}
}

// 같은 글 근거는 글 전체에서 본다: 토큰이 사이에 끼어도(가명 처리 뒤 Check) 판정이 같다.
func TestUsedAloneAcrossTokens(t *testing.T) {
	got, err := Pseudonymize("송이님이 정산했고 정산이 늦음", notNameDict())
	if got.Text != "⟦P1⟧님이 정산했고 정산이 늦음" || !errors.Is(err, ErrHold) {
		t.Fatalf("text = %q, err = %v", got.Text, err)
	}
	f, _ := Check(got.Text, notNameDict())
	if len(f) != 1 || f[0].Kind != FindingGlued || f[0].Text != "정산이" {
		t.Fatalf("check findings = %+v, want glued 정산이", f)
	}
	a, err := Align("전송이 안 돼요, 송이님", "전송이 안 돼요, ⟦P1⟧님", notNameDict())
	if err != nil || a.Approximate {
		t.Fatalf("align: %v (approximate %v)", err, a.Approximate)
	}
}
