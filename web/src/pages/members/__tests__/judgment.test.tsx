import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { CheckView, JudgeFinding, MemberSummary } from "@/src/shared/api/judgment";
import { stubApi } from "@/src/test-utils/fakeApi";
import { card, fiveValueAxes, MEMBER } from "./fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const T0 = "2026-11-26T00:00:00.000Z";

function judgedAxes() {
  const axes = fiveValueAxes();
  axes[1] = card("blocked", "unknown", {
    hypotheses: [{ id: "j1", axisKey: "blocked", statement: "막히면 혼자 오래 붙잡는 것 같다", situation: null, status: "active", origin: "judgment",
      polarity: "strength", judging: false, confidence: "unknown", saidDidConflict: false, supportCount: 0, contraCount: 0, saidCount: 0, didCount: 0, newestAt: null }],
  });
  return axes;
}

function finding(id: string, verdict: JudgeFinding["verdict"], sourceKind: JudgeFinding["sourceKind"], quote: string): JudgeFinding {
  const slack = sourceKind === "slack";
  return { id, hypothesisId: "j1", verdict, sourceKind, quote, reason: slack ? "먼저 알리겠다고 씀" : null,
    evidenceId: slack ? null : "e1", evidenceDay: slack ? null : T0, evidenceGrade: slack ? null : "G2", evidenceMode: slack ? null : "said",
    slackMessageId: slack ? "m1" : null, slackChannel: slack ? "dev" : null, slackPostedAt: slack ? T0 : null,
    slackPermalink: slack ? "https://acme.slack.com/archives/C1/p1" : null, candidateId: null, candidateState: null };
}

const CHECK: CheckView = {
  id: "c1", createdAt: T0, state: "done",
  scope: { evidenceIds: ["e1"], slackMessageIds: ["m1", "m2"], slackSince: T0, slackDays: 60 },
  notes: { rejected: { quote_not_in_source: 1 } },
  results: [{
    judgment: { id: "j1", axisKey: "blocked", axisLabel: "막혔을 때 행동", statement: "막히면 혼자 오래 붙잡는 것 같다", situation: null,
      confidence: "unknown", supportCount: 0, contraCount: 0, retired: false },
    outcome: "contradicted",
    findings: [finding("f1", "contradicts", "slack", "막히면 바로 물어볼게요"), finding("f2", "supports", "evidence", "반나절은 혼자 본다고 함")],
  }],
};

const base = {
  "GET /members/01M": () => MEMBER,
  "GET /members/01M/axes": () => ({ axes: judgedAxes() }),
  "GET /today": () => ({ signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] }),
};
const LIST = [{ id: "c1", createdAt: T0, state: "done", judgmentCount: 1, evidenceCount: 1, messageCount: 2 }];

describe("내 판단 (알기 탭)", () => {
  it("lists judgments with the last check result and links 내 판단 기록 to the record sheet", async () => {
    stubApi({ ...base, "GET /members/01M/judgment-checks": () => ({ latest: CHECK, checks: LIST }) });
    renderAt("/members/01M");
    const list = await screen.findByRole("list", { name: "내 판단" });
    const row = within(list).getByRole("link");
    await waitFor(() => expect(row).toHaveTextContent("막히면 혼자 오래 붙잡는 것 같다막혔을 때 행동 · 어긋남 1 · 뒷받침 1 · 11/26 점검"));
    expect(row).toHaveAttribute("href", "/members/01M?judgment=j1");
    expect(screen.getByRole("link", { name: "내 판단 기록" })).toHaveAttribute("href", "/members/01M?record=judgment");
  });

  it("runs 판단 점검 over all judgments with progress text", async () => {
    let runs: unknown[] = [];
    stubApi({ ...base, "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
      "POST /members/01M/judgment-checks": (b) => { runs = [...runs, b]; return CHECK; } });
    renderAt("/members/01M");
    const list = await screen.findByRole("list", { name: "내 판단" });
    expect(list).toHaveTextContent("점검 전");
    fireEvent.click(screen.getByRole("button", { name: "판단 점검" }));
    expect(screen.getByText("이름을 가리는 중…")).toBeInTheDocument();
    await waitFor(() => expect(runs).toEqual([{ hypothesisIds: [] }]));
  });

  it("opens the judgment panel (?judgment=): contradicting first, Slack quote → 근거 후보, past checks, 다시 점검", async () => {
    let posted = "";
    let rerun: unknown;
    const older: CheckView = { ...CHECK, id: "c0", createdAt: "2026-11-10T00:00:00.000Z", results: [{ ...CHECK.results[0], findings: [] }] };
    stubApi({
      ...base,
      "GET /members/01M/judgment-checks": () => ({ latest: CHECK, checks: [...LIST, { ...LIST[0], id: "c0", createdAt: older.createdAt }] }),
      "GET /members/01M/judgment-checks/c1": () => CHECK,
      "GET /members/01M/judgment-checks/c0": () => older,
      "POST /members/01M/judgment-checks/c1/findings/f1/candidate": () => { posted = "f1"; return { id: "cand" }; },
      "POST /members/01M/judgment-checks": (b) => { rerun = b; return CHECK; },
    });
    renderAt("/members/01M?judgment=j1");
    const panel = await screen.findByRole("dialog", { name: "내 판단" });
    expect(within(panel).getByText("막히면 혼자 오래 붙잡는 것 같다")).toBeInTheDocument();
    const against = await within(panel).findByRole("list", { name: "어긋남" });
    expect(against).toHaveTextContent("「막히면 바로 물어볼게요」슬랙 #dev · 11/26 · AI 설명: 먼저 알리겠다고 씀");
    const support = within(panel).getByRole("list", { name: "뒷받침" });
    expect(support).toHaveTextContent("「반나절은 혼자 본다고 함」승인된 근거 11/26 · 과거 사례(말)");
    expect(within(support).queryByRole("button")).toBeNull();
    expect(within(panel).getByText(/1개는 원문에 없거나 규칙에 맞지 않아 버렸어요/)).toBeInTheDocument();
    fireEvent.click(within(against).getByRole("button", { name: "근거 후보로 넣기" }));
    await waitFor(() => expect(posted).toBe("f1"));
    const past = within(panel).getByRole("list", { name: "지난 점검" });
    expect(within(past).getAllByRole("button").map((b) => b.textContent)).toEqual(["11/26 점검어긋남 1 · 뒷받침 1", "11/10 점검어긋남 0 · 뒷받침 0"]);
    fireEvent.click(within(past).getAllByRole("button")[1]);
    await waitFor(() => expect(within(panel).getByRole("list", { name: "어긋남" })).toHaveTextContent("근거 없음"));
    fireEvent.click(within(panel).getByRole("button", { name: "다시 점검" }));
    await waitFor(() => expect(rerun).toEqual({ hypothesisIds: ["j1"] }));
  });

  it("summary splits known / not certain / unknown and marks 내 판단, without scores", async () => {
    const sum: MemberSummary = {
      member: MEMBER, generatedAt: T0,
      axes: [
        { key: "intake", label: "일 받는 방식", sensitive: false, unknown: [], uncertain: [],
          known: [{ id: "h1", statement: "열린 일을 받으면 질문 목록부터 만든다", situation: null, origin: "evidence", polarity: "strength", judging: false, confidence: "medium", saidDidConflict: false,
            supportCount: 2, contraCount: 0, evidence: [{ id: "e1", observedAt: T0, sourceKind: "observation", mode: "did", grade: "G1", quote: "질문 목록부터 만들었다", stance: "support", polarity: "strength" }] }] },
        { key: "blocked", label: "막혔을 때 행동", sensitive: false, known: [], unknown: ["이 축은 내 판단만 있고 근거는 아직 없어요"],
          uncertain: [{ id: "j1", statement: "막히면 혼자 오래 붙잡는 것 같다", situation: null, origin: "judgment", polarity: "caution", judging: false, confidence: "unknown", saidDidConflict: false,
            supportCount: 0, contraCount: 0, evidence: [] },
          { id: "j2", statement: "마감 주에는 성실하다", situation: null, origin: "judgment", polarity: "strength", judging: true, confidence: "unknown",
            saidDidConflict: false, supportCount: 0, contraCount: 0, evidence: [] }] },
      ],
      states: [{ axisKey: "st_energy", label: "에너지", scaleLow: "지쳐 있음", scaleHigh: "넘침", checkId: "s1", level: 2, observedAt: T0, basisNote: "장애 당번 3일째", basisMode: "did" }],
    };
    stubApi({ "GET /members/01M/summary": () => sum });
    renderAt("/members/01M/summary");
    const known = await screen.findByRole("region", { name: "알려진 것" });
    expect(known).toHaveTextContent("열린 일을 받으면 질문 목록부터 만든다");
    expect(known).toHaveTextContent("「질문 목록부터 만들었다」");
    expect(screen.getByRole("region", { name: "확실하지 않은 것" })).toHaveTextContent("내 판단 · 근거 0건");
    // 주의할 점은 가설 meta 에 짧게, 강점은 표시 없음.
    expect(screen.getByRole("region", { name: "확실하지 않은 것" })).toHaveTextContent("주의할 점 · 확신: 모름");
    expect(known).not.toHaveTextContent("주의할 점");
    expect(known).not.toHaveTextContent("단정 문장");
    expect(screen.getByRole("region", { name: "확실하지 않은 것" })).toHaveTextContent("마감 주에는 성실하다단정 문장 — 근거 다시 확인");
    expect(screen.getByRole("region", { name: "모르는 것" })).toHaveTextContent("이 축은 내 판단만 있고 근거는 아직 없어요");
    expect(screen.getByRole("region", { name: "지금 상태" })).toHaveTextContent("에너지: 2");
    expect(screen.getByRole("heading", { level: 1, name: "지은 요약" })).toBeInTheDocument();
    expect(screen.getByText("지은 요약").closest("section")?.textContent).not.toMatch(/점수|순위|score|rank/i);
    const print = vi.spyOn(window, "print").mockImplementation(() => undefined);
    fireEvent.click(await screen.findByRole("button", { name: "인쇄" }));
    expect(print).toHaveBeenCalled();
  });

  it("summary says there is no state check when 지금 상태 is empty (빈 문구가 빠지던 것)", async () => {
    const empty: MemberSummary = { member: MEMBER, generatedAt: T0, axes: [], states: [] };
    stubApi({ "GET /members/01M/summary": () => empty });
    renderAt("/members/01M/summary");
    expect(await screen.findByRole("region", { name: "지금 상태" })).toHaveTextContent("상태 체크가 없어요.");
    expect(screen.getByRole("region", { name: "지금 상태" }).querySelector("ul")).toBeNull();
  });
});
