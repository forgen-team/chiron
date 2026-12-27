import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { buildCommands, toCommandItems } from "@/src/app/commands";
import { MEMBER } from "@/src/pages/members/__tests__/fixtures";
import { ApiError, errorMessage, statusMessage, statusSteps, type AIStatus } from "@/src/shared/api/client";
import { dayLabel, kstAgo, kstDate, storedFullDay } from "@/src/shared/lib/format";
import { nextMeetingText } from "@/src/shared/lib/meetingDay";
import { READY_STATUS, stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { filterCommands } from "@forgen-team/ui";
import { backfillStepResult } from "@/src/shared/api/activity";
import { ruleSummary } from "@/src/pages/settings/criteria/rules";
import { ooCounts } from "@/src/pages/today/todayFormat";
import { getLang, serverText, setLang, t, tIn } from "..";

const sections = () => [...screen.getByRole("navigation", { name: /sections|섹션/ }).querySelectorAll("a")].map((a) => a.textContent);

describe("t", () => {
  it("fills {name} params and picks the English plural by count", () => {
    expect(tIn("en", "app.cmd.member_meeting", { name: "Ann" })).toBe("Ann 1:1");
    expect(tIn("ko", "app.cmd.member_meeting", { name: "지은" })).toBe("지은 면담");
    expect(tIn("en", "common.date.days_ago", { count: 1 })).toBe("1 day ago");
    expect(tIn("en", "common.date.days_ago", { count: 3 })).toBe("3 days ago");
    expect(tIn("ko", "common.date.days_ago", { count: 3 })).toBe("3일 전");
  });

  it("oss-r7: a count of 1 takes the English singular in every 'number + noun' line, Korean unchanged", () => {
    setLang("en");
    expect(ooCounts(t, { topics: 0, learn: 0, open: 1 })).toBe("0 topics · 0 to learn · 1 open promise");
    expect(ooCounts(t, { topics: 1, learn: 2, open: 3 })).toBe("1 topic · 2 to learn · 3 open promises");
    expect(ooCounts(t, { topics: 1, learn: 0 })).toBe("1 topic · 0 to learn");
    expect(tIn("en", "members.promise.state.late", { count: 1 })).toBe("1 day overdue");
    expect(tIn("en", "members.portrait.chip_title", { axis: "Pace", level: "high", count: 1 })).toBe("Pace · confidence high · 1 piece of evidence");
    expect(tIn("en", "settings.conn.slack_desc", { count: 1 })).toMatch(/the last 1 day on each run$/);
    expect(ruleSummary("conflict_rise", { count: 2, window: 1 })).toBe("2 within 1 day");
    expect(ruleSummary("state_stale", { days: 14 })).toBe("14 days since the last check");
    expect(backfillStepResult({ key: "github", state: "done", count: 1, reviews: 1 })).toBe("1 PR, 1 review");
    setLang("ko");
    expect(ooCounts(t, { topics: 0, learn: 0, open: 1 })).toBe("이야기할 것 0 · 알아 갈 것 0 · 열린 약속 1");
    expect(ruleSummary("conflict_rise", { count: 2, window: 14 })).toBe("14일 안에 2건");
    expect(ruleSummary("state_stale", {})).toBe("마지막 체크 뒤 —");
  });

  it("follows the current language", () => {
    setLang("en");
    expect(t("app.nav.work")).toBe("Allocation");
    setLang("ko");
    expect(t("app.nav.work")).toBe("배분");
  });
});

describe("API errors from the key (errors.* · label.*)", () => {
  const tooLong = new ApiError(400, "BAD_REQUEST", "이름은 60자까지예요", undefined, "field.too_long", { field: "label.name", max: "60" });

  it("builds the text in the screen language from key + params, the field from label.*", () => {
    setLang("en");
    expect(errorMessage(tooLong)).toBe("Name can be at most 60 characters");
    setLang("ko");
    expect(errorMessage(tooLong)).toBe(serverText("field.too_long", { field: "label.name", max: "60" }));
    expect(errorMessage(tooLong)).toContain("60");
  });

  it("fills a label with its own params, and a rule param with another message", () => {
    setLang("en");
    expect(errorMessage(new ApiError(400, "BAD_REQUEST", "x", undefined, "field.required", { field: "label.task_n_title", n: "2" }))).toBe("Task 2 title is required");
    const rule = errorMessage(new ApiError(400, "BAD_REQUEST", "x", undefined, "work.not_dev_member_task", { rule: "work.dev_only" }));
    expect(rule).not.toContain("work.dev_only");
    expect(rule).toContain("this task belongs to a member who is not an allocation target");
  });

  it("falls back to the server message for a key the web does not know, then to a plain line", () => {
    setLang("en");
    expect(errorMessage(new ApiError(400, "BAD_REQUEST", "server text", undefined, "brand.new_key"))).toBe("server text");
    expect(errorMessage(new Error("boom"))).toBe("Couldn't process the request. Try again in a moment.");
  });
});

describe("/v1/status texts from messageKey · stepKeys", () => {
  const down: AIStatus = {
    claude: { ready: false, installed: false, code: "cli_missing" }, appVersion: "t", dataDir: "/d",
    message: "Claude 가 연결되지 않아…", messageKey: "status.cli_missing",
    steps: ["설치", "실행", "새로 고침"], stepKeys: ["status.step_install", "status.step_run_login", "status.step_reload_no_restart"],
  };

  it("shows the dictionary text of the keys in the screen language", () => {
    setLang("en");
    expect(statusMessage(down)).toMatch(/^Claude is not connected/);
    expect(statusSteps(down)[2]).toBe("Reload this page (no need to restart chiron).");
    expect(statusSteps({ ...down, stepKeys: undefined })).toEqual(down.steps);
  });
});

describe("screen language follows the server (status lang)", () => {
  it("draws the frame in English when the server says en — tabs, ⌘K, page actions", async () => {
    stubApi({ "GET /status": () => ({ ...READY_STATUS, lang: "en" }), "GET /members": () => ({ members: [] }) });
    renderApp("/members");
    await waitFor(() => expect(sections()).toEqual(["This week", "1:1", "Promises", "Connections"]));
    expect(getLang()).toBe("en");
    expect(screen.getByRole("navigation", { name: "chiron sections" })).toBeInTheDocument();
    expect((await screen.findAllByRole("link", { name: "Add member" }))[0]).toBeInTheDocument(); // 페이지 동작 + 빈 상태 버튼
    fireEvent.keyDown(window, { key: "k", code: "KeyK", ctrlKey: true });
    const palette = await screen.findByRole("dialog");
    expect(within(palette).getByText("Evidence candidates")).toBeInTheDocument();
    expect(within(palette).getByText("Connections")).toBeInTheDocument();
  });

  it("switches back to Korean when the server says ko, even after an English first paint", async () => {
    stubApi({ "GET /status": () => ({ ...READY_STATUS, lang: "ko" }), "GET /members": () => ({ members: [] }) });
    renderApp("/", { lang: "en" });
    expect(sections()).toEqual(["This week", "1:1", "Promises", "Connections"]);
    await waitFor(() => expect(sections()).toEqual(["이번 주", "1:1", "약속", "연결"]));
  });

  it("keeps the guessed language when the server does not send lang (older server)", async () => {
    stubApi({ "GET /members": () => ({ members: [] }) });
    renderApp("/members", { lang: "en" });
    expect((await screen.findAllByRole("link", { name: "Add member" }))[0]).toBeInTheDocument(); // 페이지 동작 + 빈 상태 버튼
    expect(sections()).toEqual(["This week", "1:1", "Promises", "Connections"]);
    expect(getLang()).toBe("en");
  });

  it("⌘K commands and their search words are in the given language", () => {
    const items = toCommandItems(buildCommands([MEMBER], [], "/", "en"), () => undefined);
    expect(items.slice(0, 8).map((c) => c.label)).toEqual(["This week", "1:1", "Promises", "Members", "Allocation", "Evidence candidates", "Record", "Add task"]);
    expect(filterCommands(items, "지은 1:1").map((c) => c.id)).toContain("meeting:01M");
    expect(filterCommands(items, "state check").map((c) => c.id)).toContain("record");
  });

  it("the demo badge and the Claude banner speak English", async () => {
    stubApi({
      "GET /status": () => ({ claude: { ready: false, installed: false, code: "demo_mode" }, messageKey: "status.demo", demo: true, appVersion: "t", dataDir: "/d", lang: "en" }),
      "GET /members": () => ({ members: [] }),
    });
    renderApp("/");
    const note = await screen.findByRole("note", { name: "Example mode" });
    expect(note).toHaveTextContent("Example team");
  });
});

describe("dates follow the screen language", () => {
  const NOW = new Date("2026-11-27T01:40:00.000Z");

  it("English uses Intl (en-US) in Seoul time", () => {
    setLang("en");
    expect(kstDate("2026-11-27T01:40:00.000Z", NOW)).toBe("Nov 27");
    expect(kstDate("2025-12-31T14:59:00.000Z", NOW)).toBe("Dec 31, 2025");
    expect(kstAgo("2026-11-27T01:35:00.000Z", NOW)).toBe("5 minutes ago");
    expect(kstAgo("2026-11-26T01:40:00.000Z", NOW)).toBe("1 day ago");
    expect(dayLabel("2026-12-04")).toBe("Fri, Dec 4");
    expect(storedFullDay("2025-03-02T00:00:00.000Z")).toBe("Mar 2, 2025");
    expect(nextMeetingText("2026-11-20", new Date("2026-11-27T12:00:00"))).toBe("Next 1:1 Nov 20 · past");
  });
});

describe("전체 삭제 확인 낱말", () => {
  it("the person types the word of the screen language; the server gets the fixed token", async () => {
    let reset: unknown = null;
    stubApi({
      "GET /data/retention": () => ({ rawNote: "keep", rawNotePurgeDays: 90, scheduledPurges: 0, aiCallDays: 90 }),
      "GET /members": () => ({ members: [] }),
      "POST /data/reset": (body) => { reset = body; return undefined; },
    });
    renderApp("/settings/data", { lang: "en" });
    fireEvent.click(await screen.findByRole("button", { name: "More" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete everything" }));
    const dialog = await screen.findByRole("alertdialog");
    const box = within(dialog).getByRole("textbox");
    fireEvent.change(box, { target: { value: "전체 삭제" } });
    const confirm = within(dialog).getAllByRole("button").at(-1) as HTMLButtonElement;
    expect(confirm).toBeDisabled();
    fireEvent.change(box, { target: { value: "delete everything" } });
    expect(confirm).toBeEnabled();
    fireEvent.click(confirm);
    await waitFor(() => expect(reset).toEqual({ confirm: "RESET_ALL" }));
  });
});
