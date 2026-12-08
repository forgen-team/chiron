import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import type { TodayView } from "@/src/shared/api/signals";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "./fixtures";
import type { SlackFetchView } from "@/src/shared/api/slack";
import { FETCH_POLL_MS, fetchStatusText } from "../../settings/SlackFetchNow";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

const where = () => screen.getByTestId("where").textContent;
const SYNCED = "2026-11-27T00:00:00.000Z";
const today: TodayView = { signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] };

const IDLE: SlackFetchView = {
  state: "idle", requestedAt: null, startedAt: null, finishedAt: null, messages: 0, people: 0, collector: true, collectorSilent: false,
};

const SUGGESTED = {
  enabled: true,
  syncedAt: SYNCED,
  people: [
    { id: "U0MINSU01", name: "김민수", displayName: "민수", title: "백엔드 개발자", mentionedByMe: 9, mentionedMe: 4 },
    { id: "U0JIEUN01", name: "이지은", mentionedByMe: 0, mentionedMe: 3 },
  ],
};

function base(extra: Record<string, (body: unknown) => unknown> = {}) {
  return {
    "GET /principles": () => ({ ackAt: "2026-11-20T00:00:00.000Z" }),
    "GET /members": () => ({ members: [] }),
    "GET /today": () => today,
    "GET /members/01M": () => MEMBER,
    "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
    "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
    "GET /members/01M/backfill": () => ({ state: "done", days: 30, requestedAt: null, steps: [] }),
    ...extra,
  };
}

// 슬랙 연결은 접힌 보조 칸(첫 칸은 이름) — 펼쳐야 검색·켜기 권유·ID 칸이 보인다.
function openSlack(panel: HTMLElement) {
  fireEvent.click(within(panel).getByRole("button", { name: /^슬랙 연결 \(선택\)$|^슬랙: / }));
}

describe("직접 적기(?new=form)·정보 고치기 — 슬랙 사용자 검색", () => {
  it("shows the suggestions by count (0 left out), and a pick fills name · Slack ID · alias · role", async () => {
    const sent: Record<string, unknown> = {};
    stubApi(base({
      "GET /slack/people/suggested": () => SUGGESTED,
      "POST /members": (body) => { sent.member = body; return MEMBER; },
      "POST /pseudonyms": () => { sent.extra = "별칭을 따로 보냄"; return {}; },
      "PATCH /members/01M": () => { sent.extra = "슬랙 ID 를 따로 보냄"; return MEMBER; },
    }));
    renderApp("/members?new=form", { extra: <Where /> });
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    openSlack(panel);
    const list = await within(panel).findByRole("list", { name: "자주 주고받은 사람" });
    expect(within(list).getAllByRole("button").map((b) => b.textContent)).toEqual([
      "김민수 (민수)백엔드 개발자 · 내가 부름 9 · 나를 부름 4",
      "이지은나를 부름 3",
    ]);
    fireEvent.click(within(list).getByRole("button", { name: /김민수/ }));
    expect(within(panel).getByLabelText("이름")).toHaveValue("김민수");
    expect(within(panel).getByLabelText("슬랙 사용자 ID (선택)")).toHaveValue("U0MINSU01");
    expect(within(panel).getByLabelText("부르는 이름·별칭 (선택)")).toHaveValue("민수");
    expect(within(panel).getByLabelText("역할")).toHaveValue("백엔드 개발자");
    fireEvent.click(within(panel).getByRole("button", { name: "팀원 추가" }));
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(sent).toEqual({
      // 성 뗀 이름(민수)도 함께 보낸다 — 서버가 자동 표기와 같으면 넘긴다.
      member: { displayName: "김민수", role: "백엔드 개발자", meetingCadenceDays: 14, slackName: "U0MINSU01", aliases: ["민수"] },
    });
  });

  it("searches by name · display name · e-mail; Enter does not submit; a member found links to them", async () => {
    let posted = false;
    stubApi(base({
      "GET /slack/people/suggested": () => SUGGESTED,
      "GET /slack/people?q=acme": () => ({
        enabled: true,
        syncedAt: SYNCED,
        people: [
          { id: "U0HANA001", name: "박하나", email: "hana@acme.test", memberId: null },
          { id: "U0JIEUN01", name: "이지은", email: "jieun@acme.test", memberId: "01M" },
        ],
      }),
      "POST /members": () => { posted = true; return MEMBER; },
    }));
    renderApp("/members?new=form", { extra: <Where /> });
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    openSlack(panel);
    fireEvent.change(within(panel).getByLabelText("역할"), { target: { value: "디자이너" } });
    const search = await within(panel).findByLabelText("슬랙 사용자 검색");
    fireEvent.change(search, { target: { value: "acme" } });
    fireEvent.keyDown(search, { key: "Enter" });
    const found = await within(panel).findByRole("list", { name: "찾은 슬랙 사용자" });
    expect(within(panel).queryByRole("list", { name: "자주 주고받은 사람" })).toBeNull();
    expect(found).not.toHaveTextContent("내가 부름");
    const member = within(found).getByRole("link", { name: /이지은/ });
    expect(member).toHaveAttribute("href", "/members/01M");
    expect(member.closest("li")).toHaveTextContent("이미 팀원");
    fireEvent.click(within(found).getByRole("button", { name: /박하나/ }));
    expect(within(panel).getByLabelText("이름")).toHaveValue("박하나");
    expect(within(panel).getByLabelText("슬랙 사용자 ID (선택)")).toHaveValue("U0HANA001");
    // 이미 적은 역할은 그대로(직함이 없어도)
    expect(within(panel).getByLabelText("역할")).toHaveValue("디자이너");
    expect(posted).toBe(false);
  });

  it("switch off: offers it once (title, description, two lines + 켜기); 켜면 바로 가져오기 상태가 보이고, 끝나면 검색이 채워진다", async () => {
    let switched: unknown;
    let enabled = false;
    let synced: string | null = null;
    let fetch = { ...IDLE };
    stubApi(base({
      "GET /slack/people/suggested": () => ({ enabled, syncedAt: synced, people: synced ? SUGGESTED.people : [] }),
      "PUT /slack/people/settings": (body) => {
        switched = body; enabled = true; fetch = { ...IDLE, state: "requested", requestedAt: new Date().toISOString() };
        return { enabled: true, syncedAt: null };
      },
      "GET /slack/fetch": () => fetch,
    }));
    // 상태 확인 폴링(FETCH_POLL_MS)을 실제 시간으로 기다리지 않게 — 시계를 직접 넘긴다
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      renderApp("/members?new=form", { extra: <Where /> });
      const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
      openSlack(panel);
      const offer = await within(panel).findByRole("group", { name: "슬랙 사람 목록·호출 횟수" });
      expect(Array.from(offer.querySelectorAll("p")).map((p) => p.textContent)).toEqual([
        "슬랙에서 사람 찾기(선택)",
        "꺼져 있어요. 켜면 이름을 직접 쓰는 대신 슬랙 사람 목록에서 골라요. 켜지 않아도 팀원을 추가할 수 있어요.",
        "읽는 것: 슬랙 사람 목록, 최근 90일 서로 부른 메시지",
        "저장하는 것: 이름·표시명·직함·이메일·사진, 상대·방향·횟수(본문은 저장 안 함)",
      ]);
      expect(within(panel).queryByLabelText("슬랙 사용자 검색")).toBeNull();
      expect(within(panel).getByLabelText("슬랙 사용자 ID (선택)")).toBeInTheDocument();
      fireEvent.click(within(offer).getByRole("button", { name: "켜기" }));
      await waitFor(() => expect(switched).toEqual({ enabled: true }));
      expect(await within(panel).findByText("요청했어요 · 맥 수집기를 기다려요")).toBeInTheDocument();
      expect(within(panel).getByRole("button", { name: "지금 가져오기" })).toBeDisabled();
      expect(within(panel).queryByRole("group", { name: "슬랙 사람 목록·호출 횟수" })).toBeNull();
      // 수집기가 끝내면(다음 상태 확인) 목록을 다시 읽어 검색·추천이 나온다.
      fetch = { ...IDLE, state: "done", finishedAt: SYNCED, people: 2 };
      synced = SYNCED;
      await act(async () => { await vi.advanceTimersByTimeAsync(FETCH_POLL_MS); });
      expect(await within(panel).findByLabelText("슬랙 사용자 검색")).toBeInTheDocument();
      expect(within(panel).getByRole("list", { name: "자주 주고받은 사람" })).toBeInTheDocument();
      expect(within(panel).getByRole("status")).toHaveTextContent(/^가져왔어요 · .* · 글 0건 · 슬랙 사람 2명$/);
    } finally {
      vi.useRealTimers();
    }
  });

  it("지금 가져오기 from the sheet: shows running, a silent collector and a failure", async () => {
    let fetch = { ...IDLE };
    let asked = 0;
    stubApi(base({
      "GET /slack/people/suggested": () => SUGGESTED,
      "GET /slack/fetch": () => fetch,
      "POST /slack/fetch": () => { asked++; fetch = { ...IDLE, state: "running", startedAt: SYNCED }; return fetch; },
    }));
    renderApp("/members?new=form", { extra: <Where /> });
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    openSlack(panel);
    fireEvent.click(await within(panel).findByRole("button", { name: "지금 가져오기" }));
    expect(await within(panel).findByText("가져오는 중이에요")).toBeInTheDocument();
    expect(asked).toBe(1);
    expect(fetchStatusText({ ...IDLE, state: "requested", collectorSilent: true })).toBe("맥 수집기가 15분 넘게 응답하지 않아요 · 수집기가 아직 받지 않았어요 — 맥 수집기 작업 확인");
    // 5분 확인 주기 안이면 기다린다고, 넘으면 아직 안 받았다고(+ 수집기의 마지막 확인).
    const at = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
    expect(fetchStatusText({ ...IDLE, state: "requested", requestedAt: at(3) })).toBe("요청했어요 · 맥 수집기를 기다려요");
    expect(fetchStatusText({ ...IDLE, state: "requested", requestedAt: at(7) }, {
      collector: true, lastSeenAt: null, lastCheckAt: "2026-12-04T00:10:00.000Z", lastHourlyAt: null, checkAgent: "missing",
    })).toMatch(/^수집기가 아직 받지 않았어요 — 맥 수집기 작업 확인 · 마지막 확인 .*09:10/);
    expect(fetchStatusText({ ...IDLE, state: "requested", collector: false })).toBe("수집기가 연결되지 않았어요 · 연결 › 슬랙 가져오기에서 연결해 주세요");
    expect(fetchStatusText({ ...IDLE, state: "failed", error: "slack_auth" })).toMatch(/^가져오지 못했어요 · 수집기가 슬랙 토큰을 쓰지 못했어요/);
    // 수집기가 살아 있는데 요청을 받아 가지 않아 닫힌 요청: 이유가 한 줄로 남는다.
    expect(fetchStatusText({ ...IDLE, state: "failed", error: "collector_no_pickup" })).toBe("가져오지 못했어요 · 수집기가 요청을 받아 가지 않았어요");
    expect(fetchStatusText(IDLE)).toBeNull();
  });

  it("r7 demo-buttons: the example team gets no 켜기 (PUT /slack/people/settings is refused) — a line pointing to 직접 적기", async () => {
    const fetchMock = stubApi(base({
      "GET /slack/people/suggested": () => ({ enabled: false, syncedAt: null, people: [] }),
      "GET /status": () => ({ claude: { ready: false, installed: false }, appVersion: "t", dataDir: "/d", demo: true }),
    }));
    renderApp("/members?new=form", { extra: <Where /> });
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    openSlack(panel);
    expect(await within(panel).findByText("예시 팀은 슬랙 사람 목록을 받지 않아요 — 아래 '슬랙 없이 직접 적기'로 추가해요.")).toBeInTheDocument();
    expect(within(panel).queryByRole("group", { name: "슬랙 사람 목록·호출 횟수" })).toBeNull();
    expect(within(panel).queryByRole("button", { name: "켜기" })).toBeNull();
    expect(within(panel).getByLabelText("슬랙 사용자 ID (선택)")).toBeInTheDocument();
    expect(fetchMock.mock.calls.filter(([, init]) => (init?.method ?? "GET") !== "GET")).toEqual([]);
  });

  it("정보 고치기 does not offer the switch while it is off", async () => {
    let asked = false;
    stubApi(base({ "GET /slack/people/suggested": () => { asked = true; return { enabled: false, syncedAt: null, people: [] }; } }));
    renderApp("/members/01M?edit=1", { extra: <Where /> });
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    openSlack(panel);
    await waitFor(() => expect(asked).toBe(true));
    await new Promise((r) => setTimeout(r, 0));
    expect(within(panel).queryByRole("button", { name: "켜기" })).toBeNull();
    expect(within(panel).queryByLabelText("슬랙 사용자 검색")).toBeNull();
  });

  it("switch on but nothing received yet: no search, and typing by hand still works", async () => {
    let sent: unknown;
    stubApi(base({
      "GET /slack/people/suggested": () => ({ enabled: true, syncedAt: null, people: [] }),
      "POST /members": (body) => { sent = body; return MEMBER; },
    }));
    renderApp("/members?new=form", { extra: <Where /> });
    const panel = await screen.findByRole("dialog", { name: "팀원 추가" });
    openSlack(panel);
    fireEvent.change(within(panel).getByLabelText("이름"), { target: { value: "지은" } });
    await waitFor(() => expect(within(panel).queryByLabelText("슬랙 사용자 검색")).toBeNull());
    fireEvent.click(within(panel).getByRole("button", { name: "팀원 추가" }));
    await waitFor(() => expect(where()).toBe("/members/01M"));
    expect(sent).toEqual({ displayName: "지은", meetingCadenceDays: 14 });
  });

  it("정보 고치기: a pick fills only the Slack ID (name stays)", async () => {
    let sent: unknown;
    stubApi(base({
      "GET /slack/people/suggested": () => SUGGESTED,
      "PATCH /members/01M": (body) => { sent = body; return MEMBER; },
    }));
    renderApp("/members/01M?edit=1", { extra: <Where /> });
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    openSlack(panel);
    const list = await within(panel).findByRole("list", { name: "자주 주고받은 사람" });
    fireEvent.click(within(list).getByRole("button", { name: /이지은/ }));
    expect(within(panel).getByLabelText("이름")).toHaveValue(MEMBER.displayName);
    expect(within(panel).getByLabelText("슬랙 사용자 ID (선택)")).toHaveValue("U0JIEUN01");
    fireEvent.click(within(panel).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent).toMatchObject({ slackName: "U0JIEUN01", displayName: MEMBER.displayName }));
  });
});
