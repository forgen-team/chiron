package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/slackpull"
)

// 가짜 슬랙(httptest)으로만: 속도 제한(429 + Retry-After), 두 사람, 56일 되긁기와 이어 받기.

const (
	taejung  = "U0TAEJUNG1"
	minkyung = "U0MINKYNG1"
)

// pagedSlack answers users.info for any user and search.messages with total
// channel messages per user (newest first, 100 per page, one per hour back
// from now), and refuses calls with 429 + Retry-After while limit says so.
type pagedSlack struct {
	mu    sync.Mutex
	total map[string]int
	// limit(method, call number of that method) → Retry-After value to answer 429 with ("" = answer normally).
	limit  func(method string, n int) string
	calls  map[string]int
	log    []string // "method user page" in call order
	querys []string
}

func (f *pagedSlack) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		method := strings.TrimPrefix(r.URL.Path, "/")
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.calls == nil {
			f.calls = map[string]int{}
		}
		f.calls[method]++
		if f.limit != nil {
			if ra := f.limit(method, f.calls[method]); ra != "" {
				if ra != "-" {
					w.Header().Set("Retry-After", ra)
				}
				w.WriteHeader(http.StatusTooManyRequests)
				f.log = append(f.log, method+" 429")
				return
			}
		}
		switch method {
		case "users.info":
			user := r.PostForm.Get("user")
			f.log = append(f.log, "users.info "+user)
			fmt.Fprintf(w, `{"ok":true,"user":{"id":%q,"is_bot":false,"deleted":false}}`, user)
		case "search.messages":
			q := r.PostForm.Get("query")
			f.querys = append(f.querys, q)
			user := strings.TrimSuffix(strings.TrimPrefix(strings.Fields(q)[0], "from:<@"), ">")
			page, _ := strconv.Atoi(r.PostForm.Get("page"))
			f.log = append(f.log, "search "+user+" "+strconv.Itoa(page))
			// i번째 글은 i시간 전(최신부터). before:<날> 이 있으면 그 날 0시 전 글만.
			var idx []int
			for i := range f.total[user] {
				if b, ok := beforeDay(q); !ok || now.Add(-time.Duration(i)*time.Hour).Before(b) {
					idx = append(idx, i)
				}
			}
			pages := (len(idx) + 99) / 100
			matches := []map[string]any{}
			for _, i := range idx[min((page-1)*100, len(idx)):min(page*100, len(idx))] {
				matches = append(matches, match(msgTS(i), "C0DEV0001", "dev", user, "글 "+strconv.Itoa(i), nil))
			}
			b, _ := json.Marshal(matches)
			fmt.Fprintf(w, `{"ok":true,"messages":{"matches":%s,"paging":{"pages":%d,"page":%d}}}`, b, pages, page)
		default:
			fmt.Fprint(w, `{"ok":false,"error":"unknown_method"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

// msgTS is the ts of the i-th message of pagedSlack (i hours before now).
func msgTS(i int) string {
	return fmt.Sprintf("%d.%06d", now.Add(-time.Duration(i)*time.Hour).Unix(), i)
}

// beforeDay reads before:YYYY-MM-DD of a search query (local midnight).
func beforeDay(q string) (time.Time, bool) {
	for _, f := range strings.Fields(q) {
		if d, ok := strings.CutPrefix(f, "before:"); ok {
			t, err := time.ParseInLocation("2006-01-02", d, time.Local)
			return t, err == nil
		}
	}
	return time.Time{}, false
}

// sleeps records the waits instead of waiting.
type sleeps struct{ got []time.Duration }

func (s *sleeps) sleep(_ context.Context, d time.Duration) error {
	s.got = append(s.got, d)
	return nil
}

func twoMembers(since, before string) []slackpull.Target {
	return []slackpull.Target{
		{MemberID: "m1", SlackUser: taejung, Since: since, Before: before},
		{MemberID: "m2", SlackUser: minkyung, Since: since, Before: before},
	}
}

func uploadedBy(f *fakeChiron) map[string]int {
	out := map[string]int{}
	for _, u := range f.uploads {
		out[u.MemberID] += len(u.Messages)
	}
	return out
}

func lastPart(f *fakeChiron, member string) slackpull.Upload {
	var last slackpull.Upload
	for _, u := range f.uploads {
		if u.MemberID == member {
			last = u
		}
	}
	return last
}

// 429 + Retry-After 를 지켜 기다렸다 이어 받는다: 두 번째 사람도 끝까지 받고, 실행은 실패가 아니다.
func TestRateLimitWaitsRetryAfterAndContinues(t *testing.T) {
	slack := &pagedSlack{total: map[string]int{taejung: 150, minkyung: 120}, limit: func(method string, n int) string {
		if method == "search.messages" && (n == 2 || n == 3) { // 두 번째 검색(민경 1쪽)에서 두 번 연속 거절
			return "7"
		}
		return ""
	}}
	chiron := &fakeChiron{targets: twoMembers("2026-10-01", "")}
	waits := &sleeps{}
	s := &Slack{Base: slack.server(t), token: slackToken, sleep: waits.sleep}
	sum, err := collect(context.Background(), &Chiron{Target: chiron.server(t), token: chironToken}, s, "run-1", now, "")
	if err != nil || sum.Failed != 0 || sum.MemberError != "" {
		t.Fatalf("collect %+v %v", sum, err)
	}
	if got := uploadedBy(chiron); got["m1"] != 150 || got["m2"] != 120 || sum.Uploaded != 270 {
		t.Fatalf("uploaded %v (%d)", got, sum.Uploaded)
	}
	if len(waits.got) != 2 || waits.got[0] != 7*time.Second || waits.got[1] != 7*time.Second {
		t.Fatalf("waits %v, want Retry-After 7s twice", waits.got)
	}
	for _, m := range []string{"m1", "m2"} {
		if p := lastPart(chiron, m); p.Next != "" || p.Error != "" {
			t.Fatalf("%s read to the end but %+v", m, p)
		}
	}
}

// 진짜 타이머로도 Retry-After(1초)를 기다린다. Retry-After 가 없으면 기본 30초를 기다린다.
func TestRateLimitRealWaitAndDefault(t *testing.T) {
	slack := &pagedSlack{total: map[string]int{taejung: 3}, limit: func(method string, n int) string {
		if method == "users.info" && n == 1 {
			return "1"
		}
		return ""
	}}
	s := &Slack{Base: slack.server(t), token: slackToken}
	start := time.Now()
	if _, err := s.UserInfo(context.Background(), taejung); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < time.Second {
		t.Fatalf("did not wait Retry-After: %v", d)
	}
	none := &pagedSlack{total: map[string]int{}, limit: func(method string, n int) string {
		if n == 1 {
			return "-" // 429 without Retry-After
		}
		return ""
	}}
	waits := &sleeps{}
	s = &Slack{Base: none.server(t), token: slackToken, sleep: waits.sleep}
	if _, err := s.UserInfo(context.Background(), taejung); err != nil || len(waits.got) != 1 || waits.got[0] != defaultRetryWait {
		t.Fatalf("default wait %v %v", waits.got, err)
	}
}

// 기다릴 시간이 한 실행의 예산(10분)을 넘으면 기다리지 않고 slack_rate_limited 로 끝낸다(서버가 다음 실행에 다시 읽는다).
// 한 사람이 막혀도 다른 사람은 받는다.
func TestRateLimitOverBudgetFailsOnlyThatMember(t *testing.T) {
	slack := &pagedSlack{total: map[string]int{taejung: 50, minkyung: 50}, limit: func(method string, n int) string {
		if method == "search.messages" && n == 1 { // 태정 1쪽
			return "900"
		}
		return ""
	}}
	chiron := &fakeChiron{targets: twoMembers("2026-10-01", "")}
	waits := &sleeps{}
	s := &Slack{Base: slack.server(t), token: slackToken, sleep: waits.sleep}
	sum, err := collect(context.Background(), &Chiron{Target: chiron.server(t), token: chironToken}, s, "run-1", now, "")
	if err != nil || sum.Failed != 1 || sum.MemberError != "slack_rate_limited" || len(waits.got) != 0 {
		t.Fatalf("collect %+v %v waits %v", sum, err, waits.got)
	}
	if p := lastPart(chiron, "m1"); p.Error != "slack_rate_limited" || len(p.Messages) != 0 {
		t.Fatalf("m1 %+v", p)
	}
	if got := uploadedBy(chiron); got["m2"] != 50 {
		t.Fatalf("m2 got %v", got)
	}
}

// 두 사람을 쪽 단위로 번갈아 읽고, 둘 다 팀원별 상한(200)까지 받는다. 남은 글이 있으면 이어 받을 날(next)을 올린다.
func TestTwoMembersReadInTurnsUpToTheCap(t *testing.T) {
	slack := &pagedSlack{total: map[string]int{taejung: 450, minkyung: 230}}
	chiron := &fakeChiron{targets: twoMembers("2026-10-01", "")}
	s := &Slack{Base: slack.server(t), token: slackToken}
	sum, err := collect(context.Background(), &Chiron{Target: chiron.server(t), token: chironToken}, s, "run-1", now, "")
	if err != nil || sum.Failed != 0 {
		t.Fatalf("collect %+v %v", sum, err)
	}
	want := []string{"users.info " + taejung, "users.info " + minkyung, "search " + taejung + " 1", "search " + minkyung + " 1",
		"search " + taejung + " 2", "search " + minkyung + " 2"}
	if strings.Join(slack.log, ",") != strings.Join(want, ",") {
		t.Fatalf("call order\n got %v\nwant %v", slack.log, want)
	}
	if got := uploadedBy(chiron); got["m1"] != slackpull.MaxMessages || got["m2"] != slackpull.MaxMessages {
		t.Fatalf("uploaded %v", got)
	}
	// 200번째 글은 199시간 전: 그 다음 날부터 앞(그 날 포함)을 다음 실행이 읽는다.
	oldest := now.Add(-199 * time.Hour)
	wantNext := oldest.AddDate(0, 0, 1).Format("2006-01-02")
	for _, m := range []string{"m1", "m2"} {
		if p := lastPart(chiron, m); p.Next != wantNext || p.NextTS != msgTS(199) {
			t.Fatalf("%s next %q %q, want %s %s", m, p.Next, p.NextTS, wantNext, msgTS(199))
		}
	}
	if len(chiron.uploads) != 2 { // Chunks 없음 = 한 실행에 한 묶음
		t.Fatalf("uploads %d", len(chiron.uploads))
	}
}

// 이어 받는 팀원(Chunks)은 한 실행에서 묶음을 여러 번 받는다. 두 번째 묶음부터는 이미 읽은 글(ts 이후)을 상한에 세지 않고
// 건너뛰어, 중복 없이 끝까지 받는다. 평소 팀원은 한 묶음만.
func TestResumeChunksInOneRun(t *testing.T) {
	slack := &pagedSlack{total: map[string]int{taejung: 450, minkyung: 230}}
	targets := twoMembers("2026-10-01", "")
	targets[0].Chunks = slackpull.ResumeChunks
	chiron := &fakeChiron{targets: targets}
	s := &Slack{Base: slack.server(t), token: slackToken}
	sum, err := collect(context.Background(), &Chiron{Target: chiron.server(t), token: chironToken}, s, "run-1", now, "")
	if err != nil || sum.Failed != 0 || sum.Uploaded != 450+slackpull.MaxMessages {
		t.Fatalf("collect %+v %v", sum, err)
	}
	seen, pulls := map[string]bool{}, 0
	for _, u := range chiron.uploads {
		if u.MemberID != "m1" {
			continue
		}
		pulls++
		for _, m := range u.Messages {
			if seen[m.TS] {
				t.Fatalf("message %s uploaded twice", m.TS)
			}
			seen[m.TS] = true
		}
	}
	if len(seen) != 450 || pulls != 3 {
		t.Fatalf("m1 got %d messages in %d uploads, want 450 in 3", len(seen), pulls)
	}
	if p := lastPart(chiron, "m1"); p.Next != "" || p.NextTS != "" {
		t.Fatalf("m1 read to the end but %+v", p)
	}
	if p := lastPart(chiron, "m2"); p.Next == "" || uploadedBy(chiron)["m2"] != slackpull.MaxMessages {
		t.Fatalf("m2 (no chunks) %+v", p)
	}
	info := 0
	for _, l := range slack.log {
		if strings.HasPrefix(l, "users.info "+taejung) {
			info++
		}
	}
	if info != 1 {
		t.Fatalf("users.info of m1 %d times", info)
	}
}

// 56일 되긁기의 이어 받기: 서버가 준 범위(since·before)로 찾고, 한 날에 상한보다 많으면 그 날을 건너뛰어 꼭 앞으로 간다.
func TestFiftySixDayRangeQuery(t *testing.T) {
	since := now.AddDate(0, 0, -56).Format("2006-01-02")
	before := now.AddDate(0, 0, -20).Format("2006-01-02")
	slack := &pagedSlack{total: map[string]int{taejung: 10, minkyung: 0}}
	chiron := &fakeChiron{targets: twoMembers(since, before)}
	s := &Slack{Base: slack.server(t), token: slackToken}
	if _, err := collect(context.Background(), &Chiron{Target: chiron.server(t), token: chironToken}, s, "run-1", now, ""); err != nil {
		t.Fatal(err)
	}
	wantQ := "from:<@" + taejung + "> after:" + now.AddDate(0, 0, -57).Format("2006-01-02") + " before:" + before
	if len(slack.querys) == 0 || slack.querys[0] != wantQ {
		t.Fatalf("query %v, want %q", slack.querys, wantQ)
	}
	if p := lastPart(chiron, "m2"); p.Error != "" || len(p.Messages) != 0 || p.Next != "" {
		t.Fatalf("empty member %+v", p)
	}
	// continueAt: 가장 오래 읽은 글의 다음 날 전 + 그 글의 ts. 모두 건너뛰었으면 그 날 0시 전으로(진행 보장). 첫날 이하면 끝.
	day := time.Date(2026, 11, 1, 15, 0, 0, 0, time.Local)
	ts := fmt.Sprintf("%d.000100", day.Unix())
	r := &memberRead{t: slackpull.Target{Since: "2026-10-01", Before: "2026-11-02", BeforeTS: ts}, oldest: fmt.Sprintf("%d.000001", day.Add(-time.Hour).Unix())}
	if n, nts := continueAt(r); n != "2026-11-02" || nts != r.oldest {
		t.Fatalf("next %s %s", n, nts)
	}
	r = &memberRead{t: r.t, skipped: 500}
	if n, nts := continueAt(r); n != "2026-11-01" || nts != "" {
		t.Fatalf("next after skipping all %s %q", n, nts)
	}
	r = &memberRead{t: slackpull.Target{Since: "2026-11-02"}, oldest: ts}
	if n, _ := continueAt(r); n != "" {
		t.Fatalf("next at the first day %s", n)
	}
	for _, bad := range []slackpull.Target{{MemberID: "m1", SlackUser: taejung, Since: since, Before: "11/02"},
		{MemberID: "m1", SlackUser: taejung, Since: since, Before: "2026-11-02", BeforeTS: "x"}} {
		if r := readMembers(context.Background(), s, []slackpull.Target{bad}, false); r[0].code != "collector_error" {
			t.Fatalf("bad range %+v", r[0])
		}
	}
}
