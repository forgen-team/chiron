import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Basis } from "@/src/shared/api/basis";
import type { Drift, DriftPost } from "@/src/shared/api/drift";
import type { TodayView } from "@/src/shared/api/signals";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { fiveValueAxes, MEMBER, portraitRoutes } from "./fixtures";

const T0 = "2026-11-26T00:00:00.000Z";

function today(over: Partial<TodayView> = {}): TodayView {
  return { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [], ...over };
}

const SIGNAL = {
  id: "s1", memberId: "01M", memberName: "지은", rule: "tone_shorter", ruleLabel: "글이 짧아짐", title: "채널 답이 평소보다 짧아졌어요",
  basis: ["평균 42자 → 18자"], nextStep: "면담에서 물어보기", occurredAt: T0, state: "open" as const, ackLabel: null, previousDismissReason: null,
};

const POSTS: DriftPost[] = [
  { id: "p1", channel: "dev", text: "넵 확인했어요", postedAt: "2026-11-29T05:40:00Z", permalink: "https://slack.test/p1" },
  { id: "p2", channel: "release", text: null, postedAt: "2026-11-28T02:00:00Z", permalink: "https://slack.test/p2" },
  { id: "p3", channel: "dev", text: "내일 볼게요", postedAt: "2026-11-27T05:00:00Z", permalink: "https://slack.test/p3" },
];

/** 서버 store.Basis 와 같은 모양(근거 글 → 원문, 날짜는 서울 날짜). */
function basisOf(why: string, posts: DriftPost[]): Basis {
  return {
    why, count: posts.length, weak: posts.length <= 2, confidence: posts.length <= 2 ? "low" : "medium",
    days: posts.map((p) => p.postedAt.slice(0, 10)),
    posts: posts.map((p) => ({ evidenceId: p.id, sourceKind: "slack", at: p.postedAt, place: p.channel, text: p.text ?? "", permalink: p.permalink })),
  };
}

const SLOWER = "최근 스레드 답이 평소보다 느려졌어요(최근 7일 중앙값 2시간 · 평소 10분)";
const SHORTER = "최근 글이 평소보다 짧아졌어요(최근 7일 평균 18자 · 평소 42자)";

function changed(): Drift {
  return {
    state: "changed",
    changes: [
      { key: "reply_length", rule: "tone_shorter", text: SHORTER, posts: [], basis: { why: "짧아진 최근 글", count: 0, days: [], weak: false, confidence: "low", posts: [] } },
      { key: "reply_time", rule: "reply_slower", text: SLOWER, posts: POSTS, basis: basisOf("늦게 단 스레드 답", POSTS) },
    ],
  };
}

function detail(over: Record<string, (b: unknown) => unknown> = {}) {
  return {
    ...portraitRoutes(),
    "GET /members/01M": () => MEMBER,
    "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
    "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
    "GET /today": () => today(),
    "GET /today?member=01M": () => today(),
    ...over,
  };
}

const lately = () => screen.findByRole("region", { name: "요즘 변화" });

describe("요즘 변화(사람 탭)", () => {
  it("shows only what differs from usual, one sentence each with the two values; no raw metrics, no weeks count", async () => {
    stubApi(detail({ "GET /members/01M/drift": () => changed() }));
    renderApp("/members/01M");
    const sec = await lately();
    const list = await within(sec).findByRole("list", { name: "평소와 다른 것" });
    expect(within(list).getAllByRole("listitem").map((li) => li.getAttribute("aria-label"))).toEqual([SHORTER, SLOWER]);
    expect(sec).not.toHaveTextContent(/주가 쌓이면|지금 \d+주|평소와 같아요/);
    expect(within(sec).queryByTestId("drift-bars")).toBeNull();
    // 근거 글이 없는 문장은 '왜' 줄도 없다.
    expect(within(within(list).getByRole("listitem", { name: SHORTER })).queryByRole("button", { name: /^왜:/ })).toBeNull();
  });

  it("puts '왜: <행동> N번 (날짜)' under the sentence; pressing it opens only that sentence's originals (channel, text or 지운 글, new-tab link)", async () => {
    stubApi(detail({ "GET /members/01M/drift": () => changed() }));
    renderApp("/members/01M");
    const sec = await lately();
    const toggle = await within(sec).findByRole("button", { name: "왜: 늦게 단 스레드 답 3번 (11/29·11/28·11/27) ▸ 원문 3개" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    const listName = `‘${SLOWER}’의 원문`;
    expect(within(sec).queryByRole("list", { name: listName })).toBeNull();
    fireEvent.click(toggle);
    const list = within(sec).getByRole("list", { name: listName });
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    const links = within(list).getAllByRole("link");
    expect(links.map((a) => a.textContent)).toEqual(["11월 29일 · #dev", "11월 28일 · #release", "11월 27일 · #dev"]);
    expect(within(list).getAllByRole("listitem").map((li) => li.lastChild?.textContent)).toEqual(["넵 확인했어요", "지운 글(보존 기간이 지나 지움)", "내일 볼게요"]);
    expect(links[1]).toHaveAttribute("href", "https://slack.test/p2");
    expect(links[1]).toHaveAttribute("target", "_blank");
    expect(list).toHaveTextContent("#dev");
    expect(list).toHaveTextContent("#release");
    fireEvent.click(toggle);
    expect(within(sec).queryByRole("list", { name: listName })).toBeNull();
  });

  it("folds a change with only 1~2 posts into '더 지켜볼 것 (근거 부족 N개)' at the bottom, out of the body", async () => {
    const LATE = "최근 7일 중 1일 22시 이후에 활동했어요 — 12/1(화)";
    const late = { key: "late_night" as const, rule: "late_night", text: LATE, posts: POSTS.slice(0, 1), basis: basisOf("22시 이후에 쓴 글", POSTS.slice(0, 1)) };
    stubApi(detail({ "GET /members/01M/drift": () => ({ ...changed(), changes: [...changed().changes, late] }) }));
    renderApp("/members/01M");
    const sec = await lately();
    const list = await within(sec).findByRole("list", { name: "평소와 다른 것" });
    expect(within(list).queryByRole("listitem", { name: LATE })).toBeNull();
    const fold = within(sec).getByRole("button", { name: "더 지켜볼 변화 (근거 부족 1개) ▸" });
    expect(within(sec).queryByText(LATE)).toBeNull();
    fireEvent.click(fold);
    expect(within(sec).getByText(LATE)).toBeInTheDocument();
    // 카드 제목("요즘 변화")을 항목마다 머리로 되풀이하지 않는다(oss-r6 Y7).
    const watch = within(sec).getByRole("region", { name: "더 지켜볼 변화" });
    expect(within(watch).queryByText("요즘 변화")).toBeNull();
    expect(within(sec).getByRole("button", { name: "왜: 22시 이후에 쓴 글 1번 (11/29) ▸ 원문 1개" })).toBeInTheDocument();
  });

  it("says 평소와 같아요 in one line when compared and nothing differs", async () => {
    stubApi(detail({ "GET /members/01M/drift": () => ({ state: "same", changes: [] }) }));
    renderApp("/members/01M");
    const sec = await lately();
    expect(await within(sec).findByText("평소와 같아요")).toBeInTheDocument();
    expect(within(sec).queryByRole("list")).toBeNull();
  });

  it("is not drawn at all with no open signal and nothing to say", async () => {
    const fetchMock = stubApi(detail());
    renderApp("/members/01M");
    expect(await screen.findByRole("region", { name: "이 사람을 대하는 법" })).toBeInTheDocument();
    await waitFor(() => expect(fetchMock.mock.calls.some(([u]) => String(u).endsWith("/members/01M/drift"))).toBe(true));
    // 불러오는 동안의 자리(스켈레톤)는 빈 답을 받으면 사라진다.
    await waitFor(() => expect(screen.queryByRole("region", { name: "요즘 변화" })).toBeNull());
    expect(screen.queryByRole("heading", { name: "요즘 변화" })).toBeNull();
  });

  it("puts a signal of the same rule on its sentence (one line, warning dot, 면담 준비 → ?signal=<rule>); other signals stay above", async () => {
    const OTHER = { ...SIGNAL, id: "s2", rule: "no_meeting", ruleLabel: "면담 공백", title: "면담이 오래 비었어요", basis: ["마지막 면담 10/1"] };
    stubApi(detail({ "GET /today?member=01M": () => today({ signals: [SIGNAL, OTHER] }), "GET /members/01M/drift": () => changed() }));
    const { router } = renderApp("/members/01M");
    const sec = await lately();
    const above = await within(sec).findByRole("list", { name: "대화가 필요해 보여요" });
    expect(within(above).getByText("면담이 오래 비었어요")).toBeInTheDocument();
    expect(within(above).queryByText("채널 답이 평소보다 짧아졌어요")).toBeNull();
    const list = await within(sec).findByRole("list", { name: "평소와 다른 것" });
    const shorter = within(list).getByRole("listitem", { name: SHORTER });
    expect(shorter).toHaveAttribute("data-signal");
    expect(within(list).getByRole("listitem", { name: SLOWER })).not.toHaveAttribute("data-signal");
    fireEvent.click(within(shorter).getByRole("button", { name: "채널 답이 평소보다 짧아졌어요 면담 준비" }));
    await waitFor(() => expect(router.state.location.pathname + router.state.location.search).toMatch(/^\/members\/01M\/meetings\/.*signal=tone_shorter/));
  });

  // 31 G7: ⋯ 에서 넘기면 빠진 신호 행 대신 다음 신호 행으로, 문장 줄의 신호를 넘기면 그 줄에 남는다(body 로 떨어지지 않음).
  it("moves focus to the next signal row when a signal row is skipped, and stays on the sentence when its signal is skipped", async () => {
    const SLOW = { ...SIGNAL, rule: "reply_slower", ruleLabel: "답이 느려짐", title: "스레드 답이 느려졌어요" };
    const OTHER = { ...SIGNAL, id: "s2", rule: "no_meeting", ruleLabel: "면담 공백", title: "면담이 오래 비었어요", basis: ["마지막 면담 10/1"] };
    const THIRD = { ...SIGNAL, id: "s3", rule: "late_night", ruleLabel: "늦은 시간", title: "늦은 시간 글이 늘었어요", basis: ["22시 이후 4번"] };
    const gone = new Set<string>();
    const skip = (id: string) => () => { gone.add(id); return { ...SIGNAL, id, state: "dismissed" }; };
    stubApi(detail({
      "GET /today?member=01M": () => today({ signals: [SLOW, OTHER, THIRD].filter((s) => !gone.has(s.id)) }),
      "GET /members/01M/drift": () => changed(),
      "POST /signals/s1/dismiss": skip("s1"),
      "POST /signals/s2/dismiss": skip("s2"),
    }));
    renderApp("/members/01M");
    const sec = await lately();
    const pickSkip = async (title: string) => {
      const more = await within(sec).findByRole("button", { name: `${title} 더 보기` });
      more.focus();
      fireEvent.click(more);
      fireEvent.click(within(await screen.findByRole("menu", { name: `${title} 더 보기` })).getByRole("menuitem", { name: "이번엔 넘기기" }));
    };
    await pickSkip("면담이 오래 비었어요");
    await waitFor(() => expect(within(sec).getByRole("button", { name: "늦은 시간 글이 늘었어요 면담 준비" })).toHaveFocus());
    await pickSkip("스레드 답이 느려졌어요");
    const slower = within(sec).getByRole("listitem", { name: SLOWER });
    await waitFor(() => expect(slower).not.toHaveAttribute("data-signal"));
    // 줄은 남고 ⋯ 만 사라졌으니 같은 줄의 남은 조작('왜' 줄)으로.
    await waitFor(() => expect(slower.contains(document.activeElement)).toBe(true));
  });

  it("shows a retry when the changes fail to load, keeping the signals", async () => {
    stubApi(detail({ "GET /today?member=01M": () => today({ signals: [SIGNAL] }), "GET /members/01M/drift": () => new Reply(500, { error: { code: "INTERNAL", message: "x", requestId: "t" } }) }));
    renderApp("/members/01M");
    const sec = await lately();
    expect(await within(sec).findByRole("button", { name: /다시/ })).toBeInTheDocument();
    expect(within(sec).getByRole("list", { name: "대화가 필요해 보여요" })).toBeInTheDocument();
  });
});
