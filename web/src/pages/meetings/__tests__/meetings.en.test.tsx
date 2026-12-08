import { screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Candidate, MeetingView } from "@/src/shared/api/meetings";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";

const NOTE = "Agreed to ask when blocked for half a day; last time didn't ask.";

function candidate(id: string, over: Partial<Candidate["payload"]> = {}): Candidate {
  return {
    id, state: "pending", decidedAt: null, sensitiveFlags: [],
    payload: {
      axisKey: "blocked", mode: "said", grade: "G2", quote: "Agreed to ask when blocked for half a day", quoteVerified: true, quoteStart: 0, quoteEnd: 10,
      relation: "new", proposedStatement: "When blocked for half a day, asks for help", situation: "When blocked", situationNew: true,
      userInterpretation: false, sensitiveFlags: [], sensitiveAxis: false, defaultDiscard: false, adjusted: [], needsCheck: [], ...over,
    },
  };
}

function view(meeting: Partial<MeetingView["meeting"]> = {}, candidates: Candidate[] = []): MeetingView {
  return {
    meeting: {
      id: "mt1", memberId: "01M", scheduledAt: null, heldAt: "2026-11-20T00:00:00.000Z", status: "held", rawNote: NOTE,
      extractionState: "done", createdAt: "", updatedAt: "", ...meeting,
    },
    items: [{ scenarioId: "sc1", position: 1, kind: "B_past", axisKey: "blocked", text: "What did you do when you were blocked?", reason: "r", pickedBy: "engine", outcome: null, answerNote: null }],
    stateCandidates: [], lastCall: null, notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] }, candidates,
  };
}

const base = {
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
  "GET /members/01M/state": () => ({ axes: [], checks: [], candidates: [], recencyDays: 21 }),
  "GET /members/01M/meetings": () => ({ meetings: [] }),
  "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
  "GET /work/members/01M/ratios": () => ({ ratios: [] }),
  "GET /meetings/mt1/talk": () => ({ meetingId: "mt1", status: "held", topics: [], checks: [] }),
};

const en = (path: string) => renderApp(path, { lang: "en" });

describe("1:1 in English", () => {
  it("talk step (old ?step=record link): step tabs, shared notes, questions to ask and the main button", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ extractionState: "none" }) });
    en("/members/01M/meetings/mt1?step=record");
    expect(await screen.findByRole("heading", { level: 1, name: MEMBER.displayName })).toBeInTheDocument();
    const tabs = within(screen.getByRole("navigation", { name: "1:1 steps" }));
    expect(tabs.getAllByRole("link").map((a) => a.textContent)).toEqual(["Done Prepare", "Done Talk", "Follow up"]);
    expect(await screen.findByRole("textbox", { name: "Shared notes" })).toHaveValue(NOTE);
    expect(screen.getByLabelText("Date of the 1:1")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Questions to ask" })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Asked" })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Preferred not to answer" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Go to follow-up" })).toBeInTheDocument();
  });

  it("follow step: empty state before suggesting, the recap and the close button", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({ extractionState: "none" }) });
    en("/members/01M/meetings/mt1?step=follow");
    expect(await screen.findByText("No candidates suggested yet")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Keep as evidence?" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Suggest candidates" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Recap for them" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save and finish" })).toBeInTheDocument();
  });

  it("follow step (old ?step=review link): a candidate card and its decisions", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => view({}, [candidate("c1")]) });
    en("/members/01M/meetings/mt1?step=review");
    const card = await screen.findByRole("article", { name: /candidate$/ });
    expect(within(card).getByText("Situation: When blocked (new situation)")).toBeInTheDocument();
    expect(within(card).getByRole("button", { name: "“Agreed to ask when blocked for half a day”" })).toBeInTheDocument();
    for (const name of ["Approve", "Edit and approve", "Discard"]) {
      expect(within(card).getByRole("button", { name })).toBeInTheDocument();
    }
    expect(screen.getByRole("button", { name: "Suggest candidates again" })).toBeInTheDocument();
  });
});
