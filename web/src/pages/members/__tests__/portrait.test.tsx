import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Basis } from "@/src/shared/api/basis";
import type { Portrait, PortraitItem, PortraitSummary } from "@/src/shared/api/portrait";
import type { Scenario } from "@/src/shared/api/scenarios";
import { stubApi } from "@/src/test-utils/fakeApi";
import { card, emptyPortrait, fiveValueAxes, MEMBER, portraitRoutes } from "./fixtures";

const T0 = "2026-11-26T00:00:00.000Z";
const TODAY = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] };
const cite = { evidenceId: "e-intake", sourceKind: "observation" as const, observedAt: "2026-11-12T00:00:00.000Z" };

function item(over: Partial<PortraitItem>): PortraitItem {
  return { id: "i1", axisKey: "intake", axisLabel: "일 받는 방식", text: "", origin: "ai", editedAt: null, confidence: "medium", evidenceCount: 3, evidence: [cite], basis: null, ...over };
}

/** n개 근거의 '왜' 줄(서버 store.Basis 모양) — 날짜는 12/3 부터 하루씩 거꾸로. */
function basis(why: string, n: number): Basis {
  const days = Array.from({ length: n }, (_, i) => `2026-12-${String(3 - i).padStart(2, "0")}`);
  return {
    why, count: n, days, weak: n <= 2, confidence: n <= 2 ? "low" : n >= 5 ? "high" : "medium",
    posts: days.map((d, i) => ({ evidenceId: `${why}-${i}`, sourceKind: "slack" as const, at: `${d}T01:00:00Z`, place: "dev", text: `${why} 원문 ${i + 1} <@사람 아님>`, permalink: i === 0 ? `https://slack.test/${i}` : null })),
  };
}

const LABEL = item({ id: "l1", text: "열린 범위는 혼자 먼저 정리" });
const CONFLICT_LABEL = item({ id: "l2", axisKey: "blocked", axisLabel: "막혔을 때 행동", text: "막히면 반나절 붙잡음", confidence: "conflict" });

function drafted(): Portrait {
  return {
    ...emptyPortrait(),
    line: { text: "질문을 모아 온다", origin: "ai", editedAt: null },
    labels: [LABEL, CONFLICT_LABEL],
    works: [item({ id: "w1", text: "범위를 먼저 글로 주기" })],
    avoid: [item({ id: "a1", axisKey: "blocked", axisLabel: "막혔을 때 행동", text: "회의 중 바로 답 요구", origin: "lead", confidence: "conflict" })],
    feedback: { where: "private", how: "question", medium: "written", note: "글로 먼저 주면 정리해서 답한다", origin: "ai", editedAt: null, evidence: [cite], basis: {} },
    push: { title: "설계 문서부터 맡기기", body: "설계 문서를 먼저 쓰고 리뷰받게", origin: "ai", editedAt: null, evidence: [cite] },
    draftedAt: T0, draftSource: "ai",
  };
}

const SUMMARY: PortraitSummary = { memberId: "01M", line: "질문을 모아 온다", labels: [LABEL, CONFLICT_LABEL] };

function detail(over: Record<string, (b: unknown) => unknown> = {}) {
  return {
    ...portraitRoutes(),
    "GET /members/01M": () => MEMBER,
    "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
    "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
    "GET /today": () => TODAY,
    ...over,
  };
}

const region = () => screen.findByRole("region", { name: "이 사람을 대하는 법" });

describe("이 사람을 대하는 법(성향 표현)", () => {
  it("shows works | avoid, the three feedback pairs, the push and where each came from", async () => {
    stubApi(detail({ "GET /members/01M/portrait": () => drafted() }));
    renderApp("/members/01M");
    const sec = await region();
    expect(await within(sec).findByText("범위를 먼저 글로 주기")).toBeInTheDocument();
    expect(within(sec).getByText("회의 중 바로 답 요구")).toBeInTheDocument();
    expect(within(sec).getByText("1:1")).toHaveAttribute("aria-current", "true");
    expect(within(sec).getByText("질문형")).toHaveAttribute("aria-current", "true");
    expect(within(sec).getByText("글")).toHaveAttribute("aria-current", "true");
    expect(within(sec).getByText("공개")).not.toHaveAttribute("aria-current");
    expect(within(sec).getByText("설계 문서부터 맡기기")).toBeInTheDocument();
    // 내가 고친 것은 '고침'. 옛 '출처 날짜 · 출처 날짜' 글자 칩은 없다(판단마다 '왜' 줄로).
    expect(sec).not.toHaveTextContent(/관찰 11\/12/);
    expect(within(sec).getByText(/고침/)).toBeInTheDocument();
    expect(sec).toHaveTextContent("11/26 초안");
    // 팀장이 쓰지 않은 부분이 있으면 'AI 초안 · 근거 N개'
    expect(sec).toHaveTextContent("AI 초안 · 근거 3개 · 11/26 초안");
  });

  it("예시 팀(demo)은 AI 가 꺼져 있으니 심어 둔 초안을 '예시 초안'이라 부른다 (Y6 ④)", async () => {
    stubApi(detail({
      "GET /members/01M/portrait": () => drafted(),
      "GET /status": () => ({ claude: { ready: false, installed: false, code: "demo_mode" }, message: "예시 팀에서는 AI 를 쓰지 않아요.", demo: true, appVersion: "t", dataDir: "/d" }),
    }));
    renderApp("/members/01M");
    const sec = await region();
    await waitFor(() => expect(sec).toHaveTextContent("예시 초안 · 근거 3개 · 11/26 초안"));
    expect(sec).not.toHaveTextContent("AI 초안");
  });

  it("empty: 아직 정리 전이에요 + 초안 만들기 → draft, with the fallback notice", async () => {
    let sent: unknown;
    stubApi(detail({
      "POST /members/01M/portrait/draft": (b) => { sent = b; return { portrait: drafted(), source: "rules", fallback: "ai_unavailable", evidenceCount: 3, dropped: 1 }; },
    }));
    renderApp("/members/01M");
    const sec = await region();
    expect(await within(sec).findByText("아직 정리 전이에요")).toBeInTheDocument();
    fireEvent.click(within(sec).getByRole("button", { name: "초안 만들기" }));
    await waitFor(() => expect(sent).toEqual({ ai: true }));
    expect(await within(sec).findByText("범위를 먼저 글로 주기")).toBeInTheDocument();
    expect(within(sec).getByText(/AI 를 쓸 수 없어 가설로만 만들었어요/)).toHaveTextContent("근거가 없는 1개는 뺐어요.");
  });

  it("with no usable evidence says to leave evidence first, and has no draft button", async () => {
    stubApi(detail({ "GET /members/01M/portrait": () => emptyPortrait("01M", 0) }));
    renderApp("/members/01M");
    const sec = await region();
    expect(await within(sec).findByText("아직 근거가 없어요. 슬랙 글을 가져오면 그걸로 초안을 만들어요.")).toBeInTheDocument();
    expect(within(sec).queryByRole("button", { name: "초안 만들기" })).toBeNull();
  });

  it("근거가 바뀌어 서버가 다시 만드는 중이면 그 한 줄을 보이고, 빈 초안의 [초안 만들기]는 숨긴다", async () => {
    stubApi(detail({ "GET /members/01M/portrait": () => ({ ...emptyPortrait("01M", 4), autoEvidence: 4, redrafting: true }) }));
    renderApp("/members/01M");
    const sec = await region();
    expect(await within(sec).findByText("근거가 바뀌어 다시 만들고 있어요")).toBeInTheDocument();
    expect(within(sec).queryByRole("button", { name: "초안 만들기" })).toBeNull();
  });

  it("자동 반영 근거는 '자동 반영'으로 보이고, [틀림 · 빼기] → [빼기]는 근거를 빼고 성향을 다시 읽는다", async () => {
    const auto = card("intake", "medium");
    auto.evidence = auto.evidence.map((e) => ({ ...e, sourceKind: "slack" as const, autoAt: T0 }));
    let patched: unknown;
    let portraitReads = 0;
    stubApi(detail({
      "GET /members/01M/axes": () => ({ axes: [auto, ...fiveValueAxes().slice(1)] }),
      "GET /members/01M/portrait": () => { portraitReads++; return drafted(); },
      "PATCH /members/01M/evidence/e-intake": (b) => { patched = b; return { ...auto.evidence[0], excludedAt: T0 }; },
    }));
    renderApp("/members/01M?axis=intake");
    const panel = await screen.findByRole("dialog");
    expect(within(panel).getByText(/자동 반영/)).toBeInTheDocument();
    fireEvent.click(within(panel).getByRole("button", { name: "틀림 · 빼기" }));
    const before = portraitReads;
    fireEvent.click(within(panel).getByRole("button", { name: "빼기" }));
    await waitFor(() => expect(patched).toEqual({ excluded: true }));
    await waitFor(() => expect(portraitReads).toBeGreaterThan(before));
  });

  it("고치기 edits everything in place and saves the whole shape", async () => {
    let sent: { line: string; works: { id: string; text: string }[]; feedback: { where: string } } | undefined;
    stubApi(detail({
      "GET /members/01M/portrait": () => drafted(),
      "PUT /members/01M/portrait": (b) => { sent = b as typeof sent; return drafted(); },
    }));
    renderApp("/members/01M");
    const sec = await region();
    fireEvent.click(await within(sec).findByRole("button", { name: "고치기" }));
    fireEvent.change(within(sec).getByLabelText("행동 문장"), { target: { value: "질문을 모아 와서 한 번에 묻는다" } });
    fireEvent.change(within(sec).getByDisplayValue("범위를 먼저 글로 주기"), { target: { value: "범위를 글로 먼저" } });
    fireEvent.click(within(sec).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent?.line).toBe("질문을 모아 와서 한 번에 묻는다"));
    expect(sent?.works).toEqual([{ id: "w1", axisKey: "intake", text: "범위를 글로 먼저" }]);
    expect(sent?.feedback.where).toBe("private");
    expect(await screen.findByText("저장했어요")).toBeInTheDocument();
  });
});

describe("판단마다 '왜' 줄과 더 지켜볼 것", () => {
  function withWhy(): Portrait {
    const p = drafted();
    return {
      ...p,
      traits: [
        { axisKey: "intake", axisLabel: "일 받는 방식", text: "범위가 열린 일은 먼저 글로 정리해 온다", basis: basis("범위를 글로 먼저 정리한 일", 3) },
        { axisKey: "blocked", axisLabel: "막혔을 때 행동", text: "막히면 혼자 오래 붙잡는다", basis: basis("혼자 붙잡은 일", 1) },
      ],
      works: [
        item({ id: "w1", text: "판단이 필요한 작업은 진행 전에 물어볼 자리 열어 주기", basis: basis("진행 전 확인을 먼저 요청한 일", 3) }),
        item({ id: "w2", text: "한 번 본 것으로 만든 줄", basis: basis("한 번 본 일", 1) }),
      ],
      avoid: [item({ id: "a1", axisKey: "blocked", axisLabel: "막혔을 때 행동", text: "회의 중 바로 답 요구", origin: "lead", basis: basis("", 0) })],
      feedback: { ...p.feedback, basis: { where: basis("1:1로 물어 온 일", 4), how: basis("질문으로 받은 일", 2), medium: basis("글로 답한 일", 3) } },
      push: { ...p.push, basis: basis("설계 검토를 먼저 맡겠다고 한 일", 3) },
    };
  }

  it("puts '왜: <행동> N번 (날짜)' under each judgment; pressing it opens only that judgment's originals", async () => {
    stubApi(detail({ "GET /members/01M/portrait": () => withWhy() }));
    renderApp("/members/01M");
    const sec = await region();
    const why = await within(sec).findByRole("button", { name: "왜: 진행 전 확인을 먼저 요청한 일 3번 (12/3·12/2·12/1) ▸ 원문 3개" });
    expect(within(sec).queryByRole("list", { name: /의 원문$/ })).toBeNull();
    fireEvent.click(why);
    const originals = within(sec).getByRole("list", { name: "‘판단이 필요한 작업은 진행 전에 물어볼 자리 열어 주기’의 원문" });
    expect(within(originals).getAllByRole("listitem")).toHaveLength(3);
    expect(within(originals).getByRole("link")).toHaveAttribute("href", "https://slack.test/0");
    expect(originals).toHaveTextContent("#dev");
    // 팀장이 쓴 줄은 근거가 없어도 본문에 두고, '왜' 줄은 그리지 않는다.
    expect(within(sec).getByText("회의 중 바로 답 요구")).toBeInTheDocument();
    // 칩마다 '왜' 줄: 근거 넉넉한 1:1·글만 켜고, 근거 2개뿐인 질문형은 끈다.
    expect(within(sec).getByText("1:1")).toHaveAttribute("aria-current", "true");
    expect(within(sec).getByText("질문형")).not.toHaveAttribute("aria-current");
    expect(within(sec).getByRole("button", { name: /^왜: 1:1로 물어 온 일 4번 \(12\/3·12\/2·12\/1 외 1일\)/ })).toBeInTheDocument();
    expect(within(sec).queryByRole("button", { name: /^왜: 질문으로 받은 일/ })).toBeNull();
    // 밀어줄 방향도 같은 '왜' 줄과 원문.
    const push = within(sec).getByRole("button", { name: "왜: 설계 검토를 먼저 맡겠다고 한 일 3번 (12/3·12/2·12/1) ▸ 원문 3개" });
    fireEvent.click(push);
    expect(within(sec).getByRole("list", { name: "‘설계 문서부터 맡기기’의 원문" })).toBeInTheDocument();
  });

  it("folds a weak push into '더 지켜볼 것' too", async () => {
    const p = withWhy();
    stubApi(detail({ "GET /members/01M/portrait": () => ({ ...p, push: { ...p.push, basis: basis("한 번 맡겠다고 한 일", 1) } }) }));
    renderApp("/members/01M");
    const sec = await region();
    await within(sec).findByText("판단이 필요한 작업은 진행 전에 물어볼 자리 열어 주기");
    expect(within(sec).queryByText("설계 문서부터 맡기기")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "더 지켜볼 대하는 법·성향 (근거 부족 4개) ▸" }));
    const watch = screen.getByRole("region", { name: "더 지켜볼 대하는 법·성향" });
    expect(watch).toHaveTextContent("밀어줄 방향");
    expect(watch).toHaveTextContent("설계 문서부터 맡기기");
  });

  it("leaves weak judgments out of the body and folds them in '더 지켜볼 것 (근거 부족 N개) ▸' at the bottom", async () => {
    stubApi(detail({ "GET /members/01M/portrait": () => withWhy() }));
    renderApp("/members/01M");
    const sec = await region();
    await within(sec).findByText("판단이 필요한 작업은 진행 전에 물어볼 자리 열어 주기");
    expect(screen.queryByText("한 번 본 것으로 만든 줄")).toBeNull();
    // 6축 요약: 넉넉하면 문장 + '왜', 약하면 '근거가 아직 적어요'.
    const intake = document.getElementById("ax-intake")!;
    expect(intake).toHaveTextContent("범위가 열린 일은 먼저 글로 정리해 온다");
    expect(within(intake).getByRole("button", { name: /^왜: 범위를 글로 먼저 정리한 일 3번/ })).toBeInTheDocument();
    // 머리의 확신도 같은 수로: 3번·사흘 = 중간, 약한 요약 = 낮음, 요약 없는 축 = 모름.
    expect(intake.querySelector("header")).toHaveTextContent("중간");
    expect(document.getElementById("ax-channel")!.querySelector("header")).toHaveTextContent("모름");
    const blocked = document.getElementById("ax-blocked")!;
    expect(blocked.querySelector("header")).toHaveTextContent("낮음");
    expect(blocked).toHaveTextContent("근거가 아직 적어요(더 지켜볼 것)");
    expect(blocked).not.toHaveTextContent("막히면 혼자 오래 붙잡는다");
    const fold = screen.getByRole("button", { name: "더 지켜볼 대하는 법·성향 (근거 부족 3개) ▸" });
    expect(fold).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(fold);
    const watch = screen.getByRole("region", { name: "더 지켜볼 대하는 법·성향" });
    expect(watch).toHaveTextContent("막히면 혼자 오래 붙잡는다");
    expect(watch).toHaveTextContent("한 번 본 것으로 만든 줄");
    expect(watch).toHaveTextContent("질문형");
    expect(within(watch).getByRole("button", { name: "왜: 한 번 본 일 1번 (12/3) ▸ 원문 1개" })).toBeInTheDocument();
  });
});

describe("칩 + 행동 문장", () => {
  it("shows chips under the member name; a chip moves to its trait card and outlines it", async () => {
    stubApi(detail({ "GET /portraits": () => ({ portraits: [SUMMARY] }) }));
    renderApp("/members/01M");
    const chip = await screen.findByRole("button", { name: /열린 범위는 혼자 먼저 정리/ });
    expect(chip).toHaveAttribute("title", "일 받는 방식 · 확신 중간 · 근거 3건");
    expect(screen.getByText("질문을 모아 온다")).toBeInTheDocument();
    await screen.findByRole("list", { name: "성향" });
    fireEvent.click(chip);
    expect(document.getElementById("ax-intake")).toHaveAttribute("data-hl");
  });

  it("puts the chips and line on the 1:1 list rows as text (no buttons inside a row link)", async () => {
    const row = { memberId: MEMBER.id, memberName: MEMBER.displayName, lastMeetingAt: null, daysSince: null, cadenceDays: 14, late: false, nextMeetingAt: null, flow: ["now", "", "", ""], openPromises: 0, signals: 0 };
    const week = { today: "2026-12-03", care: [], oneOnOnes: [], tracked: [], mine: [], overdue: 0, confirm: [], team: [row], heat: { days: [], rows: [] } };
    stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /portraits": () => ({ portraits: [SUMMARY] }), "GET /today": () => TODAY, "GET /week": () => week });
    renderApp("/oos");
    const list = await screen.findByRole("list", { name: "그 뒤 · 날짜 안 정함" });
    expect(await within(list).findByText("열린 범위는 혼자 먼저 정리")).toBeInTheDocument();
    expect(within(list).getByText("질문을 모아 온다")).toBeInTheDocument();
    expect(within(list).queryByRole("button", { name: /열린 범위/ })).toBeNull();
  });
});

describe("성향 6축 카드", () => {
  it("고치기 sets a new sentence on the same evidence and retires the old one as reworded", async () => {
    const calls: [string, unknown][] = [];
    stubApi(detail({
      "POST /members/01M/hypotheses": (b) => { calls.push(["post", b]); return { id: "h-new" }; },
      "PATCH /members/01M/hypotheses/h-intake": (b) => { calls.push(["patch", b]); return {}; },
    }));
    renderApp("/members/01M");
    const cardEl = within(await screen.findByRole("list", { name: "성향" })).getAllByRole("listitem")[0];
    fireEvent.click(within(cardEl).getByRole("button", { name: "고치기" }));
    fireEvent.change(within(cardEl).getByDisplayValue("일 받는 방식 가설"), { target: { value: "새 일은 질문을 모아 온다" } });
    fireEvent.click(within(cardEl).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(calls).toEqual([
      ["post", { axisKey: "intake", statement: "새 일은 질문을 모아 온다", polarity: "strength", evidenceIds: ["e-intake"] }],
      ["patch", { retired: true, reason: "문장을 고침" }],
    ]));
  });

  it("아니에요 needs a reason before it retires", async () => {
    let sent: unknown;
    stubApi(detail({ "PATCH /members/01M/hypotheses/h-intake": (b) => { sent = b; return {}; } }));
    renderApp("/members/01M");
    const cardEl = within(await screen.findByRole("list", { name: "성향" })).getAllByRole("listitem")[0];
    fireEvent.click(within(cardEl).getByRole("button", { name: "아니에요" }));
    const submit = within(cardEl).getByRole("button", { name: "아니에요" });
    expect(submit).toBeDisabled();
    fireEvent.change(within(cardEl).getByLabelText(/이유/), { target: { value: "역할이 바뀜" } });
    fireEvent.click(submit);
    await waitFor(() => expect(sent).toEqual({ retired: true, reason: "역할이 바뀜" }));
  });

  it("a low or unknown trait offers a bank question and puts it in the next 1:1 prep", async () => {
    const q: Scenario = { id: "sc1", kind: "A_pref", axisKey: "feedback", axisLabel: "피드백 수용", text: "피드백은 어떻게 받는 게 편해요?", targetsSituation: null, source: "bank", memberId: null, enabled: true, createdAt: T0 };
    let added: unknown;
    stubApi(detail({
      "GET /members/01M/axes": () => ({ axes: [card("intake", "high"), card("feedback", "low")] }),
      "GET /scenarios": () => ({ scenarios: [q] }),
      "POST /members/01M/prep/items": (b) => { added = b; return { prep: { meetingId: "m1", scheduledAt: null, createdAt: T0, questions: [{ scenarioId: "sc1" }], observations: [] }, context: {} }; },
    }));
    renderApp("/members/01M");
    const cards = within(await screen.findByRole("list", { name: "성향" })).getAllByRole("listitem");
    expect(within(cards[0]).queryByText(/다음 1:1 에서 묻기/)).toBeNull();
    expect(await within(cards[1]).findByText("피드백은 어떻게 받는 게 편해요?")).toBeInTheDocument();
    fireEvent.click(within(cards[1]).getByRole("button", { name: "1:1 준비에 넣기" }));
    await waitFor(() => expect(added).toEqual({ scenarioId: "sc1" }));
    expect(await within(cards[1]).findByText("다음 1:1 준비에 들어감")).toBeInTheDocument();
  });
});

describe("근거가 없을 때 다음 행동 하나 (감사 r6 X7①)", () => {
  function Where() {
    const { pathname, search } = useLocation();
    return <output data-testid="where">{pathname + search}</output>;
  }
  const slack = (enabled: boolean) => ({ settings: { enabled, intervalHours: 24, days: 7, dailyCap: 100, ackAt: null }, collector: null, todayCalls: 0, targets: [], lastRun: [] });
  const open = (slackOn: boolean, slackName: string | null) => {
    stubApi(detail({
      "GET /members/01M": () => ({ ...MEMBER, displayName: "Dana Fake", slackName }),
      "GET /members/01M/portrait": () => emptyPortrait("01M", 0),
      "GET /slack": () => slack(slackOn),
    }));
    renderApp("/members/01M", { extra: <Where /> });
    return region();
  };
  const NO_EVIDENCE = "아직 근거가 없어요. 슬랙 글을 가져오면 그걸로 초안을 만들어요.";

  it("Slack off → [슬랙 연결] goes to Connections › Slack import", async () => {
    const sec = await open(false, null);
    await within(sec).findByText(NO_EVIDENCE);
    fireEvent.click(await within(sec).findByRole("link", { name: "슬랙 연결" }));
    expect(within(sec).queryByRole("link", { name: "슬랙 ID 넣기" })).toBeNull();
    await waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent(/^\/settings\/slack$/));
  });

  it("Slack on but no Slack ID → [슬랙 ID 넣기] opens Edit details with the Slack field open", async () => {
    const sec = await open(true, null);
    const link = await within(sec).findByRole("link", { name: "슬랙 ID 넣기" });
    expect(within(sec).queryByRole("link", { name: "슬랙 연결" })).toBeNull();
    fireEvent.click(link);
    await waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent(/^\/members\/01M\?edit=slack$/));
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    expect(within(panel).getByLabelText(/슬랙 사용자 ID/)).toBeInTheDocument();
  });

  it("Slack on and a Slack ID is set → nothing to do but wait: no button", async () => {
    const sec = await open(true, "U0DANA0001");
    await within(sec).findByText(NO_EVIDENCE);
    await waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/members/01M"));
    expect(within(sec).queryByRole("link", { name: "슬랙 연결" })).toBeNull();
    expect(within(sec).queryByRole("link", { name: "슬랙 ID 넣기" })).toBeNull();
  });
});
