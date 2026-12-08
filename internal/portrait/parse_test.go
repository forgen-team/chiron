package portrait

import (
	"errors"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

func sampleInput() Input {
	return Input{Member: "⟦P1⟧",
		Axes:     []AxisIn{{Key: "blocked", Label: "막혔을 때"}, {Key: "intake", Label: "일 받기"}, {Key: "channel", Label: "소통"}},
		Evidence: []EvidenceIn{{Ref: "e1", Axis: "blocked", Quote: "막히자 바로 물었다"}, {Ref: "e2", Axis: "intake", Quote: "범위를 먼저 맞췄다"}}}
}

func TestParseKeepsGoodPartsAndCountsDropped(t *testing.T) {
	reply := "설명\n```json\n" + `{"labels":[{"axis":"blocked","text":"막히면 바로 물음"},{"axis":"blocked","text":"같은 축 두 번"},{"axis":"channel","text":"근거 없는 축"},{"axis":"nope","text":"모르는 축"}],
	"line":"막히면 바로 묻고 범위를 먼저 맞춤",
	"works":[{"axis":"blocked","text":"진행을 같이 짚기","evidence":["e1"]},{"axis":"intake","text":"근거 없음","evidence":[]},{"axis":"intake","text":"없는 ref","evidence":["e7"]}],
	"avoid":[{"axis":"intake","text":"범위 없이 맡기기","evidence":["e2","e2"]}],
	"feedback":{"where":{"value":"private","why":"1:1로 물은 일","evidence":["e1"]},"how":{"value":"sideways","why":"","evidence":["e1"]},"medium":null,"note":null,"evidence":[]},
	"push":null}` + "\n```"
	res, err := Parse(reply, sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Labels) != 1 || res.Labels[0].Axis != "blocked" {
		t.Fatalf("labels %+v", res.Labels)
	}
	if len(res.Works) != 1 || len(res.Avoid) != 1 || len(res.Avoid[0].Refs) != 1 {
		t.Fatalf("works %+v avoid %+v", res.Works, res.Avoid)
	}
	if res.Feedback != nil || res.Push != nil {
		t.Fatalf("feedback %+v push %+v", res.Feedback, res.Push)
	}
	// 라벨 3(같은 축·근거 없는 축·모르는 축) + 줄 2 + 피드백 1
	if res.Dropped != 6 || res.Line == "" {
		t.Fatalf("dropped %d line %q", res.Dropped, res.Line)
	}
}

func TestParseRejectsOffContractReplies(t *testing.T) {
	for _, reply := range []string{"그냥 글", `{"labels":[],"score":3}`, `{"labels":[]} {"x":1}`} {
		if _, err := Parse(reply, sampleInput()); !errors.Is(err, ErrNotJSON) && !errors.Is(err, ErrContract) {
			t.Fatalf("%q: %v", reply, err)
		}
	}
}

func TestInputValidateAndPrompt(t *testing.T) {
	in := sampleInput()
	in.Evidence = append(in.Evidence, EvidenceIn{Ref: "e1", Axis: "blocked"})
	if err := in.Validate(); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("repeated ref: %v", err)
	}
	p, err := BuildPrompt(sampleInput())
	if err != nil || !strings.Contains(p.User, ContractVersion) || !strings.Contains(p.System, ContractVersion) {
		t.Fatalf("prompt %+v %v", p, err)
	}
}

func TestEnglishPromptSwapsEveryExample(t *testing.T) {
	for i := 0; i < len(enExamples); i += 2 {
		if !strings.Contains(DefaultSystemPrompt, enExamples[i]) {
			t.Fatalf("example not in the prompt: %q", enExamples[i])
		}
	}
	en := SystemPrompt(i18n.EN)
	if strings.Contains(en, "막히면 혼자 오래 붙잡음") || !strings.Contains(en, "Holds on alone when stuck") {
		t.Fatal("English prompt keeps the Korean example")
	}
}

// 6축 요약은 축마다 하나, 자기 축의 근거로만 선다. 대하는 법·칩은 관찰된 행동(why)과 같은 행동의 근거를 모두 단다.
func TestParseTraitsAndWhy(t *testing.T) {
	reply := `{"labels":[],"line":null,
	"traits":[{"axis":"blocked","text":"막히면 먼저 묻는 편","why":"막히자 바로 물은 일","evidence":["e1"]},{"axis":"blocked","text":"같은 축 두 번","evidence":["e1"]},{"axis":"intake","text":"다른 축 근거","evidence":["e1"]}],
	"works":[{"axis":"blocked","text":"진행을 같이 짚기","why":"막히자 바로 물은 일","evidence":["e1","e2"]}],
	"avoid":[],
	"feedback":{"where":{"value":"private","why":"1:1로 물은 일","evidence":["e1","e2"]},"how":null,"medium":null,"note":null,"evidence":[]},
	"push":null}`
	res, err := Parse(reply, sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Traits) != 1 || res.Traits[0].Why != "막히자 바로 물은 일" || res.Dropped != 2 {
		t.Fatalf("traits %+v dropped %d", res.Traits, res.Dropped)
	}
	if len(res.Works) != 1 || res.Works[0].Why != "막히자 바로 물은 일" || len(res.Works[0].Refs) != 2 {
		t.Fatalf("works %+v", res.Works)
	}
	if res.Feedback == nil || res.Feedback.Where.Why != "1:1로 물은 일" || len(res.Feedback.Where.Refs) != 2 || res.Feedback.How.Value != "" {
		t.Fatalf("feedback %+v", res.Feedback)
	}
}
