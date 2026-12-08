import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { titleFor } from "@/src/app/titles";
import { setWitemsRuntime } from "@/src/shared/config/runtime";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { MEMBER } from "../../members/__tests__/fixtures";
import { FETCH_POLL_MS } from "../SlackFetchNow";

function renderAt(path: string) {
  return renderApp(path);
}

const OFF = { enabled: false, intervalHours: 24, days: 7, dailyCap: 20, ackAt: null };
const ON = { ...OFF, enabled: true, ackAt: "2026-11-25T00:00:00.000Z" };
const STATUS = { settings: OFF, collector: null, todayCalls: 0, targets: [{ memberId: MEMBER.id, displayName: "지은", slackName: "U0JIEUN01" }], lastRun: [] };

function pull(name: string, extra: object = {}) {
  return { id: `p-${name}`, runId: "r", memberId: MEMBER.id, memberName: name, trigger: "collector", days: 7, called: true,
    fetched: 2, new: 2, skipped: 0, dropped: 1, errorCode: null, extractionState: "done", candidates: 1, pendingCandidates: 1,
    startedAt: "2026-11-26T01:00:00.000Z", finishedAt: null, ...extra };
}

afterEach(() => { setWitemsRuntime(null); vi.unstubAllGlobals(); });

describe("settings › 슬랙 가져오기", () => {
  it("has three sections and asks for the notice the first time it is switched on, sending ack", async () => {
    const sent: unknown[] = [];
    stubApi({ "GET /slack": () => STATUS, "PUT /slack/settings": (body) => { sent.push(body); return { ...OFF, enabled: true, ackAt: "2026-11-26T00:00:00.000Z" }; } });
    renderAt("/settings/slack");
    expect(titleFor("/settings/slack")).toBe("슬랙 가져오기");
    expect(await screen.findByText("꺼짐 — 켜야 수집기가 가져가요")).toBeInTheDocument();
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent)).toEqual(["가져오기", "수집기 연결", "가져온 결과"]);
    fireEvent.click(screen.getByLabelText("팀원 글 가져오기"));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("내가 들어가 있는 채널에 쓴 글을 읽어요. DM 은 읽지 않아요.");
    expect(dialog).toHaveTextContent("22시 이후·주말 활동도 봐요");
    expect(dialog).not.toHaveTextContent("Jira");
    expect(dialog).not.toHaveTextContent("가명 처리");
    expect(dialog).not.toHaveTextContent("서로 부른");
    expect(sent).toEqual([]);
    fireEvent.click(within(dialog).getByRole("button", { name: "확인하고 켜기" }));
    await waitFor(() => expect(sent).toEqual([{ enabled: true, intervalHours: 24, days: 7, dailyCap: 20, ack: true }]));
  });

  it("shows the Slack directory for 팀원 추가 and how to give the collector a Slack token directly", async () => {
    stubApi({ "GET /slack": () => ({ ...STATUS, people: { enabled: true, syncedAt: "2026-11-26T00:00:00.000Z", count: 42 } }) });
    renderAt("/settings/slack");
    expect(await screen.findByText(/^켜짐 · 42명 · 받은 때 /)).toBeInTheDocument();
    expect(screen.getByLabelText("슬랙 사람 목록·호출 횟수")).toBeChecked();
    fireEvent.click(screen.getByRole("button", { name: "설치 안내" }));
    expect(await screen.findAllByText("--slack-token-file 경로", { selector: "code" })).toHaveLength(2);
    expect(screen.getByText("CHIRON_SLACK_TOKEN", { selector: "code" })).toBeInTheDocument();
    // 토큰 만드는 법: 앱 만들기 → User Token Scopes → 설치 → 복사
    expect(screen.getByRole("link", { name: "api.slack.com/apps" })).toHaveAttribute("href", "https://api.slack.com/apps");
    expect(screen.getByText("search:read", { selector: "code" })).toBeInTheDocument();
    expect(screen.getByText(/User Token Scopes\(Bot Token Scopes 가 아님\)/)).toBeInTheDocument();
  });

  it("has its own switch 슬랙 사람 목록·호출 횟수: off by default even with 팀원 글 on, on at once, off after confirming", async () => {
    const sent: unknown[] = [];
    let people = { enabled: false, syncedAt: null as string | null, count: 0 };
    stubApi({
      "GET /slack": () => ({ ...STATUS, settings: ON, people }),
      "PUT /slack/people/settings": (body) => { sent.push(body); people = { ...people, enabled: (body as { enabled: boolean }).enabled }; return people; },
    });
    renderAt("/settings/slack");
    const sw = await screen.findByLabelText("슬랙 사람 목록·호출 횟수");
    expect(sw).not.toBeChecked();
    expect(screen.getByText("읽는 것: 슬랙 사람 목록, 최근 90일 서로 부른 메시지")).toBeInTheDocument();
    expect(screen.getByText("저장하는 것: 이름·표시명·직함·이메일·사진, 상대·방향·횟수(본문은 저장 안 함)")).toBeInTheDocument();
    fireEvent.click(sw);
    await waitFor(() => expect(sent).toEqual([{ enabled: true }]));
    expect(await screen.findByText("켜짐 · 아직 받지 않았어요 · 수집기가 하루 한 번 받아요")).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("슬랙 사람 목록·호출 횟수"));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("받아 둔 목록과 횟수를 지워요");
    expect(sent).toHaveLength(1);
    fireEvent.click(within(dialog).getByRole("button", { name: "끄기" }));
    await waitFor(() => expect(sent).toEqual([{ enabled: true }, { enabled: false }]));
  });

  it("지금 가져오기: asks the server, shows 요청함 → 끝남, and says why when nothing is on", async () => {
    const idle = { state: "idle", requestedAt: null, startedAt: null, finishedAt: null, messages: 0, people: 0, collector: true, collectorSilent: false };
    let fetch: Record<string, unknown> = idle;
    let posts = 0;
    stubApi({
      "GET /slack": () => ({ ...STATUS, settings: ON }),
      "GET /slack/fetch": () => fetch,
      "POST /slack/fetch": () => { posts++; fetch = { ...idle, state: "requested", requestedAt: new Date().toISOString() }; return fetch; },
    });
    // 상태 확인 폴링(FETCH_POLL_MS)을 실제 시간으로 기다리지 않게 — 시계를 직접 넘긴다
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      renderAt("/settings/slack");
      fireEvent.click(await screen.findByRole("button", { name: "지금 가져오기" }));
      expect(await screen.findByText("요청했어요 · 맥 수집기를 기다려요")).toBeInTheDocument();
      expect(posts).toBe(1);
      expect(screen.getByRole("button", { name: "지금 가져오기" })).toBeDisabled();
      fetch = { ...idle, state: "done", finishedAt: "2026-11-30T00:05:00.000Z", messages: 12, people: 40 };
      await act(async () => { await vi.advanceTimersByTimeAsync(FETCH_POLL_MS); });
      expect(await screen.findByText(/^가져왔어요 · .* · 글 12건 · 슬랙 사람 40명$/)).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "지금 가져오기" })).toBeEnabled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("지금 가져오기 with nothing switched on shows the reason", async () => {
    stubApi({
      "GET /slack": () => STATUS,
      "GET /slack/fetch": () => ({ state: "idle", requestedAt: null, startedAt: null, finishedAt: null, messages: 0, people: 0, collector: false, collectorSilent: false }),
      "POST /slack/fetch": () => new Reply(409, { error: { code: "CONFLICT", message: "켜진 가져오기가 없어요", requestId: "t" } }),
    });
    renderAt("/settings/slack");
    fireEvent.click(await screen.findByRole("button", { name: "지금 가져오기" }));
    expect(await screen.findByText("켜진 가져오기가 없어요")).toBeInTheDocument();
  });

  it("지금 가져오기: the reinstall notice next to the button, and a request not picked up past the 5-minute check says so", async () => {
    stubApi({
      "GET /slack": () => STATUS,
      "GET /slack/fetch": () => ({ state: "requested", requestedAt: new Date(Date.now() - 7 * 60_000).toISOString(), startedAt: null, finishedAt: null,
        messages: 0, people: 0, collector: true, collectorSilent: false }),
      "GET /slack/collector": () => ({ collector: true, lastSeenAt: null, lastCheckAt: "2026-12-04T00:10:00.000Z", lastHourlyAt: null, checkAgent: "missing" }),
    });
    renderAt("/settings/slack");
    expect(await screen.findByRole("alert")).toHaveTextContent("맥 수집기 작업을 다시 설치해야 해요 — chiron collect slack --install-agent");
    expect(await screen.findByText(/^수집기가 아직 받지 않았어요 — 맥 수집기 작업 확인 · 마지막 확인 .*09:10$/)).toHaveClass("text-danger");
    expect(screen.queryByText("요청했어요 · 맥 수집기를 기다려요")).toBeNull();
  });

  it("switches off right away once the notice was acknowledged, and saves the interval form", async () => {
    const sent: unknown[] = [];
    stubApi({ "GET /slack": () => ({ ...STATUS, settings: ON }), "PUT /slack/settings": (body) => { sent.push(body); return ON; } });
    renderAt("/settings/slack");
    expect(await screen.findByText("켜짐 · 24시간마다")).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("팀원 글 가져오기"));
    await waitFor(() => expect(sent).toEqual([{ enabled: false, intervalHours: 24, days: 7, dailyCap: 20 }]));
    fireEvent.click(screen.getByRole("button", { name: "간격·날수·하루 상한" }));
    const form = await screen.findByRole("form", { name: "가져오기 간격" });
    // Y12: 버튼과 칸이 같은 이름(하루 상한), 날수는 '주기마다'이고 첫 8주와의 관계를 말한다
    expect(within(form).getByLabelText(/^하루 상한/)).toHaveValue(20);
    expect(within(form).getByLabelText(/^주기마다 읽는 날수/)).toHaveValue(7);
    expect(form).toHaveTextContent("새로 추가한 팀원은 한 번 최근 8주를 읽어요");
    fireEvent.change(within(form).getByLabelText(/몇 시간마다/), { target: { value: "48" } });
    fireEvent.click(within(form).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent[1]).toEqual({ enabled: true, intervalHours: 48, days: 7, dailyCap: 20 }));
  });

  it("lists the last collection by member: rows go to the review screen, errors shown, no ranking", async () => {
    stubApi({ "GET /slack": () => ({ ...STATUS, settings: ON,
      lastRun: [pull("민수", { errorCode: "slack_auth", fetched: 0, new: 0, candidates: 0 }), pull("지은", { new: 12, candidates: 3 }), pull("하늘", { errorCode: "daily_cap", candidates: 0 })] }) });
    renderAt("/settings/slack");
    expect(await screen.findByText("마지막 수집 11월 26일 10:00 · 맥 수집기")).toBeInTheDocument();
    const rows = within(screen.getByRole("list", { name: "가져온 결과 목록" })).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("수집기가 슬랙 토큰을 쓰지 못했어요 — 맥 수집기의 슬랙 토큰");
    expect(rows[1]).toHaveTextContent("지은 · 새 글 12개");
    expect(rows[1]).toHaveTextContent("근거 후보 3개");
    expect(within(rows[1]).getByRole("link")).toHaveAttribute("href", `/review?member=${MEMBER.id}&source=slack`);
    expect(within(rows[0]).queryByRole("link")).toBeNull();
    expect(rows[2]).toHaveTextContent("하루 상한에 닿아 후보를 뽑지 않았어요");
  });

  it("gives a member without a Slack user id a '정보 고치기' link", async () => {
    stubApi({ "GET /slack": () => ({ ...STATUS, settings: ON, lastRun: [pull("지은")],
      targets: [STATUS.targets[0], { memberId: "02M", displayName: "민수", slackName: "민수", needsUserId: true }] }) });
    renderAt("/settings/slack");
    const row = (await screen.findByText("슬랙 사용자 ID 가 없어 건너뜀")).closest("li") as HTMLElement;
    expect(row).toHaveTextContent("민수");
    expect(within(row).getByRole("link", { name: "정보 고치기" })).toHaveAttribute("href", "/members/02M?edit=1");
  });

  it("re-extracts a held pull from here and shows the hold notice when names are unknown", async () => {
    const calls: string[] = [];
    let held = true;
    stubApi({
      "GET /slack": () => ({ ...STATUS, settings: ON, lastRun: [pull("지은", { id: "p1", extractionState: held ? "held" : "done", candidates: 0 })] }),
      "POST /slack/pulls/p1/extract": () => { calls.push("extract"); held = false; return { ok: true }; },
    });
    renderAt("/settings/slack");
    expect(await screen.findByText("후보를 뽑지 못했어요")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "다시 뽑기" }));
    await waitFor(() => expect(calls).toEqual(["extract"]));
    await waitFor(() => expect(screen.queryByText("후보를 뽑지 못했어요")).toBeNull());
  });

  it("says why there is nothing: no targets / not collected yet", async () => {
    stubApi({ "GET /slack": () => ({ ...STATUS, settings: ON, targets: [] }) });
    const first = renderAt("/settings/slack");
    expect(await screen.findByText("가져올 팀원이 없어요")).toBeInTheDocument();
    first.unmount();
    stubApi({ "GET /slack": () => ({ ...STATUS, settings: ON }) });
    renderAt("/settings/slack");
    expect(await screen.findByText("아직 가져온 적이 없어요")).toBeInTheDocument();
  });

  it("makes a collector token, shows it once, and revokes it after confirming", async () => {
    const calls: string[] = [];
    let collector: object | null = null;
    stubApi({
      "GET /slack": () => ({ ...STATUS, collector }),
      "POST /slack/collector-token": () => { calls.push("create"); collector = { id: "t1", createdAt: "2026-11-26T02:00:00.000Z", lastUsedAt: null }; return { token: "chc_ONCE", collector }; },
      "DELETE /slack/collector-token": () => { calls.push("revoke"); collector = null; return undefined; },
    });
    renderAt("/settings/slack");
    expect(await screen.findByText(/연결 토큰이 없어요/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "설치 안내" }));
    expect(await screen.findByText("http://127.0.0.1:4720")).toBeInTheDocument();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    fireEvent.click(screen.getByRole("button", { name: "수집기 연결 토큰 만들기" }));
    expect(await screen.findByLabelText("수집기 연결 토큰")).toHaveValue("chc_ONCE");
    expect(screen.getByRole("status")).toHaveTextContent("지금 한 번만 보여요");
    expect(await screen.findByText(/마지막 수집 아직 없음/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "토큰 더 보기" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "토큰 폐기" }));
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "폐기" }));
    await waitFor(() => expect(calls).toEqual(["create", "revoke"]));
    await waitFor(() => expect(screen.queryByLabelText("수집기 연결 토큰")).toBeNull());
  });

  it("X9: the setup guide shows the address this server answered on (/v1/status localUrl), not a fixed 4720", async () => {
    stubApi({
      "GET /slack": () => STATUS,
      "GET /status": () => ({ claude: { ready: true, installed: true }, appVersion: "t", dataDir: "/d", localUrl: "http://127.0.0.1:4805" }),
    });
    renderAt("/settings/slack");
    fireEvent.click(await screen.findByRole("button", { name: "설치 안내" }));
    expect(await screen.findByText("http://127.0.0.1:4805")).toBeInTheDocument();
    expect(screen.queryByText("http://127.0.0.1:4720")).toBeNull();
  });

  it("N4: the example team shows 'Example data' instead of switches and marks its made-up results", async () => {
    const sent: unknown[] = [];
    stubApi({
      "GET /slack": () => ({ ...STATUS, lastRun: [pull("Alex Kim", { new: 125, fetched: 125, dropped: 0, candidates: 0 })] }),
      "GET /status": () => ({ claude: { ready: false, installed: false }, appVersion: "t", dataDir: "/d", demo: true }),
      "PUT /slack/settings": (body) => { sent.push(body); return OFF; },
      "PUT /slack/people/settings": (body) => { sent.push(body); return { enabled: true, syncedAt: null, count: 0 }; },
    });
    renderAt("/settings/slack");
    expect(await screen.findByText("예시 팀의 슬랙 글은 지어낸 것 — 슬랙에서 아무것도 읽지 않아요")).toBeInTheDocument();
    // 켜고 끌 스위치가 없다(꺼짐 스위치 옆에 가져온 결과가 보이는 모순 없음).
    expect(screen.queryByLabelText("팀원 글 가져오기")).toBeNull();
    expect(screen.queryByLabelText("슬랙 사람 목록·호출 횟수")).toBeNull();
    expect(screen.queryByText("꺼짐 — 켜야 수집기가 가져가요")).toBeNull();
    const results = screen.getByRole("list", { name: "가져온 결과 목록" });
    expect(within(results).getByText("예시 데이터")).toBeInTheDocument();
    expect(screen.getByText("예시 팀용으로 지어낸 결과 — 실제로 가져온 건 없어요")).toBeInTheDocument();
    expect(screen.queryByText(/^마지막 수집 /)).toBeNull();
    expect(screen.getAllByText("예시 데이터")).toHaveLength(2);
    expect(sent).toEqual([]);
  });

  it("a real server (no demo) keeps the switches and the last-collected line", async () => {
    stubApi({ "GET /slack": () => ({ ...STATUS, lastRun: [pull("지은")] }) });
    renderAt("/settings/slack");
    expect(await screen.findByLabelText("팀원 글 가져오기")).not.toBeChecked();
    expect(screen.getByText(/^마지막 수집 /)).toBeInTheDocument();
    expect(screen.queryByText("예시 데이터")).toBeNull();
  });

  // r7 demo-buttons: 서버 DemoGuard 가 막는 버튼(지금 가져오기 POST /slack/fetch · 간격 PUT /slack/settings ·
  // 토큰 POST/DELETE /slack/collector-token · 다시 뽑기 POST /slack/pulls/:id/extract)은 예시 팀에서 그리지 않는다.
  const BLOCKED = (token: boolean) => ({
    "GET /slack": () => ({ ...STATUS, collector: token ? { createdAt: "2026-11-25T00:00:00.000Z", lastUsedAt: null } : null,
      lastRun: [pull("Alex Kim", { extractionState: "held", candidates: 0 })] }),
    "GET /slack/fetch": () => ({ state: "idle", requestedAt: null, startedAt: null, finishedAt: null, collector: false, collectorSilent: false, messages: 0, people: 0, error: null }),
  });
  const DEMO_STATUS = { "GET /status": () => ({ claude: { ready: false, installed: false }, appVersion: "t", dataDir: "/d", demo: true }) };

  it.each([false, true])("demo (token %s): no button the server would refuse — 꺼짐 + why instead of the token button", async (token) => {
    const fetchMock = stubApi({ ...BLOCKED(token), ...DEMO_STATUS });
    renderAt("/settings/slack");
    expect(await screen.findByText("예시 팀은 수집기를 연결하지 않아요 — 여기서 만들 토큰이 없어요")).toBeInTheDocument();
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent)).toEqual(["가져오기", "수집기 연결", "가져온 결과"]);
    for (const name of ["지금 가져오기", "간격·날수·하루 상한", "수집기 연결 토큰 만들기", "토큰 더 보기", "다시 뽑기"]) {
      expect(screen.queryByRole("button", { name })).toBeNull();
    }
    // 읽기만 하는 설치 안내는 남는다.
    expect(screen.getByRole("button", { name: "설치 안내" })).toBeInTheDocument();
    expect(fetchMock.mock.calls.filter(([, init]) => (init?.method ?? "GET") !== "GET")).toEqual([]);
  });

  it.each([false, true])("a real server (token %s) keeps every one of those buttons", async (token) => {
    stubApi(BLOCKED(token));
    renderAt("/settings/slack");
    expect(await screen.findByRole("button", { name: "지금 가져오기" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "간격·날수·하루 상한" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: token ? "토큰 더 보기" : "수집기 연결 토큰 만들기" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "다시 뽑기" })).toBeInTheDocument();
    expect(screen.queryByText("예시 팀은 수집기를 연결하지 않아요 — 여기서 만들 토큰이 없어요")).toBeNull();
  });

  it("works in Witems with the Witems collector address", async () => {
    setWitemsRuntime({ apiBase: "/apps-api/chiron/", portal: document.body, setTitle: vi.fn() });
    stubApi({ "GET /slack": () => ({ ...STATUS, settings: ON }) });
    renderAt("/settings/slack");
    expect(await screen.findByLabelText("팀원 글 가져오기")).toBeChecked();
    fireEvent.click(screen.getByRole("button", { name: "설치 안내" }));
    expect(await screen.findByText("https://host.example.com/apps-api/chiron")).toBeInTheDocument();
  });
});
