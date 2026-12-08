import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it } from "vitest";
import { forgetSection, rememberSection } from "@/src/app/sections";
import { PathBar } from "@/src/pages/members/MemberFrame";
import { citeLine } from "@/src/pages/members/feedbackText";
import { StateChart } from "@/src/pages/state/StateChart";
import type { Timeline } from "@/src/shared/api/state";
import { setLang } from "@/src/shared/i18n";
import { paren, quoted } from "../quote";

/** oss-r6 모양 항목(Y3·Y5·Y11) 회귀 — 따옴표·괄호 앞 공백, 위 줄 중복, 차트 축 이름과 눈금 간격. */

afterEach(() => setLang("ko"));

describe("인용·괄호(Y3)", () => {
  it("영어는 “…”와 괄호 앞 한 칸, 한국어는 「…」와 붙인 괄호", () => {
    expect(quoted("Alex worked on it", "en")).toBe("“Alex worked on it”");
    expect(paren("Observed behavior · Caution", "en")).toBe(" (Observed behavior · Caution)");
    expect(quoted("일을 먼저 정리해 왔다", "ko")).toBe("「일을 먼저 정리해 왔다」");
    expect(paren("행동 관찰 · 주의할 점", "ko")).toBe("(행동 관찰 · 주의할 점)");
  });

  it("피드백 초안 근거 줄도 화면 언어의 인용 표시를 쓴다", () => {
    const item = { situation: "", behavior: "", impact: "",
      evidence: [{ evidenceId: "e1", axisLabel: "Intake", observedAt: "2026-11-12T00:00:00.000Z", mode: "did" as const, grade: "G1" as const, quote: "Brought seven questions" }] };
    setLang("en");
    const en = citeLine(item as never)[0];
    expect(en).toMatch(/“Brought seven questions”$/);
    expect(en).not.toMatch(/[「」]/);
    setLang("ko");
    expect(citeLine(item as never)[0]).toMatch(/「Brought seven questions」$/);
  });
});

describe("위 줄(Y5)", () => {
  const renderBar = (from: string, step?: string) => {
    // 들어온 구역은 문서 안 기억(sections.ts, 감사 r6 Y4) — 앱 안에서 그 구역을 거쳐 온 것과 같게 둔다.
    forgetSection();
    rememberSection(from, "");
    return render(<MemoryRouter><PathBar name="Alex Kim" tab="oo" step={step} /></MemoryRouter>);
  };

  it.each(["en", "ko"] as const)("%s: 1:1 구역에서 연 1:1 탭은 '1:1'을 한 번만 보인다", (lang) => {
    setLang(lang);
    renderBar("/oos", lang === "en" ? "Prepare" : "준비");
    const where = screen.getByRole("navigation");
    const items = within(where).getAllByRole("listitem").map((li) => li.textContent).filter((x) => x !== "›");
    expect(items).toEqual(["1:1", "Alex Kim", lang === "en" ? "Prepare" : "준비"]);
    expect(where.textContent!.match(/1:1/g)).toHaveLength(1);
  });

  it("단계가 없으면 이름 칸이 지금 위치(aria-current)", () => {
    setLang("en");
    renderBar("/oos");
    expect(screen.getByText("Alex Kim")).toHaveAttribute("aria-current", "page");
  });

  it("다른 구역에서 왔으면 탭 칸은 그대로 남는다", () => {
    setLang("en");
    renderBar("/");
    const items = within(screen.getByRole("navigation")).getAllByRole("listitem").map((li) => li.textContent).filter((x) => x !== "›");
    expect(items).toEqual(["This week", "Alex Kim", "1:1"]);
  });

  it.each([["en", "/", "This week"], ["ko", "/", "이번 주"], ["en", "/oos", "1:1"], ["ko", "/settings", "연결"]] as const)(
    "%s %s: 위 줄 전체에서 구역 이름은 한 번만 — 경로 첫 칸이 곧 돌아가는 링크(oss-r7 README 검수)", (lang, from, label) => {
      setLang(lang);
      const { container } = renderBar(from);
      const bar = container.firstElementChild as HTMLElement;
      expect(bar.textContent!.split(label)).toHaveLength(2);
      const back = within(bar).getByRole("link", { name: lang === "en" ? `Back to ${label}` : `${label} 화면으로 돌아가기` });
      expect(back).toHaveAttribute("href", from);
      expect(within(bar).getAllByRole("link")).toHaveLength(1);
    });
});

describe("상태 흐름 차트(Y11)", () => {
  const point = (id: string, at: string, level: number) => ({ checkId: id, at, level });
  const TIMELINE = {
    from: "2026-10-01T00:00:00.000Z", to: "2026-12-01T00:00:00.000Z", notice: "", turns: [],
    series: ["st_motivation", "st_engagement", "st_stress"].map((axis, i) => ({ axis, label: axis, trendLine: true, unknown: [],
      segments: [{ points: [point(`${axis}-a`, "2026-10-02T00:00:00.000Z", 3), point(`${axis}-b`, "2026-11-20T00:00:00.000Z", 1 + i)], ewma: [] }] })),
    events: [
      { kind: "intervention", id: "a1", from: "2026-10-02T00:00:00.000Z", to: "", text: "Action" },
      { kind: "interruption", id: "i1", from: "2026-10-01T00:00:00.000Z", to: "", text: "On call" },
    ],
  } as unknown as Timeline;

  it.each(["en", "ko"] as const)("%s: 줄 이름은 눈금·표시와 다른 줄(머리 줄)에 있어 'Motivation3'처럼 붙지 않는다", (lang) => {
    setLang(lang);
    const { container } = render(<StateChart timeline={TIMELINE} axes={["st_motivation", "st_engagement", "st_stress"]} showActions showEvents />);
    const rows = [...container.querySelectorAll("svg > g")].filter((g) => g.querySelector("[data-row-name]"));
    expect(rows.length).toBe(5); // 축 3 + 사건 2
    for (const g of rows) {
      const name = g.querySelector("[data-row-name]")!;
      const nameY = Number(name.getAttribute("y"));
      const others = [...g.querySelectorAll("text")].filter((el) => el !== name && !el.closest("title"));
      expect(others.length).toBeGreaterThan(0);
      // 이름(글자 높이 12px, 가운데 맞춤) 아래로 최소 한 줄(12px) 떨어진다.
      for (const el of others) { expect(Number(el.getAttribute("y")) - nameY).toBeGreaterThanOrEqual(12); }
    }
    // 이름은 위 줄의 마지막 눈금("1")보다 자기 줄의 첫 눈금("5")에 더 가깝다 — 어느 줄 이름인지 헷갈리지 않게.
    const axisRows = rows.filter((g) => g.querySelector("[data-level-tick]"));
    for (let i = 1; i < axisRows.length; i++) {
      const ys = (g: Element) => [...g.querySelectorAll("[data-level-tick]")].map((el) => Number(el.getAttribute("y")));
      const nameY = Number(axisRows[i].querySelector("[data-row-name]")!.getAttribute("y"));
      expect(nameY - Math.max(...ys(axisRows[i - 1]))).toBeGreaterThan(Math.min(...ys(axisRows[i])) - nameY);
    }
  });
});
