import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import type { Member } from "@/src/shared/api/team";
import type { WorkItem } from "@/src/shared/api/work";
import { MEMBER } from "../../members/__tests__/fixtures";
import { todayISO } from "../shared";

const MINSU: Member = { ...MEMBER, id: "01A", displayName: "민수" };
const HANEUL: Member = { ...MEMBER, id: "01B", displayName: "하늘" };
const TYPE = { key: "wt_1", label: "백엔드 기능", archived: false };
const ITEM: WorkItem = {
  id: "W1", memberId: "01B", typeKey: "wt_1", title: "결제 웹훅 재시도", estimateHours: 12, estimateBy: "me",
  startedAt: "2026-11-25T00:00:00.000Z", finishedAt: null, actualHours: null, status: "in_progress", createdAt: "2026-11-25T00:00:00.000Z", updatedAt: "2026-11-25T00:00:00.000Z",
  calcExcluded: false, externalRef: null,
};

function routes(extra: Record<string, (body: unknown) => unknown> = {}) {
  return {
    "GET /members": () => ({ members: [MINSU, HANEUL] }),
    "GET /work/types?archived=1": () => ({ types: [TYPE] }),
    "GET /work/items": () => ({ items: [ITEM] }),
    ...extra,
  };
}

const en = (path: string) => renderApp(path, { lang: "en" });

describe("allocation in English", () => {
  it("frame and plan tab: title, four tabs, the plan form and its main button", async () => {
    stubApi(routes());
    en("/work");
    expect(screen.getByRole("heading", { level: 1, name: "Allocation" })).toBeInTheDocument();
    const tabs = within(screen.getByRole("navigation", { name: "Allocation tabs" }));
    expect(tabs.getAllByRole("link").map((t) => t.textContent)).toEqual(["Plan", "Tasks", "Available time", "Check"]);
    expect(await screen.findByRole("button", { name: "Show ranges" })).toBeInTheDocument();
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent)).toEqual(["Tasks to split", "Who can take it"]);
    expect(screen.getByRole("button", { name: "Add a task" })).toBeInTheDocument();
  });

  it("no developer members: the empty state", async () => {
    stubApi(routes({ "GET /members": () => ({ members: [{ ...MEMBER, id: "01C", displayName: "소라", jobFamily: "design" }] }) }));
    en("/work");
    expect(await screen.findByText("No developer members to allocate to")).toBeInTheDocument();
    expect(screen.getByText("Allocation covers only members whose job family is Engineering.")).toBeInTheDocument(); // 직군이 빈 팀원 없음 → 수는 안 붙음
    expect(screen.getByRole("link", { name: "Go to members" })).toHaveAttribute("href", "/members");
  });

  it("no developer members: counts the members with no job family (role text alone does not count)", async () => {
    stubApi(routes({ "GET /members": () => ({ members: [
      { ...MEMBER, id: "01D", displayName: "Alex", role: "Backend engineer", jobFamily: null },
      { ...MEMBER, id: "01E", displayName: "Sam", role: "Frontend engineer", jobFamily: null },
      { ...MEMBER, id: "01F", displayName: "Kim", jobFamily: null, archivedAt: "2026-11-01T00:00:00.000Z" },
    ] }) }));
    en("/work");
    expect(await screen.findByText("Allocation covers only members whose job family is Engineering. 2 members have no job family yet.")).toBeInTheDocument();
  });

  it("tasks tab: record row meta, the done button and task types", async () => {
    stubApi(routes());
    en("/work?tab=items");
    const list = await screen.findByRole("list", { name: "Task records" });
    expect(list).toHaveTextContent("하늘 · 백엔드 기능 · Estimate 12h · In progress");
    expect(screen.getByRole("button", { name: "Record 결제 웹훅 재시도 as done" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 2, name: "Task types" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add" })).toBeInTheDocument();
  });

  it("new-task sheet (?new=1) speaks English", async () => {
    stubApi(routes());
    en("/work?tab=items&new=1");
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByRole("group", { name: "Assignee" })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Add task" })).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Add more" })).toBeInTheDocument();
  });

  it("available time tab: table headers, recent interruptions and the empty holiday line", async () => {
    stubApi(routes({
      [`GET /work/availability?from=${todayISO()}&days=14`]: () => ({ members: [{
        memberId: "01A", name: "민수", focusHoursPerDay: 5, interruptions: [],
        recent: { reviewWaitHours: 3, incidentHours: 0, otherHours: 0, availableHours: 40, share: 0.075, heavy: false },
        days: [{ date: "2026-12-25", hours: 0, workday: false, holiday: "" }, { date: "2026-12-26", hours: 5, workday: true, holiday: null }],
      }] }),
      "GET /work/holidays": () => ({ holidays: [] }),
    }));
    en("/work?tab=time");
    const table = await screen.findByRole("table", { name: "Focus time by member" });
    expect(within(table).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["Member", "Focus per day", "Next 2 days"]);
    expect(table).toHaveTextContent("Last 30 days: waiting for review 3h · incident response 0h · other 0h (8% of focus time, other excluded)");
    expect(within(table).getByRole("img", { name: "Focus time for the next 2 days: Fri, Dec 25 Holiday, Sat, Dec 26 5h" })).toBeInTheDocument();
    expect(screen.getByText("Holidays in this period: Fri, Dec 25")).toBeInTheDocument();
    expect(await screen.findByText("No holidays added yet. For now only weekends count as days off")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Record" })).toBeInTheDocument();
  });

  it("check tab: facts, small-sample warning and empty check records", async () => {
    stubApi(routes({
      "GET /work/check": () => ({
        overall: { label: "all", n: 3, in90: 2, in50: 1, rate90: 2 / 3, rate50: 1 / 3 }, byType: [], minSample: 20, smallSample: true,
        target90: [0.8, 0.97], target50: [0.35, 0.65], retired: 1, retiredDays: 180,
        items: [{ workItemId: "W2", title: "API", typeLabel: "백엔드 기능", p05Hours: 10, p25Hours: 14, p75Hours: 20, p95Hours: 26, actualHours: 31, madeAt: "2026-11-21T00:00:00.000Z" }],
      }),
      "GET /work/members/01A/ratios": () => ({ ratios: [] }),
      "GET /work/members/01B/ratios": () => ({ ratios: [] }),
    }));
    en("/work?tab=check");
    expect(await screen.findByRole("heading", { name: "3 tasks done" })).toBeInTheDocument();
    const facts = document.querySelector("dl[aria-label='estimate check']") as HTMLElement;
    expect(facts).toHaveTextContent("Within 90% range67%");
    expect(facts).toHaveTextContent("Outside range1 task");
    expect(screen.getByText("1 task done more than 180 days ago was left out of the calculation (the record is kept)")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Tasks outside the range" })).toHaveTextContent("actual 31h");
    expect(await screen.findByText("No check records yet")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add record" }));
    expect(screen.getByRole("button", { name: "Save check record" })).toBeDisabled();
  });
});
