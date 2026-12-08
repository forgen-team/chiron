import { fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { splitPlanned, todoTotal, type PlannedMeetingView, type TodayView } from "@/src/shared/api/signals";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";

afterEach(() => { vi.unstubAllGlobals(); });

const pad = (n: number) => String(n).padStart(2, "0");
/** 로컬 날짜 + 시각 → 하루 단위 저장값과 캘린더 시작·끝(서버 시각). */
function calendarMeeting(id: string, name: string, base: Date, dayOffset: number, hour: number): PlannedMeetingView {
  const start = new Date(base.getFullYear(), base.getMonth(), base.getDate() + dayOffset, hour, 0);
  const day = `${start.getFullYear()}-${pad(start.getMonth() + 1)}-${pad(start.getDate())}`;
  return { meetingId: id, memberId: `m-${id}`, memberName: name, scheduledAt: `${day}T00:00:00.000Z`, createdAt: base.toISOString(),
    calendarStart: start.toISOString(), calendarEnd: new Date(start.getTime() + 60 * 60_000).toISOString() };
}

describe("캘린더 1:1 면담의 오늘 규칙(서버 SplitPlanned 와 같음)", () => {
  it("is upcoming from the day before until it ends, then to be recorded; earlier it is nowhere", () => {
    const now = new Date(2026, 10, 26, 10, 0);
    const far = calendarMeeting("far", "다인", now, 3, 14);
    const tomorrow = calendarMeeting("tom", "지은", now, 1, 14);
    const during = calendarMeeting("now", "민수", now, 0, 10);
    const ended = calendarMeeting("end", "하늘", now, -1, 14);
    const person = { meetingId: "p", memberId: "m-p", memberName: "태오", scheduledAt: "2099-01-01T00:00:00.000Z", createdAt: now.toISOString() };
    const { unrecorded, upcoming } = splitPlanned([far, tomorrow, during, ended, person], now);
    expect(upcoming.map((p) => p.meetingId)).toEqual(["tom", "now", "p"]);
    expect(unrecorded.map((p) => p.meetingId)).toEqual(["end"]);
    const later = new Date(2026, 10, 26, 11, 0);
    expect(splitPlanned([during], later).unrecorded.map((p) => p.meetingId)).toEqual(["now"]);
  });

  it("shows the 1:1 time in 다가오는 면담 and asks for the record of an ended one under 기록 안 한 면담", async () => {
    const now = new Date();
    const view: TodayView = {
      candidates: [], signals: [], more: [], waiting: [], quiet: [], archived: [],
      coverage: [{ memberId: "m-tom", memberName: "지은", axes: [] }],
      planned: [calendarMeeting("tom", "지은", now, 1, 14), calendarMeeting("far", "다인", now, 5, 14), calendarMeeting("end", "하늘", now, -1, 9)],
    };
    expect(todoTotal(view)).toBe(1);
    stubApi({ "GET /today": () => view, "GET /rehearsals/accuracy": () => ({ overall: { n: 0, early: true, myHit: null, agentTop: null, coverage: null, chance: null, trend: null }, members: [], minSample: 10 }),
      "GET /principles": () => ({ ackAt: "2026-11-01T00:00:00.000Z" }) });
    renderApp("/");
    fireEvent.click(await screen.findByRole("button", { name: "더 보기" })); // 옛 오늘 화면은 이번 주의 접힌 '더 보기' 안
    const upcoming = await screen.findByRole("group", { name: /^다가오는 면담/ });
    const link = within(upcoming).getByRole("link", { name: /지은/ });
    expect(link).toHaveTextContent("· 캘린더");
    expect(link).toHaveAttribute("href", "/members/m-tom/meetings/tom?step=prep");
    expect(within(upcoming).queryByText(/다인/)).not.toBeInTheDocument();
    const unrecorded = screen.getByRole("group", { name: /^기록 안 한 면담/ });
    expect(within(unrecorded).getByRole("link", { name: /하늘/ })).toHaveAttribute("href", "/members/m-end/meetings/end?step=run");
  });
});
