package collector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

// '지금 가져오기'. 짧은 확인 작업(`chiron collect slack --check`,
// launchd io.github.forgen-team.chiron.collect.check, 5분마다)이 chiron 에 기다리는 요청만 묻는다.
// 요청이 없으면 슬랙 토큰도 읽지 않고 슬랙도 부르지 않는다. 있으면 맡아서(Start — 한 번만
// 성공) 그 요청 id 를 runId 로 한 번 수집하고(서버가 그 요청의 팀원은 주기 안이어도 대상으로,
// 사람 목록은 due 로 준다) 끝을 알린다. 실행하는 동안 들어온 요청은 서버에서 다음 요청으로
// 합쳐지므로, 끝나면 한 번 더 묻는다(maxRequestRuns 까지).

const maxRequestRuns = 3

// RequestRun is one request carried out (counts only, for the log line).
type RequestRun struct {
	ID       string
	Messages int
	People   int
	Error    string
}

// runRequests carries out the waiting requests. slackFor reads the Slack
// token only when there is a request to run.
func runRequests(ctx context.Context, chiron *Chiron, slackFor func() (*Slack, error), now func() time.Time) ([]RequestRun, error) {
	runs := []RequestRun{}
	for range maxRequestRuns {
		req, err := chiron.WaitingRequest(ctx)
		if err != nil || req == nil {
			return runs, err
		}
		ok, err := chiron.StartRequest(ctx, req.ID)
		if err != nil || !ok {
			return runs, err
		}
		run := RequestRun{ID: req.ID}
		slack, err := slackFor()
		if err != nil {
			run.Error = "slack_auth"
		} else {
			sum, cerr := collect(ctx, chiron, slack, req.ID, now(), req.ID)
			if errors.Is(cerr, ErrChironToken) {
				return runs, cerr
			}
			run.Messages = sum.Uploaded
			if sum.People != nil {
				run.People = sum.People.People
			}
			switch {
			case cerr != nil:
				run.Error = "collector_error"
			case sum.PeopleError != "":
				run.Error = sum.PeopleError
			case sum.MemberError != "":
				run.Error = sum.MemberError
			}
		}
		if err := chiron.FinishRequest(ctx, slackpull.FetchFinish{ID: req.ID, Messages: run.Messages, People: run.People, Error: run.Error}); err != nil {
			return append(runs, run), err
		}
		runs = append(runs, run)
	}
	return runs, nil
}

func logRuns(out io.Writer, at time.Time, runs []RequestRun) {
	for _, r := range runs {
		result := i18n.T("collector.request_done")
		if r.Error != "" {
			result = i18n.T("collector.request_failed", r.Error)
		}
		fmt.Fprintf(out, "%s chiron collect slack: %s\n", at.Format(time.RFC3339), requestRunLine(result, r.Messages, r.People))
	}
}

// checkOnce is `chiron collect slack --check`: ask chiron for a waiting
// request and carry it out. Nothing waiting = no output, no Slack call.
func checkOnce(o Options, cfgPath string, src slackTokenSource, stdout, stderr io.Writer) int {
	now := o.Now()
	fail := func(err error) int {
		fmt.Fprintf(stderr, "%s chiron collect slack --check: %v\n", now.Format(time.RFC3339), err)
		return 1
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return fail(err)
	}
	target, err := ValidTarget(cfg.Target)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	chiron := &Chiron{Target: target, token: cfg.Token, Run: store.CollectorRunCheck}
	dailyNotify(ctx, o, chiron, cfgPath, stdout, stderr)
	runs, err := runRequests(ctx, chiron, o.slackFor(src), o.Now)
	logRuns(stdout, now, runs)
	switch {
	case errors.Is(err, ErrChironToken):
		return fail(errors.New(i18n.T("collector.token_refused")))
	case errors.Is(err, ErrChironMissing): // 이 기능이 없는 chiron(옛 서버): 슬랙 할 일 없음
	case err != nil:
		return fail(err)
	}
	code := 0
	for _, r := range runs {
		if r.Error != "" {
			code = 1
		}
	}
	// 팀원 추가의 8주(56일) 되긁기(GitHub·Jira)가 기다리면 맡는다. 없으면 GitHub·Jira 를 부르지 않는다.
	// GitHub 토큰(과 gh 실행)은 기다리는 되긁기가 있을 때만 읽는다.
	ghToken := func() string {
		v, err := o.codeToken(ctx, store.HostGitHub, "")
		if err != nil {
			return ""
		}
		return v
	}
	return collectActivityOnce(ctx, o, chiron, ghToken, true, code, stdout, stderr)
}

// slackFor reads the Slack token when called (not before a request exists).
func (o Options) slackFor(src slackTokenSource) func() (*Slack, error) {
	return func() (*Slack, error) {
		token, err := src.read(o.getenv(SlackTokenEnv))
		if err != nil {
			return nil, err
		}
		return &Slack{Base: o.SlackAPI, token: token}, nil
	}
}
