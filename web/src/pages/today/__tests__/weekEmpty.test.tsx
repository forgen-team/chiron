import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import type { TodayView } from "@/src/shared/api/signals";
import type { TeamPromise } from "@/src/shared/api/promises";
import { weekTodoCount, type WeekTeamRow, type WeekView } from "@/src/shared/api/week";

// 감사 r6 X4(이번 주 배지 = 이번 주 화면에 보이는 줄 수) · X7②(챙길 사람이 없을 때 다음 행동 하나).

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}
const where = () => screen.getByTestId("where").textContent;

const DANA: WeekTeamRow = {
  memberId: "01D", memberName: "Dana Fake", lastMeetingAt: null, daysSince: null, cadenceDays: 14, late: false, nextMeetingAt: null,
  flow: ["", "", "", ""], openPromises: 0, signals: 0,
};
const ALEX: WeekTeamRow = { ...DANA, memberId: "01A", memberName: "Alex Kim", lastMeetingAt: "2026-11-25", daysSince: 7 };

function week(over: Partial<WeekView> = {}): WeekView {
  return {
    today: "2026-12-02", care: [], oneOnOnes: [], tracked: [], mine: [], overdue: 0, confirm: [], team: [],
    heat: { days: [], rows: [] }, ...over,
  };
}

function promise(over: Partial<TeamPromise>): TeamPromise {
  return {
    id: "P", memberId: "01A", memberName: "Alex Kim", owner: "member", text: "Share the review cadence", dueOn: null, link: null, status: "todo", state: "open",
    meetingId: null, candidateAt: null, carriedAt: null, doneAt: null, createdAt: "2026-11-01T00:00:00.000Z", updatedAt: "2026-11-01T00:00:00.000Z", ...over,
  };
}

/** 데이터가 생긴 이번 주: 챙길 사람 1 · 오늘 1:1 2(하나는 끝남) · 약속 따라가기 1 · 내가 할 것 1 · 확인할 것 1. */
const BUSY = week({
  team: [ALEX, DANA],
  care: [{
    memberId: "01A", memberName: "Alex Kim", role: null, kind: "block", howTo: "", howToBasis: null, feedbackNote: "", lastMeetingAt: "2026-11-25",
    nextMeetingAt: null, nextMeetingTime: null,
    reasons: [{ kind: "block", source: "j", rule: "delay_streak", signalId: "S1", title: "Same task in progress for 3 days", basis: ["DEMO-1 in progress 3 days"] }],
  }],
  oneOnOnes: [
    { memberId: "01A", memberName: "Alex Kim", meetingId: "M1", time: "10:00", held: true, topics: 1, learn: 0, openPromises: 0 },
    { memberId: "01D", memberName: "Dana Fake", meetingId: "M2", time: "15:00", held: false, topics: 0, learn: 0, openPromises: 0 },
  ],
  tracked: [promise({ id: "PT", state: "candidate", link: { source: "j", key: "DEMO-7", state: "done", prevState: "review", checkedAt: "2026-12-01T00:00:00.000Z" } })],
  mine: [promise({ id: "PM", owner: "lead", memberId: "01D", memberName: "Dana Fake", text: "Ask about the budget" })],
  confirm: [{ memberId: "01D", memberName: "Dana Fake", total: 2, bySource: { meeting: 2, slack: 0, rehearsal: 0, check: 0 } }],
});

/** 옛 '처리할 것'(더 보기 안): 새 팀원 상태 체크 대기 한 줄 — 예전 배지는 이것을 셌다(빈 화면에 배지 1). */
const TODAY_QUIET: TodayView = {
  signals: [], more: [], planned: [], waiting: [], archived: [], coverage: [], candidates: [],
  quiet: [{ memberId: "01D", memberName: "Dana Fake", text: "", lastCheckAt: null, days: null }],
};

const slackStatus = (enabled: boolean) => ({
  settings: { enabled, intervalHours: 24, days: 7, dailyCap: 100, ackAt: null }, collector: null, todayCalls: 0, targets: [], lastRun: [],
});

function stub(v: WeekView, slackOn = false) {
  stubApi({
    "GET /week": () => v,
    "GET /today": () => TODAY_QUIET,
    "GET /slack": () => slackStatus(slackOn),
    "GET /members": () => ({ members: [] }),
    "GET /principles": () => ({ ackAt: "2026-11-01T00:00:00.000Z" }),
  });
}

/** 상단 탭 '이번 주'의 배지 숫자(없으면 null). 키트 ui beta.54 부터 섹션 탭 숫자는 .fg-nav__count. */
function tabBadge(): string | null {
  const nav = screen.getByRole("navigation", { name: "chiron 섹션" });
  const tab = within(nav).getByRole("link", { name: /^이번 주/ });
  return tab.querySelector(".fg-nav__count")?.textContent ?? null;
}

/** 이번 주 화면에서 할 일로 보이는 줄: 챙길 사람 카드 · 끝나지 않은 오늘 1:1 · 약속 따라가기 · 내가 할 것 · 확인할 것. */
function visibleRows(): number {
  const rows = (name: string) => {
    const list = screen.queryByRole("list", { name });
    // 카드 안의 근거 줄(안쪽 목록)은 빼고 목록의 바로 아래 줄만 센다
    return list ? Array.from(list.querySelectorAll(":scope > li")) : [];
  };
  const oo = rows("오늘").filter((li) => !li.textContent?.includes("오늘 1:1 끝남"));
  return rows("이번 주 챙길 사람").length + oo.length + rows("약속 따라가기").length + rows("내가 할 것").length + rows("확인할 것").length;
}

describe("이번 주 배지 = 이번 주 화면에 보이는 줄 수 (감사 r6 X4)", () => {
  it("no members: empty state, no badge", async () => {
    stub(week());
    renderApp("/");
    await screen.findByText("아직 팀원이 없어요");
    expect(tabBadge()).toBeNull();
    expect(weekTodoCount(week())).toBe(0);
  });

  it("one member with no data: nothing on the screen, so no badge (the old To-do status-check line is not counted)", async () => {
    stub(week({ team: [DANA] }));
    renderApp("/");
    await screen.findByText("이번 주에 챙길 일이 없어요.");
    expect(screen.getByText("다 했어요")).toBeInTheDocument();
    expect(visibleRows()).toBe(0);
    // 배지는 GET /week 를 같이 읽는다 — 다 읽은 뒤에도 생기지 않는다
    await waitFor(() => expect(screen.getByRole("link", { name: "슬랙 연결" })).toBeInTheDocument());
    expect(tabBadge()).toBeNull();
  });

  it("with signals: the badge is the number of rows on the screen (held 1:1 not counted)", async () => {
    stub(BUSY);
    renderApp("/");
    await screen.findByRole("list", { name: "이번 주 챙길 사람" });
    await waitFor(() => expect(tabBadge()).toBe("5"));
    expect(visibleRows()).toBe(5);
    expect(weekTodoCount(BUSY)).toBe(5);
  });
});

describe("이번 주, 챙길 사람이 없을 때 다음 행동 하나 (감사 r6 X7②)", () => {
  it("Slack off → [슬랙 연결] goes to Connections › Slack import", async () => {
    stub(week({ team: [DANA] }), false);
    renderApp("/", { extra: <Where /> });
    const care = (await screen.findByText("이번 주에 챙길 일이 없어요.")).parentElement!;
    const link = await within(care).findByRole("link", { name: "슬랙 연결" });
    expect(within(care).queryByRole("link", { name: /1:1 준비/ })).toBeNull();
    fireEvent.click(link);
    await waitFor(() => expect(where()).toBe("/settings/slack"));
  });

  it("Slack on → no connect button; [<name> 1:1 준비] for whoever went longest without a 1:1 (never first)", async () => {
    stub(week({ team: [ALEX, DANA] }), true);
    renderApp("/", { extra: <Where /> });
    const care = (await screen.findByText("이번 주에 챙길 일이 없어요.")).parentElement!;
    const link = await within(care).findByRole("link", { name: "Dana Fake 1:1 준비" });
    expect(within(care).queryByRole("link", { name: "슬랙 연결" })).toBeNull();
    fireEvent.click(link);
    await waitFor(() => expect(where()).toBe("/members/01D/meetings/next"));
  });
});
