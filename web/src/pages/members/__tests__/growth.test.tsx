import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Growth } from "@/src/shared/api/growth";
import type { TodayView } from "@/src/shared/api/signals";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import { growthMarkdown, slashDay } from "../Growth";
import { MEMBER, portraitRoutes } from "./fixtures";

const today: TodayView = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] };

const GROWTH: Growth = {
  quarter: "2026-Q4", from: "2026-10-01", to: "2026-12-31",
  goal: { title: "결제 설계 리뷰 주도", body: "분기 안에 두 번", updatedAt: "2026-11-20T00:00:00Z" },
  push: { title: "설계 리뷰를 맡겨 보기", body: "작은 기능부터" },
  items: [
    { id: "n1", kind: "thx", text: "온콜 도와줘서 고맙다는 말", on: "2026-11-30", source: "m", origin: "note", axisKey: null },
    { id: "e1", kind: "did", text: "범위가 열린 일을 흐름도부터 공유", on: "2026-11-20", source: "s", origin: "evidence", axisKey: "intake" },
    { id: "e2", kind: "hard", text: "리뷰 요청을 이틀 넘게 미룸", on: "2026-10-05", source: "m", origin: "evidence", axisKey: "feedback" },
  ],
};

let writeText: ReturnType<typeof vi.fn>;
beforeEach(() => {
  writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
});

function routes(growth: Growth, extra: Record<string, (body: unknown) => unknown> = {}) {
  return {
    ...portraitRoutes(),
    "GET /members/01M": () => MEMBER,
    "GET /members/01M/growth": () => growth,
    "GET /today": () => today,
    ...extra,
  };
}

const column = (name: string) => within(screen.getByRole("region", { name })).queryAllByRole("listitem").map((li) => li.textContent);

describe("성장 기록 탭 ?tab=growth", () => {
  it("shows the goal as the heading, this quarter, three columns by kind, and copies Markdown to the clipboard only", async () => {
    stubApi(routes(GROWTH));
    renderApp("/members/01M?tab=growth");
    expect(await screen.findByRole("heading", { name: "결제 설계 리뷰 주도" })).toBeInTheDocument();
    expect(screen.getByText("이번 분기")).toBeInTheDocument();
    expect(screen.getByText("분기 안에 두 번")).toBeInTheDocument();
    expect(within(screen.getByRole("navigation", { name: "팀원 탭" })).getByRole("link", { name: "성장 기록" })).toHaveAttribute("aria-current", "page");
    expect(column("받은 감사")).toEqual(["1온콜 도와줘서 고맙다는 말 11/30빼기"]);
    expect(column("해낸 것")).toEqual(["S범위가 열린 일을 흐름도부터 공유 11/20"]);
    expect(column("어려웠던 것")).toEqual(["1리뷰 요청을 이틀 넘게 미룸 10/5"]);

    fireEvent.click(screen.getByRole("button", { name: "마크다운 복사" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(
      "# 지은 — 결제 설계 리뷰 주도\n\n## 받은 감사\n- 온콜 도와줘서 고맙다는 말 (11/30)\n\n## 해낸 것\n- 범위가 열린 일을 흐름도부터 공유 (11/20)\n\n## 어려웠던 것\n- 리뷰 요청을 이틀 넘게 미룸 (10/5)"));
    expect(await screen.findByText("복사했어요")).toBeInTheDocument();
  });

  it("falls back to 밀어줄 방향 without a goal, then saves it as this quarter's goal", async () => {
    const put = vi.fn((body: unknown) => ({ ...GROWTH, goal: { ...(body as { title: string; body: string }), updatedAt: "2026-12-03T00:00:00Z" } }));
    stubApi(routes({ ...GROWTH, goal: null, items: [] }, { "PUT /members/01M/growth": put }));
    renderApp("/members/01M?tab=growth");
    expect(await screen.findByRole("heading", { name: "설계 리뷰를 맡겨 보기" })).toBeInTheDocument();
    expect(screen.getByText("사람 탭의 밀어줄 방향이에요")).toBeInTheDocument();
    expect(column("받은 감사")).toEqual([]);
    expect(within(screen.getByRole("region", { name: "받은 감사" })).getByText("—")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "이번 분기 목표 정하기" }));
    const form = screen.getByRole("form", { name: "이번 분기 목표" });
    expect(within(form).getByLabelText("목표")).toHaveValue("설계 리뷰를 맡겨 보기");
    fireEvent.change(within(form).getByLabelText("목표"), { target: { value: "설계 리뷰 직접 이끌기" } });
    fireEvent.click(within(form).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(put).toHaveBeenCalledWith({ title: "설계 리뷰 직접 이끌기", body: "작은 기능부터" }));
    expect(await screen.findByRole("heading", { name: "설계 리뷰 직접 이끌기" })).toBeInTheDocument();
  });

  it("shows 아직 성장 목표 없음 with neither, and 기록 더하기 posts the chosen column", async () => {
    const post = vi.fn((body: unknown) => ({ ...GROWTH, goal: null, push: null,
      items: [{ id: "n2", ...(body as { kind: "thx"; text: string }), on: "2026-12-03", source: "m", origin: "note", axisKey: null }] }));
    stubApi(routes({ ...GROWTH, goal: null, push: null, items: [] }, { "POST /members/01M/growth/notes": post }));
    renderApp("/members/01M?tab=growth");
    expect(await screen.findByRole("heading", { name: "아직 성장 목표 없음" })).toBeInTheDocument();
    expect(screen.getByText("같이 정하기.")).toBeInTheDocument();

    const form = screen.getByRole("form", { name: "기록 더하기" });
    fireEvent.click(within(form).getByRole("button", { name: "더하기" }));
    expect(await within(form).findByText("있었던 일을 먼저 적어 주세요")).toBeInTheDocument();
    expect(post).not.toHaveBeenCalled();
    fireEvent.change(within(form).getByLabelText("있었던 일"), { target: { value: "장애 회고 진행" } });
    fireEvent.click(within(form).getByRole("button", { name: "더하기" }));
    await waitFor(() => expect(post).toHaveBeenCalledWith({ kind: "did", text: "장애 회고 진행" }));
    await waitFor(() => expect(column("해낸 것")).toEqual(["1장애 회고 진행 12/3빼기"]));
  });
});

describe("growthMarkdown", () => {
  it("keeps an empty column as its heading", () => {
    expect(growthMarkdown("민수", "런북 주인", [], (k) => k)).toBe("# 민수 — 런북 주인\n\n## thx\n\n\n## did\n\n\n## hard\n");
    expect(slashDay("2026-01-09")).toBe("1/9");
  });
});
