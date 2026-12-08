package slackpull

import (
	"context"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

func dayBack(at time.Time, days int) string {
	return at.Local().AddDate(0, 0, -days).Format("2006-01-02")
}

// 팀원 추가의 되긁기는 56일(8주). 상한에 걸려 남으면 다음 실행이 주기를 기다리지 않고 그 앞을 이어 읽고,
// 끝까지 읽으면 설정 기간(7일)으로 돌아온다.
func TestBackfillReadsFiftySixDaysAndResumes(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if err := f.st.StartBackfill(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	since := dayBack(now, 56)
	got, err := f.svc.Targets(ctx, "")
	if err != nil || len(got) != 1 || got[0].Since != since || got[0].Before != "" {
		t.Fatalf("targets while the backfill waits %+v %v, want since %s", got, err, since)
	}
	// 첫 실행: 상한에 걸려 '이 날 전'부터 이어 받으라는 표시(next)를 함께 올린다.
	cut := dayBack(now, 10)
	up := f.upload()
	up.Next = cut
	f.receive(t, up)
	f.at(now.Add(time.Hour)) // 주기(24시간) 안이어도 다음 실행이 이어 읽는다
	got, _ = f.svc.Targets(ctx, "")
	if len(got) != 1 || got[0].Since != since || got[0].Before != cut {
		t.Fatalf("targets after the cap %+v, want since %s before %s", got, since, cut)
	}
	// 이어 받은 글(40일 전)은 기간 검사(56일)를 통과해 저장된다.
	old := Upload{RunID: "run-2", MemberID: f.member.ID, Messages: []Incoming{in(ts(40, 3), "지난달 회고에서 테스트를 먼저 쓰자고 했어요")}}
	if p := f.receive(t, old); p.Fetched != 1 || p.New != 1 || p.Days < 56 {
		t.Fatalf("resumed pull %+v", p)
	}
	if r, _ := f.st.SlackResumeOf(ctx, f.member.ID); r != nil {
		t.Fatalf("the range is read to the end but stays open %+v", r)
	}
	f.at(now.Add(2 * time.Hour))
	if got, _ = f.svc.Targets(ctx, ""); len(got) != 0 {
		t.Fatalf("read to the end, still within the interval: %+v", got)
	}
	f.at(now.Add(26 * time.Hour))
	got, _ = f.svc.Targets(ctx, "")
	if want := dayBack(now.Add(26*time.Hour), 7); len(got) != 1 || got[0].Since != want || got[0].Before != "" {
		t.Fatalf("targets after the backfill %+v, want since %s", got, want)
	}
}

// 속도 제한 등으로 못 읽으면 다음 실행이 바로 다시 읽는다(전에는 주기 24시간을 기다렸다).
func TestFailedReadIsRetriedNextRun(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	f.receive(t, Upload{RunID: "run-1", MemberID: f.member.ID, Messages: []Incoming{}, Error: "slack_rate_limited"})
	f.at(now.Add(time.Hour))
	got, _ := f.svc.Targets(ctx, "")
	if want := dayBack(now, 7); len(got) != 1 || got[0].Since != want {
		t.Fatalf("targets after a rate-limited read %+v, want since %s", got, want)
	}
	f.receive(t, Upload{RunID: "run-2", MemberID: f.member.ID, Messages: []Incoming{in(ts(1, 1), "오늘 배포는 오후에 할게요")}})
	f.at(now.Add(2 * time.Hour))
	if got, _ = f.svc.Targets(ctx, ""); len(got) != 0 {
		t.Fatalf("read again, still listed %+v", got)
	}
	// 슬랙이 모르는 사람이면 이어 받기를 닫는다(매시간 다시 부르지 않음).
	f.at(now.Add(30 * time.Hour))
	f.receive(t, Upload{RunID: "run-3", MemberID: f.member.ID, Messages: []Incoming{}, Error: "slack_user_not_found"})
	if r, _ := f.st.SlackResumeOf(ctx, f.member.ID); r != nil {
		t.Fatalf("user not found keeps the range %+v", r)
	}
}

// 평소 수집(7일)이 상한에 걸리면 남은 앞부분을 다음 실행이 이어 읽는다. 범위 밖 next 는 끝까지 읽은 것으로 본다.
func TestRegularReadAtTheCapContinues(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	cut := dayBack(now, 3)
	up := f.upload()
	up.Next = cut
	f.receive(t, up)
	r, _ := f.st.SlackResumeOf(ctx, f.member.ID)
	if r == nil || r.Reason != store.ResumeCap || r.ReadBefore == nil || *r.ReadBefore != cut {
		t.Fatalf("resume after the cap %+v", r)
	}
	f.at(now.Add(time.Hour))
	bad := Upload{RunID: "run-2", MemberID: f.member.ID, Messages: []Incoming{in(ts(4, 9), "어제 장애 정리했어요")}, Next: dayBack(now, 30)}
	f.receive(t, bad)
	if r, _ := f.st.SlackResumeOf(ctx, f.member.ID); r != nil {
		t.Fatalf("a next before the first day keeps the range %+v", r)
	}
}

// 열린 범위도 일주일 안에 못 읽으면 저절로 닫힌다.
func TestResumeExpires(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if err := f.st.StartBackfill(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	f.at(now.Add(store.SlackResumeWindow + time.Hour))
	got, _ := f.svc.Targets(ctx, "")
	if want := dayBack(now.Add(store.SlackResumeWindow+time.Hour), 7); len(got) != 1 || got[0].Since != want || got[0].Before != "" {
		t.Fatalf("targets after the window %+v, want since %s", got, want)
	}
}

// 이어 받는 팀원은 한 실행에 여러 묶음(ResumeChunks)을 받고, 지점은 날짜와 ts 로 남는다(029).
// 같은 끝 날에 더 오래된 ts 로 오면 앞으로 간 것이고, ts 없이 같은 날이면 끝까지 읽은 것으로 본다.
// 같은 실행(runId)의 두 번째 묶음도 받는다(주기 안).
func TestResumeChunksAndTSPoint(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	if err := f.st.StartBackfill(ctx, f.member.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.svc.Targets(ctx, "")
	if len(got) != 1 || got[0].Chunks != ResumeChunks || got[0].BeforeTS != "" {
		t.Fatalf("targets of an open range %+v", got)
	}
	cut, cutTS := dayBack(now, 2), ts(3, 7)
	up := f.upload()
	up.Next, up.NextTS = cut, cutTS
	f.receive(t, up)
	got, _ = f.svc.Targets(ctx, "")
	if len(got) != 1 || got[0].Before != cut || got[0].BeforeTS != cutTS {
		t.Fatalf("targets after the first chunk %+v", got)
	}
	// 같은 실행의 두 번째 묶음: 같은 끝 날, 더 오래된 ts → 앞으로.
	second := Upload{RunID: "run-1", MemberID: f.member.ID, Messages: []Incoming{in(ts(3, 5), "지난주 장애 회고 정리해 둘게요")}, Next: cut, NextTS: ts(3, 5)}
	if p := f.receive(t, second); p.Fetched != 1 {
		t.Fatalf("second chunk %+v", p)
	}
	if r, _ := f.st.SlackResumeOf(ctx, f.member.ID); r == nil || r.ReadBeforeTS == nil || *r.ReadBeforeTS != ts(3, 5) {
		t.Fatalf("resume after the second chunk %+v", r)
	}
	// ts 가 더 오래되지 않았으면(진행 없음) 끝까지 읽은 것으로 보고 닫는다.
	f.receive(t, Upload{RunID: "run-1", MemberID: f.member.ID, Messages: []Incoming{}, Next: cut, NextTS: ts(1, 1)})
	if r, _ := f.st.SlackResumeOf(ctx, f.member.ID); r != nil {
		t.Fatalf("no progress keeps the range %+v", r)
	}
	if !TSBefore("1700000000.000009", "1700000000.00001") || TSBefore("1700000001.0", "1700000000.999999") || !TSBefore("999999999.9", "1000000000.0") {
		t.Fatal("TSBefore order")
	}
}
