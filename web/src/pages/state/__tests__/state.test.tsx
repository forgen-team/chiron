import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { AppProviders } from "@/src/app/App";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Comparison, Intervention, MemberState, StateCheck, Timeline } from "@/src/shared/api/state";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";
import { StateCandidateList } from "../StateCandidateList";
import { StateChart } from "../StateChart";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const AXES = (["st_stress", "st_motivation", "st_energy", "st_engagement"] as const).map((key, i) => ({
  key, label: ["스트레스(버거움)", "동기(의욕)", "에너지", "몰입"][i], description: "", scaleLow: null, scaleHigh: null,
  badDirection: key === "st_stress" ? "high" as const : "low" as const, current: null,
}));

function check(id: string, over: Partial<StateCheck> = {}): StateCheck {
  return {
    id, memberId: "01M", axisKey: "st_stress", observedAt: "2026-11-24T00:00:00.000Z", level: 4, basisNote: "장애 당번 겹침", basisMode: "said",
    sourceKind: "observation", sourceId: null, candidateId: null, supersedesId: null, overrideReason: null, excludedAt: null, excludeReason: null,
    createdAt: "2026-11-24T00:00:00.000Z", ...over,
  };
}

function memberState(over: Partial<MemberState> = {}): MemberState {
  return { axes: AXES, checks: [], candidates: [], recencyDays: 21, ...over };
}

const TIMELINE: Timeline = {
  from: "2026-10-01T00:00:00.000Z", to: "2026-11-26T00:00:00.000Z", notice: "확정한 체크만 이어요.",
  series: [
    { axis: "st_stress", label: "스트레스", trendLine: true, unknown: [],
      segments: [{ points: [{ checkId: "a", at: "2026-11-10T00:00:00.000Z", level: 3 }, { checkId: "b", at: "2026-11-14T00:00:00.000Z", level: 5 }],
        ewma: [{ at: "2026-11-10T00:00:00.000Z", value: 3 }, { at: "2026-11-14T00:00:00.000Z", value: 3.36 }] }] },
    { axis: "st_motivation", label: "동기", trendLine: false, unknown: [], segments: [] },
    { axis: "st_energy", label: "에너지", trendLine: false, unknown: [{ checkId: "u", at: "2026-11-20T00:00:00.000Z", level: 0 }], segments: [] },
    { axis: "st_engagement", label: "몰입", trendLine: false, unknown: [], segments: [] },
  ],
  turns: [{ axis: "st_stress", at: "2026-11-14T00:00:00.000Z", kind: "step", text: "스트레스 3→5 (체크 간 2단계↑, 4일 간격)",
    linked: [{ kind: "interruption", id: "i1", from: "2026-11-10T00:00:00.000Z", to: "2026-11-11T00:00:00.000Z", text: "장애 대응 14h" }] }],
  events: [{ kind: "intervention", id: "a1", from: "2026-11-12T00:00:00.000Z", to: "2026-11-26T00:00:00.000Z", text: "조치 「리뷰 당번 빼기」" }],
};

const base = {
  "GET /members/01M": () => MEMBER, "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }), "GET /members/01M/meetings": () => ({ meetings: [] }),
  "GET /today": () => ({ signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] }),
};
const stateTab = (over: Partial<MemberState> = {}, weeks = 8) => ({
  ...base, "GET /members/01M/state": () => memberState(over), [`GET /members/01M/state/timeline?weeks=${weeks}`]: () => TIMELINE,
  "GET /members/01M/interventions": () => ({ interventions: [IV] }),
});
const where = () => screen.getByTestId("where").textContent;

/** 조치·타임라인 화면에 인과·효과 문구가 없다(Go statetrack.ForbiddenWords 와 같은 목록). */
const FORBIDDEN = ["효과", "개선", "악화", "덕분", "때문에 나아", "때문에 좋아", "때문에 나빠", "나아졌", "좋아졌", "나빠졌", "원인", "결과적으로", "성공", "실패", "평균", "점수", "순위"];

const IV: Intervention = {
  id: "a1", memberId: "01M", kind: "reduce_load", summary: "리뷰 당번 빼기", reason: "장애 대응이 겹쳐 지쳐 보임", startedOn: "2026-11-12T00:00:00.000Z",
  endedOn: null, reflection: null, createdAt: "", updatedAt: "",
};

const CMP: Comparison = {
  windows: { before: 14, after: 14, later: 28 },
  periods: [{ label: "조치 전 14일", from: "", to: "" }, { label: "조치 뒤 14일", from: "", to: "" }, { label: "조치 뒤 15~28일", from: "", to: "" }],
  rows: [{ axis: "st_energy", label: "에너지", cells: [{ values: [3, 2], unknown: 0, count: 2 }, { values: [3, 3], unknown: 0, count: 2 }, { values: [], unknown: 0, count: 0 }] }],
  shortAxes: ["스트레스", "동기", "몰입"], shortText: "체크가 조치 전·뒤 각각 2건 이상일 때만 나란히 보여요. 기록이 부족해요 → 다음 면담에 상태 체크 넣기",
  otherEvents: [{ kind: "intervention", id: "a2", from: "2026-11-21T00:00:00.000Z", to: "", text: "조치 「칭찬(공개)」" }],
  notice: "시점이 이어질 뿐이에요. 이 조치 때문에 바뀌었다고 볼 수는 없어요(다른 일도 같이 있었어요).",
};

describe("상태 탭 /members/:id?tab=state", () => {
  it("shows the four current values with the last check day and opens the record sheet kinds", async () => {
    const axes = AXES.map((a) => a.key === "st_energy"
      ? { ...a, current: { checkId: "x", level: 2, observedAt: "2026-11-20T00:00:00.000Z", basisNote: "n", basisMode: "did" as const, ageDays: 6, stale: false } }
      : a.key === "st_stress" ? { ...a, current: { checkId: "y", level: null, observedAt: "2026-11-10T00:00:00.000Z", basisNote: "n", basisMode: "said" as const, ageDays: 16, stale: false } } : a);
    stubApi(stateTab({ axes }));
    renderAt("/members/01M?tab=state");
    const now = await screen.findByLabelText("지금 상태");
    expect(now).toHaveTextContent("스트레스모름동기—에너지2몰입—");
    expect(screen.getByText(/^11\/20 체크 · /)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "상태 체크" })).toHaveAttribute("href", "/members/01M?tab=state&record=state");
    expect(screen.getByRole("link", { name: "조치 기록" })).toHaveAttribute("href", "/members/01M?tab=state&record=action");
    const actions = await screen.findByRole("list", { name: "조치 목록" });
    expect(within(actions).getByRole("link")).toHaveAttribute("href", "/members/01M/actions/a1");
    expect(within(actions).getByRole("link")).toHaveTextContent("리뷰 당번 빼기일 줄이기 · 11/12~");
    expect(screen.queryByRole("article", { name: /후보/ })).toBeNull();
  });

  it("draws the chart at its real pixel width with no text under 12px (not scaled down to 5~7px on a phone)", async () => {
    const { container } = render(<StateChart timeline={TIMELINE} axes={["st_stress", "st_energy"]} showActions showEvents />);
    const svg = container.querySelector("svg") as SVGSVGElement;
    // viewBox 폭 = 그림 폭이라 글자가 줄어들지 않는다. jsdom 은 폭을 못 재서 기본 720.
    expect(svg.getAttribute("width")).toBe("720");
    expect(svg.getAttribute("viewBox")?.startsWith("0 0 720 ")).toBe(true);
    expect(svg.className.baseVal).not.toMatch(/(^|\s)w-full/);
    const small = [...svg.querySelectorAll("text")].filter((t) => /text-\[\d+px\]/.test(t.getAttribute("class") ?? ""));
    expect(small).toHaveLength(0);
  });

  it("shows the notice under 흐름 as a single description line", async () => {
    stubApi(stateTab());
    renderAt("/members/01M?tab=state");
    expect(await screen.findByText("확정한 체크만 이어요.")).toBeInTheDocument();
  });

  it("draws the flow for the picked period (4·8·12주, replace) with turning points", async () => {
    let asked12 = false;
    stubApi({ ...stateTab(), "GET /members/01M/state/timeline?weeks=12": () => { asked12 = true; return TIMELINE; } });
    renderAt("/members/01M?tab=state");
    const chart = await screen.findByRole("img", { name: "상태 타임라인 그래프" });
    expect(chart.querySelectorAll("circle")).toHaveLength(2);
    expect(screen.getByRole("list", { name: "변곡점" })).toHaveTextContent("11/14 스트레스 3→5");
    expect(screen.getByRole("list", { name: "변곡점" })).toHaveTextContent("앞뒤 7일: 11/10 장애 대응 14h");
    fireEvent.click(screen.getByRole("checkbox", { name: "12주" }));
    await waitFor(() => expect(where()).toBe("/members/01M?tab=state&weeks=12"));
    await waitFor(() => expect(asked12).toBe(true));
  });

  it("fixes a check with a reason and excludes another from the row ⋯", async () => {
    let fixed: unknown;
    let excluded: unknown;
    stubApi({ ...stateTab({ checks: [check("b"), check("a", { observedAt: "2026-11-10T00:00:00.000Z", level: 3 })] }),
      "POST /state-checks/b/override": (body) => { fixed = body; return check("b2", { supersedesId: "b" }); },
      "PATCH /state-checks/a": (body) => { excluded = body; return check("a", { excludedAt: "x" }); } });
    renderAt("/members/01M?tab=state");
    const history = await screen.findByRole("list", { name: "체크 기록" });
    const [first, second] = within(history).getAllByRole("listitem");
    fireEvent.click(within(first).getByRole("button", { name: "11월 24일 체크 더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "11월 24일 체크 더 보기" })).getByRole("menuitem", { name: "고치기" }));
    fireEvent.click(await within(first).findByLabelText("3"));
    const save = within(first).getByRole("button", { name: "고친 값 저장" });
    expect(save).toBeDisabled();
    fireEvent.change(within(first).getByLabelText(/^고치는 사유/), { target: { value: "본인이 정정" } });
    fireEvent.click(save);
    await waitFor(() => expect(fixed).toEqual({ level: 3, basisNote: "장애 당번 겹침", basisMode: "said", reason: "본인이 정정" }));
    fireEvent.click(within(second).getByRole("button", { name: "11월 10일 체크 더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "11월 10일 체크 더 보기" })).getByRole("menuitem", { name: "제외" }));
    fireEvent.change(await within(second).findByLabelText(/^제외 사유/), { target: { value: "다른 팀원과 헷갈림" } });
    fireEvent.click(within(second).getByRole("button", { name: "제외" }));
    await waitFor(() => expect(excluded).toEqual({ excluded: true, reason: "다른 팀원과 헷갈림" }));
  });
});

describe("state candidates (면담 후보 확인·근거 후보 화면이 쓰는 부품)", () => {
  it("approves only after the user picks a level", async () => {
    let confirmed: unknown;
    const cand = { id: "s1", axisKey: "st_energy", quote: "잠을 못 잤다고 함", quoteKind: "self_report" as const, statedLevel: null, state: "pending" as const };
    stubApi({ "POST /state-candidates/s1/confirm": (b) => { confirmed = b; return check("c9"); } });
    render(<AppProviders><StateCandidateList memberId="01M" candidates={[cand]} /></AppProviders>);
    const card = await screen.findByRole("article", { name: "에너지 후보" });
    const approve = within(card).getByRole("button", { name: "승인" });
    expect(approve).toBeDisabled();
    fireEvent.click(within(card).getByLabelText("에너지 2"));
    fireEvent.click(approve);
    await waitFor(() => expect(confirmed).toEqual({ level: 2, basisNote: "잠을 못 잤다고 함", basisMode: "said" }));
  });

  it("승인은 모름도 고를 수 있고 level null 로 보낸다", async () => {
    let confirmed: unknown;
    const cand = { id: "s1", axisKey: "st_energy", quote: "잠을 못 잤다고 함", quoteKind: "self_report" as const, statedLevel: null, state: "pending" as const };
    stubApi({ "POST /state-candidates/s1/confirm": (b) => { confirmed = b; return check("c9"); } });
    render(<AppProviders><StateCandidateList memberId="01M" candidates={[cand]} /></AppProviders>);
    const card = await screen.findByRole("article", { name: "에너지 후보" });
    fireEvent.click(within(card).getByLabelText("에너지 모름"));
    fireEvent.click(within(card).getByRole("button", { name: "승인" }));
    await waitFor(() => expect(confirmed).toEqual({ level: null, basisNote: "잠을 못 잤다고 함", basisMode: "said" }));
  });

  it("판단한 후보는 확인한 목록에 상태 글자 + 되돌리기로 남고, 누르면 되돌리기를 부른 뒤 목록을 갱신한다", async () => {
    let undone = 0;
    const onDecided = vi.fn();
    const cands = [
      { id: "s1", axisKey: "st_energy", quote: "잠을 못 잤다고 함", quoteKind: "self_report" as const, statedLevel: null, state: "confirmed" as const },
      { id: "s2", axisKey: "st_stress", quote: "마감이 몰렸다고 함", quoteKind: "self_report" as const, statedLevel: null, state: "discarded" as const },
    ];
    stubApi({ "POST /state-candidates/s1/undo": () => { undone += 1; return { ...cands[0], state: "pending" }; } });
    render(<AppProviders><StateCandidateList memberId="01M" candidates={cands} onDecided={onDecided} /></AppProviders>);
    const confirmed = await screen.findByRole("article", { name: "에너지 후보" });
    expect(within(confirmed).getByText("승인했어요")).toBeInTheDocument();
    expect(within(screen.getByRole("article", { name: "스트레스 후보" })).getByText("버렸어요")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "승인" })).toBeNull();
    fireEvent.click(within(confirmed).getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(onDecided).toHaveBeenCalledTimes(1));
    expect(undone).toBe(1);
  });
});

describe("조치 /members/:id/actions/:aid", () => {
  const detail = (iv: Intervention = IV) => ({ ...base, "GET /interventions/a1?before=14&after=14&later=28": () => ({ intervention: iv, comparison: CMP }) });

  it("shows the meta line, the before/after table with the fixed line, other events — no causal words", async () => {
    stubApi(detail());
    const { container } = renderAt("/members/01M/actions/a1");
    expect(await screen.findByText("일 줄이기 · 11/12~ · 이유: 장애 대응이 겹쳐 지쳐 보임")).toBeInTheDocument();
    const table = screen.getByRole("table", { name: "전후 상태 체크" });
    expect(within(table).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["상태", "조치 전 14일", "조치 뒤 14일", "조치 뒤 15~28일"]);
    expect(within(table).getAllByRole("row")[1]).toHaveTextContent("에너지3, 23, 3기록 없음");
    expect(screen.getByText("시점이 이어질 뿐, 이 조치 때문에 바뀌었다고 볼 수는 없어요")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "같은 기간 다른 일" })).toHaveTextContent("11/21 · 조치 「칭찬(공개)」");
    const text = container.textContent ?? "";
    expect(FORBIDDEN.filter((w) => text.includes(w))).toEqual([]);
  });

  it("records the reflection", async () => {
    let patched: unknown;
    stubApi({ ...detail(), "PATCH /interventions/a1": (b) => { patched = b; return { ...IV, reflection: "숨 돌렸다고 함" }; } });
    renderAt("/members/01M/actions/a1");
    fireEvent.change(await screen.findByRole("textbox", { name: "내 메모" }), { target: { value: "숨 돌렸다고 함" } });
    fireEvent.click(screen.getByRole("button", { name: "메모 저장" }));
    await waitFor(() => expect(patched).toEqual({ reflection: "숨 돌렸다고 함" }));
  });

  it("marks it ended at once with undo, and hides 끝남 표시 once ended", async () => {
    let iv = IV;
    const sent: unknown[] = [];
    stubApi({ ...detail(), "GET /interventions/a1?before=14&after=14&later=28": () => ({ intervention: iv, comparison: CMP }),
      "PATCH /interventions/a1": (b) => { sent.push(b); const e = (b as { endedOn: string }).endedOn; iv = { ...iv, endedOn: e ? `${e}T00:00:00.000Z` : null }; return iv; } });
    renderAt("/members/01M/actions/a1");
    fireEvent.click(await screen.findByRole("button", { name: "끝남 표시" }));
    expect(await screen.findByText("조치를 끝남으로 표시했어요")).toBeInTheDocument();
    expect(await screen.findByText("끝남")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("button", { name: "끝남 표시" })).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(sent.at(-1)).toEqual({ endedOn: "" }));
  });

  it("deletes after a danger confirm and goes back to the state tab", async () => {
    let deleted = false;
    stubApi({ ...stateTab(), ...detail(), "DELETE /interventions/a1": () => { deleted = true; return undefined; } });
    renderAt("/members/01M/actions/a1");
    await screen.findByRole("table", { name: "전후 상태 체크" });
    fireEvent.click(await screen.findByRole("button", { name: "더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "더 보기" })).getByRole("menuitem", { name: "조치 삭제" }));
    const dialog = await screen.findByRole("alertdialog", { name: "'리뷰 당번 빼기' 조치 삭제" });
    fireEvent.click(within(dialog).getByRole("button", { name: "삭제" }));
    await waitFor(() => expect(where()).toBe("/members/01M?tab=state"));
    expect(deleted).toBe(true);
    expect(await screen.findByText("조치를 삭제했어요")).toBeInTheDocument();
  });
});

describe("allocation state link (S6.5-4)", () => {
  const row = {
    memberId: "01A", name: "민수", p50Date: "2026-12-04", p90Date: "2026-12-11", reasons: ["대기 중인 일 없음"],
    history: { basis: "own_type", count: 3, lowHistory: true, teamAverage: false, text: "이 종류 이력 3건" }, memberView: null,
    stateLink: "widened", state: { kind: "bad" as const, text: "⚠ 상태 체크 11/24 스트레스 4/5 — 범위를 넓혔어요(가운데 날짜는 그대로)", canTurnOff: true, off: false },
  };
  const plan = {
    seed: 42, runs: 2000, start: "2026-12-01", task: { workItemId: null, title: "결제", typeKey: "wt_1", typeLabel: "백엔드 기능", estimateHours: 12 },
    flowWarnings: [], rows: [row], needsCheck: [], notice: "이 범위는 배분을 돕는 추정이에요.",
  };

  it("shows the state line and turns the link off for this run only", async () => {
    const bodies: unknown[] = [];
    stubApi({ "GET /members": () => ({ members: [{ ...MEMBER, id: "01A", displayName: "민수" }] }), "GET /work/types?archived=1": () => ({ types: [{ key: "wt_1", label: "백엔드 기능", archived: false }] }),
      "GET /work/items": () => ({ items: [] }), "POST /work/simulate": (b) => { bodies.push(b); return plan; } });
    renderAt(`/work?tab=plan&t0=${encodeURIComponent("결제")}&k0=wt_1&e0=12&c=01A&seed=42`);
    expect(await screen.findByText(/스트레스 4\/5 — 범위를 넓혔어요/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "이번엔 끄기" }));
    await waitFor(() => expect(screen.getByTestId("where").textContent).toContain("off=01A"));
    await waitFor(() => expect(bodies.at(-1)).toMatchObject({ seed: 42, stateOff: ["01A"] }));
  });
});
