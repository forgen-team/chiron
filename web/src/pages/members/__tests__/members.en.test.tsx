import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { MemberSummary } from "@/src/shared/api/judgment";
import type { TodayView } from "@/src/shared/api/signals";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER, portraitRoutes } from "./fixtures";

// 영어 화면(서버 lang 이 en): 화면 제목·주 버튼·빈 상태·라벨이 영어로 나오는지. 서버 데이터(이름·성향 이름·인용)는 그대로.

const T0 = "2026-11-26T00:00:00.000Z";
const TODAY: TodayView = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] };

const detail = {
  ...portraitRoutes(),
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
  "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
  "GET /today": () => TODAY,
};

const en = (path: string) => renderApp(path, { lang: "en" });

describe("members in English — list /members", () => {
  it("shows the empty list, the toolbar and the filter in English", async () => {
    stubApi({ "GET /members": () => ({ members: [] }), "GET /today": () => TODAY });
    en("/members");
    expect(await screen.findByRole("heading", { level: 1, name: "Members" })).toBeInTheDocument();
    expect(await screen.findByText("No members yet")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: "Add member" }).some((a) => a.getAttribute("href") === "/members?new=1")).toBe(true);
    expect(screen.getByRole("radio", { name: "Trait table" })).toBeInTheDocument();
    expect(screen.getByLabelText("Search names")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Filter" }));
    fireEvent.click(await screen.findByRole("checkbox", { name: "People you no longer work with" }));
    expect(await screen.findByText("No one you've stopped working with")).toBeInTheDocument();
  });

  it("writes the row meta in English with an English 1:1 day", async () => {
    stubApi({
      "GET /members": () => ({ members: [{ ...MEMBER, nextMeetingAt: "2026-12-02T00:00:00.000Z" }] }),
      "GET /today": () => ({ ...TODAY, candidates: [{ memberId: "01M", memberName: "지은", total: 3, bySource: { meeting: 3, slack: 0, rehearsal: 0, check: 0 } }] }),
    });
    en("/members");
    const list = await screen.findByRole("list", { name: "People you work with" });
    await waitFor(() => expect(within(list).getByRole("link")).toHaveTextContent("지은백엔드 · Next 1:1 Wed, Dec 2 · Evidence candidates 3"));
    expect(within(list).getByRole("button", { name: "지은 1:1" })).toBeInTheDocument();
    expect(within(list).getByRole("button", { name: "More for 지은" })).toBeInTheDocument();
  });

  it("asks the principles in English when adding a member", async () => {
    stubApi({ "GET /principles": () => ({ ackAt: null }), "GET /members": () => ({ members: [] }), "GET /today": () => TODAY });
    en("/members?new=form");
    const panel = await screen.findByRole("dialog", { name: "Add member" });
    // The first field is the name; Slack sits behind a folded "Connect Slack (optional)".
    const fields = within(panel).getAllByRole("textbox");
    expect(fields[0]).toBe(within(panel).getByLabelText("Name"));
    // Opening the form puts the caret in Name (not on the dialog, which took two Tabs to reach Name).
    await waitFor(() => expect(within(panel).getByLabelText("Name")).toHaveFocus());
    expect(within(panel).queryByLabelText("Slack user ID (optional)")).toBeNull();
    fireEvent.click(within(panel).getByRole("button", { name: "Connect Slack (optional)" }));
    expect(within(panel).getByLabelText("Slack user ID (optional)")).toBeInTheDocument();
    fireEvent.change(within(panel).getByLabelText("Name"), { target: { value: "Ann" } });
    const submit = within(panel).getByRole("button", { name: "Add member" });
    expect(submit).toBeDisabled();
    fireEvent.click(within(panel).getByLabelText("I've read the principles: no rankings or scores, and I take out evidence that's wrong"));
    expect(submit).toBeEnabled();
  });
});

describe("members in English — member screen /members/:id", () => {
  it("shows the tabs, the traits with confidence words and the empty judgments in English", async () => {
    stubApi(detail);
    en("/members/01M");
    const tabs = await screen.findByRole("navigation", { name: "Member tabs" });
    expect(within(tabs).getAllByRole("link").map((a) => a.textContent)).toEqual(["Person", "1:1", "Activity", "Promises", "Growth record"]);
    const list = await screen.findByRole("list", { name: "Traits" });
    const rows = within(list).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("Medium");
    expect(rows[0]).toHaveTextContent("Strengths 1 · Cautions 0");
    expect(rows[3]).toHaveTextContent("Ask in the next 1:1");
    expect(screen.getByRole("link", { name: "View summary" })).toHaveAttribute("href", "/members/01M/summary");
    expect(screen.getByRole("link", { name: "Feedback draft" })).toBeInTheDocument();
    expect(screen.getByText("No judgments written yet")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Record my judgment" })).toBeInTheDocument();
  });

  it("opens the trait side panel in English", async () => {
    stubApi(detail);
    en("/members/01M?axis=blocked");
    const panel = await screen.findByRole("dialog", { name: "막혔을 때 행동" });
    expect(within(panel).getByText(/Confidence: Conflicting · Evidence 3 \(said 1 · did 2\)/)).toBeInTheDocument();
    // 영어 근거 줄: 괄호 앞 한 칸, 인용은 “…”(「」 아님, oss-r6 Y3).
    const line = within(panel).getByText(/11\/12 Observation \(Observed behavior · Strength\) “/);
    expect(line.textContent).not.toMatch(/[「」]/);
    expect(within(panel).getByRole("region", { name: "Unknowns" })).toHaveTextContent("Some evidence points different ways");
    expect(within(panel).getByRole("link", { name: "Record evidence for this trait" })).toBeInTheDocument();
  });

  it("says when the member does not exist, in English", async () => {
    stubApi({});
    en("/members/nope");
    expect(await screen.findByText(/Couldn't find this member/)).toBeInTheDocument();
  });

  it("shows an archived member in English", async () => {
    stubApi({ ...detail, "GET /members/01M": () => ({ ...MEMBER, archivedAt: "2026-10-01T00:00:00.000Z" }) });
    en("/members/01M");
    expect(await screen.findByText("You haven't worked with 지은 since 10/1")).toBeInTheDocument();
    expect(screen.getByText("No longer working together")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Restore" })).toBeInTheDocument();
  });
});

describe("members in English — talk and work tabs", () => {
  it("talk tab: empty next 1:1, practice and past 1:1s", async () => {
    stubApi({ ...detail, "GET /members/01M/meetings": () => ({ meetings: [] }), "GET /today?member=01M": () => TODAY,
      "GET /rehearsals": () => ({ waiting: 0, rehearsals: [] }) });
    en("/members/01M?tab=talk");
    expect(await screen.findByText("No 1:1 scheduled")).toBeInTheDocument();
    expect(await screen.findByText("No practice yet")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: "New practice" }).length).toBeGreaterThan(0);
    expect(await screen.findByText("No past 1:1s")).toBeInTheDocument();
  });

  it("talk tab: a planned 1:1 with an English day", async () => {
    const planned = { id: "mt1", memberId: "01M", scheduledAt: "2026-12-02T00:00:00.000Z", heldAt: null, status: "planned", rawNote: null,
      extractionState: "none", createdAt: T0, updatedAt: T0 };
    stubApi({ ...detail, "GET /members/01M/meetings": () => ({ meetings: [planned] }), "GET /today?member=01M": () => TODAY,
      "GET /members/01M/prep": () => ({ prep: null, context: {} }), "GET /rehearsals": () => ({ waiting: 0, rehearsals: [] }) });
    en("/members/01M?tab=talk");
    const next = await screen.findByRole("list", { name: "Next 1:1" });
    await waitFor(() => expect(within(next).getByRole("link")).toHaveTextContent("1:1 on Wed, Dec 2Not prepared"));
  });

  it("work tab: a non-developer is not part of allocation", async () => {
    stubApi({ ...detail, "GET /members/01M": () => ({ ...MEMBER, jobFamily: "design" }) });
    en("/members/01M?tab=work");
    fireEvent.click(await screen.findByRole("button", { name: "More · work allocation" }));
    expect(await screen.findByText("Not part of allocation: the job family is Design")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Edit details" })).toHaveAttribute("href", "/members/01M?tab=work&edit=1");
  });
});

describe("members in English — sheets and summary", () => {
  it("feedback draft sheet in English", async () => {
    stubApi(detail);
    en("/members/01M?feedback=1");
    const sheet = await screen.findByRole("dialog", { name: "Feedback draft" });
    expect(within(sheet).getByRole("radio", { name: "Strength feedback" })).toBeChecked();
    expect(within(sheet).getByRole("radio", { name: "Last 90 days" })).toBeChecked();
    expect(within(sheet).getByRole("button", { name: "Make draft" })).toBeInTheDocument();
    expect(within(sheet).getByRole("button", { name: "Copy" })).toBeDisabled();
  });

  it("judgment panel in English", async () => {
    const axes = fiveValueAxes();
    axes[1] = { ...axes[1], hypotheses: [{ ...axes[1].hypotheses[0], id: "j1", origin: "judgment", statement: "막히면 혼자 오래 붙잡는 것 같다" }] };
    stubApi({ ...detail, "GET /members/01M/axes": () => ({ axes }) });
    en("/members/01M?judgment=j1");
    const panel = await screen.findByRole("dialog", { name: "My judgment" });
    expect(await within(panel).findByText("Never checked yet")).toBeInTheDocument();
    expect(within(panel).getByText(/Not checked yet/)).toBeInTheDocument();
    expect(within(panel).getByRole("button", { name: "Check again" })).toBeInTheDocument();
  });

  it("summary page in English", async () => {
    const sum: MemberSummary = {
      member: MEMBER, generatedAt: T0,
      axes: [{ key: "intake", label: "일 받는 방식", sensitive: false, unknown: [], uncertain: [],
        known: [{ id: "h1", statement: "열린 일을 받으면 질문 목록부터 만든다", situation: null, origin: "evidence", polarity: "strength", judging: false,
          confidence: "medium", saidDidConflict: false, supportCount: 2, contraCount: 0, evidence: [] }] }],
      states: [],
    };
    stubApi({ "GET /members/01M/summary": () => sum });
    en("/members/01M/summary");
    expect(await screen.findByRole("heading", { level: 1, name: "지은 summary" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Known" })).toHaveTextContent("Strength · Confidence: Medium · Evidence 2");
    expect(screen.getByRole("region", { name: "Not certain" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Current state" })).toBeInTheDocument();
  });
});

describe("design kit text follows the screen language", () => {
  it("names the kit's own sheet close button in English, and in Korean on a Korean screen", async () => {
    stubApi({ "GET /members": () => ({ members: [] }), "GET /today": () => TODAY });
    const first = en("/members?new=1");
    const sheet = await screen.findByRole("dialog");
    expect(within(sheet).getByRole("button", { name: "Close" })).toBeInTheDocument();
    expect(within(sheet).queryByRole("button", { name: "닫기" })).toBeNull();
    first.unmount();

    renderApp("/members?new=1", { lang: "ko" });
    const ko = await screen.findByRole("dialog");
    expect(within(ko).getByRole("button", { name: "닫기" })).toBeInTheDocument();
  });
});
