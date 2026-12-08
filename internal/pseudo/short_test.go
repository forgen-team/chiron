package pseudo

import "testing"

// 사전에 있는 짧은 이름이 소문자로 남은 글은 누락 검사가 잡는다(가리지 않고 보낸 글이 새지 않게).
// 사전에 없는 보통 낱말("ok", "may")은 이름으로 다루지 않는다.
func TestShortNameLowercaseLeakCheck(t *testing.T) {
	d := englishDict()
	for _, leak := range []string{"ask kim first", "tom said so", "lee's PR", "KIM", "Tom"} {
		if f, _ := Check(leak, d); len(f) == 0 {
			t.Errorf("%q: leak check found nothing", leak)
		}
	}
	for _, clean := range []string{"ok, may we ship it", "kimchi and tomato", "Leeds office", "will do"} {
		if f, _ := Check(clean, d); len(f) != 0 {
			t.Errorf("%q: unexpected findings %+v", clean, f)
		}
		res, err := Pseudonymize(clean, d)
		if err != nil || res.Text != clean {
			t.Errorf("%q → %q (%v), want unchanged", clean, res.Text, err)
		}
	}
	// 사전에 흔한 낱말과 같은 이름이 있으면 오탐을 감수하고 가린다.
	may := Dict{Entries: []Entry{{Kind: KindPerson, MemberID: "m9", Surface: "May", Token: "⟦P9⟧", Display: "May"}}}
	res, err := Pseudonymize("may we ship it? May agreed", may)
	if err != nil || res.Text != "⟦P9⟧ we ship it? ⟦P9⟧ agreed" {
		t.Fatalf("registered May: %q (%v)", res.Text, err)
	}
}
