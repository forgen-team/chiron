import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Scenario } from "@/src/shared/api/scenarios";
import { stubApi } from "@/src/test-utils/fakeApi";

function Where() {
  const { pathname, search } = useLocation();
  return <span data-testid="where">{pathname + search}</span>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

afterEach(() => { vi.unstubAllGlobals(); });

function scenario(id: string, axisKey: string, axisLabel: string, text: string, over: Partial<Scenario> = {}): Scenario {
  return { id, kind: "A_pref", axisKey, axisLabel, text, targetsSituation: null, source: "자체 초안", memberId: null, enabled: true, createdAt: "2026-11-01T00:00:00.000Z", ...over };
}
const BANK = [
  scenario("s1", "intake", "일 받는 방식", "요즘 일을 받을 때 가장 먼저 확인하는 게 뭐예요?"),
  scenario("s2", "intake", "일 받는 방식", "범위가 애매한 일을 받으면 첫날 뭘 해요?", { enabled: false }),
  scenario("s3", "feedback", "피드백 수용", "피드백을 받을 때 가장 도움이 되는 방식은요?"),
];

describe("settings › 질문 은행", () => {
  it("filters by a 성향 chip (?axis=) and turns a question off from its ⋯ menu", async () => {
    let patched: unknown;
    stubApi({ "GET /scenarios": () => ({ scenarios: BANK }), "PATCH /scenarios/s1": (b) => { patched = b; return { ...BANK[0], enabled: false }; } });
    renderAt("/settings/questions");
    const list = await screen.findByRole("list", { name: "질문 목록" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(within(list).getAllByRole("listitem")[1]).toHaveTextContent("꺼 둠");
    fireEvent.click(screen.getByRole("checkbox", { name: "피드백 수용" }));
    expect(screen.getByTestId("where").textContent).toBe("/settings/questions?axis=feedback");
    expect(within(screen.getByRole("list", { name: "질문 목록" })).getAllByRole("listitem")).toHaveLength(1);
    fireEvent.click(screen.getByRole("checkbox", { name: "일 받는 방식" }));
    fireEvent.click(screen.getAllByRole("button", { name: "질문 더 보기" })[0]);
    fireEvent.click(screen.getAllByRole("menuitem", { name: "끄기" })[0]);
    await waitFor(() => expect(patched).toEqual({ enabled: false }));
  });

  it("opens the 질문 추가 sheet from the page action (?new=1) and adds a question to the picked 성향", async () => {
    let added: unknown;
    stubApi({ "GET /scenarios": () => ({ scenarios: BANK }), "POST /scenarios": (b) => { added = b; return BANK[0]; } });
    renderAt("/settings/questions");
    await screen.findByRole("list", { name: "질문 목록" });
    fireEvent.click(screen.getByRole("link", { name: "질문 추가" })); // 이동 동작은 진짜 링크(키트 PageActions)
    expect(screen.getByTestId("where").textContent).toBe("/settings/questions?new=1");
    const dialog = await screen.findByRole("dialog");
    const add = within(dialog).getByRole("button", { name: "질문 추가" });
    expect(add).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText("질문"), { target: { value: "일이 막히면 누구에게 먼저 말해요?" } });
    fireEvent.click(add);
    await waitFor(() => expect(added).toEqual({ axisKey: "intake", kind: "A_pref", text: "일이 막히면 누구에게 먼저 말해요?" }));
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe("/settings/questions"));
  });
});

const ENTRIES = [
  { id: "e1", kind: "person", memberId: "01M", memberName: "지은", surface: "지은", token: "⟦P1⟧", auto: true },
  { id: "e2", kind: "person", memberId: null, memberName: null, surface: "윤서", token: "⟦P2⟧", auto: false },
  { id: "e3", kind: "person", memberId: null, memberName: null, surface: "윤서 님", token: "⟦P2⟧", auto: false },
];

describe("settings › 가명 처리", () => {
  it("shows 가릴 이름 / 이름이 아닌 낱말 / 보낸 기록, and opens the 식별자 추가 sheet at ?new=1", async () => {
    let added: unknown;
    stubApi({
      "GET /pseudonyms": () => ({ entries: ENTRIES, exceptions: [] }),
      "GET /ai-calls?limit=50": () => ({ calls: [] }),
      "POST /pseudonyms": (b) => { added = b; return ENTRIES[1]; },
    });
    renderAt("/settings/pseudonyms");
    expect(await screen.findByRole("list", { name: "가릴 이름 목록" })).toHaveTextContent("윤서 · 윤서 님");
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent)).toEqual(["가릴 이름", "가린 낱말", "이름이 아닌 낱말", "보낸 기록", "Claude 연결"]);
    expect(screen.getAllByRole("link", { name: "연결" }).map((a) => a.getAttribute("href"))).toContain("/settings"); // 뒤로(연결 허브)
    fireEvent.click(screen.getByRole("link", { name: "식별자 추가" }));
    expect(screen.getByTestId("where").textContent).toBe("/settings/pseudonyms?new=1");
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByRole("textbox", { name: /^표기/ }), { target: { value: "결제팀" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "식별자 추가" }));
    await waitFor(() => expect(added).toEqual({ kind: "person", surface: "결제팀", token: undefined }));
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe("/settings/pseudonyms"));
  });

  it("removes a typed name from its row ⋯ after confirming (auto names cannot be removed)", async () => {
    const calls: string[] = [];
    stubApi({
      "GET /pseudonyms": () => ({ entries: ENTRIES, exceptions: [] }),
      "GET /ai-calls?limit=50": () => ({ calls: [] }),
      "DELETE /pseudonyms/e2": () => { calls.push("e2"); return undefined; },
    });
    renderAt("/settings/pseudonyms");
    await screen.findByRole("list", { name: "가릴 이름 목록" });
    expect(screen.queryByRole("button", { name: "⟦P1⟧ 더 보기" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "⟦P2⟧ 더 보기" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "「윤서」 빼기" }));
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "빼기" }));
    await waitFor(() => expect(calls).toEqual(["e2"]));
  });

  it("슬랙에서 자동 이름은 접어 두고 뺄 수 있고, 가린 낱말은 이름으로 등록하거나 예외로 돌리거나 치운다", async () => {
    const posts: [string, unknown][] = [];
    const slack = [
      { id: "s1", kind: "person", memberId: null, memberName: null, surface: "김가람", token: "⟦P9⟧", auto: true, slack: true },
      { id: "s2", kind: "person", memberId: null, memberName: null, surface: "가람", token: "⟦P9⟧", auto: true, slack: true },
    ];
    stubApi({
      "GET /pseudonyms": () => ({ entries: [...ENTRIES, ...slack], exceptions: [], masked: [
        { word: "박민수", seen: 3, firstAt: "2026-12-01T00:00:00.000Z", lastAt: "2026-12-03T00:00:00.000Z" },
        { word: "회의실", seen: 1, firstAt: "2026-12-02T00:00:00.000Z", lastAt: "2026-12-02T00:00:00.000Z" },
        { word: "점심", seen: 1, firstAt: "2026-12-02T00:00:00.000Z", lastAt: "2026-12-02T00:00:00.000Z" },
      ] }),
      "GET /ai-calls?limit=50": () => ({ calls: [] }),
      "POST /pseudonyms": (b) => { posts.push(["name", b]); return slack[0]; },
      "POST /pseudonym-exceptions": (b) => { posts.push(["except", b]); return { id: "x9", word: "회의실", createdAt: "2026-12-03T00:00:00.000Z" }; },
      "POST /pseudonyms/masked/dismiss": (b) => { posts.push(["dismiss", b]); return undefined; },
      "DELETE /pseudonyms/s2": () => { posts.push(["delete", "s2"]); return undefined; },
    });
    renderAt("/settings/pseudonyms");
    // 슬랙 이름은 가릴 이름 목록에 섞이지 않고 접힌 묶음으로.
    expect(await screen.findByRole("list", { name: "가릴 이름 목록" })).not.toHaveTextContent("가람");
    expect(screen.getByText("슬랙에서 자동 (1명)")).toBeInTheDocument();
    fireEvent.click(screen.getByText("슬랙에서 자동 (1명)"));
    fireEvent.click(screen.getByRole("button", { name: "⟦P9⟧ 더 보기" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "「가람」 빼기" }));
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "빼기" }));
    expect(await screen.findByText("뺐어요. 슬랙에서 다시 넣지 않아요.")).toBeInTheDocument();

    const masked = within(screen.getByRole("list", { name: "보내기 전에 가린 낱말" }));
    expect(masked.getByText(/^3번 가림 · 마지막 /)).toBeInTheDocument();
    fireEvent.click(masked.getAllByRole("button", { name: "이름으로 등록" })[0]);
    await waitFor(() => expect(posts).toContainEqual(["name", { kind: "person", surface: "박민수" }]));
    fireEvent.click(masked.getAllByRole("button", { name: "이름이 아니에요" })[1]);
    await waitFor(() => expect(posts).toContainEqual(["except", { word: "회의실" }]));
    fireEvent.click(masked.getByRole("button", { name: "「점심」 더 보기" }));
    // 방금 연 메뉴(마지막 role=menu) 안의 항목을 누른다.
    const menus = await screen.findAllByRole("menu");
    fireEvent.click(within(menus[menus.length - 1]).getByRole("menuitem", { name: "목록에서 치우기" }));
    await waitFor(() => expect(posts).toContainEqual(["dismiss", { word: "점심" }]));
    expect(posts).toContainEqual(["delete", "s2"]);
  });

  // 31 G7: 가린 낱말을 이름으로 등록·예외로 돌리면 그 줄이 빠지고, 포커스는 다음 줄로(body 로 떨어지지 않음).
  it("moves focus into the next masked word row when a word leaves the list", async () => {
    let masked = [
      { word: "박민수", seen: 3, firstAt: "2026-12-01T00:00:00.000Z", lastAt: "2026-12-03T00:00:00.000Z" },
      { word: "회의실", seen: 1, firstAt: "2026-12-02T00:00:00.000Z", lastAt: "2026-12-02T00:00:00.000Z" },
    ];
    stubApi({
      "GET /pseudonyms": () => ({ entries: ENTRIES, exceptions: [], masked }),
      "GET /ai-calls?limit=50": () => ({ calls: [] }),
      "POST /pseudonyms": () => { masked = masked.filter((w) => w.word !== "박민수"); return ENTRIES[0]; },
    });
    renderAt("/settings/pseudonyms");
    const list = await screen.findByRole("list", { name: "보내기 전에 가린 낱말" });
    const asName = within(list).getAllByRole("button", { name: "이름으로 등록" })[0];
    asName.focus();
    fireEvent.click(asName);
    await waitFor(() => expect(list).not.toHaveTextContent("박민수"));
    // 빠지는 순간엔 저장 중이라 다음 줄의 두 버튼이 잠겨 있어, 그 줄의 ⋯ 로 간다.
    await waitFor(() => expect(within(list).getByRole("button", { name: "「회의실」 더 보기" })).toHaveFocus());
  });

  it("removes a 이름이 아닌 낱말 at once and puts the same word back from the undo toast", async () => {
    let words = [{ id: "x1", word: "지금" }];
    const calls: string[] = [];
    stubApi({
      "GET /pseudonyms": () => ({ entries: ENTRIES, exceptions: words }),
      "GET /ai-calls?limit=50": () => ({ calls: [] }),
      "DELETE /pseudonym-exceptions/x1": () => { calls.push("DELETE x1"); words = []; return undefined; },
      "POST /pseudonym-exceptions": (b) => { const { word } = b as { word: string }; calls.push(`POST ${word}`); words = [{ id: "x2", word }]; return words[0]; },
    });
    renderAt("/settings/pseudonyms");
    const list = await screen.findByRole("list", { name: "이름이 아닌 낱말 목록" });
    fireEvent.click(within(list).getByRole("button", { name: "지금 빼기" }));
    // 확인 창 없이 바로 빠지고 되돌리기 토스트가 뜬다.
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(await screen.findByText("「지금」 낱말을 뺐어요")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("list", { name: "이름이 아닌 낱말 목록" })).toBeNull());
    // 31 G7: 마지막 낱말이 빠지면 목록 머리(화면 제목)로.
    await waitFor(() => expect(screen.getByRole("heading", { level: 1, name: "가명 처리" })).toHaveFocus());
    fireEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    await waitFor(() => expect(calls).toEqual(["DELETE x1", "POST 지금"]));
    expect(await screen.findByRole("list", { name: "이름이 아닌 낱말 목록" })).toHaveTextContent("지금");
  });

  it("shows a send cut off by a stop as 결과 모름(중단됨), and one still going as 보내는 중 (ko·en)", async () => {
    const call = (id: string, status: string) => ({
      id, purpose: "extract", memberId: null, sourceKind: null, sourceId: null, sentText: "⟦P1⟧ 기록", leakCheck: "{}",
      responseText: null, model: null, latencyMs: null, status, errorCode: null, createdAt: "2026-11-30T01:00:00Z",
    });
    const api = {
      "GET /pseudonyms": () => ({ entries: ENTRIES, exceptions: [] }),
      "GET /ai-calls?limit=50": () => ({ calls: [call("c1", "interrupted"), call("c2", "pending"), call("c3", "ok")] }),
    };
    stubApi(api);
    const view = renderAt("/settings/pseudonyms");
    const list = await screen.findByRole("list", { name: "보낸 기록 목록" });
    expect(list).toHaveTextContent("결과 모름(중단됨) — 보냈을 수 있음");
    expect(list).toHaveTextContent("보내는 중 — 아직 결과 없음");
    expect(list).toHaveTextContent("보냄");
    expect(within(list).getAllByText("⟦P1⟧ 기록")).toHaveLength(3);
    view.unmount();

    stubApi(api);
    renderApp("/settings/pseudonyms", { lang: "en" });
    expect(await screen.findByRole("list", { name: "Sent record list" })).toHaveTextContent("Result unknown (interrupted) — may have been sent");
  });

  it("leaves a removed 낱말 out when the toast is not used", async () => {
    let words = [{ id: "x1", word: "지금" }];
    const calls: string[] = [];
    stubApi({
      "GET /pseudonyms": () => ({ entries: ENTRIES, exceptions: words }),
      "GET /ai-calls?limit=50": () => ({ calls: [] }),
      "DELETE /pseudonym-exceptions/x1": () => { calls.push("DELETE"); words = []; return undefined; },
      "POST /pseudonym-exceptions": () => { calls.push("POST"); return undefined; },
    });
    renderAt("/settings/pseudonyms");
    fireEvent.click(within(await screen.findByRole("list", { name: "이름이 아닌 낱말 목록" })).getByRole("button", { name: "지금 빼기" }));
    await waitFor(() => expect(screen.queryByRole("list", { name: "이름이 아닌 낱말 목록" })).toBeNull());
    expect(calls).toEqual(["DELETE"]);
  });
});
