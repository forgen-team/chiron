import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { CXFeature, CXFeatureResult, CXFeedback, CXSettings, CXTally } from "@/src/shared/api/cx";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { selectListbox, selectOptions } from "@/src/test-utils/select";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}
const where = () => screen.getByTestId("where").textContent;
const renderAt = (path: string) => renderApp(path, { extra: <Where /> });

afterEach(() => { vi.unstubAllGlobals(); });

const SETTINGS: CXSettings = { enabled: true, channels: ["C0CXDESK1"], repos: ["acme/app"], days: 30, minSample: 10, ackAt: "2026-11-27T00:00:00.000Z" };
const COUNTS = { features: 2, prs: 2, feedback: 3, pending: 1, unsuggested: 0, lastFeedbackAt: null };

const PR_URL = "https://github.com/acme/app/pull/12";
const SLACK = "https://acme.slack.com/archives/C0CXDESK1/p1700000001000001";

const FEATURES: CXFeature[] = [
  { id: "F2", title: "문자 발송", releasedAt: "2026-11-20T00:00:00.000Z", parts: [], prs: [], members: [], counts: { praise: 0, question: 1, complaint: 0, bug: 0, pending: 0 } },
  { id: "F1", title: "예약 화면", releasedAt: "2026-11-01T00:00:00.000Z", parts: [],
    prs: [{ id: "P1", featureId: "F1", repo: "acme/app", number: 12, title: "예약 화면 새로 고침", url: PR_URL, mergedAt: "2026-11-01T00:00:00.000Z",
      authors: [{ login: "jieun-dev", role: "author", memberId: "01M", memberName: "지은" }] }],
    members: [{ id: "01M", name: "지은" }], counts: { praise: 3, question: 0, complaint: 0, bug: 1, pending: 1 } },
];

const HELD: CXTally = { praise: 3, question: 0, complaint: 0, bug: 1, n: 4, positiveShare: null };

const RESULT: CXFeatureResult = {
  ...FEATURES[1], minSample: 10, tally: HELD,
  months: [{ month: "2026-10", praise: 0, question: 0, complaint: 0, bug: 0, n: 0, positiveShare: null }, { month: "2026-11", ...HELD }],
  evidence: [{ id: "E1", kind: "praise", permalink: SLACK, text: "예약이 빨라졌어요", postedAt: "2026-11-10T00:00:00.000Z", featureId: "F1", featureTitle: "예약 화면", prLinks: [PR_URL] }],
};

const PENDING: CXFeedback = {
  id: "Q1", channelId: "C0CXDESK1", ts: "1700000001.000001", permalink: SLACK, text: "예약 저장이 안 돼요", postedAt: "2026-11-10T00:00:00.000Z",
  suggestion: { featureId: "F1", featureTitle: "예약 화면", prLinks: [PR_URL], kind: "bug", confidence: 0.82, reason: "예약 저장을 말함", suggestedAt: "2026-11-11T00:00:00.000Z" },
  state: "pending", featureId: null, featureTitle: null, prLinks: [], kind: null, decidedAt: null,
};

function routes(over: Record<string, (body: unknown) => unknown> = {}) {
  return {
    "GET /cx": () => ({ settings: SETTINGS, status: COUNTS }),
    "GET /cx/features": () => ({ features: FEATURES }),
    "GET /cx/features/F1": () => RESULT,
    "GET /cx/feedback?state=pending": () => ({ feedback: [PENDING] }),
    "GET /cx/feedback?state=decided": () => ({ feedback: [] }),
    "GET /members": () => ({ members: [] }),
    ...over,
  };
}

describe("기능 피드백(/work/feedback)", () => {
  it("is off until CX feedback is switched on, with a link to its settings", async () => {
    stubApi(routes({ "GET /cx": () => ({ settings: { ...SETTINGS, enabled: false }, status: COUNTS }) }));
    renderAt("/work/feedback");
    expect(await screen.findByText("CX 피드백 가져오기가 꺼져 있어요")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "CX 피드백 설정" })).toHaveAttribute("href", "/settings/cx");
  });

  it("lists features by release time with who made them and the confirmed counts — never a score", async () => {
    stubApi(routes());
    renderAt("/work/feedback");
    const list = await screen.findByRole("list", { name: "기능" });
    const rows = within(list).getAllByRole("link");
    expect(rows.map((r) => r.textContent?.split("출시")[0])).toEqual(["문자 발송", "예약 화면"]);
    expect(within(list).getByText("대기 1")).toBeInTheDocument();
    expect(rows[1]).toHaveTextContent("지은 · 칭찬 3 · 불만 0 · 버그 1 · 문의 0");
    expect(rows[1]).toHaveAttribute("href", "/work/feedback?item=F1");
    expect(document.body.textContent).not.toMatch(/점수|순위|랭킹/);
  });

  it("shows a feature's result as 판단 보류 with the sample size, the monthly trend and links to every message and PR", async () => {
    stubApi(routes());
    renderAt("/work/feedback?item=F1");
    const result = await screen.findByRole("list", { name: "결과" });
    expect(result).toHaveTextContent("판단 보류");
    expect(result).toHaveTextContent("칭찬 3 · 불만 0 · 버그 1 · 문의 0 · 표본 4 · 표본 10건부터 비율을 보여요");
    expect(screen.getByRole("list", { name: "달별 추이" })).toHaveTextContent("2026년 10월 · 피드백 없음");
    const evidence = within(screen.getByRole("list", { name: "근거 피드백" })).getByRole("link");
    expect(evidence).toHaveAttribute("href", SLACK);
    expect(evidence).toHaveAttribute("target", "_blank");
    expect(within(screen.getByRole("list", { name: "PR" })).getByRole("link")).toHaveAttribute("href", PR_URL);
  });

  it("confirms a candidate like 근거 후보: confidence and evidence links, 승인 then 되돌리기", async () => {
    const decided: unknown[] = [];
    stubApi(routes({
      "POST /cx/feedback/Q1/decide": (body) => {
        decided.push(body);
        const d = body as { action: string };
        return d.action === "undo" ? PENDING : { ...PENDING, state: "approved", kind: "bug", featureId: "F1", featureTitle: "예약 화면", prLinks: [PR_URL] };
      },
    }));
    renderAt("/work/feedback?tab=pending");
    const card = await screen.findByText("버그 · 예약 화면 · 확신도 높음(82%)");
    const list = screen.getByRole("list", { name: "CX 피드백 후보" });
    expect(card).toBeInTheDocument();
    expect(within(list).getByRole("link", { name: "슬랙 원문" })).toHaveAttribute("href", SLACK);
    expect(within(list).getByRole("link", { name: "PR #12" })).toHaveAttribute("href", PR_URL);
    expect(list).toHaveTextContent("AI: 예약 저장을 말함");
    fireEvent.click(within(list).getByRole("button", { name: "승인" }));
    await waitFor(() => expect(decided).toEqual([{ action: "approve" }]));
    fireEvent.click(await within(list).findByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(decided).toEqual([{ action: "approve" }, { action: "undo" }]));
  });

  it("edits before approving: kind and a feature released before the message", async () => {
    let body: unknown = null;
    stubApi(routes({ "POST /cx/feedback/Q1/decide": (b) => { body = b; return { ...PENDING, state: "edited", kind: "complaint" }; } }));
    renderAt("/work/feedback?tab=pending");
    fireEvent.click(await screen.findByRole("button", { name: "고쳐서 승인" }));
    const form = screen.getByRole("form", { name: "고쳐서 승인" });
    const feature = within(form).getByRole("combobox", { name: "기능" });
    expect(selectOptions(feature).map((o) => o.textContent)).toEqual(["특정 기능 없음", "예약 화면"]);
    const kind = within(form).getByRole("combobox", { name: "종류" });
    fireEvent.click(kind);
    fireEvent.click(within(selectListbox(kind)).getByRole("option", { name: "불만" }));
    fireEvent.click(within(form).getByRole("button", { name: "고쳐서 승인" }));
    await waitFor(() => expect(body).toEqual({ action: "edit", kind: "complaint", featureId: "F1" }));
  });

  // 값 "" 항목(특정 기능 없음·기능 고르기): 키트 beta.28 까지는 seed 숨은 <select> 에 key "" 가 두 번 생겨 경고가 났다(beta.29 에서 고침).
  // 실제 셸에는 CX 데이터가 없어 화면 확인을 못 했다 — 고른 값이 "" 로 돌아오는지와 콘솔 오류 0 을 여기서 고정한다.
  it("edit-approve: picking 특정 기능 없음 (value \"\") after a feature sends featureId null, with no console errors", async () => {
    const errors = vi.spyOn(console, "error");
    let body: unknown = null;
    stubApi(routes({ "POST /cx/feedback/Q1/decide": (b) => { body = b; return { ...PENDING, state: "edited" }; } }));
    renderAt("/work/feedback?tab=pending");
    fireEvent.click(await screen.findByRole("button", { name: "고쳐서 승인" }));
    const form = screen.getByRole("form", { name: "고쳐서 승인" });
    const feature = within(form).getByRole("combobox", { name: "기능" });
    fireEvent.click(feature);
    fireEvent.click(within(selectListbox(feature)).getByRole("option", { name: "예약 화면" }));
    expect(feature).toHaveTextContent("예약 화면");
    fireEvent.click(feature);
    fireEvent.click(within(selectListbox(feature)).getByRole("option", { name: "특정 기능 없음" }));
    expect(feature).toHaveTextContent("특정 기능 없음");
    fireEvent.click(within(form).getByRole("button", { name: "고쳐서 승인" }));
    await waitFor(() => expect(body).toEqual({ action: "edit", kind: "bug", featureId: null }));
    expect(errors.mock.calls.map((c) => String(c[0]).slice(0, 80))).toEqual([]);
    errors.mockRestore();
  });

  it("grouping: picking 기능 고르기 (value \"\") again switches 묶기 off, with no console errors", async () => {
    const errors = vi.spyOn(console, "error");
    stubApi(routes());
    renderAt("/work/feedback?item=F1");
    const into = await screen.findByRole("combobox", { name: "이 기능을 다른 기능에 묶기" });
    const group = screen.getByRole("button", { name: "묶기" });
    expect(group).toBeDisabled();
    fireEvent.click(into);
    fireEvent.click(within(selectListbox(into)).getByRole("option", { name: "문자 발송" }));
    expect(group).toBeEnabled();
    fireEvent.click(into);
    fireEvent.click(within(selectListbox(into)).getByRole("option", { name: "기능 고르기" }));
    expect(into).toHaveTextContent("기능 고르기");
    expect(group).toBeDisabled();
    expect(errors.mock.calls.map((c) => String(c[0]).slice(0, 80))).toEqual([]);
    errors.mockRestore();
  });

  it("runs AI 후보 뽑기 from the page action and shows the name hold instead of sending", async () => {
    let calls = 0;
    stubApi(routes({
      "POST /cx/suggest": () => {
        calls++;
        return new Reply(409, { error: { code: "PSEUDONYM_HOLD", message: "보류", requestId: "t" }, findings: [{ kind: "name_candidate", text: "박서준" }] });
      },
    }));
    renderAt("/work/feedback");
    await screen.findByRole("list", { name: "기능" });
    fireEvent.click(screen.getByRole("button", { name: "더 보기" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "AI 후보 뽑기" }));
    expect(await screen.findByRole("region", { name: "전송 보류" })).toHaveTextContent("「박서준」");
    expect(calls).toBe(1);
    expect(where()).toBe("/work/feedback");
  });
});

describe("기능 피드백 in English", () => {
  it("shows the title, tabs, the held result with its sample size and the empty state in English", async () => {
    stubApi(routes({ "GET /cx/features": () => ({ features: [{ ...FEATURES[1], title: "Booking screen", members: [{ id: "01M", name: "Jieun" }] }] }),
      "GET /cx/features/F1": () => ({ ...RESULT, title: "Booking screen", evidence: [] }) }));
    const list = renderApp("/work/feedback", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Feature feedback" })).toBeInTheDocument();
    const rows = within(await screen.findByRole("list", { name: "Features" })).getAllByRole("link");
    expect(screen.getByRole("link", { name: /^Features/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /^Pending/ })).toBeInTheDocument();
    expect(rows[0]).toHaveTextContent("Released Nov 1 · Jieun · Praise 3 · Complaints 0 · Bugs 1 · Questions 0");
    list.unmount();

    const first = renderApp("/work/feedback?item=F1", { lang: "en" });
    const result = await screen.findByRole("list", { name: "Result" });
    expect(result).toHaveTextContent("On hold");
    expect(result).toHaveTextContent("Praise 3 · Complaints 0 · Bugs 1 · Questions 0 · Sample 4 · Shares appear from a sample of 10");
    expect(screen.getByRole("list", { name: "By month" })).toHaveTextContent("Oct 2026 · No feedback");
    expect(screen.getByText("No confirmed feedback")).toBeInTheDocument();
    first.unmount();

    stubApi(routes({ "GET /cx": () => ({ settings: { ...SETTINGS, enabled: false }, status: COUNTS }) }));
    renderApp("/work/feedback", { lang: "en" });
    expect(await screen.findByText("CX feedback import is off")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "CX feedback settings" })).toHaveAttribute("href", "/settings/cx");
  });
});

describe("설정 › CX 피드백", () => {
  it("r7 demo-buttons: the example team gets 꺼짐 + why — no switch, no scope form, no save (PUT /cx/settings is refused)", async () => {
    const fetchMock = stubApi({
      "GET /cx": () => ({ settings: { ...SETTINGS, enabled: false }, status: COUNTS }),
      "GET /status": () => ({ claude: { ready: false, installed: false }, appVersion: "t", dataDir: "/d", demo: true }),
    });
    renderAt("/settings/cx");
    expect(await screen.findByText("예시 팀은 CX 피드백을 가져오지 않아요 — 여기서 켤 것이 없어요")).toBeInTheDocument();
    expect(screen.getByText("꺼짐")).toBeInTheDocument();
    expect(screen.queryByRole("switch", { name: "CX 피드백 가져오기" })).toBeNull();
    expect(screen.queryByRole("form", { name: "CX 피드백 범위" })).toBeNull();
    expect(screen.queryByRole("button", { name: "저장" })).toBeNull();
    expect(fetchMock.mock.calls.filter(([, init]) => (init?.method ?? "GET") !== "GET")).toEqual([]);
  });

  it("a real server keeps the switch and the scope form", async () => {
    stubApi({ "GET /cx": () => ({ settings: { ...SETTINGS, enabled: false }, status: COUNTS }) });
    renderAt("/settings/cx");
    expect(await screen.findByRole("switch", { name: "CX 피드백 가져오기" })).toBeInTheDocument();
    expect(screen.getByRole("form", { name: "CX 피드백 범위" })).toBeInTheDocument();
    expect(screen.queryByText("예시 팀은 CX 피드백을 가져오지 않아요 — 여기서 켤 것이 없어요")).toBeNull();
  });

  it("asks for the notice the first time it is switched on and saves the designated channels and repositories", async () => {
    const saved: unknown[] = [];
    stubApi({
      "GET /cx": () => ({ settings: { ...SETTINGS, enabled: false, ackAt: null, channels: [], repos: [] }, status: COUNTS }),
      "PUT /cx/settings": (b) => { saved.push(b); return SETTINGS; },
    });
    renderAt("/settings/cx");
    const form = await screen.findByRole("form", { name: "CX 피드백 범위" });
    fireEvent.change(within(form).getByLabelText("CX 채널"), { target: { value: "C0CXDESK1\nC0CXDESK2" } });
    fireEvent.change(within(form).getByLabelText("GitHub 저장소"), { target: { value: "acme/app, acme/web" } });
    fireEvent.click(screen.getByRole("switch", { name: "CX 피드백 가져오기" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("코드·리뷰·글쓴이는 가져오지 않고");
    fireEvent.click(within(dialog).getByRole("button", { name: "확인하고 켜기" }));
    await waitFor(() => expect(saved).toEqual([{ enabled: true, channels: ["C0CXDESK1", "C0CXDESK2"], repos: ["acme/app", "acme/web"], days: 30, minSample: 10, ack: true }]));
  });
});
