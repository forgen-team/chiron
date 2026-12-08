import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";

afterEach(() => { vi.unstubAllGlobals(); });

const OFF = { githubScope: [], jiraSite: "", jiraProjects: [] };

describe("연결 › 하루 요약 — 맥 알림 스위치", () => {
  it("is off by default and turns on with one PUT, then says so", async () => {
    let put: unknown;
    stubApi({
      "GET /activity/settings": () => OFF,
      "GET /notify/settings": () => ({ dailySummary: false }),
      "PUT /notify/settings": (body) => { put = body; return body; },
    });
    renderApp("/settings");
    const section = await screen.findByRole("region", { name: "하루 요약" });
    const sw = await within(section).findByRole("switch", { name: "맥 알림 · 매일 09:00" });
    const row = within(section).getByRole("listitem");
    expect(row).toHaveTextContent("맥 알림 · 매일 09:00");
    expect(row).toHaveTextContent("챙길 사람, 오늘 1:1, 바뀐 약속");
    expect(sw).not.toBeChecked();
    fireEvent.click(sw);
    await waitFor(() => expect(put).toEqual({ dailySummary: true }));
    expect(await screen.findByText("맥 알림 켰어요")).toBeInTheDocument();
    await waitFor(() => expect(within(section).getByRole("switch", { name: "맥 알림 · 매일 09:00" })).toBeChecked());
  });

  it("turns off and shows the server's error when saving fails", async () => {
    let calls = 0;
    stubApi({
      "GET /activity/settings": () => OFF,
      "GET /notify/settings": () => ({ dailySummary: true }),
      "PUT /notify/settings": (body) => {
        calls += 1;
        return calls === 1 ? body : new Reply(500, { error: { code: "INTERNAL", message: "저장하지 못했어요", requestId: "t" } });
      },
    });
    renderApp("/settings");
    const section = await screen.findByRole("region", { name: "하루 요약" });
    const sw = await within(section).findByRole("switch", { name: "맥 알림 · 매일 09:00" });
    expect(sw).toBeChecked();
    fireEvent.click(sw);
    expect(await screen.findByText("맥 알림 껐어요")).toBeInTheDocument();
    fireEvent.click(within(section).getByRole("switch", { name: "맥 알림 · 매일 09:00" }));
    expect(await within(section).findByRole("alert")).toBeInTheDocument();
    expect(within(section).getByRole("switch", { name: "맥 알림 · 매일 09:00" })).not.toBeChecked();
  });

  it("reads in English", async () => {
    stubApi({ "GET /activity/settings": () => OFF, "GET /notify/settings": () => ({ dailySummary: false }) });
    renderApp("/settings", { lang: "en" });
    const section = await screen.findByRole("region", { name: "Daily summary" });
    expect(await within(section).findByRole("switch", { name: "Mac notification at 09:00" })).not.toBeChecked();
    expect(section).toHaveTextContent("Who needs you, 1:1s today, promises that changed");
  });
});
