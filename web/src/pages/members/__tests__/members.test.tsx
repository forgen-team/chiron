import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { TOAST_MS } from "@forgen-team/ui";
import { renderApp } from "@/src/test-utils/renderApp";
import type { TodayView } from "@/src/shared/api/signals";
import type { AxisCard, Member } from "@/src/shared/api/team";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { rememberSection } from "@/src/app/sections";
import { card, fiveValueAxes, MEMBER, portraitRoutes } from "./fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const where = () => screen.getByTestId("where").textContent;
const T0 = "2026-11-26T00:00:00.000Z";

function today(over: Partial<TodayView> = {}): TodayView {
  return { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [], ...over };
}

const SIGNAL = {
  id: "s1", memberId: "01M", memberName: "지은", rule: "delay_streak", ruleLabel: "일정 밀림", title: "추정보다 늦은 일이 이어져요",
  basis: ["「결제」 90% 범위 넘김"], nextStep: "면담에서 물어보기", occurredAt: T0, state: "open" as const, ackLabel: "다룸", previousDismissReason: null,
};

const COUNTS = today({
  signals: [SIGNAL],
  candidates: [{ memberId: "01M", memberName: "지은", total: 3, bySource: { meeting: 2, slack: 1, rehearsal: 0, check: 0 } }],
});

/** 단독판 페이지 동작(좁은 화면): 첫 아이콘 + ⋯ "더 보기". */
async function pageAction(name: string) {
  fireEvent.click(await screen.findByRole("button", { name: "더 보기" }));
  fireEvent.click(within(await screen.findByRole("menu", { name: "더 보기" })).getByRole("menuitem", { name }));
}

describe("팀원 목록 /members", () => {
  it("shows role · next meeting · candidates · signals (0 left out) and a meeting icon per row", async () => {
    const planned = { ...MEMBER, nextMeetingAt: "2026-12-02T00:00:00.000Z" };
    const quiet = { ...MEMBER, id: "a", displayName: "민수", role: null };
    stubApi({ "GET /members": () => ({ members: [quiet, planned] }), "GET /today": () => COUNTS });
    renderAt("/members");
    const list = await screen.findByRole("list", { name: "함께 일하는 사람" });
    await waitFor(() => expect(within(list).getAllByRole("link").map((a) => a.textContent)).toEqual([
      "민수다음 면담 없음", "지은백엔드 · 다음 면담 12/2(수) · 근거 후보 3 · 신호 1",
    ]));
    expect(within(list).getAllByRole("link")[1]).toHaveAttribute("href", "/members/01M");
    fireEvent.click(within(list).getByRole("button", { name: "지은 면담" }));
    await waitFor(() => expect(where()).toMatch(/^\/members\/01M\/meetings\//));
  });

  it("filters by name and switches to people we no longer work with (replace, no 면담 icon, ⋯ only)", async () => {
    const gone = { ...MEMBER, id: "g", displayName: "하늘", role: null, archivedAt: "2026-10-01T00:00:00.000Z" };
    stubApi({ "GET /members": () => ({ members: [{ ...MEMBER, id: "a", displayName: "민수" }, MEMBER, gone] }), "GET /today": () => today() });
    renderAt("/members");
    const list = await screen.findByRole("list", { name: "함께 일하는 사람" });
    fireEvent.change(screen.getByLabelText("이름 검색"), { target: { value: "지" } });
    await waitFor(() => expect(within(list).getAllByRole("link").map((a) => a.textContent)).toEqual(["지은백엔드 · 다음 면담 없음"]));
    fireEvent.change(screen.getByLabelText("이름 검색"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "필터" }));
    fireEvent.click(await screen.findByRole("checkbox", { name: "함께 일하지 않게 된 사람" }));
    await waitFor(() => expect(where()).toBe("/members?show=archived"));
    // 걸린 필터 수는 트리거에 보인다(시트를 닫으면 드러난다).
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: /닫기/ }));
    expect(await screen.findByRole("button", { name: "필터 1" })).toBeInTheDocument();
    const archived = await screen.findByRole("list", { name: "함께 일하지 않게 된 사람" });
    expect(within(archived).getAllByRole("link").map((a) => a.textContent)).toEqual(["하늘10/1부터"]);
    expect(within(archived).queryByRole("button", { name: "하늘 면담" })).toBeNull();
    fireEvent.click(within(archived).getByRole("button", { name: "하늘 더 보기" }));
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["되돌리기", "팀원 삭제"]);
  });

  it("deletes a member from the list row ⋯ in three presses: ⋯ → 팀원 삭제 → 삭제, with 되돌리기 before it really goes", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let deleted = 0;
      stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(), "DELETE /members/01M": () => { deleted++; return undefined; } });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["함께 일하지 않게 됨", "팀원 삭제"]);
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      const dialog = await screen.findByRole("alertdialog", { name: "'지은' 삭제" });
      expect(dialog).toHaveTextContent("기록을 남기려면 '함께 일하지 않게 됨'을 쓰세요."); // 보관과 삭제의 차이 한 줄
      expect(within(dialog).queryByRole("textbox")).toBeNull(); // 이름 입력 없음
      fireEvent.click(within(dialog).getByRole("button", { name: "삭제" }));
      await waitFor(() => expect(screen.queryByRole("link", { name: /지은/ })).toBeNull()); // 바로 숨김
      expect(await screen.findByText("지은 님을 삭제했어요")).toBeInTheDocument();
      expect(deleted).toBe(0); // 되돌리기를 기다리는 동안은 아직 안 지움
      await act(async () => { vi.advanceTimersByTime(10_000); });
      await waitFor(() => expect(deleted).toBe(1));
    } finally {
      vi.useRealTimers();
    }
  });

  it("a member waiting to be deleted stays hidden everywhere in the app (refetch, today), and in another tab via storage", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(), "DELETE /members/01M": () => undefined });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      await waitFor(() => expect(screen.queryByRole("link", { name: /지은/ })).toBeNull());
      // 서버는 아직 지은을 돌려주지만(지우기 전) 다시 읽어도 숨김 — 다른 탭이 볼 localStorage 에도 있다
      expect(JSON.parse(window.localStorage.getItem("chiron.pendingDeletes") ?? "[]")).toMatchObject([{ id: "01M", name: "지은" }]);
      const { listMembers } = await import("@/src/shared/api/team");
      expect(await listMembers()).toEqual([]);
    } finally {
      vi.useRealTimers();
    }
  });

  // qa 58860(키보드로 토스트를 14초 멈춤): 다른 탭의 감시자가 20초에 "서버에 아직 있다 → 지우지 못했다"로 보고 숨김을 풀어
  // 이 탭 목록에도 다시 보였다. 토스트를 띄운 탭이 "아직 기다리는 중" 신호를 남기는 동안에는 숨김이 유지된다.
  it("while the toast is paused past 20s the member stays hidden through refetches; 되돌리기 shows it again", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let deleted = 0;
      stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(), "GET /members/01M": () => MEMBER, "DELETE /members/01M": () => { deleted++; return undefined; } });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      const region = (await screen.findByRole("button", { name: "되돌리기" })).closest("[role=status]")!;
      fireEvent.pointerEnter(region);
      for (let i = 0; i < 8; i++) {
        await act(async () => { vi.advanceTimersByTime(5_000); });
        // 다시 읽기(다른 탭의 바뀜 알림 → 팀원·오늘을 다시 읽음)
        await act(async () => { window.dispatchEvent(new StorageEvent("storage", { key: "chiron.pendingDeletes" })); });
      }
      expect(screen.queryByRole("link", { name: /지은/ })).toBeNull();
      expect(document.body.textContent).not.toContain("지은 님을 지우지 못했어요");
      expect(deleted).toBe(0);
      fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
      expect(await screen.findByRole("link", { name: /지은/ })).toBeInTheDocument();
      await act(async () => { vi.advanceTimersByTime(15_000); });
      expect(deleted).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });

  it("another tab: a waiting delete whose owner tab is still alive is not judged failed; once the owner goes quiet it is", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const old = Date.now() - 60_000;
      window.localStorage.setItem("chiron.pendingDeletes", JSON.stringify([{ id: "01M", name: "지은", at: old }]));
      window.localStorage.setItem("chiron.pendingDeletes.alive", JSON.stringify({ "01M": Date.now() }));
      stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(), "GET /members/01M": () => MEMBER });
      renderAt("/members");
      await new Promise((r) => setTimeout(r, 300)); // 되돌리기 창(20초)은 이미 지났다 — 바로 확인하러 간다
      await act(async () => { vi.advanceTimersByTime(5_000); });
      expect(document.body.textContent).not.toContain("지은 님을 지우지 못했어요");
      expect(screen.queryByRole("link", { name: /지은/ })).toBeNull();
      // 주인 탭이 닫혀 신호가 끊기면(15초) 그때 확인한다
      await act(async () => { vi.advanceTimersByTime(20_000); });
      await waitFor(() => expect(document.body.textContent).toContain("지은 님을 지우지 못했어요"), { timeout: 4000 });
    } finally {
      vi.useRealTimers();
    }
  });

  it("if the delete fails it shows the member again with 지우지 못했어요 [다시 지우기]", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let calls = 0;
      stubApi({
        "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(),
        "DELETE /members/01M": () => { calls++; return calls === 1 ? new Reply(503, { error: { code: "UNAVAILABLE", message: "잠시 뒤", requestId: "t" } }) : undefined; },
      });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      await waitFor(() => expect(screen.queryByRole("link", { name: /지은/ })).toBeNull()); // 확인이 끝나 숨긴 뒤에 시간을 보낸다
      await act(async () => { vi.advanceTimersByTime(10_000); });
      await new Promise((r) => setTimeout(r, 300));
      // 오류 토스트는 글이 여러 요소로 나뉘어 그려진다 — 본문 글로 확인
      await waitFor(() => expect(document.body.textContent).toContain("지은 님을 지우지 못했어요"), { timeout: 4000 });
      expect(await screen.findByRole("link", { name: /지은/ })).toBeInTheDocument(); // 다시 보임
      expect(window.localStorage.getItem("chiron.pendingDeletes")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "다시 지우기" }));
      await waitFor(() => expect(calls).toBe(2));
    } finally {
      vi.useRealTimers();
    }
  });

  it("reopened after the page closed mid-wait: if the member is still on the server, 지우지 못했어요 [다시 지우기]; if gone, quietly done", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const old = Date.now() - 60_000;
      window.localStorage.setItem("chiron.pendingDeletes", JSON.stringify([{ id: "01M", name: "지은", at: old }, { id: "gone", name: "하늘", at: old }]));
      stubApi({
        "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(),
        "GET /members/01M": () => MEMBER,
        "GET /members/gone": () => new Reply(404, { error: { code: "NOT_FOUND", message: "없음", requestId: "t" } }),
      });
      renderAt("/members");
      await new Promise((r) => setTimeout(r, 300)); // 되돌리기 창이 이미 지난 대기 삭제 — 바로 확인한다
      // 오류 토스트는 글이 여러 요소로 나뉘어 그려진다 — 본문 글로 확인
      await waitFor(() => expect(document.body.textContent).toContain("지은 님을 지우지 못했어요"), { timeout: 4000 });
      expect(document.body.textContent).not.toContain("하늘 님을 지우지 못했어요");
      await waitFor(() => expect(window.localStorage.getItem("chiron.pendingDeletes")).toBeNull());
      expect(await screen.findByRole("link", { name: /지은/ })).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("되돌리기 keeps the member: nothing is deleted", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let deleted = 0;
      stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(), "DELETE /members/01M": () => { deleted++; return undefined; } });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      fireEvent.click(await screen.findByRole("button", { name: "되돌리기" }));
      await act(async () => { vi.advanceTimersByTime(15_000); });
      expect(deleted).toBe(0);
      expect(await screen.findByRole("link", { name: /지은/ })).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  // 손이 토스트 위에 있으면 키트 토스트는 멈춘다(pauseOnInteraction). 그동안 10초가 지나도 지우지 않고,
  // [되돌리기]를 누르면 팀원이 남는다(qa r3: 몇 초 머문 뒤 누른 되돌리기가 먹지 않았다).
  it("되돌리기 still works after the pointer rested on the toast past 10s", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let deleted = 0;
      stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(), "DELETE /members/01M": () => { deleted++; return undefined; } });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      const undo = await screen.findByRole("button", { name: "되돌리기" });
      fireEvent.pointerEnter(undo.closest("[role=status]")!);
      await act(async () => { vi.advanceTimersByTime(12_000); });
      fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
      await act(async () => { vi.advanceTimersByTime(15_000); });
      expect(deleted).toBe(0);
      expect(await screen.findByRole("link", { name: /지은/ })).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  // 멈췄던 토스트가 다시 흘러 끝나면(마우스를 뗀 뒤 10초) 그때 지운다 — 멈춘 동안에는 지우지 않는다.
  // 31 G7: 키보드만으로 되돌리기 — F8 로 [되돌리기]에 가고(그동안 토스트가 사라지지 않음), Esc 로 원래 자리에 돌아온다(키트 ui beta.36).
  it("keyboard: F8 jumps to 되돌리기 without the toast running out, Esc returns focus, Enter on 되돌리기 keeps the member", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let deleted = 0;
      const other = { ...MEMBER, id: "02M", displayName: "하늘" };
      stubApi({ "GET /members": () => ({ members: [MEMBER, other] }), "GET /today": () => today(), "DELETE /members/01M": () => { deleted++; return undefined; } });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(within(screen.getByRole("menu", { name: "지은 더 보기" })).getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      const undo = await screen.findByRole("button", { name: "되돌리기" });
      const origin = screen.getByRole("link", { name: /하늘/ });
      origin.focus();
      fireEvent.keyDown(origin, { key: "F8" });
      expect(document.activeElement).toBe(undo);
      await act(async () => { vi.advanceTimersByTime(15_000); });
      expect(screen.getByRole("button", { name: "되돌리기" })).toBe(undo); // 포커스가 있는 동안 멈춤
      expect(deleted).toBe(0);
      fireEvent.keyDown(undo, { key: "Escape" });
      expect(document.activeElement).toBe(origin);
      fireEvent.keyDown(origin, { key: "F8" });
      expect(document.activeElement).toBe(undo);
      fireEvent.click(undo); // 버튼에서 Enter = click
      expect(await screen.findByRole("link", { name: /지은/ })).toBeInTheDocument();
      await act(async () => { vi.advanceTimersByTime(15_000); });
      expect(deleted).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });

  it("deletes only once the paused toast resumes and runs out", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let deleted = 0;
      stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /today": () => today(), "DELETE /members/01M": () => { deleted++; return undefined; } });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      const region = (await screen.findByRole("button", { name: "되돌리기" })).closest("[role=status]")!;
      fireEvent.pointerEnter(region);
      await act(async () => { vi.advanceTimersByTime(30_000); });
      expect(deleted).toBe(0);
      fireEvent.pointerLeave(region);
      await act(async () => { vi.advanceTimersByTime(TOAST_MS.withAction + 1_000); });
      await waitFor(() => expect(deleted).toBe(1));
    } finally {
      vi.useRealTimers();
    }
  });

  it("says why the list is empty", async () => {
    stubApi({ "GET /members": () => ({ members: [] }), "GET /today": () => today() });
    renderAt("/members");
    expect(await screen.findByText("아직 팀원이 없어요")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: "팀원 추가" }).some((a) => a.getAttribute("href") === "/members?new=1")).toBe(true);
    expect(await screen.findByText("chiron --demo")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "필터" }));
    fireEvent.click(await screen.findByRole("checkbox", { name: "함께 일하지 않게 된 사람" }));
    expect(await screen.findByText("함께 일하지 않게 된 사람이 없어요")).toBeInTheDocument();
  });

  it("tells a load failure apart from an empty list", async () => {
    stubApi({});
    renderAt("/members");
    expect(await screen.findByRole("alert")).toHaveTextContent("팀원 목록을 불러오지 못했어요");
  });

  it("shows the 성향 table (?view=axes) and opens a member from a row", async () => {
    const axes = fiveValueAxes().map((a) => ({ key: a.key, label: a.label, confidence: a.confidence }));
    stubApi({
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /today": () => today({ coverage: [{ memberId: "01M", memberName: "지은", axes }] }),
      "GET /members/01M": () => MEMBER,
    });
    renderAt("/members");
    fireEvent.click(await screen.findByRole("radio", { name: "성향 표" }));
    await waitFor(() => expect(where()).toBe("/members?view=axes"));
    const table = await screen.findByRole("table", { name: "성향 표" });
    expect(within(table).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["팀원", ...axes.map((a) => a.label)]);
    const row = within(table).getAllByRole("row")[1];
    expect(row).toHaveTextContent("지은중간충돌낮음모름모름높음");
    fireEvent.click(within(row).getByText("지은"));
    await waitFor(() => expect(where()).toBe("/members/01M"));
  });

  it("adds a member from the side panel only after the principles check, then replaces to the member", async () => {
    const sent: Record<string, unknown> = {};
    stubApi({
      "GET /principles": () => ({ ackAt: null }),
      "GET /members": () => ({ members: [] }),
      "GET /today": () => today(),
      "POST /members": (body) => { sent.member = body; return MEMBER; },
      "POST /pseudonyms": () => { sent.extra = "별칭을 따로 보냄"; return {}; },
      "PATCH /members/01M": () => { sent.extra = "슬랙 ID 를 따로 보냄"; return MEMBER; },
      "GET /members/01M": () => MEMBER,
      "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
      "GET /members/01M/backfill": () => ({ state: "done", days: 30, requestedAt: null, steps: [] }),
    });
    renderAt("/members?new=form");
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    fireEvent.change(within(panel).getByLabelText("이름"), { target: { value: "지은" } });
    fireEvent.change(within(panel).getByLabelText("부르는 이름·별칭 (선택)"), { target: { value: "지니" } });
    fireEvent.change(within(panel).getByLabelText("역할"), { target: { value: "백엔드" } });
    fireEvent.click(within(panel).getByRole("button", { name: "슬랙 연결 (선택)" }));
    fireEvent.change(within(panel).getByLabelText("슬랙 사용자 ID (선택)"), { target: { value: "U01" } });
    const submit = within(panel).getByRole("button", { name: "팀원 추가" });
    expect(submit).toBeDisabled();
    // 원칙 확인 여부를 다 읽은 뒤에 묻는다(이미 확인한 사람에게 확인란이 잠깐 비치지 않게 — 감사 r6 X8)
    fireEvent.click(await within(panel).findByLabelText("순위·점수 없이, 틀린 근거는 빼면서 쓰는 원칙을 확인했어요"));
    fireEvent.click(submit);
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(sent).toEqual({
      // 팀원·별칭·슬랙 ID 가 한 요청 — 따로 보내는 호출이 없다.
      member: { displayName: "지은", role: "백엔드", meetingCadenceDays: 14, slackName: "U01", aliases: ["지니"], principlesAck: true },
    });
  });

  it("a failed add keeps the panel open and a retry sends one more request only — no second member from the first try", async () => {
    const calls: unknown[] = [];
    stubApi({
      "GET /principles": () => ({ ackAt: "2026-11-20T00:00:00.000Z" }),
      "GET /members": () => ({ members: [] }),
      "GET /today": () => today(),
      "POST /members": (body) => {
        calls.push(body);
        return calls.length === 1
          ? new Reply(400, { error: { code: "BAD_REQUEST", message: "이미 다른 팀원(김지은)의 이름으로 쓰고 있어요: 지은", requestId: "t" } })
          : MEMBER;
      },
      "POST /pseudonyms": () => { throw new Error("별칭은 팀원과 함께 가야 한다"); },
      "GET /members/01M": () => MEMBER,
      "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
      "GET /members/01M/backfill": () => ({ state: "done", days: 30, requestedAt: null, steps: [] }),
    });
    renderAt("/members?new=form");
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    await waitFor(() => expect(within(panel).queryByLabelText(/원칙을 확인했어요/)).toBeNull());
    fireEvent.change(within(panel).getByLabelText("이름"), { target: { value: "한지은" } });
    fireEvent.change(within(panel).getByLabelText("부르는 이름·별칭 (선택)"), { target: { value: "지은" } });
    fireEvent.click(within(panel).getByRole("button", { name: "팀원 추가" }));
    expect(await within(panel).findByText("이미 다른 팀원(김지은)의 이름으로 쓰고 있어요: 지은")).toBeInTheDocument();
    expect(where()).toBe("/members?new=form");
    fireEvent.change(within(panel).getByLabelText("부르는 이름·별칭 (선택)"), { target: { value: "" } });
    fireEvent.click(within(panel).getByRole("button", { name: "팀원 추가" }));
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(calls).toHaveLength(2);
    expect(calls[1]).toEqual({ displayName: "한지은", meetingCadenceDays: 14 });
  });

  it("does not ask the principles again once confirmed, and sends the picked job family", async () => {
    let sent: unknown;
    stubApi({
      "GET /principles": () => ({ ackAt: "2026-11-20T00:00:00.000Z" }),
      "GET /members": () => ({ members: [] }),
      "GET /today": () => today(),
      "POST /members": (body) => { sent = body; return MEMBER; },
      "GET /members/01M": () => MEMBER,
      "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
      "GET /members/01M/backfill": () => ({ state: "done", days: 30, requestedAt: null, steps: [] }),
    });
    renderAt("/members?new=form");
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    await waitFor(() => expect(within(panel).queryByLabelText(/원칙을 확인했어요/)).toBeNull());
    fireEvent.change(within(panel).getByLabelText("이름"), { target: { value: "지은" } });
    fireEvent.click(within(panel).getByRole("combobox", { name: "직군" }));
    fireEvent.click(await screen.findByRole("option", { name: "개발" }));
    fireEvent.click(within(panel).getByRole("button", { name: "팀원 추가" }));
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(sent).toEqual({ displayName: "지은", meetingCadenceDays: 14, jobFamily: "dev" });
  });
});

const detail = (axes: () => AxisCard[] = fiveValueAxes) => ({
  ...portraitRoutes(),
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: axes() }),
  "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
  "GET /today": () => COUNTS,
});

describe("팀원 화면 /members/:id", () => {
  it("shows the summary line with links (0 left out) and the v5 tabs 사람·1:1·활동·약속, 사람 by default", async () => {
    stubApi({ ...detail(), "GET /members/01M": () => ({ ...MEMBER, nextMeetingAt: "2026-12-02T00:00:00.000Z" }) });
    renderAt("/members/01M");
    expect(await screen.findByRole("heading", { level: 1, name: "지은" })).toBeInTheDocument();
    const summary = screen.getByLabelText("요약");
    await waitFor(() => expect(summary).toHaveTextContent("백엔드 · 다음 면담 12/2(수) · 근거 후보 3 · 신호 1"));
    expect(within(summary).getByRole("link", { name: "다음 면담 12/2(수)" })).toHaveAttribute("href", "/members/01M/meetings/next");
    expect(within(summary).getByRole("link", { name: "근거 후보 3" })).toHaveAttribute("href", "/review?member=01M");
    expect(within(summary).getByRole("link", { name: "신호 1" })).toHaveAttribute("href", "/members/01M"); // 사람 탭 맨 위 요즘 변화
    const tabs = screen.getByRole("navigation", { name: "팀원 탭" });
    expect(within(tabs).getAllByRole("link").map((a) => a.textContent)).toEqual(["사람", "1:1", "활동", "약속", "성장 기록"]);
    expect(await screen.findByRole("list", { name: "성향" })).toBeInTheDocument();
    fireEvent.click(within(tabs).getByRole("link", { name: "활동" }));
    await waitFor(() => expect(where()).toBe("/members/01M?tab=activity"));
  });

  it("opens the tab named in the address: ?tab=oo goes to the 1:1 tab, and tab clicks stay in the address for back and shared links (r6 Y10)", async () => {
    stubApi({ ...detail(), "GET /members/01M/prep": () => ({ prep: { meetingId: "mt1", scheduledAt: null, createdAt: T0, questions: [{ scenarioId: "q" }], observations: [] }, context: {} }) });
    const { router } = renderAt("/members/01M?tab=promises");
    const tabs = await screen.findByRole("navigation", { name: "팀원 탭" });
    expect(within(tabs).getByRole("link", { name: "약속" })).toHaveAttribute("aria-current", "page");
    fireEvent.click(within(tabs).getByRole("link", { name: "활동" }));
    await waitFor(() => expect(where()).toBe("/members/01M?tab=activity"));
    await act(async () => { await router.navigate(-1); });
    await waitFor(() => expect(where()).toBe("/members/01M?tab=promises"));
    await act(async () => { await router.navigate("/members/01M?tab=oo"); });
    await waitFor(() => expect(where()).toBe("/members/01M/meetings/mt1?step=prep"));
  });

  it("a member address opened directly starts from 이번 주; opened from a section inside the app, it keeps that section (r6 Y4)", async () => {
    stubApi({ ...detail(), "GET /members": () => ({ members: [MEMBER] }) });
    const sections = () => screen.getByRole("navigation", { name: "chiron 섹션" });
    const first = renderAt("/members/01M");
    const path = await screen.findByRole("navigation", { name: "현재 위치" });
    await waitFor(() => expect(path).toHaveTextContent("이번 주›지은›사람"));
    expect(within(sections()).getByRole("link", { name: /이번 주/ })).toHaveAttribute("aria-current", "page");
    expect(within(sections()).getByRole("link", { name: "연결" })).not.toHaveAttribute("aria-current");
    first.unmount();

    const { router } = renderAt("/members");
    await screen.findAllByRole("link", { name: /지은/ });
    await act(async () => { await router.navigate("/members/01M"); });
    await waitFor(() => expect(screen.getByRole("navigation", { name: "현재 위치" })).toHaveTextContent("팀원›지은›사람"));
  });

  it("lists six 성향 with the confidence word and a hypothesis line, never a score", async () => {
    stubApi(detail());
    renderAt("/members/01M");
    const list = await screen.findByRole("list", { name: "성향" });
    const rows = within(list).getAllByRole("listitem");
    expect(within(rows[1]).getByRole("link", { name: "근거 보기" })).toHaveAttribute("href", "/members/01M?axis=blocked");
    expect(rows[0]).toHaveTextContent("일 받는 방식");
    expect(rows[0]).toHaveTextContent("일 받는 방식 가설");
    expect(rows[0]).toHaveTextContent("중간");
    expect(rows[3]).toHaveTextContent("다음 면담에서 물어보기");
    expect(rows[1]).toHaveTextContent("충돌");
    expect(list.textContent).not.toMatch(/점수|순위/);
    expect(screen.getByRole("link", { name: "요약 보기" })).toHaveAttribute("href", "/members/01M/summary");
  });

  it("says 아직 근거가 없어요 with 면담 준비 when nothing is recorded yet", async () => {
    stubApi(detail(() => fiveValueAxes().map((a) => card(a.key, "unknown"))));
    renderAt("/members/01M");
    expect(await screen.findByText("아직 근거가 없어요")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "면담 준비" })).toHaveAttribute("href", "/members/01M/meetings/next");
  });

  it("opens the 성향 side panel (?axis=) with hypotheses, evidence, unknowns and a record button", async () => {
    stubApi(detail());
    renderAt("/members/01M?axis=blocked");
    const panel = await screen.findByRole("dialog", { name: "막혔을 때 행동" });
    expect(within(panel).getByText("· 막혔을 때 행동 가설")).toBeInTheDocument();
    expect(within(panel).getByText(/11\/12 관찰\(행동 관찰 · 강점\)/)).toBeInTheDocument();
    expect(within(panel).getByText(/엇갈린 근거가 있어요/)).toBeInTheDocument();
    expect(within(panel).getByRole("link", { name: "이 성향에 근거 기록" })).toHaveAttribute("href", "/members/01M?axis=blocked&record=evidence");
  });

  // 성향 행에 강점·주의할 점 수를 둘 다, 옆 패널 가설·근거에도 둘 다 짧게 표시(설명 문장 없음).
  it("shows 강점 and 주의할 점 together on the 성향 row and in the side panel", async () => {
    const withCaution = () => fiveValueAxes().map((a) => {
      if (a.key !== "blocked") { return a; }
      const h = { ...a.hypotheses[0], id: "h-c", statement: "마감이 가까울 때 진행 상황 공유를 미룬다", polarity: "caution" as const };
      const e = { ...a.evidence[0], id: "e-c", quote: "마감 이틀 전까지 공유하지 않음", polarity: "caution" as const, links: [{ hypothesisId: "h-c", stance: "support" as const }] };
      const excluded = { ...e, id: "e-x", quote: "제외한 주의할 점", excludedAt: T0 };
      return { ...a, evidenceCount: 2, strengthCount: 1, cautionCount: 1, hypotheses: [...a.hypotheses, h], evidence: [...a.evidence, e, excluded] };
    });
    stubApi(detail(withCaution));
    renderAt("/members/01M");
    const rows = within(await screen.findByRole("list", { name: "성향" })).getAllByRole("listitem");
    expect(rows[1]).toHaveTextContent("강점 1 · 주의할 점 1");
    expect(rows[0]).toHaveTextContent("강점 1 · 주의할 점 0");
    expect(rows[3]).not.toHaveTextContent("강점");
    fireEvent.click(within(rows[1]).getByRole("link", { name: "근거 보기" }));
    const panel = await screen.findByRole("dialog", { name: "막혔을 때 행동" });
    expect(within(panel).getByText(/주의할 점 · 확신:/)).toBeInTheDocument();
    expect(within(panel).getByText(/강점 · 확신:/)).toBeInTheDocument();
    expect(within(panel).getByText(/관찰\(행동 관찰 · 주의할 점\) 「마감 이틀 전까지 공유하지 않음」/)).toBeInTheDocument();
    expect(within(panel).getByText(/관찰\(행동 관찰 · 강점\) 「질문 7개를 정리해 왔다」/)).toBeInTheDocument();
  });

  // 해명이 붙은 주의할 점: 주의할 점 개수에 넣지 않고 '사정 있음'으로 따로, 패널에서 [주의할 점으로 올리기].
  it("keeps a caution with the member's explanation out of the caution count until the lead counts it", async () => {
    const posted: string[] = [];
    const withExplained = () => fiveValueAxes().map((a) => {
      if (a.key !== "blocked") { return a; }
      const e = { ...a.evidence[0], id: "e-ex", quote: "막힌 문제를 이틀 동안 혼자 붙잡고 있었다", polarity: "caution" as const, explanationCheck: "pending" as const,
        situation: "본인 설명: “다른 사람 시간을 뺏고 싶지 않았다고 말했다.”", links: [] };
      return { ...a, evidenceCount: 2, strengthCount: 1, cautionCount: 0, explainedCount: 1, evidence: [...a.evidence, e] };
    });
    stubApi({ ...detail(withExplained),
      "POST /members/01M/evidence/e-ex/confirm-caution": () => { posted.push("confirm"); return {}; },
      "DELETE /members/01M/evidence/e-ex/confirm-caution": () => { posted.push("undo"); return {}; } });
    renderAt("/members/01M");
    const rows = within(await screen.findByRole("list", { name: "성향" })).getAllByRole("listitem");
    expect(rows[1]).toHaveTextContent("강점 1 · 주의할 점 0 · 사정 있음 1");
    fireEvent.click(within(rows[1]).getByRole("link", { name: "근거 보기" }));
    const panel = await screen.findByRole("dialog", { name: "막혔을 때 행동" });
    expect(within(panel).getByText(/행동 관찰 · 사정 있음 — 확인 필요\) 「막힌 문제를 이틀 동안 혼자 붙잡고 있었다」/)).toBeInTheDocument();
    expect(within(panel).getByText(/주의할 점 개수에 넣지 않았어요/)).toBeInTheDocument();
    // 균형 줄은 "· " 사이에서만 꺾인다(라벨과 숫자는 한 덩어리).
    expect(within(rows[1]).getByText("사정 있음 1")).toHaveClass("whitespace-nowrap");
    fireEvent.click(within(panel).getByRole("button", { name: "주의할 점으로 올리기" }));
    await waitFor(() => expect(posted).toEqual(["confirm"]));
    // 결과 한 줄 + 되돌리기(정책 23 §4)
    expect(await screen.findByText("「막힌 문제를 이틀 동안 혼자 붙잡고 있었다」 — 주의할 점으로 올렸어요")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(posted).toEqual(["confirm", "undo"]));
  });

  // 근거는 있으나 가설이 없는 축 — "근거 없음·다음 면담에서 물어보기"가 함께 나오지 않고 [가설 세우기].
  it("says 근거 n건 · 가설 없음 (not 근거 없음) and builds a hypothesis from the picked evidence", async () => {
    const posted: unknown[] = [];
    const evidenceOnly = () => fiveValueAxes().map((a) => {
      if (a.key !== "intake") { return a; }
      const e1 = { ...a.evidence[0], id: "e1", links: [] };
      const e2 = { ...a.evidence[0], id: "e2", quote: "3일로 추정한 일이 6일 걸렸다", polarity: "caution" as const, links: [] };
      return { ...a, confidence: "unknown" as const, coverage: "evidence_only" as const, evidenceCount: 2, strengthCount: 1, cautionCount: 1, hypotheses: [], evidence: [e1, e2] };
    });
    stubApi({ ...detail(evidenceOnly), "POST /members/01M/hypotheses": (b) => { posted.push(b); return { id: "h-new" }; } });
    renderAt("/members/01M");
    const rows = within(await screen.findByRole("list", { name: "성향" })).getAllByRole("listitem");
    // 균형은 따로 한 줄(폰에서 말줄임으로 사라지지 않게)
    expect(within(rows[0]).getByText("근거 2건 · 가설 없음")).toBeInTheDocument();
    // 균형 줄은 덩어리마다 span 으로 나뉘어 있어 줄 전체(p)의 글자로 찾는다
    const balanceLine = within(rows[0]).getByText((_, el) => el?.tagName === "P" && el.textContent === "강점 1 · 주의할 점 1");
    expect(balanceLine).not.toHaveClass("truncate");
    expect(rows[0]).not.toHaveTextContent("다음 면담에서 물어보기");
    fireEvent.click(within(rows[0]).getByRole("link", { name: "근거 보기" }));
    const panel = await screen.findByRole("dialog", { name: "일 받는 방식" });
    expect(within(panel).getByText(/근거 2건 · 가설 없음/)).toBeInTheDocument();
    expect(within(panel).queryByText(/아직 근거가 없어요/)).toBeNull();
    fireEvent.click(within(panel).getByRole("button", { name: "가설 세우기" }));
    const form = within(panel).getByRole("form", { name: "가설 세우기" });
    fireEvent.change(within(form).getByLabelText(/가설 문장/), { target: { value: "새 일을 받으면 질문을 모아 온다" } });
    fireEvent.click(within(form).getByLabelText(/3일로 추정한 일이 6일 걸렸다/));
    fireEvent.click(within(form).getByRole("button", { name: "가설 세우기" }));
    await waitFor(() => expect(posted).toEqual([{ axisKey: "intake", statement: "새 일을 받으면 질문을 모아 온다", polarity: "strength", evidenceIds: ["e1"] }]));
  });

  // 2026-11-28 리드 결정: 예전에 저장된 단정 문장(강점·주의할 점 모두)은 지우지 않고 표시만 한다.
  it("marks stored judging sentences with 단정 문장 — 근거 다시 확인, without deleting them", async () => {
    const judging = () => fiveValueAxes().map((a) => {
      if (a.key !== "intake") { return a; }
      return {
        ...a, hypotheses: [{ ...a.hypotheses[0], statement: "일을 받으면 꼼꼼하다", judging: true }],
        evidence: [{ ...a.evidence[0], behavior: "성실하다", judging: true }],
      };
    });
    stubApi(detail(judging));
    renderAt("/members/01M");
    const rows = within(await screen.findByRole("list", { name: "성향" })).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("일을 받으면 꼼꼼하다");
    expect(rows[0]).toHaveTextContent("단정 문장 — 근거 다시 확인");
    expect(rows[1]).not.toHaveTextContent("단정 문장");
    fireEvent.click(within(rows[0]).getByRole("link", { name: "근거 보기" }));
    const panel = await screen.findByRole("dialog", { name: "일 받는 방식" });
    expect(within(panel).getByText("· 일을 받으면 꼼꼼하다")).toBeInTheDocument();
    expect(within(panel).getByText("단정 문장 — 근거 다시 확인")).toBeInTheDocument();
    expect(within(panel).getByText("한 행동 「성실하다」 · 단정 문장 — 근거 다시 확인")).toBeInTheDocument();
  });

  it("retires a hypothesis only with a reason and can revive it", async () => {
    let axes: AxisCard[] = fiveValueAxes();
    const sent: unknown[] = [];
    stubApi({
      ...detail(() => axes),
      "PATCH /members/01M/hypotheses/h-blocked": (b) => {
        sent.push(b);
        const retired = (b as { retired: boolean }).retired;
        axes = axes.map((a) => (a.key !== "blocked" ? a : retired
          ? card("blocked", "unknown", { retired: [{ id: "h-blocked", axisKey: "blocked", statement: "막혔을 때 행동 가설", situation: null, retiredAt: T0, retireReason: "역할이 바뀜" }] })
          : card("blocked", "conflict")));
        return { id: "h-blocked", status: retired ? "retired" : "active" };
      },
    });
    renderAt("/members/01M?axis=blocked");
    const panel = await screen.findByRole("dialog", { name: "막혔을 때 행동" });
    fireEvent.click(within(panel).getByRole("button", { name: "더는 맞지 않음 · 은퇴" }));
    const submit = within(panel).getByRole("button", { name: "은퇴" });
    expect(submit).toBeDisabled();
    fireEvent.change(within(panel).getByLabelText("은퇴 사유"), { target: { value: "역할이 바뀜" } });
    fireEvent.click(submit);
    await waitFor(() => expect(sent).toEqual([{ retired: true, reason: "역할이 바뀜" }]));
    fireEvent.click(await within(panel).findByText("은퇴한 가설 1개(계산에 안 씀)"));
    fireEvent.click(within(panel).getByRole("button", { name: "되살리기" }));
    await waitFor(() => expect(sent[1]).toEqual({ retired: false }));
  });

  it("moves the member to 'no longer working with' at once, with an undo toast", async () => {
    let member = { ...MEMBER };
    const sent: unknown[] = [];
    stubApi({
      ...detail(),
      "GET /members": () => ({ members: [member] }),
      "GET /members/01M": () => member,
      "PATCH /members/01M": (b) => { sent.push(b); member = { ...member, archivedAt: (b as { archived: boolean }).archived ? T0 : null }; return member; },
    });
    renderAt("/members/01M");
    await screen.findByRole("list", { name: "성향" });
    await pageAction("함께 일하지 않게 됨");
    await waitFor(() => expect(where()).toBe("/")); // 들어온 구역(새로 연 페이지는 첫 화면)
    expect(sent).toEqual([{ archived: true }]);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(await screen.findByText("지은 님을 함께 일하지 않게 된 사람으로 옮겼어요")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(sent).toEqual([{ archived: true }, { archived: false }]));
  });

  // 목록 행 ⋯ 로 보관하면 행이 목록에서 빠지며(다시 읽기) 행 컴포넌트가 사라진다 — mutate(…, { onSuccess }) 콜백은 사라진 뒤 불리지 않아
  // 되돌리기 토스트가 자주 안 떴다(31 G3). 토스트는 행이 사라져도 뜨고, [되돌리기]로 다시 목록에 돌아온다.
  it("archiving from the list row ⋯ shows the 되돌리기 toast even when the row is gone before the server answers", async () => {
    let member = { ...MEMBER };
    const sent: unknown[] = [];
    const base = stubApi({
      "GET /members": () => ({ members: [member] }), "GET /today": () => today(),
      "PATCH /members/01M": (b) => { sent.push(b); member = { ...member, archivedAt: (b as { archived: boolean }).archived ? "2026-12-01T00:00:00.000Z" : null }; return member; },
    });
    // 첫 PATCH 를 잡아 두었다가, 그사이 행을 없앤 뒤 답한다(느린 망 + 다시 읽기로 행이 먼저 빠진 경우)
    let release = () => {};
    const held = new Promise<void>((r) => { release = r; });
    let first = true;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "PATCH" && first) { first = false; await held; }
      return base(input, init);
    });
    renderAt("/members");
    fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "함께 일하지 않게 됨" }));
    const search = screen.getByRole("searchbox", { name: "이름 검색" });
    fireEvent.change(search, { target: { value: "없는 이름" } });
    await waitFor(() => expect(screen.queryByRole("link", { name: /지은/ })).toBeNull()); // 행이 사라졌다
    release();
    expect(await screen.findByText("지은 님을 함께 일하지 않게 된 사람으로 옮겼어요")).toBeInTheDocument();
    fireEvent.change(search, { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(sent).toEqual([{ archived: true }, { archived: false }]));
    expect(await screen.findByRole("link", { name: /지은/ })).toBeInTheDocument();
  });

  // 31 G7: 보관·삭제로 행이 빠지면 포커스가 body 로 떨어지지 않고 다음 행 → 이전 행 → 목록 머리(h1)로 간다.
  describe("focus after a row leaves the list", () => {
    const people = () => [{ ...MEMBER, id: "0A", displayName: "가람" }, { ...MEMBER }, { ...MEMBER, id: "0C", displayName: "하늘" }];
    function stubArchive(list: Member[]) {
      let members = list;
      stubApi({
        "GET /members": () => ({ members }), "GET /today": () => today(),
        ...Object.fromEntries(list.map((m) => [`PATCH /members/${m.id}`, (b: unknown) => {
          const archived = (b as { archived: boolean }).archived;
          members = members.map((x) => (x.id === m.id ? { ...x, archivedAt: archived ? T0 : null } : x));
          return members.find((x) => x.id === m.id);
        }])),
      });
    }
    async function archiveVia(name: string) {
      const more = await screen.findByRole("button", { name: `${name} 더 보기` });
      more.focus();
      fireEvent.click(more);
      fireEvent.click(within(screen.getByRole("menu", { name: `${name} 더 보기` })).getByRole("menuitem", { name: "함께 일하지 않게 됨" }));
      await waitFor(() => expect(screen.queryByRole("link", { name: new RegExp(`^${name}`) })).toBeNull());
    }

    it("goes to the next row, and F8 → Esc comes back there (the original ⋯ is gone)", async () => {
      stubArchive(people());
      renderAt("/members");
      await archiveVia("지은");
      const next = screen.getByRole("link", { name: /^하늘/ });
      await waitFor(() => expect(next).toHaveFocus());
      const undo = await screen.findByRole("button", { name: "되돌리기" });
      fireEvent.keyDown(next, { key: "F8" });
      expect(undo).toHaveFocus();
      fireEvent.keyDown(undo, { key: "Escape" });
      expect(next).toHaveFocus();
    });

    it("goes to the previous row when the last row leaves", async () => {
      stubArchive(people());
      renderAt("/members");
      await archiveVia("하늘");
      await waitFor(() => expect(screen.getByRole("link", { name: /^지은/ })).toHaveFocus());
    });

    it("goes to the list head (the page title) when the only row leaves", async () => {
      stubArchive([{ ...MEMBER }]);
      renderAt("/members");
      await archiveVia("지은");
      await waitFor(() => expect(document.activeElement?.tagName).toBe("H1"));
      // 31 G5: 보관한 사람이 있으면 '처음' 문구(아직 팀원이 없어요)가 아니라 그 사실 + 보관함 보기 하나.
      expect(await screen.findByText("지금 함께 일하는 사람이 없어요")).toBeInTheDocument();
      expect(screen.getByText("함께 일하지 않게 된 사람 1명이 남아 있어요. 거기서 되돌릴 수 있어요.")).toBeInTheDocument();
      expect(screen.getByRole("link", { name: "함께 일하지 않게 된 사람 보기(1명)" })).toHaveAttribute("href", "/members?show=archived");
      expect(screen.queryByText("아직 팀원이 없어요")).toBeNull();
    });

    it("also after deleting through the confirm dialog", async () => {
      stubApi({ "GET /members": () => ({ members: people() }), "GET /today": () => today(), "DELETE /members/01M": () => undefined });
      renderAt("/members");
      fireEvent.click(await screen.findByRole("button", { name: "지은 더 보기" }));
      fireEvent.click(within(screen.getByRole("menu", { name: "지은 더 보기" })).getByRole("menuitem", { name: "팀원 삭제" }));
      fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "삭제" }));
      await waitFor(() => expect(screen.getByRole("link", { name: /^하늘/ })).toHaveFocus());
    });

    // 키트 beta.39: F8 을 누른 자리가 그 뒤 사라졌어도 Esc 는 포커스를 토스트에 남기지 않는다.
    it("Esc leaves the toast even when the place F8 came from is gone by then", async () => {
      stubArchive(people());
      renderAt("/members");
      await archiveVia("지은");
      const next = screen.getByRole("link", { name: /^하늘/ });
      await waitFor(() => expect(next).toHaveFocus());
      const undo = await screen.findByRole("button", { name: "되돌리기" });
      fireEvent.keyDown(next, { key: "F8" });
      expect(undo).toHaveFocus();
      fireEvent.change(screen.getByRole("searchbox", { name: "이름 검색" }), { target: { value: "가람" } });
      await waitFor(() => expect(screen.queryByRole("link", { name: /^하늘/ })).toBeNull());
      fireEvent.keyDown(undo, { key: "Escape" });
      expect(undo).not.toHaveFocus();
    });
  });

  it("shows an archived member as a badge + empty body with 되돌리기, and hides 기록·면담·tabs", async () => {
    let member: Member = { ...MEMBER, archivedAt: "2026-10-01T00:00:00.000Z" };
    const sent: unknown[] = [];
    stubApi({
      ...detail(),
      "GET /members/01M": () => member,
      "PATCH /members/01M": (b) => { sent.push(b); member = { ...member, archivedAt: null }; return member; },
    });
    renderAt("/members/01M");
    expect(await screen.findByText("지은 님은 10/1부터 함께 일하지 않아요")).toBeInTheDocument();
    expect(screen.getByText("함께 일하지 않음")).toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: "팀원 탭" })).toBeNull();
    fireEvent.click(await screen.findByRole("button", { name: "더 보기" }));
    const menu = await screen.findByRole("menu", { name: "더 보기" });
    expect(within(menu).queryByRole("menuitem", { name: "기록" })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: "면담" })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: "함께 일하지 않게 됨" })).toBeNull();
    expect(within(menu).getByRole("menuitem", { name: "팀원 삭제" })).toBeInTheDocument();
    fireEvent.keyDown(menu, { key: "Escape" });
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(sent).toEqual([{ archived: false }]));
  });

  it("팀원 삭제 from the screen ⋯: one plain confirmation, back to the section it came from, deleted when the undo window ends", async () => {
    let deleted = false;
    stubApi({
      ...detail(),
      "GET /members": () => ({ members: [] }),
      "DELETE /members/01M": () => { deleted = true; return undefined; },
    });
    rememberSection("/members", ""); // 팀원 목록에서 들어왔다(같은 문서 안)
    renderAt("/members/01M");
    await screen.findByRole("list", { name: "성향" });
    await pageAction("팀원 삭제");
    const dialog = await screen.findByRole("alertdialog", { name: "'지은' 삭제" });
    expect(dialog).toHaveTextContent("면담·근거·상태 체크·연습이 함께 지워져요. 기록을 남기려면 '함께 일하지 않게 됨'을 쓰세요.");
    expect(within(dialog).queryByRole("textbox")).toBeNull();
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      fireEvent.click(within(dialog).getByRole("button", { name: "삭제" }));
      await waitFor(() => expect(where()).toBe("/members"));
      expect(deleted).toBe(false);
      await act(async () => { vi.advanceTimersByTime(10_000); });
      await waitFor(() => expect(deleted).toBe(true));
    } finally {
      vi.useRealTimers();
    }
  });

  it("edits the member in a side panel (?edit=1)", async () => {
    let sent: unknown;
    stubApi({ ...detail(), "GET /members": () => ({ members: [MEMBER] }), "PATCH /members/01M": (b) => { sent = b; return { ...MEMBER, role: "플랫폼" }; } });
    renderAt("/members/01M?edit=1");
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    fireEvent.change(within(panel).getByLabelText("역할"), { target: { value: "플랫폼" } });
    fireEvent.click(within(panel).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(sent).toMatchObject({ displayName: "지은", role: "플랫폼", slackName: "" });
  });

  it("says when the member does not exist", async () => {
    stubApi({});
    renderAt("/members/nope");
    expect(await screen.findByRole("alert")).toHaveTextContent("팀원을 찾을 수 없어요");
  });
});

describe("대화 탭", () => {
  const meetings = [
    { id: "mt1", memberId: "01M", scheduledAt: "2026-12-02T00:00:00.000Z", heldAt: null, status: "planned", rawNote: null, extractionState: "none", createdAt: T0, updatedAt: T0 },
    { id: "mt0", memberId: "01M", scheduledAt: null, heldAt: "2026-11-20T00:00:00.000Z", status: "recorded", rawNote: "x", extractionState: "done", createdAt: T0, updatedAt: T0 },
  ];
  const rehearsal = (id: string, over: Record<string, unknown>) => ({
    id, memberId: "01M", memberName: "지은", situation: `상황 ${id}`, myPrediction: "", myPredictionAt: null, actualReaction: null, actualBranchId: null,
    myPredictionHit: null, outcomeAt: null, extractionState: null, createdAt: "2026-11-24T00:00:00.000Z", branchCount: 0, ...over,
  });
  const talk = {
    ...detail(),
    "GET /members/01M/meetings": () => ({ meetings }),
    "GET /members/01M/prep": () => ({ prep: { meetingId: "mt1", scheduledAt: null, createdAt: T0, questions: [{ scenarioId: "q" }], observations: [] }, context: {} }),
    "GET /today?member=01M": () => today({ signals: [SIGNAL] }),
    "GET /rehearsals": () => ({ waiting: 1, rehearsals: [
      rehearsal("r1", { outcomeAt: T0, branchCount: 3, myPredictionAt: T0 }),
      rehearsal("r2", { branchCount: 3, myPredictionAt: T0 }),
      rehearsal("r3", { memberId: "x" }),
    ] }),
  };

  it("1:1 기록 (?tab=talk, 1:1 탭 아래): next meeting, practice (waiting first) and past meetings — signals are on 사람", async () => {
    stubApi(talk);
    renderAt("/members/01M?tab=talk");
    const next = await screen.findByRole("list", { name: "다음 면담" });
    await waitFor(() => expect(within(next).getByRole("link")).toHaveTextContent("12/2(수) 면담준비함"));
    expect(within(next).getByRole("link")).toHaveAttribute("href", "/members/01M/meetings/mt1?step=prep");
    const practice = await screen.findByRole("list", { name: "연습" });
    const rows = within(practice).getAllByRole("link");
    expect(rows.map((r) => r.textContent)).toEqual(["상황 r211/24 · 결과 기다림", "상황 r111/24 · 결과 기록함"]);
    expect(rows[0]).toHaveAttribute("href", "/members/01M/practice/r2?step=5");
    const past = screen.getByRole("list", { name: "지난 면담" });
    expect(within(past).getByRole("link")).toHaveAttribute("href", "/members/01M/meetings/mt0?step=follow");
    expect(within(past).getByRole("link")).toHaveTextContent("11/20(금) 면담");
    expect(screen.getByRole("navigation", { name: "현재 위치" })).toHaveTextContent("지은›1:1›지난 1:1·연습");
    expect(within(screen.getByRole("navigation", { name: "팀원 탭" })).getByRole("link", { current: "page" })).toHaveTextContent("1:1");
    expect(screen.queryByRole("list", { name: "대화가 필요해 보여요" })).toBeNull();
  });

  it("사람 탭 맨 위 요즘 변화: snoozes a signal at once and undoes it from the toast", async () => {
    const acts: string[] = [];
    stubApi({ ...detail(), ...talk, "POST /signals/s1/snooze": () => { acts.push("snooze"); return SIGNAL; }, "POST /signals/s1/reopen": () => { acts.push("reopen"); return SIGNAL; } });
    renderAt("/members/01M");
    const list = await screen.findByRole("list", { name: "대화가 필요해 보여요" });
    fireEvent.click(within(list).getByRole("button", { name: "추정보다 늦은 일이 이어져요 더 보기" }));
    const menu = await screen.findByRole("menu", { name: "추정보다 늦은 일이 이어져요 더 보기" });
    expect(within(menu).getAllByRole("menuitem").map((m) => m.textContent)).toEqual(["이번엔 넘기기", "7일 뒤 다시", "다룸", "이 신호 규칙 끄기"]);
    fireEvent.click(within(menu).getByRole("menuitem", { name: "7일 뒤 다시" }));
    await waitFor(() => expect(acts).toEqual(["snooze"]));
    fireEvent.click(await screen.findByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(acts).toEqual(["snooze", "reopen"]));
  });

  it("starts a new practice from the sheet (?new=1) and replaces to it", async () => {
    let sent: unknown;
    stubApi({ ...talk, "POST /rehearsals": (b) => { sent = b; return { id: "r9" }; } });
    renderAt("/members/01M?tab=talk&new=1");
    const sheet = await screen.findByRole("dialog", { name: "새 연습" });
    const start = within(sheet).getByRole("button", { name: "연습 시작" });
    expect(start).toBeDisabled();
    fireEvent.change(within(sheet).getByLabelText("연습할 상황"), { target: { value: "설계를 크게 바꾸자고 말하기" } });
    fireEvent.click(start);
    await waitFor(() => expect(where()).toMatch(/^\/members\/01M\/practice\/r9/));
    expect(sent).toEqual({ memberId: "01M", situation: "설계를 크게 바꾸자고 말하기" });
  });
});

/** 활동 탭 아래 접힌 '더 보기 · 일 배분'(옛 일 탭)을 편다. */
async function openWork() {
  fireEvent.click(await screen.findByRole("button", { name: "더 보기 · 일 배분" }));
}

describe("일 탭", () => {
  it("says a non-developer is not part of allocation, with 정보 고치기", async () => {
    stubApi({ ...detail(), "GET /members/01M": () => ({ ...MEMBER, jobFamily: "design" }) });
    renderAt("/members/01M?tab=work");
    await openWork();
    expect(await screen.findByText("직군이 디자인이라 배분 대상이 아니에요")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "정보 고치기" })).toHaveAttribute("href", "/members/01M?tab=work&edit=1");
  });

  it("lists open and finished work, the per-type ratio and the estimate checks", async () => {
    const item = (id: string, over: Record<string, unknown>) => ({
      id, memberId: "01M", typeKey: "wt_1", title: `일 ${id}`, estimateHours: 8, estimateBy: "me", startedAt: null, finishedAt: null, actualHours: null,
      status: "in_progress", createdAt: T0, updatedAt: T0, externalRef: null, calcExcluded: false, ...over,
    });
    stubApi({
      ...detail(),
      "GET /work/items": () => ({ items: [item("a", {}), item("b", { status: "done", actualHours: 12, finishedAt: "2026-11-20T00:00:00.000Z" }), item("c", { memberId: "x" })] }),
      "GET /work/types?archived=1": () => ({ types: [{ key: "wt_1", label: "백엔드 기능", archived: false }] }),
      "GET /work/members/01M/ratios": () => ({ ratios: [{ typeKey: "wt_1", label: "백엔드 기능", ratio: 1.4, count: 3, lowHistory: false, teamAverage: false,
        reviews: [{ id: "v1", memberId: "01M", typeKey: "wt_1", shownRatio: 1.4, memberView: "테스트까지 치면 그 정도", correctedRatio: null, reviewedAt: "2026-11-19T00:00:00.000Z" }] }] }),
    });
    renderAt("/members/01M?tab=work");
    await openWork();
    expect(await screen.findByRole("list", { name: "맡은 일" })).toHaveTextContent("일 a백엔드 기능 · 추정 8시간 · 진행 중");
    expect(screen.getByRole("list", { name: "끝난 일" })).toHaveTextContent("일 b백엔드 기능 · 추정 8 → 실제 12시간 · 11/20 끝남");
    // 일 제목을 누르면 그 일의 상세(일 탭 ?item=)
    expect(within(screen.getByRole("list", { name: "맡은 일" })).getByRole("link", { name: /^일 a/ })).toHaveAttribute("href", "/work?tab=items&item=a");
    expect(within(screen.getByRole("list", { name: "끝난 일" })).getByRole("link", { name: /^일 b/ })).toHaveAttribute("href", "/work?tab=items&item=b");
    expect(await screen.findByRole("list", { name: "면담에서 확인할 추정" })).toHaveTextContent("백엔드 기능 · 지금 추정 1.4배이력 3건");
    expect(screen.getByRole("list", { name: "추정 확인 기록" })).toHaveTextContent("11/19 · 백엔드 기능「테스트까지 치면 그 정도」");
    expect(screen.getByRole("link", { name: "일 기록" })).toHaveAttribute("href", "/work?tab=items&new=1&member=01M");
  });
  const CX_ON = () => ({ settings: { enabled: true, channels: ["C0CXDESK1"], repos: ["acme/app"], days: 30, minSample: 10, ackAt: T0 },
    status: { features: 1, prs: 1, feedback: 4, pending: 0, unsuggested: 0, lastFeedbackAt: null } });

  it("shows 만든 기능의 피드백 with the sample size, 판단 보류 below the threshold and a link to every message", async () => {
    const held = { praise: 3, question: 1, complaint: 0, bug: 1, n: 4, positiveShare: null };
    const enough = { praise: 9, question: 0, complaint: 1, bug: 2, n: 12, positiveShare: 0.75 };
    stubApi({
      ...detail(),
      "GET /members/01M": () => ({ ...MEMBER, jobFamily: "design", githubLogin: "jieun-dev" }),
      "GET /cx": CX_ON,
      "GET /cx/members/01M": () => ({ memberId: "01M", githubLogin: "jieun-dev", minSample: 10, tally: enough,
        months: [{ month: "2026-11", ...held }],
        features: [{ id: "F1", title: "예약 화면", releasedAt: T0, tally: held }],
        evidence: [{ id: "E1", kind: "praise", permalink: "https://acme.slack.com/archives/C0CXDESK1/p1", text: "예약이 빨라졌어요", postedAt: T0,
          featureId: "F1", featureTitle: "예약 화면", prLinks: ["https://github.com/acme/app/pull/12"] }] }),
    });
    renderAt("/members/01M?tab=work");
    await openWork();
    const all = await screen.findByRole("list", { name: "만든 기능 전체" });
    expect(all).toHaveTextContent("기능 1개 · 긍정 75%");
    expect(all).toHaveTextContent("칭찬 9 · 불만 1 · 버그 2 · 문의 0 · 표본 12");
    const one = screen.getByRole("list", { name: "만든 기능" });
    expect(one).toHaveTextContent("예약 화면 · 판단 보류");
    expect(one).toHaveTextContent("표본 4 · 표본 10건부터 비율을 보여요");
    expect(within(screen.getByRole("list", { name: "만든 기능의 근거 피드백" })).getByRole("link")).toHaveAttribute("href", "https://acme.slack.com/archives/C0CXDESK1/p1");
    expect(document.body.textContent).not.toMatch(/순위|점수|평균보다|다른 팀원/);
  });

  it("asks to link a GitHub login when the member has none", async () => {
    stubApi({ ...detail(), "GET /members/01M": () => ({ ...MEMBER, jobFamily: "design" }), "GET /cx": CX_ON });
    renderAt("/members/01M?tab=work");
    await openWork();
    expect(await screen.findByText("GitHub 로그인을 연결하면 보여요")).toBeInTheDocument();
  });
});
