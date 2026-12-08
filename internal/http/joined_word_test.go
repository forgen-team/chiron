package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 실제 경로(수집기 올리기 → 가명 처리 → 추출 → notes 저장 → 근거 후보 API 배너)에서 낱말 + 조사
// ("전송이", "배송이")는 이름 "송이"와 같은 사람으로 묶이지 않는다. 이름은 모두 가짜다.
func TestCollectDoesNotJoinWordPlusParticle(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	flow := &slackpull.Service{Store: st, Sender: aisend.New(&echoGen{}, st, st)}
	h := NewRouter(RouterDependencies{Store: st, Team: st,
		Slack: &SlackDependencies{Store: st, Tokens: st, Flow: flow},
		Data:  &DataDependencies{Signals: st, Data: st, Migrations: migrations.Files}})

	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	id := member["id"].(string)
	call(t, h, http.MethodPatch, "/v1/members/"+id, `{"slackName":"U0JIEUN01"}`)
	call(t, h, http.MethodPost, "/v1/members", `{"displayName":"한송이","principlesAck":true}`) // 사전: "한송이", "송이"
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	call(t, h, http.MethodPut, "/v1/slack/settings", `{"enabled":true,"intervalHours":24,"days":7,"dailyCap":20,"ack":true}`)
	ts := time.Now().Add(-24 * time.Hour).Unix()
	msg := func(n int, text string) string {
		return fmt.Sprintf(`{"ts":"%d.00010%d","user":"U0JIEUN01","channelId":"C0123ABCD","channelName":"dev","permalink":"https://acme.slack.com/archives/C0123ABCD/p%d","text":%q}`, ts, n, n, text)
	}
	upload := fmt.Sprintf(`{"runId":"r1","memberId":%q,"messages":[%s,%s,%s,%s]}`, id,
		msg(1, "전송이 안 됐어요. 다시 볼게요"), msg(2, "배송이 늦어요."), msg(3, "송이님 확인 부탁."), msg(4, "박송이가 올렸어요."))
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", made["token"].(string), upload); rec.Code != http.StatusOK {
		t.Fatalf("upload %d %v", rec.Code, body)
	}
	flow.Wait()

	var pullID, raw string
	if err := st.DB().QueryRow(`SELECT id, extraction_notes FROM slack_pulls WHERE extraction_state = 'done'`).Scan(&pullID, &raw); err != nil {
		t.Fatal(err)
	}
	var notes struct {
		Joined []struct{ Text, Display string } `json:"joined"`
	}
	if err := json.Unmarshal([]byte(raw), &notes); err != nil {
		t.Fatal(err)
	}
	if len(notes.Joined) != 1 || notes.Joined[0].Text != "박송이" || notes.Joined[0].Display != "한송이" {
		t.Fatalf("stored joined = %+v, want only 박송이 → 한송이", notes.Joined)
	}
	if got := bannerTexts(t, h); !reflect.DeepEqual(got, []string{"박송이"}) {
		t.Fatalf("banner joined = %v, want [박송이]", got)
	}
	var sent string
	if err := st.DB().QueryRow(`SELECT sent_text FROM ai_calls WHERE source_id = ?`, pullID).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	// 토큰 번호는 팀원 등록 순서(created_at, id)로 매겨져 같은 밀리초에 만든 두 팀원은 순서가 바뀔 수
	// 있다 — 번호를 박지 않고 "송이"의 토큰을 사전에서 읽는다.
	var token string
	if err := st.DB().QueryRow(`SELECT token FROM pseudonym_entries WHERE surface = '송이'`).Scan(&token); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"전송이 안 됐어요", "배송이 늦어요", token + "님 확인 부탁", token + "가 올렸어요"} {
		if !strings.Contains(sent, want) {
			t.Errorf("sent text lacks %q: %s", want, sent)
		}
	}
	if strings.Contains(sent, "송이님") || strings.Contains(sent, "박송이") {
		t.Errorf("sent text still has the name: %s", sent)
	}

	// 새 규칙 전에 저장된 notes(낱말도 묶였던 것)는 읽을 때 거른다 — DB 는 그대로.
	old := `{"joined":[{"text":"전송이","token":"⟦P2⟧","display":"한송이"},{"text":"배송이","token":"⟦P2⟧","display":"한송이"},{"text":"박송이","token":"⟦P2⟧","display":"한송이"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`
	mustExec(t, st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = ?`, old, pullID)
	if got := bannerTexts(t, h); !reflect.DeepEqual(got, []string{"박송이"}) {
		t.Fatalf("old notes: banner joined = %v, want [박송이]", got)
	}
	var kept string
	_ = st.DB().QueryRow(`SELECT extraction_notes FROM slack_pulls WHERE id = ?`, pullID).Scan(&kept)
	if kept != old {
		t.Fatalf("reading rewrote the notes: %s", kept)
	}

	// 낱말 묶음만 남은 출처는 배너가 없고, 팀장이 직접 승인해도 확인을 먼저 요구하지 않는다.
	mustExec(t, st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = ?`,
		`{"joined":[{"text":"전송이","token":"⟦P2⟧","display":"한송이"},{"text":"배송이","token":"⟦P2⟧","display":"한송이"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`, pullID)
	if got := bannerTexts(t, h); len(got) != 0 {
		t.Fatalf("word-only joins: banner %v, want none", got)
	}
	var candID string
	if err := st.DB().QueryRow(`SELECT id FROM evidence_candidates WHERE source_id = ? AND state = 'pending' LIMIT 1`, pullID).Scan(&candID); err != nil {
		t.Fatal(err)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/slack/pulls/"+pullID+"/candidates/"+candID, `{"action":"approve"}`); rec.Code != http.StatusOK || body["state"] != "approved" {
		t.Fatalf("approve with word-only joins %d %v", rec.Code, body)
	}
}

// bannerTexts is the joined spellings of every banner in GET /v1/candidates.
func bannerTexts(t *testing.T, h http.Handler) []string {
	t.Helper()
	rec, list := call(t, h, http.MethodGet, "/v1/candidates", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates %d %v", rec.Code, list)
	}
	out := []string{}
	joins, _ := list["joins"].([]any)
	for _, j := range joins {
		for _, x := range j.(map[string]any)["joined"].([]any) {
			out = append(out, x.(map[string]any)["text"].(string))
		}
	}
	return out
}
