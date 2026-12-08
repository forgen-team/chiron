import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { MEMBER } from "@/src/pages/members/__tests__/fixtures";
import { MemberTabs, memberTabHref, memberViewOf, oneOnOneHistoryHref, PathBar, tabOfView, tabRedirect } from "@/src/pages/members/MemberFrame";
import { stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { scrollAction } from "../scrollMemory";
import { enteredFrom, forgetSection, rememberSection, sectionRootOf } from "../sections";
import { openMemberId } from "../TeamRail";

/** v5 이동 구조: 구역 → 팀원 페이지 2단, 뒤로는 단계 → 탭 → 구역, 구역은 보던 자리로. */

describe("sections — 들어온 구역 기억", () => {
  it("knows section roots (and their sub pages) and treats member pages as not a section", () => {
    expect(sectionRootOf("/")).toBe("/");
    expect(sectionRootOf("/oos")).toBe("/oos");
    expect(sectionRootOf("/settings/slack")).toBe("/settings");
    expect(sectionRootOf("/work/feedback")).toBe("/work");
    expect(sectionRootOf("/members")).toBe("/members");
    expect(sectionRootOf("/members/01M")).toBeNull();
    expect(sectionRootOf("/members/01M/meetings/mt1")).toBeNull();
  });

  it("remembers the section address without one-off values, and falls back to the first screen", () => {
    expect(enteredFrom()).toEqual({ href: "/", root: "/", label: "이번 주" });
    rememberSection("/members", "?show=archived&new=1");
    expect(enteredFrom()).toEqual({ href: "/members?show=archived", root: "/members", label: "팀원" });
    rememberSection("/members/01M", "?tab=talk");
    expect(enteredFrom().href).toBe("/members?show=archived");
    rememberSection("/oos", "?record=1");
    expect(enteredFrom()).toEqual({ href: "/oos", root: "/oos", label: "1:1" });
    rememberSection("/nowhere", "");
    expect(enteredFrom().href).toBe("/oos");
    forgetSection();
    expect(enteredFrom().href).toBe("/");
  });

  it("keeps the memory for this document only — nothing in sessionStorage, so a typed address, reload or outside link starts from 이번 주 (r6 Y4)", () => {
    rememberSection("/settings", "");
    expect(enteredFrom()).toEqual({ href: "/settings", root: "/settings", label: "연결" });
    expect(Object.keys(window.sessionStorage).filter((k) => k.includes("entered"))).toEqual([]);
    forgetSection(); // 새 문서(직접 연 주소·새로 고침)
    expect(enteredFrom()).toEqual({ href: "/", root: "/", label: "이번 주" });
  });
});

describe("scrollAction", () => {
  it("restores on back/forward, shell moves and the ← section link; top on push; keeps other replaces", () => {
    expect(scrollAction("POP", null)).toBe("restore");
    expect(scrollAction("REPLACE", { fromShell: true })).toBe("restore");
    expect(scrollAction("PUSH", { restoreScroll: true })).toBe("restore");
    expect(scrollAction("PUSH", null)).toBe("top");
    expect(scrollAction("REPLACE", null)).toBe("keep");
  });
});

describe("member frame", () => {
  it("maps old tab values to the v5 views and builds tab addresses", () => {
    expect(memberViewOf(null)).toBe("person");
    expect(memberViewOf("know")).toBe("person");
    expect(memberViewOf("state")).toBe("person");
    expect(memberViewOf("talk")).toBe("history");
    expect(memberViewOf("work")).toBe("activity");
    expect(memberViewOf("activity")).toBe("activity");
    expect(memberViewOf("history")).toBe("history");
    expect(tabRedirect("01M", "oo")).toBe("/members/01M/meetings/next");
    expect(tabRedirect("01M", "activity")).toBeNull();
    expect(tabRedirect("01M", null)).toBeNull();
    expect(tabOfView("history")).toBe("oo");
    expect(memberTabHref("01M", "person")).toBe("/members/01M");
    expect(memberTabHref("01M", "oo")).toBe("/members/01M/meetings/next");
    expect(memberTabHref("01M", "activity")).toBe("/members/01M?tab=activity");
    expect(oneOnOneHistoryHref("01M")).toBe("/members/01M?tab=talk");
    expect(openMemberId("/members/01M/meetings/mt1")).toBe("01M");
    expect(openMemberId("/members")).toBeNull();
  });
});

describe("team rail and path bar", () => {
  const OTHER = { ...MEMBER, id: "02M", displayName: "민준", nextMeetingAt: "2026-12-03T00:00:00.000Z" };
  const GONE = { ...MEMBER, id: "03M", displayName: "보관됨", archivedAt: "2026-11-01T00:00:00.000Z" };

  it("lists people we work with with their next 1:1, and nobody is marked outside a member page", async () => {
    stubApi({ "GET /members": () => ({ members: [MEMBER, OTHER, GONE] }) });
    renderApp("/oos");
    const rail = await screen.findByRole("navigation", { name: "팀" });
    await waitFor(() => expect(within(rail).getAllByRole("link").map((a) => a.textContent)).toEqual(["팀", "지은", "민준12/3(목)", "+ 팀원 추가"]));
    expect(within(rail).queryByRole("link", { current: "page" })).toBeNull();
  });

  it("the path bar shows ← section and the path; ← goes back to the remembered section address", async () => {
    rememberSection("/oos", "?view=all");
    const router = createMemoryRouter([
      { path: "/members/:id", element: <><PathBar name="지은" tab="oo" step="진행 · 12/3(목)" /><MemberTabs memberId="01M" active="oo" /></> },
      { path: "/oos", element: <p>1:1 구역</p> },
    ], { initialEntries: ["/members/01M"] });
    render(<RouterProvider router={router} />);
    expect(screen.getByRole("navigation", { name: "현재 위치" })).toHaveTextContent("1:1›지은›진행 · 12/3(목)"); // 1:1 구역에서 연 1:1 탭은 "1:1"을 한 번만(oss-r6 Y5)
    const tabs = screen.getByRole("navigation", { name: "팀원 탭" });
    expect(within(tabs).getAllByRole("link").map((a) => a.getAttribute("href"))).toEqual(["/members/01M", "/members/01M/meetings/next", "/members/01M?tab=activity", "/members/01M?tab=promises", "/members/01M?tab=growth"]);
    fireEvent.click(screen.getByRole("link", { name: "1:1 화면으로 돌아가기" }));
    await waitFor(() => expect(`${router.state.location.pathname}${router.state.location.search}`).toBe("/oos?view=all"));
    expect(router.state.location.state).toEqual({ restoreScroll: true });
  });

  it("is not drawn on the members list (the page is the same list)", async () => {
    stubApi({ "GET /members": () => ({ members: [MEMBER] }) });
    renderApp("/members");
    await screen.findAllByRole("link", { name: /지은/ });
    expect(screen.queryByRole("navigation", { name: "팀" })).toBeNull();
  });
});
