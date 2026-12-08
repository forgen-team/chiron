import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, describe, expect, it } from "vitest";
import { DemoBadge } from "@/src/app/ClaudeStatusBanner";
import { portraitMeta } from "@/src/pages/members/Portrait";
import { checkLine } from "@/src/pages/state/labels";
import type { PortraitItem, PortraitSummary } from "@/src/shared/api/portrait";
import type { StateCheck } from "@/src/shared/api/state";
import { guessLang, setLang } from "@/src/shared/i18n";
import { dictionaries } from "@/src/shared/i18n/dict";
import { quoted } from "../quote";

/** oss-r7 모양 항목(M1·M2·M3·M5·M6) 회귀. */

afterEach(() => {
  setLang("ko");
  document.documentElement.removeAttribute("data-server-lang");
  window.localStorage.removeItem("chiron.lang");
});

const label = (id: string, text: string): PortraitItem => ({
  id, axisKey: id, axisLabel: id, text, origin: "ai", editedAt: null, confidence: "medium", evidenceCount: 2, evidence: [], basis: null,
} as unknown as PortraitItem);

describe("목록 행 칩·한 줄(M1)", () => {
  it("1:1·팀원 목록의 칩·문장은 자르지 않고 줄을 바꾼다(팀 한눈에와 같은 모양)", () => {
    const summary: PortraitSummary = { memberId: "m1", line: "Answers questions in a batch the next morning, after thinking alone", labels: [label("a", "Answers in writing"), label("b", "Thinks alone first")] };
    render(<div>{portraitMeta("Held · 3 topics", summary)}</div>);
    const line = document.querySelector("[data-portrait-line]")!;
    expect(line.className).toMatch(/\bflex-wrap\b/);
    expect(line.className).not.toMatch(/\boverflow-hidden\b/);
    expect(screen.getByText(/Answers questions in a batch/).className).not.toMatch(/\btruncate\b/);
    expect(screen.getByText("Held · 3 topics").className).not.toMatch(/\btruncate\b/);
  });
});

describe("예시 팀 태그(M2)", () => {
  it("태그는 문장 앞 인라인 — 같은 문단 안에서 함께 흐른다", () => {
    const client = new QueryClient();
    client.setQueryData(["status"], { demo: true, claude: { ready: false } });
    setLang("en");
    render(<QueryClientProvider client={client}><DemoBadge /></QueryClientProvider>);
    const note = screen.getByRole("note", { name: "Example mode" });
    expect(note.tagName).toBe("P");
    expect(note.className).not.toMatch(/\bflex\b/);
    expect(note).toHaveTextContent(/^Example team\s*Just looking around/);
  });
});

describe("첫 그림 언어(M3)", () => {
  it("서버가 심은 data-server-lang 이 지난번 값·브라우저 언어보다 먼저", () => {
    window.localStorage.setItem("chiron.lang", "ko");
    document.documentElement.setAttribute("data-server-lang", "en");
    expect(guessLang()).toBe("en");
    expect(guessLang("ko")).toBe("en");
  });

  it("표시가 없으면(Witems 셸·개발 서버) 예전처럼 지난번 값 → fallback", () => {
    window.localStorage.setItem("chiron.lang", "en");
    expect(guessLang("ko")).toBe("en");
    window.localStorage.removeItem("chiron.lang");
    expect(guessLang("ko")).toBe("ko");
  });
});

describe("슬랙 설치 안내(M5)", () => {
  it("토큰 형식·범위는 1단계(b·d)에서만 — 2단계는 다시 말하지 않는다", () => {
    for (const lang of ["en", "ko"] as const) {
      const d = dictionaries[lang] as Record<string, string>;
      const all = ["guide0", "guide0_app", "guide0_scope", "guide0_install", "guide0_copy", "guide1", "guide1_file", "guide1_env", "guide2"]
        .map((k) => d[`settings.slack.${k}`]);
      expect(all.filter((s) => s.includes("{token}") || s.includes("xoxp"))).toHaveLength(1);
      expect(all.filter((s) => s.includes("search:read") || s.includes("{search}"))).toHaveLength(1);
      expect(d["settings.slack.guide1"]).not.toMatch(/xoxp|\{token\}|search:read|users:read/);
    }
  });
});

describe("체크 기록 따옴표(M6)", () => {
  const check = (basisNote: string): StateCheck => ({
    id: "c1", memberId: "m1", axisKey: "st_stress", observedAt: "2026-11-24T00:00:00.000Z", level: 2, basisNote, basisMode: "said",
    sourceKind: "meeting", sourceId: null, candidateId: null, supersedesId: null, overrideReason: null, excludedAt: null, excludeReason: null, createdAt: "2026-11-24T00:00:00.000Z",
  } as unknown as StateCheck);

  it("이미 따옴표가 든 문장엔 바깥 인용을 겹치지 않는다", () => {
    expect(quoted(`Answered "This month I have some room"`, "en")).toBe(`Answered "This month I have some room"`);
    expect(quoted(`"이번 달은 여유 있는 편이에요"라고 답함`, "ko")).toBe(`"이번 달은 여유 있는 편이에요"라고 답함`);
    expect(quoted("Said they skipped lunch", "en")).toBe("“Said they skipped lunch”");
    expect(quoted("It's fine", "en")).toBe("“It's fine”");
  });

  it("체크 기록 줄: en “…” (They said) / ko 「…」(본인이 말함), 안쪽 따옴표가 있으면 바깥 없음", () => {
    setLang("en");
    expect(checkLine(check(`Answered "This month I have some room"`))).toMatch(/ Answered "This month I have some room" \(They said\)$/);
    expect(checkLine(check("Said they skipped lunch"))).toMatch(/ “Said they skipped lunch” \(They said\)$/);
    setLang("ko");
    expect(checkLine(check(`"이번 달은 여유 있는 편이에요"라고 답함`))).toMatch(/ "이번 달은 여유 있는 편이에요"라고 답함\(본인이 말함\)$/);
    expect(checkLine(check("장애 당번 겹침"))).toMatch(/ 「장애 당번 겹침」\(본인이 말함\)$/);
  });
});
