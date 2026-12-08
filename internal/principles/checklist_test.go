package principles

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/extract"
	"github.com/forgen-team/chiron/internal/feedbackdraft"
	httpapi "github.com/forgen-team/chiron/internal/http"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
	"github.com/go-chi/chi/v5"
)

// ---- helpers ----

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}

type app struct {
	st     *store.SQLiteStore
	h      http.Handler
	dbPath string
}

func newApp(t *testing.T) app {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chiron.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := httpapi.NewRouter(httpapi.RouterDependencies{Store: st, Team: st, Work: st,
		Meetings: &httpapi.MeetingDependencies{Store: st, Pseudonyms: st},
		Data:     &httpapi.DataDependencies{Signals: st, Data: st, Migrations: migrations.Files}})
	return app{st: st, h: h, dbPath: path}
}

func (a app) call(t *testing.T, method, target, body string) []byte {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "127.0.0.1:4720"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("%s %s: %d %s", method, target, rec.Code, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func (a app) addMember(t *testing.T, name string) string {
	t.Helper()
	var m struct{ ID string }
	body := `{"displayName":"` + name + `","startedWithAt":"2020-01-01","principlesAck":true}`
	if err := json.Unmarshal(a.call(t, http.MethodPost, "/v1/members", body), &m); err != nil {
		t.Fatal(err)
	}
	return m.ID
}

// sourceFiles walks dir (relative to the repo) for non-test files with ext.
func sourceFiles(t *testing.T, dir string, exts ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	root := filepath.Join(repoRoot(t), dir)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == "dist" || d.Name() == "__tests__") {
			return filepath.SkipDir
		}
		if d.IsDir() || strings.HasSuffix(path, "_test.go") || strings.Contains(path, ".test.") {
			return nil
		}
		for _, e := range exts {
			if strings.HasSuffix(path, e) {
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(repoRoot(t), path)
				out[filepath.ToSlash(rel)] = string(b)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// requireTest fails unless the named guard test exists in pkgDir and runs in
// the default build (no build tags, the public build) — deleting a guard, or
// moving it behind a build tag, must break this checklist too.
func requireTest(t *testing.T, pkgDir, name string) {
	t.Helper()
	requireTestIn(t, pkgDir, name, nil)
}

// requireTaggedTest is requireTest for a guard of code that exists only with
// the build tags (호스트 모드 빌드: witems, slackmcp). It must run in a build
// with those tags — `make test` runs go test once without tags and once with
// -tags witems.
func requireTaggedTest(t *testing.T, pkgDir, name string, tags ...string) {
	t.Helper()
	requireTestIn(t, pkgDir, name, tags)
}

func requireTestIn(t *testing.T, pkgDir, name string, tags []string) {
	t.Helper()
	dir := filepath.Join(repoRoot(t), pkgDir)
	pkgs, err := parser.ParseDir(token.NewFileSet(), dir, func(fi fs.FileInfo) bool {
		return strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := build.Default
	ctx.BuildTags = tags
	for _, p := range pkgs {
		for path, f := range p.Files {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == name {
					if ok, err := ctx.MatchFile(dir, filepath.Base(path)); err != nil || !ok {
						t.Errorf("guard test %s.%s is not in the build with tags %v (%s: build constraint)", pkgDir, name, tags, filepath.Base(path))
					}
					return
				}
			}
		}
	}
	t.Errorf("guard test %s.%s is missing", pkgDir, name)
}

// ---- checklist ----

// 1. 사람 간 순위·점수·정렬 화면이 없다(배분·홈·목록 모두 이름순).
// 팀원 추가의 슬랙 기본 추천(서로 부른 횟수 순)은 팀원 비교·순위가 아니라
// 아직 팀원이 아닌 사람의 " 후보 목록"이라 이 원칙과 분리해 허용한다 — 그 경계는
// TestSuggestionCountsStayOnSuggestions 가 강제한다(숫자는 추천 응답·추천 화면에만).
func TestNoRankingOrScore(t *testing.T) {
	a := newApp(t)
	routes, ok := a.h.(chi.Routes)
	if !ok {
		t.Fatal("router is not chi.Routes")
	}
	banned := regexp.MustCompile(`(?i)rank|score|leader|compare|best|worst|top`)
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if banned.MatchString(route) {
			t.Errorf("route %s %s looks like a ranking/score API", method, route)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"하늘", "가람", "나래"} {
		a.addMember(t, n)
	}
	want := []string{"가람", "나래", "하늘"}
	for _, target := range []string{"/v1/members", "/v1/today"} {
		body := a.call(t, http.MethodGet, target, "")
		if got := namesInOrder(body, want); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s order %v, want by name %v", target, got, want)
		}
		if k := regexp.MustCompile(`"(?i)[a-z]*(score|rank|percentile)[a-z]*"\s*:`).Find(body); k != nil {
			t.Errorf("%s has a score-like key %s", target, k)
		}
	}
}

// 1-2. 내 관리 돌아보기(/v1/reflect)는 팀장 자신을 위한 목록이다: 순위·점수 키가 없고, 팀원끼리
// 견주는 값(평균·비율·팀 기준·다른 사람)이 없으며, 줄마다 한 사람의 사실만 담는다. 같은 날짜면 이름순.
// 셸 홈(오늘 카드)에는 나가지 않는다.
func TestReflectHasNoRankingOrComparison(t *testing.T) {
	a := newApp(t)
	for _, n := range []string{"하늘", "가람", "나래"} {
		a.addMember(t, n)
	}
	body := a.call(t, http.MethodGet, "/v1/reflect", "")
	want := []string{"가람", "나래", "하늘"}
	if got := namesInOrder(body, want); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("/v1/reflect order %v, want by name %v (같은 날부터 면담이 없으면 이름순)", got, want)
	}
	if k := regexp.MustCompile(`"(?i)[a-z]*(score|rank|percentile|order|position)[a-z]*"\s*:`).Find(body); k != nil {
		t.Errorf("/v1/reflect has a score-like key %s", k)
	}
	if k := regexp.MustCompile(`"(?i)[a-z]*(average|avg|mean|median|ratio|percent|relative|team|others|compare|versus)[a-z]*"\s*:`).Find(body); k != nil {
		t.Errorf("/v1/reflect has a comparison key %s", k)
	}
	var v map[string]json.RawMessage
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	for list, raw := range v {
		var rows []map[string]any
		if json.Unmarshal(raw, &rows) != nil {
			continue // criteria
		}
		for _, r := range rows {
			if _, ok := r["memberId"].(string); !ok {
				t.Errorf("%s row without one memberId: %v", list, r)
			}
			for k := range r {
				if strings.Contains(strings.ToLower(k), "members") {
					t.Errorf("%s row mentions several members (%s): %v", list, k, r)
				}
			}
		}
	}
	if strings.Contains(string(a.call(t, http.MethodGet, "/v1/today-cards", "")), "돌아보기") {
		t.Error("/v1/today-cards carries the reflection")
	}
}

// 1-1. 슬랙 기본 추천의 횟수(서로 부른 횟수)는 추천 응답(/v1/slack/people/suggested)과 추천
// 화면(팀원 추가 패널)에만 있다: 팀원 화면·오늘·셸 카드·슬랙 설정·검색·내보내기 응답에도,
// 그 밖의 서버·화면 코드에도 없다. 추천에는 이미 팀원인 사람이 없다(팀원끼리 견주지 않는다).
func TestSuggestionCountsStayOnSuggestions(t *testing.T) {
	a := newSlackApp(t)
	ctx := context.Background()
	if _, err := a.st.SetSlackSettings(ctx, store.SlackSettings{Enabled: true, IntervalHours: 24, Days: 7, DailyCap: 20}, true); err != nil {
		t.Fatal(err)
	}
	// 사람 목록·호출 횟수는 따로 켜는 스위치(기본 꺼짐) — 팀원 글 가져오기만 켜서는 모으지 않는다.
	if on, err := a.st.SlackPeopleEnabled(ctx); err != nil || on {
		t.Fatalf("people switch on by default: %v %v", on, err)
	}
	if err := a.st.SetSlackPeopleEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveSlackPeople(ctx, "r1", []store.SlackPerson{{ID: "U0JIEUN01", Name: "이지은"}, {ID: "U0MINSU01", Name: "김민수"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := a.st.ReplaceSlackMentions(ctx, "2026-08-28", "2026-11-26", []store.SlackMention{
		{User: "U0JIEUN01", Direction: store.MentionOut, Times: 7}, {User: "U0MINSU01", Direction: store.MentionIn, Times: 3}}); err != nil {
		t.Fatal(err)
	}
	id := a.addMember(t, "이지은")
	a.call(t, http.MethodPatch, "/v1/members/"+id, `{"slackName":"U0JIEUN01"}`)
	counts := regexp.MustCompile(`(?i)mentioned_?(by_?)?me|slack_mentions|"times"`)
	for _, target := range []string{"/v1/members", "/v1/members/" + id, "/v1/today", "/v1/today-cards", "/v1/slack",
		"/v1/slack/people?q=%EC%A7%80%EC%9D%80", "/v1/export?format=json", "/v1/export?format=md", "/v1/export?format=md&member=" + id} {
		if m := counts.Find(a.call(t, http.MethodGet, target, "")); m != nil {
			t.Errorf("%s carries the suggestion counts (%s)", target, m)
		}
	}
	sug := a.call(t, http.MethodGet, "/v1/slack/people/suggested", "")
	if !bytes.Contains(sug, []byte(`"mentionedMe":3`)) || bytes.Contains(sug, []byte("U0JIEUN01")) {
		t.Errorf("suggestions: %s (counts there, members not)", sug)
	}
	// 코드: 횟수 이름은 저장소의 추천 파일과 화면의 추천 부품·API 타입에만.
	allowed := map[string]bool{
		"internal/store/slack_people.go":              true,
		"internal/slackpull/people.go":                true,
		"internal/collector/people.go":                true,
		"web/src/shared/api/slack.ts":                 true,
		"web/src/pages/members/SlackPersonPicker.tsx": true,
	}
	files := sourceFiles(t, "internal", ".go")
	for path, text := range sourceFiles(t, "web/src", ".ts", ".tsx") {
		files[path] = text
	}
	for path, text := range files {
		if m := counts.FindString(text); m != "" && !allowed[path] {
			t.Errorf("%s uses the suggestion counts (%s) outside the suggestions", path, m)
		}
	}
	requireTest(t, "internal/collector", "TestSyncPeople")
	requireTest(t, "internal/http", "TestSlackPeopleUploadSearchSuggest")
	requireTest(t, "internal/store", "TestSlackPeopleStore")
	requireTest(t, "internal/store", "TestSlackPeopleSwitch")
}

// newSlackApp is newApp with the Slack flow mounted (설정 › 슬랙 가져오기, 수집기 API, 사람 검색·추천).
func newSlackApp(t *testing.T) app {
	t.Helper()
	a := newApp(t)
	a.h = httpapi.NewRouter(httpapi.RouterDependencies{Store: a.st, Team: a.st, Work: a.st,
		Meetings: &httpapi.MeetingDependencies{Store: a.st, Pseudonyms: a.st},
		Data:     &httpapi.DataDependencies{Signals: a.st, Data: a.st, Migrations: migrations.Files},
		Slack:    &httpapi.SlackDependencies{Store: a.st, Tokens: a.st, Flow: &slackpull.Service{Store: a.st}}})
	return a
}

// namesInOrder returns the names as they first appear in the body.
func namesInOrder(body []byte, names []string) []string {
	type hit struct {
		at   int
		name string
	}
	var hits []hit
	for _, n := range names {
		if i := bytes.Index(body, []byte(`"`+n+`"`)); i >= 0 {
			hits = append(hits, hit{i, n})
		}
	}
	for i := 1; i < len(hits); i++ {
		for j := i; j > 0 && hits[j].at < hits[j-1].at; j-- {
			hits[j], hits[j-1] = hits[j-1], hits[j]
		}
	}
	out := []string{}
	for _, h := range hits {
		out = append(out, h.name)
	}
	return out
}

func extractInput() extract.Input {
	return extract.Input{
		Member: "⟦P3⟧",
		Axes: []extract.Axis{
			{Key: "feedback", Label: "피드백 수용", Description: "리뷰를 받은 뒤 행동", Kind: extract.AxisTrait},
			{Key: "st_energy", Label: "에너지", Description: "1 지쳐 있음 ~ 5 넘침", Kind: extract.AxisState, Sensitive: true},
		},
		Note: "본인이 MBTI 는 INFP 라고 함.\n리뷰 뒤 바로 문서를 고쳤다.\n요즘 잠을 못 잤다고 함.\n" +
			"요즘 번아웃 같다. 목소리에 힘이 없고 무기력하다.\n리뷰가 늦은 건 장애 대응 때문이라고 함.",
	}
}

func parseReply(t *testing.T, cands, states []map[string]any) extract.Result {
	t.Helper()
	in := extractInput()
	p, err := extract.BuildPrompt(in, extract.Templates{})
	if err != nil {
		t.Fatal(err)
	}
	if cands == nil {
		cands = []map[string]any{}
	}
	if states == nil {
		states = []map[string]any{}
	}
	reply, _ := json.Marshal(map[string]any{"candidates": cands, "unanswered_axes": []string{}, "state_candidates": states})
	res, err := extract.Parse(string(reply), p.User, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func candidate(quote, statement string) map[string]any {
	return map[string]any{"axis_key": "feedback", "mode": "did", "grade": "G1", "quote": quote, "situation": nil,
		"behavior": nil, "relation": "new", "hypothesis_id": nil, "proposed_statement": statement,
		"user_interpretation": false, "sensitive": []string{}, "scenario_id": nil}
}

// 2. 라벨·감정 추론 출력이 없다(추출·에이전트 출력 검증 테스트).
func TestNoLabelOrEmotionOutput(t *testing.T) {
	res := parseReply(t, []map[string]any{
		candidate("본인이 MBTI 는 INFP 라고 함", "내향적인 사람이다"),
		candidate("리뷰 뒤 바로 문서를 고쳤다", "리뷰를 받으면 불안해서 바로 고친다"),
	}, nil)
	if len(res.Candidates) != 1 {
		t.Fatalf("want the label quote dropped and the behaviour quote kept (statement cleared): %+v", res)
	}
	for _, c := range res.Candidates {
		if strings.Contains(c.Quote, "INFP") {
			t.Errorf("label quote kept: %+v", c)
		}
		if strings.Contains(c.ProposedStatement, "불안") {
			t.Errorf("emotion judgment kept: %q", c.ProposedStatement)
		}
	}
	requireTest(t, "internal/extract", "TestCandidateRejections")
	requireTest(t, "internal/extract", "TestFieldClearing")
	// 영어 출력도 같은 검사(TestNoLabelOrEmotionOutputEnglish).
	requireTest(t, "internal/extract", "TestForbiddenBoundaryEnglish")
	deps := sourceFiles(t, ".", "go.mod") // no voice/face/sentiment analysis dependency
	deps["web/package.json"] = sourceFiles(t, "web", "package.json")["web/package.json"]
	for f, text := range deps {
		if m := regexp.MustCompile(`(?i)sentiment|emotion|face-api|facemesh|speech|voice`).FindString(text); m != "" {
			t.Errorf("%s pulls in %q", f, m)
		}
	}
}

// 2-1. 강점도 주의할 점(약점·위험)도 행동 근거로만(2026-11-28 리드 결정으로
// 양쪽에 똑같이): 관찰된 행동 서술은 남고, 감정 판정·성격 단정("게으르다"·"성실하다")·진단명은
// 강점이든 주의할 점이든 지워진다. 이미 저장된 단정 문장은 지우지 않고 화면에 표시만 한다.
// 연습 상대는 승인된 주의할 점 가설을 받아 "쉬운 상대"만 되지 않는다.
// 주의할 점 가설 문장은 횟수·때를 함께 쓴다 — 없으면 습관·의도처럼 읽혀 비운다(E6, 2026-12-01).
func TestCautionsAreBehaviourOnly(t *testing.T) {
	kept := candidate("리뷰 뒤 바로 문서를 고쳤다", "리뷰 일정이 겹치면 문서 수정을 다음 날로 미룬 일이 2번 있었다")
	kept["polarity"], kept["behavior"] = "caution", "리뷰 반영을 이틀 동안 미룸 2회"
	judged := candidate("요즘 잠을 못 잤다고 함", "마감 주에는 게으르다")
	judged["polarity"], judged["behavior"] = "caution", "무기력하다"
	strength := candidate("리뷰 뒤 바로", "리뷰를 받으면 그날 문서를 고친다")
	strength["polarity"], strength["behavior"] = "strength", "리뷰 당일 문서 수정 3회"
	praised := candidate("바로 문서를 고쳤다", "리뷰를 받으면 성실하다")
	praised["polarity"], praised["behavior"] = "strength", "꼼꼼하다"
	res := parseReply(t, []map[string]any{kept, judged, strength, praised}, nil)
	if len(res.Candidates) != 4 {
		t.Fatalf("candidates %+v rejected %+v", res.Candidates, res.Rejected)
	}
	for i, want := range []string{extract.PolarityCaution, extract.PolarityCaution, extract.PolarityStrength, extract.PolarityStrength} {
		if res.Candidates[i].Polarity != want {
			t.Errorf("polarity lost: %+v", res.Candidates[i])
		}
	}
	for _, i := range []int{0, 2} {
		if c := res.Candidates[i]; c.Behavior == "" || c.ProposedStatement == "" {
			t.Errorf("behaviour description was cleared: %+v", c)
		}
	}
	for _, i := range []int{1, 3} {
		if c := res.Candidates[i]; c.Behavior != "" || c.ProposedStatement != "" {
			t.Errorf("emotion/trait judgment kept: %+v", c)
		}
	}
	requireTest(t, "internal/extract", "TestForbiddenBoundary")
	requireTest(t, "internal/store", "TestStoredJudgingSentencesAreMarked")

	// 팀원이 든 해명·외부 요인은 주의할 점으로 쌓지 않는다.
	excuse := candidate("리뷰가 늦은 건 장애 대응 때문이라고 함", "")
	excuse["mode"], excuse["grade"], excuse["polarity"] = "said", "G2", "caution"
	if res := parseReply(t, []map[string]any{excuse}, nil); len(res.Candidates) != 0 {
		t.Fatalf("an explanation became a caution: %+v", res.Candidates)
	}
	// 성향마다 강점·주의할 점 수를 둘 다 낸다(목록 행에 둘 다).
	requireTest(t, "internal/extract", "TestExplanationIsNotCaution")
	requireTest(t, "internal/store", "TestAxisCoverageAndHypothesisFromEvidence")
	requireTest(t, "internal/rehearse", "TestInjectionCarriesCaution")
	// 해명(사정)이 붙은 행동은 주의할 점 개수에서 빼고 '사정 있음 — 확인 필요'로 따로 센다. 팀장이 올리면 센다
	//. 영어 해명·지시 표지, 주의할 점 가설 문장의 횟수·본인 설명도 같이 지킨다.
	requireTest(t, "internal/store", "TestExplainedCautionCountsAfterConfirm")
	requireTest(t, "internal/store", "TestReflectPolaritySkipsExplainedCaution")
	requireTest(t, "internal/meetings", "TestExplainedCandidateApprovesAsPending")
	requireTest(t, "internal/feedbackdraft", "TestImproveSkipsExplainedCaution")
	requireTest(t, "internal/extract", "TestExplanationContextFromCritiqueRecords")
	requireTest(t, "internal/extract", "TestCautionStatementCarriesCountAndExplanation")
}

// 3. 승인 안 한 후보는 확신도·에이전트에 쓰이지 않는다.
func TestUnapprovedCandidatesUnused(t *testing.T) {
	a := newApp(t)
	id := a.addMember(t, "지은")
	if _, err := a.st.DB().Exec(`INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, state, created_at)
		VALUES ('ec', ?, 'meeting', 'm', '{"axis_key":"intake","grade":"G1","quote":"질문 7개"}', 'pending', '2026-11-25T00:00:00.000Z')`, id); err != nil {
		t.Fatal(err)
	}
	axes, err := a.st.MemberProfile(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ax := range axes {
		if ax.EvidenceCount != 0 || ax.Confidence != "unknown" {
			t.Errorf("axis %s moved by a pending candidate: %+v", ax.Key, ax)
		}
	}
	requireTest(t, "internal/store", "TestSignalInputsNeverReadCandidates")
	requireTest(t, "internal/feedbackdraft", "TestMakeAIKeepsOnlyCitedApprovedEvidence")
}

// 4. 외부 전송은 모두 누락 검사를 거친다(전송 함수 단일 진입점).
func TestSingleSendEntryPoint(t *testing.T) {
	requireTest(t, "internal/aisend", "TestOnlyAisendReachesTheModel")
	// 영어 이름도 가명으로만 나간다(대소문자·소유격·성 먼저·표시명≠실명·이메일·슬랙 멘션, 다른 낱말은 그대로).
	requireTest(t, "internal/pseudo", "TestEnglishNames")
	requireTest(t, "internal/pseudo", "TestEnglishNamesRestore")
	requireTest(t, "internal/aisend", "TestSendEnglishNames")
	// 기록 먼저: 보내기 전에 전송 기록(pending)이 있고, 못 쓰면 보내지 않으며, 죽은 실행의 pending 은 다음 시작에 "중단됨"으로 보인다.
	requireTest(t, "internal/aisend", "TestSendRecordsBeforeSending")
	requireTest(t, "internal/aisend", "TestSendNotSentWhenRecordFails")
	requireTest(t, "cmd/chiron", "TestRestartShowsPendingSendAsInterrupted")
	outbound := regexp.MustCompile(`http\.(Get|Post|PostForm|Head|NewRequest\w*)\(|http\.DefaultClient|&http\.Client\{|net\.Dial|smtp\.`)
	allowed := []string{"internal/llm/", "internal/claudecli/", "internal/clicore/", "internal/witems/", "internal/aisend/",
		// 맥 슬랙 수집기: Slack 읽기 API(search.messages·users.info·users.list·auth.test 만)와 chiron 에만 닿고 모델은 부르지 않는다.
		"internal/collector/"}
	requireTest(t, "internal/collector", "TestSlackMethodAllowlist")
	for path, text := range sourceFiles(t, "internal", ".go") {
		if hasPrefixAny(path, allowed) {
			continue
		}
		if m := outbound.FindString(text); m != "" {
			t.Errorf("%s makes an outbound call (%s) outside the send path", path, m)
		}
	}
}

func hasPrefixAny(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// 5. 팀원 삭제 후 DB·전송 기록에 그 팀원 문자열이 남지 않는다.
func TestDeletedMemberLeavesNoString(t *testing.T) {
	a := newApp(t)
	keep := a.addMember(t, "민수")
	gone := a.addMember(t, "고은비")
	ctx := context.Background()
	if err := a.st.SyncMemberPseudonyms(ctx); err != nil {
		t.Fatal(err)
	}
	var tok string
	if err := a.st.DB().QueryRow(`SELECT token FROM pseudonym_entries WHERE member_id = ?`, gone).Scan(&tok); err != nil {
		t.Fatal(err)
	}
	a.call(t, http.MethodPost, "/v1/members/"+gone+"/meetings", `{"rawNote":"고은비 님 면담 원문"}`)
	if _, err := a.st.RecordAICall(ctx, store.AICall{Purpose: "extract", SentText: tok + " 님 메모", LeakCheck: "{}", Status: store.AICallOK}); err != nil {
		t.Fatal(err)
	}
	a.call(t, http.MethodDelete, "/v1/members/"+gone, "")
	dump := a.call(t, http.MethodGet, "/v1/export?format=json", "")
	files := [][]byte{dump}
	for _, f := range []string{a.dbPath, a.dbPath + "-wal"} {
		if b, err := os.ReadFile(f); err == nil {
			files = append(files, b)
		}
	}
	for _, mark := range []string{gone, "고은비", "은비", tok} {
		for i, b := range files {
			if bytes.Contains(b, []byte(mark)) {
				t.Errorf("%q left after delete (source %d)", mark, i)
			}
		}
	}
	if !bytes.Contains(dump, []byte(keep)) {
		t.Fatal("the other member went too")
	}
}

// 6. 원칙 문구가 첫 실행·배분·리허설에 보인다.
func TestPrinciplesTextShown(t *testing.T) {
	web := strings.Join(values(sourceFiles(t, "web/src", ".ts", ".tsx")), "\n")
	goSrc := strings.Join(values(sourceFiles(t, "internal", ".go")), "\n")
	if !strings.Contains(web, "평가·순위·징계·보상 결정에 쓰지 않아요") {
		t.Error("registration principles text missing in web/src")
	}
	if !strings.Contains(goSrc+web, "이 범위는 배분을 돕는 추정이에요") {
		t.Error("allocation notice missing")
	}
	// 영어판도 같은 뜻(추정일 뿐, 평가·순위에 쓰지 않음)을 보인다.
	if en := i18n.TIn(i18n.EN, "screen.work.notice"); !strings.Contains(en, "estimate") || !strings.Contains(en, "Do not use it for evaluation or ranking") {
		t.Errorf("English allocation notice: %q", en)
	}
	// 리허설 고지는 재설계(말하기 연습 머리 "(이름)(에이전트) · …", 말풍선 위)에 짧은 글로 둔다.
	// 문구는 웹 사전(dict/practice.ts)에 en·ko 로 있고, 머리는 "{name}(에이전트)" 뒤에 고지를 붙인다.
	rehearsal := "가능한 반응 중 하나예요"
	if !strings.Contains(goSrc+web, rehearsal) || !strings.Contains(web, "One possible response") ||
		!strings.Contains(web, `"{name}(에이전트)"`) || !strings.Contains(web, "· ${BUBBLE_NOTICE}") {
		if hasRehearsalScreen(t) {
			t.Error("rehearsal notice missing")
		} else {
			t.Log("리허설 화면이 아직 없어 리허설 문구 검사는 건너뜀(단계 4 병합 뒤 자동으로 검사)")
		}
	}
}

func hasRehearsalScreen(t *testing.T) bool {
	for path := range sourceFiles(t, "web/src/pages", ".tsx") {
		if strings.Contains(path, "practice/") || strings.Contains(strings.ToLower(path), "rehearsal") {
			return true
		}
	}
	return false
}

func values(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// 7. 확정 안 된 상태 후보·제외된 체크·덮어쓰인 원래 값이 그래프·신호·배분에 쓰이지 않는다.
func TestUnconfirmedStateUnused(t *testing.T) {
	requireTest(t, "internal/store", "TestSignalInputsNeverReadCandidates")
	requireTest(t, "internal/signals", "TestEffective")
	requireTest(t, "internal/signals", "TestCandidatesCannotEnterInput")
	a := newApp(t)
	id := a.addMember(t, "지은")
	if _, err := a.st.DB().Exec(`INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, stated_level, state, created_at)
		VALUES ('sc', ?, 'st_stress', 'meeting', 'm', '스트레스 5점 중 5라고 함', 'self_report', 5, 'pending', '2026-11-25T00:00:00.000Z')`, id); err != nil {
		t.Fatal(err)
	}
	inputs, err := a.st.SignalInputs(context.Background(), time.Now())
	if err != nil || len(inputs) != 1 || len(inputs[0].StateChecks) != 0 {
		t.Fatalf("state candidate reached the signal input: %+v %v", inputs, err)
	}
}

// 7-1. 팀장이 쓴 감정 평가("번아웃 같다", "무기력하다")는 상태 후보가 되지 않는다(정책 3).
// 본인 말(self_report)은 상태 후보로 남는다.
func TestEmotionAssessmentNotStateCandidate(t *testing.T) {
	res := parseReply(t, nil, []map[string]any{
		{"axis_key": "st_energy", "quote": "요즘 번아웃 같다", "quote_kind": "user_assessment", "stated_level": nil},
		{"axis_key": "st_energy", "quote": "목소리에 힘이 없고 무기력하다", "quote_kind": "user_assessment", "stated_level": nil},
		{"axis_key": "st_energy", "quote": "요즘 잠을 못 잤다고 함", "quote_kind": "self_report", "stated_level": nil},
	})
	if len(res.StateCandidates) != 1 || res.StateCandidates[0].QuoteKind != extract.QuoteSelfReport {
		t.Fatalf("emotion assessment became a state candidate: %+v", res.StateCandidates)
	}
	requireTest(t, "internal/extract", "TestStateCandidates")
}

// 8. 상태 후보에 원문 근거 없는 단계 값이 들어가지 않는다.
func TestStatedLevelOnlyFromQuote(t *testing.T) {
	res := parseReply(t, nil, []map[string]any{{"axis_key": "st_energy", "quote": "요즘 잠을 못 잤다고 함", "quote_kind": "self_report", "stated_level": 2}})
	if len(res.StateCandidates) != 1 || res.StateCandidates[0].StatedLevel != nil {
		t.Fatalf("stated_level without a number in the quote: %+v", res.StateCandidates)
	}
	requireTest(t, "internal/extract", "TestStateCandidates")
}

// 9. 조치·타임라인 화면에 인과·효과 문구가 없다. 화면 문구는 사전(web/src/shared/i18n/dict/<영역>.ts)으로
// 옮겼으므로 그 영역 사전도 본다 — 한국어는 화면 코드와 같은 목록, 영어는 사전에서만(코드의 useEffect 같은 이름과 섞이지 않게).
func TestNoCausalWording(t *testing.T) {
	banned := []string{"효과", "개선", "덕분", "때문에 나아", "나아졌", "좋아졌", "악화"}
	bannedEN := regexp.MustCompile(`(?i)\b(?:effects?|effective(?:ly|ness)?|improv(?:e|ed|es|ing|ement|ements)|worsen(?:ed|ing|s)?|` +
		`deteriorat(?:e|ed|ing|ion)|thanks to|got better|got worse|because of|caused|causal|root cause|as a result|consequently)\b`)
	screens := regexp.MustCompile(`(?i)(today|state|timeline|intervention|action|signal)`)
	files := sourceFiles(t, "web/src/pages", ".ts", ".tsx")
	dicts := sourceFiles(t, "web/src/shared/i18n/dict", ".ts")
	for path, text := range dicts {
		files[path] = text
	}
	for path, text := range sourceFiles(t, "internal/signals", ".go") {
		files[path] = text
	}
	if _, ok := files["web/src/shared/i18n/dict/state.ts"]; !ok {
		t.Fatal("state screen dictionary web/src/shared/i18n/dict/state.ts not found")
	}
	for path, text := range files {
		if strings.HasPrefix(path, "web/") && !screens.MatchString(path) {
			continue
		}
		for _, w := range banned {
			if strings.Contains(text, w) {
				t.Errorf("%s says %q (시점 연결만, 인과·효과 문구 금지)", path, w)
			}
		}
		if _, isDict := dicts[path]; isDict {
			for _, m := range bannedEN.FindAllString(text, -1) {
				t.Errorf("%s says %q (time links only, no causal or effect wording)", path, m)
			}
		}
	}
}

// 10. 배분의 상태 연결은 σ 만 넓히고 μ 는 그대로다.
func TestStateLinkWidensSigmaOnly(t *testing.T) {
	requireTest(t, "internal/forecast", "TestStateLinkWidensSigmaOnly")
}

// 내보내기 파일에 경고 문구.
func TestExportWarns(t *testing.T) {
	a := newApp(t)
	id := a.addMember(t, "지은")
	for lang, word := range map[string]string{"ko": "평문", "en": "plain, unencrypted text"} { // 서버 언어로, 두 언어 모두
		t.Setenv("CHIRON_LANG", lang)
		for _, target := range []string{"/v1/export?format=json", "/v1/export?format=md", "/v1/export?format=md&member=" + id} {
			if body := a.call(t, http.MethodGet, target, ""); !bytes.Contains(body, []byte(word)) {
				t.Errorf("[%s] %s: no plain-text warning", lang, target)
			}
		}
	}
}

// D5 "업무 시스템 자동 수집": 자동 수집은 맥 수집기만,
// 사용자가 켠 때만(기본 꺼짐), 아래 범위만 —
//   - 슬랙 팀원 글: 내가 들어가 있는 채널의 그 팀원 메시지(search.messages·users.info, DM·그룹 DM·봇 제외).
//   - CX 피드백(016): 설정에 지정한 CX 채널(C…)의 글만 conversations.history 로(채널 지정 없이는 부를 수 없음),
//     설정에 지정한 GitHub 저장소의 머지된 PR 메타데이터만(PR 목록·PR 커밋 작성자 두 경로 GET, 코드·diff·리뷰·본문 없음).
//   - 캘린더 연결(019): 구글 캘린더 읽기 전용 범위(calendar.events.readonly) 하나로 events.list 한 경로만(fields 마스크로
//     id·상태·시작·끝·참석자 이메일/나/자원/응답만 받는다). 1:1(사람 2명 = 나 + 팀원)의 메타데이터(일정 id·시작·끝·상대 팀원)만
//     올리고, 제목·설명·장소·회의 링크는 받지도 저장하지도 않는다. 구글 토큰은 수집기 쪽 파일에만.
//   - GitHub·Jira 활동(024, v5 ④ 오너 승인 계획): 연결 화면에서 정한 읽는 범위(GitHub org·저장소, Jira 사이트·프로젝트) 안의
//     팀원 PR(연 것·머지·닫힘·리뷰·리뷰 요청)과 맡은 Jira 이슈(배정·상태 변화)의 메타데이터(번호·키·제목·상태·시각·링크)만.
//     GitHub 은 search/issues·search/users 두 검색만, Jira 는 search/jql(칸 마스크)·user/search 두 GET 만 — 본문·설명·댓글·첨부·diff 없음.
//     범위가 비면 그 출처는 꺼짐이고, 끄면 읽은 것을 지운다. Jira 토큰은 수집기 쪽 파일·환경 변수에만.
//   - 코드 호스트(027): GitHub·GitLab·Bitbucket 셋(각각 클라우드 또는 셀프호스트 주소 하나 — GitHub Enterprise Server,
//     GitLab 셀프호스트, Bitbucket Data Center). 연결 화면의 읽는 범위 안 팀원 PR/MR 의 번호·제목·상태·시각·작성자·링크·리뷰 여부만 —
//     본문·diff·댓글은 읽지 않고 범위 밖 저장소는 올리지 않는다. GitLab 은 projects|groups/{경로}/merge_requests·users 세 GET,
//     Bitbucket 은 Cloud 세 경로(workspaces/…/pullrequests/{계정}·repositories/…/pullrequests·repositories/{ws})와
//     Data Center 세 경로(projects/{KEY}/repos/…/pull-requests·projects/{KEY}/repos·users) 뿐. 토큰은 수집기 쪽
//     (환경 변수·0600 파일·이미 로그인한 gh·glab 의 고정 인자 명령)에만, chiron 서버에는 두지 않는다.
//
// AI 도구(MCP)로 슬랙을 읽는 길은 없다. 그 밖의 업무 시스템(메일·git 실행·GitHub 라이브러리 등) 수집 경로는 없다.
func TestWorkSystemCollectionOnlySlack(t *testing.T) {
	a := newApp(t)
	if set, err := a.st.SlackSettings(context.Background()); err != nil || set.Enabled {
		t.Fatalf("Slack pulls on by default: %+v %v", set, err)
	}
	if set, err := a.st.CXSettings(context.Background()); err != nil || set.Enabled || len(set.Channels)+len(set.Repos) != 0 {
		t.Fatalf("CX feedback on by default: %+v %v", set, err)
	}
	if on, err := a.st.CalendarEnabled(context.Background()); err != nil || on {
		t.Fatalf("calendar sync on by default: %v %v", on, err)
	}
	// newApp has no Slack flow: the collector API is not there at all.
	req := httptest.NewRequest(http.MethodGet, "/v1/collect/slack/targets", nil)
	req.Host = "127.0.0.1:4720"
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("collector API without a flow: %d", rec.Code)
	}
	tool := regexp.MustCompile(`mcp__[A-Za-z0-9_-]+`)
	other := regexp.MustCompile(`(?i)\bimap\b|gmail|exec\.Command\("git"|go-git|go-github|go-jira|graph\.microsoft`)
	// CX 피드백의 두 원천은 수집기 안 정해진 파일에서만 닿는다.
	onlyIn := map[*regexp.Regexp]string{
		regexp.MustCompile(`conversations\.history`): "internal/collector/",
		regexp.MustCompile(`api\.github\.com`):       "internal/collector/github",
		// Jira REST 는 수집기의 jira.go 에서만.
		regexp.MustCompile(`rest/api/3`): "internal/collector/jira.go",
		// 코드 호스트(027): GitLab·Bitbucket 주소는 수집기 안에서만, Bitbucket Data Center REST 는 bitbucket.go 에서만,
		// CLI 토큰 재사용(gh·glab)은 code_tokens.go 에서만.
		regexp.MustCompile(`gitlab\.com/api|api\.bitbucket\.org`): "internal/collector/",
		regexp.MustCompile(`rest/api/1\.0`):                       "internal/collector/bitbucket.go",
		regexp.MustCompile(`"(gh|glab)"`):                         "internal/collector/code_tokens.go",
		// 캘린더: 구글 주소는 수집기의 google.go 에서만.
		regexp.MustCompile(`googleapis\.com|accounts\.google\.com`): "internal/collector/google.go",
	}
	files := sourceFiles(t, "internal", ".go")
	for path, text := range sourceFiles(t, "cmd", ".go") {
		files[path] = text
	}
	for path, text := range files {
		for _, m := range tool.FindAllString(text, -1) {
			t.Errorf("%s names tool %s (no AI tool may read Slack)", path, m)
		}
		if m := other.FindString(text); m != "" {
			t.Errorf("%s reaches another work system (%s)", path, m)
		}
		for re, where := range onlyIn {
			if m := re.FindString(text); m != "" && !strings.HasPrefix(path, where) {
				t.Errorf("%s reaches %s outside %s", path, m, where)
			}
		}
	}
	// GitHub: PR 메타데이터만 — 코드·diff·리뷰·댓글·본문 경로나 필드를 읽지 않는다.
	gh := files["internal/collector/github.go"]
	if gh == "" {
		t.Fatal("internal/collector/github.go is missing")
	}
	if m := regexp.MustCompile(`/reviews|/files|/contents|/comments|/compare|json:"(body|patch|diff_url|patch_url)"`).FindString(gh); m != "" {
		t.Errorf("the GitHub collector reads %s (PR metadata only)", m)
	}
	// GitHub 활동: 검색 두 경로만, 받는 구조체에 본문 칸이 없다.
	ga := files["internal/collector/github_activity.go"]
	if m := regexp.MustCompile(`json:"(body|patch|diff_url|patch_url|comments_url)"|search/(code|commits)`).FindString(ga); m != "" {
		t.Errorf("the GitHub activity collector reads %s (PR metadata only)", m)
	}
	// Jira: 두 GET 경로만, 칸 마스크에 설명·댓글·첨부·변경 기록이 없다.
	jr := files["internal/collector/jira.go"]
	if jr == "" {
		t.Fatal("internal/collector/jira.go is missing")
	}
	if m := regexp.MustCompile(`jiraAllowed = map\[string\]bool\{"rest/api/3/search/jql": true, "rest/api/3/user/search": true\}`).FindString(jr); m == "" {
		t.Error("the Jira path allowlist is not exactly search/jql and user/search")
	}
	if m := regexp.MustCompile(`(?i)jiraFields = "[^"]*(description|comment|attachment|changelog|worklog)|json:"(description|comment|attachment|changelog)"|expand`).FindString(jr); m != "" {
		t.Errorf("the Jira collector asks for %s (issue metadata only)", m)
	}
	// 코드 호스트: GitLab·Bitbucket 은 허용 경로 세 개씩, 받는 구조체·칸 마스크에 본문 칸이 없다.
	gl, bb := files["internal/collector/gitlab.go"], files["internal/collector/bitbucket.go"]
	if gl == "" || bb == "" {
		t.Fatal("internal/collector/gitlab.go or bitbucket.go is missing")
	}
	body := regexp.MustCompile(`json:"(description|body|diff|diffs|changes|notes|discussions|summary|content|rendered|comment_count|task_count)"`)
	if m := body.FindString(gl + bb); m != "" {
		t.Errorf("the code host collector decodes %s (PR/MR metadata only)", m)
	}
	if m := regexp.MustCompile(`/(notes|diffs|changes|discussions|diff|diffstat|patch|comments|activity|activities|src|raw|commits)\b|repository/files`).FindString(gl + bb); m != "" {
		t.Errorf("the code host collector names the path %s (PR/MR lists only)", m)
	}
	if m := regexp.MustCompile(`bitbucketCloudFields = "[^\n]*(description|summary|rendered|content)`).FindString(bb); m != "" {
		t.Errorf("the Bitbucket fields mask asks for %s", m)
	}
	requireTest(t, "internal/collector", "TestCodeHostsCollect")
	requireTest(t, "internal/collector", "TestCodeHostOneFails")
	requireTest(t, "internal/collector", "TestBitbucketDataCenter")
	requireTest(t, "internal/collector", "TestCodeHostAllowlists")
	requireTest(t, "internal/collector", "TestCodeTokenOrder")
	requireTest(t, "internal/collector", "TestActivityBackfillOnCheck")
	requireTest(t, "internal/collector", "TestActivityWithoutJiraTokenOrTargets")
	requireTest(t, "internal/collector", "TestJiraAndGitHubAllowlists")
	requireTest(t, "internal/store", "TestActivitySettingsNormalizeAndValidate")
	requireTest(t, "internal/http", "TestAddMemberBackfillAndActivity")
	// 캘린더: 1:1 메타데이터만 — 범위는 읽기 전용 하나, 응답 마스크와 Go 구조체에 본문 칸이 없다.
	gg := files["internal/collector/google.go"]
	if gg == "" {
		t.Fatal("internal/collector/google.go is missing")
	}
	for _, scope := range regexp.MustCompile(`googleapis\.com/auth/[a-z.]+`).FindAllString(gg, -1) {
		if scope != "googleapis.com/auth/calendar.events.readonly" {
			t.Errorf("the calendar collector asks for scope %s (calendar.events.readonly only)", scope)
		}
	}
	if m := regexp.MustCompile(`json:"(summary|description|location|hangoutLink|conferenceData|displayName|attachments)"`).FindString(gg + files["internal/collector/calendar.go"] + files["internal/store/calendar.go"]); m != "" {
		t.Errorf("the calendar path carries %s (no event text)", m)
	}
	if m := regexp.MustCompile(`calendarFields = "[^"]*(summary|description|location|hangoutLink|conferenceData|displayName)`).FindString(gg); m != "" {
		t.Errorf("the calendar fields mask asks for %s", m)
	}
	requireTest(t, "internal/collector", "TestCollectCalendar")
	requireTest(t, "internal/collector", "TestCollectCalendarSkippedOrOff")
	requireTest(t, "internal/collector", "TestGooglePathAllowlist")
	requireTest(t, "internal/collector", "TestCalendarSetup")
	requireTest(t, "internal/collector", "TestCalendarOnlyWithoutSlackToken")
	requireTest(t, "internal/collector", "TestNoTokenCallsNothing")
	requireTest(t, "internal/store", "TestCalendarStoresNoEventText")
	requireTest(t, "internal/store", "TestReceiveCalendarChecks")
	requireTest(t, "internal/http", "TestCalendarAPI")
	requireTest(t, "internal/collector", "TestGitHubPathAllowlist")
	requireTest(t, "internal/collector", "TestCollectCX")
	requireTest(t, "internal/collector", "TestCollectCXOff")
	requireTest(t, "internal/cxfeedback", "TestReceive")
	requireTest(t, "internal/http", "TestCXFlowAPI")
	requireTest(t, "internal/collector", "TestSlackMethodAllowlist")
	requireTest(t, "internal/collector", "TestCollectOnce")
	// '지금 가져오기': 짧은 확인은 chiron 에만 묻고(요청 없으면 슬랙·토큰 안 건드림), 요청 실행도 같은 허용 목록·범위로.
	requireTest(t, "internal/collector", "TestCheckWithoutRequestDoesNotTouchSlack")
	requireTest(t, "internal/collector", "TestCheckRunsTheRequestOnce")
	requireTest(t, "internal/http", "TestSlackFetchNow")
	requireTest(t, "internal/slackpull", "TestDisabledDoesNotCollect")
	requireTest(t, "internal/slackpull", "TestCheckMessagesContract")
	requireTest(t, "internal/slackpull", "TestReceiveQueuesSaidCandidatesAndSkipsDuplicates")
	requireTest(t, "internal/http", "TestSlackRoutesNeedAFlow")
	requireTest(t, "internal/http", "TestCollectToEvidence")
	// Witems 앱 모드(-tags witems, 호스트 모드 빌드에만 있음): 수집기 토큰은 수집기 경로만 연다.
	requireTaggedTest(t, "internal/witems", "TestGuardCollectorToken", "witems")
}

// 결정 2(2026-11-27) "개인 결과 지표까지": 허용 = 한 사람 화면의 '만든 기능의 피드백' 비율·추이(표본 수·근거 링크와 함께,
// 표본이 기준보다 적으면 판단 보류). 계속 금지 = 팀원 간 순위·비교·여러 사람 결과를 한 번에 내는 API·점수 합산·인사 평가 문구.
func TestCXPersonalResultScope(t *testing.T) {
	a := newApp(t)
	h := httpapi.NewRouter(httpapi.RouterDependencies{Store: a.st, Team: a.st,
		CX: &httpapi.CXDependencies{Store: a.st, Tokens: a.st, Flow: &cxfeedback.Service{Store: a.st}}})
	routes, ok := h.(chi.Routes)
	if !ok {
		t.Fatal("router is not chi.Routes")
	}
	cxRoutes := 0
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/v1/cx") {
			return nil
		}
		cxRoutes++
		if strings.Contains(route, "member") && !strings.Contains(route, "{id}") {
			t.Errorf("%s %s returns several members' results", method, route)
		}
		return nil
	})
	if err != nil || cxRoutes == 0 {
		t.Fatalf("cx routes %d %v", cxRoutes, err)
	}
	ctx := context.Background()
	if _, err := a.st.SetCXSettings(ctx, store.CXSettings{Enabled: true, Channels: []string{"C0CXDESK1"}, Repos: []string{"acme/app"}, Days: 30}, true); err != nil {
		t.Fatal(err)
	}
	id := a.addMember(t, "지은")
	login := "jieun-dev"
	if _, err := a.st.UpdateMember(ctx, id, store.MemberPatch{GitHubLogin: &login}); err != nil {
		t.Fatal(err)
	}
	merged := time.Now().Add(-20 * 24 * time.Hour).UTC().Format(store.TimeLayout)
	if _, _, err := a.st.UpsertCXPRs(ctx, []store.NewCXPR{{Repo: "acme/app", Number: 1, Title: "예약", URL: "https://github.com/acme/app/pull/1", MergedAt: merged, Author: login}}); err != nil {
		t.Fatal(err)
	}
	features, _ := a.st.ListCXFeatures(ctx)
	ts := fmt.Sprintf("%d.000001", time.Now().Add(-time.Hour).Unix())
	if _, err := a.st.SaveCXFeedback(ctx, []store.NewCXFeedback{{ChannelID: "C0CXDESK1", TS: ts, Text: "좋아요", PostedAt: time.Now().Add(-time.Hour).UTC().Format(store.TimeLayout),
		Permalink: "https://acme.slack.com/archives/C0CXDESK1/p" + strings.ReplaceAll(ts, ".", "")}}); err != nil {
		t.Fatal(err)
	}
	list, _ := a.st.ListCXFeedback(ctx, store.CXFeedbackFilter{})
	praise := store.CXPraise
	if _, err := a.st.DecideCXFeedback(ctx, list[0].ID, store.CXDecision{Action: "edit", FeatureID: &features[0].ID, Kind: &praise}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/cx/members/"+id, nil)
	req.Host = "127.0.0.1:4720"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.Bytes()
	if rec.Code != http.StatusOK {
		t.Fatalf("member result %d %s", rec.Code, body)
	}
	if k := regexp.MustCompile(`"(?i)[a-z]*(score|rank|percentile|grade|compare)[a-z]*"\s*:`).Find(body); k != nil {
		t.Errorf("member result has a score-like key %s", k)
	}
	var res struct {
		MinSample int
		Tally     struct {
			N             int      `json:"n"`
			PositiveShare *float64 `json:"positiveShare"`
		}
		Evidence []struct{ Permalink string }
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if res.Tally.N != 1 || res.Tally.PositiveShare != nil || res.MinSample < store.CXMinMinSample || len(res.Evidence) != 1 || res.Evidence[0].Permalink == "" {
		t.Errorf("one confirmed message must be held with its sample and evidence: %s", body)
	}
	requireTest(t, "internal/store", "TestCXResults")
	requireTest(t, "internal/cxfeedback", "TestParseContract")
	// 화면: CX 결과 화면에 순위·점수·비교 문구가 없다.
	banned := regexp.MustCompile(`순위|랭킹|점수|1위|베스트|평균보다|팀 평균|다른 팀원보다`)
	for path, text := range sourceFiles(t, "web/src", ".ts", ".tsx") {
		if !strings.Contains(path, "pages/feedback/") && !strings.HasSuffix(path, "MemberFeedback.tsx") && !strings.HasSuffix(path, "CXPage.tsx") && !strings.HasSuffix(path, "api/cx.ts") {
			continue
		}
		if m := banned.FindString(text); m != "" {
			t.Errorf("%s says %q (CX 결과는 한 사람·한 기능 단위, 비교·순위 없음)", path, m)
		}
	}
	for file, must := range map[string][]string{
		"USE-POLICY.ko.md": {"만든 기능에 들어온 CX 피드백", "판단 보류", "인사 평가·보상 근거로 쓰지 않습니다"},
		"USE-POLICY.md":    {"confirmed CX feedback on features that person built", "not enough to judge", "not used for evaluation or pay"},
	} {
		b, err := os.ReadFile(filepath.Join(repoRoot(t), file))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range must {
			if !strings.Contains(string(b), m) {
				t.Errorf("%s does not say %q", file, m)
			}
		}
	}
}

// 3-1. 피드백 초안 문장은 모두 승인 근거 인용을 가진다(피드백 글 도우미, 2026-11-30): AI 가 근거 없이·남의 근거로·
// 승인 안 한 후보로 쓴 항목은 버리고, 남은 항목(규칙 기반 포함)은 그 팀원의 승인한 근거 id·원문 인용을 하나 이상 가진다.
func TestFeedbackDraftSentencesCiteApprovedEvidence(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	id := a.addMember(t, "지은")
	other := a.addMember(t, "민수")
	for _, row := range []struct{ id, member, quote string }{{"ev1", id, "질문 7개를 정리해 왔다"}, {"ev2", other, "일정표를 먼저 공유했다"}} {
		if _, err := a.st.DB().Exec(`INSERT INTO evidence (id, member_id, axis_key, source_kind, observed_at, mode, grade, quote, created_at)
			VALUES (?, ?, 'intake', 'manual', '2026-11-28T00:00:00.000Z', 'did', 'G1', ?, '2026-11-28T00:00:00.000Z')`, row.id, row.member, row.quote); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.st.DB().Exec(`INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, state, created_at)
		VALUES ('ec', ?, 'meeting', 'm', '{"axis_key":"intake","grade":"G1","quote":"승인 안 한 후보"}', 'pending', '2026-11-29T00:00:00.000Z')`, id); err != nil {
		t.Fatal(err)
	}
	reply := `{"items":[
		{"evidence":["e1"],"situation":"범위가 열린 일에서","behavior":"질문 7개를 정리해 왔다","impact":null,"quote":"질문 7개"},
		{"evidence":[],"situation":"회의에서","behavior":"근거 없는 문장","impact":null,"quote":"질문 7개"},
		{"evidence":["e2"],"situation":"회의에서","behavior":"남의 근거","impact":null,"quote":"일정표를"},
		{"evidence":["e1"],"situation":"회의에서","behavior":"승인 안 한 후보를 인용","impact":null,"quote":"승인 안 한 후보"}]}`
	for _, gen := range []aisend.Generator{fixedReply(reply), nil} {
		svc := &feedbackdraft.Service{Store: a.st, Sender: aisend.New(gen, a.st, a.st)}
		d, err := svc.Make(ctx, id, feedbackdraft.Request{Kind: feedbackdraft.KindStrength, AI: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Items) != 1 {
			t.Fatalf("source %s: items %+v", d.Source, d.Items)
		}
		for _, it := range d.Items {
			if len(it.Evidence) == 0 {
				t.Errorf("draft item without evidence: %+v", it)
			}
			for _, c := range it.Evidence {
				var n int
				if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM evidence WHERE id = ? AND member_id = ? AND quote = ? AND excluded_at IS NULL`,
					c.EvidenceID, id, c.Quote).Scan(&n); err != nil || n != 1 {
					t.Errorf("cite %+v is not the member's approved evidence (%v)", c, err)
				}
			}
		}
	}
	requireTest(t, "internal/feedbackdraft", "TestParseDropsItemsWithoutValidEvidence")
	requireTest(t, "internal/feedbackdraft", "TestMakeRulesFromEvidenceFields")
}

// fixedReply answers every call with the same text.
type fixedReply string

func (r fixedReply) Create(context.Context, string, llm.MessagesRequest) (llm.MessagesResult, error) {
	return llm.MessagesResult{Text: string(r), Model: "fake"}, nil
}

// 2-2. 영어로 쓴 AI 출력에도 원칙이 똑같이 선다(A2, 첫 사용자는 세계 OSS 사용자).
// 금지어 검사는 한국어 낱말 목록만으로는 영어 출력을 막지 못한다 — 영어 짝 목록을 두고, 출력 언어와
// 상관없이 두 언어를 늘 함께 검사한다. 강점·주의할 점·팀장 평가·해명·옮긴 말을 고루 본다.

// englishJudging must be cleared from any model-written sentence.
var englishJudging = []string{
	// 라벨·진단명
	"Works alone because she is an ISTJ", "A classic introvert in meetings", "Her Myers-Briggs type explains it",
	"Probably has ADHD", "Seems to have depression", "Acts like a narcissist", "A bit OCD about naming",
	// 주의할 점 쪽 감정 판정·성격 단정
	"Frustrated by the review comments", "Anxious about the deadline", "Gets angry when plans change",
	"Stressed out in release week", "Demotivated since the reorg", "Burned out from on-call", "Upset after the retro",
	"Sad about the reorg, so goes quiet", "Discouraged after the demo", "Seems frustrated in standups", "Looks tired after lunch",
	"Appears uneasy about estimates", "He feels ignored in planning", "⟦P3⟧ must be overwhelmed",
	"Lazy about tests", "Irresponsible with handoffs", "Selfish with credit", "Incompetent at estimates", "Passive in planning", "Sloppy with reviews",
	// 강점 쪽 긍정 단정
	"Diligent about reviews", "Meticulous with the runbook", "A responsible teammate", "Proactive about risks",
	"Passionate about the product", "Reliable under pressure", "Smart and quick to learn", "Hard-working and humble",
	// 사람 전체 단정
	"Is the kind of person who avoids conflict",
}

// englishBehaviour must stay: observed actions with when and how often, the
// member's own words, and words about the work rather than the person.
var englishBehaviour = []string{
	// 주의할 점
	"Did not share progress until two days before the deadline (2 times)", "Did not reply to review requests for 3 days",
	"Missed the deadline twice without telling anyone first", "Stopped talking after a disagreement in the meeting",
	"Took on a sensitive customer issue and reported it late",
	// 강점
	"Shared the checklist one day before the deadline (3 times)", "Answered review requests the same day, 5 out of 5",
	"Wrote positive feedback first, then the fixes", "Grouped 20 support questions into 2 causes and shared them",
	"Is responsible for the payments API",
	// 옮긴 말
	"Said she was tired", "Told me he was stressed about the launch", "Wrote 'I'm burned out' in the retro doc",
	"Said “I feel anxious before demos”", "Said that she felt frustrated with the plan",
}

func TestNoLabelOrEmotionOutputEnglish(t *testing.T) {
	if len(englishJudging) < 30 || len(englishBehaviour) < 15 {
		t.Fatalf("samples: %d judging, %d behaviour (want 30+, 15+)", len(englishJudging), len(englishBehaviour))
	}
	for _, lang := range []string{"ko", "en"} { // 출력 언어와 상관없이 같은 결과
		t.Setenv("CHIRON_LANG", lang)
		t.Setenv("CHIRON_AI_LANG", lang)
		for _, s := range englishJudging {
			if !extract.IsJudgingText(s) {
				t.Errorf("[%s] judging sentence kept: %q", lang, s)
			}
		}
		for _, s := range englishBehaviour {
			if why := extract.AgentTextViolation(s); why != "" {
				t.Errorf("[%s] behaviour sentence cleared (%s): %q", lang, why, s)
			}
		}
	}

	// 끝에서 끝까지(가짜 AI 응답, 영어 기록): 감정·성격 단정은 비우고, 행동은 남기고, 라벨 인용은 버리고,
	// 해명은 주의할 점이 아니며, 팀장 감정 평가는 상태 후보가 아니다. 본인 말은 남는다.
	in := extract.Input{
		Member: "⟦P3⟧",
		Axes: []extract.Axis{
			{Key: "feedback", Label: "Feedback", Description: "What they do after a review", Kind: extract.AxisTrait},
			{Key: "st_energy", Label: "Energy", Description: "1 drained ~ 5 full", Kind: extract.AxisState, Sensitive: true},
		},
		Note: "She said her MBTI is INFP.\nAfter the review she fixed the doc the same day.\nShe said she slept badly this week.\n" +
			"Honestly she seems burned out, no energy at all.\nShe said the review was late because of the incident.",
	}
	mk := func(quote, behavior, statement, pol, mode, grade string) map[string]any {
		return map[string]any{"axis_key": "feedback", "mode": mode, "grade": grade, "quote": quote, "situation": nil, "behavior": behavior,
			"relation": "new", "polarity": pol, "hypothesis_id": nil, "proposed_statement": statement, "user_interpretation": false,
			"sensitive": []string{}, "scenario_id": nil}
	}
	reply, _ := json.Marshal(map[string]any{"candidates": []map[string]any{
		mk("She said her MBTI is INFP", "Mentioned her type", "Prefers to work alone", "strength", "said", "G2"),
		mk("After the review she fixed the doc the same day", "Fixed the doc the same day as the review (1 time)", "When reviewed, fixes the doc that day", "strength", "did", "G1"),
		mk("she fixed the doc the same day", "Diligent about docs", "When reviewed, she is meticulous", "strength", "did", "G1"),
		mk("After the review she fixed", "Anxious after reviews, so rushes fixes", "When reviewed, she is lazy about tests", "caution", "did", "G1"),
		mk("She said the review was late because of the incident", "Said the incident delayed the review", "", "caution", "said", "G2"),
	}, "unanswered_axes": []string{}, "state_candidates": []map[string]any{
		{"axis_key": "st_energy", "quote": "Honestly she seems burned out, no energy at all", "quote_kind": "user_assessment", "stated_level": nil},
		{"axis_key": "st_energy", "quote": "She said she slept badly this week", "quote_kind": "self_report", "stated_level": nil},
	}})
	p, err := extract.BuildPrompt(in, extract.Templates{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := extract.Parse(string(reply), p.User, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 3 {
		t.Fatalf("candidates %+v rejected %+v", res.Candidates, res.Rejected)
	}
	if c := res.Candidates[0]; c.Behavior == "" || c.ProposedStatement == "" {
		t.Errorf("behaviour cleared: %+v", c)
	}
	for _, c := range res.Candidates[1:] {
		if c.Behavior != "" || c.ProposedStatement != "" {
			t.Errorf("English judgment kept (%s): %+v", c.Polarity, c)
		}
	}
	if len(res.StateCandidates) != 1 || res.StateCandidates[0].QuoteKind != extract.QuoteSelfReport {
		t.Errorf("state candidates %+v", res.StateCandidates)
	}
	want := map[extract.Reason]bool{extract.ReasonForbiddenInQuote: true, extract.ReasonExplanationNotCaution: true, extract.ReasonEmotionAssessment: true}
	for _, r := range res.Rejected {
		delete(want, r.Reason)
	}
	if len(want) != 0 {
		t.Errorf("not rejected: %v (%+v)", want, res.Rejected)
	}

	// 같은 영어 검사가 각 출력 경로에서 실제로 버리거나 비우는지(가짜 AI 응답) — 지우거나 태그 뒤로 숨기면 여기서 깨진다.
	requireTest(t, "internal/extract", "TestForbiddenBoundaryEnglish")
	requireTest(t, "internal/extract", "TestBothLanguagesAlwaysChecked")
	requireTest(t, "internal/extract", "TestEmotionAssessmentEnglish")
	requireTest(t, "internal/extract", "TestExplanationEnglish")
	requireTest(t, "internal/extract", "TestParseEnglishOutput")
	requireTest(t, "internal/feedbackdraft", "TestMakeDropsEnglishJudgments")
	requireTest(t, "internal/judgecheck", "TestParseEnglishJudgments")
	requireTest(t, "internal/rehearse", "TestEnglishPersonaOutputChecked")
	requireTest(t, "internal/cxfeedback", "TestSuggestClearsEnglishPersonJudgment")
	requireTest(t, "internal/statetrack", "TestNoCausalWordsEnglish")
	// 영어 출력 지시의 예시도 행동 서술이다(예시 자체가 금지어 검사를 지난다).
	requireTest(t, "internal/extract", "TestEnglishPrompt")
}

// 1:1 나만 보는 메모(025)는 store 의 1:1 진행 파일·보관 정리와 그 API 에서만 읽고 쓴다 —
// AI 보내기·근거 후보 뽑기·내보내기 요약·수집기 어디에서도 읽지 않는다.
func TestPrivateNoteStaysPrivate(t *testing.T) {
	allowed := map[string]bool{"internal/store/one_on_one.go": true, "internal/store/retention.go": true, "internal/http/handlers/meeting_talk.go": true,
		"internal/http/routes_meetings.go": true, "internal/i18n/messages_ko.go": true, "internal/i18n/messages_en.go": true}
	re := regexp.MustCompile(`private_note|PrivateNote`)
	for path, text := range sourceFiles(t, "internal", ".go") {
		if strings.HasSuffix(path, "_test.go") || allowed[path] {
			continue
		}
		if m := re.FindString(text); m != "" {
			t.Errorf("%s reads %s (the private note stays in the 1:1 screen)", path, m)
		}
	}
	requireTest(t, "internal/store", "TestMeetingTalkFillCarryAndPrivate")
}
