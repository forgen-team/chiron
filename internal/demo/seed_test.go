package demo

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

var fixedNow = time.Date(2026, 11, 30, 9, 30, 0, 0, time.UTC)

func seeded(t *testing.T, now time.Time) *store.SQLiteStore {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "demo", "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	if err := Seed(context.Background(), st, now); err != nil {
		t.Fatal(err)
	}
	// Seed 는 끝나면 실제 시계로 되돌린다. 읽는 쪽(기한 지남·요즘 변화 창)도 시드한 날로 봐야 날이 지나도 결과가 같다.
	st.SetClock(func() time.Time { return now })
	return st
}

// eachLang runs f once per language with the server language set, so the
// Korean and the English example teams meet the same checks.
func eachLang(t *testing.T, f func(t *testing.T, data dataset)) {
	for _, lang := range []string{i18n.KO, i18n.EN} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv(i18n.EnvLang, lang)
			f(t, datasetFor(lang))
		})
	}
}

// nameOf is the display name of a member key in data.
func nameOf(data dataset, key string) string {
	for _, m := range data.members {
		if m.key == key {
			return m.name
		}
	}
	return ""
}

func membersByName(t *testing.T, st *store.SQLiteStore) map[string]store.Member {
	t.Helper()
	list, err := st.ListMembers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.Member{}
	for _, m := range list {
		out[m.DisplayName] = m
	}
	return out
}

// 팀원 3~5명, 각 단계(준비·기록·후보 확인)의 면담이 하나씩.
func TestSeedTeamAndMeetingStages(t *testing.T) { eachLang(t, seedTeamAndMeetingStages) }

func seedTeamAndMeetingStages(t *testing.T, data dataset) {
	ctx := context.Background()
	st := seeded(t, fixedNow)
	members := membersByName(t, st)
	if len(members) < 3 || len(members) > 5 {
		t.Fatalf("%d members, want 3-5", len(members))
	}
	for _, key := range []string{"minsu", "seoyeon", "jihoon", "yuna"} {
		if _, ok := members[nameOf(data, key)]; !ok {
			t.Errorf("member %s (%s) missing", key, nameOf(data, key))
		}
	}
	sam, jordan, alex := members[nameOf(data, "seoyeon")], members[nameOf(data, "jihoon")], members[nameOf(data, "minsu")]

	// 준비: 서연 — 계획된 면담에 질문이 골라져 있고 날짜가 잡혀 있다.
	prep, err := st.GetPrep(ctx, sam.ID)
	if err != nil || prep.Prep == nil || len(prep.Prep.Questions)+len(prep.Prep.Observations) == 0 {
		t.Fatalf("prep stage: %+v %v", prep, err)
	}
	if prep.Prep.ScheduledAt == nil || sam.NextMeetingAt == nil {
		t.Errorf("prep has no scheduled day: %+v", prep.Prep)
	}

	// 기록: 지훈 — 면담 기록은 있고 후보는 아직 뽑지 않았다.
	var recorded *store.Meeting
	ms, err := st.ListMeetings(ctx, jordan.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := range ms {
		if ms[i].Status == store.MeetingHeld {
			recorded = &ms[i]
		}
	}
	if recorded == nil || recorded.RawNote == nil || *recorded.ExtractionState != store.ExtractionNone {
		t.Fatalf("record stage: %+v", recorded)
	}
	if cands, _ := st.ListMeetingCandidates(ctx, recorded.ID); len(cands) != 0 {
		t.Errorf("record stage has %d candidates", len(cands))
	}

	// 후보 확인: 민수 — 후보를 뽑은 면담에 승인 대기 후보와 상태 후보가 있다.
	ms, err = st.ListMeetings(ctx, alex.ID)
	if err != nil {
		t.Fatal(err)
	}
	var review *store.Meeting
	for i := range ms {
		if ms[i].Status == store.MeetingHeld {
			review = &ms[i]
		}
	}
	if review == nil || *review.ExtractionState != store.ExtractionDone {
		t.Fatalf("candidate stage: %+v", review)
	}
	cands, _ := st.ListMeetingCandidates(ctx, review.ID)
	pending := 0
	for _, c := range cands {
		if c.State == store.CandidatePending {
			pending++
		}
	}
	states, _ := st.ListMeetingStateCandidates(ctx, review.ID)
	if pending < 2 || len(states) == 0 {
		t.Errorf("candidate stage: %d pending, %d state candidates", pending, len(states))
	}
}

// 승인된 근거: 6 성향 축마다 강점과 주의할 점이 모두 있고, 인용은 면담 기록 원문의 일부이며, 단정 문장이 없다.
func TestSeedEvidenceBothPolaritiesEveryAxis(t *testing.T) {
	eachLang(t, func(t *testing.T, _ dataset) { seedEvidenceBothPolaritiesEveryAxis(t) })
}

func seedEvidenceBothPolaritiesEveryAxis(t *testing.T) {
	ctx := context.Background()
	st := seeded(t, fixedNow)
	polarities := map[string]map[string]int{}
	total := 0
	for name, m := range membersByName(t, st) {
		notes := map[string]string{}
		ms, _ := st.ListMeetings(ctx, m.ID)
		for _, mt := range ms {
			if mt.RawNote != nil {
				notes[mt.ID] = *mt.RawNote
			}
		}
		cards, err := st.MemberProfile(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cards {
			for _, h := range c.Hypotheses {
				if h.Judging {
					t.Errorf("%s: judging hypothesis %q", name, h.Statement)
				}
			}
			for _, e := range c.Evidence {
				total++
				if polarities[e.AxisKey] == nil {
					polarities[e.AxisKey] = map[string]int{}
				}
				polarities[e.AxisKey][e.Polarity]++
				if e.Judging {
					t.Errorf("%s: judging evidence %q", name, *e.Behavior)
				}
				if e.SourceID == nil || !strings.Contains(notes[*e.SourceID], e.Quote) {
					t.Errorf("%s: quote %q is not part of its meeting note", name, e.Quote)
				}
			}
		}
	}
	if total < 12 {
		t.Errorf("%d approved evidence, want at least 12", total)
	}
	axes := []string{"intake", "blocked", "feedback", "motivation_drivers", "stress_signs", "channel"}
	for _, a := range axes {
		if polarities[a][store.PolarityStrength] == 0 || polarities[a][store.PolarityCaution] == 0 {
			t.Errorf("axis %s polarities %v, want both strength and caution", a, polarities[a])
		}
	}
}

// 상태 체크·연습·일 기록, 그리고 AI·수집 흔적은 없다.
func TestSeedChecksPracticeWorkAndNoAICalls(t *testing.T) {
	eachLang(t, func(t *testing.T, _ dataset) { seedChecksPracticeWorkAndNoAICalls(t) })
}

func seedChecksPracticeWorkAndNoAICalls(t *testing.T) {
	ctx := context.Background()
	st := seeded(t, fixedNow)
	members := membersByName(t, st)
	checks := 0
	for _, m := range members {
		cs, err := st.ListStateChecks(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		checks += len(cs)
	}
	if checks == 0 {
		t.Error("no state checks")
	}
	rs, err := st.ListRehearsals(ctx, "")
	if err != nil || len(rs) != 1 || rs[0].BranchCount < 3 || rs[0].OutcomeAt == nil {
		t.Fatalf("practice: %+v %v", rs, err)
	}
	items, err := st.ListWorkItems(ctx, store.WorkItemFilter{})
	if err != nil || len(items) < 5 {
		t.Fatalf("work items %d %v", len(items), err)
	}
	// 예시 슬랙 글(Y6)은 예시 작업 공간의 글로만 있고, 거기서 후보를 뽑거나 모델을 부른 흔적은 없다.
	var links, called int
	if err := st.DB().QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM slack_messages WHERE permalink NOT LIKE ?),
		(SELECT COUNT(*) FROM slack_pulls WHERE called = 1 OR extraction_state <> 'none')`, demoSlackHost+"%").Scan(&links, &called); err != nil {
		t.Fatal(err)
	}
	if links != 0 || called != 0 {
		t.Errorf("slack posts outside the example workspace %d, pulls that called or extracted %d", links, called)
	}
	for _, table := range []string{"ai_calls", "collector_tokens", "evidence_candidates WHERE source_kind = 'slack'"} {
		var n int
		if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Logf("table %s: %v (skipped)", table, err)
			continue
		}
		if n != 0 {
			t.Errorf("%s has %d rows after seeding", table, n)
		}
	}
}

// 매번 같은 결과: 두 번 심어도 이름·근거·후보·일 기록이 같고, 날짜는 오늘 기준이다.
func TestSeedIsRepeatable(t *testing.T) {
	eachLang(t, func(t *testing.T, _ dataset) { seedIsRepeatable(t) })
}

func seedIsRepeatable(t *testing.T) {
	a, b := fingerprint(t, seeded(t, fixedNow)), fingerprint(t, seeded(t, fixedNow))
	if a != b {
		t.Fatalf("two seeds differ:\n%s\n---\n%s", a, b)
	}
	if later := fingerprint(t, seeded(t, fixedNow.AddDate(0, 0, 10))); later == a {
		t.Error("dates did not move with today")
	}
}

// ids are random (ULID); the fingerprint is about content.
var hypothesisID = regexp.MustCompile(`"hypothesisId":"[^"]*"`)

func fingerprint(t *testing.T, st *store.SQLiteStore) string {
	t.Helper()
	ctx := context.Background()
	var lines []string
	for name, m := range membersByName(t, st) {
		ms, _ := st.ListMeetings(ctx, m.ID)
		for _, mt := range ms {
			cands, _ := st.ListMeetingCandidates(ctx, mt.ID)
			lines = append(lines, strings.Join([]string{name, mt.Status, deref(mt.HeldAt), deref(mt.ExtractionState), deref(mt.RawNote)}, "|"))
			for _, c := range cands {
				lines = append(lines, name+"|cand|"+c.State+"|"+hypothesisID.ReplaceAllString(string(c.Payload), `"hypothesisId":"-"`))
			}
		}
		cards, _ := st.MemberProfile(ctx, m.ID)
		for _, c := range cards {
			for _, e := range c.Evidence {
				lines = append(lines, strings.Join([]string{name, "ev", e.AxisKey, e.Polarity, e.Mode, e.Grade, e.ObservedAt, e.Quote}, "|"))
			}
		}
		items, _ := st.ListWorkItems(ctx, store.WorkItemFilter{MemberID: m.ID})
		for _, w := range items {
			lines = append(lines, name+"|work|"+w.Title+"|"+w.Status)
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// 실제 데이터가 든 데이터베이스에는 심지 않는다.
func TestSeedRefusesDatabaseWithMembers(t *testing.T) {
	st := seeded(t, fixedNow)
	if err := Seed(context.Background(), st, fixedNow); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("second seed err = %v, want ErrNotEmpty", err)
	}
	if got := len(membersByName(t, st)); got != 4 {
		t.Errorf("members changed to %d", got)
	}
}

// The English team is English all through: names, notes, evidence, practice
// and work (the axis names come from the database seed, not from here).
func TestSeedEnglishTeamHasNoKorean(t *testing.T) {
	t.Setenv(i18n.EnvLang, i18n.EN)
	st := seeded(t, fixedNow)
	hangul := regexp.MustCompile(`[가-힣]`)
	if fp := fingerprint(t, st); hangul.MatchString(fp) {
		t.Errorf("Korean in the English example team:\n%s", fp)
	}
	rs, err := st.ListRehearsals(context.Background(), "")
	if err != nil || len(rs) != 1 || hangul.MatchString(rs[0].Situation) {
		t.Errorf("practice %+v %v", rs, err)
	}
}

// 성향 표현: 팀원마다 라벨 2~3개(근거 있는 축)·대하는 법·피드백 주는 법·밀어줄 방향이 있고, 금지어가 없다.
func TestSeedPortraits(t *testing.T) {
	eachLang(t, func(t *testing.T, _ dataset) { seedPortraits(t) })
}

func seedPortraits(t *testing.T) {
	ctx := context.Background()
	st := seeded(t, fixedNow)
	svc := &portrait.Service{Store: st}
	for _, m := range membersByName(t, st) {
		v, err := svc.Get(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Labels) < 2 || len(v.Labels) > 3 || v.Line.Text == "" || len(v.Works)+len(v.Avoid) == 0 || v.Feedback.Where == "" || v.Push.Title == "" {
			t.Errorf("%s portrait %+v", m.DisplayName, v)
		}
		texts := []string{v.Line.Text, v.Feedback.Note, v.Push.Title, v.Push.Body}
		for _, l := range append(append(v.Labels, v.Works...), v.Avoid...) {
			if len(l.Evidence) == 0 && l.Origin == "ai" {
				t.Errorf("%s: %q has no evidence", m.DisplayName, l.Text)
			}
			texts = append(texts, l.Text)
		}
		for _, s := range texts {
			if why := portrait.Violation(s); why != "" {
				t.Errorf("%s: %q breaks the boundary (%s)", m.DisplayName, s, why)
			}
		}
	}
}

// 요즘 변화: 한 사람은 9주(비교 + 걸린 행), 한 사람은 3주(아직 비교 안 함), 나머지는 없음(섹션 숨김).
func TestSeedLately(t *testing.T) {
	eachLang(t, func(t *testing.T, _ dataset) { seedLately(t) })
}

func seedLately(t *testing.T) {
	ctx := context.Background()
	st := seeded(t, fixedNow)
	// 요즘 변화는 읽는 날 기준으로 다시 센다 — 시드한 날(fixedNow)에 읽어야 실제 날짜와 무관하다.
	st.SetClock(func() time.Time { return fixedNow })
	got := map[string]string{}
	for _, m := range membersByName(t, st) {
		d, err := st.MemberDrift(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		keys := ""
		for _, c := range d.Changes {
			keys += c.Key + " "
		}
		got[m.DisplayName] = d.State + ": " + keys
	}
	changed, none := 0, 0
	for _, v := range got {
		switch {
		case v == "changed: posts reply_length expressive reply_time late_night ", v == "changed: weekend ":
			changed++
		case v == "none: ":
			none++
		}
	}
	if changed != 2 || none != len(got)-2 {
		t.Errorf("drift %v", got)
	}
}

// 약속: 네 무리(완료 후보·기한 지남·진행 중·끝남)가 다 보이고, 붙인 키는 수집기 상태를 가진다.
func TestSeedPromises(t *testing.T) {
	eachLang(t, func(t *testing.T, _ dataset) {
		st := seeded(t, fixedNow)
		list, err := st.ListPromises(context.Background(), "")
		if err != nil || len(list) != 7 {
			t.Fatalf("promises %d %v", len(list), err)
		}
		states := map[string]int{}
		for _, p := range list {
			states[p.State]++
		}
		if states[store.PromiseStateCandidate] != 1 || states[store.PromiseStateLate] != 2 || states[store.PromiseStateOpen] != 3 || states[store.PromiseStateDone] != 1 {
			t.Fatalf("states %v", states)
		}
	})
}

// 성장 기록: 두 사람은 이번 분기 목표와 직접 적은 기록이 있고, 시드 근거가 해낸 것·어려웠던 것 칸에 들어간다.
func TestSeedGrowth(t *testing.T) {
	eachLang(t, func(t *testing.T, _ dataset) {
		st := seeded(t, fixedNow)
		members, err := st.ListMembers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		goals, kinds := 0, map[string]int{}
		for _, m := range members {
			g, err := st.GetGrowth(context.Background(), m.ID)
			if err != nil {
				t.Fatal(err)
			}
			if g.Goal != nil {
				goals++
			}
			for _, it := range g.Items {
				kinds[it.Kind]++
			}
		}
		if goals != 2 || kinds[store.GrowthThanks] != 2 || kinds[store.GrowthDid] == 0 || kinds[store.GrowthHard] == 0 {
			t.Fatalf("goals %d, items %v", goals, kinds)
		}
	})
}

// 이번 주(⑦): 챙길 사람·오늘 1:1·약속 따라가기·내가 할 것·지난 4주가 비지 않는다.
func TestSeedWeek(t *testing.T) {
	eachLang(t, func(t *testing.T, data dataset) {
		st := seeded(t, fixedNow)
		v, err := st.Week(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		kinds := map[string]bool{}
		for _, c := range v.Care {
			for _, r := range c.Reasons {
				kinds[r.Kind] = true
			}
		}
		if !kinds[store.CarePromise] || !kinds[store.CareKudo] || len(v.Care) < 3 {
			t.Errorf("care kinds %v (%d)", kinds, len(v.Care))
		}
		if len(v.OneOnOnes) != 1 || v.OneOnOnes[0].MemberName != nameOf(data, "yuna") {
			t.Errorf("today 1:1s %+v", v.OneOnOnes)
		}
		if len(v.Tracked) == 0 || len(v.Mine) == 0 || v.Overdue == 0 {
			t.Errorf("tracked %d mine %d overdue %d", len(v.Tracked), len(v.Mine), v.Overdue)
		}
		active := 0
		for _, r := range v.Heat.Rows {
			for _, c := range r.Cells {
				if c.Slack+c.GitHub+c.Jira > 0 {
					active++
				}
			}
		}
		if len(v.Heat.Rows) != 4 || active == 0 {
			t.Errorf("heat rows %d, active cells %d", len(v.Heat.Rows), active)
		}
	})
}
