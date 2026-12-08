import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { setWitemsRuntime } from "@/src/shared/config/runtime";
import { Page } from "../Page";

function renderPage(props: Partial<Parameters<typeof Page>[0]> = {}) {
  return render(
    <MemoryRouter initialEntries={["/settings/slack"]}>
      <Page title="슬랙 가져오기" {...props}><p>본문</p></Page>
    </MemoryRouter>,
  );
}

afterEach(() => { setWitemsRuntime(null); });

describe("Page", () => {
  it("standalone: h1 names the region and the read width (768) starts on the frame line, not centered (audit M1)", () => {
    renderPage({ back: { to: "/settings", label: "chiron 설정" } });
    const region = screen.getByRole("region", { name: "슬랙 가져오기" });
    expect(screen.getByRole("heading", { level: 1, name: "슬랙 가져오기" })).toBeInTheDocument();
    expect(region.style.maxWidth).toBe("768px");
    expect(region.className).toContain("mr-auto");
    expect(region.className).not.toContain("mx-auto");
    expect(region.dataset.pageKind).toBe("read");
    expect(screen.getByRole("link", { name: "chiron 설정" })).toHaveAttribute("href", "/settings");
  });

  it("split (list+detail·sections) stops at the kit's 1440, on the frame line standalone, one shell frame in Witems (owner 2026-12-02: no start-line jump between screens)", () => {
    renderPage({ kind: "split" });
    const region = screen.getByRole("region");
    expect(region.style.maxWidth).toBe("var(--today-max-width, 1440px)");
    expect(region.className).toContain("mr-auto");
    setWitemsRuntime({ apiBase: "/apps-api/chiron/", portal: document.body, setTitle: vi.fn() });
    renderPage({ kind: "split", title: "오늘" });
    const shell = screen.getByRole("region", { name: "오늘" });
    expect(shell.style.maxWidth).toBe("var(--today-max-width, 1440px)");
    expect(shell.className).not.toContain("mx-auto");
    expect(shell.className).toContain("fg-shell-frame");
  });

  it("canvas has no max width", () => {
    renderPage({ kind: "canvas" });
    const region = screen.getByRole("region");
    expect(region.style.maxWidth).toBe("");
    expect(region.className).not.toContain("mx-auto");
  });

  it("Witems: no h1 (the shell draws it), same read width, starts on the shell frame line like the shell head", () => {
    setWitemsRuntime({ apiBase: "/apps-api/chiron/", portal: document.body, setTitle: vi.fn() });
    renderPage();
    const region = screen.getByRole("region", { name: "슬랙 가져오기" });
    expect(screen.queryByRole("heading", { level: 1 })).toBeNull();
    expect(region.style.maxWidth).toBe("768px");
    expect(region.className).not.toContain("mx-auto");
    expect(region.className).toContain("fg-shell-frame");
    expect(region.firstElementChild?.textContent).toBe("본문");
  });

  it("Witems: no back link — the shell draws ←", () => {
    setWitemsRuntime({ apiBase: "/apps-api/chiron/", portal: document.body, setTitle: vi.fn() });
    renderPage({ back: { to: "/settings", label: "chiron 설정" } });
    expect(screen.queryByRole("link", { name: "chiron 설정" })).toBeNull();
    expect(screen.getByRole("region", { name: "슬랙 가져오기" }).firstElementChild?.textContent).toBe("본문");
  });

  it("reading keeps a readable line length in both modes", () => {
    setWitemsRuntime({ apiBase: "/apps-api/chiron/", portal: document.body, setTitle: vi.fn() });
    renderPage({ reading: true });
    expect(screen.getByRole("region").style.maxWidth).toBe("var(--reading-measure)");
  });
});
