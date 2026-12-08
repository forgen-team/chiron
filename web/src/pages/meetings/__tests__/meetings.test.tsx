import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation, useNavigationType } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Candidate, MeetingItem, MeetingView } from "@/src/shared/api/meetings";
import type { Topic } from "@/src/shared/api/meetingTalk";
import type { PrepResult } from "@/src/shared/api/scenarios";
import { setWitemsRuntime } from "@/src/shared/config/runtime";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { dayInMonth, pickDay } from "@/src/test-utils/pickDay";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";

function Where() {
  const { pathname, search } = useLocation();
  const type = useNavigationType();
  return <output data-testid="where" data-nav={type}>{pathname + search}</output>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const where = () => screen.getByTestId("where");

const NOTE = "지은이가 반나절 넘으면 묻기로 정했는데 지난번엔 못 물었다고 함. 요즘 병원에 다닌다고 함.";

function candidate(id: string, over: Partial<Candidate["payload"]> = {}, state: Candidate["state"] = "pending", decidedAt: string | null = null): Candidate {
  return {
    id, state, decidedAt, sensitiveFlags: over.sensitiveFlags ?? [],
    payload: {
      axisKey: "blocked", mode: "said", grade: "G2", quote: "지은이가 반나절 넘으면 묻기로 정했는데 지난번엔 못 물었다고 함",
      quoteVerified: true, quoteStart: 0, quoteEnd: 10, relation: "new", proposedStatement: "막힌 일이 반나절을 넘을 때 묻기로 정해 둔다",
      userInterpretation: false, sensitiveFlags: [], sensitiveAxis: false, defaultDiscard: false, adjusted: [], needsCheck: [], ...over,
    },
  };
}

const MEETING: MeetingView["meeting"] = {
  id: "mt1", memberId: "01M", scheduledAt: null, heldAt: "2026-11-20T00:00:00.000Z", status: "held", rawNote: NOTE,
  extractionState: "done", createdAt: "2026-11-20T00:00:00.000Z", updatedAt: "2026-11-20T00:00:00.000Z",
};

function view(over: Partial<MeetingView> = {}, meeting: Partial<MeetingView["meeting"]> = {}): MeetingView {
  return {
    meeting: { ...MEETING, ...meeting },
    items: [], stateCandidates: [], lastCall: { id: "c1", status: "ok", sentText: "[user]\n⟦P1⟧이가 반나절", errorCode: null, createdAt: "2026-11-20T00:00:00.000Z" },
    notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] },
    candidates: [
      candidate("c-ok"),
      candidate("c-sens", { axisKey: "stress_signs", quote: "요즘 병원에 다닌다고 함", sensitiveFlags: ["health"], defaultDiscard: true, proposedStatement: undefined }, "discarded"),
    ],
    ...over,
  };
}

const PLANNED = { status: "planned" as const, heldAt: null, rawNote: null, extractionState: "none" as const };

const ITEM: MeetingItem = { scenarioId: "sc1", position: 1, kind: "B_past", axisKey: "blocked", text: "최근에 막혔을 때 어떻게 했어요?", reason: "r", pickedBy: "engine", outcome: null, answerNote: null };

function topic(id: string, over: Partial<Topic> = {}): Topic {
  return {
    id, section: "talk", source: "l", kind: "note", text: `${id} 이야기`, ref: null, place: null, state: null, url: null,
    fromMeetingId: null, fromDay: null, removed: false, ...over,
  };
}

/** 넘어온 팀원 안건 · 리뷰 기다림(GitHub) · Jira 상태 · 내가 더한 줄 */
const TOPICS: Topic[] = [
  topic("m1", { section: "member", source: "m", text: "휴가 계획 이야기", fromMeetingId: "mt0", fromDay: "2026-11-20" }),
  topic("g1", { source: "g", kind: "review_waiting", text: "멱등 키로 재시도", ref: "#2231", place: "team/pay", state: "open" }),
  topic("j1", { source: "j", kind: "jira_moved", text: "결제 타임아웃 조사", ref: "PAY-412", place: "PAY", state: "진행 중" }),
];

function talkOf(over: Record<string, unknown> = {}) {
  return {
    meetingId: "mt1", status: "planned", since: "2026-11-20", filled: { slack: 12, github: 3, jira: 2 },
    sources: { slack: true, github: true, jira: true }, gaps: ["dm"],
    sinceItems: [{ source: "g", kind: "pr_merged", key: "#2207", title: "환불 재시도", state: null, place: "team/pay", at: "2026-11-26T01:00:00.000Z", url: null }],
    topics: TOPICS, checks: [], privateNote: null, ...over,
  };
}

const EMPTY_STATE = { axes: [], checks: [], candidates: [], recencyDays: 21 };

const base = {
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
  "GET /members/01M/state": () => EMPTY_STATE,
  "GET /members/01M/meetings": () => ({ meetings: [] }),
  "GET /members/01M/prep": () => ({ prep: null, context: {} }),
  "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
  "GET /work/members/01M/ratios": () => ({ ratios: [] }),
  "GET /meetings/mt1/talk": () => talkOf(),
};

const writeText = vi.fn(async (_text: string) => undefined);
beforeEach(() => {
  writeText.mockClear();
  Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
});
afterEach(() => { setWitemsRuntime(null); });

const noteField = () => screen.findByRole("textbox", { name: "함께 보는 메모" });

const tab = (name: RegExp) => within(screen.getByRole("navigation", { name: "면담 단계" })).getByRole("link", { name });
/** 진행 표시는 단계 탭 하나(화면 점검 C13) — 지금 단계 탭이 aria-current, "n/3" 글은 따로 없다. */
const atStep = async (name: RegExp) => {
  await waitFor(() => expect(tab(name)).toHaveAttribute("aria-current", "page"));
  expect(screen.queryByText(/^\d\/3 · /)).not.toBeInTheDocument();
};

describe("1:1 준비 '볼 수 없는 곳' → 연결 (감사 r6 X7③)", () => {
  const prep: PrepResult = { prep: { meetingId: "mt1", scheduledAt: null, createdAt: "", questions: [], observations: [] },
    context: { lastMeetingAt: null, lastStateCheckAt: null, stateRecencyDays: 21, stateCheckDue: false, openIntervention: null, settled: false } };
  const slack = (enabled: boolean) => ({ settings: { enabled, intervalHours: 24, days: 7, dailyCap: 100, ackAt: null }, collector: null, todayCalls: 0, targets: [], lastRun: [] });
  const open = (gaps: string[], slackOn: boolean) => {
    stubApi({
      ...base, "GET /meetings/mt1": () => view({ candidates: [] }, PLANNED), "GET /members/01M/prep": () => prep,
      "GET /meetings/mt1/talk": () => talkOf({ gaps }), "GET /slack": () => slack(slackOn),
    });
    renderAt("/members/01M/meetings/mt1");
    return screen.findByLabelText("채운 곳");
  };

  it("Slack not connected → [연결 열기] in the Not-read line goes to Connections", async () => {
    const filled = await open(["dm", "slack_off", "others"], false);
    expect(filled).toHaveTextContent(/볼 수 없는 곳: .*슬랙\(연결 안 됨\)/);
    fireEvent.click(await within(filled).findByRole("link", { name: "연결 열기" }));
    await waitFor(() => expect(where()).toHaveTextContent(/^\/settings$/));
  });

  it("Slack is on (this member just has no Slack ID) → no connect link", async () => {
    const filled = await open(["dm", "slack_off", "others"], true);
    expect(filled).toHaveTextContent(/슬랙\(연결 안 됨\)/);
    await waitFor(() => expect(within(filled).queryByRole("link", { name: "연결 열기" })).toBeNull());
  });

  it("Jira or code hosts not connected → link; nothing off → no link", async () => {
    const filled = await open(["dm", "jira_off"], true);
    expect(within(filled).getByRole("link", { name: "연결 열기" })).toHaveAttribute("href", "/settings");
  });

  it("only DM unread → no link", async () => {
    const filled = await open(["dm"], false);
    expect(within(filled).queryByRole("link", { name: "연결 열기" })).toBeNull();
  });
});

describe("1:1 — steps", () => {
  // 세 경우를 한 테스트에 몰지 않는다 — 한 테스트가 화면을 세 번 그리면 부하 높은 맥에서 5초를 넘긴다.
  it("opens a planned 1:1 at prep and [1:1 시작] pushes to run", async () => {
    const prep: PrepResult = { prep: { meetingId: "mt1", scheduledAt: null, createdAt: "", questions: [], observations: [] },
      context: { lastMeetingAt: null, lastStateCheckAt: null, stateRecencyDays: 21, stateCheckDue: false, openIntervention: null, settled: false } };
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }, PLANNED), "GET /members/01M/prep": () => prep });
    renderAt("/members/01M/meetings/mt1");
    await atStep(/준비/);
    const filled = await screen.findByLabelText("채운 곳");
    expect(filled).toHaveTextContent("슬랙 글 12개");
    expect(filled).toHaveTextContent("PR·리뷰 3개");
    expect(filled).toHaveTextContent("Jira 이슈 2개");
    expect(filled).toHaveTextContent("11/20(금) 이후");
    expect(filled).toHaveTextContent(/볼 수 없는 곳: DM/);
    fireEvent.click(screen.getByRole("button", { name: "1:1 시작" }));
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M/meetings/mt1?step=run"));
    expect(where()).toHaveAttribute("data-nav", "PUSH");
  });

  it("opens a finished 1:1 (held, not extracted yet) at follow with prep and run done", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }, { extractionState: "none" }) });
    renderAt("/members/01M/meetings/mt1");
    await atStep(/후속/);
    expect(tab(/준비/)).toHaveTextContent("끝남");
    expect(tab(/진행/)).toHaveTextContent("끝남");
    expect(await screen.findByRole("button", { name: "후보 뽑기" })).toBeInTheDocument();
  });

  it("old links still work: ?step=record opens run and ?step=review opens follow", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }, { extractionState: "none" }) });
    const first = renderAt("/members/01M/meetings/mt1?step=record");
    await atStep(/진행/);
    expect(await noteField()).toHaveValue(NOTE);
    first.unmount();
    renderAt("/members/01M/meetings/mt1?step=review");
    await atStep(/후속/);
  });

  it("moves between steps with push (back returns step by step) and keeps the unsaved note", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }, { extractionState: "none" }) });
    renderAt("/members/01M/meetings/mt1?step=run");
    fireEvent.change(await noteField(), { target: { value: "새로 적은 메모" } });
    fireEvent.click(tab(/준비/));
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M/meetings/mt1?step=prep"));
    expect(where()).toHaveAttribute("data-nav", "PUSH");
    fireEvent.click(tab(/진행/));
    expect(await noteField()).toHaveValue("새로 적은 메모");
  });

  it("follow before any note says there is nothing yet and leads back to run", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }, { rawNote: "", extractionState: "none" }) });
    renderAt("/members/01M/meetings/mt1?step=follow");
    expect(await screen.findByText(/이번 1:1 에서 나온 것이 없어요/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "진행으로" }));
    await waitFor(() => expect(where()).toHaveTextContent("?step=run"));
  });
});

describe("1:1 — prep topics", () => {
  const plannedAt = (extra: Record<string, (b: unknown) => unknown> = {}) =>
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }, PLANNED), ...extra });

  it("shows carried member topics and the filled lines with their reason and how to bring it up", async () => {
    plannedAt();
    renderAt("/members/01M/meetings/mt1?step=prep");
    const member = await screen.findByRole("list", { name: "팀원 안건" });
    expect(member).toHaveTextContent("휴가 계획 이야기");
    expect(member).toHaveTextContent("11/20(금) 1:1 에서 넘어옴");
    const talk = screen.getByRole("list", { name: "이야기할 것" });
    const rows = within(talk).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("멱등 키로 재시도");
    expect(rows[0]).toHaveTextContent("#2231 리뷰 요청이 기다리고 있어요 · team/pay");
    expect(rows[0]).toHaveTextContent("막힌 곳이 있는지 먼저 물어보기");
    expect(rows[1]).toHaveTextContent("PAY-412 상태: 진행 중");
    expect(rows[1]).toHaveTextContent("지금 어디까지 왔는지, 도울 게 있는지");
    expect(screen.getByRole("heading", { name: "그 사이 11/20(금)" })).toBeInTheDocument();
    expect(screen.getByText("#2207 머지 · 환불 재시도")).toBeInTheDocument();
    // 약속(⑥)은 아직 없다 — 빈 섹션도 그리지 않는다.
    expect(screen.queryByRole("heading", { name: "지난번 약속" })).toBeNull();
  });

  it("writes a member topic and removes one", async () => {
    const calls: [string, unknown][] = [];
    plannedAt({
      "POST /meetings/mt1/talk/items": (b) => { calls.push(["add", b]); return topic("m2", { section: "member", source: "m", text: "팀 옮기는 이야기" }); },
      "PATCH /meetings/mt1/talk/items/m1": (b) => { calls.push(["remove", b]); return undefined; },
    });
    renderAt("/members/01M/meetings/mt1?step=prep");
    const form = await screen.findByRole("form", { name: "팀원 안건 적기" });
    fireEvent.change(within(form).getByRole("textbox"), { target: { value: "팀 옮기는 이야기" } });
    fireEvent.click(within(form).getByRole("button", { name: "적기" }));
    const member = screen.getByRole("list", { name: "팀원 안건" });
    expect(await within(member).findByText("팀 옮기는 이야기")).toBeInTheDocument();
    expect(within(form).getByRole("textbox")).toHaveValue("");
    fireEvent.click(within(member).getByRole("button", { name: "빼기: 휴가 계획 이야기" }));
    await waitFor(() => expect(within(member).queryByText("휴가 계획 이야기")).toBeNull());
    expect(calls).toEqual([["add", { section: "member", text: "팀 옮기는 이야기" }], ["remove", { removed: true }]]);
  });

  it("removes a filled line into '뺀 것' and puts it back", async () => {
    const sent: unknown[] = [];
    plannedAt({ "PATCH /meetings/mt1/talk/items/g1": (b) => { sent.push(b); return undefined; } });
    renderAt("/members/01M/meetings/mt1?step=prep");
    const talk = await screen.findByRole("list", { name: "이야기할 것" });
    fireEvent.click(within(talk).getByRole("button", { name: "빼기: 멱등 키로 재시도" }));
    await waitFor(() => expect(within(talk).queryByText("멱등 키로 재시도")).toBeNull());
    fireEvent.click(screen.getByText("뺀 것 1"));
    const removed = screen.getByRole("list", { name: "뺀 것" });
    fireEvent.click(within(removed).getByRole("button", { name: "되돌리기: 멱등 키로 재시도" }));
    expect(await within(talk).findByText("멱등 키로 재시도")).toBeInTheDocument();
    expect(sent).toEqual([{ removed: true }, { removed: false }]);
  });

  it("adds a topic of my own to 이야기할 것", async () => {
    let sent: unknown;
    plannedAt({ "POST /meetings/mt1/talk/items": (b) => { sent = b; return topic("l1", { text: "다음 분기 목표" }); } });
    renderAt("/members/01M/meetings/mt1?step=prep");
    const form = await screen.findByRole("form", { name: "이야기할 것 더하기" });
    fireEvent.change(within(form).getByRole("textbox"), { target: { value: "다음 분기 목표" } });
    fireEvent.click(within(form).getByRole("button", { name: "더하기" }));
    const row = await within(screen.getByRole("list", { name: "이야기할 것" })).findByText("다음 분기 목표");
    expect(row.closest("li")).toHaveTextContent("내가 더함");
    expect(sent).toEqual({ section: "talk", text: "다음 분기 목표" });
  });

  it("saves the private note when leaving the field and says it is saved", async () => {
    const sent: unknown[] = [];
    plannedAt({ "PUT /meetings/mt1/private-note": (b) => { sent.push(b); return undefined; } });
    renderAt("/members/01M/meetings/mt1?step=prep");
    const note = await screen.findByRole("textbox", { name: "나만 보는 메모" });
    expect(note).toHaveAttribute("placeholder", "정리·약속·근거 어디에도 들어가지 않아요.");
    expect(screen.getByText("나만 봐요")).toBeInTheDocument();
    fireEvent.change(note, { target: { value: "요즘 지쳐 보임 — 내 느낌" } });
    fireEvent.blur(note);
    await waitFor(() => expect(sent).toEqual([{ note: "요즘 지쳐 보임 — 내 느낌" }]));
    expect(await screen.findByText("저장됨")).toBeInTheDocument();
  });
});

describe("1:1 — run", () => {
  it("checks and unchecks an agenda line and counts it", async () => {
    const calls: string[] = [];
    stubApi({
      ...base,
      "GET /meetings/mt1": () => view({ candidates: [] }, PLANNED),
      "PUT /meetings/mt1/talk/checks/topic:m1": () => { calls.push("check"); return undefined; },
      "DELETE /meetings/mt1/talk/checks/topic:m1": () => { calls.push("uncheck"); return undefined; },
    });
    renderAt("/members/01M/meetings/mt1?step=run");
    const agenda = await screen.findByRole("list", { name: "안건" });
    expect(screen.getByText("0 / 3")).toBeInTheDocument();
    fireEvent.click(within(agenda).getByRole("checkbox", { name: "휴가 계획 이야기" }));
    expect(await screen.findByText("1 / 3")).toBeInTheDocument();
    fireEvent.click(within(agenda).getByRole("checkbox", { name: "휴가 계획 이야기" }));
    expect(await screen.findByText("0 / 3")).toBeInTheDocument();
    await waitFor(() => expect(calls).toEqual(["check", "uncheck"]));
  });

  it("saves the outcome of a question right away and what they said on blur", async () => {
    const sent: unknown[] = [];
    stubApi({ ...base, "GET /meetings/mt1": () => view({ items: [ITEM] }, { extractionState: "none" }), "PATCH /meetings/mt1/items/sc1": (b) => { sent.push(b); return undefined; } });
    renderAt("/members/01M/meetings/mt1?step=run");
    expect(await screen.findByRole("heading", { name: "물어볼 것" })).toBeInTheDocument();
    const group = screen.getByRole("group", { name: "「최근에 막혔을 때 어떻게 했어요?」 결과" });
    fireEvent.click(within(group).getByRole("radio", { name: "물었음" }));
    const answer = screen.getByLabelText("「최근에 막혔을 때 어떻게 했어요?」 들은 답");
    expect(answer).toHaveAttribute("placeholder", "들은 답");
    fireEvent.change(answer, { target: { value: "이틀 혼자 붙잡았다고 함" } });
    fireEvent.blur(answer);
    await waitFor(() => expect(sent).toEqual([{ outcome: "asked" }, { answerNote: "이틀 혼자 붙잡았다고 함" }]));
  });

  it("[1:1 마치기] saves the shared note, finishes the 1:1 and opens follow", async () => {
    const calls: string[] = [];
    let patched: unknown;
    let finished: unknown;
    let current = view({ candidates: [], lastCall: null, items: [ITEM] }, PLANNED);
    stubApi({
      ...base,
      "GET /meetings/mt1": () => current,
      "PATCH /meetings/mt1": (b) => { calls.push("save"); patched = b; current = view({ candidates: [], lastCall: null, items: [ITEM] }, { ...PLANNED, rawNote: NOTE }); return current; },
      "POST /meetings/mt1/finish": (b) => {
        calls.push("finish"); finished = b;
        current = view({ candidates: [], lastCall: null, items: [ITEM] }, { extractionState: "none" });
        return { meeting: current.meeting, nextMeetingId: "mt2", carried: 1 };
      },
    });
    renderAt("/members/01M/meetings/mt1?step=run");
    fireEvent.change(await noteField(), { target: { value: NOTE } });
    fireEvent.click(screen.getByRole("button", { name: "1:1 마치기" }));
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M/meetings/mt1?step=follow"));
    expect(where()).toHaveAttribute("data-nav", "PUSH");
    expect(calls).toEqual(["save", "finish"]);
    expect(patched).toEqual({ rawNote: NOTE });
    expect(finished).toEqual({ heldAt: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/) });
    expect(await screen.findByText("1:1 을 마쳤어요 · 1개를 다음 1:1 로 옮겼어요")).toBeInTheDocument();
  });

  it("a 1:1 set for a day already passed is finished on that day", async () => {
    let finished: unknown;
    stubApi({
      ...base,
      "GET /meetings/mt1": () => view({ candidates: [] }, { ...PLANNED, scheduledAt: "2026-11-02T00:00:00.000Z" }),
      "POST /meetings/mt1/finish": (b) => { finished = b; return { meeting: MEETING, nextMeetingId: "mt2", carried: 0 }; },
    });
    renderAt("/members/01M/meetings/mt1?step=run");
    fireEvent.click(await screen.findByRole("button", { name: "1:1 마치기" }));
    await waitFor(() => expect(finished).toEqual({ heldAt: "2026-11-02" }));
  });
});

describe("1:1 — follow", () => {
  const PRIVATE = "요즘 지쳐 보임 — 내 느낌";

  it("the recap has the thanks, the shared note lines and what moves on — never the private note", async () => {
    stubApi({
      ...base,
      "GET /meetings/mt1": () => view({ candidates: [] }, { rawNote: "- 리뷰 당번 줄이기로\n\n온보딩 문서 같이 보기", extractionState: "none" }),
      "GET /meetings/mt1/talk": () => talkOf({ status: "held", privateNote: PRIVATE, topics: [...TOPICS, topic("l1", { text: "다음 분기 목표" })], checks: ["topic:m1"] }),
    });
    renderAt("/members/01M/meetings/mt1?step=follow");
    const recap = (await screen.findAllByLabelText("팀원에게 보낼 정리")).find((el) => el.tagName === "PRE");
    const text = "오늘 고마워요.\n- 리뷰 당번 줄이기로\n- 온보딩 문서 같이 보기\n다음에 이어서: 다음 분기 목표";
    expect(recap?.textContent).toBe(text);
    const carry = screen.getByRole("list", { name: "다음 1:1 로 넘어가요" });
    expect(within(carry).getAllByRole("listitem").map((li) => li.textContent)).toEqual(["↺다음 분기 목표"]);
    fireEvent.click(screen.getByRole("button", { name: "복사" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(text));
    expect(await screen.findByText("정리를 복사했어요")).toBeInTheDocument();
    expect(document.body.textContent).not.toContain(PRIVATE);
  });

  it("suggests candidates from follow and shows them", async () => {
    let current = view({ candidates: [] }, { extractionState: "none" });
    stubApi({ ...base, "GET /meetings/mt1": () => current, "POST /meetings/mt1/extract": () => { current = view(); return current; } });
    renderAt("/members/01M/meetings/mt1?step=follow");
    fireEvent.click(await screen.findByRole("button", { name: "후보 뽑기" }));
    expect(screen.getAllByRole("heading", { name: "근거로 남길까요?" })).toHaveLength(1);
    expect(await screen.findByRole("article", { name: "막혔을 때 행동 후보" })).toBeInTheDocument();
  });

  it("a hold from 후보 뽑기 shows the name findings and a link to pseudonyms, after a reload too, and goes away on a good retry", async () => {
    const HOLD = { code: "pseudonym_hold" as const, findings: [{ kind: "name_candidate" as const, text: "박민재" }] };
    let stored: MeetingView["notes"]["hold"];
    let registered = false;
    stubApi({
      ...base,
      "GET /meetings/mt1": () => view({ candidates: [], notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [], hold: stored } }, { extractionState: "none" }),
      "POST /meetings/mt1/extract": () => {
        if (!registered) {
          stored = HOLD; // 서버가 보류를 면담 노트에 남긴다
          return new Reply(409, { error: { code: "PSEUDONYM_HOLD", message: "보류", requestId: "t" }, findings: HOLD.findings });
        }
        stored = undefined;
        return view({ candidates: [candidate("c-ok")] });
      },
      "GET /pseudonyms": () => ({ entries: registered ? [{ id: "p1", kind: "person", memberId: null, memberName: null, surface: "박민재", token: "⟦P2⟧", auto: false }] : [], exceptions: [] }),
      "POST /pseudonyms": () => { registered = true; return { id: "p1", kind: "person", memberId: null, memberName: null, surface: "박민재", token: "⟦P2⟧", auto: false }; },
    });
    const first = renderAt("/members/01M/meetings/mt1?step=follow");
    fireEvent.click(await screen.findByRole("button", { name: "후보 뽑기" }));
    const hold = await screen.findByRole("region", { name: "전송 보류" });
    expect(where()).toHaveTextContent("?step=follow");
    expect(within(hold).getByText("「박민재」")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "가명 처리" })).toHaveAttribute("href", "/settings/pseudonyms");
    expect(screen.queryByText("아직 후보를 뽑지 않았어요")).not.toBeInTheDocument();
    first.unmount();

    // 새로 고침: 오류는 사라졌지만 면담에 저장된 보류로 같은 안내가 보인다.
    renderAt("/members/01M/meetings/mt1?step=follow");
    const again = await screen.findByRole("region", { name: "전송 보류" });
    expect(within(again).getByText("「박민재」")).toBeInTheDocument();
    expect(within(again).getByRole("button", { name: "다시 뽑기" })).toBeDisabled();
    fireEvent.click(within(again).getByRole("button", { name: "사람 이름으로 등록" }));
    await waitFor(() => expect(within(again).getByRole("button", { name: "다시 뽑기" })).toBeEnabled());
    fireEvent.click(within(again).getByRole("button", { name: "다시 뽑기" }));
    expect(await screen.findByRole("article", { name: "막혔을 때 행동 후보" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "전송 보류" })).not.toBeInTheDocument();
  });

  it("a stored hold whose names are already in the dictionary can be retried at once", async () => {
    stubApi({
      ...base,
      "GET /meetings/mt1": () => view({ notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [], hold: { code: "pseudonym_hold", findings: [{ kind: "name_candidate", text: "박민재" }] } } }),
      "GET /pseudonyms": () => ({ entries: [], exceptions: [{ id: "x1", word: "박민재", createdAt: "" }] }),
    });
    renderAt("/members/01M/meetings/mt1?step=follow");
    const hold = await screen.findByRole("region", { name: "전송 보류" });
    expect(await within(hold).findByText("이름이 아님으로 표시함")).toBeInTheDocument();
    expect(within(hold).getByRole("button", { name: "다시 뽑기" })).toBeEnabled();
    // 이미 뽑은 후보는 그대로 확인할 수 있다.
    expect(screen.getByRole("article", { name: "막혔을 때 행동 후보" })).toBeInTheDocument();
  });

  it("when AI is off the record is kept and follow offers to extract again", async () => {
    stubApi({
      ...base,
      "GET /meetings/mt1": () => view({ candidates: [] }, { extractionState: "none" }),
      "POST /meetings/mt1/extract": () => new Reply(503, { error: { code: "GENERATION_UNAVAILABLE", message: "AI 를 쓸 수 없어요", requestId: "t" } }),
    });
    renderAt("/members/01M/meetings/mt1?step=follow");
    fireEvent.click(await screen.findByRole("button", { name: "후보 뽑기" }));
    expect(await screen.findByText("AI 를 쓸 수 없어 후보를 뽑지 못했어요")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "다시 뽑기" })).toBeInTheDocument();
  });

  it("when the Claude banner already says why, the body only says what to do next (the reason is not shown twice)", async () => {
    const why = "Claude 에 연결되지 않아 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요.";
    stubApi({
      ...base,
      "GET /status": () => ({ claude: { ready: false, installed: false, code: "claude_unavailable" }, message: why, messageKey: "status.cli_missing", appVersion: "t", dataDir: "/d" }),
      "GET /meetings/mt1": () => view({ candidates: [] }, { extractionState: "none" }),
      "POST /meetings/mt1/extract": () => new Reply(503, { error: { code: "GENERATION_UNAVAILABLE", message: why, key: "status.cli_missing", requestId: "t" } }),
    });
    renderAt("/members/01M/meetings/mt1?step=follow");
    fireEvent.click(await screen.findByRole("button", { name: "후보 뽑기" }));
    expect(await screen.findByText("AI 를 쓸 수 없어 후보를 뽑지 못했어요")).toBeInTheDocument();
    expect(screen.getByText("기록은 저장됐어요. AI 를 쓸 수 있게 되면 [다시 뽑기]를 눌러 주세요.")).toBeInTheDocument();
    expect(screen.getAllByText(/Claude 에 연결되지 않아/)).toHaveLength(1); // 배너에만
  });

  it("approves a candidate with the confirmed hypothesis and keeps sensitive ones folded and discarded", async () => {
    let decided: unknown;
    stubApi({ ...base, "GET /meetings/mt1": () => view(), "POST /meetings/mt1/candidates/c-ok": (b) => { decided = b; return candidate("c-ok", {}, "approved"); } });
    renderAt("/members/01M/meetings/mt1");
    const card = await screen.findByRole("article", { name: "막혔을 때 행동 후보" });
    expect(screen.getByText(/민감할 수 있는 내용 1개 · 기본 버림/)).toBeInTheDocument();
    fireEvent.click(within(card).getByLabelText("가설 제안을 이 문장으로 만들기"));
    fireEvent.click(within(card).getByRole("button", { name: "승인" }));
    await waitFor(() => expect(decided).toEqual({ action: "approve", hypothesis: { statement: "막힌 일이 반나절을 넘을 때 묻기로 정해 둔다" } }));
  });

  it("asks before extracting again over unchecked candidates", async () => {
    let extracts = 0;
    stubApi({ ...base, "GET /meetings/mt1": () => view(), "POST /meetings/mt1/extract": () => { extracts++; return view(); } });
    renderAt("/members/01M/meetings/mt1?step=follow");
    fireEvent.click(await screen.findByRole("button", { name: "후보 다시 뽑기" }));
    const dialog = await screen.findByRole("alertdialog", { name: "후보 다시 뽑기" });
    expect(dialog).toHaveTextContent("확인 안 한 후보가 새 후보로 바뀌어요. 승인·버림한 것은 그대로예요.");
    expect(extracts).toBe(0);
    fireEvent.click(within(dialog).getByRole("button", { name: "다시 뽑기" }));
    await waitFor(() => expect(extracts).toBe(1));
  });

  it("all checked → '후보를 모두 확인했어요', and the next 1:1 day is set on the right", async () => {
    let scheduled: unknown;
    stubApi({
      ...base,
      "GET /meetings/mt1": () => view({ candidates: [candidate("c-ok", {}, "approved", "2026-11-20T00:00:00.000Z")] }, { status: "recorded" }),
      "GET /members/01M/prep": () => ({ prep: { meetingId: "mt2", scheduledAt: null, createdAt: "", questions: [], observations: [] }, context: {} }),
      "PUT /members/01M/prep/schedule": (b) => { scheduled = b; return { prep: { meetingId: "mt2", scheduledAt: "2099-12-03T00:00:00.000Z", createdAt: "", questions: [], observations: [] }, context: {} }; },
    });
    renderAt("/members/01M/meetings/mt1");
    expect(await screen.findByText("후보를 모두 확인했어요")).toBeInTheDocument();
    const form = await screen.findByRole("form", { name: "날짜" });
    await pickDay(within(form).getByLabelText("날짜"), dayInMonth(2, 3));
    fireEvent.click(within(form).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(scheduled).toEqual({ scheduledAt: dayInMonth(2, 3) }));
  });

  it("[저장하고 마치기] closes the 1:1 as recorded and goes back where you came from", async () => {
    let patched: unknown;
    let current = view({ candidates: [] }, { extractionState: "none" });
    stubApi({
      ...base,
      "GET /meetings/mt1": () => current,
      "PATCH /meetings/mt1": (b) => { patched = b; current = view({ candidates: [] }, { status: "recorded", extractionState: "none" }); return current; },
    });
    renderAt("/members/01M/meetings/mt1?step=follow");
    fireEvent.click(await screen.findByRole("button", { name: "저장하고 마치기" }));
    await waitFor(() => expect(where().textContent).not.toContain("/meetings/"));
    expect(patched).toEqual({ status: "recorded" });
    expect(await screen.findByText("1:1 을 저장했어요")).toBeInTheDocument();
  });

  it("no candidates after extraction → '새 후보가 없어요'", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }) });
    renderAt("/members/01M/meetings/mt1");
    expect(await screen.findByText("새 후보가 없어요")).toBeInTheDocument();
  });

  it("asks to confirm surname-joined spellings", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ notes: { joined: [{ text: "박지은", token: "⟦P1⟧", display: "지은" }], joinedAck: false, rejected: {}, unansweredAxes: [] } }) });
    renderAt("/members/01M/meetings/mt1");
    const note = await screen.findByRole("note");
    expect(note).toHaveTextContent("「박지은」 → 지은 님과 같은 사람");
    expect(within(note).getByRole("button", { name: "같은 사람이 맞아요" })).toBeInTheDocument();
  });
});

describe("1:1 — leaving with unsaved shared notes", () => {
  const leaveDialog = () => screen.findByRole("alertdialog", { name: "저장하지 않은 기록이 있어요" });
  const sectionLink = (name: string) => within(screen.getByRole("navigation", { name: "chiron 섹션" })).getByRole("link", { name });

  it("asks before a section menu move: 머무르기 keeps the address and the note, 나가기 moves", async () => {
    stubApi({ ...base, "GET /members": () => ({ members: [MEMBER] }), "GET /meetings/mt1": () => view({ candidates: [] }, { extractionState: "none" }) });
    renderAt("/members/01M/meetings/mt1?step=run");
    fireEvent.change(await noteField(), { target: { value: "새로 적은 메모" } });

    fireEvent.click(sectionLink("1:1"));
    const dialog = await leaveDialog();
    expect(within(dialog).getByRole("button", { name: "나가기" })).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "머무르기" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(where()).toHaveTextContent("/members/01M/meetings/mt1?step=run");
    expect(await noteField()).toHaveValue("새로 적은 메모");

    fireEvent.click(sectionLink("1:1"));
    fireEvent.click(within(await leaveDialog()).getByRole("button", { name: "나가기" }));
    await waitFor(() => expect(where()).toHaveTextContent(/^\/oos$/));
  });

  it("asks before a link move (the page's ← section link) but not before a step move", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ candidates: [] }, { extractionState: "none" }) });
    renderAt("/members/01M/meetings/mt1?step=run");
    fireEvent.change(await noteField(), { target: { value: "새로 적은 메모" } });
    fireEvent.click(tab(/준비/));
    await waitFor(() => expect(where()).toHaveTextContent("?step=prep"));
    expect(screen.queryByRole("alertdialog")).toBeNull();

    fireEvent.click(screen.getByRole("link", { name: "이번 주 화면으로 돌아가기" }));
    fireEvent.click(within(await leaveDialog()).getByRole("button", { name: "머무르기" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(where()).toHaveTextContent("/members/01M/meetings/mt1?step=prep");
  });

  it("[메모 저장] saves the note (shows 저장됨) and then leaving does not ask", async () => {
    let patched: unknown;
    let current = view({ candidates: [], lastCall: null }, { extractionState: "none" });
    stubApi({
      ...base,
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /meetings/mt1": () => current,
      "PATCH /meetings/mt1": (b) => { patched = b; current = view({ candidates: [] }, { rawNote: "새로 적은 메모", extractionState: "none" }); return current; },
    });
    renderAt("/members/01M/meetings/mt1?step=run");
    fireEvent.change(await noteField(), { target: { value: "새로 적은 메모" } });
    fireEvent.click(screen.getByRole("button", { name: "메모 저장" }));
    expect(await screen.findByText("저장됨")).toBeInTheDocument();
    expect(patched).toEqual({ rawNote: "새로 적은 메모", heldAt: "2026-11-20" });
    fireEvent.click(sectionLink("1:1"));
    await waitFor(() => expect(where()).toHaveTextContent(/^\/oos$/));
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });
});

describe("1:1 — page actions and title", () => {
  for (const mode of ["standalone", "witems"] as const) {
    it(`titles the screen with the member name, the day in the path (${mode})`, async () => {
      if (mode === "witems") { setWitemsRuntime({ apiBase: "/apps-api/chiron/", portal: document.body, setTitle: vi.fn(), setImmersive: vi.fn() }); }
      stubApi({ ...base, "GET /meetings/mt1": () => view() });
      renderAt("/members/01M/meetings/mt1");
      if (mode === "standalone") {
        expect(await screen.findByRole("heading", { level: 1, name: "지은" })).toBeInTheDocument();
        expect(screen.getByRole("navigation", { name: "현재 위치" })).toHaveTextContent("이번 주›지은›1:1›후속 · 11/20(금)");
      } else {
        expect(await screen.findByRole("region", { name: "지은" })).toBeInTheDocument();
        expect(screen.queryByRole("heading", { level: 1 })).toBeNull();
      }
    });
  }

  it("deletes after a danger confirm, then goes to the member's talk tab", async () => {
    let deleted = false;
    stubApi({ ...base, "GET /meetings/mt1": () => view(), "DELETE /meetings/mt1": () => { deleted = true; return undefined; } });
    renderAt("/members/01M/meetings/mt1");
    await atStep(/후속/);
    fireEvent.click(await screen.findByRole("button", { name: "더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "더 보기" })).getByRole("menuitem", { name: "면담 삭제" }));
    const dialog = await screen.findByRole("alertdialog", { name: "'11/20(금) 면담' 삭제" });
    expect(dialog).toHaveTextContent("기록과 확인 안 한 후보가 함께 지워져요. 승인한 근거는 남아요. 되돌릴 수 없어요.");
    fireEvent.click(within(dialog).getByRole("button", { name: "삭제" }));
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M?tab=talk"));
    expect(deleted).toBe(true);
    expect(await screen.findByText("면담을 삭제했어요")).toBeInTheDocument();
  });
});

describe("next meeting", () => {
  it("opens the planned meeting when a prep exists", async () => {
    let posts = 0;
    stubApi({
      ...base,
      "GET /members/01M/prep": () => ({ prep: { meetingId: "mt9", scheduledAt: null, createdAt: "", questions: [{ scenarioId: "q" }], observations: [] }, context: {} }),
      "POST /members/01M/prep": () => { posts++; return {}; },
      "GET /meetings/mt9": () => view({ candidates: [] }, { id: "mt9", ...PLANNED }),
      "GET /meetings/mt9/talk": () => talkOf({ meetingId: "mt9" }),
    });
    renderAt("/members/01M/meetings/next");
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M/meetings/mt9?step=prep"));
    expect(posts).toBe(0);
  });

  it("selects a first prep when there is none and carries the signal", async () => {
    let sent: unknown;
    stubApi({
      ...base,
      "GET /members/01M/prep": () => ({ prep: null, context: {} }),
      "POST /members/01M/prep": (b) => { sent = b; return { prep: { meetingId: "mt7", scheduledAt: null, createdAt: "", questions: [], observations: [] }, context: {} }; },
      "GET /meetings/mt7": () => view({ candidates: [] }, { id: "mt7", ...PLANNED }),
      "GET /meetings/mt7/talk": () => talkOf({ meetingId: "mt7" }),
    });
    renderAt("/members/01M/meetings/next?signal=no_meeting");
    await waitFor(() => expect(where()).toHaveTextContent("/members/01M/meetings/mt7?step=prep&signal=no_meeting"));
    expect(sent).toEqual({ signal: "no_meeting" });
  });

  it("sends a member we no longer work with to the member screen", async () => {
    stubApi({ ...base, "GET /members/01M": () => ({ ...MEMBER, archivedAt: "2026-11-01T00:00:00.000Z" }) });
    renderAt("/members/01M/meetings/next");
    await waitFor(() => expect(where()).toHaveTextContent(/^\/members\/01M$/));
  });

  it("shows a retryable error when the prep cannot be read", async () => {
    stubApi({ ...base, "GET /members/01M/prep": () => new Reply(500, { error: { code: "INTERNAL", message: "망가짐", requestId: "t" } }) });
    renderAt("/members/01M/meetings/next");
    expect(await screen.findByText("다음 면담을 불러오지 못했어요.", undefined, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "다시 시도" })).toBeInTheDocument();
  });
});
