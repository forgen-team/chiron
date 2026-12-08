import { screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { MeetingView } from "@/src/shared/api/meetings";
import type { PrepItem, PrepResult } from "@/src/shared/api/scenarios";
import { stubApi } from "@/src/test-utils/fakeApi";
import { MEMBER } from "../../members/__tests__/fixtures";

function item(id: string, kind: PrepItem["kind"], extra: Partial<PrepItem> = {}): PrepItem {
  return {
    scenarioId: id, kind, axisKey: "intake", axisLabel: "How they take work", sensitive: false, text: `${id} question`, source: "[own]",
    position: 1, reason: "unknown so far", pickedBy: "engine", ...extra,
  };
}

const PREP: PrepResult = {
  prep: { meetingId: "mt1", scheduledAt: null, createdAt: "2026-11-25T00:00:00.000Z", questions: [item("q1", "A_pref"), item("q2", "B_past", { sensitive: true })], observations: [item("o1", "D_observe")] },
  context: { lastMeetingAt: null, lastStateCheckAt: null, stateRecencyDays: 21, stateCheckDue: true, openIntervention: { summary: "Off review duty", startedOn: "2026-11-12", checksAfter: 1 }, settled: false },
};

const PLANNED: MeetingView = {
  meeting: { id: "mt1", memberId: "01M", scheduledAt: null, heldAt: null, status: "planned", rawNote: null, extractionState: "none", createdAt: "", updatedAt: "" },
  items: [...PREP.prep!.questions, ...PREP.prep!.observations].map((it, i) => ({
    scenarioId: it.scenarioId, position: i + 1, kind: it.kind, axisKey: it.axisKey, text: it.text, reason: it.reason, pickedBy: it.pickedBy, outcome: null, answerNote: null,
  })),
  candidates: [], stateCandidates: [], lastCall: null, notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] },
};

const ROUTES = {
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: [] }),
  "GET /members/01M/state": () => ({ axes: [], checks: [], candidates: [], recencyDays: 21 }),
  "GET /members/01M/meetings": () => ({ meetings: [] }),
  "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
  "GET /work/members/01M/ratios": () => ({ ratios: [] }),
  "GET /meetings/mt1": () => PLANNED,
  "GET /members/01M/prep": () => PREP,
  "GET /meetings/mt1/talk": () => ({ meetingId: "mt1", status: "planned", topics: [], checks: [] }),
};

describe("1:1 prep in English", () => {
  it("question rows, observation tasks, the date form and the main button", async () => {
    stubApi(ROUTES);
    renderApp("/members/01M/meetings/mt1?step=prep", { lang: "en" });
    const list = await screen.findByRole("list", { name: "Get to know them" });
    expect(within(list).getByText("q1 question")).toBeInTheDocument();
    expect(within(list).getByRole("button", { name: "Remove: q1 question" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Replace question 1" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Private note" })).toBeInTheDocument();
    expect(screen.getByText("More")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Observation tasks" })).toBeInTheDocument();
    const date = screen.getByRole("form", { name: "1:1 date" });
    expect(within(date).getByText("Not set yet")).toBeInTheDocument();
    expect(within(date).getByRole("button", { name: "Save" })).toBeInTheDocument();
    expect(screen.getByRole("form", { name: "Question for this time only" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Pick from question bank" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start 1:1" })).toBeInTheDocument();
  });

  it("print view: buttons, headings and the closing prompt", async () => {
    stubApi(ROUTES);
    renderApp("/members/01M/meetings/mt1?step=prep&print=1", { lang: "en" });
    const view = await screen.findByRole("article", { name: "Print view" });
    expect(within(view).getByRole("button", { name: "Print" })).toBeInTheDocument();
    expect(within(view).getByRole("link", { name: "Back to 1:1" })).toBeInTheDocument();
    expect(within(view).getByRole("heading", { name: `1:1 with ${MEMBER.displayName}` })).toBeInTheDocument();
    expect(within(view).getByText("Things to watch before the 1:1")).toBeInTheDocument();
    expect(within(view).getByText(
      "State check: none yet — do a state check after this 1:1 (over 21 days) · ongoing action “Off review duty”: 1 check after it",
    )).toBeInTheDocument();
    expect(within(view).getByText("Lightly, at the end: “How is work going lately? If 5 is very good, where would you put it?”")).toBeInTheDocument();
  });
});
