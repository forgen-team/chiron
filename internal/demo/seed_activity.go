package demo

import (
	"fmt"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// ---- GitHub·Jira 활동(024) ----

// The example mode reads nothing, so the activity tab shows a few made-up
// GitHub and Jira lines of minsu, seoyeon and jihoon on example-only places
// (example-team on GitHub, example.atlassian.net on Jira).
//
// jihoon's PR is the one his promise follows ('첫 PR 머지하기' → 완료 후보, N3):
// opened four days ago and merged two days ago — 48 hours apart, so at least one
// of the two lands on a weekday column of 지난 4주 whatever day the demo starts.
const (
	demoScope = "example-team"
	demoSite  = "example.atlassian.net"
	demoJira  = "APP"
	// demoFirstPR: jihoon's first PR, the link of his promise (seed_promises.go).
	demoFirstPR = "#2238"
)

type actSpec struct {
	member, src, kind, key, title, state, place string
	hoursAgo                                    int
}

func activitySpecs(lang string) []actSpec {
	t := func(ko, en string) string {
		if lang == "ko" {
			return ko
		}
		return en
	}
	repo := demoScope + "/api"
	web := demoScope + "/web"
	return []actSpec{
		{"minsu", "g", "pr_opened", "#412", t("결제 재시도 간격 조정", "Tune the payment retry interval"), "open", repo, 5},
		{"minsu", "g", "review", "#409", t("로그인 세션 만료 처리", "Handle expired login sessions"), "merged", repo, 26},
		{"minsu", "g", "pr_merged", "#398", t("주문 목록 쿼리 색인 추가", "Index the order list query"), "merged", repo, 74},
		{"minsu", "g", "review_requested", "#415", t("알림 배치 작업 분리", "Split the notification batch job"), "open", repo, 2},
		{"minsu", "j", "status", "APP-231", t("결제 실패 알림 지연", "Payment failure alerts arrive late"), t("진행 중", "In Progress"), demoJira, 20},
		{"minsu", "j", "assigned", "APP-240", t("주문 내보내기 시간 초과", "Order export times out"), t("할 일", "To Do"), demoJira, 50},
		{"seoyeon", "g", "pr_opened", "#87", t("설정 화면 접근성 손질", "Accessibility pass on settings"), "open", web, 8},
		{"seoyeon", "g", "pr_merged", "#81", t("목록 빈 상태 문구 정리", "Tidy empty-state copy on lists"), "merged", web, 96},
		{"jihoon", "g", "pr_opened", demoFirstPR, t("빈 화면 그림 새로 넣기", "Swap in the new empty-state illustrations"), "merged", web, 98},
		{"jihoon", "g", "pr_merged", demoFirstPR, t("빈 화면 그림 새로 넣기", "Swap in the new empty-state illustrations"), "merged", web, 50},
	}
}

func (s *seeder) activity() error {
	if _, err := s.st.SetActivitySettings(s.ctx, store.ActivitySettings{GitHubScope: []string{demoScope}, JiraSite: demoSite, JiraProjects: []string{demoJira}}); err != nil {
		return fmt.Errorf("demo: activity settings: %w", err)
	}
	accounts := map[string]store.MemberPatch{
		"minsu":   {GitHubLogin: ptr("minsu-k"), JiraAccount: ptr("5b10ac8d82e05b22cc7d4ef5")},
		"seoyeon": {GitHubLogin: ptr("seoyeon-l")},
		"jihoon":  {GitHubLogin: ptr("jihoon-p")},
	}
	for key, patch := range accounts {
		if _, err := s.st.UpdateMember(s.ctx, s.ids[key].id, patch); err != nil {
			return fmt.Errorf("demo: activity account %s: %w", key, err)
		}
	}
	ups := map[string]*store.ActivityUpload{}
	for _, a := range activitySpecs(i18n.Lang()) {
		k := a.member + a.src
		if ups[k] == nil {
			ups[k] = &store.ActivityUpload{MemberID: s.ids[a.member].id, Source: a.src, Events: []store.ActivityIncoming{}}
		}
		url := "https://" + demoSite + "/browse/" + a.key
		if a.src == "g" {
			url = "https://github.com/" + a.place + "/pull/" + a.key[1:]
		}
		ups[k].Events = append(ups[k].Events, store.ActivityIncoming{ExtID: a.place + a.key + ":" + a.kind, Kind: a.kind, Key: a.key, Title: a.title,
			State: a.state, Place: a.place, At: s.now.Add(-time.Duration(a.hoursAgo) * time.Hour).Format(time.RFC3339), URL: url})
	}
	for k, up := range ups {
		rec, err := s.st.ReceiveActivity(s.ctx, *up)
		if err != nil || rec.Dropped > 0 {
			return fmt.Errorf("demo: activity %s: kept %d dropped %d: %v", k, rec.Kept, rec.Dropped, err)
		}
	}
	return nil
}
