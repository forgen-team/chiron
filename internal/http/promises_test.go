package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 약속 API: 추가(링크 키 읽기) → 목록 → 완료 → 넘김 → 지움, 잘못된 값 400, 없는 것 404.
func TestPromisesAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Promises: &PromiseDependencies{Store: st}})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	base := "/v1/members/" + m["id"].(string) + "/promises"

	rec, p := call(t, h, http.MethodPost, base, `{"owner":"member","text":"  런북 쓰기 ","dueOn":"2099-12-04","linkKey":"pay-415"}`)
	if rec.Code != http.StatusCreated || p["text"] != "런북 쓰기" || p["state"] != "open" || p["link"].(map[string]any)["key"] != "PAY-415" || p["link"].(map[string]any)["source"] != "j" {
		t.Fatalf("create %d %v", rec.Code, p)
	}
	id := p["id"].(string)
	if rec, p = call(t, h, http.MethodPost, base, `{"owner":"lead","text":"리뷰 짝 정해 주기","linkKey":"2231"}`); rec.Code != http.StatusCreated || p["link"].(map[string]any)["key"] != "#2231" || p["dueOn"] != nil {
		t.Fatalf("create lead %d %v", rec.Code, p)
	}
	for body, key := range map[string]string{
		`{"owner":"member","text":""}`:                        "field.required",
		`{"owner":"member","text":"x","linkKey":"not a key"}`: "promise.bad_link",
		`{"owner":"member","text":"x","dueOn":"12/4"}`:        "field.bad_date",
		`{"owner":"them","text":"x"}`:                         "promise.bad_owner",
	} {
		if rec, e := call(t, h, http.MethodPost, base, body); rec.Code != http.StatusBadRequest || first(errKey(e)) != key {
			t.Errorf("%s → %d %v, want %s", body, rec.Code, e, key)
		}
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/members/nope/promises", `{"owner":"lead","text":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown member %d", rec.Code)
	}

	rec, l := call(t, h, http.MethodGet, base, "")
	if rec.Code != http.StatusOK || len(l["promises"].([]any)) != 2 {
		t.Fatalf("list %d %v", rec.Code, l)
	}
	if rec, l = call(t, h, http.MethodGet, "/v1/promises", ""); rec.Code != http.StatusOK || len(l["promises"].([]any)) != 2 || l["promises"].([]any)[0].(map[string]any)["memberName"] != "지은" {
		t.Fatalf("all %d %v", rec.Code, l)
	}
	if rec, p = call(t, h, http.MethodPatch, "/v1/promises/"+id, `{"status":"done"}`); rec.Code != http.StatusOK || p["state"] != "done" || p["doneAt"] == nil {
		t.Fatalf("done %d %v", rec.Code, p)
	}
	if rec, e := call(t, h, http.MethodPatch, "/v1/promises/"+id, `{"status":"late"}`); rec.Code != http.StatusBadRequest || first(errKey(e)) != "promise.bad_status" {
		t.Fatalf("bad status %d %v", rec.Code, e)
	}
	if rec, p = call(t, h, http.MethodPost, "/v1/promises/"+id+"/carry", ""); rec.Code != http.StatusOK || p["carriedAt"] == nil {
		t.Fatalf("carry %d %v", rec.Code, p)
	}
	if rec, _ := call(t, h, http.MethodDelete, "/v1/promises/"+id, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete %d", rec.Code)
	}
	if rec, e := call(t, h, http.MethodPatch, "/v1/promises/"+id, `{"status":"done"}`); rec.Code != http.StatusNotFound || first(errKey(e)) != "promise.not_found" {
		t.Fatalf("gone %d %v", rec.Code, e)
	}
}

func first(key string, _ map[string]any) string { return key }

// PR 키: 'owner/repo#N'·PR 주소를 읽고, '#N' 은 그 팀원의 저장소가 하나면 채우고 여럿이면 400 promise.pick_repo.
func TestPromiseRepoKeys(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Promises: &PromiseDependencies{Store: st}})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"민수","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id + "/promises"
	key := func(body string) string {
		t.Helper()
		rec, p := call(t, h, http.MethodPost, base, body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s → %d %v", body, rec.Code, p)
		}
		return p["link"].(map[string]any)["key"].(string)
	}
	for in, want := range map[string]string{
		"Acme-Pay/API#12": "acme-pay/api#12",
		"https://github.com/Acme-Pay/web/pull/7/files": "acme-pay/web#7",
		"github.com/acme-pay/web/pull/8":               "acme-pay/web#8",
		"#5":                                           "#5", // 저장소를 아직 모르면 그대로
	} {
		if got := key(`{"owner":"member","text":"x","linkKey":"` + in + `"}`); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
	for _, bad := range []string{"acme/../x#1", "https://gitlab.com/a/b/pull/1", "acme/api#"} {
		if rec, e := call(t, h, http.MethodPost, base, `{"owner":"member","text":"x","linkKey":"`+bad+`"}`); rec.Code != http.StatusBadRequest || first(errKey(e)) != "promise.bad_link" {
			t.Errorf("%s → %d %v", bad, rec.Code, e)
		}
	}

	if _, err := st.SetActivitySettings(ctx, store.ActivitySettings{GitHubScope: []string{"acme-pay"}}); err != nil {
		t.Fatal(err)
	}
	pr := func(repo string) {
		t.Helper()
		if _, err := st.ReceiveActivity(ctx, store.ActivityUpload{MemberID: id, Source: store.LinkGitHub, Events: []store.ActivityIncoming{{
			ExtID: repo + "#1", Kind: "pr_opened", Key: "#1", Title: "PR", State: "open", Place: repo, At: "2026-11-20T01:00:00Z", URL: "https://github.com/" + repo + "/pull/1",
		}}}); err != nil {
			t.Fatal(err)
		}
	}
	pr("acme-pay/api")
	if got := key(`{"owner":"member","text":"x","linkKey":"#9"}`); got != "acme-pay/api#9" {
		t.Fatalf("저장소 하나 → 채움 %s", got)
	}
	pr("acme-pay/web")
	rec, r := call(t, h, http.MethodGet, "/v1/members/"+id+"/promise-repos", "")
	if rec.Code != http.StatusOK || len(r["repos"].([]any)) != 2 || r["repos"].([]any)[1] != "acme-pay/web" {
		t.Fatalf("repos %d %v", rec.Code, r)
	}
	if rec, e := call(t, h, http.MethodPost, base, `{"owner":"member","text":"x","linkKey":"9"}`); rec.Code != http.StatusBadRequest || first(errKey(e)) != "promise.pick_repo" {
		t.Fatalf("저장소 여럿 → pick_repo %d %v", rec.Code, e)
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/members/nope/promise-repos", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("없는 팀원 %d", rec.Code)
	}
}
