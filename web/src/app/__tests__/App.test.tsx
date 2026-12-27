import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, onTestFinished } from "vitest";
import { stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";

function renderAt(path: string) {
  return renderApp(path);
}

describe("app skeleton", () => {
  beforeEach(() => {
    stubApi({
      "GET /status": () => ({
        claude: { ready: false, installed: false, code: "claude_unavailable" },
        message: "Claude Code 를 찾지 못했습니다.",
        steps: ["설치합니다"],
        appVersion: "test",
        dataDir: "/tmp",
      }),
      "GET /members": () => ({ members: [] }),
    });
  });

  it("shows the four sections in manifest order", () => {
    renderAt("/");
    const nav = screen.getByRole("navigation", { name: "chiron 섹션" });
    expect([...nav.querySelectorAll("a")].map((a) => a.textContent)).toEqual(["이번 주", "1:1", "약속", "연결"]);
  });

  // 키트 ui beta.54 AppFrame nav="top"(ADR 0027): 왼쪽은 팀 목록 자리라 옆 메뉴·서랍 없이 모든 폭에서 가로 구역 탭 한 줄.
  it.each([["wide", true], ["narrow", false]])("%s: sections are one top tab row — no side menu, no drawer button", (_label, wide) => {
    const prev = window.matchMedia;
    window.matchMedia = ((query: string) => ({
      matches: wide && query.includes("min-width"), media: query, onchange: null,
      addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia;
    onTestFinished(() => { window.matchMedia = prev; });
    renderAt("/oos");
    const navs = screen.getAllByRole("navigation", { name: "chiron 섹션" });
    expect(navs).toHaveLength(1);
    expect(navs[0]).toHaveClass("fg-nav--top");
    expect(within(navs[0]).getByRole("link", { name: "1:1" })).toHaveAttribute("aria-current", "page");
    expect(document.querySelector(".fg-frame__side")).toBeNull();
    expect(document.querySelector(".fg-frame__menu")).toBeNull();
  });

  // 키트 ui beta.55: 위쪽 구역 탭은 현재 탭을 보이게 할 때 탭 줄 scrollLeft 만 옮긴다 — scrollIntoView 로 문서가 세로로 밀리지 않는다.
  it("moving between sections never calls scrollIntoView for the top tabs", async () => {
    const calls: Element[] = [];
    const prev = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element) { calls.push(this); };
    onTestFinished(() => { Element.prototype.scrollIntoView = prev; });
    renderAt("/");
    const nav = screen.getByRole("navigation", { name: "chiron 섹션" });
    fireEvent.click(within(nav).getByRole("link", { name: "1:1" }));
    await waitFor(() => expect(within(nav).getByRole("link", { name: "1:1" })).toHaveAttribute("aria-current", "page"));
    expect(calls.filter((el) => el.closest(".fg-nav"))).toEqual([]);
  });

  it.each([
    ["/", "이번 주"],
    ["/oos", "1:1"],
    ["/members", "팀원"],
    ["/work", "배분"],
    ["/review", "근거 후보"],
    ["/accuracy", "연습 적중률"],
    ["/settings", "연결"],
  ])("renders %s", (path, title) => {
    renderAt(path);
    expect(screen.getByRole("heading", { level: 1, name: title })).toBeInTheDocument();
  });

  it("예시 모드(demo)면 맨 위에 한 줄 배지만 — Claude 안내 문단 대신", async () => {
    stubApi({
      "GET /status": () => ({
        claude: { ready: false, installed: false, code: "demo_mode" }, message: "예시 팀에서는 AI 를 쓰지 않아요.", demo: true, appVersion: "test", dataDir: "/tmp/demo",
      }),
      "GET /members": () => ({ members: [] }),
    });
    renderAt("/");
    const note = await screen.findByRole("note", { name: "예시 모드" });
    expect(note).toHaveTextContent("예시 팀");
    // 예시 줄은 지어낸 데이터라고 말한다 — "연결됨"·"AI 초안"과 어긋나지 않게(Y6).
    expect(note).toHaveTextContent("AI 는 꺼져 있고 아무것도 읽지 않아요. 슬랙·GitHub·Jira 줄은 지어낸 예시이고");
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByText("예시 팀에서는 AI 를 쓰지 않아요.")).toBeNull();
  });

  it("standalone frame is the kit AppFrame: ⌘K opens the kit command palette with chiron commands", async () => {
    renderAt("/members");
    fireEvent.keyDown(window, { key: "k", code: "KeyK", ctrlKey: true });
    const dialog = await screen.findByRole("dialog", { name: "명령" });
    expect(within(dialog).getByText("근거 후보")).toBeInTheDocument();
  });

  it("unknown paths get the not-found screen", () => {
    renderAt("/nope");
    expect(screen.getByRole("heading", { name: "찾는 화면이 없어요" })).toBeInTheDocument();
  });

  // r7 N6: 오른쪽 위 버튼은 여는 화면과 같은 이름 — "설정"이 아니라 "연결"(키트 messages.settings 를 앱이 넘긴다).
  it.each(["/", "/oos", "/promises"])("%s: the top-right button that opens Connections is named 연결, not 설정", async (path) => {
    const narrow = window.matchMedia;
    // 데스크톱 폭(키트 SPLIT_QUERY) — 이때 "설정" 자리가 글자 버튼이다(폰은 아이콘 + 같은 이름).
    window.matchMedia = ((query: string) => ({
      matches: query.includes("min-width: 1024px"), media: query, onchange: null,
      addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia;
    onTestFinished(() => { window.matchMedia = narrow; });
    renderAt(path);
    const actions = await waitFor(() => {
      const el = document.querySelector<HTMLElement>(".fg-actions");
      if (!el) { throw new Error("no page actions yet"); }
      return el;
    });
    const button = within(actions).getByRole("link", { name: "연결" });
    expect(button).toHaveAttribute("href", "/settings");
    expect(button).toHaveTextContent(/^연결$/);
    expect(within(actions).queryByText("설정")).toBeNull();
  });

  it("404 is one screen with one next action: no 'Connections'(연결) action next to it", async () => {
    renderAt("/nope");
    expect(await screen.findByRole("link", { name: "오늘로 가기" })).toHaveAttribute("href", "/");
    // 머리줄 페이지 동작(키트 PageActions — "연결" 버튼 포함)이 하나도 없다. 같은 이름의 구역 탭 "연결"은 그대로.
    expect(document.querySelector(".fg-actions")).toBeNull();
  });
});

describe("standalone frame width (점검 C3)", () => {
  it("passes the screen's Page width to the kit AppFrame contentWidth (ui beta.21)", async () => {
    const { frameContentWidth } = await import("../AppShell");
    expect(frameContentWidth("default")).toBe("default");
    expect(frameContentWidth("narrow")).toBe("narrow");
    expect(frameContentWidth("wide")).toBe("wide");
    expect(frameContentWidth("reading")).toBe("reading");
    expect(frameContentWidth("full")).toBe("full"); // 키트가 상한 없음(1600)으로 둔다
    expect(frameContentWidth("split")).toBeUndefined(); // 목록+상세(split)는 키트 width="today"
    expect(frameContentWidth(null)).toBeUndefined();
  });

  it("the frame takes the rendered screen's width so the tab row and the body start on the same line", async () => {
    stubApi({});
    const { container } = renderAt("/settings");
    await screen.findByRole("heading", { level: 1, name: "연결" });
    await waitFor(() => expect(container.querySelector(".fg-frame")).toHaveAttribute("data-content-width", "default"));
    expect(container.querySelector(".fg-frame")).toHaveClass("fg-frame--content-default");
  });

  it("section screens share one kind (split, no cap since kit C-8 rev. 4), so moving between sections does not jump", async () => {
    stubApi({ "GET /members": () => ({ members: [] }) });
    const { container } = renderAt("/members");
    await screen.findByRole("heading", { level: 1, name: "팀원" });
    await waitFor(() => expect(container.querySelector(".fg-frame")).toHaveClass("fg-frame--today"));
    expect(container.querySelector(".fg-frame")).not.toHaveAttribute("data-content-width");
    expect(screen.getByRole("region", { name: "팀원" }).style.maxWidth).toBe("");
  });
});
