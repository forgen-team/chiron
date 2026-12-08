package rehearse

import (
	"math"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/forgen-team/chiron/internal/store"
)

func testInjection() Injection {
	return Injection{
		Known: []KnownAxis{{Key: "blocked", Label: "막혔을 때 행동", Level: persona.Low, Hypotheses: []KnownHypothesis{
			{ID: "h1", Statement: "막히면 반나절은 혼자 붙잡는다", Level: persona.Low, Quotes: []string{"q"}, EvidenceIDs: []string{"e1"}},
		}}},
		Unknown: []UnknownItem{{AxisKey: "feedback", Label: "피드백 수용", Reason: "근거 없음"}},
	}
}

func TestParseBranches(t *testing.T) {
	table := pseudo.Table{"⟦P1⟧": "김지은"}
	cases := []struct {
		name    string
		reply   string
		wantErr bool
		check   func(t *testing.T, bs []Branch)
	}{
		{name: "rank 1 without basis is moved back, made-up ids dropped, tokens restored", reply: `{"branches":[
			{"rank":1,"summary":"⟦P1⟧이 바로 알겠다고 한다","sample_reply":"네","basis":[{"axis_key":"blocked","hypothesis_id":"made-up"}]},
			{"rank":2,"summary":"이유를 묻는다","sample_reply":"왜요?","basis":[{"axis_key":"blocked","hypothesis_id":"h1"}]},
			{"rank":3,"summary":"강하게 반대한다","sample_reply":"안 돼요","basis":[{"axis_key":"feedback"}],"from_unknown":false}]}`,
			check: func(t *testing.T, bs []Branch) {
				if bs[0].Summary != "이유를 묻는다" || bs[0].Rank != 1 || bs[0].Basis[0].EvidenceIDs[0] != "e1" {
					t.Fatalf("rank 1 %+v", bs[0])
				}
				if bs[1].Summary != "김지은이 바로 알겠다고 한다" || len(bs[1].Basis) != 0 || bs[1].Rank != 2 {
					t.Fatalf("moved branch %+v", bs[1])
				}
				if !bs[2].FromUnknown || bs[2].Basis[0].AxisKey != "feedback" {
					t.Fatalf("unknown branch %+v", bs[2])
				}
			}},
		{name: "fewer than 3 usable branches", wantErr: true, reply: `{"branches":[
			{"rank":1,"summary":"이유를 묻는다","sample_reply":"왜요?","basis":[]},
			{"rank":2,"summary":"불안해 보인다","sample_reply":"음","basis":[]},
			{"rank":3,"summary":"","sample_reply":"음","basis":[]}]}`},
		{name: "a label in a summary is dropped", wantErr: true, reply: `{"branches":[
			{"rank":1,"summary":"ISTJ 라서 거절한다","sample_reply":"싫어요","basis":[]},
			{"rank":2,"summary":"이유를 묻는다","sample_reply":"왜요?","basis":[]},
			{"rank":3,"summary":"미루자고 한다","sample_reply":"다음에요","basis":[]}]}`},
		{name: "not JSON", reply: "갈래를 못 만들었어요", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bs, err := ParseBranches(c.reply, testInjection(), table)
			if c.wantErr {
				if err == nil {
					t.Fatalf("want error, got %+v", bs)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			c.check(t, bs)
		})
	}
}

func TestPracticeAndCoachReplies(t *testing.T) {
	if _, err := ParsePractice(`{"reply":"ADHD 라서 그래요"}`, nil); err == nil {
		t.Fatal("a diagnosis in a practice line was kept")
	}
	if got, err := ParsePractice("```json\n{\"reply\":\"⟦P1⟧도 같은 생각이에요\"}\n```", pseudo.Table{"⟦P1⟧": "김지은"}); err != nil || got != "김지은도 같은 생각이에요" {
		t.Fatalf("practice %q %v", got, err)
	}
	got, err := ParseCoach(`{"comments":["팀원이 불안해 보이니 달래 주세요","첫마디에 이유를 먼저 말해 보세요","질문으로 끝내 보세요","하나 더"]}`, nil)
	if err != nil || len(got) != MaxComments || strings.Contains(strings.Join(got, ""), "불안") {
		t.Fatalf("coach %v %v", got, err)
	}
}

func TestFeedbackRules(t *testing.T) {
	b := "b1"
	other := "b2"
	turns := []store.RehearsalTurn{
		{Speaker: store.SpeakerMe, BranchID: &b, Text: "설계를 바꿔야 할 것 같아요."},
		{Speaker: store.SpeakerAgent, BranchID: &b, Text: "왜요?"},
		{Speaker: store.SpeakerMe, BranchID: &b, Text: "이 부분이 걱정돼서요. 어떻게 생각해요? "},
		{Speaker: store.SpeakerMe, BranchID: &other, Text: "다른 갈래?"},
	}
	inj := Injection{Known: []KnownAxis{{Key: ChannelAxis, Hypotheses: []KnownHypothesis{
		{Statement: "중요한 이야기는 대면으로 듣고 싶어 한다", Level: persona.Medium},
		{Statement: "약한 선호", Level: persona.Low},
	}}}}
	r := FeedbackRules(turns, b, inj)
	if r.MyLines != 2 || r.EndedWithAsk != 1 || len(r.Preferences) != 1 {
		t.Fatalf("rules %+v", r)
	}
}

func rank(n int) *int { return &n }

func TestAccuracy(t *testing.T) {
	if r := Accuracy(nil); r.N != 0 || !r.Early || r.MyHit != nil {
		t.Fatalf("empty %+v", r)
	}
	outs := []store.RehearsalOutcome{
		{BranchCount: 4, ActualRank: rank(1), Hit: HitYes},
		{BranchCount: 4, ActualRank: rank(3), Hit: HitPartial},
		{BranchCount: 3, ActualRank: nil, Hit: HitNo},
		{BranchCount: 3, ActualRank: rank(2), Hit: HitPartial},
	}
	r := Accuracy(outs)
	want := map[string]float64{"my": 2.0 / 4, "top": 1.0 / 4, "cover": 3.0 / 4, "chance": (0.25 + 0.25 + 1.0/3 + 1.0/3) / 4}
	got := map[string]float64{"my": *r.MyHit, "top": *r.AgentTop, "cover": *r.Coverage, "chance": *r.Chance}
	for k, v := range want {
		if math.Abs(got[k]-v) > 1e-9 {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if !r.Early || r.Trend != nil {
		t.Fatalf("early %v trend %v", r.Early, r.Trend)
	}
	if !TopMissStreak(outs) || TopMissStreak(outs[:3]) {
		t.Fatal("miss streak: last 3 missed rank 1, the first 3 did not all miss")
	}
}

func TestAccuracyTrend(t *testing.T) {
	outs := make([]store.RehearsalOutcome, 20)
	for i := range outs {
		outs[i] = store.RehearsalOutcome{BranchCount: 4, Hit: HitNo}
		if i >= 15 {
			outs[i].Hit = HitYes
		}
	}
	r := Accuracy(outs)
	if r.Early || r.Trend == nil || r.Trend.First != 0 || r.Trend.Last != 0.5 {
		t.Fatalf("trend %+v %+v", r, r.Trend)
	}
}
