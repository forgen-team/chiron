import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { TOAST_MS } from "@forgen-team/ui";
import { renderApp } from "@/src/test-utils/renderApp";
import { todoTotal, type Signal, type TodayView } from "@/src/shared/api/signals";
import type { TeamPromise } from "@/src/shared/api/promises";
import type { WeekView } from "@/src/shared/api/week";
import { stubApi } from "@/src/test-utils/fakeApi";

function Where() {
  const { pathname, search } = useLocation();
  return <span data-testid="where">{pathname + search}</span>;
}

const where = () => screen.getByTestId("where").textContent;

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const SIGNAL: Signal = {
  id: "S1", memberId: "01A", memberName: "민수", rule: "no_meeting", ruleLabel: "오랜 무면담", title: "면담한 지 오래됐어요",
  basis: ["마지막 면담 2026-10-30 (26일 전)", "면담 주기 14일 × 1.5 = 21.0일"], nextStep: "면담 준비에서 이 내용을 확인해 보세요.",
  occurredAt: "2026-11-21T00:00:00.000Z", state: "open", ackLabel: null, previousDismissReason: null,
};

const AXES = [{ key: "intake", label: "일 받는 방식", confidence: "medium" as const }];

const ACCURACY = {
  overall: { n: 12, early: false, myHit: 0.58, agentTop: 0.5, coverage: 0.83, chance: 0.27, trend: null },
  members: [], minSample: 10,
};

function view(over: Partial<TodayView> = {}): TodayView {
  return {
    candidates: [{ memberId: "01B", memberName: "지은", total: 5, bySource: { meeting: 2, slack: 3, rehearsal: 0, check: 0 } }],
    signals: [SIGNAL, { ...SIGNAL, id: "S2", memberId: "01B", memberName: "지은", rule: "stress_new", ruleLabel: "스트레스 신호 근거 새로 생김",
      basis: ["2026-11-21 내가 봄: 「회의 중 말수가 줄었다」"], ackLabel: "확인함" }],
    more: [{ memberId: "01A", memberName: "민수", hidden: 1 }],
    planned: [
      { meetingId: "M0", memberId: "01C", memberName: "다인", scheduledAt: "2026-11-20T00:00:00.000Z", createdAt: "2026-11-10T00:00:00.000Z" },
      { meetingId: "M1", memberId: "01B", memberName: "지은", scheduledAt: "2099-12-02T00:00:00.000Z", createdAt: "2026-11-24T00:00:00.000Z" },
    ],
    waiting: [{ rehearsalId: "R1", memberId: "01B", memberName: "지은", situation: "설계 변경 요청", createdAt: "2026-11-25T03:00:00.000Z" }],
    quiet: [
      { memberId: "01C", memberName: "다인", text: "", lastCheckAt: "2026-11-04T00:00:00.000Z", days: 23 },
      { memberId: "01A", memberName: "민수", text: "", lastCheckAt: null, days: null },
    ],
    archived: [{ memberId: "01D", memberName: "하늘", archivedAt: "2026-10-01T03:00:00.000Z", days: 56 }],
    coverage: [{ memberId: "01A", memberName: "민수", axes: AXES }],
    ...over,
  };
}

function promise(over: Partial<TeamPromise>): TeamPromise {
  return {
    id: "P", memberId: "01A", memberName: "민수", owner: "member", text: "리뷰 주기 공유", dueOn: null, link: null, status: "todo", state: "open",
    meetingId: null, candidateAt: null, carriedAt: null, doneAt: null, createdAt: "2026-11-01T00:00:00.000Z", updatedAt: "2026-11-01T00:00:00.000Z", ...over,
  };
}

const LATE = promise({ id: "PL", text: "리뷰 주기 공유", dueOn: "2026-11-30", state: "late" });
const DONE = promise({ id: "PD", memberId: "01C", memberName: "다인", text: "회귀 목록 공유", status: "done", state: "done", doneAt: "2026-12-01T03:00:00.000Z" });
const TRACK = promise({ id: "PT", memberId: "01B", memberName: "지은", text: "로그인 오류 고치기", state: "candidate",
  link: { source: "j", key: "PROJ-7", state: "done", prevState: "review", checkedAt: "2026-12-01T00:00:00.000Z" } });
const MINE = promise({ id: "PM", owner: "lead", memberId: "01B", memberName: "지은", text: "예산 묻기", dueOn: "2026-12-04", state: "open" });

/** 2026-11-09(월) ~ 2026-12-04(금) 평일 20일 */
const DAYS = Array.from({ length: 28 }, (_, i) => new Date(Date.UTC(2026, 10, 9 + i)))
  .filter((d) => d.getUTCDay() % 6 !== 0).map((d) => d.toISOString().slice(0, 10));
const cells = (over: Record<number, object> = {}) => DAYS.map((_, i) => ({ s: 0, g: 0, j: 0, oneOnOne: false, due: false, missed: false, before: false, ...over[i] }));

function week(over: Partial<WeekView> = {}): WeekView {
  return {
    today: "2026-12-02",
    care: [
      { memberId: "01B", memberName: "지은", role: "백엔드", kind: "block", howTo: "", howToBasis: null, feedbackNote: "", lastMeetingAt: "2026-11-20", nextMeetingAt: "2026-12-02", nextMeetingTime: "14:00",
        reasons: [{ kind: "block", source: "j", rule: "delay_streak", signalId: "S9", title: "같은 일이 사흘째 진행 중이에요", basis: ["PROJ-12 진행 중 3일", "PROJ-14 진행 중 2일", "PROJ-15 진행 중 2일"], nextStep: "막힌 곳을 물어보세요." }] },
      { memberId: "01A", memberName: "민수", role: null, kind: "promise", howTo: "짧게 먼저 물어보기", howToBasis: { why: "먼저 짧게 물어본 일", count: 3, weak: false, confidence: "medium", days: ["2026-11-28", "2026-11-25", "2026-11-20"],
        posts: [{ evidenceId: "e1", sourceKind: "slack", at: "2026-11-28T01:00:00Z", place: "dev", text: "이거 먼저 여쭤봐도 될까요?", permalink: null }] }, feedbackNote: "", lastMeetingAt: null, nextMeetingAt: "2026-12-07", nextMeetingTime: null,
        reasons: [{ kind: "promise", source: "m", promise: LATE }] },
      { memberId: "01C", memberName: "다인", role: null, kind: "kudo", howTo: "", howToBasis: null, feedbackNote: "여럿 앞에서 구체적으로", lastMeetingAt: "2026-11-28", nextMeetingAt: null, nextMeetingTime: null,
        reasons: [{ kind: "kudo", source: "m", promise: DONE }] },
    ],
    oneOnOnes: [{ memberId: "01B", memberName: "지은", meetingId: "M5", time: "14:00", held: false, topics: 2, learn: 1, openPromises: 1 }],
    tracked: [TRACK],
    mine: [MINE],
    overdue: 1,
    confirm: [{ memberId: "01B", memberName: "지은", total: 5, bySource: { meeting: 2, slack: 3, rehearsal: 0, check: 0 } }],
    team: [
      { memberId: "01C", memberName: "다인", lastMeetingAt: "2026-11-28", daysSince: 4, cadenceDays: 14, late: false, nextMeetingAt: null, flow: ["done", "done", "now", ""], openPromises: 0, signals: 0 },
      { memberId: "01A", memberName: "민수", lastMeetingAt: null, daysSince: null, cadenceDays: 14, late: false, nextMeetingAt: "2026-12-07", flow: ["now", "", "", ""], openPromises: 1, signals: 0 },
      { memberId: "01B", memberName: "지은", lastMeetingAt: "2026-11-20", daysSince: 12, cadenceDays: 7, late: true, nextMeetingAt: "2026-12-02", flow: ["done", "late", "", ""], openPromises: 2, signals: 1 },
    ],
    heat: {
      days: DAYS,
      rows: [
        { memberId: "01C", memberName: "다인", cells: cells({ 0: { before: true }, 12: { s: 3, g: 1 } }) },
        { memberId: "01A", memberName: "민수", cells: cells({ 15: { j: 2, due: true, missed: true } }) },
        { memberId: "01B", memberName: "지은", cells: cells({ 10: { s: 4, oneOnOne: true } }) },
      ],
    },
    ...over,
  };
}

const REFLECT = { meetings: [], polarity: [], polarityHeld: [], hypotheses: [], unrecorded: [], criteria: { polarityMinEvidence: 4, hypothesisDays: 90 } };

const BASE = {
  "GET /week": () => week(),
  "GET /rehearsals/accuracy": () => ACCURACY, "GET /principles": () => ({ ackAt: "2026-11-01T00:00:00.000Z" }), "GET /reflect": () => REFLECT,
};

/** 키트 TodayBundle 은 묶음 이름 뒤에 개수를 붙여 이름을 짓는다("근거 후보 7"). */
const esc = (t: string) => t.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const bundleName = (name: string, tail = "") => new RegExp(`^${esc(name)}( \\d+)?\\s*${esc(tail)}$`);
const bundleOf = (label: string | null) => (label ?? "").replace(/\s*(· \d+가지|\d*)\s*$/, "");

/** 옛 오늘 화면(처리할 것 · 읽을 것)은 이번 주 맨 아래 접힌 '더 보기' 안에 있다. */
async function openMore(label = "더 보기") {
  const toggle = await screen.findByRole("button", { name: label });
  expect(toggle).toHaveAttribute("aria-expanded", "false");
  fireEvent.click(toggle);
  expect(toggle).toHaveAttribute("aria-expanded", "true");
}

describe("이번 주 › 더 보기(옛 오늘)", () => {
  it("처리할 것은 ①~④ 묶음 순서로(근거 후보는 '확인할 것'으로 옮김), 읽을 것은 다가오는 면담·연습 적중률·내 관리 돌아보기·함께 일하지 않게 된 팀원", async () => {
    stubApi({ ...BASE, "GET /today": () => view() });
    renderAt("/");
    expect(screen.queryByRole("region", { name: "처리할 것" })).toBeNull();
    await openMore();
    await screen.findByRole("group", { name: bundleName("대화가 필요해 보여요") });
    const todo = screen.getByRole("region", { name: "처리할 것" });
    // ② 2+1 + ③ 1 + ④ 1 + ⑤ 2 = 7
    expect(within(todo).getByRole("heading", { level: 2 })).toHaveTextContent(/^처리할 것\s*7$/);
    const groups = within(todo).getAllByRole("group").map((g) => bundleOf(g.getAttribute("aria-label")));
    expect(groups).toEqual(["대화가 필요해 보여요", "기록 안 한 면담", "결과 기다리는 연습", "상태 체크가 오래됐어요"]);
    const read = screen.getByRole("region", { name: "읽을 것" });
    expect(within(read).getAllByRole("group").map((g) => bundleOf(g.getAttribute("aria-label")))).toEqual(["다가오는 면담", "연습 적중률", "내 관리 돌아보기", "함께 일하지 않게 된 팀원"]);
    expect(document.body.textContent).not.toMatch(/\d+점|\d+위|축 채움/);
  });

  it("행마다 맞는 곳으로 간다", async () => {
    stubApi({ ...BASE, "GET /today": () => view() });
    renderAt("/");
    await openMore();
    const group = (name: string) => within(screen.getByRole("group", { name: bundleName(name) }));
    await screen.findByRole("group", { name: bundleName("대화가 필요해 보여요") });
    expect(group("대화가 필요해 보여요").getByText("마지막 면담 2026-10-30 (26일 전)")).toBeInTheDocument();
    expect(group("대화가 필요해 보여요").getByRole("link", { name: /민수 · 신호 1개 더/ })).toHaveAttribute("href", "/members/01A");
    expect(group("기록 안 한 면담").getByRole("link", { name: /다인 · 11\/20 면담/ })).toHaveAttribute("href", "/members/01C/meetings/M0?step=run");
    expect(group("결과 기다리는 연습").getByText("연습 11/25")).toBeInTheDocument();
    expect(group("상태 체크가 오래됐어요").getByText("다인 · 마지막 체크 23일 전")).toBeInTheDocument();
    expect(group("상태 체크가 오래됐어요").getByText("민수 · 상태 체크 없음")).toBeInTheDocument();
    expect(group("다가오는 면담").getByRole("link", { name: /지은 · 12\/2\(수\)/ })).toHaveAttribute("href", "/members/01B/meetings/M1?step=prep");
    await waitFor(() => expect(group("연습 적중률").getByRole("link", { name: /결과 기록 12건/ })).toHaveAttribute("href", "/accuracy"));
    expect(group("연습 적중률").getByText("내 예측 58% · 에이전트 1순위 50% · 갈래 포괄 83%")).toBeInTheDocument();
    expect(group("함께 일하지 않게 된 팀원").getByText("10/1부터")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "민수 면담 준비" }));
    await waitFor(() => expect(where()).toBe("/members/01A/meetings/next?signal=no_meeting"));
  });

  it("행 끝 아이콘: 결과 기록은 연습 5단계, 상태 체크는 지금 주소에 기록 시트", async () => {
    stubApi({ ...BASE, "GET /today": () => view() });
    renderAt("/");
    await openMore();
    fireEvent.click(await screen.findByRole("button", { name: "다인 상태 체크" }));
    await waitFor(() => expect(where()).toBe("/?record=state&member=01C"));
  });

  it("결과 기록 아이콘은 연습 5단계로", async () => {
    stubApi({ ...BASE, "GET /today": () => view() });
    renderAt("/");
    await openMore();
    fireEvent.click(await screen.findByRole("button", { name: "지은 결과 기록" }));
    await waitFor(() => expect(where()).toBe("/members/01B/practice/R1?step=5"));
  });

  it("넘기기는 바로 실행하고 토스트 [되돌리기] = reopen", async () => {
    const calls: string[] = [];
    let dismissed = false;
    stubApi({
      ...BASE,
      "GET /today": () => (dismissed ? view({ signals: view().signals.filter((s) => s.id !== "S1") }) : view()),
      "POST /signals/S1/dismiss": () => { calls.push("dismiss"); dismissed = true; return { ...SIGNAL, state: "dismissed" }; },
      "POST /signals/S1/reopen": () => { calls.push("reopen"); dismissed = false; return SIGNAL; },
    });
    renderAt("/");
    await openMore();
    const more = await screen.findByRole("button", { name: "민수 신호 더 보기" });
    more.focus();
    fireEvent.click(more);
    const menu = within(await screen.findByRole("menu", { name: "민수 신호 더 보기" }));
    expect(menu.queryByRole("menuitem", { name: "확인함" })).toBeNull();
    expect(menu.getByRole("menuitem", { name: "이 신호 규칙 끄기" })).toHaveAttribute("href", "/settings/criteria");
    fireEvent.click(menu.getByRole("menuitem", { name: "이번엔 넘기기" }));
    const status = await screen.findByText("민수 님 신호를 넘겼어요");
    // 31 G7: 빠진 행 대신 다음 행으로(body 로 떨어지지 않음).
    await waitFor(() => expect(screen.getByRole("link", { name: /^민수 · 신호 1개 더/ })).toHaveFocus());
    fireEvent.click(within(status.closest("[role=status], [role=alert], li, div") as HTMLElement).getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(calls).toEqual(["dismiss", "reopen"]));
  });

  it("확인함은 그 표시가 있는 규칙에만", async () => {
    let acked = 0;
    stubApi({ ...BASE, "GET /today": () => view(), "POST /signals/S2/ack": () => { acked++; return { ...SIGNAL, id: "S2", state: "resolved" }; } });
    renderAt("/");
    await openMore();
    fireEvent.click(await screen.findByRole("button", { name: "지은 신호 더 보기" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "확인함" }));
    expect(await screen.findByText("지은 님 확인함으로 표시했어요")).toBeInTheDocument();
    expect(acked).toBe(1);
  });

  it("묶음은 3행까지, 넘치면 머리에 모두 보기", async () => {
    const quiet = ["가", "나", "다", "라", "마", "바"].map((n, i) => ({ memberId: `Q${i}`, memberName: n, text: "", lastCheckAt: "2026-10-01T00:00:00.000Z", days: 30 + i }));
    stubApi({ ...BASE, "GET /today": () => view({ quiet }) });
    renderAt("/");
    await openMore();
    const group = await screen.findByRole("group", { name: bundleName("상태 체크가 오래됐어요") });
    expect(within(group).getAllByRole("listitem")).toHaveLength(3);
    expect(within(group).getByRole("link", { name: bundleName("상태 체크가 오래됐어요", " 모두 보기") })).toBeInTheDocument();
    expect(within(screen.getByRole("group", { name: bundleName("결과 기다리는 연습") })).queryByRole("link", { name: /모두 보기/ })).toBeNull();
  });

  // 물건은 제목으로 연다(policy/24, 31 G3): 신호 줄 → 그 팀원 대화 탭(신호가 있는 곳) · 상태 체크 줄 → 그 팀원 · 함께 일하지 않게 된 팀원 → 그 팀원.
  it("row titles open their object: signal → the member (사람 탭 요즘 변화), quiet check → the member, archived → the member", async () => {
    stubApi({ ...BASE, "GET /today": () => view() });
    renderAt("/");
    const rowHref = (text: RegExp) => screen.getAllByRole("link").find((a) => a.classList.contains("fg-row__main") && text.test(a.textContent ?? ""))?.getAttribute("href");
    await openMore();
    await screen.findByRole("group", { name: bundleName("상태 체크가 오래됐어요") });
    expect(rowHref(/^민수 · 오랜 무면담/)).toBe("/members/01A");
    expect(rowHref(/^지은 · 스트레스 신호/)).toBe("/members/01B");
    expect(rowHref(/^다인 · 마지막 체크 23일 전/)).toBe("/members/01C");
    expect(rowHref(/^하늘/)).toBe("/members/01D");
  });

  it("아직 상태 체크가 없는 팀원은 한 줄로 묶고 처리할 것에도 1로 센다(새 팀원 30명이 30줄이 되지 않게)", async () => {
    const none = Array.from({ length: 30 }, (_, i) => ({ memberId: `N${i}`, memberName: `팀원${i + 1}`, text: "", lastCheckAt: null, days: null }));
    const stale = { memberId: "01C", memberName: "다인", text: "", lastCheckAt: "2026-11-04T00:00:00.000Z", days: 23 };
    stubApi({ ...BASE, "GET /today": () => view({ candidates: [], signals: [], more: [], planned: [], waiting: [], quiet: [stale, ...none] }) });
    renderAt("/");
    await openMore();
    const group = await screen.findByRole("group", { name: bundleName("상태 체크가 오래됐어요") });
    const rows = within(group).getAllByRole("listitem");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("다인 · 마지막 체크 23일 전");
    expect(within(group).getByRole("link", { name: /아직 상태 체크가 없는 팀원 30명/ })).toHaveAttribute("href", "/members");
    expect(rows[1]).toHaveTextContent("팀원1, 팀원2, 팀원3 외 27명 — 다음 면담 때 체크해 보세요");
    expect(todoTotal(view({ candidates: [], signals: [], more: [], planned: [], waiting: [], quiet: [stale, ...none] }))).toBe(2);
  });

  it("함께 일하지 않게 된 팀원: 30일 뒤 다시 묻기, 삭제는 일반 확인 + 되돌리기 뒤 지움", async () => {
    let later = 0;
    let deleted = 0;
    stubApi({
      ...BASE,
      "GET /today": () => view(),
      "POST /archived/01D/later": () => { later++; return undefined; },
      "DELETE /members/01D": () => { deleted++; return undefined; },
    });
    // 앞의 "30일 뒤" 토스트도 가짜 시계로 세야 뒤의 되돌리기 토스트가 차례대로 끝난다(키트 토스트는 한 번에 하나)
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      renderAt("/");
      await openMore();
      fireEvent.click(await screen.findByRole("button", { name: "하늘 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "30일 뒤 다시 묻기" }));
      await waitFor(() => expect(later).toBe(1));

      fireEvent.click(screen.getByRole("button", { name: "하늘 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      const dialog = await screen.findByRole("alertdialog");
      expect(within(dialog).queryByRole("textbox")).toBeNull();
      fireEvent.click(within(dialog).getByRole("button", { name: "삭제" }));
      await waitFor(() => expect(screen.queryByRole("button", { name: "하늘 더 보기" })).toBeNull()); // 바로 숨김
      expect(deleted).toBe(0);
      // 토스트가 실제로 사라진 뒤(키트 onClose — 10초 + 사라지는 동작) 지운다
      // 앞 토스트가 남았으면 밀리거나(replaced) 끝난 뒤에 되돌리기 토스트가 10초 흐른다
      await act(async () => { vi.advanceTimersByTime(TOAST_MS.withAction + 1_000); });
      await act(async () => { vi.advanceTimersByTime(TOAST_MS.withAction + 1_000); });
      await waitFor(() => expect(deleted).toBe(1));
    } finally {
      vi.useRealTimers();
    }
  });

  it("첫 사용 카드: 원칙 확인 전에만, 닫으면 확인을 저장하고 사라진다", async () => {
    let acked = false;
    stubApi({
      ...BASE,
      "GET /today": () => view(),
      "GET /principles": () => ({ ackAt: acked ? "2026-11-27T00:00:00.000Z" : null }),
      "PUT /principles": () => { acked = true; return { ackAt: "2026-11-27T00:00:00.000Z" }; },
    });
    renderAt("/");
    const note = await screen.findByRole("note");
    expect(note).toHaveTextContent("chiron 은 순위·점수를 만들지 않아요. 슬랙 근거는 바로 반영되고, 틀리면 뺄 수 있어요");
    expect(within(note).getByRole("link", { name: "원칙 보기" })).toHaveAttribute("href", "/settings/data");
    fireEvent.click(within(note).getByRole("button", { name: "안내 닫기" }));
    await waitFor(() => expect(screen.queryByRole("note")).toBeNull());
    expect(acked).toBe(true);
  });

  it("예시 모드의 빈 상태에는 예시 안내가 없다", async () => {
    stubApi({ ...BASE, "GET /status": () => ({ claude: { ready: false, installed: false }, demo: true, appVersion: "t", dataDir: "/d" }),
      "GET /week": () => week({ care: [], oneOnOnes: [], tracked: [], mine: [], confirm: [], team: [], heat: { days: DAYS, rows: [] } }),
      "GET /today": () => view({ candidates: [], signals: [], more: [], planned: [], waiting: [], quiet: [], archived: [], coverage: [] }) });
    renderAt("/");
    expect(await screen.findByText("아직 팀원이 없어요")).toBeInTheDocument();
    await screen.findByRole("note", { name: "예시 모드" });
    expect(screen.queryByText("chiron --demo")).toBeNull();
  });

  it("처리할 것 0 이면 한 줄, 팀원 0명이면 빈 상태, 실패는 빈 상태와 다르게", async () => {
    stubApi({ ...BASE, "GET /today": () => view({ candidates: [], signals: [], more: [], planned: [], waiting: [], quiet: [] }) });
    const first = renderAt("/");
    await openMore();
    expect(await screen.findByText("지금 처리할 것이 없어요")).toBeInTheDocument();
    // 0 도 숫자로 보인다(키트 beta.27 — 설계 결정: 비어 있음도 센 결과다).
    expect(within(screen.getByRole("region", { name: "처리할 것" })).getByRole("heading", { level: 2 })).toHaveTextContent(/^처리할 것\s*0$/);
    first.unmount();

    stubApi({ ...BASE, "GET /week": () => week({ care: [], oneOnOnes: [], tracked: [], mine: [], confirm: [], team: [], heat: { days: DAYS, rows: [] } }),
      "GET /today": () => view({ candidates: [], signals: [], more: [], planned: [], waiting: [], quiet: [], archived: [], coverage: [] }) });
    const second = renderAt("/");
    expect(await screen.findByText("아직 팀원이 없어요")).toBeInTheDocument();
    for (const add of screen.getAllByRole("link", { name: "팀원 추가" })) { expect(add).toHaveAttribute("href", "/members?new=1"); } // 팀 레일 + 빈 상태
    // 단독판 빈 상태는 예시 팀을 따로 켜는 명령 한 줄을 알려 준다(실제 데이터에 섞지 않음).
    expect(await screen.findByText("chiron --demo")).toBeInTheDocument();
    second.unmount();

    const { "GET /week": _week, ...noWeek } = BASE;
    stubApi(noWeek);
    renderAt("/");
    expect(await screen.findByText("이번 주를 불러오지 못했어요.")).toBeInTheDocument();
    await openMore();
    expect(await screen.findByText("오늘 화면을 불러오지 못했어요.")).toBeInTheDocument();
  });
});

describe("이번 주(홈)", () => {
  it("날짜 줄 · 챙길 사람(서버 순서, 이유 · 근거 · 이렇게 · 동작) · 오늘 1:1 · 약속 따라가기 · 내가 할 것 · 확인할 것 · 팀 한눈에 · 지난 4주", async () => {
    let kept: unknown;
    stubApi({
      ...BASE, "GET /today": () => view(),
      "POST /members/01C/growth/notes": (body) => { kept = body; return { goal: null, items: [] }; },
    });
    renderAt("/");
    const care = await screen.findByRole("list", { name: "이번 주 챙길 사람" });
    expect(screen.getByText("12월 2일 수요일 · 오늘 1:1 1건 · 기한 지난 약속 1건")).toBeInTheDocument();
    const cards = within(care).getAllByRole("listitem").filter((li) => li.parentElement === care);
    expect(cards.map((c) => c.getAttribute("data-care-kind"))).toEqual(["block", "promise", "kudo"]);

    const [jieun, minsu, dain] = cards.map((c) => within(c));
    expect(jieun.getByRole("link", { name: "지은" })).toHaveAttribute("href", "/members/01B");
    expect(jieun.getByText("막힌 듯해요")).toBeInTheDocument();
    expect(jieun.getByText("같은 일이 사흘째 진행 중이에요. 1:1 은 오늘 14:00예요.")).toBeInTheDocument();
    // 근거는 이유마다 2줄까지
    expect(jieun.getByText("PROJ-12 진행 중 3일")).toBeInTheDocument();
    expect(jieun.queryByText("PROJ-15 진행 중 2일")).toBeNull();
    expect(jieun.getByText("막힌 곳을 물어보세요.")).toBeInTheDocument();
    expect(jieun.getByRole("link", { name: "오늘 1:1 열기" })).toHaveAttribute("href", "/members/01B/meetings/next");

    expect(minsu.getByText("11월 30일까지 하기로 한 「리뷰 주기 공유」 기한이 지났어요.")).toBeInTheDocument();
    expect(minsu.getByText("짧게 먼저 물어보기")).toBeInTheDocument();
    // '이렇게' 밑에도 '왜' 줄 — 누르면 그 원문만.
    fireEvent.click(minsu.getByRole("button", { name: "왜: 먼저 짧게 물어본 일 3번 (11/28·11/25·11/20) ▸ 원문 1개" }));
    expect(minsu.getByText("이거 먼저 여쭤봐도 될까요?")).toBeInTheDocument();
    expect(jieun.queryByRole("button", { name: /^왜:/ })).toBeNull();
    expect(minsu.getByRole("link", { name: "1:1 준비 (12월 7일)" })).toHaveAttribute("href", "/members/01A/meetings/next");

    expect(dain.getByText("인정할 일")).toBeInTheDocument();
    expect(dain.getByText("여럿 앞에서 구체적으로")).toBeInTheDocument();
    expect(dain.getByText("마친 약속: 「회귀 목록 공유」")).toBeInTheDocument();
    // 마친 날도 같은 카드의 다른 날짜와 같은 꼴("12월 1일", "12/1" 아님 — oss-r6 Y1).
    expect(dain.getByText("12월 1일")).toBeInTheDocument();
    fireEvent.click(dain.getByRole("button", { name: "성장 기록에 남기기" }));
    await waitFor(() => expect(kept).toEqual({ kind: "did", text: "회귀 목록 공유" }));
    expect(await screen.findByText("성장 기록에 남겼어요")).toBeInTheDocument();
    expect(dain.getByRole("button", { name: "남겼어요" })).toBeDisabled();

    const oo = within(screen.getByRole("list", { name: "오늘" }));
    expect(oo.getByRole("link", { name: /14:00 · 지은/ })).toHaveAttribute("href", "/members/01B/meetings/M5?step=prep");
    expect(oo.getByText("이야기할 것 2 · 알아 갈 것 1 · 열린 약속 1")).toBeInTheDocument();

    const tracked = within(screen.getByRole("list", { name: "약속 따라가기" }));
    expect(tracked.getByText("로그인 오류 고치기")).toBeInTheDocument();
    expect(tracked.getByText("Jira PROJ-7 · 검토 중 → 완료")).toBeInTheDocument();
    // 좁은 열(1024)에서 상태 배지가 제목을 말줄임으로 밀지 않게: 제목은 배지 줄과 다른 줄, 자르지 않는다(oss-r6 Y2).
    const title = tracked.getByText("로그인 오류 고치기");
    expect(title.className).not.toMatch(/\btruncate\b/);
    expect(title.parentElement!.tagName).toBe("LI");
    expect(title.parentElement!.contains(tracked.getByText("완료 후보 · 확인 필요"))).toBe(true);
    expect(title.contains(tracked.getByText("완료 후보 · 확인 필요"))).toBe(false);
    for (const line of document.querySelectorAll("[data-basis-line]")) { expect(line.className).not.toMatch(/\btruncate\b/); }

    expect(within(screen.getByRole("list", { name: "내가 할 것" })).getByText("지은 · 예산 묻기")).toBeInTheDocument();
    const confirm = within(screen.getByRole("list", { name: "확인할 것" }));
    expect(confirm.getByRole("link", { name: /지은 · 5개/ })).toHaveAttribute("href", "/review?member=01B");
    expect(confirm.getByText("면담 2 · 슬랙 3")).toBeInTheDocument();

    const team = screen.getByRole("table", { name: "팀 한눈에" });
    const rows = within(team).getAllByRole("row").slice(1);
    expect(rows.map((r) => within(r).getAllByRole("link")[0].textContent)).toEqual(["다인", "민수", "지은"]);
    expect(rows[0]).toHaveTextContent("4일 전");
    expect(rows[1]).toHaveTextContent("아직 없음");
    expect(rows[2]).toHaveTextContent("12일 전");
    expect(within(rows[2]).getByText("진행").textContent).toBe("진행 · 늦음");

    expect(screen.getByRole("heading", { name: "지난 4주" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "11/23 · S 4 · 1:1" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "11/30 · J 2 · 약속 못 지킴" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "11/9 · 합류 전" })).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/\d+점|\d+위/);
  });

  it("약속 따라가기의 GitHub 키는 'repo#N' 으로 줄이고, 마우스를 올리면 owner 까지 보인다(예전 '#N' 은 그대로)", async () => {
    const gh = (id: string, key: string) => promise({ id, memberId: "01B", memberName: "지은", text: `PR ${id}`, state: "candidate",
      link: { source: "g", key, state: "merged", prevState: null, checkedAt: "2026-12-01T00:00:00.000Z" } });
    stubApi({ ...BASE, "GET /today": () => view(), "GET /week": () => week({ tracked: [gh("G1", "acme/web#12"), gh("G2", "#7")] }) });
    renderAt("/");
    const tracked = within(await screen.findByRole("list", { name: "약속 따라가기" }));
    const short = tracked.getByText(/^GitHub web#12 · /);
    expect(short).toHaveAttribute("title", expect.stringMatching(/^GitHub acme\/web#12 · /));
    expect(tracked.getByText(/^GitHub #7 · /)).toBeInTheDocument();
  });

  it("나중에는 바로 숨기고 토스트 [되돌리기] = DELETE", async () => {
    const calls: string[] = [];
    let hidden = false;
    stubApi({
      ...BASE, "GET /today": () => view(),
      "GET /week": () => (hidden ? week({ care: week().care.slice(1) }) : week()),
      "POST /week/care/01B/later": () => { calls.push("later"); hidden = true; return undefined; },
      "DELETE /week/care/01B/later": () => { calls.push("undo"); hidden = false; return undefined; },
    });
    renderAt("/");
    fireEvent.click(await screen.findByRole("button", { name: "나중에 — 지은" }));
    const status = await screen.findByText("지은 님 7일 뒤에 다시 보여요");
    await waitFor(() => expect(screen.queryByRole("button", { name: "나중에 — 지은" })).toBeNull());
    fireEvent.click(within(status.closest("[role=status], [role=alert], li, div") as HTMLElement).getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(calls).toEqual(["later", "undo"]));
    expect(await screen.findByRole("button", { name: "나중에 — 지은" })).toBeInTheDocument();
  });

  it("완료 확정 · 아직이에요 · 내가 할 것 체크는 약속을 바꾼다", async () => {
    const patches: unknown[] = [];
    stubApi({
      ...BASE, "GET /today": () => view(),
      "PATCH /promises/PT": (body) => { patches.push(["PT", body]); return TRACK; },
      "PATCH /promises/PM": (body) => { patches.push(["PM", body]); return MINE; },
    });
    renderAt("/");
    fireEvent.click(await screen.findByRole("button", { name: "완료 확정" }));
    await waitFor(() => expect(patches).toEqual([["PT", { status: "done" }]]));
    fireEvent.click(screen.getByRole("button", { name: "아직이에요" }));
    await waitFor(() => expect(patches).toContainEqual(["PT", { status: "doing" }]));
    fireEvent.click(screen.getByRole("checkbox", { name: "지은 · 예산 묻기" }));
    await waitFor(() => expect(patches).toContainEqual(["PM", { status: "done" }]));
  });

  it("팀 한눈에서 줄을 고르면 이번 주를 그 사람 기준으로(?focus=), 모두 보기로 푼다", async () => {
    stubApi({ ...BASE, "GET /today": () => view() });
    renderAt("/");
    fireEvent.click(await screen.findByRole("button", { name: "지은 기준으로 이번 주 보기" }));
    await waitFor(() => expect(where()).toBe("/?focus=01B"));
    expect(screen.getByRole("button", { name: "지은 기준으로 이번 주 보기" })).toHaveAttribute("aria-pressed", "true");
    const care = screen.getByRole("list", { name: "이번 주 챙길 사람" });
    expect(within(care).getAllByRole("link", { name: /^(지은|민수|다인)$/ }).map((a) => a.textContent)).toEqual(["지은"]);
    expect(screen.getByRole("link", { name: "팀원 화면 열기" })).toHaveAttribute("href", "/members/01B");
    expect(screen.queryByRole("img", { name: /11\/30 · J 2/ })).toBeNull(); // 민수 줄은 숨김
    fireEvent.click(screen.getByRole("button", { name: "모두 보기" }));
    await waitFor(() => expect(where()).toBe("/"));
  });

  it("팀 한눈에의 이름 칸 칩·한 줄 요약은 자르지 않고 줄을 바꾸고, 머리 칸·흐름 칩은 글자 중간에서 끊지 않는다(1024 폭, oss-r6)", async () => {
    const chip = (id: string, text: string) => ({ id, axisKey: id, axisLabel: id, text, origin: "ai", editedAt: null, confidence: "medium", evidenceCount: 3, evidence: [], basis: null });
    const LINE = "회의 전에 질문을 정리해 오고, 결정은 근거를 보고 천천히 내리는 편이다";
    stubApi({ ...BASE, "GET /today": () => view(),
      "GET /portraits": () => ({ portraits: [{ memberId: "01B", line: LINE, labels: [chip("a1", "꼼꼼함"), chip("a2", "먼저 묻는 편"), chip("a3", "혼자 정리")] }] }) });
    renderAt("/");
    const team = await screen.findByRole("table", { name: "팀 한눈에" });
    const sentence = await within(team).findByText(LINE);
    const line = sentence.closest("[data-portrait-line]")!;
    expect(line.className).toMatch(/\bflex-wrap\b/);
    expect(line.className).not.toMatch(/\boverflow-hidden\b/);
    expect(sentence.className).not.toMatch(/\btruncate\b/);
    expect(within(line as HTMLElement).getAllByText(/꼼꼼함|먼저 묻는 편|혼자 정리/)).toHaveLength(3);
    // 칸이 좁아져도 머리 칸("신호")과 흐름 칩("준비")은 글자 중간에서 끊기지 않는다.
    expect(within(team).getAllByRole("row")[0].className).toMatch(/\bwhitespace-nowrap\b/);
    for (const cell of within(team).getAllByText("준비")) { expect(cell.className).toMatch(/\bwhitespace-nowrap\b/); }
  });
});

describe("Today in English", () => {
  it("shows the boxes, bundle names, rows and the empty state in English", async () => {
    const en = view({
      candidates: [{ memberId: "01B", memberName: "Jieun", total: 5, bySource: { meeting: 2, slack: 3, rehearsal: 0, check: 0 } }],
      signals: [{ ...SIGNAL, memberName: "Minsu", ruleLabel: "No recent 1:1", title: "It's been a while", basis: ["Last 1:1 2026-10-30"] }],
      more: [], waiting: [], archived: [],
      planned: [{ meetingId: "M1", memberId: "01B", memberName: "Jieun", scheduledAt: "2099-12-02T00:00:00.000Z", createdAt: "2026-11-24T00:00:00.000Z" }],
      quiet: [{ memberId: "01C", memberName: "Dain", text: "", lastCheckAt: "2026-11-04T00:00:00.000Z", days: 23 }],
      coverage: [{ memberId: "01A", memberName: "Minsu", axes: AXES }],
    });
    stubApi({ ...BASE, "GET /today": () => en });
    const first = renderApp("/", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "This week" })).toBeInTheDocument();
    await openMore("More");
    await screen.findByRole("group", { name: bundleName("May need a conversation") });
    const enBundle = (g: HTMLElement) => (g.getAttribute("aria-label") ?? "").replace(/\s*(· \d+ items?|\d*)\s*$/, "");
    const todo = screen.getByRole("region", { name: "To do" });
    expect(within(todo).getAllByRole("group").map((g) => enBundle(g)))
      .toEqual(["May need a conversation", "No recent state check"]);
    expect(within(todo).getByText("Dain · last check 23 days ago")).toBeInTheDocument();
    expect(within(todo).getByRole("button", { name: "Prep 1:1 with Minsu" })).toBeInTheDocument();
    const read = screen.getByRole("region", { name: "To read" });
    expect(within(read).getAllByRole("group").map((g) => enBundle(g)))
      .toEqual(["Upcoming 1:1s", "Practice accuracy", "Look back on my management"]);
    expect(within(read).getByText("Jieun · 12/2 Wed")).toBeInTheDocument();
    expect(await within(read).findByText("12 results recorded")).toBeInTheDocument();
    expect(await within(read).findByText("Nothing to look back on right now")).toBeInTheDocument();
    // 틀(셸)의 건너뛰기 링크 등은 app 영역 — 오늘 화면 본문만 본다.
    expect(`${todo.textContent}${read.textContent}`).not.toMatch(/[가-힣]/);
    first.unmount();

    stubApi({ ...BASE, "GET /week": () => week({ care: [], oneOnOnes: [], tracked: [], mine: [], confirm: [], team: [], heat: { days: DAYS, rows: [] } }),
      "GET /today": () => view({ candidates: [], signals: [], more: [], planned: [], waiting: [], quiet: [], archived: [], coverage: [] }) });
    renderApp("/", { lang: "en" });
    expect(await screen.findByText("No members yet")).toBeInTheDocument();
    for (const add of screen.getAllByRole("link", { name: "Add member" })) { expect(add).toHaveAttribute("href", "/members?new=1"); }
  });

  it("shows the not-found page in English", async () => {
    stubApi(BASE);
    renderApp("/no-such-page", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Page not found" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Go to Today" })).toHaveAttribute("href", "/");
    expect(screen.getByText("Check the address again")).toBeInTheDocument();
    expect(screen.queryByText("Not found")).toBeNull(); // 제목은 한 번만
  });
});
