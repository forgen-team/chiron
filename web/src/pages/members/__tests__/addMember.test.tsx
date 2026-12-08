import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import type { Backfill } from "@/src/shared/api/activity";
import type { TodayView } from "@/src/shared/api/signals";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import { BACKFILL_POLL_MS } from "../AddMember";
import { fiveValueAxes, MEMBER, portraitRoutes } from "./fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

const where = () => screen.getByTestId("where").textContent;
const today: TodayView = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] };
const SYNCED = "2026-11-27T00:00:00.000Z";
const NEW = { ...MEMBER, displayName: "김민수", role: "백엔드 개발자", slackName: "U0MINSU01" };

const SUGGESTED = {
  enabled: true,
  syncedAt: SYNCED,
  people: [
    { id: "U0MINSU01", name: "김민수", displayName: "민수", title: "백엔드 개발자", mentionedByMe: 9, mentionedMe: 4 },
    { id: "U0JIEUN01", name: "이지은", mentionedByMe: 0, mentionedMe: 3 },
  ],
};

const RUNNING: Backfill = {
  state: "running", days: 30, requestedAt: SYNCED,
  steps: [
    { key: "slack", state: "done", count: 41 },
    { key: "github", state: "running", count: 0, reviews: 0 },
    { key: "jira", state: "off", count: 0 },
    { key: "drafts", state: "pending", count: 0 },
  ],
};

const DONE: Backfill = {
  ...RUNNING, state: "done",
  steps: [
    { key: "slack", state: "done", count: 41 },
    { key: "github", state: "done", count: 9, reviews: 14 },
    { key: "jira", state: "failed", count: 0, error: "jira_auth" },
    { key: "drafts", state: "done", count: 5 },
  ],
};

function routes(extra: Record<string, (body: unknown) => unknown> = {}) {
  return {
    ...portraitRoutes(),
    "GET /principles": () => ({ ackAt: "2026-11-20T00:00:00.000Z" }),
    "GET /members": () => ({ members: [] }),
    "GET /today": () => today,
    "GET /slack/people/suggested": () => SUGGESTED,
    "GET /members/01M": () => NEW,
    "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
    "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
    ...extra,
  };
}

const stepRows = (dialog: HTMLElement) =>
  within(within(dialog).getByRole("list", { name: "읽는 단계" })).getAllByRole("listitem").map((li) => li.textContent);

describe("팀원 추가 창 — 슬랙에서 고르기 → 30일 읽기 → 새 팀원 페이지", () => {
  it("adds from a row's [추가], shows the four reading steps, polls every 2s and replaces to the member when done", async () => {
    let sent: unknown;
    let backfill = RUNNING;
    stubApi(routes({
      "POST /members": (body) => { sent = body; return NEW; },
      "GET /members/01M/backfill": () => backfill,
    }));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      renderApp("/members?new=1", { extra: <Where /> });
      const pick = await screen.findByRole("dialog", { name: "팀원 추가" });
      expect(within(pick).getByText("슬랙에서 골라요. 내 채널·PR·Jira 에서 지난 8주를 바로 읽어 와요.")).toBeInTheDocument();
      const list = await within(pick).findByRole("list", { name: "자주 주고받은 사람" });
      fireEvent.click(within(list).getByRole("button", { name: "김민수 추가" }));
      await waitFor(() => expect(where()).toBe("/members?adding=01M"));
      expect(sent).toEqual({ displayName: "김민수", slackName: "U0MINSU01", role: "백엔드 개발자", aliases: ["민수"] });
      const progress = await screen.findByRole("dialog", { name: "김민수" });
      expect(within(progress).getByText("지난 8주 읽는 중")).toBeInTheDocument();
      await waitFor(() => expect(stepRows(progress)).toEqual([
        "✓슬랙 · 내 채널의 8주글 41개",
        "…코드 호스트 · PR 과 리뷰",
        "·Jira · 맡은 이슈연결 안 됨",
        "·읽은 것으로 성향 초안 만들기",
      ]));
      backfill = DONE;
      await act(async () => { await vi.advanceTimersByTimeAsync(BACKFILL_POLL_MS); });
      await waitFor(() => expect(where()).toBe("/members/01M"));
      expect(await screen.findByRole("heading", { level: 1, name: "김민수" })).toBeInTheDocument();
      expect(screen.queryByRole("dialog", { name: "김민수" })).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("shows done results and failures with a short reason (render of a finished step list)", async () => {
    stubApi(routes({ "GET /members/01M/backfill": () => ({ ...DONE, state: "running" }) }));
    renderApp("/members?adding=01M", { extra: <Where /> });
    const progress = await screen.findByRole("dialog", { name: "김민수" });
    await waitFor(() => expect(stepRows(progress)).toEqual([
      "✓슬랙 · 내 채널의 8주글 41개",
      "✓코드 호스트 · PR 과 리뷰PR 9 · 리뷰 14",
      "!Jira · 맡은 이슈못 읽었어요(Jira 토큰)",
      "✓읽은 것으로 성향 초안 만들기초안 5개",
    ]));
  });

  it("지금 열기 goes to the member page while still reading", async () => {
    stubApi(routes({ "GET /members/01M/backfill": () => RUNNING }));
    renderApp("/members?adding=01M", { extra: <Where /> });
    const progress = await screen.findByRole("dialog", { name: "김민수" });
    expect(within(progress).getByText("맥 수집기가 몇 분 뒤에 돌 수도 있어요. 먼저 열어도 읽기는 이어져요.")).toBeInTheDocument();
    fireEvent.click(within(progress).getByRole("button", { name: "지금 열기" }));
    await waitFor(() => expect(where()).toBe("/members/01M"));
  });

  it("closing the progress with Esc also goes to the member page", async () => {
    stubApi(routes({ "GET /members/01M/backfill": () => RUNNING }));
    renderApp("/members?adding=01M", { extra: <Where /> });
    const progress = await screen.findByRole("dialog", { name: "김민수" });
    fireEvent.keyDown(progress, { key: "Escape" });
    await waitFor(() => expect(where()).toBe("/members/01M"));
  });

  it("asks the principles first when not confirmed yet: [추가] stays off until checked, and sends principlesAck", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /principles": () => ({ ackAt: null }),
      "POST /members": (body) => { sent = body; return NEW; },
      "GET /members/01M/backfill": () => DONE,
    }));
    renderApp("/members?new=1", { extra: <Where /> });
    const pick = await screen.findByRole("dialog", { name: "팀원 추가" });
    const add = await within(pick).findByRole("button", { name: "이지은 추가" });
    expect(add).toBeDisabled();
    fireEvent.click(within(pick).getByLabelText("순위·점수 없이, 틀린 근거는 빼면서 쓰는 원칙을 확인했어요"));
    expect(add).toBeEnabled();
    fireEvent.click(add);
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(sent).toEqual({ displayName: "이지은", slackName: "U0JIEUN01", principlesAck: true });
  });

  describe("원칙 확인은 한 번만 (감사 r6 X8)", () => {
    const ACK = "순위·점수 없이, 틀린 근거는 빼면서 쓰는 원칙을 확인했어요";

    it("checked in the first window → '슬랙 없이 직접 적기' form does not ask again, and still sends principlesAck", async () => {
      let sent: unknown;
      stubApi(routes({
        "GET /principles": () => ({ ackAt: null }),
        "POST /members": (body) => { sent = body; return NEW; },
        "GET /members/01M/backfill": () => DONE,
      }));
      renderApp("/members?new=1", { extra: <Where /> });
      const pick = await screen.findByRole("dialog", { name: "팀원 추가" });
      fireEvent.click(await within(pick).findByLabelText(ACK));
      fireEvent.click(within(pick).getByRole("button", { name: "슬랙 없이 직접 적기" }));
      await waitFor(() => expect(where()).toBe("/members?new=form"));
      const form = await screen.findByRole("dialog", { name: "팀원 추가" });
      await within(form).findByLabelText("이름");
      expect(within(form).queryByLabelText(ACK)).toBeNull();
      fireEvent.change(within(form).getByLabelText("이름"), { target: { value: "Dana Fake" } });
      expect(within(form).getByRole("button", { name: "팀원 추가" })).toBeEnabled();
      fireEvent.click(within(form).getByRole("button", { name: "팀원 추가" }));
      await waitFor(() => expect(where()).toBe("/members/01M"));
      expect(sent).toMatchObject({ displayName: "Dana Fake", principlesAck: true });
    });

    it("not checked in the first window → the form asks (once), and [팀원 추가] waits for it", async () => {
      stubApi(routes({ "GET /principles": () => ({ ackAt: null }) }));
      renderApp("/members?new=1", { extra: <Where /> });
      const pick = await screen.findByRole("dialog", { name: "팀원 추가" });
      await within(pick).findByLabelText(ACK);
      fireEvent.click(within(pick).getByRole("button", { name: "슬랙 없이 직접 적기" }));
      const form = await screen.findByRole("dialog", { name: "팀원 추가" });
      fireEvent.change(await within(form).findByLabelText("이름"), { target: { value: "Dana Fake" } });
      expect(within(form).getAllByLabelText(ACK)).toHaveLength(1);
      expect(within(form).getByRole("button", { name: "팀원 추가" })).toBeDisabled();
    });

    it("already confirmed on the server → neither window asks", async () => {
      stubApi(routes());
      renderApp("/members?new=1", { extra: <Where /> });
      const pick = await screen.findByRole("dialog", { name: "팀원 추가" });
      await waitFor(() => expect(within(pick).queryByLabelText(ACK)).toBeNull());
      fireEvent.click(within(pick).getByRole("button", { name: "슬랙 없이 직접 적기" }));
      const form = await screen.findByRole("dialog", { name: "팀원 추가" });
      await within(form).findByLabelText("이름");
      expect(within(form).queryByLabelText(ACK)).toBeNull();
    });
  });

  it("marks people who are already members in search, and '슬랙 없이 직접 적기' opens the form, which also goes through the progress", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /slack/people?q=acme": () => ({
        enabled: true, syncedAt: SYNCED,
        people: [{ id: "U0JIEUN01", name: "이지은", email: "jieun@acme.test", memberId: "01X" }],
      }),
      "POST /members": (body) => { sent = body; return NEW; },
      "GET /members/01M/backfill": () => DONE,
    }));
    renderApp("/members?new=1", { extra: <Where /> });
    const pick = await screen.findByRole("dialog", { name: "팀원 추가" });
    fireEvent.change(await within(pick).findByLabelText("슬랙 사용자 검색"), { target: { value: "acme" } });
    const found = await within(pick).findByRole("list", { name: "찾은 슬랙 사용자" });
    expect(within(found).getByRole("link", { name: /이지은/ })).toHaveAttribute("href", "/members/01X");
    expect(within(found).queryByRole("button", { name: "이지은 추가" })).toBeNull();
    fireEvent.click(within(pick).getByRole("button", { name: "슬랙 없이 직접 적기" }));
    await waitFor(() => expect(where()).toBe("/members?new=form"));
    const form = await screen.findByRole("dialog", { name: "팀원 추가" });
    fireEvent.change(within(form).getByLabelText("이름"), { target: { value: "박하나" } });
    fireEvent.change(within(form).getByLabelText("Jira 계정 (선택)"), { target: { value: "hana@example.test" } });
    fireEvent.click(within(form).getByRole("button", { name: "팀원 추가" }));
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(sent).toEqual({ displayName: "박하나", meetingCadenceDays: 14, jiraAccount: "hana@example.test" });
  });

  it("offers to turn on the Slack people list when it is off (same offer as before)", async () => {
    stubApi(routes({ "GET /slack/people/suggested": () => ({ enabled: false, syncedAt: null, people: [] }) }));
    renderApp("/members?new=1", { extra: <Where /> });
    const pick = await screen.findByRole("dialog", { name: "팀원 추가" });
    expect(await within(pick).findByRole("group", { name: "슬랙 사람 목록·호출 횟수" })).toBeInTheDocument();
    expect(within(pick).getByRole("button", { name: "슬랙 없이 직접 적기" })).toBeInTheDocument();
  });
});
