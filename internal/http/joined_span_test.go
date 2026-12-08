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

// 실제 경로에서 두 낱말에 걸친 표기("정상 연도" ↔ "상연", "우선 하는" ↔ "선하")와 낱말 + 하다
// ("추산하는" ↔ "산하")는 같은 사람으로 묶이지 않는다. 공백 없는 성+이름("박산하가")은 그대로 묶인다.
// 이름은 모두 가짜다.
func TestCollectDoesNotJoinAcrossWordsOrVerbs(t *testing.T) {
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
	for _, name := range []string{"오상연", "김선하", "이산하"} { // 사전: 전체 이름과 이름("상연", "선하", "산하")
		call(t, h, http.MethodPost, "/v1/members", `{"displayName":"`+name+`","principlesAck":true}`)
	}
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	call(t, h, http.MethodPut, "/v1/slack/settings", `{"enabled":true,"intervalHours":24,"days":7,"dailyCap":20,"ack":true}`)
	ts := time.Now().Add(-24 * time.Hour).Unix()
	texts := []string{"정상 연도 확인. 내일 다시", "우선 하는 게 좋아요.", "추산하는 대로 3일.", "박산하가 올렸어요.", "정상 연결 확인.", "우선 하자.", "추산하면 3일."}
	msgs := make([]string, len(texts))
	for i, text := range texts {
		msgs[i] = fmt.Sprintf(`{"ts":"%d.00010%d","user":"U0JIEUN01","channelId":"C0123ABCD","channelName":"dev","permalink":"https://acme.slack.com/archives/C0123ABCD/p%d","text":%q}`, ts, i, i, text)
	}
	upload := fmt.Sprintf(`{"runId":"r1","memberId":%q,"messages":[%s]}`, id, strings.Join(msgs, ","))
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
	if len(notes.Joined) != 1 || notes.Joined[0].Text != "박산하" || notes.Joined[0].Display != "이산하" {
		t.Fatalf("stored joined = %+v, want only 박산하 → 이산하", notes.Joined)
	}
	var sent string
	if err := st.DB().QueryRow(`SELECT sent_text FROM ai_calls WHERE source_id = ?`, pullID).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"정상 연도 확인", "우선 하는 게", "추산하는 대로", "가 올렸어요"} {
		if !strings.Contains(sent, want) {
			t.Errorf("sent text lacks %q", want)
		}
	}
	if strings.Contains(sent, "박산하") {
		t.Errorf("sent text still has the name: %s", sent)
	}
	if got := bannerTexts(t, h); !reflect.DeepEqual(got, []string{"박산하"}) {
		t.Fatalf("banner joined = %v, want [박산하]", got)
	}

	// 운영에 저장된 것과 같은 꼴의 옛 notes: 공백 걸친 표기와 사전에 있는 낱말 + 하는 배너에서 빠진다.
	old := `{"joined":[{"text":"정상 연","token":"⟦P2⟧","display":"오상연"},{"text":"우선 하","token":"⟦P3⟧","display":"김선하"},{"text":"추산하","token":"⟦P4⟧","display":"이산하"},{"text":"박산하","token":"⟦P4⟧","display":"이산하"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`
	mustExec(t, st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = ?`, old, pullID)
	if got := bannerTexts(t, h); !reflect.DeepEqual(got, []string{"박산하"}) {
		t.Fatalf("old notes: banner joined = %v, want [박산하]", got)
	}
	mustExec(t, st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = ?`,
		`{"joined":[{"text":"정상 연","token":"⟦P2⟧","display":"오상연"},{"text":"추산하","token":"⟦P4⟧","display":"이산하"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`, pullID)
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
