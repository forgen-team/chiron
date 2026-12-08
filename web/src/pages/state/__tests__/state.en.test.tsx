import { screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Comparison, Intervention, MemberState, Timeline } from "@/src/shared/api/state";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";

const STATE: MemberState = { axes: [], checks: [], candidates: [], recencyDays: 21 };
const TIMELINE: Timeline = { from: "2026-10-01T00:00:00.000Z", to: "2026-11-26T00:00:00.000Z", notice: "Only confirmed checks are joined", series: [], turns: [], events: [] };

const IV: Intervention = {
  id: "a1", memberId: "01M", kind: "reduce_load", summary: "Off review duty", reason: "Incident duty overlapped", startedOn: "2026-11-12T00:00:00.000Z",
  endedOn: null, reflection: null, createdAt: "", updatedAt: "",
};
const CMP: Comparison = {
  windows: { before: 14, after: 14, later: 28 },
  periods: [{ label: "14 days before the action", from: "", to: "" }, { label: "14 days after the action", from: "", to: "" }],
  rows: [{ axis: "st_energy", label: "Energy", cells: [{ values: [3], unknown: 1, count: 2 }, { values: [], unknown: 0, count: 0 }] }],
  shortAxes: [], shortText: "", otherEvents: [], notice: "",
};

const base = {
  "GET /members/01M": () => MEMBER, "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }), "GET /members/01M/meetings": () => ({ meetings: [] }),
  "GET /today": () => ({ signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] }),
};

/**
 * 영어판: 상태·조치 화면은 시점만 잇는다. internal/statetrack ForbiddenWordsEN 에서 화면 문구에 나올 만한 낱말
 * (인과·효과·판정·평균·점수) — 두 목록은 서버 쪽 TestNoCausalWords, 화면 사전은 principles TestNoCausalWording 도 본다.
 */
const FORBIDDEN_EN = /\b(effect\w*|improv\w*|worsen\w*|deteriorat\w*|thanks to|got better|got worse|because of|caused|causal|root cause|as a result|consequently|success\w*|fail(ed|ure)|averages?|scores?|rank\w*)\b/i;

describe("state in English", () => {
  it("state tab: sections, links and empty states", async () => {
    stubApi({
      ...base, "GET /members/01M/state": () => STATE, "GET /members/01M/state/timeline?weeks=8": () => TIMELINE,
      "GET /members/01M/interventions": () => ({ interventions: [] }),
    });
    renderApp("/members/01M?tab=state", { lang: "en" });
    expect(await screen.findByRole("heading", { name: "Now" })).toBeInTheDocument();
    for (const name of ["Over time", "Actions", "Check history"]) {
      expect(screen.getByRole("heading", { name })).toBeInTheDocument();
    }
    expect(screen.getByRole("link", { name: "State check" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Record action" })).toBeInTheDocument();
    expect(await screen.findByText("No actions recorded")).toBeInTheDocument();
    expect(screen.getAllByText("No checks yet").length).toBeGreaterThan(0);
    const period = screen.getByRole("group", { name: "Period" });
    expect(within(period).getByText("8 weeks")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "State timeline chart" })).toBeInTheDocument();
  });

  it("action page: title, table, the fixed line — no causal or effect words", async () => {
    stubApi({ ...base, "GET /interventions/a1?before=14&after=14&later=28": () => ({ intervention: IV, comparison: CMP }) });
    const { container } = renderApp("/members/01M/actions/a1", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Action: Off review duty" })).toBeInTheDocument();
    expect(screen.getByText("Reduce load · 11/12~ · Reason: Incident duty overlapped")).toBeInTheDocument();
    const table = screen.getByRole("table", { name: "State checks before and after" });
    expect(within(table).getAllByRole("columnheader")[0]).toHaveTextContent("State");
    expect(within(table).getAllByRole("row")[1]).toHaveTextContent("Energy3, unknownNo record");
    expect(screen.getByText("These only line up in time. You can't tell that this action changed anything.")).toBeInTheDocument();
    expect(screen.getByText("No other things recorded")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save memo" })).toBeInTheDocument();
    expect((container.textContent ?? "").match(FORBIDDEN_EN)).toBeNull();
  });
});
