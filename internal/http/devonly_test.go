package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// errKey is the message key of an error envelope, with its params.
func errKey(body map[string]any) (string, map[string]any) {
	e, _ := body["error"].(map[string]any)
	key, _ := e["key"].(string)
	params, _ := e["params"].(map[string]any)
	return key, params
}

// 직군 값 검증: 다섯 값과 미정("")만, 나머지 400.
func TestMemberJobFamilyAPI(t *testing.T) {
	h := workRouter(t)
	cases := []struct {
		body string
		code int
		want any
	}{
		{`{"displayName":"가","principlesAck":true,"jobFamily":"dev"}`, http.StatusCreated, "dev"},
		{`{"displayName":"나","principlesAck":true,"jobFamily":"cx"}`, http.StatusCreated, "cx"},
		{`{"displayName":"다","principlesAck":true,"jobFamily":""}`, http.StatusCreated, nil},
		{`{"displayName":"라","principlesAck":true}`, http.StatusCreated, nil},
		{`{"displayName":"마","principlesAck":true,"jobFamily":"sales"}`, http.StatusBadRequest, nil},
	}
	for _, c := range cases {
		rec, out := call(t, h, http.MethodPost, "/v1/members", c.body)
		if rec.Code != c.code || (c.code == http.StatusCreated && out["jobFamily"] != c.want) {
			t.Fatalf("%s: %d %v", c.body, rec.Code, out)
		}
	}
	id := mustCreate(t, h, "/v1/members", `{"displayName":"바","principlesAck":true}`)["id"].(string)
	for _, c := range []struct {
		body string
		code int
		want any
	}{
		{`{"jobFamily":"design"}`, http.StatusOK, "design"},
		{`{"jobFamily":"pm"}`, http.StatusOK, "pm"},
		{`{"jobFamily":""}`, http.StatusOK, nil},
		{`{"jobFamily":"DEV"}`, http.StatusBadRequest, nil},
	} {
		rec, out := call(t, h, http.MethodPatch, "/v1/members/"+id, c.body)
		if rec.Code != c.code || (c.code == http.StatusOK && out["jobFamily"] != c.want) {
			t.Fatalf("PATCH %s: %d %v", c.body, rec.Code, out)
		}
	}
}

// dev 가 아닌 담당자의 일 기록은 400, 시뮬레이션 후보도 400, 가용 시간에서 빠진다.
func TestWorkAPIDevOnly(t *testing.T) {
	h := workRouter(t)
	dev := mustCreate(t, h, "/v1/members", `{"displayName":"민수","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	design := mustCreate(t, h, "/v1/members", `{"displayName":"소라","principlesAck":true,"jobFamily":"design"}`)["id"].(string)
	unset := mustCreate(t, h, "/v1/members", `{"displayName":"미정","principlesAck":true}`)["id"].(string)
	typ := mustCreate(t, h, "/v1/work/types", `{"label":"백엔드 기능"}`)["key"].(string)
	item := mustCreate(t, h, "/v1/work/items", fmt.Sprintf(`{"memberId":%q,"typeKey":%q,"title":"dev 일","estimateHours":8}`, dev, typ))["id"].(string)
	for _, id := range []string{design, unset} {
		rec, out := call(t, h, http.MethodPost, "/v1/work/items", fmt.Sprintf(`{"memberId":%q,"typeKey":%q,"title":"x","estimateHours":8}`, id, typ))
		if key, _ := errKey(out); rec.Code != http.StatusBadRequest || key != "work.dev_only" {
			t.Fatalf("create for non-dev: %d %v", rec.Code, out)
		}
		rec, out = call(t, h, http.MethodPatch, "/v1/work/items/"+item, fmt.Sprintf(`{"memberId":%q}`, id))
		if key, _ := errKey(out); rec.Code != http.StatusBadRequest || key != "work.dev_only" {
			t.Fatalf("move to non-dev: %d %v", rec.Code, out)
		}
		body := fmt.Sprintf(`{"title":"t","typeKey":%q,"estimateHours":4,"candidates":[%q,%q],"seed":1}`, typ, dev, id)
		rec, out = call(t, h, http.MethodPost, "/v1/work/simulate", body)
		if key, params := errKey(out); rec.Code != http.StatusBadRequest || key != "work.not_dev_member" || params["rule"] != "work.dev_only" {
			t.Fatalf("simulate with non-dev: %d %v", rec.Code, out)
		}
	}
	rec, out := call(t, h, http.MethodGet, "/v1/work/availability?from=2026-12-01&days=3", "")
	if rec.Code != http.StatusOK || len(out["members"].([]any)) != 1 {
		t.Fatalf("availability lists dev only: %d %v", rec.Code, out)
	}
}

// PR 링크: https 만, 길이 제한, "" 로 지움.
func TestWorkAPIExternalRef(t *testing.T) {
	h := workRouter(t)
	dev := mustCreate(t, h, "/v1/members", `{"displayName":"민수","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	typ := mustCreate(t, h, "/v1/work/types", `{"label":"백엔드 기능"}`)["key"].(string)
	cases := []struct {
		ref  string
		code int
	}{
		{"https://github.com/acme/app/pull/12", http.StatusCreated},
		{"  https://gitlab.example.com/a/b/-/merge_requests/3  ", http.StatusCreated},
		{"", http.StatusCreated},
		{"http://github.com/acme/app/pull/12", http.StatusBadRequest},
		{"javascript:alert(1)", http.StatusBadRequest},
		{"https://", http.StatusBadRequest},
		{"https://user:pw@github.com/x", http.StatusBadRequest},
		{"https://github.com/a b", http.StatusBadRequest},
		{"github.com/acme/app/pull/12", http.StatusBadRequest},
		{"https://github.com/" + strings.Repeat("a", 300), http.StatusBadRequest},
	}
	for _, c := range cases {
		body := fmt.Sprintf(`{"memberId":%q,"typeKey":%q,"title":"x","estimateHours":8,"externalRef":%q}`, dev, typ, c.ref)
		rec, out := call(t, h, http.MethodPost, "/v1/work/items", body)
		if rec.Code != c.code {
			t.Fatalf("%q: %d %v", c.ref, rec.Code, out)
		}
		if c.code == http.StatusCreated && c.ref != "" && out["externalRef"] != strings.TrimSpace(c.ref) {
			t.Fatalf("%q stored as %v", c.ref, out["externalRef"])
		}
		if c.code == http.StatusCreated && c.ref == "" && out["externalRef"] != nil {
			t.Fatalf("empty link stored as %v", out["externalRef"])
		}
	}
	id := mustCreate(t, h, "/v1/work/items", fmt.Sprintf(`{"memberId":%q,"typeKey":%q,"title":"y","estimateHours":8,"externalRef":"https://github.com/a/b/pull/1"}`, dev, typ))["id"].(string)
	if rec, out := call(t, h, http.MethodPatch, "/v1/work/items/"+id, `{"externalRef":""}`); rec.Code != http.StatusOK || out["externalRef"] != nil {
		t.Fatalf("clear: %d %v", rec.Code, out)
	}
}
