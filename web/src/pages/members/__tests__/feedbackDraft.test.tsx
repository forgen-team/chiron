import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { FeedbackDraft } from "@/src/shared/api/feedbackDrafts";
import type { MeetingView } from "@/src/shared/api/meetings";
import type { PrepResult } from "@/src/shared/api/scenarios";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "./fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

const where = () => screen.getByTestId("where");
const renderAt = (path: string) => renderApp(path, { extra: <Where /> });

const T0 = "2026-11-12T00:00:00.000Z";

function draft(kind: FeedbackDraft["kind"], over: Partial<FeedbackDraft> = {}): FeedbackDraft {
  return {
    kind, source: "ai", fallback: "", evidenceCount: 2, dropped: 1,
    items: [
      { situation: "범위가 열린 일을 받았을 때", behavior: "질문 7개를 정리해 와 범위를 먼저 맞췄다", impact: "첫 주 재작업이 없었다",
        evidence: [{ evidenceId: "e-intake", axisKey: "intake", axisLabel: "일 받는 방식", observedAt: T0, mode: "did", grade: "G1", quote: "질문 7개를 정리해 왔다" }] },
      { situation: "", behavior: "막히자 바로 슬랙에 물었다", impact: "",
        evidence: [{ evidenceId: "e-blocked", axisKey: "blocked", axisLabel: "막혔을 때 행동", observedAt: T0, mode: "did", grade: "G1", quote: "막히자 바로 슬랙에 물었다" }] },
    ],
    ...over,
  };
}

const TODAY = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] };

const memberBase = {
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
  "GET /today": () => TODAY,
  "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
};

let writeText: ReturnType<typeof vi.fn>;

beforeEach(() => {
  writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
});

afterEach(() => { vi.unstubAllGlobals(); });

const sheet = () => screen.findByRole("dialog", { name: "피드백 초안" });

describe("피드백 초안 — 팀원 화면", () => {
  it("opens from the 성향 section action (?feedback=1) and makes a strength draft with evidence quotes", async () => {
    const asked: unknown[] = [];
    stubApi({ ...memberBase, "POST /members/01M/feedback-drafts": (b) => { asked.push(b); return draft("strength"); } });
    renderAt("/members/01M");
    const link = await screen.findByRole("link", { name: "피드백 초안" });
    expect(link).toHaveAttribute("href", "/members/01M?feedback=1");
    fireEvent.click(link);
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M?feedback=1"));
    const dialog = await sheet();
    expect(within(dialog).getByRole("radio", { name: "강점 피드백" })).toBeChecked();
    expect(within(dialog).getByRole("button", { name: "복사" })).toBeDisabled();
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    const list = await within(dialog).findByRole("list", { name: "강점 피드백" });
    expect(asked).toEqual([{ kind: "strength", axisKey: "", days: 90, ai: true }]);
    const first = within(list).getByRole("listitem", { name: "1번" });
    expect(first).toHaveTextContent("범위가 열린 일을 받았을 때");
    expect(first).toHaveTextContent("근거 11/12 · 일 받는 방식 · 행동 「질문 7개를 정리해 왔다」");
    // 비어 있는 상황·영향은 팀장이 채울 칸으로
    const second = within(list).getByRole("listitem", { name: "2번" });
    expect(second).toHaveTextContent("언제·어떤 일에서였는지 적어 주세요");
    expect(second).toHaveTextContent("일·팀에 생긴 변화를 적어 주세요");
    expect(within(dialog).getByText("근거 2건 · 근거 없는 문장 1개 뺌")).toBeInTheDocument();
    expect(dialog).not.toHaveTextContent(/평가|점수/);
  });

  it("asks for improvement feedback (주의할 점 근거) when 개선 피드백 is picked, and shows the rule-based fallback", async () => {
    const asked: unknown[] = [];
    stubApi({ ...memberBase, "POST /members/01M/feedback-drafts": (b) => { asked.push(b); return draft("improve", { source: "rules", fallback: "ai_unavailable", dropped: 0 }); } });
    renderAt("/members/01M?feedback=1");
    const dialog = await sheet();
    fireEvent.click(within(dialog).getByRole("radio", { name: "개선 피드백" }));
    fireEvent.click(within(dialog).getByRole("radio", { name: "전체" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    expect(await within(dialog).findByRole("list", { name: "개선 피드백" })).toBeInTheDocument();
    expect(asked).toEqual([{ kind: "improve", axisKey: "", days: 0, ai: true }]);
    expect(within(dialog).getByText("AI 를 쓸 수 없어 기본 틀로 만들었어요")).toBeInTheDocument();
    expect(within(dialog).getByText("기본 틀")).toBeInTheDocument();
  });

  it.each([
    ["예시 모드", { claude: { ready: false, code: "demo_mode" }, demo: true }, "예시 팀에서는 AI 를 쓰지 않아 기본 틀로 만들어요"],
    ["Claude 연결 없음", { claude: { ready: false, code: "cli_missing" } }, "Claude 에 연결되지 않아 기본 틀로 만들어요"],
  ])("keeps AI 로 쓰기 off and disabled when Claude is not ready (%s), and asks without AI", async (_name, st, reason) => {
    const asked: unknown[] = [];
    stubApi({ ...memberBase, "GET /status": () => ({ appVersion: "t", dataDir: "/d", ...st }),
      "POST /members/01M/feedback-drafts": (b) => { asked.push(b); return draft("strength", { source: "rules", dropped: 0 }); } });
    renderAt("/members/01M?feedback=1");
    const dialog = await sheet();
    expect(await within(dialog).findByText(reason)).toBeInTheDocument();
    const sw = within(dialog).getByRole("switch", { name: "AI 로 쓰기" });
    expect(sw).not.toBeChecked();
    expect(sw).toBeDisabled();
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    await within(dialog).findByRole("list", { name: "강점 피드백" });
    expect(asked).toEqual([{ kind: "strength", axisKey: "", days: 90, ai: false }]);
  });

  it("starts with AI 로 쓰기 on when Claude is ready, and the owner can turn it off", async () => {
    const asked: Array<{ ai: boolean }> = [];
    stubApi({ ...memberBase, "POST /members/01M/feedback-drafts": (b) => { asked.push(b as { ai: boolean }); return draft("strength"); } });
    renderAt("/members/01M?feedback=1");
    const dialog = await sheet();
    const sw = within(dialog).getByRole("switch", { name: "AI 로 쓰기" });
    await waitFor(() => expect(sw).toBeChecked());
    expect(sw).toBeEnabled();
    fireEvent.click(sw);
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    await within(dialog).findByRole("list", { name: "강점 피드백" });
    expect(asked.map((a) => a.ai)).toEqual([false]);
  });

  it("says there is no approved evidence and offers the whole period", async () => {
    const asked: Array<{ days: number }> = [];
    stubApi({ ...memberBase, "POST /members/01M/feedback-drafts": (b) => { asked.push(b as { days: number }); return draft("strength", { items: [], evidenceCount: 0, dropped: 0 }); } });
    renderAt("/members/01M?feedback=1");
    const dialog = await sheet();
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    expect(await within(dialog).findByText("고른 조건에 승인한 근거가 없어요")).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "전체 기간으로" }));
    await waitFor(() => expect(asked.map((a) => a.days)).toEqual([90, 0]));
    expect(within(dialog).getByRole("button", { name: "복사" })).toBeDisabled();
  });

  it("copies the draft with or without the evidence quotes", async () => {
    stubApi({ ...memberBase, "POST /members/01M/feedback-drafts": () => draft("strength") });
    renderAt("/members/01M?feedback=1");
    const dialog = await sheet();
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    await within(dialog).findByRole("list", { name: "강점 피드백" });
    fireEvent.click(within(dialog).getByRole("button", { name: "복사" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
    const withQuotes = writeText.mock.calls[0][0] as string;
    expect(withQuotes).toContain("[강점 피드백]\n1. 상황: 범위가 열린 일을 받았을 때\n   행동: 질문 7개를 정리해 와 범위를 먼저 맞췄다\n   영향: 첫 주 재작업이 없었다");
    expect(withQuotes).toContain("근거: 11/12 · 일 받는 방식 · 행동 「질문 7개를 정리해 왔다」");
    expect(await screen.findByText("복사했어요")).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "근거 인용 포함" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "복사" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(2));
    expect(writeText.mock.calls[1][0]).not.toContain("근거:");
  });

  it("puts the draft at the end of the next meeting's note, with undo", async () => {
    const patches: unknown[] = [];
    const meeting = { id: "mt9", memberId: "01M", scheduledAt: null, heldAt: null, status: "planned", rawNote: "지난번 이야기",
      extractionState: "none", createdAt: T0, updatedAt: T0 };
    stubApi({
      ...memberBase,
      "POST /members/01M/feedback-drafts": () => draft("strength"),
      "GET /members/01M/meetings": () => ({ meetings: [meeting] }),
      "GET /meetings/mt9": () => ({ meeting, items: [], candidates: [], stateCandidates: [], lastCall: null, notes: {} }),
      "PATCH /meetings/mt9": (b) => { patches.push(b); return { meeting, items: [], candidates: [], stateCandidates: [], lastCall: null, notes: {} }; },
    });
    renderAt("/members/01M?feedback=1");
    const dialog = await sheet();
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    await within(dialog).findByRole("list", { name: "강점 피드백" });
    await waitFor(() => expect(within(dialog).getByRole("button", { name: "면담 기록에 넣기" })).toBeEnabled());
    expect(within(dialog).queryByRole("button", { name: "면담 준비 만들어 넣기" })).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "면담 기록에 넣기" }));
    expect(await screen.findByText("면담 기록에 넣었어요")).toBeInTheDocument();
    const first = patches[0] as { rawNote: string };
    expect(first.rawNote.startsWith("지난번 이야기\n\n[강점 피드백]\n1. 상황: 범위가 열린 일을 받았을 때")).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(patches[1]).toEqual({ rawNote: "지난번 이야기" }));
  });

  it("with no in-progress or planned meeting shows only 복사 and a separate 면담 준비 만들어 넣기 that creates one only when pressed", async () => {
    const calls: string[] = [];
    const patches: unknown[] = [];
    let meetings: unknown[] = [];
    const created = { id: "mt7", memberId: "01M", scheduledAt: null, heldAt: null, status: "planned", rawNote: null,
      extractionState: "none", createdAt: T0, updatedAt: T0 };
    const viewOf = { meeting: created, items: [], candidates: [], stateCandidates: [], lastCall: null, notes: {} };
    stubApi({
      ...memberBase,
      "POST /members/01M/feedback-drafts": () => draft("strength"),
      "GET /members/01M/meetings": () => ({ meetings }),
      "POST /members/01M/prep": () => {
        calls.push("prep");
        meetings = [created];
        return { prep: { meetingId: "mt7", scheduledAt: null, createdAt: T0, questions: [], observations: [] }, context: {} };
      },
      "GET /meetings/mt7": () => viewOf,
      "PATCH /meetings/mt7": (b) => { patches.push(b); return viewOf; },
    });
    renderAt("/members/01M?feedback=1");
    const dialog = await sheet();
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    await within(dialog).findByRole("list", { name: "강점 피드백" });
    const create = await within(dialog).findByRole("button", { name: "면담 준비 만들어 넣기" });
    expect(within(dialog).queryByRole("button", { name: "면담 기록에 넣기" })).toBeNull();
    expect(within(dialog).getByRole("button", { name: "복사" })).toBeEnabled();
    // 시트를 열고 초안을 만들고 복사해도 면담은 만들어지지 않는다
    fireEvent.click(within(dialog).getByRole("button", { name: "복사" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
    expect(calls).toEqual([]);
    fireEvent.click(create);
    expect(await screen.findByText("면담 기록에 넣었어요")).toBeInTheDocument();
    expect(calls).toEqual(["prep"]);
    expect((patches[0] as { rawNote: string }).rawNote.startsWith("[강점 피드백]\n1. 상황:")).toBe(true);
    // 만든 뒤에는 그 면담에 넣는 보통 버튼으로
    expect(await within(dialog).findByRole("button", { name: "면담 기록에 넣기" })).toBeInTheDocument();
  });
});

describe("피드백 초안 — 면담 ① 준비", () => {
  const prep: PrepResult = { prep: { meetingId: "mt1", scheduledAt: null, createdAt: "", questions: [], observations: [] },
    context: { lastMeetingAt: null, lastStateCheckAt: null, stateRecencyDays: 21, stateCheckDue: false, openIntervention: null, settled: false } };
  const planned: MeetingView = {
    meeting: { id: "mt1", memberId: "01M", scheduledAt: null, heldAt: null, status: "planned", rawNote: "미리 적은 것", extractionState: "none", createdAt: T0, updatedAt: T0 },
    items: [], candidates: [], stateCandidates: [], lastCall: null, notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] },
  };

  it("opens from the 이번 면담 질문 section action and adds the draft to this meeting's unsaved note (no save yet)", async () => {
    const patches: unknown[] = [];
    stubApi({
      "GET /members/01M": () => MEMBER,
      "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
      "GET /members/01M/state": () => ({ axes: [], checks: [], candidates: [], recencyDays: 21 }),
      "GET /members/01M/meetings": () => ({ meetings: [] }),
      "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
      "GET /work/members/01M/ratios": () => ({ ratios: [] }),
      "GET /members/01M/prep": () => prep,
      "GET /meetings/mt1": () => planned,
      "GET /meetings/mt1/talk": () => ({ meetingId: "mt1", status: "planned", topics: [], checks: [] }),
      "PATCH /meetings/mt1": (b) => { patches.push(b); return planned; },
      "POST /members/01M/feedback-drafts": () => draft("strength"),
    });
    renderAt("/members/01M/meetings/mt1?step=prep");
    fireEvent.click(await screen.findByRole("button", { name: "피드백 초안" }));
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M/meetings/mt1?step=prep&feedback=1"));
    const dialog = await sheet();
    fireEvent.click(within(dialog).getByRole("button", { name: "초안 만들기" }));
    await within(dialog).findByRole("list", { name: "강점 피드백" });
    fireEvent.click(within(dialog).getByRole("button", { name: "면담 기록에 넣기" }));
    expect(await screen.findByText("함께 보는 메모에 넣었어요")).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: /닫기/ }));
    await waitFor(() => expect(where()).toHaveTextContent(/\?step=prep$/));
    fireEvent.click(screen.getByRole("link", { name: /진행/ }));
    const note = await screen.findByRole("textbox", { name: "함께 보는 메모" });
    expect((note as HTMLTextAreaElement).value.startsWith("미리 적은 것\n\n[강점 피드백]\n1. 상황:")).toBe(true);
    expect(patches).toEqual([]);
  });
});
