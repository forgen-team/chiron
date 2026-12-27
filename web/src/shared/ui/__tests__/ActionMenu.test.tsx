import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import type { ResolvedAction } from "@/src/app/pageActionsContext";
import { UIProvider } from "@forgen-team/ui";

// 토스트 회피 등록을 엿본다(실제 동작은 그대로 둔다).
const avoid = vi.hoisted(() => vi.fn());
vi.mock("@forgen-team/ui", async (orig) => {
  const kit = await orig<typeof import("@forgen-team/ui")>();
  return { ...kit, useToastAvoid: (el: HTMLElement | null, side: string) => { avoid(el, side); kit.useToastAvoid(el as HTMLElement, side as never); } };
});
import { RouterLink } from "../RouterLink";
import { ActionMenu } from "../ActionMenu";

const del = vi.fn();
const ACTIONS: ResolvedAction[] = [
  { id: "a", label: "기록", icon: "pencil", href: "/a", onSelect: () => {} },
  { id: "b", label: "면담", icon: "notebook-pen", href: "/b", onSelect: () => {} },
  { id: "c", label: "정보 고치기", href: "/c", kind: "more", onSelect: () => {} },
  { id: "d", label: "새 연습", href: "/d", onSelect: () => {} },
  { id: "settings", label: "chiron 설정", href: "/settings", kind: "settings", onSelect: () => {} },
  { id: "del", label: "팀원 삭제", danger: true, onSelect: del },
];

function setWide(wide: boolean) {
  window.matchMedia = ((query: string) => ({
    matches: wide && query.includes("min-width: 1024px"), media: query, onchange: null,
    addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
}

function renderMenu(actions = ACTIONS) {
  return render(<UIProvider linkAs={RouterLink}><MemoryRouter><ActionMenu actions={actions} /></MemoryRouter></UIProvider>);
}

describe("ActionMenu (단독판 머리줄)", () => {
  it("desktop: two actions as text buttons, then 설정, the rest (kind more always) with danger last in 더 보기", () => {
    setWide(true);
    renderMenu();
    expect(screen.getByRole("link", { name: "기록" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "면담" })).toBeInTheDocument();
    // 키트 PageActions: "설정" 글자 버튼(이름은 "chiron 설정", 진짜 링크)
    expect(screen.getByRole("link", { name: "chiron 설정" })).toHaveTextContent("설정");
    expect(screen.queryByRole("link", { name: "정보 고치기" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "더 보기" }));
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["정보 고치기", "새 연습", "팀원 삭제"]); // 셸과 같은 규칙: ⋯ 안은 넘긴 순서, 위험만 맨 아래
  });

  it("phone: only the first action with an icon outside, the rest in 더 보기", () => {
    setWide(false);
    renderMenu();
    expect(screen.getByRole("link", { name: "기록" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "면담" })).toBeNull();
    expect(screen.queryByRole("link", { name: "chiron 설정" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "더 보기" }));
    expect(screen.getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["면담", "정보 고치기", "새 연습", "chiron 설정", "팀원 삭제"]);
  });

  it("registers the action row so a toast steps below [Add member]/[Settings] (r4 #136: toast covered them by 10px)", () => {
    setWide(true);
    avoid.mockClear();
    renderMenu();
    const calls = avoid.mock.calls.filter(([el]) => el);
    expect(calls.length).toBeGreaterThan(0);
    const [el, side] = calls[calls.length - 1];
    expect(side).toBe("row");
    expect(el).toContainElement(screen.getByRole("link", { name: "기록" }));
    expect(el).toContainElement(screen.getByRole("link", { name: "chiron 설정" }));
  });
});
