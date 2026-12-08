import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { CalendarStatus } from "@/src/shared/api/calendar";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import { MEMBER } from "../../members/__tests__/fixtures";

afterEach(() => { vi.unstubAllGlobals(); });

const en = (path: string) => renderApp(path, { lang: "en" });
const h2 = () => screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);

describe("settings in English", () => {
  it("hub: title, seven rows and their one-line purposes", () => {
    stubApi({});
    en("/settings");
    expect(screen.getByRole("heading", { level: 1, name: "Connections" })).toBeInTheDocument();
    const rows = within(screen.getByRole("region", { name: "Settings items" })).getAllByRole("listitem");
    expect(rows.map((r) => r.querySelector(".fg-row__title")?.textContent)).toEqual([
      "Question bank", "Criteria", "Pseudonyms", "Slack import", "CX feedback", "Calendar link", "Data",
    ]);
    expect(screen.getByText("Hide names before anything goes to AI")).toBeInTheDocument();
  });

  it("data: principles, export warning, retention and the delete-everything confirm with the English word", async () => {
    let reset: unknown = null;
    stubApi({
      "GET /data/retention": () => ({ rawNote: "purge_90d", rawNotePurgeDays: 90, scheduledPurges: 1, aiCallDays: 90 }),
      "GET /members": () => ({ members: [MEMBER, { ...MEMBER, id: "02M", displayName: "민수" }] }),
      "POST /data/reset": (body) => { reset = body; return undefined; },
    });
    en("/settings/data");
    expect(screen.getByRole("heading", { level: 1, name: "Data" })).toBeInTheDocument();
    expect(h2()).toEqual(["Principles", "Export", "Original 1:1 notes"]);
    expect(within(screen.getByRole("list", { name: "Principles" })).getAllByRole("listitem")[0]).toHaveTextContent("No rankings or scores");
    expect(screen.getByRole("note")).toHaveTextContent("unencrypted");
    expect(screen.getByRole("link", { name: "All as JSON" })).toHaveAttribute("href", "/v1/export?format=json");
    expect(await screen.findByText("1 original scheduled for deletion (evidence kept as a quote stays)")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: "Connections" }).map((a) => a.getAttribute("href"))).toContain("/settings");
    fireEvent.click(screen.getByRole("button", { name: "More" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete everything" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("2 members and every 1:1, piece of evidence, state check and work record will be deleted.");
    const confirmButton = within(dialog).getByRole("button", { name: "Delete everything" });
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "delete everything" } });
    fireEvent.click(confirmButton);
    await waitFor(() => expect(reset).toEqual({ confirm: "RESET_ALL" }));
    expect(await screen.findByText("Deleted all data")).toBeInTheDocument();
  });

  it("calendar: off state and eight steps with the commands kept as code", async () => {
    const off: CalendarStatus = { enabled: false, syncedAt: null, unmatched: 0, error: null, errorAt: null, events: 0, membersWithoutEmail: 0, conflicts: [] };
    stubApi({ "GET /calendar": () => off });
    en("/settings/calendar");
    expect(screen.getByRole("heading", { level: 1, name: "Calendar link" })).toBeInTheDocument();
    expect(await screen.findByText("Off — turn it on so the collector fetches 1:1 events")).toBeInTheDocument();
    const steps = within(screen.getByRole("list", { name: "Calendar link steps" })).getAllByRole("listitem");
    expect(steps).toHaveLength(8);
    expect(steps[4]).toHaveTextContent("On the Mac, run chiron collect slack --calendar-setup --google-client-file downloaded.json → give consent");
    expect(screen.getByRole("switch", { name: "Calendar link" })).toBeInTheDocument();
  });

  it("CX feedback: off description, switch and save button", async () => {
    stubApi({ "GET /cx": () => ({
      settings: { enabled: false, channels: [], repos: [], days: 30, minSample: 10, ackAt: null },
      status: { features: 0, prs: 0, feedback: 0, pending: 0, unsuggested: 0, lastFeedbackAt: null },
    }) });
    en("/settings/cx");
    expect(screen.getByRole("heading", { level: 1, name: "CX feedback" })).toBeInTheDocument();
    expect(await screen.findByText("Off — turn it on so the collector can import")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Import CX feedback" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeInTheDocument();
  });

  it("Slack import: sections, empty results, and the first switch-on asks with the English notice", async () => {
    stubApi({
      "GET /slack": () => ({ settings: { enabled: false, intervalHours: 24, days: 7, dailyCap: 20, ackAt: null }, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /slack/fetch": () => ({ state: "idle", collector: false, collectorSilent: false, messages: 0, people: 0 }),
    });
    en("/settings/slack");
    expect(screen.getByRole("heading", { level: 1, name: "Slack import" })).toBeInTheDocument();
    expect(await screen.findByText("Nothing imported yet")).toBeInTheDocument();
    expect(h2()).toEqual(["Import", "Collector connection", "Imported results"]);
    expect(screen.getByRole("button", { name: "Create collector token" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("switch", { name: "Import member messages" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("Turn on Slack import?");
    expect(dialog).toHaveTextContent("It reads what you post in channels I'm in — never DMs.");
    expect(within(dialog).getByRole("button", { name: "Confirm and turn on" })).toBeInTheDocument();
  });

  it("pseudonyms: sections, auto-added names and the add sheet", async () => {
    stubApi({
      "GET /pseudonyms": () => ({ entries: [{ id: "e1", kind: "person", memberId: "01M", memberName: "지은", surface: "지은", token: "⟦P1⟧", auto: true }], exceptions: [] }),
      "GET /ai-calls?limit=50": () => ({ calls: [] }),
    });
    en("/settings/pseudonyms");
    expect(await screen.findByRole("list", { name: "List of names to hide" })).toHaveTextContent("⟦P1⟧ · member 지은");
    expect(screen.getByText("지은 (auto)")).toBeInTheDocument();
    expect(h2()).toEqual(["Names to hide", "Masked words", "Words that aren't names", "Sent records", "Claude connection"]);
    expect(await screen.findByText("Nothing has been sent to AI yet")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("link", { name: "Add identifier" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByRole("button", { name: "Add identifier" })).toBeDisabled();
  });

  it("criteria: sections, rule names and summaries", async () => {
    const rule = (ruleKey: string, params: object) => ({ ruleKey, memberId: null, memberName: null, enabled: true, params, reason: null, updatedAt: null });
    stubApi({
      "GET /settings/signals": () => ({ preset: "normal", base: [rule("stress_new", { window: 14, count: 1 }), rule("no_meeting", { factor: 1.5 })], overrides: [], stateLink: { enabled: true, sigmaFactor: 1.3 } }),
      "GET /settings/weights": () => ({ defaultGradeWeights: { G1: 1, G2: 0.8, G3: 0.7, G4: 0.5, G5: 0.3 }, rows: [], stateRecencyDays: 21 }),
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /settings/reflect": () => ({ hypothesisDays: 90 }),
    });
    en("/settings/criteria");
    expect(screen.getByRole("heading", { level: 1, name: "Criteria" })).toBeInTheDocument();
    const rules = await screen.findByRole("list", { name: "Signal rules" });
    expect(rules).toHaveTextContent("New stress-signs evidence");
    expect(rules).toHaveTextContent("Seen 1 time within 14 days");
    expect(rules).toHaveTextContent("1.5× the cycle");
    expect(screen.getByText("Now: Normal")).toBeInTheDocument();
    expect(await screen.findByRole("list", { name: "Trait importance" })).toHaveTextContent("How they take on work");
    expect(screen.getByRole("button", { name: "Add override" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reset signals to default" })).toBeInTheDocument();
  });

  it("question bank: empty state and the add sheet", async () => {
    stubApi({ "GET /scenarios": () => ({ scenarios: [] }) });
    en("/settings/questions");
    expect(screen.getByRole("heading", { level: 1, name: "Question bank" })).toBeInTheDocument();
    expect(await screen.findByText("No questions yet")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("link", { name: "Add question" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByRole("button", { name: "Add question" })).toBeDisabled();
    expect(within(dialog).getByLabelText("Question")).toBeInTheDocument();
  });
});
