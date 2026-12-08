import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import type { TodayView } from "@/src/shared/api/signals";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER, portraitRoutes } from "./fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

const where = () => screen.getByTestId("where").textContent;
const today: TodayView = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] };

const ACTIVITY = {
  days: 30, from: "2026-11-01T00:00:00.000Z",
  items: [
    // 서울 시간으로는 12/1 00:30 — 날짜는 서울 기준(12/1)
    { source: "s", kind: "post", key: null, title: "PG 타임아웃 설정 질문", state: null, place: "#dev-backend", at: "2026-11-30T15:30:00.000Z", url: "https://example.test/s/1" },
    { source: "g", kind: "pr_merged", key: "#2207", title: "환불 재시도 수정", state: null, place: "team/pay", at: "2026-11-26T01:00:00.000Z", url: "https://example.test/pr/2207" },
    { source: "j", kind: "status", key: "PAY-412", title: "결제 타임아웃 조사", state: "진행 중", place: null, at: "2026-11-23T01:00:00.000Z", url: null },
    { source: "m", kind: "meeting", key: null, title: null, state: null, place: null, at: "2026-11-19T01:00:00.000Z", url: null },
    { source: "s", kind: "reply", key: null, title: null, state: null, place: null, at: "2026-11-18T01:00:00.000Z", url: null },
  ],
  sources: { slack: true, github: true, jira: true },
  gaps: ["dm", "jira_account", "others"],
};

function routes(activity: unknown = ACTIVITY) {
  return {
    ...portraitRoutes(),
    "GET /members/01M": () => MEMBER,
    "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
    "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
    "GET /members/01M/activity": () => activity,
    "GET /today": () => today,
  };
}

const rows = () => within(screen.getByRole("list", { name: "지난 30일 활동" })).getAllByRole("listitem").map((li) => li.textContent);

describe("활동 탭 ?tab=activity", () => {
  it("shows the 활동 panel: filters, one line per item with a Seoul M/D date, 1:1 emphasized, links in a new tab and 볼 수 없는 곳", async () => {
    stubApi(routes());
    renderApp("/members/01M?tab=activity", { extra: <Where /> });
    expect(await screen.findByRole("heading", { name: "활동" })).toBeInTheDocument();
    expect(screen.getByText("지난 30일 · 연결한 곳에서 읽음")).toBeInTheDocument();
    const filters = screen.getByRole("group", { name: "출처 거르기" });
    expect(within(filters).getAllByRole("button").map((b) => [b.textContent, b.getAttribute("aria-pressed")])).toEqual([
      ["전체", "true"], ["SSlack", "false"], ["G코드 호스트", "false"], ["JJira", "false"], ["11:1", "false"],
    ]);
    await waitFor(() => expect(rows()).toEqual([
      "S#dev-backend 에 글 · PG 타임아웃 설정 질문12/1",
      "G#2207 머지 · 환불 재시도 수정11/26",
      "JPAY-412 상태: 진행 중 · 결제 타임아웃 조사11/23",
      "11:111/19",
      "S스레드 답 · 원문 지움11/18",
    ]));
    const pr = screen.getByRole("link", { name: /#2207 머지/ });
    expect(pr).toHaveAttribute("href", "https://example.test/pr/2207");
    expect(pr).toHaveAttribute("target", "_blank");
    expect(screen.getByText("볼 수 없는 곳: DM(읽지 않음), Jira(이 팀원 계정 없음), Figma·Notion 등(연결 안 됨)")).toBeInTheDocument();
    // 옛 일 탭은 접힌 '더 보기 · 일 배분' 안 — 기본 접힘
    const more = screen.getByRole("button", { name: "더 보기 · 일 배분" });
    expect(more).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("heading", { name: "맡은 일" })).toBeNull();
  });

  it("filters by source through the address (?src=, push) and says 없음 when nothing is left", async () => {
    stubApi(routes({ ...ACTIVITY, items: ACTIVITY.items.filter((i) => i.source !== "j") }));
    renderApp(["/members/01M", "/members/01M?tab=activity"], { extra: <Where /> });
    fireEvent.click(within(await screen.findByRole("group", { name: "출처 거르기" })).getByRole("button", { name: "코드 호스트" }));
    await waitFor(() => expect(where()).toBe("/members/01M?tab=activity&src=g"));
    await waitFor(() => expect(rows()).toEqual(["G#2207 머지 · 환불 재시도 수정11/26"]));
    expect(screen.getByRole("button", { name: "코드 호스트" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "Jira" }));
    await waitFor(() => expect(where()).toBe("/members/01M?tab=activity&src=j"));
    expect(await screen.findByText("없음")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "전체" }));
    await waitFor(() => expect(where()).toBe("/members/01M?tab=activity"));
  });

  it("opens the old work tab under 더 보기 · 일 배분", async () => {
    stubApi({ ...routes(), "GET /members/01M": () => ({ ...MEMBER, jobFamily: "design" }) });
    renderApp("/members/01M?tab=activity", { extra: <Where /> });
    fireEvent.click(await screen.findByRole("button", { name: "더 보기 · 일 배분" }));
    expect(await screen.findByText("직군이 디자인이라 배분 대상이 아니에요")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "접기 · 일 배분" })).toHaveAttribute("aria-expanded", "true");
  });
});
