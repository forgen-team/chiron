package demo

import (
	"fmt"
	"strconv"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/internal/store"
)

// ---- 요즘 변화 · 예시 슬랙 글 ----

// The example mode collects nothing: Slack import stays off. The 요즘 변화 and
// 이번 주 Slack lines still need posts, so minsu and yuna get made-up posts in
// an example workspace (example-team.slack.com) stored the way a collector
// upload is, and the day counts are made from those posts (RefreshActivity) —
// the same posts then show in 활동 and are counted by 1:1 준비. Their Slack is
// marked as read for the example (MarkExampleSlack). minsu has nine weeks —
// fewer, shorter, plainer, slower posts this week and late nights; yuna has
// three weeks, as usual except one weekend day. The others have no Slack ID
// and no posts, so their pages show no 요즘 변화 section.

const (
	demoSlackHost = "https://example-team.slack.com/archives/"
	// demoSlackDays is how far back the example pull reads (9 weeks: 비교 8주 + 이번 주).
	demoSlackDays = 63
)

// slackIDs are the members' example Slack user IDs.
var slackIDs = map[string]string{"minsu": "U0DEMO0001", "yuna": "U0DEMO0004"}

// slackChannel is one member's example channel (name as the collector stores it, without '#').
var slackChannel = map[string][2]string{"minsu": {"backend", "C0DEMOBE01"}, "yuna": {"support", "C0DEMOCX01"}}

// slackTexts: plain (about 70 characters), expressive (with '!') and short
// (this week, about 30) posts. No names, no feelings — work talk only.
type slackTexts struct{ plain, expressive, short []string }

func slackTextsFor(lang string) map[string]slackTexts {
	if lang == i18n.KO {
		return map[string]slackTexts{
			"minsu": {
				plain: []string{"결제 재시도 간격을 바꾼 PR 올렸어요. 롤백 방법은 설명에 같이 적어 두었습니다.", "정산 배치 설계 문서 초안 공유합니다. 질문은 문서 댓글로 남겨 주세요.",
					"주문 목록 쿼리에 색인 추가했고, 배포 뒤 응답 시간 그래프를 같이 보겠습니다.", "알림 배치 작업을 둘로 나누는 안을 정리했어요. 오후에 리뷰 부탁드립니다."},
				expressive: []string{"스테이징에서 결제 재시도 테스트 전부 통과했어요! 오늘 배포 진행하겠습니다.", "쿠폰 중복 적용 원인 찾았습니다! 수정 PR 곧 올릴게요.",
					"정산 배치 첫 실행 성공했어요! 결과 숫자 맞춰 보는 중입니다."},
				short: []string{"확인했습니다.", "네, 볼게요.", "PR 올렸어요.", "내일 볼게요.", "넵."},
			},
			"yuna": {
				plain:      []string{"환불 문의 세 건 답변 완료했어요. 같은 질문이 늘면 가이드에 넣겠습니다.", "배송 지연 문의는 오늘 오전까지 모두 답했고, 남은 건 두 건입니다."},
				expressive: []string{"새 답변 예시 덕분에 응대 시간이 줄었어요! 공유해 주셔서 고맙습니다.", "오늘 들어온 문의 모두 답변 끝냈어요! 내일 아침에 다시 확인할게요."},
				short:      []string{"주말 문의 두 건 답변해 두었어요."},
			},
		}
	}
	return map[string]slackTexts{
		"minsu": {
			plain: []string{"Opened the PR for the payment retry interval; the rollback steps are in the description.", "Sharing the first draft of the settlement batch design doc. Questions go in doc comments.",
				"Added an index to the order list query; I'll watch the response time graph after deploy.", "Wrote up how to split the notification batch job in two. Review this afternoon, please."},
			expressive: []string{"All payment retry tests pass on staging! Deploying it later today.", "Found why the coupon was applied twice! Fix PR coming up shortly.",
				"First settlement batch run went through! Checking the totals now."},
			short: []string{"Checked.", "OK, will look.", "PR is up.", "Will look tomorrow.", "OK."},
		},
		"yuna": {
			plain:      []string{"Answered three refund questions. If the same one keeps coming, I'll add it to the guide.", "All delivery delay questions are answered as of this morning; two are left open."},
			expressive: []string{"The new sample answers cut our reply time! Thanks for sharing them.", "Every question from today is answered! I'll check again tomorrow morning."},
			short:      []string{"Answered two weekend questions."},
		},
	}
}

// demoPost is one made-up post: Seoul time of day, which text, and the thread wait (0 = not a reply).
type demoPost struct {
	at    time.Time
	text  string
	reply time.Duration
}

func (s *seeder) lately() error {
	today := s.now.In(signals.ActivityZone)
	day0 := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, signals.ActivityZone)
	at := func(n, h, m int) time.Time { return day0.AddDate(0, 0, n).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	weekday := func(n int) bool {
		wd := day0.AddDate(0, 0, n).Weekday()
		return wd != time.Saturday && wd != time.Sunday
	}
	texts := slackTextsFor(i18n.Lang())
	posts := map[string][]demoPost{}
	pick := func(list []string, i int) string { return list[i%len(list)] }
	mt := texts["minsu"]
	for n := -62; n <= 0; n++ {
		if !weekday(n) {
			continue
		}
		i := n + 62
		if n < -6 { // 평소: 하루 글 3개(하나는 느낌표), 하나는 15분 만의 스레드 답
			posts["minsu"] = append(posts["minsu"], demoPost{at: at(n, 10, 20), text: pick(mt.plain, i)},
				demoPost{at: at(n, 14, 5), text: pick(mt.expressive, i)},
				demoPost{at: at(n, 16, 40), text: pick(mt.plain, i+1), reply: 15 * time.Minute})
		} else { // 이번 주: 하루 하나, 짧고, 밤늦게, 40분 만의 답
			posts["minsu"] = append(posts["minsu"], demoPost{at: at(n, 23, 10), text: pick(mt.short, i), reply: 40 * time.Minute})
		}
	}
	yt := texts["yuna"]
	for n := -20; n <= 0; n++ {
		switch {
		case weekday(n):
			posts["yuna"] = append(posts["yuna"], demoPost{at: at(n, 10, 0), text: pick(yt.plain, n+20)}, demoPost{at: at(n, 15, 0), text: pick(yt.expressive, n+20)})
		case n >= -6 && day0.AddDate(0, 0, n).Weekday() == time.Saturday: // 이번 주 토요일 하루
			posts["yuna"] = append(posts["yuna"], demoPost{at: at(n, 11, 0), text: yt.short[0]})
		}
	}
	runID := "demo-" + s.now.Format("20060102")
	for _, key := range []string{"minsu", "yuna"} {
		if err := s.slackPosts(runID, key, posts[key]); err != nil {
			return err
		}
	}
	if err := s.st.MarkExampleSlack(s.ctx); err != nil {
		return fmt.Errorf("demo: example slack: %w", err)
	}
	if err := s.st.RefreshActivity(s.ctx, ""); err != nil {
		return fmt.Errorf("demo: lately: %w", err)
	}
	return nil
}

// slackPosts stores one member's example posts as one collector pull (extraction
// "none": no candidates were made from them — the example mode sends nothing).
func (s *seeder) slackPosts(runID, key string, posts []demoPost) error {
	m := s.ids[key]
	if m == nil {
		return fmt.Errorf("demo: slack: no member %s", key)
	}
	if _, err := s.st.UpdateMember(s.ctx, m.id, store.MemberPatch{SlackName: ptr(slackIDs[key])}); err != nil {
		return fmt.Errorf("demo: slack id %s: %w", key, err)
	}
	pull, err := s.st.StartSlackPull(s.ctx, store.NewSlackPull{RunID: runID, MemberID: m.id, Trigger: store.TriggerCollector, Days: demoSlackDays})
	if err != nil {
		return fmt.Errorf("demo: slack pull %s: %w", key, err)
	}
	ch := slackChannel[key]
	msgs := make([]store.SlackMessage, 0, len(posts))
	for _, p := range posts {
		ts := slackTS(p.at)
		link := demoSlackHost + ch[1] + "/p" + ts[:10] + ts[11:]
		if p.reply > 0 {
			link += "?thread_ts=" + slackTS(p.at.Add(-p.reply)) + "&cid=" + ch[1]
		}
		text := p.text
		msgs = append(msgs, store.SlackMessage{Channel: ch[0], ChannelID: ch[1], TS: ts, Permalink: link, Text: &text, PostedAt: p.at.UTC().Format(store.TimeLayout)})
	}
	fresh, err := s.st.SaveSlackMessages(s.ctx, pull, m.id, msgs)
	if err != nil {
		return fmt.Errorf("demo: slack posts %s: %w", key, err)
	}
	if err := s.st.FinishSlackPull(s.ctx, pull, store.SlackPullResult{Fetched: len(msgs), New: len(fresh)}); err != nil {
		return fmt.Errorf("demo: finish slack pull %s: %w", key, err)
	}
	return s.st.SetSlackPullExtraction(s.ctx, pull, store.ExtractionNone, nil)
}

// slackTS is a Slack message ts ("1764500000.000100") of t.
func slackTS(t time.Time) string {
	return strconv.FormatInt(t.Unix(), 10) + ".000100"
}
