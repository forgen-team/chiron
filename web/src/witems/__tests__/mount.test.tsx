import { act, fireEvent, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { isWitems } from "@/src/shared/config/runtime";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import type { AppContext } from "../contract";
import { mount } from "../mount";

const BASE = "/apps/chiron";

/** 앱 기준 경로("/members?x=1") → 셸 주소("/apps/chiron/members?x=1"). 첫 화면 "/" 는 basePath 그대로. */
function shellUrl(to: string): string {
  const at = to.indexOf("?");
  const path = at < 0 ? to : to.slice(0, at);
  return `${BASE}${path === "/" ? "" : path}${at < 0 ? "" : to.slice(at)}`;
}

/**
 * 셸 흉내(D8): 주소의 주인. ctx.path·search 는 지금 주소에서 읽고, navigate 는 주소를 바꾼 뒤
 * onRouteChange 로 알린다(navigate 결과도 onRouteChange 로 온다). go 는 섹션 메뉴·뒤로 같은 셸 쪽 이동.
 */
function fakeShell(overrides: Partial<AppContext> = {}) {
  const portal = document.createElement("div");
  const listeners = new Set<(path: string, search: string) => void>();
  const notify = () => {
    const path = window.location.pathname.slice(BASE.length) || "/";
    for (const cb of [...listeners]) { cb(path, window.location.search); }
  };
  const ctx: AppContext = {
    contract: 1,
    app: "chiron",
    basePath: BASE,
    apiBase: "/apps-api/chiron/",
    get path() { return window.location.pathname.slice(BASE.length) || "/"; },
    get search() { return window.location.search; },
    onRouteChange: (cb) => { listeners.add(cb); return () => { listeners.delete(cb); }; },
    navigate: vi.fn((to: string, options?: { replace?: boolean }) => {
      if (options?.replace) { window.history.replaceState(null, "", shellUrl(to)); } else { window.history.pushState(null, "", shellUrl(to)); }
      notify();
    }),
    user: { id: "owner", email: "owner@example.test", name: null, role: "user" },
    theme: "dark",
    onThemeChange: () => () => {},
    setTitle: vi.fn(),
    setActions: vi.fn(),
    portal,
    ...overrides,
  };
  const go = (to: string) => { window.history.pushState(null, "", shellUrl(to)); notify(); };
  return { ctx, go, listeners };
}

/** 셸 주소 + 앱 기준 경로. */
function at(): string {
  return `${window.location.pathname}${window.location.search}${window.location.hash}`;
}

function shadowHost() {
  const host = document.createElement("div");
  document.body.append(host);
  const shadow = host.attachShadow({ mode: "open" });
  const el = document.createElement("div");
  shadow.append(el);
  return { host, shadow, el };
}

function setUrl(url: string) {
  window.history.replaceState(null, "", url);
}

describe("witems mount", () => {
  beforeEach(() => {
    stubApi({ "GET /members": () => ({ members: [] }) });
    setUrl(BASE);
  });
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("opens the screen in the shell path, sends the title and the settings action, calls the API under apiBase", async () => {
    setUrl(`${BASE}/members`);
    const { el, shadow } = shadowHost();
    const { ctx } = fakeShell();
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    await waitFor(() => expect(el.textContent).toContain("아직 팀원이 없어요"));
    expect(el.querySelector("h1")).toBeNull(); // 셸이 제목을 그린다
    expect([...el.querySelectorAll("h2")].some((h) => h.textContent === "팀원")).toBe(false); // 자리 이름과 같으면 다시 안 씀
    expect(ctx.setTitle).toHaveBeenLastCalledWith("팀원");
    expect(ctx.setActions).toHaveBeenLastCalledWith([
      expect.objectContaining({ id: "member-add", label: "팀원 추가", href: "/members?new=1", onSelect: expect.any(Function) }),
      expect.objectContaining({ id: "settings", label: "연결", kind: "settings", href: "/settings", onSelect: expect.any(Function) }),
    ]);
    // 셸의 일반 클릭은 onSelect — 앱 라우터가 옮기고 RouteSync 가 셸 주소를 맞춘다
    const sent = vi.mocked(ctx.setActions!).mock.lastCall?.[0];
    await act(async () => { sent?.find((a) => a.id === "settings")?.onSelect?.(); });
    expect(el.textContent).toContain("판단 기준");
    await waitFor(() => expect(at()).toBe(`${BASE}/settings`)); // 앱 이동은 모았다가 셸에 넘긴다(routeSync SETTLE_MS)
    expect(ctx.setTitle).toHaveBeenLastCalledWith("연결");
    expect(ctx.setActions).toHaveBeenLastCalledWith([]); // 설정 화면에서는 설정 동작을 뺀다
    expect(shadow.querySelector("style")).not.toBeNull();
    expect(el.classList.contains("chiron-root") && el.getAttribute("data-theme") === "dark").toBe(true);
    act(() => unmount());
  });

  it("member detail: the shell gets the member's name and 7 page actions (기록 first, danger after settings); the shell draws ←, the app no back link", async () => {
    stubApi({ "GET /members/01M": () => MEMBER, "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }) });
    setUrl(`${BASE}/members/01M`);
    const { el } = shadowHost();
    const { ctx } = fakeShell();
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    await waitFor(() => expect(ctx.setTitle).toHaveBeenLastCalledWith("지은"));
    await waitFor(() => expect(el.textContent).toContain("충돌"));
    expect(el.querySelector("h1")).toBeNull();
    expect([...el.querySelectorAll("a")].some((a) => a.textContent === "팀원 목록으로")).toBe(false); // ← 는 셸 몫
    // 데스크톱 제목은 셸이 "팀원 › 지은"으로 그린다 — 앱은 화면 제목을 다시 그리지 않는다
    expect([...el.querySelectorAll("h2")].some((h) => h.textContent === "지은")).toBe(false);
    await waitFor(() => expect(vi.mocked(ctx.setActions!).mock.lastCall?.[0]?.map((a) => a.id)).toContain("member-delete"));
    const sent = vi.mocked(ctx.setActions!).mock.lastCall?.[0] ?? [];
    expect(sent.map((a) => a.id)).toEqual(["record", "meeting", "member-edit", "member-export", "member-archive", "settings", "member-delete"]);
    expect(sent[0]).toMatchObject({ label: "기록", icon: "pencil", href: "/members/01M?record=1" });
    expect(sent.find((a) => a.id === "member-delete")).toMatchObject({ danger: true });
    expect(sent.find((a) => a.id === "member-delete")?.href).toBeUndefined(); // 확인 창은 주소에 두지 않는다
    expect(fetch).toHaveBeenCalledWith("/apps-api/chiron/v1/members/01M/axes", expect.anything());
    act(() => unmount());
  });

  it("a meeting from the path: shell title with the member's name and day, print as a link and delete as a confirm action", async () => {
    const meeting = { id: "mt1", memberId: "01M", scheduledAt: null, heldAt: "2026-11-20T09:00:00.000Z", status: "recorded", rawNote: "메모",
      extractionState: "done", createdAt: "2026-11-20T09:00:00.000Z", updatedAt: "2026-11-20T09:00:00.000Z" };
    stubApi({
      "GET /members/01M": () => MEMBER,
      "GET /meetings/mt1": () => ({ meeting, items: [], candidates: [], stateCandidates: [], notes: { joined: [], joinedAck: false, rejected: null, unansweredAxes: null }, lastCall: null }),
      "GET /members/01M/meetings": () => ({ meetings: [meeting] }),
    });
    setUrl(`${BASE}/members/01M/meetings/mt1?step=review`);
    const { el } = shadowHost();
    const { ctx } = fakeShell();
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    await waitFor(() => expect(ctx.setTitle).toHaveBeenLastCalledWith("지은 면담 11/20(금)"));
    expect(el.querySelector("h1")).toBeNull();
    await waitFor(() => expect(vi.mocked(ctx.setActions!).mock.lastCall?.[0]?.map((a) => a.id)).toEqual(["meeting-print", "settings", "meeting-delete"]));
    const sent = vi.mocked(ctx.setActions!).mock.lastCall?.[0];
    expect(sent?.[0]).toMatchObject({ href: "/members/01M/meetings/mt1?step=review&print=1" });
    await act(async () => { sent?.find((a) => a.id === "meeting-delete")?.onSelect?.(); });
    // 확인 창은 앱 Shadow DOM 안에 뜨고 주소는 그대로다
    await waitFor(() => expect(el.textContent).toContain("되돌릴 수 없어요"));
    expect(el.textContent).toContain("11/20(금) 면담");
    await waitFor(() => expect(at()).toBe(`${BASE}/members/01M/meetings/mt1?step=review`)); // 앱 이동은 모았다가 셸에 넘긴다(routeSync SETTLE_MS)
    act(() => unmount());
  });

  it("settings data: the shell gets only the danger 전체 삭제 (no 'chiron 설정'), and selecting it opens the confirm in the app", async () => {
    stubApi({
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /retention": () => ({ rawNote: "keep", rawNotePurgeDays: 90, scheduledPurges: 0, aiCallDays: 90 }),
    });
    setUrl(`${BASE}/settings/data`);
    const { el } = shadowHost();
    const { ctx } = fakeShell();
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    await waitFor(() => expect(ctx.setTitle).toHaveBeenLastCalledWith("데이터"));
    // 설정 화면이라 "chiron 설정"은 빠지지만, 페이지 동작 data-reset(위험)은 핸들러가 등록되면 셸 ⋯ 로 넘어간다.
    await waitFor(() => expect(vi.mocked(ctx.setActions!).mock.lastCall?.[0]?.map((a) => a.id)).toEqual(["data-reset"]));
    const sent = vi.mocked(ctx.setActions!).mock.lastCall?.[0] ?? [];
    expect(sent[0]).toMatchObject({ id: "data-reset", label: "전체 삭제", icon: "trash-2", danger: true, onSelect: expect.any(Function) });
    expect(sent[0].href).toBeUndefined(); // 확인 창은 주소에 두지 않는다
    expect(sent.some((a) => a.id === "settings")).toBe(false);
    await act(async () => { sent[0].onSelect?.(); });
    // 확인 창은 앱 Shadow DOM 안에 뜨고(되돌릴 수 없음 — 입력 확인), 아직 아무것도 지우지 않았고 주소도 그대로다.
    await waitFor(() => expect(el.textContent).toContain("모든 데이터 삭제"));
    expect(el.textContent).toContain("되돌릴 수 없어요");
    expect(at()).toBe(`${BASE}/settings/data`);
    expect(vi.mocked(fetch).mock.calls.some(([url, init]) => String(url).endsWith("/v1/data/reset") && (init as RequestInit | undefined)?.method === "POST")).toBe(false);
    act(() => unmount());
  });

  it("opens today at basePath without rewriting the address, then follows the shell section menu", async () => {
    const { el } = shadowHost();
    const { ctx, go } = fakeShell();
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    expect(ctx.navigate).not.toHaveBeenCalled();
    expect(at()).toBe(BASE);
    expect(ctx.setTitle).toHaveBeenLastCalledWith(null); // 오늘 = manifest 제목

    // 셸 섹션 메뉴: 셸이 주소를 옮기고 onRouteChange 로 알린다(다시 mount 하지 않음)
    await act(async () => { go("/work"); });
    expect(el.textContent).toContain("가용 시간"); // 배분 탭 줄(S5-1)
    expect(ctx.setTitle).toHaveBeenLastCalledWith("배분");
    expect(ctx.navigate).not.toHaveBeenCalled(); // 셸에서 온 이동을 되돌려 보내지 않는다
    act(() => unmount());
  });

  it("old hash bookmarks (#/…) open as paths and the shell address is rewritten (replace)", async () => {
    setUrl(`${BASE}#/work`);
    const { el } = shadowHost();
    const { ctx } = fakeShell();
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    expect(el.textContent).toContain("가용 시간");
    expect(ctx.navigate).toHaveBeenCalledWith("/work", { replace: true });
    expect(at()).toBe(`${BASE}/work`);
    act(() => unmount());

    // 옛 오늘 주소 "#/today" → 섹션 메뉴의 오늘 "/"
    setUrl(`${BASE}#/today`);
    const again = fakeShell();
    await act(async () => { unmount = mount(el, again.ctx); });
    await waitFor(() => expect(again.ctx.navigate).toHaveBeenLastCalledWith("/", { replace: true })); // 앱 이동은 모았다가 셸에 넘긴다(routeSync SETTLE_MS)
    expect(at()).toBe(BASE);
    expect(again.ctx.setTitle).toHaveBeenLastCalledWith(null);
    act(() => unmount());
  });

  it("in-app links move the shell path through ctx.navigate (older shell: own settings link)", async () => {
    const { el } = shadowHost();
    const { ctx } = fakeShell({ setActions: undefined });
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    const link = [...el.querySelectorAll("a")].find((a) => a.textContent === "연결");
    expect(link).toBeDefined();
    await act(async () => { link?.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 })); });
    await waitFor(() => expect(ctx.navigate).toHaveBeenLastCalledWith("/settings", { replace: false })); // 앱 이동은 모았다가 셸에 넘긴다(routeSync SETTLE_MS)
    expect(at()).toBe(`${BASE}/settings`);
    expect(el.textContent).toContain("판단 기준");
    act(() => unmount());
  });

  it("tells the shell the screen's Page width (setPageWidth) on every screen change and clears it on unmount; older shells are fine", async () => {
    stubApi({
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /members/01M": () => MEMBER,
      "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
    });
    setUrl(BASE);
    const { el } = shadowHost();
    const { ctx, go } = fakeShell({ setPageWidth: vi.fn() });
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    const last = () => vi.mocked(ctx.setPageWidth!).mock.lastCall?.[0];
    // 화면 → 그 화면 종류의 폭. 섹션 화면(오늘·팀원·팀원 상세·배분·피드백·연습 적중률·근거 후보)은 split(1440), 설정은 read(default 768).
    const expected: [string, string][] = [
      ["/", "split"], ["/members", "split"], ["/members/01M", "split"], ["/settings", "default"], ["/settings/data", "default"],
      ["/work", "split"], ["/work/feedback", "split"], ["/accuracy", "split"], ["/review", "split"],
    ];
    for (const [path, width] of expected) {
      await act(async () => { go(path); });
      await waitFor(() => expect(last(), path).toBe(width));
    }
    act(() => unmount());
    expect(last()).toBeNull();

    // setPageWidth 가 없는 구버전 셸: 아무 일 없이 열린다
    const old = fakeShell({ setPageWidth: undefined });
    let unmountOld = () => {};
    await act(async () => { unmountOld = mount(el, old.ctx); });
    expect(el.textContent).not.toBe("");
    act(() => unmountOld());
  });

  it("registers ⌘K commands and sub-menu badges with a shell that takes them; clears commands on unmount", async () => {
    stubApi({
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /week": () => ({
        today: "2026-12-02", care: [], tracked: [], mine: [], overdue: 0, heat: { days: [], rows: [] },
        team: [{ memberId: "01M", memberName: "지은", lastMeetingAt: null, daysSince: null, cadenceDays: 14, late: false, nextMeetingAt: null, flow: ["", "", "", ""], openPromises: 0, signals: 0 }],
        oneOnOnes: [
          { memberId: "01M", memberName: "지은", meetingId: "m1", time: "10:00", held: false, topics: 0, learn: 0, openPromises: 0 },
          { memberId: "01M", memberName: "지은", meetingId: "m0", time: "09:00", held: true, topics: 0, learn: 0, openPromises: 0 },
        ],
        confirm: [{ memberId: "01M", memberName: "지은", total: 4, bySource: { meeting: 4, slack: 0, rehearsal: 0, check: 0 } }],
      }),
    });
    setUrl(`${BASE}/settings`);
    const { el } = shadowHost();
    const { ctx } = fakeShell({ setCommands: vi.fn(), setBadges: vi.fn() });
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    // 이번 주 화면에 보이는 할 일 줄 수(weekTodoCount): 아직 안 한 오늘 1:1 1 + 확인할 것 1 = 2(끝난 1:1 은 세지 않는다)
    await waitFor(() => expect(ctx.setBadges).toHaveBeenLastCalledWith({ "/": 2 }));
    await waitFor(() => expect(vi.mocked(ctx.setCommands!).mock.lastCall?.[0]?.map((c) => c.id)).toContain("meeting:01M"));
    const commands = vi.mocked(ctx.setCommands!).mock.lastCall?.[0] ?? [];
    expect(commands.find((c) => c.id === "meeting:01M")).toMatchObject({ label: "지은 면담", href: "/members/01M/meetings/next" });
    // ⌘K 는 셸 몫 — 앱은 자기 팔레트를 걸지 않는다
    await act(async () => { window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", code: "KeyK", metaKey: true })); });
    expect(el.querySelector('[role="dialog"][aria-label="명령"]') ?? ctx.portal.querySelector('[role="dialog"][aria-label="명령"]')).toBeNull();
    await act(async () => { commands.find((c) => c.id === "work-new")?.onSelect?.(); });
    await waitFor(() => expect(at()).toBe(`${BASE}/work?new=1`)); // 앱 이동은 모았다가 셸에 넘긴다(routeSync SETTLE_MS)
    act(() => unmount());
    expect(ctx.setCommands).toHaveBeenLastCalledWith(null);
  });

  it("older shell without setCommands: the app's own ⌘K palette opens in the portal", async () => {
    stubApi({ "GET /members": () => ({ members: [MEMBER] }) });
    const { el } = shadowHost();
    const { ctx } = fakeShell();
    let unmount = () => {};
    await act(async () => { unmount = mount(el, ctx); });
    await act(async () => { window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", code: "KeyK", ctrlKey: true })); });
    // 키트 CommandPalette(대화상자 이름 "명령")가 앱 Shadow DOM 쪽(본문 또는 포털)에 열린다
    await waitFor(() => expect(el.querySelector('[role="dialog"][aria-label="명령"]') ?? ctx.portal.querySelector('[role="dialog"][aria-label="명령"]')).not.toBeNull());
    act(() => unmount());
  });

  describe("leaving a meeting with an unsaved record", () => {
    const MEETING_PATH = "/members/01M/meetings/mt1";
    const meeting = { id: "mt1", memberId: "01M", scheduledAt: null, heldAt: "2026-11-20T09:00:00.000Z", status: "recorded", rawNote: "메모",
      extractionState: "none", createdAt: "2026-11-20T09:00:00.000Z", updatedAt: "2026-11-20T09:00:00.000Z" };
    const viewOf = (rawNote: string, extractionState = "none") => ({ meeting: { ...meeting, rawNote, extractionState }, items: [], candidates: [], stateCandidates: [],
      notes: { joined: [], joinedAck: false, rejected: {}, unansweredAxes: [] }, lastCall: null });

    /** 확인 창(앱 Shadow DOM 또는 portal 안) */
    const dialog = (el: HTMLElement, portal: HTMLElement) =>
      [el, portal].map((n) => n.querySelector<HTMLElement>('[role="alertdialog"]')).find(Boolean) ?? null;
    const button = (root: HTMLElement, name: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === name);

    async function openDirty(overrides: Partial<AppContext> = {}) {
      let current = viewOf("메모");
      stubApi({
        "GET /members": () => ({ members: [MEMBER] }),
        "GET /members/01M": () => MEMBER,
        "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
        "GET /members/01M/meetings": () => ({ meetings: [meeting] }),
        "GET /meetings/mt1": () => current,
        "PATCH /meetings/mt1": () => { current = viewOf("새로 적은 기록"); return current; },
        "POST /meetings/mt1/extract": () => { current = viewOf("새로 적은 기록", "done"); return current; },
      });
      setUrl(`${BASE}${MEETING_PATH}?step=record`);
      const { el } = shadowHost();
      const shell = fakeShell(overrides);
      let unmount = () => {};
      await act(async () => { unmount = mount(el, shell.ctx); });
      await waitFor(() => expect(el.querySelector("textarea")).not.toBeNull());
      await act(async () => { fireEvent.change(el.querySelector("textarea")!, { target: { value: "새로 적은 기록" } }); });
      return { el, ...shell, unmount: () => act(() => unmount()) };
    }

    /** leave guard 계약을 지키는 셸: 셸 쪽 이동 전에 guard() 를 부르고 false 면 주소를 바꾸지 않는다. */
    function guardedShell() {
      let guard: (() => boolean | Promise<boolean>) | null = null;
      const setLeaveGuard = vi.fn((g: (() => boolean | Promise<boolean>) | null) => { guard = g; });
      return { setLeaveGuard, current: () => guard };
    }

    it("shell with setLeaveGuard: the shell asks before moving — 머무르기 never touches the address, 나가기 moves with one question", async () => {
      const shell = guardedShell();
      const { el, ctx, go, unmount } = await openDirty({ setLeaveGuard: shell.setLeaveGuard });
      await waitFor(() => expect(shell.current()).not.toBeNull());
      vi.mocked(ctx.navigate).mockClear();
      const shellGo = async (to: string) => { const g = shell.current(); if (g && !(await g())) { return; } go(to); };

      let first: Promise<void> = Promise.resolve();
      await act(async () => { first = shellGo("/members"); });
      await waitFor(() => expect(dialog(el, ctx.portal)?.textContent).toContain("저장하지 않은 기록이 있어요"));
      await act(async () => { button(dialog(el, ctx.portal)!, "머무르기")?.click(); await first; });
      expect(at()).toBe(`${BASE}${MEETING_PATH}?step=record`);
      expect(ctx.navigate).not.toHaveBeenCalled(); // 셸이 옮기지 않았으니 되돌릴 것도 없다
      expect(el.querySelector("textarea")?.value).toBe("새로 적은 기록");

      let second: Promise<void> = Promise.resolve();
      await act(async () => { second = shellGo("/members"); });
      await waitFor(() => expect(dialog(el, ctx.portal)).not.toBeNull());
      await act(async () => { button(dialog(el, ctx.portal)!, "나가기")?.click(); await second; });
      await waitFor(() => expect(el.querySelector("textarea")).toBeNull());
      expect(dialog(el, ctx.portal)).toBeNull(); // 앱 쪽 useBlocker 가 한 번 더 묻지 않는다
      expect(at()).toBe(`${BASE}/members`);
      expect(shell.setLeaveGuard).toHaveBeenLastCalledWith(null); // 화면을 떠나면 푼다
      unmount();
    });

    it("shell with setLeaveGuard: the guard is cleared once the record is saved, and on unmount", async () => {
      const shell = guardedShell();
      const { el, unmount } = await openDirty({ setLeaveGuard: shell.setLeaveGuard });
      await waitFor(() => expect(shell.current()).not.toBeNull());
      await act(async () => { button(el, "후속으로")?.click(); });
      await waitFor(() => expect(at()).toBe(`${BASE}${MEETING_PATH}?step=follow`));
      await waitFor(() => expect(shell.current()).toBeNull());
      unmount();
      expect(shell.setLeaveGuard).toHaveBeenLastCalledWith(null);
    });

    /** 질문 하나 있는 기록 단계 — 들은 답 칸만 고친다(칸을 벗어나지 않음). */
    async function openWithAnswerNote(overrides: Partial<AppContext> = {}, failSave = false) {
      const item = { scenarioId: "sc1", position: 1, kind: "A_pref", axisKey: "intake", text: "일을 받을 때 무엇이 편해요?", reason: "r", pickedBy: "engine", outcome: null, answerNote: null };
      const sent: unknown[] = [];
      const view = { ...viewOf("메모"), items: [item] };
      stubApi({
        "GET /members": () => ({ members: [MEMBER] }),
        "GET /members/01M": () => MEMBER,
        "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
        "GET /members/01M/meetings": () => ({ meetings: [meeting] }),
        "GET /meetings/mt1": () => view,
        "PATCH /meetings/mt1/items/sc1": (b) => { sent.push(b); return failSave ? new Reply(500, { error: { code: "INTERNAL", message: "실패", requestId: "t" } }) : undefined; },
      });
      setUrl(`${BASE}${MEETING_PATH}?step=record`);
      const { el } = shadowHost();
      const shell = fakeShell(overrides);
      let unmount = () => {};
      await act(async () => { unmount = mount(el, shell.ctx); });
      const input = await waitFor(() => { const i = el.querySelector<HTMLInputElement>('input[placeholder="들은 답"]'); expect(i).not.toBeNull(); return i!; });
      await act(async () => { fireEvent.change(input, { target: { value: "범위부터 정하고 싶다" } }); });
      return { el, sent, ...shell, unmount: () => act(() => unmount()) };
    }

    it("an answer note typed but not yet saved is saved before leaving, without asking (shell ←·back via setLeaveGuard)", async () => {
      const shell = guardedShell();
      const { el, ctx, go, sent, unmount } = await openWithAnswerNote({ setLeaveGuard: shell.setLeaveGuard });
      await waitFor(() => expect(shell.current()).not.toBeNull()); // 저장 전 답 요지도 저장 안 한 변경
      const g = shell.current()!;
      let allowed = false;
      await act(async () => { allowed = await g(); });
      expect(allowed).toBe(true);
      expect(sent).toEqual([{ answerNote: "범위부터 정하고 싶다" }]); // 떠나기 전에 저장
      expect(dialog(el, ctx.portal)).toBeNull();
      await act(async () => { go("/members"); });
      await waitFor(() => expect(el.querySelector('input[placeholder="들은 답"]')).toBeNull());
      expect(dialog(el, ctx.portal)).toBeNull();
      unmount();
    });

    it("if saving the answer note fails, it asks before leaving", async () => {
      const shell = guardedShell();
      const { el, ctx, unmount } = await openWithAnswerNote({ setLeaveGuard: shell.setLeaveGuard }, true);
      await waitFor(() => expect(shell.current()).not.toBeNull());
      const g = shell.current()!;
      let decided: Promise<boolean> = Promise.resolve(true);
      await act(async () => { decided = Promise.resolve(g()); });
      await waitFor(() => expect(dialog(el, ctx.portal)?.textContent).toContain("저장하지 않은 기록이 있어요"));
      await act(async () => { button(dialog(el, ctx.portal)!, "머무르기")?.click(); });
      await expect(decided).resolves.toBe(false);
      unmount();
    });

    it("an in-app move with only an answer note typed saves it and moves without asking", async () => {
      const { el, ctx, sent, unmount } = await openWithAnswerNote();
      const actions = vi.mocked(ctx.setActions!).mock.lastCall?.[0];
      await act(async () => { actions?.find((a) => a.id === "settings")?.onSelect?.(); });
      await waitFor(() => expect(at()).toBe(`${BASE}/settings`));
      expect(sent).toEqual([{ answerNote: "범위부터 정하고 싶다" }]);
      expect(dialog(el, ctx.portal)).toBeNull();
      unmount();
    });

    it("older shell (no setLeaveGuard): a shell section menu move asks first: 머무르기 puts the shell address back (replace), 나가기 moves", async () => {
      const { el, ctx, go, unmount } = await openDirty();
      await act(async () => { go("/members"); }); // 셸이 먼저 주소를 옮기고 알린다
      await waitFor(() => expect(dialog(el, ctx.portal)?.textContent).toContain("저장하지 않은 기록이 있어요"));
      await act(async () => { button(dialog(el, ctx.portal)!, "머무르기")?.click(); });
      await waitFor(() => expect(at()).toBe(`${BASE}${MEETING_PATH}?step=record`));
      expect(ctx.navigate).toHaveBeenLastCalledWith(`${MEETING_PATH}?step=record`, { replace: true });
      expect(el.querySelector("textarea")?.value).toBe("새로 적은 기록");

      await act(async () => { go("/members"); });
      await waitFor(() => expect(dialog(el, ctx.portal)).not.toBeNull());
      await act(async () => { button(dialog(el, ctx.portal)!, "나가기")?.click(); });
      await waitFor(() => expect(el.textContent).toContain("지은"));
      await waitFor(() => expect(el.querySelector("textarea")).toBeNull());
      expect(at()).toBe(`${BASE}/members`);
      unmount();
    });

    it("an in-app move (settings action) asks first and 머무르기 leaves both addresses alone", async () => {
      const { el, ctx, unmount } = await openDirty();
      vi.mocked(ctx.navigate).mockClear();
      const sent = vi.mocked(ctx.setActions!).mock.lastCall?.[0];
      await act(async () => { sent?.find((a) => a.id === "settings")?.onSelect?.(); });
      await waitFor(() => expect(dialog(el, ctx.portal)).not.toBeNull());
      await act(async () => { button(dialog(el, ctx.portal)!, "머무르기")?.click(); });
      await waitFor(() => expect(dialog(el, ctx.portal)).toBeNull());
      expect(ctx.navigate).not.toHaveBeenCalled();
      expect(at()).toBe(`${BASE}${MEETING_PATH}?step=record`);

      await act(async () => { vi.mocked(ctx.setActions!).mock.lastCall?.[0]?.find((a) => a.id === "settings")?.onSelect?.(); });
      await act(async () => { button(dialog(el, ctx.portal)!, "나가기")?.click(); });
      await waitFor(() => expect(at()).toBe(`${BASE}/settings`));
      expect(ctx.navigate).toHaveBeenLastCalledWith("/settings", { replace: false });
      unmount();
    });

    it("does not ask once the record is saved", async () => {
      const { el, ctx, go, unmount } = await openDirty();
      await act(async () => { button(el, "후속으로")?.click(); });
      await waitFor(() => expect(at()).toBe(`${BASE}${MEETING_PATH}?step=follow`));
      await act(async () => { go("/members"); });
      await waitFor(() => expect(el.querySelector("textarea")).toBeNull());
      expect(dialog(el, ctx.portal)).toBeNull();
      expect(at()).toBe(`${BASE}/members`);
      unmount();
    });
  });

  it("cleans up after repeated mount/unmount", async () => {
    const errors = vi.spyOn(console, "error");
    const { el, shadow } = shadowHost();
    const { ctx, listeners } = fakeShell();
    for (let i = 0; i < 20; i++) {
      setUrl(i % 2 ? `${BASE}/members` : `${BASE}/review`);
      let unmount = () => {};
      await act(async () => { unmount = mount(el, ctx); });
      act(() => unmount());
    }
    expect(errors).not.toHaveBeenCalled();
    expect(shadow.querySelectorAll("style")).toHaveLength(0);
    expect(el.classList.contains("chiron-root")).toBe(false);
    expect(el.childElementCount).toBe(0);
    expect(ctx.setActions).toHaveBeenLastCalledWith(null);
    expect(listeners.size).toBe(0); // onRouteChange 구독도 정리
    expect(isWitems()).toBe(false);
  });
});
