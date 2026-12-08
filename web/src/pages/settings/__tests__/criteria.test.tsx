import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { titleFor } from "@/src/app/titles";
import { stubApi } from "@/src/test-utils/fakeApi";
import { MEMBER } from "../../members/__tests__/fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <span data-testid="where">{pathname + search}</span>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const rule = (ruleKey: string, params: object, enabled = true) => ({ ruleKey, memberId: null, memberName: null, enabled, params, reason: null, updatedAt: null });
const SIGNALS = {
  preset: "normal",
  base: [
    rule("stress_new", { window: 14, count: 1 }), rule("state_drop", { step: 2, max_gap_days: 30 }), rule("state_low_streak", { n: 2 }),
    rule("state_stale", { days: 21 }), rule("no_meeting", { factor: 1.5 }), rule("delay_streak", { count: 2 }), rule("conflict_rise", { window: 14, count: 2 }),
  ],
  overrides: [{ ruleKey: "state_low_streak", memberId: "02M", memberName: "민수", enabled: true, params: { n: 3 }, reason: "원래 기복이 큼, 본인 말", updatedAt: null }],
  stateLink: { enabled: true, sigmaFactor: 1.3 },
};
const WEIGHTS = {
  defaultGradeWeights: { G1: 1, G2: 0.8, G3: 0.7, G4: 0.5, G5: 0.3 },
  rows: [{ axisKey: "feedback", memberId: "02M", memberName: "민수", importance: 2, gradeWeights: null, updatedAt: "2026-11-20T00:00:00.000Z" }],
  stateRecencyDays: 21,
};
const MEMBERS = [MEMBER, { ...MEMBER, id: "02M", displayName: "민수" }];
const base = {
  "GET /settings/signals": () => SIGNALS,
  "GET /settings/weights": () => WEIGHTS,
  "GET /members": () => ({ members: MEMBERS }),
  "GET /settings/reflect": () => ({ hypothesisDays: 90 }),
};

afterEach(() => { vi.unstubAllGlobals(); });

async function ready() {
  await screen.findByRole("list", { name: "신호 규칙" });
  await screen.findByRole("list", { name: "성향 중요도" });
}

describe("settings › 판단 기준", () => {
  it("is one screen of sections — 신호 · 팀원별 덮어쓰기 · 근거 무게 · 성향 중요도 · 상태 체크 최근성 · 가설 다시 보기 · 배분 연결 — and never says 축", async () => {
    stubApi(base);
    renderAt("/settings/criteria");
    await ready();
    expect(titleFor("/settings/criteria")).toBe("판단 기준");
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent))
      .toEqual(["신호", "팀원별 덮어쓰기", "근거 무게", "성향 중요도", "상태 체크 최근성", "가설 다시 보기", "배분 연결", "신호 미리 보기"]);
    expect(screen.getAllByRole("link", { name: "연결" }).map((a) => a.getAttribute("href"))).toContain("/settings"); // 뒤로(연결 허브)
    expect(screen.getByRole("button", { name: "신호를 기본값으로" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "근거 무게를 기본값으로" })).toBeInTheDocument();
    expect(screen.getByLabelText("이보다 오래되면 오늘에 보여요")).toHaveValue(21);
    const rules = within(screen.getByRole("list", { name: "신호 규칙" })).getAllByRole("listitem");
    expect(rules[0]).toHaveTextContent("스트레스 드러남 근거 새로 생김14일 안에 1번 보면");
    expect(rules[1]).toHaveTextContent("체크 사이 2단계 이상 나빠지면");
    expect(screen.getByRole("list", { name: "근거 무게" })).toHaveTextContent("행동 관찰무게 1");
    expect(screen.getByRole("list", { name: "팀원별 덮어쓰기 목록" })).toHaveTextContent("민수 · 상태 나쁨 지속3번 연속 · 사유: 「원래 기복이 큼, 본인 말」");
    expect(screen.getByRole("list", { name: "팀원별 덮어쓰기 목록" })).toHaveTextContent("민수 · 피드백 수용 중요도중요도 2");
    expect(screen.getByRole("main").textContent).not.toMatch(/축/);
  });

  it("applies a preset from a sheet with an optional reason (?edit=preset:…)", async () => {
    let sent: unknown;
    stubApi({ ...base, "POST /settings/signals/preset": (b) => { sent = b; return { ...SIGNALS, preset: "sensitive" }; } });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByRole("checkbox", { name: "민감" }));
    expect(screen.getByTestId("where").textContent).toBe("/settings/criteria?edit=preset:sensitive");
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("사유(선택)"), { target: { value: "알림이 너무 드묾" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "바꾸기" }));
    await waitFor(() => expect(sent).toEqual({ preset: "sensitive", reason: "알림이 너무 드묾" }));
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe("/settings/criteria"));
  });

  it("switches a rule on/off right away, and edits thresholds with a reason in its sheet", async () => {
    const sent: { path: string; body: unknown }[] = [];
    stubApi({ ...base, "PUT /settings/signals/rules/state_drop": (b) => { sent.push({ path: "state_drop", body: b }); return SIGNALS; },
      "PUT /settings/signals/rules/state_low_streak": (b) => { sent.push({ path: "state_low_streak", body: b }); return SIGNALS; } });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByLabelText("상태 급변"));
    await waitFor(() => expect(sent).toEqual([{ path: "state_drop", body: { enabled: false, params: { step: 2, max_gap_days: 30 }, reason: "" } }]));
    fireEvent.click(screen.getByRole("button", { name: /^상태 나쁨 지속/ }));
    expect(screen.getByTestId("where").textContent).toBe("/settings/criteria?edit=rule:state_low_streak");
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/몇 번 연속 나쁘면/), { target: { value: "3" } });
    fireEvent.change(within(dialog).getByLabelText("사유(선택)"), { target: { value: "너무 잦음" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent[1]).toEqual({ path: "state_low_streak", body: { enabled: true, params: { n: 3 }, reason: "너무 잦음" } }));
  });

  it("puts 신호를 기본값으로 behind a confirm", async () => {
    let sent: unknown;
    stubApi({ ...base, "POST /settings/signals/preset": (b) => { sent = b; return SIGNALS; } });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "신호를 기본값으로" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(sent).toBeUndefined();
    fireEvent.click(within(dialog).getByRole("button", { name: "기본값으로" }));
    await waitFor(() => expect(sent).toEqual({ preset: "normal", reason: "기본값으로" }));
  });

  it("adds a per-member override (reason required) and removes one after confirming", async () => {
    const calls: { key: string; body?: unknown }[] = [];
    stubApi({
      ...base,
      "PUT /settings/signals/rules/state_low_streak": (b) => { calls.push({ key: "put", body: b }); return SIGNALS; },
      "DELETE /settings/signals/rules/state_low_streak?member=02M": () => { calls.push({ key: "delete" }); return undefined; },
    });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "덮어쓰기 추가" }));
    expect(screen.getByTestId("where").textContent).toBe("/settings/criteria?edit=override");
    const dialog = await screen.findByRole("dialog");
    const save = within(dialog).getByRole("button", { name: "덮어쓰기 저장" });
    expect(save).toBeDisabled();
    fireEvent.click(within(dialog).getByRole("combobox", { name: "팀원" }));
    fireEvent.click(await screen.findByRole("option", { name: "민수" }));
    fireEvent.change(within(dialog).getByLabelText(/몇 번 연속 나쁘면/), { target: { value: "3" } });
    fireEvent.change(within(dialog).getByLabelText(/사유/), { target: { value: "원래 기복이 큼" } });
    fireEvent.click(save);
    await waitFor(() => expect(calls).toEqual([{ key: "put", body: { memberId: "02M", enabled: true, params: { n: 3 }, reason: "원래 기복이 큼" } }]));
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe("/settings/criteria"));
    fireEvent.click(screen.getByRole("button", { name: "민수 상태 나쁨 지속 더 보기" }));
    fireEvent.click(screen.getAllByRole("menuitem", { name: "지우기" })[0]);
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "지우기" }));
    await waitFor(() => expect(calls[1]).toEqual({ key: "delete" }));
  });

  it("edits a 성향's 중요도 and 근거 무게 in one sheet with a required reason", async () => {
    let sent: unknown;
    stubApi({ ...base, "PUT /settings/weights/intake": (b) => { sent = b; return WEIGHTS; } });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByRole("button", { name: /^일 받는 방식/ }));
    expect(screen.getByTestId("where").textContent).toBe("/settings/criteria?edit=axis:intake");
    const dialog = await screen.findByRole("dialog");
    const save = within(dialog).getByRole("button", { name: "저장" });
    expect(save).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText("성향 중요도"), { target: { value: "2" } });
    fireEvent.change(within(dialog).getByLabelText("선호(말) 무게"), { target: { value: "0.7" } });
    fireEvent.change(within(dialog).getByLabelText(/사유/), { target: { value: "선호가 잘 맞음" } });
    fireEvent.click(save);
    await waitFor(() => expect(sent).toEqual({ importance: 2, gradeWeights: { G1: 1, G2: 0.8, G3: 0.7, G4: 0.7, G5: 0.3 }, reason: "선호가 잘 맞음" }));
  });

  it("resets 근거 무게 after confirming, and saves 상태 체크 최근성 with a reason", async () => {
    const calls: string[] = [];
    let recency: unknown;
    stubApi({
      ...base,
      "POST /settings/weights/reset": () => { calls.push("reset"); return WEIGHTS; },
      "PUT /settings/weights/state-recency": (b) => { recency = b; return { ...WEIGHTS, stateRecencyDays: 30 }; },
    });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "근거 무게를 기본값으로" }));
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "기본값으로" }));
    await waitFor(() => expect(calls).toEqual(["reset"]));
    const form = screen.getByRole("form", { name: "상태 체크 최근성" });
    const save = within(form).getByRole("button", { name: "저장" });
    expect(save).toBeDisabled();
    fireEvent.change(within(form).getByLabelText("이보다 오래되면 오늘에 보여요"), { target: { value: "30" } });
    fireEvent.change(within(form).getByLabelText(/사유/), { target: { value: "한 달에 한 번이면 충분" } });
    fireEvent.click(save);
    await waitFor(() => expect(recency).toEqual({ days: 30, reason: "한 달에 한 번이면 충분" }));
  });

  it("saves 가설 다시 보기(내 관리 돌아보기 기준) with a reason", async () => {
    let sent: unknown;
    stubApi({ ...base, "PUT /settings/reflect": (b) => { sent = b; return { hypothesisDays: 60 }; } });
    renderAt("/settings/criteria");
    await ready();
    const form = await screen.findByRole("form", { name: "가설 다시 보기" });
    const field = within(form).getByLabelText("마지막 뒷받침 근거가 이보다 오래되면");
    expect(field).toHaveValue(90);
    const save = within(form).getByRole("button", { name: "저장" });
    fireEvent.change(field, { target: { value: "60" } });
    expect(save).toBeDisabled();
    fireEvent.change(within(form).getByLabelText(/사유/), { target: { value: "두 달마다 보기" } });
    fireEvent.click(save);
    await waitFor(() => expect(sent).toEqual({ hypothesisDays: 60, reason: "두 달마다 보기" }));
  });

  it("links 배분 연결: the switch saves right away, the row opens the factor sheet", async () => {
    const sent: unknown[] = [];
    stubApi({ ...base, "PUT /settings/signals/state-link": (b) => { sent.push(b); return undefined; } });
    renderAt("/settings/criteria");
    await ready();
    expect(screen.getByText("넓히는 정도 ×1.3")).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("상태가 나쁘면 범위 넓히기"));
    await waitFor(() => expect(sent).toEqual([{ enabled: false, sigmaFactor: 1.3, reason: "" }]));
    fireEvent.click(screen.getByRole("button", { name: /^상태가 나쁘면 범위 넓히기/ }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/넓히는 정도/), { target: { value: "2" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent[1]).toEqual({ enabled: true, sigmaFactor: 2, reason: "" }));
  });

  it("previews the signals a member would get with the current settings (nothing saved)", async () => {
    stubApi({ ...base, "GET /settings/signals/preview?member=02M": () => ({ signals: [{ Rule: "state_low_streak", MemberID: "02M", Title: "상태 나쁨이 이어져요", Basis: ["최근 2번 나쁨"], NextStep: "" }] }) });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByRole("combobox", { name: "미리 볼 팀원" }));
    fireEvent.click(await screen.findByRole("option", { name: "민수" }));
    expect(await screen.findByText("상태 나쁨이 이어져요")).toBeInTheDocument();
  });

  it("still opens from the old addresses", async () => {
    stubApi(base);
    renderAt("/settings/signals");
    await ready();
    expect(screen.getByTestId("where").textContent).toBe("/settings/criteria");
  });
});

describe("settings › 판단 기준 — 슬랙 요즘 변화 규칙", () => {
  const DRIFT = {
    ...SIGNALS,
    base: [
      ...SIGNALS.base,
      rule("tone_shorter", { percent: 40 }), rule("tone_plainer", { percent: 50 }), rule("posts_drop", { percent: 50 }),
      rule("reply_slower", { factor: 2 }), rule("late_night", {}), rule("weekend", {}, false),
    ],
  };
  const withDrift = { ...base, "GET /settings/signals": () => DRIFT };

  it("lists the six new rules with their summaries — fixed ones say 고정 기준", async () => {
    stubApi(withDrift);
    renderAt("/settings/criteria");
    await ready();
    const rules = within(screen.getByRole("list", { name: "신호 규칙" })).getAllByRole("listitem").slice(7);
    expect(rules.map((r) => r.textContent)).toEqual([
      "글이 짧아짐글이 평소보다 40% 이상 짧아지면",
      "느낌표·이모지 줄어듦느낌표·이모지 든 글이 평소보다 50% 이상 줄면",
      "채널 글 줄어듦평소보다 글이 50% 이상 줄면",
      "스레드 답 늦어짐스레드 답 시간이 평소의 2배 이상이면",
      "22시 이후 활동고정 기준: 22시 이후 주 3일 이상",
      "주말 활동고정 기준: 주말 활동 1회라도",
    ]);
    expect(screen.getByLabelText("주말 활동")).not.toBeChecked();
  });

  it("edits percent in the rule sheet and PUTs it as a whole number", async () => {
    const sent: unknown[] = [];
    stubApi({ ...withDrift, "PUT /settings/signals/rules/tone_shorter": (b) => { sent.push(b); return DRIFT; } });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByRole("button", { name: /^글이 짧아짐/ }));
    const dialog = await screen.findByRole("dialog");
    const field = within(dialog).getByLabelText("평소보다 몇 % 이상 짧아지면");
    expect(field).toHaveValue(40);
    expect(field).toHaveAttribute("max", "100");
    fireEvent.change(field, { target: { value: "30" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent).toEqual([{ enabled: true, params: { percent: 30 }, reason: "" }]));
  });

  it("fixed rules (22시 이후·주말) only switch on and off — no threshold field", async () => {
    const sent: unknown[] = [];
    stubApi({ ...withDrift, "PUT /settings/signals/rules/weekend": (b) => { sent.push(b); return DRIFT; } });
    renderAt("/settings/criteria");
    await ready();
    fireEvent.click(screen.getByLabelText("주말 활동"));
    await waitFor(() => expect(sent).toEqual([{ enabled: true, params: {}, reason: "" }]));
    fireEvent.click(screen.getByRole("button", { name: /^22시 이후 활동/ }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("고정 기준: 22시 이후 주 3일 이상");
    expect(within(dialog).queryAllByRole("spinbutton")).toEqual([]);
    expect(within(dialog).getByLabelText("이 규칙 켜기")).toBeChecked();
  });
});
