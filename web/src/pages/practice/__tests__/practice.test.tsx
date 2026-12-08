import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Branch, RehearsalView } from "@/src/shared/api/rehearsals";
import { setWitemsRuntime } from "@/src/shared/config/runtime";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <span data-testid="where">{pathname + search}</span>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const T = "2026-11-20T00:00:00.000Z";
const PATH = "/members/01M/practice/r1";

function branch(rank: number, over: Partial<Branch> = {}): Branch {
  return { id: `b${rank}`, rank, summary: `갈래 ${rank} 요약`, sampleReply: `갈래 ${rank} 첫마디`, basis: [], fromUnknown: false, gaveReasonFirst: null, ...over };
}

function view(over: Partial<RehearsalView["rehearsal"]> = {}, rest: Partial<RehearsalView> = {}): RehearsalView {
  return {
    rehearsal: { id: "r1", memberId: "01M", situation: "리뷰에서 설계를 크게 바꾸자고 말해야 함", myPrediction: "", myPredictionAt: null,
      actualReaction: null, actualBranchId: null, myPredictionHit: null, outcomeAt: null, extractionState: "none", createdAt: T, ...over },
    memberName: "지은", branches: [], turns: [], rules: {}, candidates: [], notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] },
    lastCall: null, topMissStreak: false, ...rest,
  };
}

const locked = { myPrediction: "이유를 먼저 물을 것 같다", myPredictionAt: T };
const BRANCHES = [
  branch(1, { basis: [{ axisKey: "intake", hypothesisId: "h-intake", evidenceIds: ["e-intake"] }] }),
  branch(2), branch(3), branch(4, { fromUnknown: true, basis: [{ axisKey: "feedback", evidenceIds: [] }] }),
];
const base = {
  "GET /members/01M": () => MEMBER, "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
};

/** Stepper 진행 표시 "n/5 · 단계 이름"(숫자와 이름이 다른 요소라 전체 글자로 찾는다). */
function progress(text: string) {
  return screen.findByText((_content, el) => Boolean(el?.classList.contains("fg-steps__progress")) && el?.textContent === text);
}

/** 데스크톱 폭(≥1024px). jsdom 기본(matchMedia 없음)은 폰 폭. */
function desktop() {
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: true, media: query, addEventListener: () => undefined, removeEventListener: () => undefined }));
}

afterEach(() => { setWitemsRuntime(null); vi.unstubAllGlobals(); });

describe("practice › 5단계 (/members/:id/practice/:rid)", () => {
  it("shows n/5 · 단계 이름 and goes 예측 → 가능한 반응 through the Footer verb, saving the prediction first", async () => {
    let current = view();
    let lockedBody: unknown;
    const calls: string[] = [];
    stubApi({
      ...base,
      "GET /rehearsals/r1": () => current,
      "PUT /rehearsals/r1/prediction": (b) => { calls.push("lock"); lockedBody = b; current = view(locked); return current; },
      "POST /rehearsals/r1/branches": () => { calls.push("branches"); current = view(locked, { branches: BRANCHES }); return current; },
    });
    renderAt(PATH);
    expect(await progress("2/5 · 내 예측")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: /연습: 리뷰에서 설계를/ })).toBeInTheDocument();
    const next = screen.getByRole("button", { name: "가능한 반응 보기" });
    expect(next).toBeDisabled();
    fireEvent.change(screen.getByLabelText(/가장 그럴 듯한 반응/), { target: { value: "이유를 먼저 물을 것 같다" } });
    fireEvent.click(next);
    await waitFor(() => expect(lockedBody).toEqual({ text: "이유를 먼저 물을 것 같다" }));
    expect(await progress("3/5 · 가능한 반응")).toBeInTheDocument();
    expect(screen.getByTestId("where").textContent).toBe(`${PATH}?step=3`);
    expect(await screen.findByRole("region", { name: "가능한 반응 4갈래" })).toBeInTheDocument();
    expect(calls).toEqual(["lock", "branches"]);
    expect(screen.getByText(/ⓘ 모름 기반/)).toBeInTheDocument();
    expect(await screen.findByText(/근거: 일 받는 방식\(중간\)/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "이 갈래로 말하기 연습" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "이전" })).toBeInTheDocument();
  });

  it("clamps ?step= to the last reachable step and starts at the current step without it", async () => {
    stubApi({ ...base, "GET /rehearsals/r1": () => view() });
    const first = renderAt(`${PATH}?step=5`);
    expect(await progress("2/5 · 내 예측")).toBeInTheDocument();
    first.unmount();
    stubApi({ ...base, "GET /rehearsals/r1": () => view(locked, { branches: BRANCHES }) });
    renderAt(PATH);
    expect(await progress("4/5 · 말하기 연습")).toBeInTheDocument();
  });

  it("records the actual result at step 5, then points to the review screen instead of approving here", async () => {
    let saved: unknown;
    let extracted = false;
    const withBranches = view(locked, { branches: BRANCHES });
    const candidate = { id: "c1", state: "pending", payload: { axisKey: "intake", quote: "이유를 물었다" } } as unknown as RehearsalView["candidates"][number];
    let current = withBranches;
    stubApi({
      ...base,
      "GET /rehearsals/r1": () => current,
      "PUT /rehearsals/r1/outcome": (b) => {
        saved = b;
        current = view({ ...locked, outcomeAt: T, actualReaction: "이유를 물었다", actualBranchId: "b1", myPredictionHit: 0.5, extractionState: "pending" }, { branches: BRANCHES });
        return current;
      },
      "POST /rehearsals/r1/extract": () => {
        extracted = true;
        current = view({ ...locked, outcomeAt: T, actualReaction: "이유를 물었다", actualBranchId: "b1", myPredictionHit: 0.5, extractionState: "done" }, { branches: BRANCHES, candidates: [candidate] });
        return current;
      },
    });
    renderAt(`${PATH}?step=5`);
    expect(await progress("5/5 · 실제 결과")).toBeInTheDocument();
    const save = screen.getByRole("button", { name: "결과 저장" });
    expect(save).toBeDisabled();
    fireEvent.change(screen.getByRole("textbox", { name: "실제 반응" }), { target: { value: "이유를 물었다" } });
    fireEvent.click(screen.getByLabelText("1"));
    fireEvent.click(screen.getByLabelText("부분"));
    fireEvent.click(save);
    await waitFor(() => expect(saved).toEqual({ actualReaction: "이유를 물었다", actualBranchId: "b1", myPrediction: "partial" }));
    await waitFor(() => expect(extracted).toBe(true));
    expect(await screen.findByText("결과를 저장했어요. 근거 후보 1개가 생겼어요")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "근거 후보 확인" })).toHaveAttribute("href", "/review?member=01M&source=practice");
    expect(screen.queryByRole("button", { name: "승인" })).toBeNull();
    expect(screen.queryByRole("button", { name: "버림" })).toBeNull();
  });

  it("keeps the 전송 보류 notice and 다시 뽑기 when extraction was held", async () => {
    const outcome = { ...locked, outcomeAt: T, actualReaction: "이유를 물었다", actualBranchId: "b1", myPredictionHit: 1, extractionState: "failed" as const };
    let calls = 0;
    stubApi({
      ...base,
      "GET /rehearsals/r1": () => view(outcome, { branches: BRANCHES }),
      "POST /rehearsals/r1/extract": () => {
        calls += 1;
        return new Reply(409, { error: { code: "PSEUDONYM_HOLD", message: "보류", requestId: "t" }, findings: [{ kind: "name_candidate", text: "하준" }] });
      },
    });
    renderAt(`${PATH}?step=5`);
    fireEvent.click(await screen.findByRole("button", { name: "근거 후보 뽑기" }));
    await waitFor(() => expect(calls).toBe(1));
    const hold = await screen.findByRole("region", { name: "전송 보류" });
    expect(hold).toHaveTextContent("「하준」");
  });

  it("turns the old ?outcome=1 into ?step=5", async () => {
    stubApi({ ...base, "GET /rehearsals/r1": () => view(locked, { branches: BRANCHES }) });
    renderAt(`${PATH}?outcome=1`);
    expect(await progress("5/5 · 실제 결과")).toBeInTheDocument();
    expect(screen.getByTestId("where").textContent).toBe(`${PATH}?step=5`);
  });

  it("replaces the address when :id is not the rehearsal's member", async () => {
    stubApi({ ...base, "GET /rehearsals/r1": () => view(locked, { branches: BRANCHES }) });
    renderAt("/members/99X/practice/r1?step=3");
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe(`${PATH}?step=3`));
    expect(await progress("3/5 · 가능한 반응")).toBeInTheDocument();
  });

  it("stores the 'reason first' check on the practiced branch and shows it again on reopen", async () => {
    desktop();
    const turns = [{ id: "t1", branchId: "b1", speaker: "me" as const, text: "설계를 바꾸자는 이유부터 말할게요", createdAt: T }];
    const rules = { b1: { myLines: 1, endedWithQuestion: 0, preferences: [] } };
    let checked: boolean | null = null;
    let sent: unknown;
    const current = () => view(locked, { branches: BRANCHES.map((b) => (b.id === "b1" ? { ...b, gaveReasonFirst: checked } : b)), turns, rules });
    stubApi({
      ...base,
      "GET /rehearsals/r1": current,
      "PUT /rehearsals/r1/branches/b1/reason-check": (b) => { sent = b; checked = (b as { gaveReason: boolean }).gaveReason; return current(); },
    });
    const first = renderAt(`${PATH}?step=4`);
    const box = await screen.findByLabelText(/첫 마디에 이유·맥락을 말했어요/);
    expect(box).not.toBeChecked();
    fireEvent.click(box);
    await waitFor(() => expect(sent).toEqual({ gaveReason: true }));
    await waitFor(() => expect(screen.getByLabelText(/첫 마디에 이유·맥락을 말했어요/)).toBeChecked());
    first.unmount();
    renderAt(`${PATH}?step=4`);
    expect(await screen.findByLabelText(/첫 마디에 이유·맥락을 말했어요/)).toBeChecked();
  });

  it("turns on the shell immersive mode only for speaking practice (step 4) on a phone", async () => {
    const setImmersive = vi.fn();
    setWitemsRuntime({ apiBase: "/apps-api/chiron/", portal: document.body, setTitle: vi.fn(), setImmersive });
    stubApi({ ...base, "GET /rehearsals/r1": () => view(locked, { branches: BRANCHES }) });
    const { unmount } = renderAt(`${PATH}?step=4`);
    expect(await progress("4/5 · 말하기 연습")).toBeInTheDocument();
    await waitFor(() => expect(setImmersive).toHaveBeenCalledWith(true));
    fireEvent.click(screen.getByRole("button", { name: "이전" }));
    await waitFor(() => expect(setImmersive).toHaveBeenLastCalledWith(false));
    fireEvent.click(screen.getByRole("button", { name: "이 갈래로 말하기 연습" }));
    await waitFor(() => expect(setImmersive).toHaveBeenLastCalledWith(true));
    unmount();
    expect(setImmersive).toHaveBeenLastCalledWith(false);
  });
});

describe("practice › 연습 삭제 (페이지 동작)", () => {
  it("confirms in an in-app dialog (no ?delete=1), deletes, returns to the 대화 탭 and toasts", async () => {
    let deleted = false;
    stubApi({
      ...base,
      "GET /rehearsals/r1": () => view(locked, { branches: BRANCHES }),
      "DELETE /rehearsals/r1": () => { deleted = true; return undefined; },
    });
    renderAt(`${PATH}?step=3`);
    await progress("3/5 · 가능한 반응");
    fireEvent.click(screen.getByRole("button", { name: "더 보기" }));
    const item = screen.getByRole("menuitem", { name: "연습 삭제" });
    expect(item).not.toHaveAttribute("href");
    fireEvent.click(item);
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("'리뷰에서 설계를 크게 바꾸자고 말해야 함' 연습 삭제");
    expect(dialog).toHaveTextContent("예측·대화·결과가 함께 지워져요. 되돌릴 수 없어요.");
    expect(screen.getByTestId("where").textContent).toBe(`${PATH}?step=3`);
    fireEvent.click(within(dialog).getByRole("button", { name: "삭제" }));
    await waitFor(() => expect(deleted).toBe(true));
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe("/members/01M?tab=talk"));
    expect(await screen.findByText("연습을 삭제했어요")).toBeInTheDocument();
  });
});

describe("practice › 옛 /practice/:rid", () => {
  it("moves to the member's practice address, turning ?outcome=1 into ?step=5", async () => {
    stubApi({ ...base, "GET /rehearsals/r1": () => view(locked, { branches: BRANCHES }) });
    renderAt("/practice/r1?outcome=1");
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe(`${PATH}?step=5`));
    expect(await progress("5/5 · 실제 결과")).toBeInTheDocument();
  });

  it("shows a not-found screen when the rehearsal is gone", async () => {
    stubApi({ ...base });
    renderAt("/practice/zz");
    expect(await screen.findByText("연습을 찾을 수 없어요")).toBeInTheDocument();
    expect(screen.getByTestId("where").textContent).toBe("/practice/zz");
  });
});

describe("practice in English", () => {
  it("shows the step names, the Footer verbs and the agent notice in English", async () => {
    stubApi({ ...base, "GET /rehearsals/r1": () => view({ situation: "Ask to change the design in review" }, { memberName: "Jieun" }) });
    const first = renderApp(PATH, { lang: "en" });
    expect(await progress("2/5 · My prediction")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: /^Practice: Ask to change the design/ })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "How do you think Jieun will respond?" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "See possible responses" })).toBeDisabled();
    first.unmount();

    stubApi({ ...base, "GET /rehearsals/r1": () => view({ ...locked, situation: "Ask to change the design in review" }, {
      memberName: "Jieun", branches: [branch(1, { summary: "Asks why first" })],
      turns: [{ id: "t1", branchId: "b1", speaker: "agent", text: "Why change it?", createdAt: T }],
    }) });
    renderApp(`${PATH}?step=4`, { lang: "en" });
    expect(await progress("4/5 · Speaking practice")).toBeInTheDocument();
    expect(screen.getByText("Jieun (agent) · One possible response")).toBeInTheDocument();
    expect(screen.getByText("Jieun (agent, branch 1): Why change it?")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Record actual result" })).toBeInTheDocument();
  });
});
