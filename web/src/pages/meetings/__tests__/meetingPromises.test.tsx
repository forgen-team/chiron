import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { MeetingView } from "@/src/shared/api/meetings";
import type { TeamPromise } from "@/src/shared/api/promises";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";

// 1:1 의 약속(⑤ + ⑥): 준비 "지난번 약속", 진행 "약속"·안건의 넘어온 약속, 후속 "따라갈 것"·정리의 약속 줄.

function meeting(over: Partial<MeetingView["meeting"]> = {}): MeetingView {
  return {
    meeting: {
      id: "mt1", memberId: "01M", scheduledAt: null, heldAt: null, status: "planned", rawNote: null, extractionState: "none",
      createdAt: "2026-11-20T00:00:00.000Z", updatedAt: "2026-11-20T00:00:00.000Z", ...over,
    },
    items: [], stateCandidates: [], lastCall: null, candidates: [],
    notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] },
  };
}

function promise(id: string, over: Partial<TeamPromise> = {}): TeamPromise {
  return {
    id, memberId: "01M", memberName: MEMBER.displayName, owner: "member", text: `${id} 약속`, dueOn: "2099-12-09", link: null,
    status: "todo", state: "open", meetingId: "mt0", candidateAt: null, carriedAt: null, doneAt: null,
    createdAt: "2026-11-20T00:00:00.000Z", updatedAt: "2026-11-20T00:00:00.000Z", ...over,
  };
}

const PROMISES: TeamPromise[] = [
  promise("p1", { text: "리뷰 주기 공유", link: { source: "j", key: "DES-88", state: "todo", prevState: null, checkedAt: null }, state: "late", dueOn: "2026-11-28", carriedAt: "2026-11-30T00:00:00.000Z" }),
  promise("p2", { text: "빈 화면 PR 같이 보기", state: "done", status: "done", doneAt: "2026-11-25T00:00:00.000Z" }),
  promise("p3", { text: "오래전에 끝난 약속", state: "done", status: "done", doneAt: "2026-10-01T00:00:00.000Z" }),
  promise("p4", { text: "#design 에 리뷰 주기 올리기", meetingId: "mt1", dueOn: "2099-12-09" }),
  promise("p5", { text: "리허설 잡기", owner: "lead", meetingId: "mt1", dueOn: null }),
];

function talk(over: Record<string, unknown> = {}) {
  return {
    meetingId: "mt1", status: "planned", since: "2026-11-20", filled: { slack: 0, github: 0, jira: 0 },
    sources: { slack: true, github: true, jira: true }, gaps: [], sinceItems: [], topics: [], checks: [], privateNote: null, ...over,
  };
}

const base = {
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
  "GET /members/01M/state": () => ({ axes: [], checks: [], candidates: [], recencyDays: 21 }),
  "GET /members/01M/meetings": () => ({ meetings: [] }),
  "GET /members/01M/prep": () => ({ prep: null, context: {} }),
  "GET /members/01M/promises": () => ({ promises: PROMISES }),
  "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
  "GET /work/members/01M/ratios": () => ({ ratios: [] }),
  "GET /meetings/mt1/talk": () => talk(),
};

describe("1:1 — promises", () => {
  it("prep shows what was agreed last time: open ones and the ones done since the last 1:1", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => meeting() });
    renderApp("/members/01M/meetings/mt1?step=prep");
    const last = await screen.findByRole("list", { name: "지난번 약속" });
    const rows = within(last).getAllByRole("listitem").map((li) => li.textContent ?? "");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toContain("리뷰 주기 공유");
    expect(rows[0]).toContain("Jira DES-88");
    expect(rows[1]).toContain("빈 화면 PR 같이 보기");
    expect(last.textContent).not.toContain("오래전에 끝난 약속");
    expect(last.textContent).not.toContain("리허설 잡기");
  });

  it("prep draws no 지난번 약속 section when there is none", async () => {
    stubApi({ ...base, "GET /meetings/mt1": () => meeting(), "GET /members/01M/promises": () => ({ promises: [] }) });
    renderApp("/members/01M/meetings/mt1?step=prep");
    await screen.findByRole("heading", { name: "팀원 안건" });
    expect(screen.queryByRole("heading", { name: "지난번 약속" })).toBeNull();
  });

  it("run lists this 1:1's promises, adds one with the meeting id, and checks a carried promise on the agenda", async () => {
    let added: unknown;
    const checks: string[] = [];
    stubApi({
      ...base,
      "GET /meetings/mt1": () => meeting(),
      "POST /members/01M/promises": (b) => { added = b; return promise("p6", { meetingId: "mt1", text: "온콜 순번 정하기" }); },
      "PUT /meetings/mt1/talk/checks/promise:p1": () => { checks.push("p1"); return undefined; },
    });
    renderApp("/members/01M/meetings/mt1?step=run");
    const made = await screen.findByRole("list", { name: "약속" });
    expect(within(made).getAllByRole("listitem").map((li) => li.textContent ?? "").join("|")).toMatch(/#design 에 리뷰 주기 올리기.*\|.*리허설 잡기/);
    const form = screen.getByRole("form", { name: "새 약속" });
    fireEvent.change(within(form).getByRole("textbox", { name: "약속" }), { target: { value: "온콜 순번 정하기" } });
    fireEvent.click(within(form).getByRole("button", { name: "추가" }));
    await waitFor(() => expect(added).toMatchObject({ owner: "member", text: "온콜 순번 정하기", meetingId: "mt1" }));

    const agenda = screen.getByRole("list", { name: "안건" });
    expect(screen.getByText("0 / 1")).toBeInTheDocument();
    fireEvent.click(within(agenda).getByRole("checkbox", { name: "약속: 리뷰 주기 공유" }));
    expect(await screen.findByText("1 / 1")).toBeInTheDocument();
    await waitFor(() => expect(checks).toEqual(["p1"]));
  });

  it("follow tracks this 1:1's open promises and puts them in the recap", async () => {
    stubApi({
      ...base,
      "GET /meetings/mt1": () => meeting({ status: "held", heldAt: "2026-12-03T00:00:00.000Z", rawNote: "- 크리틱 30분으로" }),
      "GET /meetings/mt1/talk": () => talk({ status: "held" }),
    });
    renderApp("/members/01M/meetings/mt1?step=follow");
    const track = await screen.findByRole("list", { name: "따라갈 것" });
    expect(within(track).getAllByRole("listitem")).toHaveLength(2);
    const recap = (await screen.findAllByLabelText("팀원에게 보낼 정리")).find((el) => el.tagName === "PRE");
    await waitFor(() => expect(recap?.textContent).toBe(
      `오늘 고마워요.\n- 크리틱 30분으로\n- ${MEMBER.displayName}: #design 에 리뷰 주기 올리기 (12/9(수)까지)\n- 나: 리허설 잡기`,
    ));
  });
});
