package slackpull

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// backfillMessages is perDay messages a day over the given days, newest first
// (the collector's order), each text runes long.
func backfillMessages(days, perDay, runes int) []Incoming {
	var out []Incoming
	for d := range days {
		for n := perDay; n >= 1; n-- {
			head := fmt.Sprintf("%02d일 %02d번 ", d, n)
			out = append(out, in(ts(d, n), head+strings.Repeat("가", max(runes-len([]rune(head)), 1))))
		}
	}
	return out
}

// uploadChunks sends msgs the way the collector does: chunk messages per
// upload with the point to go on from, and no point after the last one. It
// returns the extraction calls counted after each upload.
func (f fixture) uploadChunks(t *testing.T, msgs []Incoming, chunk int) []int {
	t.Helper()
	var calls []int
	for i := 0; i < len(msgs); i += chunk {
		part := msgs[i:min(i+chunk, len(msgs))]
		up := Upload{RunID: fmt.Sprintf("run-%d", i/chunk+1), MemberID: f.member.ID, Messages: part}
		if i+chunk < len(msgs) {
			oldest := part[len(part)-1].TS
			sec, _, _ := strings.Cut(oldest, ".")
			var unix int64
			fmt.Sscan(sec, &unix)
			up.Next, up.NextTS = time.Unix(unix, 0).Local().AddDate(0, 0, 1).Format("2006-01-02"), oldest
		}
		if p := f.receive(t, up); p.New != len(part) {
			t.Fatalf("chunk %d stored %d of %d (%+v)", i/chunk+1, p.New, len(part), p)
		}
		calls = append(calls, count(t, f.st, `SELECT COUNT(*) FROM ai_calls WHERE source_kind = 'slack'`))
	}
	return calls
}

func weekPulls(t *testing.T, f fixture) int {
	return count(t, f.st, `SELECT COUNT(*) FROM slack_pulls WHERE trigger = 'week'`)
}

// 결정 18: 되긁기 56일(실측 규모 약 3,500건 — 하루 62건, 글 평균 79자)은 묶음마다 뽑지 않고 주마다 한 번,
// 8번 뽑는다. 하루 상한 20 안에 들고, 되긁기 묶음 pull 은 뽑기를 부르지 않는다. 자동 반영도 이어진다.
func TestBackfillExtractsOncePerWeek(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	var heard []string
	f.svc.Auto, f.svc.OnEvidence = true, func(id string) { heard = append(heard, id) }
	if err := f.st.StartBackfill(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	msgs := backfillMessages(56, 62, 79)
	calls := f.uploadChunks(t, msgs, 200)
	t.Logf("[가짜 서버] 글 %d건, 묶음 %d번, 묶음마다 누적 뽑기 %v", len(msgs), len(calls), calls)
	for i := 1; i < len(calls); i++ {
		if calls[i] < calls[i-1] {
			t.Fatalf("calls went back %v", calls)
		}
	}
	if calls[0] > 1 {
		t.Fatalf("the first chunk (one week read) extracted %d times", calls[0])
	}
	if got := calls[len(calls)-1]; got != 8 {
		t.Fatalf("backfill extractions %d, want 8 (one per week)", got)
	}
	if n := weekPulls(t, f); n != 8 {
		t.Fatalf("week pulls %d, want 8", n)
	}
	// 되긁기 묶음 pull 에는 뽑기가 없고, 글은 모두 주 pull 로 옮겨졌다.
	if n := count(t, f.st, `SELECT COUNT(*) FROM ai_calls a JOIN slack_pulls p ON p.id = a.source_id WHERE p.trigger <> 'week'`); n != 0 {
		t.Fatalf("chunk pulls extracted %d times", n)
	}
	if n := count(t, f.st, `SELECT COUNT(*) FROM slack_messages m JOIN slack_pulls p ON p.id = m.pull_id WHERE p.trigger = 'week'`); n != len(msgs) {
		t.Fatalf("messages in week pulls %d of %d", n, len(msgs))
	}
	if n := count(t, f.st, `SELECT COUNT(*) FROM slack_pulls WHERE trigger = 'week' AND extraction_state <> 'done'`); n != 0 {
		t.Fatalf("week pulls not done: %d", n)
	}
	if n := count(t, f.st, `SELECT COUNT(*) FROM ai_calls`); n > 20 {
		t.Fatalf("calls today %d over the daily cap 20", n)
	}
	// 자동 반영: 주마다 뽑은 후보가 근거가 되고, 성향 다시 계산을 부른다.
	if n := count(t, f.st, `SELECT COUNT(*) FROM evidence WHERE auto_at IS NOT NULL AND source_kind = 'slack'`); n != 8 {
		t.Fatalf("auto evidence %d, want 8 (one per week)", n)
	}
	if len(heard) == 0 || heard[0] != f.member.ID {
		t.Fatalf("re-draft asked for %v", heard)
	}
	// 되긁기가 끝난 뒤 평소 수집은 지금처럼 pull 마다 뽑는다.
	f.at(now.Add(26 * time.Hour))
	p := f.receive(t, Upload{RunID: "run-next", MemberID: f.member.ID, Messages: []Incoming{in(fmt.Sprintf("%d.000001", now.Add(25*time.Hour).Unix()), "오늘 배포는 오후에 할게요")}})
	if p.Trigger == store.TriggerWeek || count(t, f.st, `SELECT COUNT(*) FROM ai_calls WHERE source_id = '`+p.ID+`'`) != 1 {
		t.Fatalf("regular pull after the backfill %+v", p)
	}
}

// 하루 상한이 작아도 평소 뽑기 몫(팀원 수)을 남긴다: 되긁기 주는 남는 몫만 쓰고, 나머지는 다음 날
// 그 팀원의 올림 때 이어 뽑는다. 평소 pull 의 뽑기는 막히지 않는다.
func TestBackfillWeeksLeaveRoomForRegular(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	set, err := f.st.SlackSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	set.DailyCap = 5
	if _, err := f.st.SetSlackSettings(ctx, set, true); err != nil {
		t.Fatal(err)
	}
	if err := f.st.StartBackfill(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	f.uploadChunks(t, backfillMessages(56, 10, 40), 200)
	if n := weekPulls(t, f); n != 4 {
		t.Fatalf("day 1 week pulls %d, want 4 (cap 5 - room for 1 member)", n)
	}
	// 평소 뽑기 몫(팀원 1명)은 남아 있다.
	if n := count(t, f.st, `SELECT COUNT(*) FROM ai_calls`); n != 4 {
		t.Fatalf("day 1 calls %d, want 4 (one left for the regular pull)", n)
	}
	// 다음 날부터 평소 수집은 그대로 뽑히고, 남은 주는 남는 몫으로 이어 뽑는다(주 3개, 그다음 날 나머지 1개).
	for day, want := range []int{7, 8} {
		at := now.Add(time.Duration(day+1) * 25 * time.Hour)
		f.at(at)
		p := f.receive(t, Upload{RunID: fmt.Sprintf("run-d%d", day), MemberID: f.member.ID, Messages: []Incoming{in(fmt.Sprintf("%d.000001", at.Add(-time.Minute).Unix()), fmt.Sprintf("%d일째 정리했어요", day+2))}})
		if count(t, f.st, `SELECT COUNT(*) FROM ai_calls WHERE source_id = ?`, p.ID) != 1 {
			t.Fatalf("day %d: regular extraction blocked by the backfill weeks %+v", day+2, p)
		}
		if n := weekPulls(t, f); n != want {
			t.Fatalf("day %d week pulls %d, want %d", day+2, n, want)
		}
	}
	if n := count(t, f.st, `SELECT COUNT(*) FROM slack_messages m JOIN slack_pulls p ON p.id = m.pull_id WHERE p.extraction_state = 'deferred'`); n != 0 {
		t.Fatalf("deferred messages left %d", n)
	}
}

// 한 주의 글이 모델 입력 한도(store.SlackWeekMaxRunes)를 넘으면 그 주만 나눠 뽑는다.
func TestBackfillSplitsLongWeek(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if err := f.st.StartBackfill(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	// 첫 주(0~6일 전)만 하루 15건 × 1,000자 = 10만 5천 자, 나머지 주는 하루 2건.
	msgs := backfillMessages(7, 15, 1000)
	for _, m := range backfillMessages(56, 2, 60) {
		if !strings.HasPrefix(m.Text, "0") || m.Text[:2] >= "07" {
			msgs = append(msgs, m)
		}
	}
	sort.Slice(msgs, func(i, j int) bool { return TSBefore(msgs[j].TS, msgs[i].TS) })
	f.uploadChunks(t, msgs, 200)
	total := count(t, f.st, `SELECT COUNT(*) FROM ai_calls WHERE source_kind = 'slack'`)
	t.Logf("[가짜 서버] 첫 주 %d자 → 주 pull %d개, 뽑기 %d번", 7*15*1000, weekPulls(t, f), total)
	if n := weekPulls(t, f); n != 9 || total != 9 {
		t.Fatalf("week pulls %d, calls %d, want 9 (the long week in 2)", n, total)
	}
}

// 결정 19: 되긁기 주 pull 도 평소 pull 과 같은 뽑기(Service.Extract)를 탄다. 슬랙 사용자 목록에서
// 자동 등록한 이름은 가명 토큰으로, 사전에 없는 이름 후보는 ⟦X…⟧ 로 가려 보내고 보류하지 않는다.
func TestWeekPullsMaskNamesInsteadOfHolding(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if err := f.st.SaveSlackPeople(ctx, "people-1", []store.SlackPerson{{ID: "U-GARAM", Name: "김가람"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := f.st.StartBackfill(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	msgs := backfillMessages(56, 2, 40)
	msgs[0].Text = "김가람님이 리뷰를 먼저 봐 줬어요"
	msgs[len(msgs)-1].Text = "박민수님이 배포 순서를 물어봤어요"
	f.uploadChunks(t, msgs, 200)
	if n := weekPulls(t, f); n != 8 {
		t.Fatalf("week pulls %d, want 8", n)
	}
	if n := count(t, f.st, `SELECT COUNT(*) FROM slack_pulls WHERE trigger = 'week' AND extraction_state <> 'done'`); n != 0 {
		t.Fatalf("week pulls held or not done: %d", n)
	}
	f.gen.mu.Lock()
	sent := strings.Join(f.gen.sent, "\n")
	f.gen.mu.Unlock()
	for _, name := range []string{"김가람", "가람", "박민수"} {
		if strings.Contains(sent, name) {
			t.Fatalf("%q went out in a week extraction", name)
		}
	}
	if !strings.Contains(sent, "⟦X1⟧님이 배포") || !strings.Contains(sent, "⟦P") {
		t.Fatalf("week extraction did not carry the tokens")
	}
	words, err := f.st.ListMaskedWords(ctx)
	if err != nil || len(words) != 1 || words[0].Word != "박민수" {
		t.Fatalf("masked words %+v %v", words, err)
	}
	if n := count(t, f.st, `SELECT COUNT(*) FROM ai_calls WHERE sent_text LIKE '%박민수%' OR leak_check LIKE '%박민수%'`); n != 0 {
		t.Fatalf("the masked word is in %d send records", n)
	}
}
