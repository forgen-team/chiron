import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { MeetingView } from "@/src/shared/api/meetings";
import type { PrepContext, PrepItem, PrepResult, Scenario } from "@/src/shared/api/scenarios";
import { stubApi } from "@/src/test-utils/fakeApi";
import { dayInMonth, pickDay } from "@/src/test-utils/pickDay";
import { storedDay } from "@/src/shared/lib/format";
import { MEMBER } from "../../members/__tests__/fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

function item(id: string, kind: PrepItem["kind"], axisLabel: string, extra: Partial<PrepItem> = {}): PrepItem {
  return {
    scenarioId: id, kind, axisKey: id.split("-")[1], axisLabel, sensitive: false, text: `${id} 질문`, source: "[자체]",
    position: 1, reason: `${axisLabel} — 모름(근거 없음). 답하기 쉬운 선호부터.`, pickedBy: "engine", ...extra,
  };
}

const CONTEXT: PrepContext = { lastMeetingAt: null, lastStateCheckAt: null, stateRecencyDays: 21, stateCheckDue: true, openIntervention: null, settled: false };

function prep(questions: PrepItem[], observations: PrepItem[] = []): PrepResult {
  return { prep: { meetingId: "mt1", scheduledAt: null, createdAt: "2026-11-25T00:00:00.000Z", questions, observations }, context: CONTEXT };
}

const FIRST = prep(
  [item("bank-intake-A1", "A_pref", "일 받는 방식"), item("bank-blocked-A1", "A_pref", "막혔을 때 행동"), item("bank-feedback-B1", "B_past", "피드백 수용")],
  [item("bank-channel-D1", "D_observe", "소통 채널")],
);

const BANK: Scenario[] = [
  { id: "bank-channel-A2", kind: "A_pref", axisKey: "channel", axisLabel: "소통 채널", text: "연락받기 어려운 시간대가 있어요?", targetsSituation: null, source: "[UM]", memberId: null, enabled: true, createdAt: "" },
  { id: "bank-channel-A3", kind: "A_pref", axisKey: "channel", axisLabel: "소통 채널", text: "꺼 둔 질문", targetsSituation: null, source: "[UM]", memberId: null, enabled: false, createdAt: "" },
];

/** 준비 중인 면담(planned) — 준비(GET prep)의 meetingId 와 같다. 질문은 meeting_items 에도 있다. */
function planned(result: PrepResult = FIRST): MeetingView {
  const items = [...result.prep!.questions, ...result.prep!.observations].map((it, i) => ({
    scenarioId: it.scenarioId, position: i + 1, kind: it.kind, axisKey: it.axisKey, text: it.text, reason: it.reason, pickedBy: it.pickedBy, outcome: null, answerNote: null,
  }));
  return {
    meeting: { id: "mt1", memberId: "01M", scheduledAt: result.prep!.scheduledAt, heldAt: null, status: "planned", rawNote: null, extractionState: "none", createdAt: "", updatedAt: "" },
    items, candidates: [], stateCandidates: [], lastCall: null, notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] },
  };
}

const AROUND = {
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: [] }),
  "GET /members/01M/state": () => ({ axes: [], checks: [], candidates: [], recencyDays: 21 }),
  "GET /members/01M/meetings": () => ({ meetings: [] }),
  "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
  "GET /work/members/01M/ratios": () => ({ ratios: [] }),
  "GET /meetings/mt1/talk": () => ({ meetingId: "mt1", status: "planned", topics: [], checks: [] }),
};

/** 준비 단계를 연다: current() 가 지금 준비. */
function stubPrep(current: () => PrepResult, extra: Record<string, (body: unknown) => unknown> = {}) {
  return stubApi({ ...AROUND, "GET /members/01M/prep": () => current(), "GET /meetings/mt1": () => planned(current()), ...extra });
}

const PREP = "/members/01M/meetings/mt1?step=prep";
const where = () => screen.getByTestId("where").textContent;

describe("meeting ① prep", () => {
  it("shows three questions to learn with axis and kind, and keeps the rest under 더 보기, no score", async () => {
    stubPrep(() => FIRST);
    renderAt(PREP);
    const list = await screen.findByRole("list", { name: "알아 갈 것" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(3);
    expect(within(list).getByText("bank-feedback-B1 질문")).toBeInTheDocument();
    expect(within(list).getByText(/^피드백 수용 · /)).toBeInTheDocument();
    expect(within(list).getByRole("button", { name: "빼기: bank-feedback-B1 질문" })).toBeInTheDocument();
    expect(screen.getByText("더 보기")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "관찰 과제" })).toHaveTextContent("bank-channel-D1 질문");
    expect(screen.getByText("아직 기록한 면담이 없어요")).toBeInTheDocument();
    expect(screen.getByText("진행 중인 연습이 없어요")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "새 연습" })).toHaveAttribute("href", "/members/01M?tab=talk&new=1");
    expect(document.body.textContent).not.toMatch(/점수|순위/);
  });

  it("replaces one question from its menu, sending the ones already seen and the signal", async () => {
    let sent: unknown;
    let current = FIRST;
    const swapped = prep([item("bank-intake-A2", "A_pref", "일 받는 방식"), ...FIRST.prep!.questions.slice(1)], FIRST.prep!.observations);
    stubPrep(() => current, { "POST /members/01M/prep/items/bank-intake-A1/replace": (body) => { sent = body; current = swapped; return swapped; } });
    renderAt(`${PREP}&signal=delay_streak`);
    fireEvent.click(await screen.findByRole("button", { name: "1번 질문 바꾸기" }));
    expect(await within(screen.getByRole("list", { name: "알아 갈 것" })).findByText("bank-intake-A2 질문")).toBeInTheDocument();
    expect(sent).toEqual({ exclude: ["bank-intake-A1", "bank-blocked-A1", "bank-feedback-B1", "bank-channel-D1"], signal: "delay_streak" });
    expect(screen.getByText(/추정 대비 지연 연속 신호에 맞춰 골랐어요/)).toBeInTheDocument();
  });

  it("removes a question at once and puts it back in the same slot from the undo toast", async () => {
    const sent: string[] = [];
    let current = FIRST;
    const without = prep(FIRST.prep!.questions.slice(1), FIRST.prep!.observations);
    stubPrep(() => current, {
      "DELETE /members/01M/prep/items/bank-intake-A1": () => { sent.push("remove"); current = without; return undefined; },
      "POST /members/01M/prep/items": (b) => { sent.push(JSON.stringify(b)); current = FIRST; return FIRST; },
    });
    renderAt(PREP);
    const learn = await screen.findByRole("list", { name: "알아 갈 것" });
    fireEvent.click(within(learn).getByRole("button", { name: "빼기: bank-intake-A1 질문" }));
    await waitFor(() => expect(within(learn).queryByText("bank-intake-A1 질문")).toBeNull());
    expect(screen.getByText("질문을 뺐어요")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    expect(await within(learn).findByText("bank-intake-A1 질문")).toBeInTheDocument();
    // 되돌리기는 같은 자리·같은 이유·고른 사람으로 다시 넣는다(맨 끝에 새로 고른 것이 아니라).
    expect(sent).toEqual(["remove", JSON.stringify({
      scenarioId: "bank-intake-A1",
      restore: { position: 1, reason: "일 받는 방식 — 모름(근거 없음). 답하기 쉬운 선호부터.", pickedBy: "engine", outcome: "", answerNote: "" },
    })]);
  });

  it("adds a one-time question from the inline line", async () => {
    let sent: unknown;
    stubPrep(() => FIRST, {
      "GET /scenarios": () => ({ scenarios: BANK }),
      "POST /members/01M/prep/items": (b) => { sent = b; return FIRST; },
    });
    renderAt(PREP);
    const form = await screen.findByRole("form", { name: "이번에만 쓸 질문" });
    fireEvent.change(within(form).getByRole("textbox", { name: "이번에만 쓸 질문" }), { target: { value: "요즘 제일 재미있는 일은요?" } });
    fireEvent.click(within(form).getByRole("button", { name: "추가" }));
    await waitFor(() => expect(sent).toEqual({ new: { axisKey: "intake", kind: "A_pref", text: "요즘 제일 재미있는 일은요?" } }));
  });

  it("asks before choosing again over the chosen questions", async () => {
    let posts = 0;
    stubPrep(() => FIRST, { "POST /members/01M/prep": () => { posts++; return FIRST; } });
    renderAt(PREP);
    fireEvent.click(await screen.findByRole("button", { name: "다시 고르기" }));
    const dialog = await screen.findByRole("alertdialog", { name: "질문 다시 고르기" });
    expect(posts).toBe(0);
    fireEvent.click(within(dialog).getByRole("button", { name: "다시 고르기" }));
    await waitFor(() => expect(posts).toBe(1));
  });

  it("picks from the bank sheet (only enabled, not already chosen) and closes it", async () => {
    const sent: unknown[] = [];
    const two = prep(FIRST.prep!.questions.slice(0, 2));
    stubPrep(() => two, {
      "GET /scenarios": () => ({ scenarios: BANK }),
      "POST /members/01M/prep/items": (body) => { sent.push(body); return prep([...two.prep!.questions, item("bank-channel-A2", "A_pref", "소통 채널", { pickedBy: "user" })]); },
    });
    renderAt(`${PREP}&pick=1`);
    const sheet = await screen.findByRole("dialog", { name: "질문 은행에서 고르기" });
    expect(within(sheet).getByText(/효과가 측정되지 않은 초안/)).toBeInTheDocument();
    fireEvent.click(await within(sheet).findByRole("checkbox", { name: "연락받기 어려운 시간대가 있어요?" }));
    expect(within(sheet).queryByText("꺼 둔 질문")).toBeNull();
    expect(within(sheet).getByRole("link", { name: "질문 은행 관리" })).toHaveAttribute("href", "/settings/questions");
    fireEvent.click(within(sheet).getByRole("button", { name: "질문 넣기" }));
    await waitFor(() => expect(where()).toBe(PREP));
    expect(sent).toEqual([{ scenarioId: "bank-channel-A2" }]);
  });

  // 날짜 정하기·바꾸기·지우기를 한 테스트에서 달력을 두 번 열어 하면, 부하가 큰 맥에서 첫 실행(데운 것 없음)이 5초를 넘겼다.
  // 한 테스트는 달력을 한 번만 열도록 나누고, 바꾸기·지우기는 이미 정한 날에서 시작한다.
  function stubSchedule(start: string | null) {
    let current: PrepResult = { ...FIRST, prep: { ...FIRST.prep!, scheduledAt: start ? `${start}T00:00:00.000Z` : null } };
    const sent: unknown[] = [];
    stubPrep(() => current, {
      "PUT /members/01M/prep/schedule": (b) => {
        sent.push(b);
        const day = (b as { scheduledAt: string | null }).scheduledAt;
        current = { ...current, prep: { ...current.prep!, scheduledAt: day ? `${day}T00:00:00.000Z` : null } };
        return current;
      },
    });
    return sent;
  }
  const scheduleForm = () => screen.getByRole("form", { name: "면담 날짜" });

  it("sets the meeting day", async () => {
    const sent = stubSchedule(null);
    const ahead = dayInMonth(2, 1);
    renderAt(PREP);
    const form = await screen.findByRole("form", { name: "면담 날짜" });
    expect(within(form).getByText("아직 정하지 않았어요")).toBeInTheDocument();
    await pickDay(within(form).getByLabelText("면담 날짜"), ahead);
    fireEvent.click(within(form).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(within(scheduleForm()).getByTestId("prep-scheduled")).toHaveTextContent(storedDay(ahead)));
    expect(sent).toEqual([{ scheduledAt: ahead }]);
  });

  it("changes the meeting day; a past day only says '지남'", async () => {
    const ahead = dayInMonth(2, 1);
    const past = dayInMonth(-1, 2);
    const sent = stubSchedule(ahead);
    renderAt(PREP);
    expect(await screen.findByTestId("prep-scheduled")).toHaveTextContent(storedDay(ahead));
    await pickDay(within(scheduleForm()).getByLabelText("면담 날짜"), past);
    fireEvent.click(within(scheduleForm()).getByRole("button", { name: "바꾸기" }));
    await waitFor(() => expect(screen.getByTestId("prep-scheduled")).toHaveTextContent(`${storedDay(past)} · 지남`));
    expect(sent).toEqual([{ scheduledAt: past }]);
  });

  it("clears the meeting day", async () => {
    const ahead = dayInMonth(2, 1);
    const sent = stubSchedule(ahead);
    renderAt(PREP);
    expect(await screen.findByTestId("prep-scheduled")).toHaveTextContent(storedDay(ahead));
    fireEvent.click(within(scheduleForm()).getByRole("button", { name: "지우기" }));
    await waitFor(() => expect(screen.getByTestId("prep-scheduled")).toHaveTextContent("아직 정하지 않았어요"));
    expect(sent).toEqual([{ scheduledAt: null }]);
  });

  it("[1:1 시작] leads to the run step", async () => {
    stubPrep(() => FIRST);
    renderAt(PREP);
    fireEvent.click(await screen.findByRole("button", { name: "1:1 시작" }));
    await waitFor(() => expect(where()).toBe("/members/01M/meetings/mt1?step=run"));
  });

  it("print view drops buttons and reasons, keeps the state-check line", async () => {
    stubPrep(() => FIRST);
    renderAt(`${PREP}&print=1`);
    const view = await screen.findByRole("article", { name: "인쇄용 보기" });
    expect(await within(view).findByText("1. bank-intake-A1 질문")).toBeInTheDocument();
    expect(within(view).queryByText(/답하기 쉬운/)).toBeNull();
    expect(within(view).queryByRole("button", { name: /더 보기/ })).toBeNull();
    expect(within(view).getByRole("link", { name: "면담으로" })).toHaveAttribute("href", PREP);
    expect(within(view).getByText(/상태 체크: 아직 없음 — 이번 면담 뒤 상태 체크하기\(21일 넘음\)/)).toBeInTheDocument();
  });

  it("a recorded meeting shows the questions it used, read-only", async () => {
    const held = planned(FIRST);
    stubApi({ ...AROUND, "GET /meetings/mt1": () => ({ ...held, meeting: { ...held.meeting, status: "held", heldAt: "2026-11-20T00:00:00.000Z", rawNote: "기록" } }) });
    renderAt(PREP);
    const list = await screen.findByRole("list", { name: "알아 갈 것" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(3);
    expect(within(list).queryByRole("button", { name: /^빼기: / })).toBeNull();
    expect(screen.queryByRole("button", { name: /번 질문 바꾸기/ })).toBeNull();
    expect(screen.queryByRole("form", { name: "면담 날짜" })).toBeNull();
    expect(screen.queryByRole("button", { name: "다시 고르기" })).toBeNull();
  });

  it("state line: last check and a due badge after the recency days", async () => {
    const context: PrepContext = { ...CONTEXT, stateCheckDue: true, openIntervention: { summary: "리뷰 당번 빼기", startedOn: "2026-11-01", checksAfter: 2 } };
    // 저장된 날은 UTC 날짜다. 사용자 시간대의 오늘에서 30일 전 날짜로 만들어야 KST 0~9시에도 "30일 전"이 된다.
    const local = new Date();
    local.setDate(local.getDate() - 30);
    const thirtyDaysAgo = new Date(Date.UTC(local.getFullYear(), local.getMonth(), local.getDate(), 12)).toISOString();
    stubPrep(() => ({ ...FIRST, context }), {
      "GET /members/01M/state": () => ({
        axes: [{ key: "st_energy", label: "에너지", description: "", scaleLow: null, scaleHigh: null, badDirection: null,
          current: { checkId: "k", level: 3, observedAt: thirtyDaysAgo, basisNote: "", basisMode: "said", ageDays: 30, stale: true } }],
        checks: [{ id: "k", observedAt: thirtyDaysAgo, excludedAt: null }], candidates: [], recencyDays: 21,
      }),
    });
    renderAt(PREP);
    expect(await screen.findByText("마지막 체크 30일 전")).toBeInTheDocument();
    expect(screen.getByText(/에너지 3 · 조치 「리뷰 당번 빼기」 뒤 체크 2건/)).toBeInTheDocument();
    expect(screen.getByText("이번 면담 뒤 체크")).toBeInTheDocument();
  });
});

