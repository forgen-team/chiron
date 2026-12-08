package collector

import (
	"net/url"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/slackpull"
)

// 짧은 확인(--check): 요청이 없으면 chiron 에만 묻고 끝 — 슬랙 토큰도 읽지 않고 슬랙도 부르지 않는다.
func TestCheckWithoutRequestDoesNotTouchSlack(t *testing.T) {
	slack, chiron := standardSlack(), &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	e.takeSlackToken(t) // 토큰이 없어도 오류가 나지 않아야 한다(읽지 않으므로)
	code, out, errOut := e.run(t, "--check")
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("exit %d\n%q\n%q", code, out, errOut)
	}
	if len(slack.methods) != 0 || len(chiron.targetQueries) != 0 || len(chiron.uploads) != 0 {
		t.Fatalf("slack %v targets %v uploads %d", slack.methods, chiron.targetQueries, len(chiron.uploads))
	}
}

// 요청이 있으면 한 번 맡아(start) 그 id 로 수집하고(targets?request=, runId = 요청 id) 끝을 알린다.
// 실행 중에 합쳐진 다음 요청도 이어서 한 번 더, 남이 먼저 맡은 요청은 돌리지 않는다.
func TestCheckRunsTheRequestOnce(t *testing.T) {
	slack := standardSlack()
	chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}},
		requests: []slackpull.FetchRequest{{ID: "fA", FetchScope: slackpull.FetchScope{Members: []string{"m1"}}}, {ID: "fB", FetchScope: slackpull.FetchScope{All: true}}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	code, out, errOut := e.run(t, "--check")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if strings.Join(chiron.started, ",") != "fA,fB" || strings.Join(chiron.targetQueries, ",") != "request=fA,request=fB" {
		t.Fatalf("started %v targets %v", chiron.started, chiron.targetQueries)
	}
	if len(chiron.uploads) == 0 || chiron.uploads[0].RunID != "fA" {
		t.Fatalf("uploads %+v", chiron.uploads)
	}
	if len(chiron.finished) != 2 || chiron.finished[0].ID != "fA" || chiron.finished[0].Messages != 2 || chiron.finished[0].Error != "" {
		t.Fatalf("finished %+v", chiron.finished)
	}
	if !strings.Contains(out, "지금 가져오기 끝남 — 올린 메시지 2건") {
		t.Fatalf("log %q", out)
	}
	for _, m := range slack.methods {
		if !allowedMethods[m] {
			t.Errorf("called slack method %s", m)
		}
	}

	// 다른 확인 작업이 먼저 맡았으면(409) 슬랙을 부르지 않는다.
	slack2 := standardSlack()
	other := &fakeChiron{takenByOther: true, requests: []slackpull.FetchRequest{{ID: "fC", FetchScope: slackpull.FetchScope{All: true}}}}
	e2 := newEnv(t, slack2.server(t), other.server(t))
	if code, out, _ := e2.run(t, "--check"); code != 0 || out != "" || len(slack2.methods) != 0 || len(other.finished) != 0 {
		t.Fatalf("taken by another: exit %d %q slack %v finished %v", code, out, slack2.methods, other.finished)
	}
}

// 슬랙이 토큰을 거부하면 그 요청은 실패(이유 코드)로 끝을 알리고 종료 코드 1.
func TestCheckReportsFailure(t *testing.T) {
	slack := &fakeSlack{answer: func(string, url.Values) (int, string) { return 200, `{"ok":false,"error":"invalid_auth"}` }}
	chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}},
		requests: []slackpull.FetchRequest{{ID: "fA", FetchScope: slackpull.FetchScope{All: true}}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	code, out, _ := e.run(t, "--check")
	if code != 1 || len(chiron.finished) != 1 || chiron.finished[0].Error != "slack_auth" || !strings.Contains(out, "실패(slack_auth)") {
		t.Fatalf("exit %d finished %+v\n%s", code, chiron.finished, out)
	}
}

// 1시간 수집도 기다리는 요청을 먼저 처리한다(확인 작업이 없는 설치에서도 늦어도 1시간 안에).
func TestHourlyRunTakesAWaitingRequest(t *testing.T) {
	slack := standardSlack()
	chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}},
		requests: []slackpull.FetchRequest{{ID: "fA", FetchScope: slackpull.FetchScope{All: true}}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	if code, out, errOut := e.run(t); code != 0 || strings.Join(chiron.started, ",") != "fA" || len(chiron.finished) != 1 {
		t.Fatalf("exit %d started %v finished %v\n%s%s", code, chiron.started, chiron.finished, out, errOut)
	}
	if strings.Join(chiron.targetQueries, ",") != "request=fA," {
		t.Fatalf("targets %v (the request run, then the regular run)", chiron.targetQueries)
	}
}
