import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation, useNavigate } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { MEMBER } from "@/src/pages/members/__tests__/fixtures";
import type { CandidatePayload } from "@/src/shared/api/meetings";
import type { ReviewCandidate, ReviewList, ReviewStateCandidate } from "@/src/shared/api/review";
import { stubApi } from "@/src/test-utils/fakeApi";

function Where() {
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  return (
    <>
      <span data-testid="where">{pathname + search}</span>
      <button type="button" onClick={() => navigate(-1)}>테스트 뒤로</button>
    </>
  );
}

const where = () => screen.getByTestId("where").textContent;

function renderAt(entries: string[]) {
  return renderApp(entries, { extra: <Where /> });
}

/** 데스크톱 폭(≥1024px): 목록 + 원문 패널. jsdom 기본(matchMedia 없음)은 폰 폭. */
function wide() {
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: true, media: query, addEventListener: () => undefined, removeEventListener: () => undefined }));
}

afterEach(() => { vi.unstubAllGlobals(); });

const PAYLOAD: CandidatePayload = {
  axisKey: "intake", mode: "said", grade: "G2", quote: "질문을 먼저 정리했어요", quoteVerified: true, quoteStart: 4, quoteEnd: 15,
  relation: "new", userInterpretation: false, sensitiveFlags: [], sensitiveAxis: false, defaultDiscard: false, adjusted: [], needsCheck: [],
};

function cand(id: string, over: Partial<ReviewCandidate> = {}): ReviewCandidate {
  return {
    id, state: "pending", decidedAt: null, payload: PAYLOAD, sensitiveFlags: [],
    memberId: "01B", memberName: "윤서", sourceKind: "meeting", sourceId: "MT1", source: "meeting",
    sourceAt: "2026-11-20T00:00:00.000Z", createdAt: `2026-11-21T00:00:0${id.length}.000Z`, ...over,
  };
}

const STATE: ReviewStateCandidate = {
  id: "SC1", memberId: "01B", axisKey: "st_energy", quote: "요즘 퇴근이 늦다",
  quoteKind: "self_report", statedLevel: null, state: "pending", memberName: "윤서", meetingId: "MT1",
  sourceAt: "2026-11-20T00:00:00.000Z", createdAt: "2026-11-21T00:00:09.000Z",
};

const EMPTY: ReviewList = { candidates: [], stateCandidates: [] };

function base(lists: Record<string, ReviewList>, slackOn = true) {
  const routes: Record<string, (body: unknown) => unknown> = {
    "GET /members": () => ({ members: [{ ...MEMBER, id: "01B", displayName: "윤서" }, { ...MEMBER, id: "01C", displayName: "다인" }] }),
    "GET /members/01B/axes": () => ({ axes: [{ key: "intake", label: "일 받는 방식" }] }),
    "GET /slack": () => ({ settings: { enabled: slackOn }, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
  };
  for (const [q, list] of Object.entries(lists)) { routes[`GET /candidates?${q}`] = () => list; }
  return routes;
}

describe("근거 후보", () => {
  it("칩 전환은 replace 이고, 연습 칩은 API 에 rehearsal 로 묻는다. 슬랙 수집이 꺼져 있으면 슬랙 칩이 없다", async () => {
    const asked: string[] = [];
    const routes = base({}, false);
    const fetchMock = stubApi(routes);
    fetchMock.mockImplementation(async (input: RequestInfo | URL) => {
      const url = String(input);
      const path = url.slice(url.indexOf("/v1") + 3);
      if (path.startsWith("/candidates")) { asked.push(path); return new Response(JSON.stringify(EMPTY), { status: 200 }); }
      const handler = routes[`GET ${path}`] as ((body: unknown) => unknown) | undefined;
      return new Response(JSON.stringify(handler ? handler(undefined) : {}), { status: handler ? 200 : 404 });
    });
    renderAt(["/", "/review"]);
    // 화면 안 탭이 먼저, 필터는 한 버튼 — 칩 줄이 탭 위에 늘어서지 않는다.
    const tabs = await screen.findByRole("navigation", { name: "근거 후보 나눠 보기" });
    const filter = await screen.findByRole("button", { name: "필터" });
    expect(tabs.compareDocumentPosition(filter) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByRole("group", { name: "출처" })).toBeNull();
    fireEvent.click(filter);
    const sources = within(await screen.findByRole("group", { name: "출처" }));
    await waitFor(() => expect(sources.getByText("판단 점검")).toBeInTheDocument());
    expect(sources.queryByText("슬랙")).toBeNull();
    fireEvent.click(sources.getByText("연습"));
    await waitFor(() => expect(where()).toBe("/review?source=practice"));
    await waitFor(() => expect(asked).toContain("/candidates?source=rehearsal&state=pending"));
    fireEvent.click(screen.getByRole("combobox", { name: /팀원/ }));
    fireEvent.click(await screen.findByRole("option", { name: "다인" }));
    await waitFor(() => expect(where()).toBe("/review?source=practice&member=01C"));
    // 걸린 조건은 칩으로 남고 × 로 푼다.
    fireEvent.click(await screen.findByRole("button", { name: "다인 조건 풀기" }));
    await waitFor(() => expect(where()).toBe("/review?source=practice"));
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: /닫기/ }));
    fireEvent.click(await screen.findByRole("button", { name: "테스트 뒤로" }));
    await waitFor(() => expect(where()).toBe("/"));
  });

  it("판단은 출처별 주소로 가고, 판단한 장은 상태 글자 + 되돌리기로 남는다", async () => {
    wide();
    const posts: [string, unknown][] = [];
    const record = (path: string, state: string) => (body: unknown) => { posts.push([path, body]); return { ...cand("x"), state, decidedAt: "2026-11-27T00:00:00.000Z" }; };
    stubApi({
      ...base({
        "state=pending": { candidates: [
          cand("C1"), cand("C22", { sourceKind: "slack", sourceId: "P1", source: "slack" }),
          cand("C333", { sourceKind: "rehearsal", sourceId: "R1", source: "rehearsal" }),
        ], stateCandidates: [] },
        "state=done": EMPTY,
      }),
      "GET /meetings/MT1": () => ({ meeting: { id: "MT1", rawNote: "그때 질문을 먼저 정리했어요 그래서" } }),
      "POST /meetings/MT1/candidates/C1": record("meeting", "approved"),
      "POST /slack/pulls/P1/candidates/C22": record("slack", "discarded"),
      "POST /rehearsals/R1/candidates/C333": record("rehearsal", "approved"),
      "POST /meetings/MT1/candidates/C1/undo": record("undo", "pending"),
    });
    renderAt(["/review"]);
    await screen.findAllByRole("button", { name: "승인" });
    const cards = () => screen.getAllByRole("article");
    fireEvent.click(within(cards()[0]).getByRole("button", { name: "승인" }));
    await waitFor(() => expect(posts.map((p) => p[0])).toEqual(["meeting"]));
    fireEvent.click(within(cards()[1]).getByRole("button", { name: "버림" }));
    await waitFor(() => expect(posts.map((p) => p[0])).toEqual(["meeting", "slack"]));
    fireEvent.click(within(cards()[2]).getByRole("button", { name: "승인" }));
    await waitFor(() => expect(posts.map((p) => p[0])).toEqual(["meeting", "slack", "rehearsal"]));
    expect(posts[1][1]).toEqual({ action: "discard" });
    await waitFor(() => expect(within(cards()[0]).getByText("승인함")).toBeInTheDocument());
    expect(within(cards()[0]).getByRole("button", { name: "되돌리기" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /확인한 것/ })).toHaveTextContent("3");
  });

  // 주의할 점 후보는 카드 meta 에 짧게, 고쳐서 승인할 때 강점·주의할 점을 바꿀 수 있다.
  it("주의할 점 후보는 meta 에 표시되고, 고쳐서 승인으로 구분을 바꿔 보낸다", async () => {
    wide();
    const posts: unknown[] = [];
    stubApi({
      ...base({
        "state=pending": { candidates: [
          cand("C1", { payload: { ...PAYLOAD, polarity: "caution", behavior: "마감 이틀 전까지 공유하지 않음" } }), cand("C22"),
        ], stateCandidates: [] },
        "state=done": EMPTY,
      }),
      "GET /meetings/MT1": () => ({ meeting: { id: "MT1", rawNote: "그때 질문을 먼저 정리했어요 그래서" } }),
      "POST /meetings/MT1/candidates/C1": (body) => { posts.push(body); return { ...cand("C1"), state: "edited", decidedAt: "2026-11-27T00:00:00.000Z" }; },
    });
    renderAt(["/review"]);
    await screen.findAllByRole("button", { name: "승인" });
    const cards = () => screen.getAllByRole("article");
    expect(cards()[0]).toHaveTextContent("일 받는 방식 · 과거 사례(말) · 주의할 점");
    expect(cards()[1]).not.toHaveTextContent("주의할 점");
    expect(cards()[1]).toHaveTextContent("강점"); // 강점도 표시
    fireEvent.click(within(cards()[0]).getByRole("button", { name: "고쳐서 승인" }));
    const form = within(cards()[0]).getByRole("form", { name: "고쳐서 승인" });
    const pick = within(form).getByRole("combobox", { name: "강점·주의할 점" });
    expect(pick).toHaveTextContent("주의할 점");
    fireEvent.click(pick);
    fireEvent.click(await screen.findByRole("option", { name: "강점" }));
    fireEvent.click(within(form).getByRole("button", { name: "고쳐서 승인" }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]).toMatchObject({ action: "edit", polarity: "strength" });
  });

  // AI 는 6축에 딱 맞지 않는 행동을 가장 가까운 성향에 붙인다 — 고쳐서 승인에서 성향을 바꿔 보낼 수 있다.
  it("고쳐서 승인에서 성향을 바꿔 보낸다(새 가설 후보만, 지지·반대 후보는 성향을 고르지 않는다)", async () => {
    wide();
    const posts: unknown[] = [];
    stubApi({
      ...base({
        "state=pending": { candidates: [cand("C1"), cand("C22", { payload: { ...PAYLOAD, relation: "support", hypothesisId: "h1" } })], stateCandidates: [] },
        "state=done": EMPTY,
      }),
      "GET /members/01B/axes": () => ({ axes: [{ key: "intake", label: "일 받는 방식" }, { key: "channel", label: "소통 채널" }] }),
      "GET /meetings/MT1": () => ({ meeting: { id: "MT1", rawNote: "그때 질문을 먼저 정리했어요 그래서" } }),
      "POST /meetings/MT1/candidates/C1": (body) => { posts.push(body); return { ...cand("C1"), state: "edited", decidedAt: "2026-11-27T00:00:00.000Z" }; },
    });
    renderAt(["/review"]);
    await screen.findAllByRole("button", { name: "승인" });
    const cards = () => screen.getAllByRole("article");
    fireEvent.click(within(cards()[1]).getByRole("button", { name: "고쳐서 승인" }));
    expect(within(within(cards()[1]).getByRole("form", { name: "고쳐서 승인" })).queryByRole("combobox", { name: "성향" })).toBeNull();
    fireEvent.click(within(cards()[0]).getByRole("button", { name: "고쳐서 승인" }));
    const form = within(cards()[0]).getByRole("form", { name: "고쳐서 승인" });
    const pick = await within(form).findByRole("combobox", { name: "성향" });
    expect(pick).toHaveTextContent("일 받는 방식");
    fireEvent.click(pick);
    fireEvent.click(await screen.findByRole("option", { name: "소통 채널" }));
    fireEvent.click(within(form).getByRole("button", { name: "고쳐서 승인" }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]).toMatchObject({ action: "edit", axisKey: "channel" });
  });

  it("원문 패널은 고른 후보의 면담 원문에서 인용을 강조한다", async () => {
    wide();
    stubApi({
      ...base({ "state=pending": { candidates: [cand("C1")], stateCandidates: [] }, "state=done": EMPTY }),
      "GET /meetings/MT1": () => ({ meeting: { id: "MT1", rawNote: "그때는 질문을 먼저 정리했어요. 그래서" } }),
    });
    renderAt(["/review"]);
    const panel = await screen.findByRole("complementary", { name: "원문" });
    await waitFor(() => expect(panel.querySelector("mark")?.textContent).toBe("질문을 먼저 정리했어요"));
    expect(panel).toHaveTextContent("윤서 · 면담 11/20");
  });

  it("상태 후보는 1~5 를 골라야 승인되고, 고른 단계로 확정한다", async () => {
    let sent: unknown = null;
    stubApi({
      ...base({ "state=pending": { candidates: [], stateCandidates: [STATE] }, "state=done": EMPTY }),
      "POST /state-candidates/SC1/confirm": (body) => { sent = body; return {}; },
    });
    renderAt(["/review"]);
    const approve = await screen.findByRole("button", { name: "승인" });
    expect(approve).toBeDisabled();
    fireEvent.click(screen.getByLabelText("에너지 3"));
    fireEvent.click(approve);
    await waitFor(() => expect(sent).toEqual({ level: 3, basisNote: "요즘 퇴근이 늦다", basisMode: "said" }));
  });

  it("상태 후보는 모름을 골라 승인하면 level null 로 확정한다", async () => {
    let sent: unknown = null;
    stubApi({
      ...base({ "state=pending": { candidates: [], stateCandidates: [STATE] }, "state=done": EMPTY }),
      "POST /state-candidates/SC1/confirm": (body) => { sent = body; return {}; },
    });
    renderAt(["/review"]);
    const approve = await screen.findByRole("button", { name: "승인" });
    expect(approve).toBeDisabled();
    fireEvent.click(screen.getByLabelText("에너지 모름"));
    expect(approve).toBeEnabled();
    fireEvent.click(approve);
    await waitFor(() => expect(sent).toEqual({ level: null, basisNote: "요즘 퇴근이 늦다", basisMode: "said" }));
  });

  it("판단한 상태 후보는 상태 글자 + 되돌리기, 누르면 대기로 돌아와 다시 판단할 수 있다", async () => {
    const calls: string[] = [];
    stubApi({
      ...base({ "state=pending": { candidates: [], stateCandidates: [STATE] }, "state=done": EMPTY }),
      "POST /state-candidates/SC1/confirm": () => { calls.push("confirm"); return {}; },
      "POST /state-candidates/SC1/discard": () => { calls.push("discard"); return {}; },
      "POST /state-candidates/SC1/undo": () => { calls.push("undo"); return {}; },
    });
    renderAt(["/review"]);
    fireEvent.click(await screen.findByLabelText("에너지 2"));
    fireEvent.click(screen.getByRole("button", { name: "승인" }));
    const card = () => screen.getByRole("article", { name: "에너지 상태 후보" });
    await waitFor(() => expect(within(card()).getByText("승인했어요")).toBeInTheDocument());
    expect(within(card()).queryByRole("button", { name: "승인" })).toBeNull();
    fireEvent.click(within(card()).getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(calls).toEqual(["confirm", "undo"]));
    await waitFor(() => expect(within(screen.getByRole("article", { name: "에너지 상태 후보" })).getByRole("button", { name: "승인" })).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "버림" }));
    await waitFor(() => expect(within(screen.getByRole("article", { name: "에너지 상태 후보" })).getByText("버렸어요")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(calls).toEqual(["confirm", "undo", "discard", "undo"]));
  });

  it("민감 후보는 접혀 있고 [펼치기][버림]", async () => {
    stubApi(base({ "state=pending": { candidates: [cand("C1", { payload: { ...PAYLOAD, defaultDiscard: true, sensitiveFlags: ["health"] } })], stateCandidates: [] }, "state=done": EMPTY }));
    renderAt(["/review"]);
    expect(await screen.findByText("민감할 수 있는 내용 · 기본 버림")).toBeInTheDocument();
    expect(screen.queryByText(/질문을 먼저 정리했어요/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "펼치기" }));
    expect(screen.getByText(/질문을 먼저 정리했어요/)).toBeInTheDocument();
  });

  it("폰은 한 장씩 n/N", async () => {
    stubApi(base({ "state=pending": { candidates: [cand("C1"), cand("C22")], stateCandidates: [] }, "state=done": EMPTY }));
    renderAt(["/review"]);
    expect(await screen.findByText("1/2")).toBeInTheDocument();
    expect(screen.getAllByRole("article")).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "다음 후보" }));
    expect(screen.getByText("2/2")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "이전 후보" })).toBeInTheDocument();
  });

  it("빈 상태: 모두 확인 [오늘로] · 필터 결과 0 [필터 지우기] · 확인한 것 0", async () => {
    stubApi(base({ "state=pending": EMPTY, "state=done": { candidates: [cand("C1", { state: "approved", decidedAt: "2026-11-26T00:00:00.000Z" })], stateCandidates: [] } }));
    const first = renderAt(["/review"]);
    expect(await screen.findByText("후보를 모두 확인했어요")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "오늘로" })).toHaveAttribute("href", "/");
    first.unmount();

    stubApi(base({ "member=01C&state=pending": EMPTY, "member=01C&state=done": EMPTY }));
    const second = renderAt(["/review?member=01C"]);
    fireEvent.click(await screen.findByRole("button", { name: "필터 지우기" }));
    await waitFor(() => expect(where()).toBe("/review"));
    second.unmount();

    stubApi(base({ "state=pending": { candidates: [cand("C1")], stateCandidates: [] }, "state=done": EMPTY }));
    renderAt(["/review?tab=done"]);
    expect(await screen.findByText("아직 확인한 후보가 없어요")).toBeInTheDocument();
  });
});

describe("근거 후보 · 이름 확인 대기", () => {
  it("성씨 붙임 확인이 필요한 출처는 목록 위에 이유·자동으로 넣은 수를 보이고, 확인하면 슬랙 주소로 보내고 목록을 다시 부른다", async () => {
    const joins = [{ sourceKind: "slack" as const, sourceId: "P1", memberId: "01B", memberName: "윤서", pending: 2, auto: 5, joined: [{ text: "김가람", token: "⟦P3⟧", display: "가람" }] }];
    let confirmed = false;
    const posts: string[] = [];
    stubApi({
      ...base({ "state=done": EMPTY }),
      "GET /candidates?state=pending": () => confirmed ? EMPTY : { candidates: [cand("C1", { sourceKind: "slack", sourceId: "P1", source: "slack" })], stateCandidates: [], joins },
      "POST /slack/pulls/P1/joins/confirm": () => { posts.push("P1"); confirmed = true; return { ok: true }; },
    });
    renderAt(["/review"]);
    const note = await screen.findByRole("note");
    expect(within(note).getByText("윤서 님 근거에 이름 확인이 필요해요 (슬랙)")).toBeInTheDocument();
    expect(within(note).getByText("자동으로 넣은 근거 5개 · 기다리는 후보 2개")).toBeInTheDocument();
    expect(within(note).getByText("「김가람」 → 가람 님과 같은 사람")).toBeInTheDocument();
    expect(within(note).getByRole("link", { name: "가명 처리에서 따로 등록" })).toHaveAttribute("href", "/settings/pseudonyms");
    fireEvent.click(within(note).getByRole("button", { name: "같은 사람이 맞아요" }));
    await waitFor(() => expect(posts).toEqual(["P1"]));
    expect(await screen.findByText("확인했어요")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("note")).toBeNull());
  });

  it("확인한 것 탭에는 알림이 없다", async () => {
    const joins = [{ sourceKind: "meeting" as const, sourceId: "MT1", memberId: "01B", memberName: "윤서", pending: 1, joined: [{ text: "김가람", token: "⟦P3⟧", display: "가람" }] }];
    stubApi(base({ "state=pending": { candidates: [cand("C1")], stateCandidates: [], joins }, "state=done": { candidates: [cand("C9", { state: "approved", decidedAt: "2026-11-26T00:00:00.000Z" })], stateCandidates: [] } }));
    renderAt(["/review?tab=done"]);
    await screen.findAllByRole("link", { name: "윤서 열기" });
    expect(screen.queryByRole("note")).toBeNull();
  });
});

describe("근거 후보 in English", () => {
  it("shows the title, tabs, filter, a candidate's source and the phone pager in English", async () => {
    stubApi({ ...base({ "state=pending": { candidates: [cand("C1", { memberName: "Yoon" })], stateCandidates: [{ ...STATE, memberName: "Yoon", quote: "I leave late these days" }] }, "state=done": EMPTY }),
      "GET /members/01B/axes": () => ({ axes: [{ key: "intake", label: "How they take on work" }] }) });
    renderApp("/review", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Evidence candidates" })).toBeInTheDocument();
    expect(await screen.findByText("1/2")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /^Pending/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /^Reviewed/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Filter/ })).toBeInTheDocument();
    expect(screen.getAllByText(/^1:1 11\/20$/).length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: "Next candidate" })).toBeInTheDocument();
  });

  it("shows the all-reviewed empty state in English", async () => {
    stubApi(base({ "state=pending": EMPTY, "state=done": { candidates: [cand("C1", { state: "approved", decidedAt: "2026-11-26T00:00:00.000Z" })], stateCandidates: [] } }));
    renderApp("/review", { lang: "en" });
    expect(await screen.findByText("All candidates reviewed")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to Today" })).toHaveAttribute("href", "/");
  });

  it("never had a candidate: says where they come from, not 'All candidates reviewed'", async () => {
    stubApi(base({ "state=pending": EMPTY, "state=done": EMPTY }));
    renderApp("/review", { lang: "en" });
    expect(await screen.findByText("No evidence candidates yet")).toBeInTheDocument();
    expect(screen.getByText(/after you save a 1:1 record/)).toBeInTheDocument();
    expect(screen.queryByText("All candidates reviewed")).toBeNull();
  });

  it("each card links to the member and to the 1:1 or practice it came from (a Slack source has no page)", async () => {
    stubApi(base({ "state=pending": { candidates: [cand("C1"), cand("C22", { sourceKind: "rehearsal", sourceId: "RH1", source: "rehearsal" }), cand("C333", { sourceKind: "slack", sourceId: "SP1", source: "slack" })], stateCandidates: [STATE] }, "state=done": EMPTY }));
    renderApp("/review", { lang: "en" });
    const members = await screen.findAllByRole("link", { name: "Open 윤서" });
    expect(members[0]).toHaveAttribute("href", "/members/01B");
    const sources = screen.getAllByRole("link", { name: /^Open the source:/ }).map((a) => a.getAttribute("href"));
    expect(sources.length).toBeGreaterThan(0);
    expect(sources.every((h) => h === "/members/01B/meetings/MT1" || h === "/members/01B/practice/RH1")).toBe(true);
  });
});
