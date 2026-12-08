import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { titleFor } from "@/src/app/titles";
import { pageActionsFor } from "@/src/app/pageActions";
import type { ReflectView } from "@/src/shared/api/reflect";
import type { TodayView } from "@/src/shared/api/signals";
import { stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";

function Where() {
  const { pathname, search } = useLocation();
  return <span data-testid="where">{pathname + search}</span>;
}
const where = () => screen.getByTestId("where").textContent;
const renderAt = (path: string) => renderApp(path, { extra: <Where /> });

const REFLECT: ReflectView = {
  meetings: [
    { memberId: "01A", memberName: "민수", lastMeetingAt: null, since: "2026-08-17", days: 100, cadenceDays: 14, factor: 1.5 },
    { memberId: "01C", memberName: "다인", lastMeetingAt: "2026-10-26", since: "2026-10-26", days: 30, cadenceDays: 14, factor: 1.5 },
  ],
  polarity: [{ memberId: "01B", memberName: "지은", axisKey: "blocked", axisLabel: "막혔을 때 행동", strength: 4, caution: 0 }],
  polarityHeld: [{ memberId: "01B", memberName: "지은", axisKey: "intake", axisLabel: "일 받는 방식", strength: 0, caution: 2 }],
  hypotheses: [{ hypothesisId: "H1", memberId: "01B", memberName: "지은", axisKey: "blocked", axisLabel: "막혔을 때 행동",
    statement: "막히면 먼저 묻는다", lastSupportAt: "2026-07-28T00:00:00.000Z", days: 120 }],
  unrecorded: [{ meetingId: "M0", memberId: "01C", memberName: "다인", scheduledAt: "2026-11-20T00:00:00.000Z", createdAt: "2026-11-10T00:00:00.000Z" }],
  criteria: { polarityMinEvidence: 4, hypothesisDays: 90 },
};

const EMPTY_TODAY: TodayView = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [{ memberId: "01A", memberName: "민수", axes: [] }], candidates: [], waiting: [] };
const ACCURACY = { overall: { n: 0, early: true, myHit: null, agentTop: null, coverage: null, chance: null, trend: null }, members: [], minSample: 10 };
const BASE = { "GET /rehearsals/accuracy": () => ACCURACY, "GET /principles": () => ({ ackAt: "2026-11-01T00:00:00.000Z" }), "GET /today": () => EMPTY_TODAY };

afterEach(() => { vi.unstubAllGlobals(); window.localStorage.clear(); });

/** 옛 오늘 화면(읽을 것)은 이번 주 맨 아래 접힌 '더 보기' 안에 있다. */
const openMore = async () => { fireEvent.click(await screen.findByRole("button", { name: "더 보기" })); };

describe("오늘 › 읽을 것 › 내 관리 돌아보기 요약 한 줄", () => {
  it("머리 '내 관리 돌아보기 · n가지' + 자세히 → /reflect, 줄은 종류별 개수(판단 보류는 세지 않음)", async () => {
    stubApi({ ...BASE, "GET /reflect": () => REFLECT });
    renderAt("/");
    await openMore();
    const group = await screen.findByRole("group", { name: "내 관리 돌아보기 · 5가지" });
    expect(within(group).getByRole("link", { name: "내 관리 돌아보기 · 5가지 자세히" })).toHaveAttribute("href", "/reflect");
    const row = within(group).getByRole("link", { name: /오래 못 한 면담 2 · 치우친 근거 1 · 다시 볼 가설 1 · 기록 안 한 면담 1/ });
    expect(row).toHaveAttribute("href", "/reflect");
  });

  it("없으면 '지금 돌아볼 것이 없어요', 실패는 이 묶음 자리에서만", async () => {
    stubApi({ ...BASE, "GET /reflect": () => ({ ...REFLECT, meetings: [], polarity: [], hypotheses: [], unrecorded: [] }) });
    const first = renderAt("/");
    await openMore();
    const group = await screen.findByRole("group", { name: "내 관리 돌아보기 · 0가지" });
    expect(within(group).getByRole("link", { name: /지금 돌아볼 것이 없어요/ })).toHaveAttribute("href", "/reflect");
    first.unmount();

    stubApi(BASE);
    renderAt("/");
    await openMore();
    expect(await screen.findByText("내 관리 돌아보기를 불러오지 못했어요")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "처리할 것" })).toBeInTheDocument();
  });
});

describe("내 관리 돌아보기(/reflect)", () => {
  it("섹션 밖 화면: 제목·페이지 동작(설정만) — 네 묶음과 판단 보류를 서버 순서대로, 점수·순위 없음", async () => {
    stubApi({ ...BASE, "GET /reflect": () => REFLECT });
    renderAt("/reflect");
    await screen.findByRole("list", { name: "면담을 오래 못 한 사람" });
    expect(titleFor("/reflect")).toBe("내 관리 돌아보기");
    expect(pageActionsFor("/reflect")).toEqual([]);
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent))
      .toEqual(["면담을 오래 못 한 사람 2", "근거가 한쪽으로 치우친 성향 1", "다시 볼 가설 1", "기록 안 한 면담 1", "판단 보류 1"]);
    const meetings = within(screen.getByRole("list", { name: "면담을 오래 못 한 사람" })).getAllByRole("listitem");
    expect(meetings[0]).toHaveTextContent("민수아직 면담 없음 · 함께 일한 지 100일 · 주기 14일 × 1.5");
    expect(meetings[1]).toHaveTextContent("다인마지막 면담 10/26 · 30일 전");
    expect(screen.getByText("강점만 4개")).toBeInTheDocument();
    expect(screen.getByText("주의할 점만 2개 · 판단 보류")).toBeInTheDocument();
    expect(screen.getByText("막히면 먼저 묻는다 · 마지막 뒷받침 7/28 · 120일 전")).toBeInTheDocument();
    expect(screen.getByText("마지막 뒷받침 근거가 90일 넘음")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "기준 바꾸기" })).toHaveAttribute("href", "/settings/criteria");
    expect(document.body.textContent).not.toMatch(/점수|순위|평균|1위/);
  });

  it("줄 끝 버튼은 할 일로 간다 — 면담 준비 · 근거 기록(시트, 그 성향) · 가설 다시 보기 · 기록하기", async () => {
    stubApi({ ...BASE, "GET /reflect": () => REFLECT, "GET /members": () => ({ members: [] }) });
    renderAt("/reflect");
    await screen.findByRole("list", { name: "면담을 오래 못 한 사람" });
    expect(screen.getByRole("link", { name: "민수 면담 준비" })).toHaveAttribute("href", "/members/01A/meetings/next");
    expect(screen.getByRole("link", { name: "지은 막혔을 때 행동 근거 기록" })).toHaveAttribute("href", "/reflect?record=evidence&member=01B&axis=blocked");
    expect(screen.getByRole("link", { name: "지은 일 받는 방식 근거 기록" })).toHaveAttribute("href", "/reflect?record=evidence&member=01B&axis=intake");
    expect(screen.getByRole("link", { name: "지은 막혔을 때 행동 가설 다시 보기" })).toHaveAttribute("href", "/members/01B?tab=know&axis=blocked");
    expect(screen.getByRole("link", { name: "다인 기록하기" })).toHaveAttribute("href", "/members/01C/meetings/M0?step=run");
    fireEvent.click(screen.getByRole("link", { name: "지은 막혔을 때 행동 근거 기록" }));
    await waitFor(() => expect(where()).toBe("/reflect?record=evidence&member=01B&axis=blocked"));
  });

  // 물건은 제목으로 연다(policy/24, 31 G3): 줄 제목을 누르면 그 물건 — 팀원 · 그 성향 패널 · 그 면담.
  it("each row's title opens its object: the member, the trait panel, the meeting", async () => {
    stubApi({ ...BASE, "GET /reflect": () => REFLECT, "GET /members": () => ({ members: [] }) });
    renderAt("/reflect");
    const meetings = await screen.findByRole("list", { name: "면담을 오래 못 한 사람" });
    expect(within(meetings).getAllByRole("link")[0]).toHaveAttribute("href", "/members/01A");
    const rowLinks = [...document.querySelectorAll<HTMLAnchorElement>("a.fg-row__main")].map((a) => a.getAttribute("href"));
    expect(rowLinks).toEqual(expect.arrayContaining(["/members/01A", "/members/01B?tab=know&axis=blocked", "/members/01B?tab=know&axis=intake", "/members/01C/meetings/M0?step=run"]));
  });

  it("돌아볼 것이 없으면 빈 상태, 불러오기 실패는 빈 상태와 다르게", async () => {
    stubApi({ ...BASE, "GET /reflect": () => ({ ...REFLECT, meetings: [], polarity: [], polarityHeld: [], hypotheses: [], unrecorded: [] }) });
    const first = renderAt("/reflect");
    expect(await screen.findByText("지금 돌아볼 것이 없어요")).toBeInTheDocument();
    first.unmount();
    stubApi(BASE);
    renderAt("/reflect");
    expect(await screen.findByText(/내 관리 돌아보기.*불러오지 못했어요/)).toBeInTheDocument();
  });

  it("되돌리기를 기다리는 삭제의 팀원 줄은 빠진다", async () => {
    window.localStorage.setItem("chiron.pendingDeletes", JSON.stringify([{ id: "01A", name: "민수", at: Date.now() }]));
    stubApi({ ...BASE, "GET /reflect": () => REFLECT });
    renderAt("/reflect");
    const list = await screen.findByRole("list", { name: "면담을 오래 못 한 사람" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(1);
    expect(list).not.toHaveTextContent("민수");
  });
});

describe("내 관리 돌아보기 in English", () => {
  it("shows the groups and facts in English, with no score or ranking words", async () => {
    stubApi({ ...BASE, "GET /reflect": () => REFLECT });
    renderApp("/reflect", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Look back on my management" })).toBeInTheDocument();
    await screen.findByRole("list", { name: "Members without a 1:1 in a while" });
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent))
      .toEqual(["Members without a 1:1 in a while 2", "Traits with one-sided evidence 1", "Hypotheses to revisit 1", "Unrecorded 1:1s 1", "On hold 1"]);
    const meetings = within(screen.getByRole("list", { name: "Members without a 1:1 in a while" })).getAllByRole("listitem");
    expect(meetings[0]).toHaveTextContent("No 1:1 yet · working together for 100 days · cadence 14 days × 1.5");
    expect(meetings[1]).toHaveTextContent("Last 1:1 10/26 · 30 days ago");
    expect(screen.getByText("Strengths only: 4")).toBeInTheDocument();
    expect(screen.getByText("Cautions only: 2 · On hold")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Prep 1:1: 민수" })).toHaveAttribute("href", "/members/01A/meetings/next");
    expect(screen.getByRole("link", { name: "Change criteria" })).toHaveAttribute("href", "/settings/criteria");
    expect(document.body.textContent).not.toMatch(/score|rank|rating|average|better than|worse than/i);
  });

  it("shows the empty state in English", async () => {
    stubApi({ ...BASE, "GET /reflect": () => ({ ...REFLECT, meetings: [], polarity: [], polarityHeld: [], hypotheses: [], unrecorded: [] }) });
    renderApp("/reflect", { lang: "en" });
    expect(await screen.findByText("Nothing to look back on right now")).toBeInTheDocument();
  });
});
