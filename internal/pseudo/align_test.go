package pseudo

import (
	"strings"
	"testing"
)

func TestAlignMapsQuotesBackToOriginal(t *testing.T) {
	d := Dict{Entries: []Entry{
		{Kind: KindPerson, MemberID: "m1", Surface: "김지은", Token: "⟦P1⟧", Display: "김지은"},
		{Kind: KindPerson, MemberID: "m1", Surface: "지은", Token: "⟦P1⟧", Display: "김지은"},
		{Kind: KindOrg, Surface: "포지사", Token: "⟦ORG1⟧"},
	}}
	tests := []struct {
		name, original, quote, want string
	}{
		{"particle stays", "어제 지은이가 반나절 넘게 혼자 붙잡았다.", "⟦P1⟧이가 반나절 넘게", "지은이가 반나절 넘게"},
		{"full name", "김지은 님은 리뷰를 먼저 묻는다.", "⟦P1⟧ 님은 리뷰를", "김지은 님은 리뷰를"},
		{"surname joined", "박지은은 바로 물었다.", "⟦P1⟧은 바로", "박지은은 바로"},
		{"two tokens", "포지사 일로 지은이 바빴다.", "⟦ORG1⟧ 일로 ⟦P1⟧이", "포지사 일로 지은이"},
		{"email removed", "메일 a@b.com 으로 보냄. 지은", "⟦EMAIL⟧ 으로 보냄", "a@b.com 으로 보냄"},
		{"ends with token", "오늘 물어본 사람은 지은", "물어본 사람은 ⟦P1⟧", "물어본 사람은 지은"},
		{"plain only", "질문 목록을 먼저 만든다.", "질문 목록을", "질문 목록을"},
		{"boundary inside token widens", "지은이가 말했다", "P1⟧이가", "지은이가"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Pseudonymize(tc.original, d)
			if err != nil {
				t.Fatalf("pseudonymize: %v", err)
			}
			a, err := Align(tc.original, res.Text, d)
			if err != nil {
				t.Fatalf("align %q: %v", res.Text, err)
			}
			at := strings.Index(res.Text, tc.quote)
			if at < 0 {
				t.Fatalf("quote %q not in %q", tc.quote, res.Text)
			}
			s, e, ok := a.Span(at, at+len(tc.quote))
			if !ok || a.Source[s:e] != tc.want {
				t.Fatalf("span %v → %q, want %q (sent %q)", ok, a.Source[s:e], tc.want, res.Text)
			}
		})
	}
}

func TestAlignRejectsForeignText(t *testing.T) {
	d := Dict{Entries: []Entry{{Kind: KindPerson, Surface: "지은", Token: "⟦P1⟧"}}}
	if _, err := Align("지은이가 말했다", "⟦P1⟧이가 다른 말을 했다", d); err == nil {
		t.Fatal("aligned a text that was not made from the original")
	}
	if _, err := Align("원문", "⟦P1⟧", Dict{Entries: []Entry{{Surface: "x", Token: "bad"}}}); err == nil {
		t.Fatal("aligned with an invalid dictionary")
	}
}
