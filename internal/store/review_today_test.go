package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// reviewFixture is a small team with candidates of every source:
// 윤서 (last meeting long ago → one no_meeting signal), 태오, and 지은 who is archived.
type reviewFixture struct {
	st                 *SQLiteStore
	yoon, teo, archive Member
}

func newReviewFixture(t *testing.T) reviewFixture {
	t.Helper()
	st := migrated(t)
	f := reviewFixture{st: st, yoon: newMember(t, st, "윤서", 400), teo: newMember(t, st, "태오", 5), archive: newMember(t, st, "지은", 5)}
	exec(t, st, `UPDATE members SET archived_at = ? WHERE id = ?`, day(1), f.archive.ID)

	// Meetings: one held (source of the meeting candidates), two planned (one past, one future), one planned for 태오 tomorrow-ish.
	exec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, held_at, status, created_at, updated_at) VALUES ('m-held', ?, NULL, ?, 'recorded', ?, ?)`,
		f.yoon.ID, "2026-09-01T00:00:00.000Z", day(85), day(85))
	exec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES ('m-past', ?, ?, 'planned', ?, ?)`,
		f.yoon.ID, "2026-11-20T00:00:00.000Z", day(6), day(6))
	exec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES ('m-today', ?, ?, 'planned', ?, ?)`,
		f.teo.ID, "2026-11-25", day(2), day(2))
	exec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES ('m-next', ?, ?, 'planned', ?, ?)`,
		f.teo.ID, "2026-12-03T00:00:00.000Z", day(1), day(1))
	exec(t, st, `INSERT INTO meetings (id, member_id, scheduled_at, status, created_at, updated_at) VALUES ('m-nodate', ?, NULL, 'planned', ?, ?)`,
		f.archive.ID, day(1), day(1))

	// Slack pull and rehearsals.
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at, finished_at) VALUES ('pull1', 'run1', ?, 'manual', 7, ?, ?)`,
		f.yoon.ID, "2026-11-22T01:00:00.000Z", "2026-11-22T01:05:00.000Z")
	exec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, outcome_at, created_at)
		VALUES ('reh-wait', ?, '지연 일정 알리기', '', '', '[]', NULL, ?)`, f.teo.ID, day(3))
	exec(t, st, `INSERT INTO rehearsal_branches (id, rehearsal_id, rank, summary, sample_reply, basis) VALUES ('b1', 'reh-wait', 1, 's', 'r', '[]')`)
	exec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, outcome_at, created_at)
		VALUES ('reh-nobranch', ?, '가지 없음', '', '', '[]', NULL, ?)`, f.teo.ID, day(3))
	exec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, outcome_at, created_at)
		VALUES ('reh-done', ?, '끝난 연습', '', '', '[]', ?, ?)`, f.yoon.ID, "2026-11-23T00:00:00.000Z", day(9))
	exec(t, st, `INSERT INTO rehearsal_branches (id, rehearsal_id, rank, summary, sample_reply, basis) VALUES ('b2', 'reh-done', 1, 's', 'r', '[]')`)
	exec(t, st, `INSERT INTO rehearsals (id, member_id, situation, my_prediction, my_prediction_at, persona_snapshot, outcome_at, created_at)
		VALUES ('reh-out', ?, '결과 있는 연습', '', '', '[]', ?, ?)`, f.yoon.ID, "2026-11-24T00:00:00.000Z", day(8))

	const quote = `{"axisKey":"communication","quote":"비밀 인용문 XYZ"}`
	cand := func(id, member, kind, source, payload, state, at string) {
		exec(t, st, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, sensitive_flags, state, created_at)
			VALUES (?, ?, ?, ?, ?, '[]', ?, ?)`, id, member, kind, source, payload, state, at)
	}
	cand("c-meet1", f.yoon.ID, "meeting", "m-held", quote, "pending", day(5))
	cand("c-meet2", f.yoon.ID, "meeting", "m-held", quote, "pending", day(4))
	cand("c-meet-done", f.yoon.ID, "meeting", "m-held", quote, "approved", day(4))
	cand("c-slack", f.yoon.ID, "slack", "pull1", quote, "pending", day(3))
	cand("c-check", f.yoon.ID, "slack", "pull1", `{"axisKey":"communication","quote":"점검에서","fromCheck":"f1"}`, "pending", day(2))
	cand("c-reh", f.yoon.ID, "rehearsal_outcome", "reh-out", quote, "pending", day(1))
	cand("c-teo", f.teo.ID, "meeting", "m-held", quote, "pending", day(6))
	cand("c-teo-discarded", f.teo.ID, "meeting", "m-held", quote, "discarded", day(6))
	cand("c-archived", f.archive.ID, "meeting", "m-held", quote, "pending", day(6))
	exec(t, st, `INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, created_at)
		VALUES ('s1', ?, 'st_energy', 'meeting', 'm-held', '에너지 비밀 문장', 'self_report', 2, 'pending', ?)`, f.yoon.ID, day(5))
	exec(t, st, `INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, decided_at, created_at)
		VALUES ('s2', ?, 'st_stress', 'meeting', 'm-held', '스트레스', 'self_report', 4, 'confirmed', ?, ?)`, f.yoon.ID, day(4), day(5))
	return f
}

func TestTodayCandidatesAndWaiting(t *testing.T) {
	f := newReviewFixture(t)
	v, err := f.st.Today(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	// 윤서: meeting 2 + state 1 = 3, slack 1, rehearsal 1, check 1; 태오: meeting 1; the archived member is left out.
	if len(v.Candidates) != 2 {
		t.Fatalf("candidates %+v", v.Candidates)
	}
	y, o := v.Candidates[0], v.Candidates[1]
	if y.MemberName != "윤서" || y.Total != 6 || y.BySource != (CandidateSource{Meeting: 3, Slack: 1, Rehearsal: 1, Check: 1}) {
		t.Fatalf("윤서 %+v", y)
	}
	if o.MemberName != "태오" || o.Total != 1 || o.BySource != (CandidateSource{Meeting: 1}) {
		t.Fatalf("태오 %+v", o)
	}
	// Only the rehearsal that has branches and no outcome waits.
	if len(v.Waiting) != 1 || v.Waiting[0].RehearsalID != "reh-wait" || v.Waiting[0].MemberName != "태오" || v.Waiting[0].Situation != "지연 일정 알리기" {
		t.Fatalf("waiting %+v", v.Waiting)
	}
	// Both members have no state check: quiet with null last check and days.
	if len(v.Quiet) != 2 || v.Quiet[0].LastCheckAt != nil || v.Quiet[0].Days != nil {
		t.Fatalf("quiet %+v", v.Quiet)
	}
}

func TestTodayQuietHasLastCheckAndDays(t *testing.T) {
	st := migrated(t)
	m := newMember(t, st, "지은", 100)
	check(t, st, "c1", m.ID, "st_energy", 30, 3, "")
	v, err := st.Today(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Quiet) != 1 || v.Quiet[0].LastCheckAt == nil || v.Quiet[0].Days == nil || *v.Quiet[0].Days != 30 ||
		!strings.HasPrefix(*v.Quiet[0].LastCheckAt, day(30)[:10]) {
		t.Fatalf("quiet %+v", v.Quiet)
	}
}

func TestTodayJSONEmptyListsAreArrays(t *testing.T) {
	st := migrated(t)
	v, err := st.Today(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	for _, key := range []string{`"candidates":[]`, `"waiting":[]`, `"quiet":[]`} {
		if !strings.Contains(string(b), key) {
			t.Fatalf("%s missing in %s", key, b)
		}
	}
}

func TestListReviewCandidates(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	list := func(filter ReviewFilter) ReviewList {
		t.Helper()
		l, err := f.st.ListReviewCandidates(ctx, filter)
		if err != nil {
			t.Fatalf("%+v: %v", filter, err)
		}
		return l
	}
	ids := func(l ReviewList) string {
		var out []string
		for _, c := range l.Candidates {
			out = append(out, c.ID)
		}
		return strings.Join(out, ",")
	}

	l := list(ReviewFilter{})
	// 윤서 then 태오 (name order), each by creation time; no archived member, no decided candidate.
	if got := ids(l); got != "c-meet1,c-meet2,c-slack,c-check,c-reh,c-teo" {
		t.Fatalf("pending order %s", got)
	}
	if len(l.StateCandidates) != 1 || l.StateCandidates[0].ID != "s1" || l.StateCandidates[0].MeetingID != "m-held" || l.StateCandidates[0].MemberName != "윤서" {
		t.Fatalf("state candidates %+v", l.StateCandidates)
	}
	if at := l.StateCandidates[0].SourceAt; at == nil || *at != "2026-09-01T00:00:00.000Z" {
		t.Fatalf("state sourceAt %v", at)
	}
	bySource := map[string]ReviewCandidate{}
	for _, c := range l.Candidates {
		bySource[c.ID] = c
	}
	for id, want := range map[string]struct{ kind, chip, at string }{
		"c-meet1": {"meeting", "meeting", "2026-09-01T00:00:00.000Z"},
		"c-slack": {"slack", "slack", "2026-11-22T01:05:00.000Z"},
		"c-check": {"slack", "check", "2026-11-22T01:05:00.000Z"},
		"c-reh":   {"rehearsal", "rehearsal", "2026-11-24T00:00:00.000Z"},
	} {
		c := bySource[id]
		if c.SourceKind != want.kind || c.Source != want.chip || c.SourceAt == nil || *c.SourceAt != want.at || c.MemberName != "윤서" {
			t.Fatalf("%s: %+v", id, c)
		}
	}

	if got := ids(list(ReviewFilter{Source: ChipSlack})); got != "c-slack" {
		t.Fatalf("slack filter %s (the check one has its own chip)", got)
	}
	if got := ids(list(ReviewFilter{Source: ChipCheck})); got != "c-check" {
		t.Fatalf("check filter %s", got)
	}
	if got := ids(list(ReviewFilter{Source: ChipRehearsal})); got != "c-reh" {
		t.Fatalf("rehearsal filter %s", got)
	}
	if l := list(ReviewFilter{Source: ChipSlack}); len(l.StateCandidates) != 0 {
		t.Fatalf("state candidates under a non-meeting source: %+v", l.StateCandidates)
	}
	if l := list(ReviewFilter{Source: ChipMeeting}); len(l.StateCandidates) != 1 {
		t.Fatalf("meeting filter keeps the state candidates: %+v", l.StateCandidates)
	}
	if got := ids(list(ReviewFilter{MemberID: f.teo.ID})); got != "c-teo" {
		t.Fatalf("member filter %s", got)
	}
	if got := ids(list(ReviewFilter{MemberID: f.archive.ID})); got != "" {
		t.Fatalf("archived member %s", got)
	}

	done := list(ReviewFilter{State: ReviewDone})
	if got := ids(done); got != "c-meet-done,c-teo-discarded" {
		t.Fatalf("done %s", got)
	}
	if len(done.StateCandidates) != 1 || done.StateCandidates[0].ID != "s2" {
		t.Fatalf("done state candidates %+v", done.StateCandidates)
	}

	for _, bad := range []ReviewFilter{{Source: "mail"}, {State: "all"}} {
		var inv *InvalidError
		if _, err := f.st.ListReviewCandidates(ctx, bad); err == nil || !asInvalid(err, &inv) {
			t.Fatalf("%+v: want InvalidError, got %v", bad, err)
		}
	}
}

func TestReviewListJSONShape(t *testing.T) {
	st := migrated(t)
	l, err := st.ListReviewCandidates(context.Background(), ReviewFilter{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(l)
	if string(b) != `{"candidates":[],"stateCandidates":[],"joins":[]}` {
		t.Fatalf("%s", b)
	}
}

// The card count is the number of "처리할 것" lines the home counts: one per
// member with candidates, every open signal, unrecorded meetings, waiting
// rehearsals and quiet notices (web todoTotal).
func TestTodayCardsTodoCountMatchesToday(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	v, err := f.st.Today(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	unrecorded, upcoming := SplitPlanned(v.Planned, testNow)
	want := len(v.Candidates) + len(v.Signals) + len(unrecorded) + len(v.Waiting) + len(v.Quiet)
	for _, m := range v.More {
		want += m.Hidden
	}
	cards, err := f.st.TodayCards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].ID != "todo" || cards[1].ID != "upcoming" {
		t.Fatalf("cards %+v", cards)
	}
	if cards[0].Count != want {
		t.Fatalf("todo count %d, want %d", cards[0].Count, want)
	}
	// 윤서 candidates + 태오 candidates + 1 signal(no_meeting 윤서) + unrecorded (m-past 윤서, m-today 태오) + 1 waiting + 2 quiet.
	if len(v.Signals) != 1 || len(unrecorded) != 2 || want != 2+1+2+1+2 {
		t.Fatalf("fixture drifted: signals %d unrecorded %d want %d", len(v.Signals), len(unrecorded), want)
	}
	if len(upcoming) != 1 || cards[1].Count != 1 {
		t.Fatalf("upcoming %+v / %+v", upcoming, cards[1])
	}
}

func TestTodayCardsRowsPriorityAndLinks(t *testing.T) {
	f := newReviewFixture(t)
	cards, err := f.st.TodayCards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	todo := cards[0]
	if todo.Kind != "todo" || todo.Title != "처리할 것" || todo.More != (TodayMore{Label: "모두 보기", Href: "/apps/chiron/"}) || todo.AsOf == "" {
		t.Fatalf("todo card %+v", todo)
	}
	// 3 rows at most: signal → unrecorded (the candidates row is 4th and cut).
	if len(todo.Rows) != 3 {
		t.Fatalf("rows %+v", todo.Rows)
	}
	sig, un1, un2 := todo.Rows[0], todo.Rows[1], todo.Rows[2]
	if !strings.HasPrefix(sig.Title, "윤서 · ") || sig.Href != "/apps/chiron/members/"+f.yoon.ID+"?tab=talk" {
		t.Fatalf("signal row %+v", sig)
	}
	if un1.Title != "윤서 · 11/20 면담 기록 전" || un1.Href != "/apps/chiron/members/"+f.yoon.ID+"/meetings/m-past?step=record" {
		t.Fatalf("unrecorded row %+v", un1)
	}
	if un2.Title != "태오 · 11/25 면담 기록 전" { // today is unrecorded, not upcoming
		t.Fatalf("today's meeting %+v", un2)
	}
	up := cards[1]
	if up.Kind != "read" || up.Title != "다가오는 면담" || len(up.Rows) != 1 ||
		up.Rows[0].Title != "태오 · 12/3(목)" || up.Rows[0].Href != "/apps/chiron/members/"+f.teo.ID+"/meetings/m-next?step=prep" ||
		up.More != (TodayMore{Label: "모두 보기", Href: "/apps/chiron/members"}) {
		t.Fatalf("upcoming card %+v", up)
	}
}

func TestBuildTodayCardsLowerRowsAndMeta(t *testing.T) {
	v := TodayView{
		Candidates: []CandidateCount{{MemberID: "a", MemberName: "윤서", Total: 5}, {MemberID: "b", MemberName: "태오", Total: 2},
			{MemberID: "c", MemberName: "다인", Total: 1}, {MemberID: "d", MemberName: "하늘", Total: 1}},
		Waiting: []WaitingRehearsal{{RehearsalID: "r1", MemberID: "b", MemberName: "태오", Situation: "비밀 상황"}},
		Quiet:   []QuietView{{MemberID: "a", MemberName: "윤서", Days: intPtr(23)}, {MemberID: "b", MemberName: "태오"}},
	}
	cards := buildTodayCards(v, nil, testNow)
	if len(cards) != 1 {
		t.Fatalf("cards %+v", cards)
	}
	c := cards[0]
	if c.Count != 4+1+2 {
		t.Fatalf("count %d", c.Count)
	}
	if c.Rows[0].Title != "근거 후보 9개" || c.Rows[0].Meta != "윤서 5 · 태오 2 · 다인 1 · 외 1명" || c.Rows[0].Href != "/apps/chiron/review" {
		t.Fatalf("candidates row %+v", c.Rows[0])
	}
	if c.Rows[1].Title != "태오 · 연습 결과 기록 전" || c.Rows[1].Href != "/apps/chiron/members/b/practice/r1?step=5" {
		t.Fatalf("waiting row %+v", c.Rows[1])
	}
	if c.Rows[2].Title != "윤서 · 상태 체크 23일 전" || c.Rows[2].Href != "/apps/chiron/?record=state&member=a" {
		t.Fatalf("stale row %+v", c.Rows[2])
	}
	// The no-check wording is the last row; look at it directly.
	rows, _ := todoRows(v, nil, nil)
	if rows[3].Title != "태오 · 상태 체크 없음" {
		t.Fatalf("no check row %+v", rows[4])
	}
	// Nothing to do → no cards at all (not even empty ones).
	if got := buildTodayCards(TodayView{}, nil, testNow); got == nil || len(got) != 0 {
		t.Fatalf("empty %+v", got)
	}
}

func TestTodayCardsOnboardingUntilPrinciplesAck(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	newMember(t, st, "윤서", 5) // a quiet notice → one todo card
	cards, err := st.TodayCards(ctx)
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards %+v %v", cards, err)
	}
	ob := cards[0].Onboarding
	if ob == nil || ob.Text != "chiron 은 순위·점수를 만들지 않아요. 슬랙 근거는 바로 반영되고, 틀리면 뺄 수 있어요" || ob.ActionLabel != "원칙 보기" || ob.Href != "/apps/chiron/settings/data" {
		t.Fatalf("onboarding %+v", ob)
	}
	if _, err := st.AckPrinciples(ctx); err != nil {
		t.Fatal(err)
	}
	if cards, _ = st.TodayCards(ctx); cards[0].Onboarding != nil {
		t.Fatalf("onboarding after ack %+v", cards[0].Onboarding)
	}
}

func TestTodayCardsLeakNothingSensitive(t *testing.T) {
	f := newReviewFixture(t)
	cards, err := f.st.TodayCards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cards)
	for _, secret := range []string{"비밀 인용문", "에너지 비밀", "지연 일정 알리기", "점검에서", "quote", "payload", "basis", "statedLevel"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("%q leaked into %s", secret, b)
		}
	}
}

func TestSplitPlannedByDay(t *testing.T) {
	s := func(v string) *string { return &v }
	planned := []PlannedMeeting{
		{MeetingID: "nodate"}, {MeetingID: "past", Scheduled: s("2026-11-24T23:59:59.000Z")}, {MeetingID: "today", Scheduled: s("2026-11-25T23:00:00.000Z")},
		{MeetingID: "far", Scheduled: s("2027-01-02")}, {MeetingID: "next", Scheduled: s("2026-11-26T00:00:00.000Z")},
	}
	un, up := SplitPlanned(planned, time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC))
	if len(un) != 3 || un[0].MeetingID != "nodate" || un[2].MeetingID != "today" {
		t.Fatalf("unrecorded %+v", un)
	}
	if len(up) != 2 || up[0].MeetingID != "next" || up[1].MeetingID != "far" {
		t.Fatalf("upcoming %+v (soonest first)", up)
	}
	// 서울 기준 날짜: UTC 11/25 16:00 = 서울 11/26 01:00 — 11/26 면담은 더 이상 다가오는 면담이 아니다.
	un, up = SplitPlanned(planned, time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC))
	if len(up) != 1 || up[0].MeetingID != "far" || len(un) != 4 {
		t.Fatalf("seoul day: unrecorded %+v upcoming %+v", un, up)
	}
}

// asOf 는 서울 시각(+09:00)으로 넘긴다 — 셸이 "오후 12:43"·"어제 …"로 바꾼다.
func TestTodayCardsAsOfSeoul(t *testing.T) {
	v := TodayView{Planned: []PlannedMeeting{{MeetingID: "m", MemberID: "a", MemberName: "윤서"}}}
	cards := buildTodayCards(v, nil, time.Date(2026, 11, 25, 16, 30, 0, 0, time.UTC))
	if len(cards) == 0 || cards[0].AsOf != "2026-11-26T01:30:00+09:00" {
		t.Fatalf("asOf %+v", cards)
	}
}

func intPtr(n int) *int { return &n }

// invalidKey is the message key of an InvalidError ("" for any other error).
func invalidKey(err error) string {
	var inv *InvalidError
	if !errors.As(err, &inv) {
		return ""
	}
	return inv.Msg.Key
}

func asInvalid(err error, target **InvalidError) bool {
	inv, ok := err.(*InvalidError)
	*target = inv
	return ok
}

// 성씨 붙임을 확인하지 않은 출처는 근거 후보 화면이 이유를 보여 주도록 joins 로 함께 온다(대기 목록만).
func TestListReviewCandidatesJoins(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	exec(t, f.st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = 'pull1'`,
		`{"joined":[{"text":"김윤서","token":"⟦P1⟧","display":"윤서"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`)
	exec(t, f.st, `UPDATE meetings SET extraction_notes = ? WHERE id = 'm-held'`,
		`{"joined":[{"text":"박윤서","token":"⟦P1⟧","display":"윤서"}],"joinedAck":true,"rejected":{},"unansweredAxes":[]}`)
	l, err := f.st.ListReviewCandidates(ctx, ReviewFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Joins) != 1 {
		t.Fatalf("joins %+v (the confirmed meeting must not come)", l.Joins)
	}
	j := l.Joins[0]
	if j.SourceKind != "slack" || j.SourceID != "pull1" || j.MemberID != f.yoon.ID || j.MemberName != "윤서" || j.Pending != 2 ||
		len(j.Joined) != 1 || j.Joined[0].Display != "윤서" || j.Joined[0].Token != "⟦P1⟧" {
		t.Fatalf("slack joins %+v", j)
	}
	if l, _ := f.st.ListReviewCandidates(ctx, ReviewFilter{Source: ChipSlack}); len(l.Joins) != 1 || l.Joins[0].Pending != 1 {
		t.Fatalf("slack chip counts only its own candidates: %+v", l.Joins)
	}
	for _, flt := range []ReviewFilter{{MemberID: f.teo.ID}, {Source: ChipMeeting}, {State: ReviewDone}} {
		if l, _ := f.st.ListReviewCandidates(ctx, flt); l.Joins == nil || len(l.Joins) != 0 {
			t.Fatalf("%+v: joins %+v", flt, l.Joins)
		}
	}
	exec(t, f.st, `UPDATE slack_pulls SET extraction_notes = json_set(extraction_notes, '$.joinedAck', json('true')) WHERE id = 'pull1'`)
	if l, _ := f.st.ListReviewCandidates(ctx, ReviewFilter{}); len(l.Joins) != 0 {
		t.Fatalf("confirmed joins still listed: %+v", l.Joins)
	}
}

// 새 판정 전에 저장된 묶음 중 낱말 + 조사("전송이")는 배너에서 뺀다(DB 는 그대로). 이름은 가짜다.
func TestListReviewJoinsDropsWordJoins(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	notes := `{"joined":[{"text":"전송이","token":"⟦P1⟧","display":"송이"},{"text":"박송이","token":"⟦P1⟧","display":"송이"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`
	exec(t, f.st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = 'pull1'`, notes)
	l, err := f.st.ListReviewCandidates(ctx, ReviewFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Joins) != 1 || len(l.Joins[0].Joined) != 1 || l.Joins[0].Joined[0].Text != "박송이" {
		t.Fatalf("joins %+v, want only 박송이", l.Joins)
	}
	var kept string
	if err := f.st.DB().QueryRow(`SELECT extraction_notes FROM slack_pulls WHERE id = 'pull1'`).Scan(&kept); err != nil || kept != notes {
		t.Fatalf("notes changed: %s %v", kept, err)
	}
	exec(t, f.st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = 'pull1'`,
		`{"joined":[{"text":"전송이","token":"⟦P1⟧","display":"송이"},{"text":"배송이","token":"⟦P1⟧","display":"송이"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`)
	if l, _ := f.st.ListReviewCandidates(ctx, ReviewFilter{}); l.Joins == nil || len(l.Joins) != 0 {
		t.Fatalf("word-only joins still listed: %+v", l.Joins)
	}
}

// 공백 걸친 표기("정상 연")와 사전 낱말 + 하("추산하")도 배너에서 뺀다. 이름은 가짜다.
func TestListReviewJoinsDropsSpanAndVerbJoins(t *testing.T) {
	f := newReviewFixture(t)
	exec(t, f.st, `UPDATE slack_pulls SET extraction_notes = ? WHERE id = 'pull1'`,
		`{"joined":[{"text":"정상 연","token":"⟦P1⟧","display":"상연"},{"text":"우선 하","token":"⟦P2⟧","display":"선하"},{"text":"추산하","token":"⟦P3⟧","display":"산하"},{"text":"박산하","token":"⟦P3⟧","display":"산하"}],"joinedAck":false,"rejected":{},"unansweredAxes":[]}`)
	l, err := f.st.ListReviewCandidates(context.Background(), ReviewFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Joins) != 1 || len(l.Joins[0].Joined) != 1 || l.Joins[0].Joined[0].Text != "박산하" {
		t.Fatalf("joins %+v, want only 박산하", l.Joins)
	}
}
