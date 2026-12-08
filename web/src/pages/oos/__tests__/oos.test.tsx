import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { WeekOneOnOne, WeekTeamRow, WeekView } from "@/src/shared/api/week";
import { stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { cycleBadge, groupOos } from "../OosPage";

const row = (id: string, name: string, over: Partial<WeekTeamRow> = {}): WeekTeamRow => ({
  memberId: id, memberName: name, lastMeetingAt: null, daysSince: null, cadenceDays: 14, late: false, nextMeetingAt: null,
  flow: ["now", "", "", ""], openPromises: 0, signals: 0, ...over,
});

const oo = (over: Partial<WeekOneOnOne>): WeekOneOnOne => ({ memberId: "a", memberName: "Alex Kim", meetingId: "mA", time: null, held: false, topics: 0, learn: 0, openPromises: 0, ...over });

function week(team: WeekTeamRow[], oneOnOnes: WeekOneOnOne[] = []): WeekView {
  return { today: "2026-12-03", care: [], oneOnOnes, tracked: [], mine: [], overdue: 0, confirm: [], team, heat: { days: [], rows: [] } };
}

const TEAM = [
  row("a", "Alex Kim", { nextMeetingAt: "2026-12-03", nextMeetingId: "mA", lastMeetingAt: "2026-11-19", daysSince: 14, flow: ["now", "", "", ""] }),
  row("b", "Bo Lee", { nextMeetingAt: "2026-12-05", nextMeetingId: "mB", nextMeetingTime: "14:00", nextTopics: 1, nextLearn: 3, lastMeetingAt: "2026-11-28", lastMeetingId: "lB", daysSince: 5, flow: ["done", "done", "now", ""] }),
  row("c", "Dana Fake", { nextMeetingAt: "2026-12-04", nextMeetingId: "mC", lastMeetingAt: "2026-12-01", lastMeetingId: "lC", daysSince: 2, flow: ["done", "done", "done", "now"] }),
  row("d", "Eli Park", { late: true, lastMeetingAt: "2026-10-20", lastMeetingId: "lD", daysSince: 44, flow: ["late", "", "", ""] }),
  row("e", "Fay Moon", { nextMeetingAt: "2026-12-20", nextMeetingId: "mE" }),
];

describe("1:1 구역 /oos — 오늘 · 이번 주 · 그 뒤 · 지난 1:1 (r6 Y8)", () => {
  it("groups the team: today's 1:1 aside, this week by day, later/undated after, and past by the latest 1:1", () => {
    const g = groupOos(week(TEAM, [oo({ memberId: "a" })]));
    expect(g.week.map((r) => r.memberName)).toEqual(["Dana Fake", "Bo Lee"]);
    expect(g.later.map((r) => r.memberName)).toEqual(["Fay Moon", "Eli Park"]);
    expect(g.past.map((r) => r.memberName)).toEqual(["Dana Fake", "Bo Lee", "Alex Kim", "Eli Park"]);
  });

  it("names where the last 1:1 stands from its flow, never a score", () => {
    const t = (key: string, p?: Record<string, string | number>) => (p?.step ? `${p.step}:${key}` : key);
    expect(cycleBadge(t, { flow: ["done", "done", "late", ""] })).toEqual({ label: "today.team.flow.follow:app.oos.cycle_late", tone: "warning" });
    expect(cycleBadge(t, { flow: ["done", "done", "done", "now"] })).toEqual({ label: "today.team.flow.evidence:app.oos.cycle_now", tone: "accent" });
    expect(cycleBadge(t, { flow: ["now", "", "", ""] })).toEqual({ label: "app.oos.cycle_done", tone: "neutral" });
  });

  it("draws today's 1:1 with what is prepared, this week with day · prep state, and recent 1:1s that open the follow-up", async () => {
    stubApi({ "GET /week": () => week(TEAM, [oo({ memberId: "a", time: "10:00", topics: 2, learn: 3, openPromises: 1 })]) });
    renderApp("/oos");
    expect(await screen.findByRole("heading", { level: 1, name: "1:1" })).toBeInTheDocument();
    const today = await screen.findByRole("list", { name: "오늘" });
    const [todayRow] = within(today).getAllByRole("link");
    expect(todayRow).toHaveAttribute("href", "/members/a/meetings/mA?step=prep");
    expect(todayRow).toHaveTextContent("10:00 · Alex Kim");
    expect(todayRow).toHaveTextContent("이야기할 것 2 · 알아 갈 것 3 · 열린 약속 1");
    expect(todayRow).toHaveTextContent("준비됨");

    const thisWeek = within(screen.getByRole("list", { name: "이번 주" })).getAllByRole("link");
    expect(thisWeek.map((a) => a.getAttribute("href"))).toEqual(["/members/c/meetings/next", "/members/b/meetings/next"]);
    expect(thisWeek[0]).toHaveTextContent("12/4(금) · 1일 뒤");
    expect(thisWeek[0]).toHaveTextContent("준비 전");
    expect(thisWeek[1]).toHaveTextContent("12/5(토) 14:00 · 2일 뒤 · 이야기할 것 1 · 알아 갈 것 3");
    expect(thisWeek[1]).toHaveTextContent("준비됨");

    const later = within(screen.getByRole("list", { name: "그 뒤 · 날짜 안 정함" })).getAllByRole("link");
    expect(later[1]).toHaveTextContent("날짜 안 정함 · 마지막 1:1 44일 전");
    expect(later[1]).toHaveTextContent("주기 넘김");

    const past = within(screen.getByRole("list", { name: "지난 1:1" })).getAllByRole("link");
    expect(past[0]).toHaveAttribute("href", "/members/c/meetings/lC?step=follow");
    expect(past[0]).toHaveTextContent("12/1(화) · 2일 전");
    expect(past[0]).toHaveTextContent("근거 차례");
    expect(past[1]).toHaveTextContent("후속 차례");
    expect(past[2]).toHaveAttribute("href", "/members/a?tab=talk"); // 옛 서버(면담 id 없음)는 1:1 기록으로
    expect(document.body.textContent).not.toMatch(/점수|순위/);
  });

  it("says so when a group is empty, and what to do when there is no one yet", async () => {
    stubApi({ "GET /week": () => week([row("a", "Alex Kim")]) });
    const first = renderApp("/oos");
    expect(await screen.findByText("오늘 1:1 없음")).toBeInTheDocument();
    expect(screen.getByText("아직 기록한 1:1 이 없어요")).toBeInTheDocument();
    first.unmount();
    stubApi({ "GET /week": () => week([]) });
    renderApp("/oos");
    await waitFor(() => expect(screen.getByText("아직 만날 사람이 없어요")).toBeInTheDocument());
  });

  it("reads in English", async () => {
    stubApi({ "GET /week": () => week(TEAM) });
    renderApp("/oos", { lang: "en" });
    const past = await screen.findByRole("list", { name: "Recent 1:1s" });
    expect(within(past).getAllByRole("link")[1]).toHaveTextContent("Follow next");
    expect(screen.getByRole("list", { name: "This week" })).toHaveTextContent("in 1 day");
  });
});
