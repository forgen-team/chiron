package aisend

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

// maskLog is a fakeLog that also keeps the masked words (store.RecordMaskedWords).
type maskLog struct {
	fakeLog
	masked []string
}

func (m *maskLog) RecordMaskedWords(_ context.Context, words []string) error {
	m.masked = append(m.masked, words...)
	return nil
}

// 설계 결정 19: 자동 호출(MaskUnknown)은 모르는 이름 후보 때문에 보류하지 않고 ⟦X1⟧ 로 가려 보낸다.
// 가린 원문은 로컬(답 되돌리기 표·가린 낱말 목록)에만 있고, 보낸 글과 전송 기록에는 토큰만 남는다.
func TestSendMasksUnknownNamesInsteadOfHolding(t *testing.T) {
	gen := &fakeGen{reply: `{"quote":"⟦X1⟧님이 ⟦P1⟧에게 물었다"}`}
	log := &maskLog{}
	s := New(gen, fakeDict{dict}, log)
	reply, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, MaskUnknown: true,
		Inputs: []string{"박민수님이 지은에게 물었다", "박민수님이 다시 물었다"},
		Build: func(p []string) (Prompt, error) { return Prompt{User: strings.Join(p, "\n") + "\n최가람님"}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if len(gen.reqs) != 1 {
		t.Fatalf("not sent: %+v", gen.reqs)
	}
	sent := gen.reqs[0].User
	if strings.Contains(sent, "민수") || strings.Contains(sent, "가람") || strings.Count(sent, "⟦X1⟧") != 2 || !strings.Contains(sent, "⟦X2⟧") {
		t.Fatalf("sent %q", sent)
	}
	c := log.calls[0]
	if c.Status != store.AICallOK || strings.Contains(c.SentText, "민수") || strings.Contains(c.LeakCheck, "민수") ||
		!strings.Contains(c.LeakCheck, `"masked"`) || !strings.Contains(c.LeakCheck, "⟦X1⟧") {
		t.Fatalf("call %+v", c)
	}
	if strings.Join(log.masked, ",") != "박민수,최가람" {
		t.Fatalf("masked words %v", log.masked)
	}
	if got := pseudo.Restore(reply.Text, reply.Table).Text; got != `{"quote":"박민수님이 김지은에게 물었다"}` {
		t.Fatalf("restore %q", got)
	}
}

// 가리기는 보류만 풀어 준다: 사전 표기·연락처가 남으면 그대로 중단, MaskUnknown 이 없으면 그대로 보류.
func TestSendMaskingNeverLetsALeakThrough(t *testing.T) {
	gen := &fakeGen{reply: "{}"}
	s := New(gen, fakeDict{dict}, &maskLog{})
	_, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, MaskUnknown: true, Inputs: []string{"박민수님 a@b.com"},
		Build: func(p []string) (Prompt, error) { return Prompt{System: "지은", User: p[0]}, nil }})
	var blocked *BlockedError
	if !errors.As(err, &blocked) || len(gen.reqs) != 0 {
		t.Fatalf("err %v sent %d", err, len(gen.reqs))
	}
	_, err = s.Send(context.Background(), Request{Purpose: PurposeExtract, Inputs: []string{"박민수님"}, Build: passThrough})
	var hold *HoldError
	if !errors.As(err, &hold) || len(gen.reqs) != 0 {
		t.Fatalf("without MaskUnknown: err %v sent %d", err, len(gen.reqs))
	}
}

// 슬랙에서 자동 표기(Directory)는 입력을 가명으로 바꾸는 데만 쓴다: chiron 자체 프롬프트 낱말과 겹쳐도 막지 않는다.
// 팀원·사용자 표기는 그대로 최종 검사에서 막는다.
func TestDirectoryEntriesDoNotBlockThePrompt(t *testing.T) {
	d := pseudo.Dict{Entries: append(append([]pseudo.Entry{}, dict.Entries...),
		pseudo.Entry{Kind: pseudo.KindPerson, Surface: "하나", Token: "⟦P7⟧", Directory: true})}
	gen := &fakeGen{reply: "{}"}
	s := New(gen, fakeDict{d}, &maskLog{})
	_, err := s.Send(context.Background(), Request{Purpose: PurposeExtract, MaskUnknown: true, Inputs: []string{"하나님이 지은에게"},
		Build: func(p []string) (Prompt, error) { return Prompt{System: "근거를 하나씩 뽑는다.", User: p[0]}, nil }})
	if err != nil || len(gen.reqs) != 1 || strings.Contains(gen.reqs[0].User, "하나") || !strings.Contains(gen.reqs[0].System, "하나씩") {
		t.Fatalf("err %v sent %+v", err, gen.reqs)
	}
}
