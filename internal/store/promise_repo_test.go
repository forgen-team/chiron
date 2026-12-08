package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// 약속 PR 키 'owner/repo#N' — 같은 팀원이 저장소 둘에 같은 번호 PR 을 가질 때.

func openedPR(t *testing.T, st *SQLiteStore, memberID, repo, key, state, at string) {
	t.Helper()
	if _, err := st.ReceiveActivity(context.Background(), ActivityUpload{MemberID: memberID, Source: LinkGitHub, Events: []ActivityIncoming{{
		ExtID: repo + key + ":pr_opened:" + at, Kind: "pr_opened", Key: key, Title: "PR", State: state, Place: repo, At: at,
		URL: "https://github.com/" + repo + "/pull/" + key[1:],
	}}}); err != nil {
		t.Fatal(err)
	}
}

func wantInvalid(t *testing.T, err error, key string) {
	t.Helper()
	if invalidKey(err) != key {
		t.Fatalf("want %s, got %v", key, err)
	}
}

func TestResolvePRKey(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"acme-pay"}}); err != nil {
		t.Fatal(err)
	}
	none, one, two := newMember(t, st, "지은", 30), newMember(t, st, "민수", 30), newMember(t, st, "서연", 30)
	openedPR(t, st, one.ID, "acme-pay/api", "#3", "open", "2026-11-20T01:00:00Z")
	openedPR(t, st, two.ID, "acme-pay/api", "#3", "open", "2026-11-20T01:00:00Z")
	openedPR(t, st, two.ID, "acme-pay/web", "#4", "open", "2026-11-20T01:00:00Z")

	// 저장소를 모르는 팀원(조직째 범위·PR 없음): '#N' 그대로 — 어느 저장소의 #N 에나 맞는다.
	if p := addLinked(t, st, none.ID, LinkGitHub, "#12"); p.Link.Key != "#12" {
		t.Fatalf("저장소 없음 → '#12' 그대로 %+v", p.Link)
	}
	// 하나뿐이면 채운다.
	if p := addLinked(t, st, one.ID, LinkGitHub, "#12"); p.Link.Key != "acme-pay/api#12" {
		t.Fatalf("저장소 하나 → 채움 %+v", p.Link)
	}
	// 여럿이면 고르게 한다.
	_, err := st.AddPromise(ctx, two.ID, NewPromise{Owner: PromiseMember, Text: "약속", LinkSource: LinkGitHub, LinkKey: "#12"})
	wantInvalid(t, err, "promise.pick_repo")
	// 저장소를 적었으면 그대로(그 팀원이 아직 PR 을 안 올린 저장소여도).
	if p := addLinked(t, st, two.ID, LinkGitHub, "acme-pay/infra#12"); p.Link.Key != "acme-pay/infra#12" {
		t.Fatalf("저장소 적음 → 그대로 %+v", p.Link)
	}
	// 고칠 때도 같은 규칙.
	p := addLinked(t, st, two.ID, LinkJira, "PAY-1")
	if _, err := st.UpdatePromise(ctx, p.ID, PromisePatch{LinkSource: new(LinkGitHub), LinkKey: new("#9")}); err == nil {
		t.Fatal("고칠 때도 저장소 여럿이면 거절")
	} else {
		wantInvalid(t, err, "promise.pick_repo")
	}
	got, err := st.UpdatePromise(ctx, addLinked(t, st, one.ID, LinkJira, "PAY-2").ID, PromisePatch{LinkSource: new(LinkGitHub), LinkKey: new("#9")})
	if err != nil || got.Link.Key != "acme-pay/api#9" {
		t.Fatalf("고칠 때 저장소 하나 → 채움 %+v %v", got.Link, err)
	}

	repos, err := st.PromiseRepos(ctx, two.ID)
	if err != nil || !slices.Equal(repos, []string{"acme-pay/api", "acme-pay/web"}) {
		t.Fatalf("repos %v %v", repos, err)
	}
	if _, err := st.PromiseRepos(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("없는 팀원 %v", err)
	}
}

// 읽는 범위가 저장소로만 적혀 있으면 그 저장소들도 후보 — PR 이 아직 없는 팀원도 고를 수 있다.
func TestPromiseReposFromRepoScope(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"acme-pay/web", "acme-pay/api"}}); err != nil {
		t.Fatal(err)
	}
	m := newMember(t, st, "지은", 30)
	repos, err := st.PromiseRepos(ctx, m.ID)
	if err != nil || !slices.Equal(repos, []string{"acme-pay/api", "acme-pay/web"}) {
		t.Fatalf("repos %v %v", repos, err)
	}
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"acme-pay/web"}}); err != nil {
		t.Fatal(err)
	}
	if p := addLinked(t, st, m.ID, LinkGitHub, "#5"); p.Link.Key != "acme-pay/web#5" {
		t.Fatalf("범위 저장소 하나 → 채움 %+v", p.Link)
	}
}

// 같은 팀원·같은 번호, 다른 저장소: 머지된 저장소의 약속만 움직인다. 예전 '#N' 키는 어느 저장소의 #N 에나 맞는다.
func TestLinkStatesMatchRepo(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"acme-pay"}}); err != nil {
		t.Fatal(err)
	}
	m := newMember(t, st, "민수", 30)
	api := addLinked(t, st, m.ID, LinkGitHub, "acme-pay/api#12")
	web := addLinked(t, st, m.ID, LinkGitHub, "acme-pay/web#12")
	legacy := addLinked(t, st, m.ID, LinkGitHub, "#12") // 저장소를 모를 때 만든 키(예전 키와 같다)
	if legacy.Link.Key != "#12" {
		t.Fatalf("PR 활동이 없어 '#12' 그대로여야 %+v", legacy.Link)
	}

	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: LinkGitHub, Events: []ActivityIncoming{{
		ExtID: "acme-pay/web#12:pr_merged", Kind: "pr_merged", Key: "#12", Title: "PR", State: "merged", Place: "acme-pay/web",
		At: "2026-11-22T01:00:00Z", URL: "https://github.com/acme-pay/web/pull/12",
	}}}); err != nil {
		t.Fatal(err)
	}
	if got := promiseNow(t, st, web.ID); got.State != PromiseStateCandidate || *got.Link.State != "merged" {
		t.Fatalf("web#12 머지 → 후보 %+v", got)
	}
	if got := promiseNow(t, st, api.ID); got.Link.State != nil || got.State != PromiseStateOpen {
		t.Fatalf("api#12 는 그대로여야 %+v", got)
	}
	if got := promiseNow(t, st, legacy.ID); got.State != PromiseStateCandidate {
		t.Fatalf("예전 '#12' 는 어느 저장소의 #12 에나 맞는다 %+v", got)
	}
}

func TestSplitPRKey(t *testing.T) {
	for key, want := range map[string][2]string{"acme/api#12": {"acme/api", "#12"}, "#12": {"", "#12"}, "PAY-1": {"", "PAY-1"}} {
		if r, n := SplitPRKey(key); r != want[0] || n != want[1] {
			t.Errorf("%q → %q %q", key, r, n)
		}
	}
}
