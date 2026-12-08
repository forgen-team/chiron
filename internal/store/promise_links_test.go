package store

import (
	"context"
	"testing"
)

// 수집기 활동 → 약속 따라가기. testNow = 2026-11-25.

func addLinked(t *testing.T, st *SQLiteStore, memberID, source, key string) Promise {
	t.Helper()
	p, err := st.AddPromise(context.Background(), memberID, NewPromise{Owner: PromiseMember, Text: "약속 " + key, LinkSource: source, LinkKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func promiseNow(t *testing.T, st *SQLiteStore, id string) Promise {
	t.Helper()
	p, err := st.GetPromise(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// PR 번호는 저장소마다 겹친다: 다른 팀원의 #12 가 머지돼도 이 팀원의 "#12" 는 그대로.
func TestApplyLinkStatesOnlyThatMember(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a, b := newMember(t, st, "지은", 30), newMember(t, st, "민수", 30)
	pa, pb := addLinked(t, st, a.ID, LinkGitHub, "#12"), addLinked(t, st, b.ID, LinkGitHub, "#12")

	n, err := st.ApplyLinkStates(ctx, []LinkUpdate{{MemberID: b.ID, Source: LinkGitHub, Key: "#12", State: "merged"}})
	if err != nil || n != 1 {
		t.Fatalf("apply %d %v", n, err)
	}
	if got := promiseNow(t, st, pb.ID); got.State != PromiseStateCandidate {
		t.Fatalf("민수 #12 → 후보 %+v", got)
	}
	if got := promiseNow(t, st, pa.ID); got.State != PromiseStateOpen || got.Link.State != nil {
		t.Fatalf("지은 #12 는 그대로여야 %+v", got)
	}
	if _, err := st.ApplyLinkStates(ctx, []LinkUpdate{{Source: LinkGitHub, Key: "#12", State: "merged"}}); err == nil {
		t.Fatal("팀원 없는 갱신은 거절")
	}
}

// 받은 활동이 약속을 움직인다: 본인 PR 만(리뷰한 남의 PR 은 아님), Jira 는 상태 분류로, 같은 키는 가장 늦은 줄.
func TestReceiveActivityFollowsPromises(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setActivity(t, st)
	a, b := newMember(t, st, "지은", 30), newMember(t, st, "민수", 30)
	own := addLinked(t, st, a.ID, LinkGitHub, "#7")
	reviewed := addLinked(t, st, a.ID, LinkGitHub, "#3")
	other := addLinked(t, st, b.ID, LinkGitHub, "#7")
	started := addLinked(t, st, a.ID, LinkJira, "PAY-4")
	unknown := addLinked(t, st, a.ID, LinkJira, "PAY-5")

	pr := func(kind, key, state, at string) ActivityIncoming {
		return ActivityIncoming{ExtID: "acme-pay/api" + key + ":" + kind, Kind: kind, Key: key, Title: "PR", State: state, Place: "acme-pay/api", At: at,
			URL: "https://github.com/acme-pay/api/pull/" + key[1:]}
	}
	// 머지 줄이 앞에 와도 열림(더 이른 시각)이 덮지 않는다.
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: a.ID, Source: LinkGitHub, Events: []ActivityIncoming{
		pr("pr_merged", "#7", "merged", "2026-11-21T01:00:00Z"),
		pr("pr_opened", "#7", "merged", "2026-11-20T01:00:00Z"),
		pr("review", "#3", "merged", "2026-11-22T01:00:00Z"),
	}}); err != nil {
		t.Fatal(err)
	}
	if got := promiseNow(t, st, own.ID); got.State != PromiseStateCandidate || *got.Link.State != "merged" {
		t.Fatalf("본인 PR 머지 → 후보 %+v", got)
	}
	if got := promiseNow(t, st, reviewed.ID); got.Link.State != nil || got.State != PromiseStateOpen {
		t.Fatalf("리뷰한 PR 은 따라가지 않음 %+v", got)
	}
	if got := promiseNow(t, st, other.ID); got.Link.State != nil {
		t.Fatalf("다른 팀원의 #7 은 그대로 %+v", got)
	}

	issue := func(kind, key, category, at string) ActivityIncoming {
		return ActivityIncoming{ExtID: key + ":" + kind + ":" + at, Kind: kind, Key: key, Title: "이슈", State: "진행 중", Category: category, Place: "PAY", At: at,
			URL: "https://team.atlassian.net/browse/" + key}
	}
	jira := func(events ...ActivityIncoming) {
		t.Helper()
		if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: a.ID, Source: LinkJira, Events: events}); err != nil {
			t.Fatal(err)
		}
	}
	jira(issue("status", "PAY-4", "wip", "2026-11-22T01:00:00Z"), issue("status", "PAY-5", "", "2026-11-22T01:00:00Z"))
	if got := promiseNow(t, st, started.ID); got.Status != PromiseDoing || *got.Link.State != "wip" || got.State != PromiseStateOpen {
		t.Fatalf("Jira 진행 중(분류 wip) → doing %+v", got)
	}
	if got := promiseNow(t, st, unknown.ID); got.Link.State != nil || got.Status != PromiseTodo {
		t.Fatalf("분류 없는 줄(이전 수집기)은 따라가지 않음 %+v", got)
	}
	jira(issue("status", "PAY-4", "done", "2026-11-24T01:00:00Z"))
	got := promiseNow(t, st, started.ID)
	if got.State != PromiseStateCandidate || *got.Link.State != "done" || *got.Link.PrevState != "wip" {
		t.Fatalf("Jira 완료(분류 done) → 후보 %+v", got)
	}
}

func TestJiraCategories(t *testing.T) {
	for key, want := range map[string]string{"new": "todo", "indeterminate": "wip", "done": "done", "undefined": "", "": ""} {
		if got := JiraCategories[key]; got != want {
			t.Errorf("%q → %q, want %q", key, got, want)
		}
	}
}
