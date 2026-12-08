import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import { selectListbox } from "@/src/test-utils/select";
import type { Member } from "@/src/shared/api/team";
import type { BundlePlan, Plan, WorkItem } from "@/src/shared/api/work";
import { MEMBER } from "../../members/__tests__/fixtures";
import { draftFrom, paramsFor, runFrom } from "../planParams";

// 줄마다 날짜 칸(DateField: 달력 팝오버 포함)이 있어 렌더가 느리다 — 전체 테스트가 병렬로 돌 때도 넉넉히 기다린다.

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const where = () => screen.getByTestId("where").textContent ?? "";

const MINSU: Member = { ...MEMBER, id: "01A", displayName: "민수" };
const HANEUL: Member = { ...MEMBER, id: "01B", displayName: "하늘" };
const SORA: Member = { ...MEMBER, id: "01C", displayName: "소라", jobFamily: "design" };
const TYPE = { key: "wt_1", label: "백엔드 기능", archived: false };
const HISTORY = { basis: "team", count: 0, lowHistory: true, teamAverage: true, text: "이력 0건(팀 평균으로 시작)" };

function planOf(title: string, stateText?: string): Plan {
  return {
    seed: 42, runs: 2000, start: "2026-12-01",
    task: { workItemId: null, title, typeKey: "wt_1", typeLabel: "백엔드 기능", estimateHours: 12 },
    flowWarnings: [{ memberId: "01A", name: "민수", text: "방해 요인이 많아요(최근 30일 리뷰 대기 14h)" }],
    rows: [
      { memberId: "01A", name: "민수", p50Date: "2026-12-04", p90Date: "2026-12-09", reasons: ["먼저 끝낼 일 2건(18h)", "12/5 휴가"],
        history: { basis: "own_type", count: 2, lowHistory: true, teamAverage: false, text: "이 종류 이력 2건" }, memberView: null, stateLink: "none",
        state: stateText ? { kind: "bad", text: stateText, canTurnOff: true, off: false } : null },
      { memberId: "01B", name: "하늘", p50Date: "2026-12-05", p90Date: "2026-12-12", reasons: ["대기 중인 일 없음"], history: HISTORY, memberView: null, stateLink: "none", state: null },
    ],
    needsCheck: [],
    notice: "이 범위는 배분을 돕는 추정이에요.",
  };
}

const BUNDLE: BundlePlan = {
  seed: 42, runs: 2000, start: "2026-12-01",
  tasks: [
    { index: 0, title: "웹훅", typeKey: "wt_1", typeLabel: "백엔드 기능", estimateHours: 12 },
    { index: 1, title: "환불", typeKey: "wt_1", typeLabel: "백엔드 기능", estimateHours: 8 },
  ],
  options: [
    { label: "A", teamP50Date: "2026-12-08", teamP90Date: "2026-12-12", rows: [
      { memberId: "01A", name: "민수", p50Date: "2026-12-08", p90Date: "2026-12-12", reasons: [], stateLink: "none", state: null,
        tasks: [{ index: 0, title: "웹훅", p50Date: "2026-12-04", p90Date: "2026-12-07", history: HISTORY }, { index: 1, title: "환불", p50Date: "2026-12-08", p90Date: "2026-12-12", history: HISTORY }] },
    ] },
    { label: "B", teamP50Date: "2026-12-04", teamP90Date: "2026-12-09", rows: [
      { memberId: "01A", name: "민수", p50Date: "2026-12-04", p90Date: "2026-12-07", reasons: [], stateLink: "none", state: null,
        tasks: [{ index: 0, title: "웹훅", p50Date: "2026-12-04", p90Date: "2026-12-07", history: HISTORY }] },
      { memberId: "01B", name: "하늘", p50Date: "2026-12-03", p90Date: "2026-12-09", reasons: [], stateLink: "none", state: null,
        tasks: [{ index: 1, title: "환불", p50Date: "2026-12-03", p90Date: "2026-12-09", history: HISTORY }] },
    ] },
  ],
  flowWarnings: [], needsCheck: [],
  notice: "이 범위는 배분을 돕는 추정이에요.",
};

const PLANNED: WorkItem = {
  id: "W7", memberId: "01B", typeKey: "wt_1", title: "알림 설정 화면", estimateHours: 8, estimateBy: "me",
  startedAt: null, finishedAt: null, actualHours: null, status: "planned", createdAt: "2026-11-25T00:00:00.000Z", updatedAt: "2026-11-25T00:00:00.000Z",
  calcExcluded: false, externalRef: null,
};

function routes(extra: Record<string, (body: unknown) => unknown> = {}) {
  return {
    "GET /members": () => ({ members: [MINSU, HANEUL] }),
    "GET /work/types?archived=1": () => ({ types: [TYPE] }),
    "GET /work/items": () => ({ items: [] }),
    ...extra,
  };
}

const ONE = "/work?tab=plan&t0=%EA%B2%B0%EC%A0%9C&k0=wt_1&e0=12&c=01A,01B&start=2026-12-01&seed=42";
const TWO = "/work?tab=plan&t0=%EC%9B%B9%ED%9B%85&k0=wt_1&e0=12&t1=%ED%99%98%EB%B6%88&k1=wt_1&e1=8&c=01A,01B&pa=01A,01A&pb=01A,01B&start=2026-12-01&seed=42";

describe("계획 주소", () => {
  it("keeps the inputs in the address and rebuilds the same requests", () => {
    const params = new URLSearchParams(TWO.split("?")[1]);
    const run = runFrom(params);
    expect(run?.bundle).toEqual({
      tasks: [{ title: "웹훅", typeKey: "wt_1", estimateHours: 12 }, { title: "환불", typeKey: "wt_1", estimateHours: 8 }],
      options: [["01A", "01A"], ["01A", "01B"]], seed: 42, start: "2026-12-01", stateOff: undefined,
    });
    expect(run?.singles).toHaveLength(2);
    expect(run?.singles[1]).toMatchObject({ title: "환불", typeKey: "wt_1", estimateHours: 8, candidates: ["01A", "01B"], seed: 42 });
    const back = paramsFor(draftFrom(params), 42);
    expect(back.t2).toBeNull();
    expect(back.pc).toBeNull();
    expect(back.pb).toBe("01A,01B");
    params.set("pb", "01A,");
    expect(runFrom(params)).toBeNull();
  });

  it("runs one job without options, and keeps a recorded planned item as its id only", () => {
    const one = runFrom(new URLSearchParams("w0=W7&c=01A&seed=7"));
    expect(one?.bundle).toBeNull();
    expect(one?.singles).toEqual([{ workItemId: "W7", candidates: ["01A"], seed: 7, start: undefined, stateOff: undefined }]);
    const back = paramsFor(draftFrom(new URLSearchParams("w0=W7&t1=%ED%99%98%EB%B6%88&k1=wt_1&e1=8&c=01A&pa=01A,01B&pb=01B,01A&seed=7")), 7);
    expect([back.w0, back.t0, back.k0, back.e0, back.w1, back.t1]).toEqual(["W7", null, null, null, null, "환불"]);
  });
});

describe("계획 주소 — 일마다 시작일", () => {
  const LATE = `${TWO.split("?")[1]}&s1=2026-12-10`;

  it("opens an old address (start only) with every job starting that day, and sends the old body", () => {
    const params = new URLSearchParams(TWO.split("?")[1]);
    expect(draftFrom(params).jobs.map((j) => j.start)).toEqual(["2026-12-01", "2026-12-01"]);
    const run = runFrom(params);
    expect(run?.bundle?.tasks.some((t) => "startOn" in t)).toBe(false);
    expect(run?.singles.some((s) => "startOn" in s)).toBe(false);
    expect(run?.bundle?.start).toBe("2026-12-01");
  });

  it("sends each job's own start only when it is later than the first day, in the bundle and in each single run", () => {
    const run = runFrom(new URLSearchParams(LATE));
    expect(run?.bundle?.start).toBe("2026-12-01");
    expect(run?.bundle?.tasks).toEqual([
      { title: "웹훅", typeKey: "wt_1", estimateHours: 12 },
      { title: "환불", typeKey: "wt_1", estimateHours: 8, startOn: "2026-12-10" },
    ]);
    expect(run?.singles[0]).not.toHaveProperty("startOn");
    expect(run?.singles[1]).toMatchObject({ title: "환불", start: "2026-12-01", startOn: "2026-12-10" });
    const recorded = runFrom(new URLSearchParams("w0=W7&c=01A&seed=7&start=2026-12-01&s0=2026-12-03"));
    expect(recorded?.singles).toEqual([{ workItemId: "W7", candidates: ["01A"], seed: 7, start: "2026-12-01", startOn: "2026-12-03", stateOff: undefined }]);
  });

  it("round-trips: the same inputs give the same address, with start = earliest and s{i} only for later jobs", () => {
    const params = new URLSearchParams(LATE);
    const back = paramsFor(draftFrom(params), 42);
    expect([back.start, back.s0, back.s1, back.s2]).toEqual(["2026-12-01", null, "2026-12-10", null]);
    const again = new URLSearchParams(Object.entries(back).filter((e): e is [string, string] => e[1] !== null));
    expect(runFrom(again)).toEqual(runFrom(params));
    // 첫 줄이 더 늦은 날이면 start 는 가장 이른 줄의 날
    const d = draftFrom(params);
    d.jobs[0].start = "2026-12-20";
    d.start = "";
    const moved = paramsFor(d, 42);
    expect([moved.start, moved.s0, moved.s1]).toEqual(["2026-12-10", "2026-12-20", null]);
  });
});

describe("계획 탭", () => {
  it("shows the person ranges by name with reasons, warnings first, no multiplier and no 안 비교 for one job", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /work/simulate": (b) => { sent = b; return planOf("결제"); } }));
    renderAt(ONE);
    // 이 파일에서 앱 전체를 처음 그리는 테스트라 처음 한 번 드는 비용(모듈·키트 초기화)을 이 대기가 떠안는다 — 부하가 걸리면 1초를 넘는다.
    const list = await screen.findByRole("list", { name: "결제 사람별 범위" }, { timeout: 5000 });
    const rows = within(list).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("민수 · 50% 12/4까지 · 90% 12/9까지");
    expect(rows[0]).toHaveTextContent("먼저 끝낼 일 2건(18h) · 12/5 휴가 · 이 종류 이력 2건");
    expect(rows[1]).toHaveTextContent("하늘 · 50% 12/5까지 · 90% 12/12까지");
    expect(rows[1]).toHaveTextContent("이력 0건(팀 평균으로 시작)");
    expect(list.textContent).not.toMatch(/\d(\.\d)?배/);
    expect(screen.getByText("평가·순위에 쓰지 않는 추정이에요")).toBeInTheDocument();
    expect(screen.getByText(/민수 · 방해 요인이 많아요/)).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "안 비교" })).toBeNull();
    expect(sent).toEqual({ candidates: ["01A", "01B"], seed: 42, start: "2026-12-01", title: "결제", typeKey: "wt_1", estimateHours: 12 });
  });

  it("turns off the state link for one person from the row, keeping the seed", async () => {
    const calls: unknown[] = [];
    stubApi(routes({ "POST /work/simulate": (b) => { calls.push(b); return planOf("결제", "최근 상태 체크로 범위를 넓혔어요"); } }));
    renderAt(ONE);
    fireEvent.click(await screen.findByRole("button", { name: "이번엔 끄기" }));
    await waitFor(() => expect(where()).toContain("off=01A"));
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1]).toMatchObject({ seed: 42, stateOff: ["01A"] });
  });

  it("puts the inputs and a fresh seed into the address when 범위 보기 is pressed", async () => {
    stubApi(routes({ "POST /work/simulate": () => planOf("검색 버그") }));
    renderAt("/work");
    fireEvent.change(await screen.findByLabelText("일"), { target: { value: "검색 버그" } });
    fireEvent.change(screen.getByLabelText(/^추정/), { target: { value: "6" } });
    fireEvent.click(screen.getByRole("button", { name: "범위 보기" }));
    await waitFor(() => expect(where()).toMatch(/seed=\d+/));
    const params = new URLSearchParams(where().split("?")[1]);
    expect([params.get("t0"), params.get("k0"), params.get("e0"), params.get("c")]).toEqual(["검색 버그", "wt_1", "6", "01A,01B"]);
  });

  it("offers dev members only as candidates", async () => {
    stubApi(routes({ "GET /members": () => ({ members: [MINSU, HANEUL, SORA] }) }));
    renderAt("/work");
    const group = await screen.findByRole("group", { name: "맡을 수 있는 사람" });
    expect(within(group).getAllByRole("checkbox").map((c) => c.closest("label")?.textContent)).toEqual(["민수", "하늘"]);
  });

  it("picks a recorded planned item instead of typing a new one", async () => {
    stubApi(routes({ "GET /work/items": () => ({ items: [PLANNED] }) }));
    renderAt("/work");
    const select = await screen.findByRole("combobox", { name: "1. 기록된 일" });
    fireEvent.click(select);
    fireEvent.click(within(selectListbox(select)).getByRole("option", { name: /알림 설정 화면/ }));
    await waitFor(() => expect(screen.queryByLabelText("일")).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "범위 보기" }));
    await waitFor(() => expect(where()).toContain("w0=W7"));
  });

  it("fixes the result for the member the user picks, with the same seed", async () => {
    let fixed: unknown;
    stubApi(routes({
      "POST /work/simulate": () => planOf("결제"),
      "POST /work/fix": (b) => { fixed = b; return { plan: planOf("결제"), workItem: PLANNED, forecast: { id: "F1" } }; },
    }));
    renderAt(ONE);
    fireEvent.click(await screen.findByRole("button", { name: "결과 고정" }));
    const dialog = await screen.findByRole("dialog", { name: "누구에게 맡길까요?" });
    const confirm = within(dialog).getByRole("button", { name: "결과 고정" });
    expect(confirm).toBeDisabled();
    fireEvent.click(within(dialog).getByLabelText("하늘"));
    fireEvent.click(confirm);
    await waitFor(() => expect(where()).toContain("fixed=01B"));
    expect(where()).not.toContain("fix=1");
    expect(fixed).toMatchObject({ seed: 42, assigneeId: "01B", candidates: ["01A", "01B"] });
    expect(await screen.findByText("결과를 고정했어요 · 하늘")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "결과 고정" })).toBeNull();
  });
});

describe("계획 탭 — 일을 둘 이상 넣으면 안 비교", () => {
  it("adds a job with 일 더하기 and asks who takes each job in each option before running", async () => {
    stubApi(routes());
    renderAt("/work");
    fireEvent.click(await screen.findByRole("button", { name: "일 더하기" }));
    expect(screen.getAllByRole("listitem", { name: /번째 일/ })).toHaveLength(2);
    fireEvent.change(screen.getAllByLabelText("일")[0], { target: { value: "웹훅" } });
    fireEvent.change(screen.getAllByLabelText("일")[1], { target: { value: "환불" } });
    fireEvent.change(screen.getAllByLabelText(/^추정/)[0], { target: { value: "12" } });
    fireEvent.change(screen.getAllByLabelText(/^추정/)[1], { target: { value: "8" } });
    fireEvent.click(screen.getByRole("button", { name: "범위 보기" }));
    expect(await screen.findByText("안마다 일을 맡을 사람을 모두 골라 주세요")).toBeInTheDocument();
    expect(where()).toBe("/work");
  });

  it("shows 안 비교 with the team end dates in the order made, and fixes the option the user picks", async () => {
    let fixed: unknown;
    stubApi(routes({
      "POST /work/simulate": (b) => planOf((b as { title: string }).title),
      "POST /work/bundle/simulate": () => BUNDLE,
      "POST /work/bundle/fix": (b) => { fixed = b; return { plan: BUNDLE, option: "B", workItems: [], forecasts: [] }; },
    }));
    renderAt(TWO);
    const compare = await screen.findByRole("list", { name: "안 비교" });
    const rows = within(compare).getAllByRole("listitem");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("안 A · 민수: 웹훅, 환불");
    expect(rows[0]).toHaveTextContent("모두 끝나는 날 50% 12/8 · 90% 12/12");
    expect(rows[1]).toHaveTextContent("안 B · 민수: 웹훅 · 하늘: 환불");
    expect(rows[1]).toHaveTextContent("모두 끝나는 날 50% 12/4 · 90% 12/9");
    expect(screen.getByRole("list", { name: "웹훅 사람별 범위" })).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "환불 사람별 범위" })).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/추천|순위 \d|점수|가장 빠른/);
    fireEvent.click(screen.getByRole("button", { name: "결과 고정" }));
    const dialog = await screen.findByRole("dialog", { name: "어느 안으로 고정할까요?" });
    expect(within(dialog).getByRole("button", { name: "결과 고정" })).toBeDisabled();
    fireEvent.click(within(dialog).getByRole("radio", { name: /안 B/ }));
    fireEvent.click(within(dialog).getByRole("button", { name: "결과 고정" }));
    await waitFor(() => expect(where()).toContain("fixed=B"));
    expect(fixed).toMatchObject({ option: "B", seed: 42, options: [["01A", "01A"], ["01A", "01B"]] });
    expect(await screen.findByText("결과를 고정했어요 · 안 B")).toBeInTheDocument();
  });
});

describe("계획 탭 — 행마다 시작", () => {
  it("has a start field in every row (default = today for the first row, the first row's day for added rows) and writes the later ones to the address", async () => {
    stubApi(routes());
    renderAt("/work");
    const first = await screen.findByRole("button", { name: /1\. 시작/ });
    expect(first).toHaveTextContent(/\d{4}년 \d{1,2}월 \d{1,2}일/);
    fireEvent.click(await screen.findByRole("button", { name: "일 더하기" }));
    const second = screen.getByRole("button", { name: /2\. 시작/ });
    expect(second.textContent).toBe(first.textContent);
    expect(screen.getAllByRole("listitem", { name: /번째 일/ })).toHaveLength(2);
  });

  it("shows each row's own start from the address and asks the server with it", async () => {
    const sent: unknown[] = [];
    stubApi(routes({
      "POST /work/simulate": (b) => { sent.push(b); return planOf((b as { title: string }).title); },
      "POST /work/bundle/simulate": (b) => { sent.push(b); return BUNDLE; },
    }));
    renderAt(`${TWO}&s1=2026-12-10`);
    await screen.findByRole("list", { name: "안 비교" });
    expect(screen.getByRole("button", { name: /1\. 시작/ })).toHaveTextContent("2026년 12월 1일");
    expect(screen.getByRole("button", { name: /2\. 시작/ })).toHaveTextContent("2026년 12월 10일");
    expect(sent).toContainEqual(expect.objectContaining({ options: [["01A", "01A"], ["01A", "01B"]], start: "2026-12-01",
      tasks: [{ title: "웹훅", typeKey: "wt_1", estimateHours: 12 }, { title: "환불", typeKey: "wt_1", estimateHours: 8, startOn: "2026-12-10" }] }));
    expect(sent).toContainEqual(expect.objectContaining({ title: "환불", start: "2026-12-01", startOn: "2026-12-10" }));
    expect(sent).toContainEqual(expect.objectContaining({ title: "웹훅", start: "2026-12-01" }));
  });

  it("keeps the old single address working: one job, only start", async () => {
    stubApi(routes({ "POST /work/simulate": () => planOf("결제") }));
    renderAt(ONE);
    await screen.findByRole("list", { name: "결제 사람별 범위" });
    expect(screen.getByRole("button", { name: /1\. 시작/ })).toHaveTextContent("2026년 12월 1일");
  });

  it("picks a day in a row and puts it into the address when 범위 보기 is pressed", async () => {
    stubApi(routes({ "POST /work/simulate": () => planOf("a") }));
    renderAt("/work?tab=plan&t0=a&k0=wt_1&e0=6&s0=2026-12-01&t1=b&k1=wt_1&e1=4&s1=2026-12-03&c=01A,01B&pa=01A,01A&pb=01A,01B");
    fireEvent.click(await screen.findByRole("button", { name: /2\. 시작/ }));
    fireEvent.click(await screen.findByRole("button", { name: /^2026년 12월 17일/ }));
    await waitFor(() => expect(screen.getByRole("button", { name: /2\. 시작/ })).toHaveTextContent("2026년 12월 17일"));
    expect(screen.getByRole("button", { name: /1\. 시작/ })).toHaveTextContent("2026년 12월 1일");
    fireEvent.click(screen.getByRole("button", { name: "범위 보기" }));
    await waitFor(() => expect(where()).toMatch(/seed=\d+/));
    const params = new URLSearchParams(where().split("?")[1]);
    expect([params.get("start"), params.get("s0"), params.get("s1")]).toEqual(["2026-12-01", null, "2026-12-17"]);
  });
});
