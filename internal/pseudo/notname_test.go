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
		{"송이님 확인 부탁", "⟦P1⟧님 확인 부탁", nil},
		{"박송이가 올렸어요", "⟦P1⟧가 올렸어요", []FindingKind{FindingSurnameJoined}},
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

// 저장된 묶음 표기를 다시 볼 때: 사전 낱말 + 조사만 낱말로 본다.
func TestJoinedIsWord(t *testing.T) {
	for text, want := range map[string]bool{
		"전송이": true, "배송이": true, "반송이": true, nfd("전송이"): true,
		"박송이": false, "박지은": false, "최지은": false, "김윤서": false, "정산이": false, "송이": false, "전 송이": false,
	} {
		if got := JoinedIsWord(text); got != want {
			t.Errorf("JoinedIsWord(%q) = %v, want %v", text, got, want)
		}
	}
}

// spanDict: 이름만 등록된 가짜 팀원 "상연"·"선하"·"산하"·"도하"(전체 이름도 등록).
func spanDict() Dict {
	return Dict{Entries: []Entry{
		{Kind: KindPerson, MemberID: "a", Surface: "오상연", Token: "⟦P1⟧", Display: "오상연"},
		{Kind: KindPerson, MemberID: "a", Surface: "상연", Token: "⟦P1⟧"},
		{Kind: KindPerson, MemberID: "b", Surface: "김선하", Token: "⟦P2⟧", Display: "김선하"},
		{Kind: KindPerson, MemberID: "b", Surface: "선하", Token: "⟦P2⟧"},
		{Kind: KindPerson, MemberID: "c", Surface: "이산하", Token: "⟦P3⟧", Display: "이산하"},
		{Kind: KindPerson, MemberID: "c", Surface: "산하", Token: "⟦P3⟧"},
		{Kind: KindPerson, MemberID: "d", Surface: "윤도하", Token: "⟦P4⟧", Display: "윤도하"},
		{Kind: KindPerson, MemberID: "d", Surface: "도하", Token: "⟦P4⟧"},
	}}
}

// 두 낱말에 걸친 표기, 낱말 한가운데, 낱말 + 하다는 같은 사람으로 묶지 않는다(운영 오탐 2026-12-08).
func TestSpanAndVerbAreNotJoined(t *testing.T) {
	cases := []struct {
		in, want string
		kinds    []FindingKind
		err      error
	}{
		// 공백을 사이에 둔 두 낱말("정상"+"연도", "우선"+"하는")에 걸쳐 맞은 표기: 이름이 아니다.
		{"정상 연도 확인", "정상 연도 확인", nil, nil},
		{"정상 연이 맞다", "정상 연이 맞다", nil, nil},
		{"우선 하는 게 좋아요", "우선 하는 게 좋아요", nil, nil},
		// 낱말 + 하다: 사전 낱말이면 이름이 아니다.
		{"추산하는 대로", "추산하는 대로", nil, nil},
		{"추산하도록 해요", "추산하도록 해요", nil, nil},
		{"추산하였다", "추산하였다", nil, nil},
		{"정산하는 중", "정산하는 중", nil, nil},
		// 사전에 없는 낱말 + 하다 꼴: 묶지 않고 확인 필요(보류).
		{"인도하는 길", "인도하는 길", []FindingKind{FindingGlued}, ErrHold},
		{"박산하는 오늘", "박산하는 오늘", []FindingKind{FindingGlued}, ErrHold},
		// 이름 뒤에 올 수 없는 글자가 바로 붙음(낱말 한가운데, 또는 띄어쓰기 빠뜨림): 묶지 않고 확인 필요.
		{"정상연락 줘", "정상연락 줘", nil, nil},
		{"최상연있어요", "최상연있어요", []FindingKind{FindingGlued}, ErrHold},
		// 원래 맞지 않던 글은 그대로.
		{"정상 연결 확인", "정상 연결 확인", nil, nil},
		{"우선 하자", "우선 하자", nil, nil},
		{"추산하면 3일", "추산하면 3일", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := Pseudonymize(tc.in, spanDict())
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
			if f, _ := Check(got.Text, spanDict()); !reflect.DeepEqual(kindsOf(f), tc.kinds) {
				t.Fatalf("check findings = %+v, want kinds %v", f, tc.kinds)
			}
		})
	}
}

// 하로 끝나는 이름도 공백 없는 성+이름, 호칭, 이름 뒤 조사면 그대로 잡힌다.
func TestNamesEndingInHaStillCaught(t *testing.T) {
	cases := []struct {
		in, want string
		kinds    []FindingKind
	}{
		{"이산하 의견", "⟦P3⟧ 의견", nil},
		{"산하님 확인", "⟦P3⟧님 확인", nil},
		{"산하 씨가 왔다", "⟦P3⟧ 씨가 왔다", nil},
		{"산하가 올렸다", "⟦P3⟧가 올렸다", nil},
		{"박산하 의견", "⟦P3⟧ 의견", []FindingKind{FindingSurnameJoined}},
		{"박산하가 왔다", "⟦P3⟧가 왔다", []FindingKind{FindingSurnameJoined}},
		{"박산하를 불렀다", "⟦P3⟧를 불렀다", []FindingKind{FindingSurnameJoined}},
		{"박산하님 확인", "⟦P3⟧님 확인", []FindingKind{FindingSurnameJoined}},
		{"추산하님 확인", "⟦P3⟧님 확인", []FindingKind{FindingSurnameJoined}}, // 사전 낱말이어도 호칭이면 사람
		{"최상연이 정리", "⟦P1⟧이 정리", []FindingKind{FindingSurnameJoined}},
		{"오 상연 확인", "⟦P1⟧ 확인", nil}, // 전체 이름을 띄어 써도 전체 표기로 바뀐다(예전과 같음)
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := Pseudonymize(tc.in, spanDict())
			if err != nil {
				t.Fatalf("unexpected error: %v (findings %+v)", err, got.Findings)
			}
			if got.Text != tc.want || !reflect.DeepEqual(kindsOf(got.Findings), tc.kinds) {
				t.Fatalf("got %q %+v, want %q %v", got.Text, got.Findings, tc.want, tc.kinds)
			}
		})
	}
}

// 저장된 묶음 표기: 공백이 든 표기와 사전 낱말 + 하는 낱말이다. 뒤 문맥이 없는 "박산하"·"인도하"는 이름 쪽에 둔다.
func TestJoinedIsWordSpanAndVerb(t *testing.T) {
	for text, want := range map[string]bool{
		"정상 연": true, "우선 하": true, "추산하": true, "정산하": true,
		"박산하": false, "인도하": false, "최상연": false, "전 송이": false,
	} {
		if got := JoinedIsWord(text); got != want {
			t.Errorf("JoinedIsWord(%q) = %v, want %v", text, got, want)
		}
	}
}

func kindsOf(fs []Finding) []FindingKind {
	var out []FindingKind
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}
