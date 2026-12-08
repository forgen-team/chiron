import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";

const MEMBER = { id: "01M", displayName: "Alex Kim", role: "Backend", status: "active", archivedAt: null, nextMeetingAt: null, createdAt: "2026-11-01T00:00:00.000Z" };
const CAUSE = "chiron 서버에 연결할 수 없어요 — 서버가 꺼졌거나 다시 시작 중일 수 있어요.";

function online(promises: () => unknown = () => ({ promises: [] })) {
  return stubApi({
    "GET /members": () => ({ members: [MEMBER] }),
    "GET /promises": promises,
    // 1:1 화면(/oos)은 이번 주로 그린다 — 지난 1:1 칸에 Alex Kim 이 보이게
    "GET /week": () => ({
      today: "2026-12-03", care: [], oneOnOnes: [], tracked: [], mine: [], overdue: 0, confirm: [], heat: { days: [], rows: [] },
      team: [{ memberId: "01M", memberName: "Alex Kim", lastMeetingAt: "2026-11-19", lastMeetingId: "m1", daysSince: 14, cadenceDays: 14, late: false,
        nextMeetingAt: null, flow: ["done", "done", "done", "done"], openPromises: 0, signals: 0 }],
    }),
  });
}

function serverDown() {
  const fetchMock = vi.fn(async () => { throw new TypeError("Failed to fetch"); });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

afterEach(() => { vi.unstubAllGlobals(); });

function nextTask(): Promise<void> {
  return new Promise((resolve) => {
    const channel = new MessageChannel();
    channel.port1.onmessage = () => { channel.port1.close(); resolve(); };
    channel.port2.postMessage(null);
  });
}

describe("서버 연결 끊김 배너", () => {
  it("서버가 꺼지면: 불러온 내용은 남고, 배너가 원인·마지막으로 받은 시각을 말하고, 새 화면 오류도 원인을 말한다 → 다시 닿으면 사라지고 다시 읽는다", async () => {
    online();
    const { router } = renderApp("/members");
    expect((await screen.findAllByText("Alex Kim")).length).toBeGreaterThan(0);
    expect(screen.queryByRole("region", { name: "서버 연결" })).toBeNull();

    serverDown();
    await act(async () => { await router.navigate("/promises"); });

    const banner = await screen.findByRole("region", { name: "서버 연결" }, { timeout: 5_000 });
    expect(within(banner).getByText(CAUSE)).toBeInTheDocument();
    expect(within(banner).getByText(/^보이는 내용은 \d{2}:\d{2} 기준이에요\.$/)).toBeInTheDocument();
    // 캐시된 팀 목록은 그대로(오래된 내용 — 배너가 시각을 알린다)
    expect(screen.getAllByText("Alex Kim").length).toBeGreaterThan(0);
    // 실패한 화면의 오류 문구도 원인을 말한다(배너 밖)
    await waitFor(() => { expect(screen.getAllByText(CAUSE).length).toBe(2); }, { timeout: 5_000 });

    const back = online();
    fireEvent.click(within(banner).getByRole("button", { name: "다시 시도" }));
    await waitFor(() => { expect(screen.queryByRole("region", { name: "서버 연결" })).toBeNull(); });
    // 복구되면 화면 데이터를 다시 읽는다(약속 목록 재요청 → 오류 문구가 사라진다)
    await waitFor(() => { expect(back.mock.calls.some(([url]) => String(url).endsWith("/v1/promises"))).toBe(true); });
    await waitFor(() => { expect(screen.queryByText(CAUSE)).toBeNull(); });
  }, 20_000);

  it("서버가 500 으로 답하는 것은 끊김이 아니다 — 배너 없이 그 화면만 오류를 말한다", async () => {
    online(() => new Reply(500, { error: { code: "INTERNAL", message: "Something broke on the server", requestId: "t" } }));
    renderApp("/promises");
    expect(await screen.findByText("Something broke on the server", undefined, { timeout: 5_000 })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "서버 연결" })).toBeNull();
    expect(screen.queryByText(CAUSE)).toBeNull();
  }, 20_000);

  it("영어 화면도 원인을 말한다", async () => {
    online();
    const { router } = renderApp("/members", { lang: "en" });
    expect((await screen.findAllByText("Alex Kim")).length).toBeGreaterThan(0);
    serverDown();
    await act(async () => { await router.navigate("/promises"); });
    const banner = await screen.findByRole("region", { name: "Server connection" }, { timeout: 5_000 });
    expect(within(banner).getByText("Can't reach the chiron server — it may be stopped or restarting.")).toBeInTheDocument();
    expect(within(banner).getByText(/^What you see is from \d{2}:\d{2}\.$/)).toBeInTheDocument();
    expect(within(banner).getByRole("button", { name: "Try again" })).toBeInTheDocument();
  }, 20_000);
});

describe("캐시만 보는 화면", () => {
  it("이미 본 화면을 다시 읽다가 끊기면 오류로 바꾸지 않고 그 내용을 그대로 둔다(배너가 오래됨을 알린다)", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      online();
      const { router } = renderApp("/oos");
      await screen.findByRole("heading", { level: 1, name: "1:1" });
      await waitFor(() => { expect(screen.getAllByText("Alex Kim").length).toBeGreaterThan(1); }); // 팀 목록 + 1:1 목록
      const shown = screen.getAllByText("Alex Kim").length;
      await act(async () => { await router.navigate("/promises"); });
      serverDown();
      await act(async () => { await vi.advanceTimersByTimeAsync(31_000); }); // 캐시가 오래돼 다시 읽게
      await act(async () => { await router.navigate("/oos"); });
      await act(async () => { await vi.advanceTimersByTimeAsync(3_000); }); // 재시도 1번까지
      expect(await screen.findByRole("region", { name: "서버 연결" })).toBeInTheDocument();
      expect(screen.getAllByText("Alex Kim").length).toBe(shown);
      expect(screen.queryByText("불러오지 못했어요.")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  }, 20_000);

  it("요청이 없어도 주기 확인으로 끊김을 알아챈다", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      online();
      renderApp("/members");
      expect((await screen.findAllByText("Alex Kim")).length).toBeGreaterThan(0);
      serverDown();
      await act(async () => { await vi.advanceTimersByTimeAsync(30_000); });
      expect(await screen.findByRole("region", { name: "서버 연결" })).toBeInTheDocument();
      expect(screen.getAllByText("Alex Kim").length).toBeGreaterThan(0);
    } finally {
      vi.useRealTimers();
    }
  }, 20_000);
});

describe("부분 장애(일부 경로만 게이트웨이 502)", () => {
  it("복구될 때 다시 읽기가 끊김·복구를 다시 불러 끝없이 되풀이하지 않는다", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    // 되풀이되면 테스트가 메모리로 죽지 않게 상한에서 멈춘다(응답 없이 매달림) — 판정은 호출 횟수로 한다.
    const CAP = 300;
    try {
      let partialOutage = false;
      const fetchMock = stubApi({
        "GET /members": () => ({ members: [MEMBER] }),
        // 프록시만 살아 있고 이 경로의 뒤 서버에는 못 닿는다 — chiron 오류 봉투 없는 502
        "GET /promises": () => (partialOutage ? new Reply(502, {}) : { promises: [] }),
      });
      const route = fetchMock.getMockImplementation()!;
      fetchMock.mockImplementation(async (...args) => (fetchMock.mock.calls.length > CAP ? new Promise<Response>(() => undefined) : route(...args)));
      const { router } = renderApp("/promises");
      await screen.findByRole("heading", { level: 1 });
      await act(async () => { await vi.advanceTimersByTimeAsync(2_000); });
      partialOutage = true;
      await act(async () => { await vi.advanceTimersByTimeAsync(31_000); }); // 캐시가 오래돼 다시 읽게
      await act(async () => { await router.navigate("/members"); });
      await act(async () => { await router.navigate("/promises"); });
      const before = fetchMock.mock.calls.length;
      for (let second = 0; second < 60; second++) {
        await act(async () => {
          await vi.advanceTimersByTimeAsync(1_000);
          // 가짜 타이머가 돌지 않는 진짜 작업 차례(MessageChannel)를 몇 번 넘겨 응답 본문 읽기가 타이머 사이에 실제로 끝나게
          for (let tick = 0; tick < 20; tick++) { await nextTask(); }
        });
      }
      const calls = fetchMock.mock.calls.length - before;
      // 복구 때 한 번 다시 읽기 + 끊김 확인·주기 확인만 — 되풀이하면 5초마다 모든 경로를 다시 읽어 60초에 70번이 넘는다
      expect(calls).toBeLessThan(20);
    } finally {
      vi.useRealTimers();
    }
  }, 30_000);
});
