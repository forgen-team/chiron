import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { titleFor } from "@/src/app/titles";
import type { CalendarStatus } from "@/src/shared/api/calendar";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";

afterEach(() => { vi.unstubAllGlobals(); });

const OFF: CalendarStatus = { enabled: false, syncedAt: null, unmatched: 0, error: null, errorAt: null, events: 0, membersWithoutEmail: 0, conflicts: [] };
const SYNCED: CalendarStatus = {
  ...OFF, enabled: true, syncedAt: new Date(Date.now() - 20 * 60_000).toISOString(), unmatched: 3, events: 4, membersWithoutEmail: 1,
  conflicts: [{ memberId: "01B", memberName: "지은", meetingId: "M1", scheduledAt: "2026-12-04T00:00:00.000Z", calendarStart: "2026-12-02T05:00:00.000Z" }],
};

describe("settings › 캘린더 연결", () => {
  it("is a settings row and lists what the owner does as steps (no paragraphs), switching on at once", async () => {
    const sent: unknown[] = [];
    stubApi({ "GET /calendar": () => OFF, "PUT /calendar/settings": (b) => { sent.push(b); return { ...OFF, enabled: true }; } });
    renderApp("/settings/calendar");
    expect(titleFor("/settings/calendar")).toBe("캘린더 연결");
    expect(await screen.findByText("꺼짐 — 켜야 수집기가 1:1 일정을 가져가요")).toBeInTheDocument();
    const steps = within(screen.getByRole("list", { name: "캘린더 연결 단계" })).getAllByRole("listitem");
    expect(steps).toHaveLength(8);
    expect(steps[0]).toHaveTextContent("슬랙 토큰은 없어도 돼요");
    expect(steps[2]).toHaveTextContent("calendar.events.readonly");
    expect(steps[3]).toHaveTextContent("데스크톱 앱");
    expect(steps[4]).toHaveTextContent("chiron collect slack --calendar-setup --google-client-file");
    expect(document.querySelectorAll("main p")).toHaveLength(0);
    fireEvent.click(screen.getByRole("switch", { name: "캘린더 연결" }));
    await waitFor(() => expect(sent).toEqual([{ enabled: true }]));
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("shows the connection, last sync, unmatched 1:1s, members without an e-mail and meetings that kept a person's day", async () => {
    stubApi({ "GET /calendar": () => SYNCED });
    renderApp("/settings/calendar");
    expect(await screen.findByText("연결됨 · 1:1 일정 4건")).toBeInTheDocument();
    const rows = within(screen.getByRole("list", { name: "캘린더 연결 상태" }));
    expect(rows.getByText(/^20분 전 · /)).toBeInTheDocument();
    expect(rows.getByText(/^3건 · /)).toBeInTheDocument();
    expect(rows.getByRole("link", { name: /이메일 없는 팀원/ })).toHaveAttribute("href", "/members");
    const conflict = within(screen.getByRole("list", { name: "날짜가 다른 면담" })).getByRole("link");
    expect(conflict).toHaveAttribute("href", "/members/01B/meetings/M1?step=prep");
    expect(conflict).toHaveTextContent("지은 · 정한 날 12월 4일");
    expect(conflict).toHaveTextContent("캘린더 12월 2일 14:00");
  });

  it("says to set up again when Google refused, and asks before switching off (forgets the stored 1:1s)", async () => {
    const sent: unknown[] = [];
    stubApi({ "GET /calendar": () => ({ ...SYNCED, error: "google_auth" }), "PUT /calendar/settings": (b) => { sent.push(b); return OFF; } });
    renderApp("/settings/calendar");
    expect(await screen.findByText("구글 동의가 풀렸어요 — 수집기에서 --calendar-setup 을 다시 하세요")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("switch", { name: "캘린더 연결" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("받아 둔 1:1 일정을 지워요");
    expect(sent).toEqual([]);
    fireEvent.click(within(dialog).getByRole("button", { name: "끄기" }));
    await waitFor(() => expect(sent).toEqual([{ enabled: false }]));
  });
});
