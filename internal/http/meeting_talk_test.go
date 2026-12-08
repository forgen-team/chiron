package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 1:1 진행 API(025): 이야깃거리 더하기·빼기, 안건 체크, 나만 보는 메모, 마치기(넘기기·다음 날짜).
func TestMeetingTalkAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Meetings: &MeetingDependencies{Store: st, Pseudonyms: st}})
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	day := "2026-11-26T00:00:00.000Z"
	prep, err := st.SetPrepSchedule(ctx, member["id"].(string), &day)
	if err != nil {
		t.Fatal(err)
	}
	base := "/v1/meetings/" + prep.Prep.MeetingID
	rec, topic := call(t, h, http.MethodPost, base+"/talk/items", `{"section":"member","text":"이직 고민"}`)
	if rec.Code != http.StatusCreated || topic["source"] != "m" {
		t.Fatalf("add %d %v", rec.Code, topic)
	}
	if rec, body := call(t, h, http.MethodPost, base+"/talk/items", `{"section":"member","text":"  "}`); rec.Code != http.StatusBadRequest || errorCode(body) == "" {
		t.Fatalf("empty topic %d %v", rec.Code, body)
	}
	_, other := call(t, h, http.MethodPost, base+"/talk/items", `{"section":"talk","text":"다룬 것"}`)
	if rec, _ := call(t, h, http.MethodPut, base+"/talk/checks/topic:"+other["id"].(string), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("check %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPut, base+"/private-note", `{"note":"나만 볼 메모"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("private %d", rec.Code)
	}
	rec, talk := call(t, h, http.MethodGet, base+"/talk", "")
	if rec.Code != http.StatusOK || len(talk["topics"].([]any)) != 2 || len(talk["checks"].([]any)) != 1 || talk["privateNote"] != "나만 볼 메모" {
		t.Fatalf("talk %d %v", rec.Code, talk)
	}
	if rec, _ := call(t, h, http.MethodGet, base, ""); rec.Code != http.StatusOK {
		t.Fatalf("meeting %d", rec.Code)
	}
	rec, fin := call(t, h, http.MethodPost, base+"/finish", `{"heldAt":"2026-11-25","nextDay":"2026-12-09"}`)
	if rec.Code != http.StatusOK || fin["carried"] != float64(1) || fin["meeting"].(map[string]any)["status"] != "held" {
		t.Fatalf("finish %d %v", rec.Code, fin)
	}
	if rec, body := call(t, h, http.MethodPost, base+"/finish", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("finish twice %d %v", rec.Code, body)
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/meetings/nope/talk", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown %d", rec.Code)
	}
}
