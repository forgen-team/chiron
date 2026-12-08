import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useMutation } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it } from "vitest";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { apiPost } from "@/src/shared/api/client";
import { AppProviders } from "../App";
import { CLAUDE_BANNER_DISMISSED_KEY, ClaudeStatusBanner } from "../ClaudeStatusBanner";

const DOWN = {
  claude: { ready: false, installed: true, code: "gateway_unreachable" },
  message: "Claude 에 연결하지 못해 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요.",
  steps: ["Witems 를 띄운 컴퓨터에서 claude-gateway 가 실행 중인지 확인합니다.", "chiron 앱 컨테이너의 CLAUDE_GATEWAY_URL 이 그 주소(예: http://host.docker.internal:4790)를 가리키는지 확인합니다."],
  appVersion: "t", dataDir: "/d",
};

const MEMBER = { id: "01M", displayName: "지은", role: "백엔드", status: "active", archivedAt: null, nextMeetingAt: null, createdAt: "2026-11-01T00:00:00.000Z" };
const SLACK = { settings: { enabled: false, ackAt: null, intervalMinutes: 60 }, collector: null, todayCalls: 0, targets: [], lastRun: [] };

function stub(status: unknown = DOWN) {
  stubApi({
    "GET /status": () => status,
    "GET /members": () => ({ members: [] }),
    "GET /slack": () => SLACK,
    "GET /members/01M": () => MEMBER,
    "GET /members/01M/axes": () => ({ axes: [] }),
    "GET /pseudonyms": () => ({ entries: [], exceptions: [] }),
    "GET /ai-calls?limit=50": () => ({ calls: [] }),
    "GET /today": () => new Reply(404, { error: { code: "NOT_FOUND", message: "x", requestId: "t" } }),
  });
}

beforeEach(() => { window.localStorage.clear(); });

describe("Claude 상태 배너", () => {
  it.each(["/settings/slack", "/members/01M"])("AI 를 쓰는 화면 %s 에 뜬다", async (path) => {
    stub();
    renderApp(path);
    expect(await screen.findByText(DOWN.message)).toBeInTheDocument();
  });

  it.each(["/", "/members", "/work", "/settings", "/members/01M?tab=talk"])("AI 를 안 쓰는 화면 %s 에는 안 뜬다", async (path) => {
    stub();
    renderApp(path);
    await screen.findByRole("heading", { level: 1 });
    expect(screen.queryByRole("button", { name: "닫기" })).toBeNull();
    expect(screen.queryByText(DOWN.message)).toBeNull();
  }, 20_000);

  it("한 줄: 못 쓰는 것 + [연결 확인] + 해결 방법 링크 1개 + 닫기. 환경 변수·내부 주소는 안 쓴다", async () => {
    stub();
    renderApp("/settings/slack");
    const banner = await screen.findByRole("status");
    expect(banner).toHaveTextContent(DOWN.message);
    expect(screen.getByRole("button", { name: "연결 확인" })).toBeEnabled();
    expect(screen.getByRole("link", { name: "해결 방법" })).toHaveAttribute("href", "/settings/pseudonyms");
    for (const banned of ["claude-gateway", "CLAUDE_GATEWAY_URL", "host.docker.internal", "WITEMS_INTERNAL_TOKEN"]) {
      expect(banner.textContent).not.toContain(banned);
    }
    expect(banner.querySelector("ol, li")).toBeNull();
  });

  it("닫으면 이 브라우저에 기억하고 다음에도 안 뜬다. 상태가 바뀌면(코드가 다르면) 다시 뜬다", async () => {
    stub();
    const first = renderApp("/settings/slack");
    fireEvent.click(await screen.findByRole("button", { name: "닫기" }));
    expect(screen.queryByText(DOWN.message)).toBeNull();
    expect(window.localStorage.getItem(CLAUDE_BANNER_DISMISSED_KEY)).toBe("gateway_unreachable");
    first.unmount();

    const again = renderApp("/settings/slack");
    await screen.findByRole("heading", { level: 1, name: "슬랙 가져오기" });
    expect(screen.queryByText(DOWN.message)).toBeNull();
    again.unmount();

    stub({ ...DOWN, claude: { ready: false, installed: false, code: "claude_unavailable" }, message: "Claude 에 연결되지 않아 근거 후보 뽑기·연습·판단 점검은 지금 쓸 수 없어요." });
    renderApp("/settings/slack");
    expect(await screen.findByText(/Claude 에 연결되지 않아/)).toBeInTheDocument();
  });

  it("쓸 수 있으면 안 뜨고, 조치가 없는 상태(한도·바쁨)는 링크 없이 문구만 보인다", async () => {
    stub({ claude: { ready: true, installed: true }, appVersion: "t", dataDir: "/d" });
    const ok = renderApp("/settings/slack");
    await screen.findByRole("heading", { level: 1, name: "슬랙 가져오기" });
    expect(screen.queryByRole("status")).toBeNull();
    ok.unmount();

    stub({ claude: { ready: false, installed: true, code: "claude_rate_limited" }, message: "Claude 사용 한도에 걸렸어요. 잠시 뒤 다시 시도해 주세요.", appVersion: "t", dataDir: "/d" });
    renderApp("/settings/slack");
    expect(await screen.findByText(/잠시 뒤 다시 시도해 주세요/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "해결 방법" })).toBeNull();
  });

  // r7 N7: 눌러도 아무 변화가 없던 [연결 확인] — 누르면 비활성 '확인 중…', 서버에 다시 묻고(?recheck=1) 결과를 한 줄로.
  it("[연결 확인]: 확인 중… 뒤 아직 로그인 안 됐으면 '아직 로그인 안 됨 · 방금 확인'", async () => {
    const NOT_SIGNED_IN = { ...DOWN, claude: { ready: false, installed: true, code: "claude_not_logged_in" }, message: "Claude 에 로그인되어 있지 않아요." };
    const fetchMock = stubApi({
      "GET /status": () => NOT_SIGNED_IN,
      "GET /status?recheck=1": () => NOT_SIGNED_IN,
      "GET /members": () => ({ members: [] }),
      "GET /slack": () => SLACK,
    });
    // 다시 묻는 답을 붙잡아 두고 '확인 중…'을 본 뒤 놓는다.
    const answer = fetchMock.getMockImplementation()!;
    let release = () => {};
    const held = new Promise<void>((resolve) => { release = resolve; });
    fetchMock.mockImplementation(async (input, init) => {
      if (String(input).endsWith("/status?recheck=1")) { await held; }
      return answer(input, init);
    });
    renderApp("/settings/slack");
    fireEvent.click(await screen.findByRole("button", { name: "연결 확인" }));
    expect(await screen.findByRole("button", { name: "확인 중…" })).toBeDisabled();
    expect(fetchMock.mock.calls.some(([u]) => String(u).endsWith("/status?recheck=1"))).toBe(true);
    release();
    expect(await screen.findByText("아직 로그인 안 됨 · 방금 확인")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "연결 확인" })).toBeEnabled();
  });

  it("[연결 확인]: 그 사이 로그인했으면 배너가 사라진다", async () => {
    // 서버는 다시 물은 뒤로는 새 답을 기억한다 — 이어지는 보통 GET 도 같은 답.
    let signedIn = false;
    const READY = { claude: { ready: true, installed: true }, appVersion: "t", dataDir: "/d" };
    stubApi({
      "GET /status": () => (signedIn ? READY : DOWN),
      "GET /status?recheck=1": () => { signedIn = true; return READY; },
      "GET /members": () => ({ members: [] }),
      "GET /slack": () => SLACK,
    });
    renderApp("/settings/slack");
    fireEvent.click(await screen.findByRole("button", { name: "연결 확인" }));
    await waitFor(() => expect(screen.queryByText(DOWN.message)).toBeNull());
  });

  it("설정 › 가명 처리의 'Claude 연결'에 상태와 운영 조치가 있다(못 쓰면 맨 위)", async () => {
    stub();
    renderApp("/settings/pseudonyms");
    const steps = await screen.findByRole("list", { name: "연결 조치" });
    expect(steps).toHaveTextContent("CLAUDE_GATEWAY_URL");
    const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(headings[0]).toBe("Claude 연결");
  });
});

// 상태는 60초 캐시 — 그 사이 AI 요청(다시 뽑기 등)이 성공하면 배너가 남았다. 성공하면 상태를 다시 읽는다.
describe("Claude 상태 배너 — 요청 성공 뒤", () => {
  function Retry() {
    const m = useMutation({ mutationFn: () => apiPost("/meetings/mt1/extract", {}) });
    return <button type="button" onClick={() => m.mutate()}>다시 뽑기</button>;
  }

  it("다시 뽑기가 성공하면 상태를 다시 읽어 배너를 지운다", async () => {
    let ready = false;
    stubApi({
      "GET /status": () => (ready ? { ...DOWN, claude: { ready: true, installed: true }, message: undefined, steps: [] } : DOWN),
      "POST /meetings/mt1/extract": () => { ready = true; return {}; },
    });
    render(<AppProviders><MemoryRouter><ClaudeStatusBanner /><Retry /></MemoryRouter></AppProviders>);
    expect(await screen.findByText(DOWN.message)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "다시 뽑기" }));
    await waitFor(() => expect(screen.queryByText(DOWN.message)).toBeNull());
  });
});
