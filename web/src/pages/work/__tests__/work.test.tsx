import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { pageActionsFor } from "@/src/app/pageActions";
import { stubApi } from "@/src/test-utils/fakeApi";
import type { Member } from "@/src/shared/api/team";
import type { Holiday, WorkItem } from "@/src/shared/api/work";
import { MEMBER } from "../../members/__tests__/fixtures";
import { todayISO } from "../shared";
import { dayInMonth, pickDay } from "@/src/test-utils/pickDay";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const where = () => screen.getByTestId("where").textContent ?? "";

const MINSU: Member = { ...MEMBER, id: "01A", displayName: "민수" };
const HANEUL: Member = { ...MEMBER, id: "01B", displayName: "하늘" };
const SORA: Member = { ...MEMBER, id: "01C", displayName: "소라", jobFamily: "design" };
const UNSET: Member = { ...MEMBER, id: "01D", displayName: "가람", jobFamily: null };
const TYPE = { key: "wt_1", label: "백엔드 기능", archived: false };

const ITEM: WorkItem = {
  id: "W1", memberId: "01B", typeKey: "wt_1", title: "결제 웹훅 재시도", estimateHours: 12, estimateBy: "me",
  startedAt: "2026-11-25T00:00:00.000Z", finishedAt: null, actualHours: null, status: "in_progress", createdAt: "2026-11-25T00:00:00.000Z", updatedAt: "2026-11-25T00:00:00.000Z",
  calcExcluded: false, externalRef: null,
};
const DONE_ITEM: WorkItem = {
  ...ITEM, id: "W0", title: "작년 결제 정리", status: "done", actualHours: 10, finishedAt: "2026-04-01T00:00:00.000Z", calcExcluded: true,
};

function routes(extra: Record<string, (body: unknown) => unknown> = {}) {
  return {
    "GET /members": () => ({ members: [MINSU, HANEUL] }),
    "GET /work/types?archived=1": () => ({ types: [TYPE] }),
    "GET /work/items": () => ({ items: [ITEM, DONE_ITEM] }),
    ...extra,
  };
}

const TAB_NAV = () => within(screen.getByRole("navigation", { name: "배분 탭" }));

describe("배분 화면 틀", () => {
  it("shows four tabs and opens on the plan tab", async () => {
    stubApi(routes());
    renderAt("/work");
    expect(TAB_NAV().getAllByRole("link").map((t) => t.textContent)).toEqual(["계획", "일", "가용 시간", "점검"]);
    expect(TAB_NAV().getByRole("link", { name: "계획" })).toHaveAttribute("aria-current", "page");
    expect(await screen.findByRole("button", { name: "범위 보기" })).toBeInTheDocument();
  });

  it("switches tabs by address (?tab=)", async () => {
    stubApi(routes());
    renderAt("/work");
    fireEvent.click(TAB_NAV().getByRole("link", { name: "일" }));
    await waitFor(() => expect(where()).toBe("/work?tab=items"));
    expect(await screen.findByRole("list", { name: "일 기록" })).toBeInTheDocument();
  });

  it("asks for a dev member when there is none, and links to the member list", async () => {
    stubApi(routes({ "GET /members": () => ({ members: [SORA, UNSET] }) }));
    renderAt("/work?tab=items");
    expect(await screen.findByText("배분할 개발 직군 팀원이 없어요")).toBeInTheDocument();
    // 이유 한 줄: 역할 글만 적고 직군을 안 고른 팀원(가람)도 개발로 잡지 않는다 — 그 수를 알려 준다
    expect(screen.getByText("배분은 직군이 '개발'인 팀원만 다뤄요. 직군이 빈 팀원이 1명 있어요.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "팀원으로" })).toHaveAttribute("href", "/members");
  });

  it("has 일 기록 (opens the sheet on the current tab) and 기능 피드백 (the screen under 배분)", () => {
    expect(pageActionsFor("/work", "?tab=time").map((a) => [a.label, a.to])).toEqual([["일 기록", "/work?tab=time&new=1"], ["기능 피드백", "/work/feedback"]]);
  });
});

describe("일 탭", () => {
  it("lists work with meta and offers 끝남 기록 only on unfinished work", async () => {
    stubApi(routes());
    renderAt("/work?tab=items");
    const list = await screen.findByRole("list", { name: "일 기록" });
    const rows = within(list).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("결제 웹훅 재시도");
    expect(rows[0]).toHaveTextContent("하늘 · 백엔드 기능 · 추정 12시간 · 진행 중");
    expect(rows[1]).toHaveTextContent("추정 12시간 → 실제 10시간 · 끝남 · 계산 제외");
    expect(within(rows[0]).getByRole("button", { name: "결제 웹훅 재시도 끝남 기록" })).toBeInTheDocument();
    expect(within(rows[1]).queryByRole("button", { name: /끝남 기록/ })).toBeNull();
    expect(screen.getByRole("list", { name: "일 종류" })).toHaveTextContent("백엔드 기능");
  });

  it("marks work of non-dev members as 배분 대상 아님", async () => {
    stubApi(routes({
      "GET /members": () => ({ members: [MINSU, SORA] }),
      "GET /work/items": () => ({ items: [{ ...ITEM, id: "W9", memberId: "01C", title: "온보딩 화면 시안" }] }),
    }));
    renderAt("/work?tab=items");
    expect(await screen.findByText(/소라 · 백엔드 기능 · 추정 12시간 · 진행 중 · 배분 대상 아님/)).toBeInTheDocument();
  });

  it("records finish from a sheet at ?finish= and closes it", async () => {
    let sent: unknown;
    stubApi(routes({ "PATCH /work/items/W1": (b) => { sent = b; return ITEM; } }));
    renderAt("/work?tab=items");
    fireEvent.click(await screen.findByRole("button", { name: "결제 웹훅 재시도 끝남 기록" }));
    await waitFor(() => expect(where()).toBe("/work?tab=items&finish=W1"));
    const dialog = await screen.findByRole("dialog", { name: "결제 웹훅 재시도 끝남 기록" });
    fireEvent.change(within(dialog).getByLabelText(/^실제 걸린 시간/), { target: { value: "14" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "끝남 기록" }));
    await waitFor(() => expect(where()).toBe("/work?tab=items"));
    expect(sent).toEqual({ status: "done", actualHours: 14 });
  });

  it("opens the detail panel at ?item= and clears the link when emptied", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /work/items": () => ({ items: [{ ...ITEM, externalRef: "https://github.com/a/b/pull/1" }] }),
      "PATCH /work/items/W1": (b) => { sent = b; return ITEM; },
    }));
    renderAt("/work?tab=items&item=W1");
    const panel = await screen.findByRole("dialog", { name: "결제 웹훅 재시도" });
    expect(within(panel).getByRole("link", { name: "링크 열기" })).toHaveAttribute("href", "https://github.com/a/b/pull/1");
    expect(within(panel).getByText("하늘")).toBeInTheDocument();
    const input = within(panel).getByLabelText("PR·이슈 링크");
    expect(input).toHaveValue("https://github.com/a/b/pull/1");
    fireEvent.change(input, { target: { value: "" } });
    fireEvent.click(within(panel).getByRole("button", { name: "링크 저장" }));
    await waitFor(() => expect(where()).toBe("/work?tab=items"));
    expect(sent).toEqual({ externalRef: "" });
  });

  it("deletes a record at once and brings it back, with its fixed forecasts, from the undo toast", async () => {
    let items = [ITEM, DONE_ITEM];
    const snapshot = { item: ITEM, forecasts: [{ id: "F1", workItemId: "W1" }], interruptionIds: ["I1"], interventionIds: [] };
    let restored: unknown;
    stubApi(routes({
      "GET /work/items": () => ({ items }),
      "DELETE /work/items/W1": () => { items = [DONE_ITEM]; return { restore: snapshot }; },
      "POST /work/items/restore": (b) => { restored = b; items = [ITEM, DONE_ITEM]; return ITEM; },
    }));
    renderAt("/work?tab=items");
    fireEvent.click(await screen.findByRole("button", { name: "결제 웹훅 재시도 더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "결제 웹훅 재시도 더 보기" })).getByRole("menuitem", { name: "삭제" }));
    // 확인 창 없이 바로 지워지고, 되돌리기 토스트가 뜬다.
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(await screen.findByText("「결제 웹훅 재시도」 기록을 삭제했어요")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("button", { name: "결제 웹훅 재시도 더 보기" })).toBeNull());
    // 31 G7: 빠진 행 대신 다음 행으로.
    await waitFor(() => expect(screen.getByRole("link", { name: /^작년 결제 정리/ })).toHaveFocus());
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    // 지울 때 받은 묶음(일 + 고정한 예측 + 연결)을 그대로 돌려보내 되살린다.
    expect(await screen.findByRole("button", { name: "결제 웹훅 재시도 더 보기" })).toBeInTheDocument();
    expect(restored).toEqual(snapshot);
    expect(where()).toBe("/work?tab=items");
  });

  it("leaves a deleted record gone when the toast is not used", async () => {
    let items = [ITEM, DONE_ITEM];
    let restores = 0;
    stubApi(routes({
      "GET /work/items": () => ({ items }),
      "DELETE /work/items/W1": () => { items = [DONE_ITEM]; return { restore: { item: ITEM, forecasts: [], interruptionIds: [], interventionIds: [] } }; },
      "POST /work/items/restore": () => { restores++; return ITEM; },
    }));
    renderAt("/work?tab=items");
    fireEvent.click(await screen.findByRole("button", { name: "결제 웹훅 재시도 더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "결제 웹훅 재시도 더 보기" })).getByRole("menuitem", { name: "삭제" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "결제 웹훅 재시도 더 보기" })).toBeNull());
    expect(restores).toBe(0);
  });

  it("adds a work type inline", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /work/types": (b) => { sent = b; return { key: "wt_2", label: "버그 수정", archived: false }; } }));
    renderAt("/work?tab=items");
    fireEvent.change(await screen.findByLabelText("새 일 종류"), { target: { value: "버그 수정" } });
    fireEvent.click(screen.getByRole("button", { name: "추가" }));
    await waitFor(() => expect(sent).toEqual({ label: "버그 수정" }));
  });

  // 상세 화면이 없는 설정 행: 행을 누르면 그 자리에서 고치기가 열린다(⋯ 에만 두지 않음, policy/24).
  it("pressing a work type row opens its rename form in place", async () => {
    stubApi(routes());
    renderAt("/work?tab=items");
    fireEvent.click(await screen.findByRole("button", { name: /^백엔드 기능(?! 더 보기)/ }));
    const form = await screen.findByRole("form", { name: "백엔드 기능 이름 고치기" });
    expect(form.closest("li")).toHaveClass("px-[var(--space-4)]"); // 폼 시작선 = 행 글자 시작선(G4)
    // 열리면 입력칸에 포커스, Esc 로 닫히고 연 행으로 포커스가 돌아온다(G6·G7)
    await waitFor(() => expect(within(form).getByRole("textbox")).toHaveFocus());
    fireEvent.change(within(form).getByRole("textbox"), { target: { value: "버려질 이름" } });
    fireEvent.keyDown(within(form).getByRole("textbox"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("form", { name: "백엔드 기능 이름 고치기" })).toBeNull());
    const row = screen.getByRole("button", { name: /^백엔드 기능(?! 더 보기)/ });
    await waitFor(() => expect(row).toHaveFocus());
    // 다시 열면 고치던 값은 버려져 있다
    fireEvent.click(row);
    const again = await screen.findByRole("form", { name: "백엔드 기능 이름 고치기" });
    expect(within(again).getByRole("textbox")).toHaveValue("백엔드 기능");
  });
});

describe("일 기록 시트 ?new=1", () => {
  it("has the four fields, preselects ?member=, saves, closes and keeps the tab", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /work/items": (b) => { sent = b; return ITEM; } }));
    renderAt("/work?tab=items&new=1&member=01B");
    const dialog = await screen.findByRole("dialog", { name: "일 기록" });
    expect(within(dialog).getByRole("checkbox", { name: "하늘" })).toBeChecked();
    expect(within(dialog).getByRole("checkbox", { name: "민수" })).not.toBeChecked();
    expect(within(dialog).queryByLabelText("PR·이슈 링크")).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("일"), { target: { value: "API 정리" } });
    fireEvent.change(within(dialog).getByLabelText(/^추정 시간/), { target: { value: "8" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "더 적기" }));
    fireEvent.change(within(dialog).getByLabelText(/^PR·이슈 링크/), { target: { value: " https://github.com/acme/app/pull/9 " } });
    fireEvent.click(within(dialog).getByRole("button", { name: "일 기록" }));
    await waitFor(() => expect(where()).toBe("/work?tab=items"));
    expect(sent).toEqual({ memberId: "01B", typeKey: "wt_1", title: "API 정리", estimateHours: 8, estimateBy: "me", externalRef: "https://github.com/acme/app/pull/9" });
  });

  it("offers dev members only as the assignee", async () => {
    stubApi(routes({ "GET /members": () => ({ members: [MINSU, HANEUL, SORA, UNSET] }) }));
    renderAt("/work?tab=items&new=1");
    const dialog = await screen.findByRole("dialog", { name: "일 기록" });
    const group = within(dialog).getByRole("group", { name: "맡은 사람" });
    expect(within(group).getAllByRole("checkbox").map((c) => c.closest("label")?.textContent)).toEqual(["민수", "하늘"]);
  });
});

describe("가용 시간 탭", () => {
  const AVAIL = {
    members: [{
      memberId: "01A", name: "민수", focusHoursPerDay: 5, interruptions: [], recent: { reviewWaitHours: 3, incidentHours: 0, otherHours: 0, availableHours: 40, share: 0.075, heavy: false },
      days: [{ date: "2026-12-25", hours: 0, workday: false, holiday: "성탄절" }, { date: "2026-12-26", hours: 5, workday: true, holiday: null }],
    }],
  };

  it("shows availability as one table — a row per member with the focus-hours field and the day bars (not a block per member)", async () => {
    const two = { members: [
      AVAIL.members[0],
      { ...AVAIL.members[0], memberId: "01B", name: "하늘", focusHoursPerDay: 6 },
    ] };
    stubApi(routes({
      [`GET /work/availability?from=${todayISO()}&days=14`]: () => two,
      "GET /work/holidays": () => ({ holidays: [] }),
    }));
    renderAt("/work?tab=time");
    const table = await screen.findByRole("table", { name: "팀원별 집중 가능 시간" });
    expect(within(table).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["팀원", "하루 집중", "앞으로 2일"]);
    const rows = within(table).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("민수");
    expect(within(rows[0]).getByRole("link", { name: "민수" })).toHaveAttribute("href", "/members/01A");
    expect(within(rows[0]).getByRole("link", { name: "민수" })).toHaveClass("min-h-touch"); // 누를 자리 44px(G4)
    expect(within(rows[1]).getByLabelText("하늘 하루 집중 시간")).toHaveValue(6);
    expect(within(rows[1]).getByRole("img", { name: /앞으로 2일 집중 가능 시간/ })).toBeInTheDocument();
    // 단위는 칸 안(suffix)에 있고, 시간을 고치면 그 행에 저장 버튼이 나온다.
    expect(within(rows[0]).queryByRole("button", { name: "저장" })).toBeNull();
    fireEvent.change(within(rows[0]).getByLabelText("민수 하루 집중 시간"), { target: { value: "4" } });
    expect(within(rows[0]).getByRole("button", { name: "저장" })).toBeInTheDocument();
  });

  it("공휴일 is a plain section (no card); with none it says so in one line and the add form follows", async () => {
    stubApi(routes({
      [`GET /work/availability?from=${todayISO()}&days=14`]: () => AVAIL,
      "GET /work/holidays": () => ({ holidays: [] }),
    }));
    renderAt("/work?tab=time");
    expect(await screen.findByText("아직 적은 공휴일이 없어요. 지금은 주말만 쉬는 날로 세어요")).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "공휴일" })).toBeNull();
    expect(screen.getByRole("form", { name: "공휴일 추가" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "공휴일" }).closest(".fg-section--card")).toBeNull();
  });

  it("pressing a holiday row opens its edit form in place", async () => {
    stubApi(routes({
      [`GET /work/availability?from=${todayISO()}&days=14`]: () => AVAIL,
      "GET /work/holidays": () => ({ holidays: [{ date: "2026-12-25", name: "성탄절" }] }),
    }));
    renderAt("/work?tab=time");
    const holidays = await screen.findByRole("list", { name: "공휴일" });
    fireEvent.click(within(holidays).getByRole("button", { name: /^성탄절(?! 더 보기)/ }));
    const form = await screen.findByRole("form", { name: "성탄절 고치기" });
    // 열리면 폼 맨 위 컨트롤(날짜)에 포커스, Esc 로 닫히고 연 행으로 포커스가 돌아온다(G6·G7)
    const first = form.querySelector<HTMLElement>("input:not([type=hidden]), textarea, select, button") as HTMLElement;
    expect(within(form).getByLabelText(/^이름/)).not.toBe(first); // 이름 칸이 아니라 그 위 날짜
    expect(first.tagName).toBe("BUTTON");
    expect(first).toHaveClass("fg-date__trigger"); // 날짜 칸(키트 DateField 달력 버튼)
    expect(first).toHaveTextContent("12월 25일");
    await waitFor(() => expect(first).toHaveFocus());
    fireEvent.keyDown(first, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("form", { name: "성탄절 고치기" })).toBeNull());
    await waitFor(() => expect(within(holidays).getByRole("button", { name: /^성탄절(?! 더 보기)/ })).toHaveFocus());
    // 취소 버튼으로 닫아도 행으로 돌아온다
    fireEvent.click(within(holidays).getByRole("button", { name: /^성탄절(?! 더 보기)/ }));
    const again = await screen.findByRole("form", { name: "성탄절 고치기" });
    fireEvent.click(within(again).getByRole("button", { name: "취소" }));
    await waitFor(() => expect(within(holidays).getByRole("button", { name: /^성탄절(?! 더 보기)/ })).toHaveFocus());
  });

  it("lists, adds and removes holidays in the 공휴일 section (removal comes with an undo toast)", async () => {
    let list: Holiday[] = [{ date: "2026-12-25", name: "성탄절" }];
    const calls: string[] = [];
    stubApi(routes({
      [`GET /work/availability?from=${todayISO()}&days=14`]: () => AVAIL,
      "GET /work/holidays": () => ({ holidays: list }),
      "POST /work/holidays": (b) => { const h = b as Holiday; list = [...list.filter((x) => x.date !== h.date), h]; calls.push(`POST ${h.date} ${h.name}`); return { holidays: list }; },
      "DELETE /work/holidays/2026-12-25": () => { list = []; calls.push("DELETE 2026-12-25"); return undefined; },
    }));
    renderAt("/work?tab=time");
    const holidays = await screen.findByRole("list", { name: "공휴일" });
    expect(holidays).toHaveTextContent("성탄절");
    expect(holidays).toHaveTextContent("12월 25일 금요일");
    expect(screen.getByRole("heading", { name: "공휴일" })).toBeInTheDocument();
    const form = screen.getByRole("form", { name: "공휴일 추가" });
    const newYear = dayInMonth(1, 1);
    await pickDay(within(form).getByLabelText(/^날짜/), newYear);
    fireEvent.change(within(form).getByLabelText("이름(선택)"), { target: { value: "신정" } });
    fireEvent.click(within(form).getByRole("button", { name: "추가" }));
    await waitFor(() => expect(calls).toContain(`POST ${newYear} 신정`));
    fireEvent.click(await screen.findByRole("button", { name: "성탄절 더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "성탄절 더 보기" })).getByRole("menuitem", { name: "삭제" }));
    await waitFor(() => expect(calls).toContain("DELETE 2026-12-25"));
    expect(await screen.findByText("성탄절을 뺐어요")).toBeInTheDocument();
    // 되돌리기 = 같은 날짜·이름을 다시 넣는다.
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(calls.filter((c) => c === "POST 2026-12-25 성탄절")).toHaveLength(1));
    expect(await screen.findByRole("button", { name: "성탄절 더 보기" })).toBeInTheDocument();
  });

  it("edits a holiday in place", async () => {
    let list: Holiday[] = [{ date: "2026-12-25", name: "성탄절" }];
    const calls: string[] = [];
    stubApi(routes({
      [`GET /work/availability?from=${todayISO()}&days=14`]: () => AVAIL,
      "GET /work/holidays": () => ({ holidays: list }),
      "POST /work/holidays": (b) => { const h = b as Holiday; list = [h]; calls.push(`POST ${h.date} ${h.name}`); return { holidays: list }; },
    }));
    renderAt("/work?tab=time");
    fireEvent.click(await screen.findByRole("button", { name: "성탄절 더 보기" }));
    fireEvent.click(within(await screen.findByRole("menu", { name: "성탄절 더 보기" })).getByRole("menuitem", { name: "고치기" }));
    const form = await screen.findByRole("form", { name: "성탄절 고치기" });
    fireEvent.change(within(form).getByLabelText("이름(선택)"), { target: { value: "크리스마스" } });
    fireEvent.click(within(form).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(calls).toEqual(["POST 2026-12-25 크리스마스"]));
  });
});

describe("점검 탭", () => {
  const COVERAGE = {
    overall: { label: "전체", n: 3, in90: 2, in50: 1, rate90: 2 / 3, rate50: 1 / 3 }, byType: [], minSample: 20, smallSample: true,
    target90: [0.8, 0.97], target50: [0.35, 0.65], retired: 2, retiredDays: 180,
    items: [
      { workItemId: "W1", title: "결제", typeLabel: "백엔드 기능", p05Hours: 6, p25Hours: 9, p75Hours: 14, p95Hours: 22, actualHours: 12, madeAt: "2026-11-20T00:00:00.000Z" },
      { workItemId: "W2", title: "API 리팩터링", typeLabel: "백엔드 기능", p05Hours: 10, p25Hours: 14, p75Hours: 20, p95Hours: 26, actualHours: 31, madeAt: "2026-11-21T00:00:00.000Z" },
    ],
  };
  const RATIOS = {
    ratios: [{
      typeKey: "wt_1", label: "백엔드 기능", ratio: 1.3, count: 4, lowHistory: false, teamAverage: false,
      reviews: [{ id: "R1", memberId: "01A", typeKey: "wt_1", shownRatio: 1.3, memberView: "테스트까지 치면 그 정도 맞아요", correctedRatio: 1.5, reviewedAt: "2026-11-19T03:00:00.000Z" }],
    }],
  };

  it("shows the check facts, the items over range and all confirmation records", async () => {
    stubApi(routes({
      "GET /work/check": () => COVERAGE,
      "GET /work/members/01A/ratios": () => RATIOS,
      "GET /work/members/01B/ratios": () => ({ ratios: [] }),
    }));
    renderAt("/work?tab=check");
    expect(await screen.findByRole("heading", { name: "끝난 일 3건" })).toBeInTheDocument();
    const facts = document.querySelector("dl[aria-label='추정 점검']") as HTMLElement;
    expect(facts).toHaveTextContent("90% 범위 안67%");
    expect(facts).toHaveTextContent("범위 넘김1건");
    expect(screen.getByText("끝난 지 180일 지난 일 2건은 계산에서 뺐어요(기록은 남아 있어요)")).toBeInTheDocument();
    expect(screen.getByText(/끝난 일이 3건이라 20건보다 적어요/)).toBeInTheDocument();
    const over = screen.getByRole("list", { name: "범위를 넘긴 일" });
    expect(within(over).getAllByRole("listitem")).toHaveLength(1);
    expect(over).toHaveTextContent("API 리팩터링");
    expect(over).toHaveTextContent("실제 31시간");
    expect(within(over).getByRole("link", { name: /^API 리팩터링/ })).toHaveAttribute("href", "/work?tab=items&item=W2");
    const reviews = await screen.findByRole("list", { name: "추정 확인 기록" });
    expect(reviews).toHaveTextContent("민수 · 백엔드 기능");
    expect(reviews).toHaveTextContent("「테스트까지 치면 그 정도 맞아요」");
  });

  it("records a confirmation with the ratio shown at that moment", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /work/check": () => ({ ...COVERAGE, overall: { ...COVERAGE.overall, n: 0 }, items: [] }),
      "GET /work/members/01A/ratios": () => RATIOS,
      "GET /work/members/01B/ratios": () => ({ ratios: [] }),
      "POST /work/members/01A/reviews": (b) => { sent = b; return {}; },
    }));
    renderAt("/work?tab=check");
    expect(await screen.findByText("아직 점검할 일이 없어요")).toBeInTheDocument();
    fireEvent.click(await screen.findByRole("button", { name: "기록 남기기" }));
    const form = await screen.findByRole("form", { name: "추정 확인 기록 남기기" });
    fireEvent.click(within(form).getAllByRole("combobox")[0]);
    fireEvent.click(await screen.findByRole("option", { name: "민수" }));
    fireEvent.click(within(form).getAllByRole("combobox")[1]);
    fireEvent.click(await screen.findByRole("option", { name: /백엔드 기능/ }));
    fireEvent.change(within(form).getByLabelText(/^팀원의 답/), { target: { value: "1.5배쯤" } });
    fireEvent.click(within(form).getByRole("button", { name: "확인 기록" }));
    await waitFor(() => expect(sent).toEqual({ typeKey: "wt_1", shownRatio: 1.3, memberView: "1.5배쯤" }));
  });
});
