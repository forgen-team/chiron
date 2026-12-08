package collector

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

const owner = "U0OWNER01"

func dirUser(id, real string, extra map[string]any) map[string]any {
	u := map[string]any{"id": id, "name": strings.ToLower(id), "real_name": real, "profile": map[string]any{"real_name": real}}
	for k, v := range extra {
		u[k] = v
	}
	return u
}

// peopleSlack: auth.test, two users.list pages (bots, deleted, guests, an app
// user, an invitation, Slackbot and the owner mixed in) and the two mention
// searches with DMs, a bot and other people's text mixed in.
func peopleSlack(t *testing.T) *fakeSlack {
	return &fakeSlack{answer: func(method string, form url.Values) (int, string) {
		switch method {
		case "auth.test":
			return 200, `{"ok":true,"user_id":"` + owner + `","team":"acme","url":"https://acme.slack.com/"}`
		case "users.list":
			var members []map[string]any
			next := ""
			if form.Get("cursor") == "" {
				next = "c2"
				minsu := dirUser("U0MINSU01", "김민수", nil)
				minsu["profile"] = map[string]any{"real_name": "김민수", "display_name": "민수", "title": "백엔드 개발자",
					"email": "minsu@acme.test", "image_72": "https://avatars.slack-edge.com/minsu_72.png"}
				members = []map[string]any{
					dirUser(owner, "나", nil), dirUser("U0JIEUN01", "이지은", nil), minsu,
					dirUser("U0BOT0001", "배포봇", map[string]any{"is_bot": true}),
					dirUser("U0GONE001", "떠난 사람", map[string]any{"deleted": true}),
					dirUser("U0GUEST01", "외주 게스트", map[string]any{"is_restricted": true}),
					dirUser("U0SINGLE1", "한 채널 게스트", map[string]any{"is_ultra_restricted": true}),
					dirUser("U0APPUSR1", "앱 사용자", map[string]any{"is_app_user": true}),
					dirUser("U0INVITE1", "초대만", map[string]any{"is_invited_user": true}),
					dirUser("USLACKBOT", "Slackbot", nil),
				}
			} else if form.Get("cursor") == "c2" {
				hana := map[string]any{"id": "U0HANA001", "name": "hana", "profile": map[string]any{}}
				members = []map[string]any{hana}
			} else {
				t.Errorf("users.list cursor %q", form.Get("cursor"))
			}
			b, _ := json.Marshal(members)
			return 200, `{"ok":true,"members":` + string(b) + `,"response_metadata":{"next_cursor":"` + next + `"}}`
		case "search.messages":
			q := form.Get("query")
			var matches []map[string]any
			switch {
			case strings.HasPrefix(q, "from:<@"+owner+">"):
				dm := match(stamp(3, 3), "D0DIRECT1", "D0DIRECT1", owner, "<@U0MINSU01> DM비밀", nil)
				dm["channel"].(map[string]any)["is_im"] = true
				matches = []map[string]any{
					match(stamp(1, 1), "C0DEV0001", "dev", owner, "<@U0JIEUN01> <@U0MINSU01|민수> 배포 비밀문구A", nil),
					match(stamp(2, 2), "C0DEV0001", "dev", owner, "<@U0JIEUN01> <@U0JIEUN01> 두 번 불러도 한 번", nil),
					dm,
					match(stamp(4, 4), "C0DEV0001", "dev", owner, "<@U0GUEST01> 게스트는 안 셈", nil),
				}
			case strings.HasPrefix(q, "<@"+owner+">"):
				mpim := match(stamp(5, 5), "G0GROUP01", "mpdm-a--b-1", "U0HANA001", "<@"+owner+"> 그룹 DM", nil)
				mpim["channel"].(map[string]any)["is_mpim"] = true
				matches = []map[string]any{
					match(stamp(1, 6), "C0DEV0001", "dev", "U0MINSU01", "<@"+owner+"> 확인 부탁 비밀문구B", nil),
					match(stamp(2, 7), "C0OPS0001", "ops", "U0MINSU01", "<@"+owner+"> 한 번 더", nil),
					match(stamp(3, 8), "C0DEV0001", "dev", "", "<@"+owner+"> 봇 알림", map[string]any{"bot_id": "B01", "subtype": "bot_message"}),
					match(stamp(4, 9), "C0DEV0001", "dev", owner, "<@"+owner+"> 나 자신", nil),
					mpim,
				}
			default:
				t.Errorf("unexpected search %q", q)
			}
			b, _ := json.Marshal(matches)
			return 200, `{"ok":true,"messages":{"matches":` + string(b) + `,"paging":{"pages":1,"page":1}}}`
		}
		return 200, `{"ok":false,"error":"unknown_method"}`
	}}
}

// 하루 한 번(서버가 due): 워크스페이스 사람만 올리고, 서로 부른 횟수는 상대·방향·횟수·기간만 — 본문은 올리지 않는다.
func TestSyncPeople(t *testing.T) {
	slack := peopleSlack(t)
	chiron := &fakeChiron{targets: []slackpull.Target{}, people: slackpull.PeopleDue{Due: true, Days: 90}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	code, out, errOut := e.run(t)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	for _, m := range slack.methods {
		if !allowedMethods[m] {
			t.Errorf("called slack method %s", m)
		}
	}
	if got := strings.Join(slack.methods, ","); got != "auth.test,users.list,users.list,search.messages,search.messages" {
		t.Fatalf("slack calls %s", got)
	}
	// 기간: 최근 90일(after: 는 그 전날)
	for _, f := range slack.forms[3:] {
		if !strings.HasSuffix(f.Get("query"), " after:2026-08-27") {
			t.Errorf("search query %q", f.Get("query"))
		}
	}
	if len(chiron.peopleParts) != 1 || chiron.peopleParts[0].More || chiron.peopleParts[0].RunID == "" {
		t.Fatalf("people parts %+v", chiron.peopleParts)
	}
	ids := []string{}
	for _, p := range chiron.peopleParts[0].People {
		ids = append(ids, p.ID)
	}
	if strings.Join(ids, ",") != "U0JIEUN01,U0MINSU01,U0HANA001" {
		t.Fatalf("people %v (bots, deleted, guests, app users, invitations, Slackbot and the owner left out)", ids)
	}
	minsu := chiron.peopleParts[0].People[1]
	if minsu != (store.SlackPerson{ID: "U0MINSU01", Name: "김민수", DisplayName: "민수", Title: "백엔드 개발자", Email: "minsu@acme.test",
		ImageURL: "https://avatars.slack-edge.com/minsu_72.png"}) || chiron.peopleParts[0].People[2].Name != "hana" {
		t.Fatalf("person fields %+v / %+v", minsu, chiron.peopleParts[0].People[2])
	}
	if len(chiron.mentions) != 1 {
		t.Fatalf("mention uploads %+v", chiron.mentions)
	}
	up := chiron.mentions[0]
	if up.Since != "2026-08-28" || up.Until != "2026-11-26" {
		t.Fatalf("period %s ~ %s", up.Since, up.Until)
	}
	got := []string{}
	for _, c := range up.Counts {
		got = append(got, c.User+" "+c.Direction+" "+itoa(c.Times))
	}
	sort.Strings(got)
	if strings.Join(got, ",") != "U0JIEUN01 out 2,U0MINSU01 in 2,U0MINSU01 out 1" {
		t.Fatalf("counts %v (DM·그룹 DM·봇·게스트·나 자신은 안 셈, 한 메시지에서 한 사람은 한 번)", got)
	}
	for _, raw := range chiron.raw {
		for _, secret := range []string{"비밀문구", "DM비밀", "확인 부탁", "두 번 불러도", "text", slackToken} {
			if strings.Contains(raw, secret) {
				t.Errorf("upload carries %q: %s", secret, raw)
			}
		}
	}
	if !strings.Contains(out, "슬랙 사용자 3명(서로 부른 사람 2명)") {
		t.Fatalf("log line %q", out)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// 서버가 due 를 안 주면(옛 서버·이미 받음·꺼짐) 사람 목록을 읽지 않는다.
func TestSyncPeopleOnlyWhenDue(t *testing.T) {
	slack := peopleSlack(t)
	chiron := &fakeChiron{targets: []slackpull.Target{}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	if code, out, errOut := e.run(t); code != 0 || len(slack.methods) != 0 || len(chiron.peopleParts) != 0 || strings.Contains(out, "슬랙 사용자") {
		t.Fatalf("exit %d slack %v parts %d\n%s%s", code, slack.methods, len(chiron.peopleParts), out, errOut)
	}
}

// users.list 가 막히면(범위 없음) 그 코드만 남기고 종료 코드 1, 아무것도 올리지 않는다.
func TestSyncPeopleSlackError(t *testing.T) {
	slack := &fakeSlack{answer: func(method string, _ url.Values) (int, string) {
		if method == "auth.test" {
			return 200, `{"ok":true,"user_id":"` + owner + `"}`
		}
		return 200, `{"ok":false,"error":"missing_scope"}`
	}}
	chiron := &fakeChiron{targets: []slackpull.Target{}, people: slackpull.PeopleDue{Due: true, Days: 90}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	code, out, _ := e.run(t)
	if code != 1 || !strings.Contains(out, "슬랙 사용자 목록 못 받음(slack_auth)") || len(chiron.peopleParts) != 0 || len(chiron.mentions) != 0 {
		t.Fatalf("exit %d parts %d mentions %d\n%s", code, len(chiron.peopleParts), len(chiron.mentions), out)
	}
}

// 사람이 많으면 조각(≤ 900KB·≤ MaxPeoplePart명)으로 나눠 올리고 마지막 조각만 more 가 없다.
func TestUploadPeopleInParts(t *testing.T) {
	chiron := &fakeChiron{}
	c := &Chiron{Target: chiron.server(t), token: chironToken}
	people := make([]store.SlackPerson, slackpull.MaxPeoplePart+10)
	for i := range people {
		people[i] = store.SlackPerson{ID: "U0P" + strings.Repeat("0", 6) + itoa(i), Name: strings.Repeat("가", 150), Title: strings.Repeat("나", 150)}
	}
	if err := uploadPeople(t.Context(), c, "r1", people); err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, p := range chiron.peopleParts {
		if p.More != (i < len(chiron.peopleParts)-1) || p.RunID != "r1" || len(p.People) > slackpull.MaxPeoplePart {
			t.Fatalf("part %d more=%v n=%d", i, p.More, len(p.People))
		}
		total += len(p.People)
	}
	if len(chiron.peopleParts) < 2 || total != len(people) {
		t.Fatalf("%d parts, %d people", len(chiron.peopleParts), total)
	}
	for _, raw := range chiron.raw {
		if len(raw) > slackpull.MaxUploadBytes {
			t.Fatalf("a part of %d bytes", len(raw))
		}
	}
}

// 슬랙 토큰 직접 입력: --slack-token-file(chmod 600 만) → CHIRON_SLACK_TOKEN 순서.
func TestSlackTokenSources(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "slack-token")
	if err := os.WriteFile(file, []byte("xox"+"p-from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		src  slackTokenSource
		env  string
		want string
	}{
		{slackTokenSource{file: file}, "xox" + "p-from-env", "xox" + "p-from-file"},
		{slackTokenSource{}, "xox" + "p-from-env", "xox" + "p-from-env"},
	}
	for _, c := range cases {
		if got, err := c.src.read(c.env); err != nil || got != c.want {
			t.Errorf("%+v env=%q: %q %v", c.src, c.env, got, err)
		}
	}
	if _, err := (slackTokenSource{}).read("not a token"); err == nil || strings.Contains(err.Error(), "not a token") {
		t.Errorf("bad env token: %v", err)
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (slackTokenSource{file: file}).read(""); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("group-readable token file: %v", err)
	}
	if err := os.WriteFile(file, []byte("xoxp-a xoxp-b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (slackTokenSource{file: file}).read(""); err == nil || strings.Contains(err.Error(), "xoxp-a") {
		t.Errorf("two tokens: %v", err)
	}
}

// 수집 한 번이 토큰 파일·환경 변수로도 돈다. 주기 작업에는 파일 경로만 넘기고(환경 변수·토큰은 plist 에 안 씀).
func TestCollectWithDirectToken(t *testing.T) {
	slack, chiron := standardSlack(), &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	e.takeSlackToken(t)
	e.o.Getenv = func(k string) string {
		if k == SlackTokenEnv {
			return "xox" + "p-env-token"
		}
		return ""
	}
	if code, out, errOut := e.run(t); code != 0 || slack.auth[0] != "Bearer xox"+"p-env-token" {
		t.Fatalf("env: exit %d %v\n%s%s", code, slack.auth, out, errOut)
	}
	file := filepath.Join(t.TempDir(), "tok")
	if err := os.WriteFile(file, []byte("xox"+"p-file-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := launchctl
	launchctl = func(...string) error { return nil }
	t.Cleanup(func() { launchctl = old })
	code, out, errOut := e.run(t, "--install-agent", "--slack-token-file", file)
	if code != 0 {
		t.Fatalf("install: %d %s%s", code, out, errOut)
	}
	plist, err := os.ReadFile(agentPath(e.o.Home))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist), "<string>--slack-token-file</string>") || strings.Contains(string(plist), "xoxp-") {
		t.Fatalf("plist:\n%s", plist)
	}
	if code, out, _ := e.run(t, "--install-agent"); code != 0 || !strings.Contains(out, SlackTokenEnv) {
		t.Fatalf("env-only install should warn: %d %s", code, out)
	}
}
