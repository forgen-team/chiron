package httpapi

import (
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

// API errors carry a stable key (docs/API-ERRORS.md) and params; the message
// is in the server language — English by default, Korean with CHIRON_LANG=ko.
func TestErrorEnvelopeLanguage(t *testing.T) {
	h := teamRouter(t)
	long := `{"displayName":"` + strings.Repeat("a", 61) + `","principlesAck":true}`
	for _, tc := range []struct {
		lang, notFound, tooLong string
	}{
		{"", "Member not found", "Name can be at most 60 characters"},
		{"ko", "팀원을 찾을 수 없습니다", "이름은(는) 60자까지 적을 수 있습니다"},
	} {
		t.Setenv(i18n.EnvLang, tc.lang)
		rec, body := call(t, h, http.MethodGet, "/v1/members/nope", "")
		e, _ := body["error"].(map[string]any)
		if rec.Code != http.StatusNotFound || e["code"] != "NOT_FOUND" || e["key"] != "member.not_found" || e["message"] != tc.notFound || e["params"] != nil {
			t.Fatalf("CHIRON_LANG=%q: GET a missing member: %d %v", tc.lang, rec.Code, body)
		}
		rec, body = call(t, h, http.MethodPost, "/v1/members", long)
		e, _ = body["error"].(map[string]any)
		want := map[string]any{"field": "label.name", "max": "60"}
		if rec.Code != http.StatusBadRequest || e["code"] != "BAD_REQUEST" || e["key"] != "field.too_long" || e["message"] != tc.tooLong || !reflect.DeepEqual(e["params"], want) {
			t.Fatalf("CHIRON_LANG=%q: a too long name: %d %v", tc.lang, rec.Code, body)
		}
	}
}

// The screen text the server builds follows the server language too: the home
// cards, the export warning and the question source, in English by default.
func TestScreenTextLanguage(t *testing.T) {
	t.Setenv(i18n.EnvLang, "en")
	h, st := reviewRouter(t)
	yoon := newTeam(t, h, "Yoon", "2026-11-24")
	teo := newTeam(t, h, "Teo", "2026-11-24")
	mustExec(t, st, `INSERT INTO meetings (id, member_id, held_at, status, created_at, updated_at) VALUES ('m1', ?, '2026-11-20T00:00:00.000Z', 'recorded', '2026-11-20T00:00:00.000Z', '2026-11-20T00:00:00.000Z')`, yoon)
	mustExec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES ('m-next', ?, '2026-12-03T00:00:00.000Z', 'planned', '2026-11-20T00:00:00.000Z', '2026-11-20T00:00:00.000Z')`, teo)
	seedCandidate(t, st, "c1", yoon, "meeting", "m1", `{"quote":"q"}`, "pending", "2026-11-21T00:00:00.000Z")
	cards := rawList(t, h, "/v1/today-cards")
	if len(cards) != 2 || cards[0]["title"] != "To do" || cards[1]["title"] != "Upcoming 1:1s" {
		t.Fatalf("cards %v", cards)
	}
	if more := cards[0]["more"].(map[string]any); more["label"] != "See all" {
		t.Fatalf("more %v", more)
	}
	if row := cards[0]["rows"].([]any)[0].(map[string]any); row["title"] != "Evidence candidates: 1" {
		t.Fatalf("first row %v", row)
	}
	if row := cards[1]["rows"].([]any)[0].(map[string]any); row["title"] != "Teo · 12/3 Thu" {
		t.Fatalf("upcoming row %v", row)
	}
	raw, _ := json.Marshal(cards)
	if regexp.MustCompile(`[가-힣]`).Match(raw) {
		t.Fatalf("Korean in the English cards: %s", raw)
	}

	export := dataRouter(t)
	for _, target := range []string{"/v1/export?format=json", "/v1/export?format=md"} {
		if body := rawCall(t, export, target).Body.String(); !strings.Contains(body, "plain, unencrypted text") || strings.Contains(body, "평문") {
			t.Errorf("%s: no English warning", target)
		}
	}
	if md := rawCall(t, export, "/v1/export?format=md").Body.String(); !strings.HasPrefix(md, "# chiron export") {
		t.Errorf("markdown head %q", md[:min(len(md), 40)])
	}

	prep := teamRouter(t)
	if rec, added := call(t, prep, http.MethodPost, "/v1/scenarios", `{"axisKey":"intake","kind":"A_pref","text":"What do you ask first?"}`); rec.Code != http.StatusCreated || added["source"] != "Added by you" {
		t.Fatalf("add %d %v", rec.Code, added)
	}
}
