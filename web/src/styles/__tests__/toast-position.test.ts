import { describe, expect, it } from "vitest";
import css from "../globals.css?raw";

// jsdom 은 레이아웃을 계산하지 않으므로 식의 재료를 고정한다(실측은 1024·1280·2560 × 패널 열림·닫힘 화면에서).
describe("toast lines up with the content column (kit ui beta.35 places it; the app only tells the right inset)", () => {
  const value = /--fg-toast-inset-end:\s*([^;]+);/.exec(css)?.[1] ?? "";

  it("is computed from the content-column width, the frame padding and the region padding — no hand-typed px", () => {
    expect(value).toContain("var(--today-max-width");
    expect(value).toContain("var(--space-8)");
    expect(value).toContain("- var(--seed-dimension-x2)");
    expect(value).not.toMatch(/\d+px\)\s*\/|-\s*\d+px/);
  });

  it("uses the visible width (100%), not 100vw, which counts the scrollbar", () => {
    expect(value).toContain("100%");
    expect(value).not.toContain("100vw");
  });

  // 키트가 상단 바·옆 패널을 재서 비키는데, 앱이 위치를 덮어쓰면 그 값을 이겨 패널 X·상단 바를 가렸다
  it("does not override the kit's toast position (right/top on the snackbar region)", () => {
    expect(css).not.toMatch(/\.seed-snackbar-region[^{]*\{[^}]*\b(right|top|left|bottom)\s*:/);
  });

  it("keeps --app-header-offset defined — the kit puts the toast below it", () => {
    expect(css).toMatch(/--app-header-offset:\s*calc\(var\(--app-topbar-h\)/);
  });
});
