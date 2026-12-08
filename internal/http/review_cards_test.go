package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// reviewRouter is dataRouter plus the store, so tests can seed candidates directly.
func reviewRouter(t *testing.T) (http.Handler, *store.SQLiteStore) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	st.SetClock(func() time.Time { return time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC) })
	return NewRouter(RouterDependencies{Store: st, Team: st,
		Data: &DataDependencies{Signals: st, Data: st, Migrations: migrations.Files}}), st
}

func mustExec(t *testing.T, st *store.SQLiteStore, q string, args ...any) {
	t.Helper()
	if _, err := st.DB().Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func rawList(t *testing.T, h http.Handler, target string) []map[string]any {
	t.Helper()
	rec := rawCall(t, h, target)
	var out []map[string]any
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("GET %s: %d %s", target, rec.Code, rec.Body.String())
	}
	return out
}

func newTeam(t *testing.T, h http.Handler, name string, started string) string {
	t.Helper()
	return mustCreate(t, h, "/v1/members", `{"displayName":"`+name+`","startedWithAt":"`+started+`","principlesAck":true}`)["id"].(string)
}

func seedCandidate(t *testing.T, st *store.SQLiteStore, id, member, kind, source, payload, state, at string) {
	t.Helper()
	mustExec(t, st, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, sensitive_flags, state, created_at)
		VALUES (?, ?, ?, ?, ?, '[]', ?, ?)`, id, member, kind, source, payload, state, at)
}

func TestTodayHasCandidatesWaitingAndQuiet(t *testing.T) {
	h, st := reviewRouter(t)
	yoon := newTeam(t, h, "윤서", "2026-11-01")
	teo := newTeam(t, h, "태오", "2026-11-01")
	mustExec(t, st, `INSERT INTO meetings (id, member_id, held_at, status, created_at, updated_at) VALUES ('m1', ?, '2026-11-20T00:00:00.000Z', 'recorded', '2026-11-20T00:00:00.000Z', '2026-11-20T00:00:00.000Z')`, yoon)
	seedCandidate(t, st, "c1", yoon, "meeting", "m1", `{"quote":"q"}`, "pending", "2026-11-21T00:00:00.000Z")
	seedCandidate(t, st, "c2", yoon, "slack", "p1", `{"quote":"q","fromCheck":"f1"}`, "pending", "2026-11-21T00:00:00.000Z")
	mustExec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, created_at)
		VALUES ('r1', ?, '상황', '', '', '[]', '2026-11-21T00:00:00.000Z')`, teo)
	mustExec(t, st, `INSERT INTO rehearsal_branches (id, rehearsal_id, rank, summary, sample_reply, basis) VALUES ('b1', 'r1', 1, 's', 'r', '[]')`)

	rec, today := call(t, h, http.MethodGet, "/v1/today", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("today %d %v", rec.Code, today)
	}
	cands := today["candidates"].([]any)
	if len(cands) != 1 {
		t.Fatalf("candidates %v", cands)
	}
	c := cands[0].(map[string]any)
	by := c["bySource"].(map[string]any)
	if c["memberId"] != yoon || c["memberName"] != "윤서" || c["total"] != 2.0 || by["meeting"] != 1.0 || by["check"] != 1.0 || by["slack"] != 0.0 || by["rehearsal"] != 0.0 {
		t.Fatalf("candidate count %v", c)
	}
	w := today["waiting"].([]any)[0].(map[string]any)
	if w["rehearsalId"] != "r1" || w["memberId"] != teo || w["memberName"] != "태오" || w["situation"] != "상황" || w["createdAt"] == nil {
		t.Fatalf("waiting %v", w)
	}
	q := today["quiet"].([]any)[0].(map[string]any)
	if v, ok := q["lastCheckAt"]; !ok || v != nil {
		t.Fatalf("quiet lastCheckAt must be present and null: %v", q)
	}
	if v, ok := q["days"]; !ok || v != nil {
		t.Fatalf("quiet days must be present and null: %v", q)
	}
}

func TestTodayEmptyListsAreArrays(t *testing.T) {
	h, _ := reviewRouter(t)
	body := rawCall(t, h, "/v1/today").Body.String()
	for _, key := range []string{`"candidates":[]`, `"waiting":[]`} {
		if !strings.Contains(body, key) {
			t.Fatalf("%s missing: %s", key, body)
		}
	}
}

func TestReviewCandidatesAPI(t *testing.T) {
	h, st := reviewRouter(t)
	yoon := newTeam(t, h, "윤서", "2026-11-01")
	teo := newTeam(t, h, "태오", "2026-11-01")
	old := newTeam(t, h, "지은", "2026-11-01")
	mustExec(t, st, `INSERT INTO meetings (id, member_id, held_at, status, created_at, updated_at) VALUES ('m1', ?, '2026-11-20T00:00:00.000Z', 'recorded', '2026-11-20T00:00:00.000Z', '2026-11-20T00:00:00.000Z')`, yoon)
	mustExec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p1', 'run', ?, 'manual', 7, '2026-11-22T01:00:00.000Z')`, teo)
	mustExec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, outcome_at, created_at)
		VALUES ('r1', ?, '상황', '', '', '[]', '2026-11-24T00:00:00.000Z', '2026-11-21T00:00:00.000Z')`, yoon)
	pay := `{"axisKey":"communication","mode":"said","grade":"G1","quote":"인용","quoteVerified":true,"quoteStart":0,"quoteEnd":2,"relation":"new"}`
	seedCandidate(t, st, "c-meet", yoon, "meeting", "m1", pay, "pending", "2026-11-21T00:00:00.000Z")
	seedCandidate(t, st, "c-reh", yoon, "rehearsal_outcome", "r1", pay, "pending", "2026-11-24T00:00:00.000Z")
	seedCandidate(t, st, "c-slack", teo, "slack", "p1", pay, "pending", "2026-11-22T00:00:00.000Z")
	seedCandidate(t, st, "c-check", teo, "slack", "p1", `{"fromCheck":"f1","quote":"점검"}`, "pending", "2026-11-23T00:00:00.000Z")
	seedCandidate(t, st, "c-done", teo, "slack", "p1", pay, "approved", "2026-11-23T00:00:00.000Z")
	seedCandidate(t, st, "c-gone", old, "meeting", "m1", pay, "pending", "2026-11-23T00:00:00.000Z")
	mustExec(t, st, `UPDATE members SET archived_at = '2026-11-24T00:00:00.000Z' WHERE id = ?`, old)
	mustExec(t, st, `INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, created_at)
		VALUES ('s1', ?, 'st_energy', 'meeting', 'm1', '에너지가 낮아요', 'self_report', 2, 'pending', '2026-11-21T00:00:00.000Z')`, yoon)

	rec, body := call(t, h, http.MethodGet, "/v1/candidates", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %v", rec.Code, body)
	}
	cs := body["candidates"].([]any)
	if len(cs) != 4 {
		t.Fatalf("pending candidates %v", cs)
	}
	first := cs[0].(map[string]any)
	// Shape the web's ReviewCandidate needs: the old Candidate fields plus member, source and dates.
	for _, k := range []string{"id", "state", "decidedAt", "payload", "sensitiveFlags", "memberId", "memberName", "sourceKind", "sourceId", "source", "sourceAt", "createdAt"} {
		if _, ok := first[k]; !ok {
			t.Fatalf("candidate lacks %q: %v", k, first)
		}
	}
	if first["id"] != "c-meet" || first["memberName"] != "윤서" || first["sourceKind"] != "meeting" || first["source"] != "meeting" ||
		first["sourceId"] != "m1" || first["sourceAt"] != "2026-11-20T00:00:00.000Z" || first["state"] != "pending" {
		t.Fatalf("first %v", first)
	}
	second := cs[1].(map[string]any)
	if second["id"] != "c-reh" || second["sourceKind"] != "rehearsal" || second["source"] != "rehearsal" || second["sourceAt"] != "2026-11-24T00:00:00.000Z" {
		t.Fatalf("rehearsal %v", second)
	}
	if cs[2].(map[string]any)["source"] != "slack" || cs[3].(map[string]any)["source"] != "check" || cs[3].(map[string]any)["sourceKind"] != "slack" {
		t.Fatalf("slack/check %v %v", cs[2], cs[3])
	}
	ss := body["stateCandidates"].([]any)
	sc := ss[0].(map[string]any)
	for _, k := range []string{"id", "axisKey", "quote", "quoteKind", "statedLevel", "state", "memberId", "memberName", "meetingId", "sourceAt", "createdAt"} {
		if _, ok := sc[k]; !ok {
			t.Fatalf("state candidate lacks %q: %v", k, sc)
		}
	}
	if len(ss) != 1 || sc["meetingId"] != "m1" || sc["memberName"] != "윤서" || sc["sourceAt"] != "2026-11-20T00:00:00.000Z" {
		t.Fatalf("state candidates %v", ss)
	}

	count := func(target string) (int, int) {
		rec, b := call(t, h, http.MethodGet, target, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %v", target, rec.Code, b)
		}
		return len(b["candidates"].([]any)), len(b["stateCandidates"].([]any))
	}
	for target, want := range map[string][2]int{
		"/v1/candidates?source=meeting":                   {1, 1},
		"/v1/candidates?source=slack":                     {1, 0},
		"/v1/candidates?source=check":                     {1, 0},
		"/v1/candidates?source=rehearsal":                 {1, 0},
		"/v1/candidates?member=" + teo:                    {2, 0},
		"/v1/candidates?member=" + yoon + "&source=slack": {0, 0},
		"/v1/candidates?state=done":                       {1, 0},
		"/v1/candidates?member=" + old:                    {0, 0},
	} {
		if c, s := count(target); c != want[0] || s != want[1] {
			t.Fatalf("%s: %d/%d, want %v", target, c, s, want)
		}
	}
	for _, bad := range []string{"/v1/candidates?source=mail", "/v1/candidates?state=all", "/v1/candidates?state=approved"} {
		if rec, b := call(t, h, http.MethodGet, bad, ""); rec.Code != http.StatusBadRequest || errorCode(b) != "BAD_REQUEST" {
			t.Fatalf("%s: %d %v", bad, rec.Code, b)
		}
	}
}

func TestReviewCandidatesEmptyIsArrays(t *testing.T) {
	h, _ := reviewRouter(t)
	if body := rawCall(t, h, "/v1/candidates").Body.String(); strings.TrimSpace(body) != `{"candidates":[],"stateCandidates":[],"joins":[]}` {
		t.Fatalf("%s", body)
	}
}

func TestTodayCardsAPI(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // compares the Korean screen text (English: lang_test.go)
	h, st := reviewRouter(t)
	if cards := rawList(t, h, "/v1/today-cards"); cards == nil || len(cards) != 0 {
		t.Fatalf("no members → [] (not null): %v", cards)
	}
	if body := rawCall(t, h, "/v1/today-cards").Body.String(); strings.TrimSpace(body) != "[]" {
		t.Fatalf("empty body %q", body)
	}

	yoon := newTeam(t, h, "윤서", "2026-11-24")
	teo := newTeam(t, h, "태오", "2026-11-24")
	mustExec(t, st, `INSERT INTO meetings (id, member_id, held_at, status, created_at, updated_at) VALUES ('m1', ?, '2026-11-20T00:00:00.000Z', 'recorded', '2026-11-20T00:00:00.000Z', '2026-11-20T00:00:00.000Z')`, yoon)
	mustExec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES ('m-next', ?, '2026-12-03T00:00:00.000Z', 'planned', '2026-11-20T00:00:00.000Z', '2026-11-20T00:00:00.000Z')`, teo)
	seedCandidate(t, st, "c1", yoon, "meeting", "m1", `{"quote":"절대 노출 금지 인용"}`, "pending", "2026-11-21T00:00:00.000Z")
	seedCandidate(t, st, "c2", teo, "meeting", "m1", `{"quote":"절대 노출 금지 인용"}`, "pending", "2026-11-21T00:00:00.000Z")

	rec := rawCall(t, h, "/v1/today-cards")
	if strings.Contains(rec.Body.String(), "절대 노출 금지") {
		t.Fatalf("quote leaked: %s", rec.Body.String())
	}
	var cards []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &cards); err != nil || len(cards) != 2 {
		t.Fatalf("cards %d %s", rec.Code, rec.Body.String())
	}
	todo, up := cards[0], cards[1]
	rows := todo["rows"].([]any)
	if todo["id"] != "todo" || todo["kind"] != "todo" || todo["title"] != "처리할 것" || todo["asOf"] == nil || len(rows) > 3 {
		t.Fatalf("todo %v", todo)
	}
	// Two members with candidates (one line each) + two quiet notices; nobody has a signal (started 11/24).
	if todo["count"] != 4.0 {
		t.Fatalf("todo count %v", todo["count"])
	}
	first := rows[0].(map[string]any)
	if first["title"] != "근거 후보 2개" || first["meta"] != "윤서 1 · 태오 1" || first["href"] != "/apps/chiron/review" {
		t.Fatalf("first row %v", first)
	}
	if more := todo["more"].(map[string]any); more["label"] != "모두 보기" || more["href"] != "/apps/chiron/" {
		t.Fatalf("more %v", more)
	}
	if todo["onboarding"] != nil && todo["onboarding"] != "" {
		// Members were created with principlesAck, so the principles are confirmed.
		t.Fatalf("onboarding after ack %v", todo["onboarding"])
	}
	if up["id"] != "upcoming" || up["kind"] != "read" || up["count"] != 1.0 || up["title"] != "다가오는 면담" {
		t.Fatalf("upcoming %v", up)
	}
	if row := up["rows"].([]any)[0].(map[string]any); row["title"] != "태오 · 12/3(목)" || row["href"] != "/apps/chiron/members/"+teo+"/meetings/m-next?step=prep" {
		t.Fatalf("upcoming row %v", row)
	}
}

func TestTodayCardsOnboardingBeforePrinciplesAck(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // compares the Korean screen text (English: lang_test.go)
	h, st := reviewRouter(t)
	// A member created straight in the database: no principles confirmation yet.
	mustExec(t, st, `INSERT INTO members (id, display_name, created_at, updated_at) VALUES ('m-raw', '윤서', '2026-11-01T00:00:00.000Z', '2026-11-01T00:00:00.000Z')`)
	cards := rawList(t, h, "/v1/today-cards")
	if len(cards) != 1 {
		t.Fatalf("cards %v", cards)
	}
	if ob, _ := cards[0]["onboarding"].(map[string]any); ob == nil || ob["actionLabel"] != "원칙 보기" || ob["href"] != "/apps/chiron/settings/data" ||
		ob["text"] != "chiron 은 순위·점수를 만들지 않아요. 슬랙 근거는 바로 반영되고, 틀리면 뺄 수 있어요" {
		t.Fatalf("onboarding %v", cards[0]["onboarding"])
	}
	if rec, _ := call(t, h, http.MethodPut, "/v1/principles", `{}`); rec.Code >= 300 {
		t.Fatalf("ack %d", rec.Code)
	}
	if cards = rawList(t, h, "/v1/today-cards"); cards[0]["onboarding"] != nil {
		t.Fatalf("onboarding after ack %v", cards[0]["onboarding"])
	}
}

// today-cards uses the same computation as /v1/today: the todo count is the
// sum of the lines /v1/today shows (web todoTotal).
func TestTodayCardsCountMatchesTodayJSON(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // compares the Korean screen text (English: lang_test.go)
	h, st := reviewRouter(t)
	yoon := newTeam(t, h, "윤서", "2020-01-01") // no_meeting signal
	teo := newTeam(t, h, "태오", "2026-11-24")
	mustExec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES ('m-un', ?, '2026-11-20T00:00:00.000Z', 'planned', '2026-11-20T00:00:00.000Z', '2026-11-20T00:00:00.000Z')`, teo)
	seedCandidate(t, st, "c1", yoon, "meeting", "m-un", `{}`, "pending", "2026-11-21T00:00:00.000Z")
	mustExec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, created_at)
		VALUES ('r1', ?, '상황', '', '', '[]', '2026-11-21T00:00:00.000Z')`, teo)
	mustExec(t, st, `INSERT INTO rehearsal_branches (id, rehearsal_id, rank, summary, sample_reply, basis) VALUES ('b1', 'r1', 1, 's', 'r', '[]')`)

	_, today := call(t, h, http.MethodGet, "/v1/today", "")
	n := func(key string) int { return len(today[key].([]any)) }
	hidden := 0
	for _, m := range today["more"].([]any) {
		hidden += int(m.(map[string]any)["hidden"].(float64))
	}
	unrecorded := 0
	for _, p := range today["planned"].([]any) {
		if sched, _ := p.(map[string]any)["scheduledAt"].(string); sched == "" || sched[:10] <= "2026-11-25" {
			unrecorded++
		}
	}
	want := n("candidates") + n("signals") + hidden + unrecorded + n("waiting") + n("quiet")
	cards := rawList(t, h, "/v1/today-cards")
	if got := int(cards[0]["count"].(float64)); got != want || want != 1+1+1+1+2 {
		t.Fatalf("card count %d, today lines %d", got, want)
	}
	rows := cards[0]["rows"].([]any)
	titles := []string{}
	for _, r := range rows {
		titles = append(titles, r.(map[string]any)["title"].(string))
	}
	// signal → unrecorded → candidates.
	if len(titles) != 3 || !strings.HasPrefix(titles[0], "윤서 · ") || titles[1] != "태오 · 11/20 면담 기록 전" || titles[2] != "근거 후보 1개" {
		t.Fatalf("rows %v", titles)
	}
}
