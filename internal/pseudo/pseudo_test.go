package pseudo

import (
	"errors"
	"reflect"
	"testing"
)

func testDict() Dict {
	return Dict{Entries: []Entry{
		{Kind: KindPerson, MemberID: "m1", Surface: "김지은", Token: "⟦P1⟧", Display: "김지은"},
		{Kind: KindPerson, MemberID: "m1", Surface: "지은", Token: "⟦P1⟧"},
		{Kind: KindPerson, MemberID: "m1", Surface: "Jieun", Token: "⟦P1⟧"},
		{Kind: KindPerson, MemberID: "m1", Surface: "Jieun Kim", Token: "⟦P1⟧"},
		{Kind: KindPerson, MemberID: "m1", Surface: "JE", Token: "⟦P1⟧"},
		{Kind: KindPerson, MemberID: "m2", Surface: "지은수", Token: "⟦P2⟧"},
		{Kind: KindPerson, MemberID: "m3", Surface: "김민수", Token: "⟦P3⟧"}, // no Display: first surface is used
		{Kind: KindPerson, MemberID: "m3", Surface: "민수", Token: "⟦P3⟧"},
		{Kind: KindPerson, MemberID: "m3", Surface: "Minsu", Token: "⟦P3⟧"},
		{Kind: KindOrg, Surface: "가나전자", Token: "⟦ORG1⟧"},
		{Kind: KindPerson, Surface: "오세린", Token: "⟦ME⟧"},
	}}
}

// nfd spells a composed Hangul string with conjoining jamo (macOS NFD).
func nfd(s string) string {
	var out []rune
	for _, r := range s {
		if r < 0xAC00 || r > 0xD7A3 {
			out = append(out, r)
			continue
		}
		v := r - 0xAC00
		out = append(out, 0x1100+v/588, 0x1161+(v%588)/28)
		if t := v % 28; t > 0 {
			out = append(out, 0x11A7+t)
		}
	}
	return string(out)
}

// replaceCases is the table: 조사, 영문·이니셜, 겹치는 이름, 오탐 기준, 표기 변형, 자동 제거.
var replaceCases = []struct {
	group, in, want string
}{
	// 조사·호칭
	{"particle", "지은이가 늦었다", "⟦P1⟧이가 늦었다"},
	{"particle", "지은님은 휴가", "⟦P1⟧님은 휴가"},
	{"particle", "김지은씨에게 물었다", "⟦P1⟧씨에게 물었다"},
	{"particle", "민수한테 맡겼다", "⟦P3⟧한테 맡겼다"},
	{"particle", "민수랑 지은이랑 같이", "⟦P3⟧랑 ⟦P1⟧이랑 같이"},
	{"particle", "지은은 iOS 담당", "⟦P1⟧은 iOS 담당"},
	{"particle", "그건 민수였다", "그건 ⟦P3⟧였다"},
	{"particle", "담당은 지은인데", "담당은 ⟦P1⟧인데"},
	{"particle", "지은, 민수.", "⟦P1⟧, ⟦P3⟧."},
	{"particle", "(지은) 확인", "(⟦P1⟧) 확인"},
	// 영문·이니셜
	{"latin", "Jieun said ok", "⟦P1⟧ said ok"},
	{"latin", "jieun이 리뷰", "⟦P1⟧이 리뷰"},
	{"latin", "JIEUN 확인", "⟦P1⟧ 확인"},
	{"latin", "Jieun Kim joined", "⟦P1⟧ joined"},
	{"latin", "JE가 승인", "⟦P1⟧가 승인"},
	// 사전에 있는 짧은 표기는 소문자까지 가린다 — 보통 낱말과 겹치는 오탐은 감수(2026-11-30 결정).
	{"latin", "je ne sais pas", "⟦P1⟧ ne sais pas"},
	{"latin", "Je가 승인", "⟦P1⟧가 승인"},
	{"latin", "Minsu's PR", "⟦P3⟧'s PR"},
	{"latin", "Ji-eun 확인", "⟦P1⟧ 확인"},
	// 겹치는 이름: 긴 표기 먼저
	{"overlap", "김지은과 지은수", "⟦P1⟧과 ⟦P2⟧"},
	{"overlap", "지은수가 지은이를 도왔다", "⟦P2⟧가 ⟦P1⟧이를 도왔다"},
	{"overlap", "김민수와 민수", "⟦P3⟧와 ⟦P3⟧"},
	// 다른 낱말의 일부(오탐 기준): 다음 글자가 조사가 아니면 치환하지 않음
	{"false-positive", "지은행에 갔다", "지은행에 갔다"},
	{"false-positive", "민수정과 함께", "민수정과 함께"},
	{"false-positive", "Jieuns", "Jieuns"},
	// 표기 변형(전각·띄어쓰기·NFD·자모·폭 없는 공백)
	{"variant", "ＪＩＥＵＮ 확인", "⟦P1⟧ 확인"},
	{"variant", "김 지은이 왔다", "⟦P1⟧이 왔다"},
	{"variant", nfd("지은이가 왔다"), "⟦P1⟧이가 왔다"},
	{"variant", "ㅈㅣㅇㅡㄴ이가 왔다", "⟦P1⟧이가 왔다"},
	{"variant", "지​은이 왔다", "⟦P1⟧이 왔다"},
	// 사용자 등록 식별자
	{"org", "가나전자 일정", "⟦ORG1⟧ 일정"},
	{"org", "오세린이 정리", "⟦ME⟧이 정리"},
	// 자동 제거
	{"auto", "jieun.kim@corp.example.com 으로 보냄", "⟦EMAIL⟧ 으로 보냄"},
	{"auto", "연락처 010-1234-5678", "연락처 ⟦PHONE⟧"},
	{"auto", "연락처 ０１０－１２３４－５６７８", "연락처 ⟦PHONE⟧"},
	{"auto", "+82 10-1234-5678 로", "⟦PHONE⟧ 로"},
	{"auto", "사무실 02-123-4567", "사무실 ⟦PHONE⟧"},
	{"auto", "https://x.slack.com/archives/C1 참고", "⟦URL⟧ 참고"},
	{"auto", "naver.com 에서", "⟦URL⟧ 에서"},
	{"auto", "@jieun 확인 부탁", "⟦HANDLE⟧ 확인 부탁"},
	{"auto", "900101-1234567", "⟦ID⟧"},
	{"auto", "사번: A12345", "사번: ⟦ID⟧"},
	{"auto", "ABC-123 처리", "⟦TICKET⟧ 처리"},
	{"auto", "20261125 회의, config.json 수정", "20261125 회의, config.json 수정"},
	{"auto", "이미 ⟦P1⟧이가 들어간 글", "이미 ⟦P1⟧이가 들어간 글"},
}

func TestPseudonymizeReplaces(t *testing.T) {
	d := testDict()
	for _, tc := range replaceCases {
		t.Run(tc.group+"/"+tc.in, func(t *testing.T) {
			got, err := Pseudonymize(tc.in, d)
			if err != nil {
				t.Fatalf("unexpected error: %v (findings %+v)", err, got.Findings)
			}
			if got.Text != tc.want {
				t.Fatalf("text = %q, want %q", got.Text, tc.want)
			}
		})
	}
}

func TestPseudonymizeTable(t *testing.T) {
	got, err := Pseudonymize("지은이랑 Minsu 가 가나전자 건을 맡음", testDict())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := Table{"⟦P1⟧": "김지은", "⟦P3⟧": "김민수", "⟦ORG1⟧": "가나전자"}
	if !reflect.DeepEqual(got.Table, want) {
		t.Fatalf("table = %v, want %v", got.Table, want)
	}
}

func TestPseudonymizeHolds(t *testing.T) {
	cases := []struct {
		in         string
		exceptions []string
		want       []string // candidate names; nil = send allowed
	}{
		{"박서연님이 왔다", nil, []string{"박서연"}},
		{"이수진 씨가 합류", nil, []string{"이수진"}},
		{"최유나매니저 회의", nil, []string{"최유나"}},
		{"Jane님 리뷰", nil, []string{"Jane"}},
		{"Jane Doe joined", nil, []string{"Jane Doe"}},
		{"Pull Request 올림", nil, []string{"Pull Request"}},
		{"Pull Request 올림", []string{"pull request"}, nil},
		{"박서연님, 박서연님", nil, []string{"박서연"}},
		{"고객님 문의, 팀장님 보고, 선배님 조언", nil, nil},
		{"김선배님과 우리 선배, 매니저님", nil, nil},
		{"아저씨, 마음씨, The Team", nil, nil},
		{"지은님과 민수씨", nil, nil}, // 사전에 있는 이름은 치환되어 후보가 아님
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			d := testDict()
			d.Exceptions = tc.exceptions
			got, err := Pseudonymize(tc.in, d)
			var names []string
			for _, f := range got.Findings {
				if f.Kind != FindingNameCandidate {
					t.Fatalf("unexpected %s finding %+v", f.Kind, f)
				}
				names = append(names, f.Text)
			}
			if !reflect.DeepEqual(names, tc.want) {
				t.Fatalf("candidates = %v, want %v", names, tc.want)
			}
			if tc.want == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.want != nil && !errors.Is(err, ErrHold) {
				t.Fatalf("err = %v, want ErrHold", err)
			}
		})
	}
}

// Check must stop raw text that never went through Pseudonymize.
func TestCheckStops(t *testing.T) {
	cases := []struct {
		in    string
		kind  FindingKind
		token string
	}{
		{"지은이가 늦었다", FindingDictLeak, "⟦P1⟧"},
		{"ＪＩＥＵＮ 확인", FindingDictLeak, "⟦P1⟧"},
		{"J i e u n 확인", FindingDictLeak, "⟦P1⟧"},
		{nfd("민수랑"), FindingDictLeak, "⟦P3⟧"},
		{"ㄱㅣㅁㅈㅣㅇㅡㄴ 확인", FindingDictLeak, "⟦P1⟧"},
		{"010-1234-5678", FindingPattern, "⟦PHONE⟧"},
		{"a@b.io", FindingPattern, "⟦EMAIL⟧"},
		{"PRJ-42 진행", FindingPattern, "⟦TICKET⟧"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := Check(tc.in, testDict())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) == 0 || got[0].Kind != tc.kind || got[0].Token != tc.token {
				t.Fatalf("findings = %+v, want first %s %s", got, tc.kind, tc.token)
			}
			if !errors.Is(Gate(got), ErrLeak) {
				t.Fatalf("Gate = %v, want ErrLeak", Gate(got))
			}
		})
	}
}

func TestCheckPassesPseudonymized(t *testing.T) {
	got, err := Check("⟦P1⟧이가 ⟦P3⟧한테 ⟦EMAIL⟧ 로 보냄. 지은행 앞", testDict())
	if err != nil || len(got) != 0 || Gate(got) != nil {
		t.Fatalf("findings = %+v, err = %v; want none", got, err)
	}
}

func TestInvalidDictFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		entry Entry
	}{
		{"empty surface", Entry{Surface: "  ", Token: "⟦P9⟧"}},
		{"one rune", Entry{Surface: "훈", Token: "⟦P9⟧"}},
		{"bad token", Entry{Surface: "다른이름", Token: "P9"}},
		{"reserved token", Entry{Surface: "다른이름", Token: "⟦EMAIL⟧"}},
		{"bracket in surface", Entry{Surface: "⟦지은⟧", Token: "⟦P9⟧"}},
		{"surface owned by another token", Entry{Surface: "지 은", Token: "⟦P9⟧"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := testDict()
			d.Entries = append(d.Entries, tc.entry)
			if _, err := Pseudonymize("아무 글", d); !errors.Is(err, ErrInvalidDict) {
				t.Fatalf("Pseudonymize err = %v, want ErrInvalidDict", err)
			}
			if _, err := Check("아무 글", d); !errors.Is(err, ErrInvalidDict) {
				t.Fatalf("Check err = %v, want ErrInvalidDict", err)
			}
		})
	}
}

func TestRestore(t *testing.T) {
	table := Table{"⟦P1⟧": "김지은", "⟦P3⟧": "김민수"}
	cases := []struct {
		name, in, want string
		issues         []IssueKind
	}{
		{"exact", "⟦P1⟧이가 맡고 ⟦P3⟧한테 묻기", "김지은이가 맡고 김민수한테 묻기", nil},
		{"lower case", "⟦p1⟧ 확인", "김지은 확인", []IssueKind{IssueRepaired}},
		{"spaces", "⟦ P1 ⟧ 확인", "김지은 확인", []IssueKind{IssueRepaired}},
		{"space before digit", "⟦P 1⟧ 확인", "김지은 확인", []IssueKind{IssueRepaired}},
		{"lenticular brackets", "【P1】 확인", "김지은 확인", []IssueKind{IssueRepaired}},
		{"double ascii brackets", "[[P1]] 확인", "김지은 확인", []IssueKind{IssueRepaired}},
		{"full-width inside", "⟦Ｐ１⟧ 확인", "김지은 확인", []IssueKind{IssueRepaired}},
		{"invented token", "⟦P9⟧ 에게", "⟦P9⟧ 에게", []IssueKind{IssueUnknown}},
		{"missing close", "⟦P1 과 대화", "⟦P1 과 대화", []IssueKind{IssueBroken}},
		{"missing open", "대화 P1⟧", "대화 P1⟧", []IssueKind{IssueBroken}},
		{"mismatched brackets", "⟦P1] 확인", "⟦P1] 확인", []IssueKind{IssueBroken}},
		{"auto token stays", "⟦EMAIL⟧ 로 연락", "⟦EMAIL⟧ 로 연락", nil},
		{"single ascii bracket untouched", "[P1] 각주", "[P1] 각주", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Restore(tc.in, table)
			if got.Text != tc.want {
				t.Fatalf("text = %q, want %q", got.Text, tc.want)
			}
			var kinds []IssueKind
			for _, is := range got.Issues {
				kinds = append(kinds, is.Kind)
			}
			if !reflect.DeepEqual(kinds, tc.issues) {
				t.Fatalf("issues = %+v, want kinds %v", got.Issues, tc.issues)
			}
		})
	}
}

// A token the outbound text did not carry is unknown even if the dictionary has it.
func TestRoundTrip(t *testing.T) {
	res, err := Pseudonymize("지은이가 민수한테 넘김", testDict())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	reply := `{"summary":"⟦P1⟧이가 ⟦P3⟧한테 넘겼고 ⟦P2⟧도 언급"}`
	got := Restore(reply, res.Table)
	want := `{"summary":"김지은이가 김민수한테 넘겼고 ⟦P2⟧도 언급"}`
	if got.Text != want {
		t.Fatalf("text = %q, want %q", got.Text, want)
	}
	if len(got.Issues) != 1 || got.Issues[0].Kind != IssueUnknown || got.Issues[0].Token != "⟦P2⟧" {
		t.Fatalf("issues = %+v, want one unknown ⟦P2⟧", got.Issues)
	}
}

// 사전 표기가 앞 글자에 붙어 앞쪽 경계로 치환되지 않은 경우: 성씨면 성+이름을 함께
// 치환(surname_joined, 통과), 아니면 보류(glued_surface). 원문 그대로 통과는 없다.
func TestGluedSurface(t *testing.T) {
	cases := []struct {
		in, want   string
		exceptions []string
		kinds      []FindingKind
		err        error
	}{
		{"박지은 의견", "⟦P1⟧ 의견", nil, []FindingKind{FindingSurnameJoined}, nil},
		{"박지은님이 왔다", "⟦P1⟧님이 왔다", nil, []FindingKind{FindingSurnameJoined}, nil},
		{"최지은이 정리", "⟦P1⟧이 정리", nil, []FindingKind{FindingSurnameJoined}, nil},
		{"김지은이 정리", "⟦P1⟧이 정리", nil, nil, nil}, // 사전에 "김지은" 이 있어 그대로 치환
		{"오민수가 맡음", "⟦P3⟧가 맡음", nil, []FindingKind{FindingSurnameJoined}, nil},
		{"Mr.Jieun 확인", "Mr.⟦P1⟧ 확인", nil, nil, nil}, // "." 은 구분 기호라 경계
		{"Mr Jieun 확인", "Mr ⟦P1⟧ 확인", nil, nil, nil},
		{"xJieun 확인", "xJieun 확인", nil, []FindingKind{FindingGlued}, ErrHold},
		{"MrJieun 확인", "MrJieun 확인", nil, []FindingKind{FindingGlued}, ErrHold},
		{"대지은 의견", "대지은 의견", nil, []FindingKind{FindingGlued}, ErrHold},
		{"대지은 의견", "대지은 의견", []string{"대지은"}, nil, nil},                   // 예외로 등록하면 통과
		{"대박지은 의견", "대박지은 의견", nil, []FindingKind{FindingGlued}, ErrHold}, // 성씨 앞도 낱말 시작이어야 함
		{"지은행 앞 박지은", "지은행 앞 ⟦P1⟧", nil, []FindingKind{FindingSurnameJoined}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			d := testDict()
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

// Raw text with a surname-joined or glued surface must not pass Check either.
func TestCheckGlued(t *testing.T) {
	cases := []struct {
		in   string
		kind FindingKind
		want error
	}{
		{"박지은 의견", FindingDictLeak, ErrLeak},
		{"대지은 의견", FindingGlued, ErrHold},
		{"xJieun", FindingGlued, ErrHold},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := Check(tc.in, testDict())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != 1 || got[0].Kind != tc.kind || !errors.Is(Gate(got), tc.want) {
				t.Fatalf("findings = %+v, Gate = %v; want %s / %v", got, Gate(got), tc.kind, tc.want)
			}
		})
	}
}
