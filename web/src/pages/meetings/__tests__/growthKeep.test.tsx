import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Growth } from "@/src/shared/api/growth";
import type { MeetingView } from "@/src/shared/api/meetings";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";

// 1:1 후속 '성장 기록에 남기기'(시안 follow): 함께 보는 메모 줄 → 성장 기록 '해낸 것'.

const view: MeetingView = {
  meeting: {
    id: "mt1", memberId: "01M", scheduledAt: null, heldAt: "2026-12-03T00:00:00.000Z", status: "held", rawNote: "- 장애 회고를 직접 진행\n- 크리틱 30분으로", extractionState: "none",
    createdAt: "2026-11-20T00:00:00.000Z", updatedAt: "2026-11-20T00:00:00.000Z",
  },
  items: [], stateCandidates: [], lastCall: null, candidates: [],
  notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] },
};

const growth = (texts: string[]): Growth => ({
  quarter: "2026-Q4", from: "2026-10-01", to: "2026-12-31", goal: null, push: null,
  items: texts.map((text, i) => ({ id: `n${i}`, kind: "did", text, on: "2026-12-03", source: "m", origin: "note", axisKey: null })),
});

describe("1:1 follow — 성장 기록에 남기기", () => {
  it("lists shared-note lines, keeps one as 해낸 것 and marks it kept", async () => {
    const post = vi.fn(() => growth(["크리틱 30분으로", "장애 회고를 직접 진행"]));
    stubApi({
      "GET /members/01M": () => MEMBER,
      "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
      "GET /members/01M/state": () => ({ axes: [], checks: [], candidates: [], recencyDays: 21 }),
      "GET /members/01M/meetings": () => ({ meetings: [] }),
      "GET /members/01M/prep": () => ({ prep: null, context: {} }),
      "GET /members/01M/promises": () => ({ promises: [] }),
      "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
      "GET /work/members/01M/ratios": () => ({ ratios: [] }),
      "GET /meetings/mt1": () => view,
      "GET /meetings/mt1/talk": () => ({ meetingId: "mt1", status: "held", since: "2026-11-20", filled: { slack: 0, github: 0, jira: 0 },
        sources: { slack: true, github: true, jira: true }, gaps: [], sinceItems: [], topics: [], checks: [], privateNote: null }),
      "GET /members/01M/growth": () => growth(["크리틱 30분으로"]),
      "POST /members/01M/growth/notes": post,
    });
    renderApp("/members/01M/meetings/mt1?step=follow");
    const list = await screen.findByRole("list", { name: "성장 기록" });
    await waitFor(() => expect(within(list).getByText("남김 → 성장 기록")).toBeInTheDocument());
    fireEvent.click(within(list).getByRole("button", { name: "“장애 회고를 직접 진행” 성장 기록에 남기기" }));
    await waitFor(() => expect(post).toHaveBeenCalledWith({ kind: "did", text: "장애 회고를 직접 진행" }));
    expect(await screen.findByText("남겼어요 · 성장 기록")).toBeInTheDocument();
    await waitFor(() => expect(within(list).getAllByText("남김 → 성장 기록")).toHaveLength(2));
  });
});
