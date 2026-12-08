package store

import (
	"context"
	"testing"
	"time"
)

// 코드 호스트 목록(031): 요청 → 수집기 대상 → 올림 → 화면 목록, 하루 지나면 다시 읽기.

func TestCodeHostCatalog(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if _, err := st.SaveCodeHostCatalog(ctx, CatalogUpload{Kind: HostGitLab}); invalidKey(err) != "activity.catalog_not_asked" {
		t.Fatalf("요청 없이 올림 %v", err)
	}
	if _, err := st.RequestCodeHostCatalog(ctx, "svn", ""); invalidKey(err) != "activity.bad_host" {
		t.Fatalf("모르는 종류 %v", err)
	}
	if _, err := st.RequestCodeHostCatalog(ctx, HostGitLab, "git lab"); invalidKey(err) != "activity.bad_host" {
		t.Fatalf("잘못된 주소 %v", err)
	}
	asked, err := st.RequestCodeHostCatalog(ctx, HostGitLab, "https://GitLab.com/")
	if err != nil || asked.Host != "" || asked.SyncedAt != nil || asked.RequestedAt == "" {
		t.Fatalf("요청 %+v %v", asked, err)
	}
	// 꺼진 호스트도 요청하면 수집기 대상(범위가 없으니 owners 는 비어 있다).
	tg, err := st.ActivityTargets(ctx, true)
	if err != nil || tg.Empty() || len(tg.Catalog) != 1 || tg.Catalog[0].Kind != HostGitLab || len(tg.Catalog[0].Owners) != 0 {
		t.Fatalf("대상 %+v %v", tg.Catalog, err)
	}

	rec, err := st.SaveCodeHostCatalog(ctx, CatalogUpload{Kind: HostGitLab, Host: "gitlab.com",
		Owners:   []CatalogOwner{{Path: "Grp", Name: "Group\n One"}, {Path: "grp/sub"}, {Path: "bad//x"}},
		Repos:    []CatalogRepo{{Path: "grp/sub/api"}, {Path: "grp/sub/api"}, {Path: "solo"}},
		Accounts: []CatalogAccount{{ID: "Jieun.Kim", Name: "김지은"}, {ID: "bad user"}},
	})
	if err != nil || rec != (CatalogReceipt{Owners: 2, Repos: 1, Accounts: 1, Dropped: 3}) {
		t.Fatalf("올림 %+v %v", rec, err)
	}
	view, err := st.CodeHostCatalog(ctx)
	if err != nil || len(view.Hosts) != 1 {
		t.Fatalf("목록 %+v %v", view, err)
	}
	h := view.Hosts[0]
	if h.SyncedAt == nil || h.Error != nil || len(h.Owners) != 2 || h.Owners[0] != (CatalogOwner{Path: "grp", Name: "Group One"}) ||
		len(h.Repos) != 1 || h.Repos[0] != "grp/sub/api" || len(h.Accounts) != 1 || h.Accounts[0].ID != "jieun.kim" || h.Accounts[0].Name != "김지은" {
		t.Fatalf("호스트 %+v", h)
	}
	if tg, _ := st.ActivityTargets(ctx, true); len(tg.Catalog) != 0 {
		t.Fatalf("읽은 뒤에는 대상 아님 %+v", tg.Catalog)
	}

	// 실패는 이전 목록을 두고 오류만 남긴다. Bitbucket 계정 ID 는 대소문자 그대로.
	if _, err := st.RequestCodeHostCatalog(ctx, HostGitLab, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveCodeHostCatalog(ctx, CatalogUpload{Kind: HostGitLab, Error: "gitlab_auth"}); err != nil {
		t.Fatal(err)
	}
	view, _ = st.CodeHostCatalog(ctx)
	if h := view.Hosts[0]; h.Error == nil || *h.Error != "gitlab_auth" || len(h.Repos) != 1 {
		t.Fatalf("실패 %+v", h)
	}
	if _, err := st.RequestCodeHostCatalog(ctx, HostBitbucket, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveCodeHostCatalog(ctx, CatalogUpload{Kind: HostBitbucket, Error: "something_new",
		Accounts: []CatalogAccount{{ID: "{AbC}"}}}); err != nil {
		t.Fatal(err)
	}
	view, _ = st.CodeHostCatalog(ctx)
	if h := view.Hosts[0]; h.Kind != HostBitbucket || h.Error == nil || *h.Error != "collector_error" {
		t.Fatalf("모르는 오류 코드 %+v", h)
	}
	if _, err := st.RequestCodeHostCatalog(ctx, HostBitbucket, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveCodeHostCatalog(ctx, CatalogUpload{Kind: HostBitbucket, Accounts: []CatalogAccount{{ID: "{AbC}", Login: "abc"}}, Truncated: true}); err != nil {
		t.Fatal(err)
	}
	view, _ = st.CodeHostCatalog(ctx)
	if h := view.Hosts[0]; h.Accounts[0].ID != "{AbC}" || h.Accounts[0].Login != "abc" || !h.Truncated {
		t.Fatalf("Bitbucket %+v", h)
	}
	if _, err := st.SaveCodeHostCatalog(ctx, CatalogUpload{Kind: HostBitbucket, Repos: make([]CatalogRepo, CatalogMaxRepos+1)}); invalidKey(err) != "activity.catalog_too_large" {
		t.Fatalf("한도 %v", err)
	}
}

func TestCodeHostCatalogRefresh(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setCodeHosts(t, st, ActivitySettings{GitHubScope: []string{"acme", "solo/tool"}, GitLabScope: []string{"grp/sub"}})
	for _, k := range []string{HostGitHub, HostGitLab} {
		if _, err := st.RequestCodeHostCatalog(ctx, k, ""); err != nil {
			t.Fatal(err)
		}
	}
	tg, _ := st.ActivityTargets(ctx, true)
	if len(tg.Catalog) != 2 || tg.Catalog[0].Kind != HostGitHub || len(tg.Catalog[0].Owners) != 2 || tg.Catalog[0].Owners[1] != "solo" ||
		tg.Catalog[1].Owners[0] != "grp" {
		t.Fatalf("범위 owner %+v", tg.Catalog)
	}
	for _, k := range []string{HostGitHub, HostGitLab} {
		if _, err := st.SaveCodeHostCatalog(ctx, CatalogUpload{Kind: k}); err != nil {
			t.Fatal(err)
		}
	}
	// 하루가 지나면 켜진 호스트만 다시 읽는다(GitLab 을 끄면 그 목록은 다시 읽지 않는다).
	setCodeHosts(t, st, ActivitySettings{GitHubScope: []string{"acme"}})
	st.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	tg, _ = st.ActivityTargets(ctx, true)
	if len(tg.Catalog) != 1 || tg.Catalog[0].Kind != HostGitHub {
		t.Fatalf("하루 뒤 %+v", tg.Catalog)
	}
}
