package persona

import (
	"reflect"
	"strings"
	"testing"
)

func TestMissedAxesTable(t *testing.T) {
	miss := func(axes ...string) RehearsalResult { return RehearsalResult{Axes: axes} }
	hit := func(axes ...string) RehearsalResult { return RehearsalResult{TopHit: true, Axes: axes} }
	cases := []struct {
		name    string
		results []RehearsalResult
		want    []string
	}{
		{"결과 없음", nil, nil},
		{"빗나감 2번은 아직", []RehearsalResult{miss("intake"), miss("blocked")}, nil},
		{"연속 3번 빗나감 → 세 리허설의 축(처음 본 순서, 중복 없음)",
			[]RehearsalResult{miss("blocked", "intake"), miss("intake"), miss("channel")}, []string{"blocked", "intake", "channel"}},
		{"마지막이 맞으면 보정 없음", []RehearsalResult{miss("intake"), miss("intake"), hit("intake")}, nil},
		{"중간에 맞은 게 있으면 연속 아님", []RehearsalResult{miss("intake"), hit("intake"), miss("blocked"), miss("blocked")}, nil},
		{"예전 적중은 상관없음, 최근 3번만", []RehearsalResult{hit("feedback"), miss("intake"), miss("blocked"), miss("blocked")},
			[]string{"intake", "blocked"}},
		{"최근 3번 밖의 빗나감 축은 안 셈", []RehearsalResult{miss("channel"), miss("intake"), miss("intake"), miss("intake")},
			[]string{"intake"}},
		{"basis 가 빈 1순위(모름 갈래)도 빗나감으로 세지만 축은 없음", []RehearsalResult{miss(), miss(""), miss("feedback")},
			[]string{"feedback"}},
		{"빗나갔지만 축이 하나도 없음", []RehearsalResult{miss(), miss(), miss()}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MissedAxes(c.results); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("MissedAxes = %v, want %v", got, c.want)
			}
		})
	}
}

// 보정 행동 (2): 빗나간 축은 다음 면담 준비에서 +0.2 로 앞에 오고 이유에 그 사실이 적힌다.
func TestMissedAxesRaisePriority(t *testing.T) {
	cases := []struct {
		name      string
		missed    []string
		wantFirst string
		wantNote  bool
	}{
		{"보정 없음: 모두 모름이면 축 순서", nil, "intake", false},
		{"소통 채널이 빗나감 → 맨 앞", []string{"channel"}, "channel", true},
		{"모르는 축 키는 무시", []string{"no_such_axis"}, "intake", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := baseInput()
			in.MissedAxes = c.missed
			sel := SelectScenarios(in)
			checkInvariants(t, in, sel)
			if len(sel.Questions) == 0 || sel.Questions[0].AxisKey != c.wantFirst {
				t.Fatalf("first question axis %v, want %s", axesOf(sel.Questions), c.wantFirst)
			}
			note := strings.Contains(sel.Questions[0].Reason, "연습에서 예측이 계속 빗나간 축")
			if note != c.wantNote {
				t.Fatalf("reason %q, note want %v", sel.Questions[0].Reason, c.wantNote)
			}
		})
	}
}

// The bonus is +0.2 on U(a): a missed '중간' axis (0.35+0.2) still stays behind an unknown one (1.0).
func TestMissBonusIsAdditive(t *testing.T) {
	in := withAxis(baseInput(), "channel", func(a *AxisState) { a.Level = Medium; a.SaidN, a.DidN = 2, 2 })
	in.MissedAxes = []string{"channel"}
	ranked := rankAxes(in)
	for _, r := range ranked {
		if r.Key == "channel" && (r.P < 0.549 || r.P > 0.551 || !r.Missed) {
			t.Fatalf("channel P = %v missed %v, want 0.35 + 0.2", r.P, r.Missed)
		}
	}
	if ranked[len(ranked)-1].Key != "channel" {
		t.Fatalf("missed medium axis should still rank after unknown axes: %v", ranked[len(ranked)-1].Key)
	}
}
