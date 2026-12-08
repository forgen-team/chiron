import { render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, describe, expect, it } from "vitest";
import { setLang } from "@/src/shared/i18n";
import { StateCheckForm } from "../StateCheckForm";

/**
 * 기록 화면 오른쪽의 좁은 상태 체크 칸(2라운드 U4·3라운드 N3): 이름이 고정 폭 칸에 끼어 "Motivatio/n" 으로 끊기고,
 * 1~5 버튼이 이름 옆에서 두 줄로 꺾이고, 긴 예시 자리표시가 잘렸다.
 * 이제 값 하나 = 이름 줄(1·5 뜻 포함) → 버튼 줄 → 근거 칸. 예시는 자리표시가 아니라 설명에 한 번.
 */
function renderForm(variant?: "sheet") {
  const client = new QueryClient();
  return render(
    <QueryClientProvider client={client}>
      <StateCheckForm memberId="01M" sourceKind="meeting" sourceId="m1" variant={variant} formId="f" primary={false} />
    </QueryClientProvider>,
  );
}

describe("state check cells", () => {
  afterEach(() => setLang("ko"));

  it.each([undefined, "sheet" as const])("English %s: the axis name has its own line, not a fixed-width cell", (variant) => {
    setLang("en");
    renderForm(variant);
    for (const name of ["Stress", "Motivation", "Energy", "Engagement"]) {
      const label = screen.getByText(name, { selector: "span" });
      expect(label.className).not.toMatch(/\bw-\d/);
      // 이름 줄은 버튼 묶음(fieldset)과 형제 — 같은 flex 줄에 끼지 않는다.
      const row = label.parentElement!.parentElement!;
      expect(within(row).getByRole("group", { name: `${name} level` }).parentElement).toBe(row);
    }
    expect(screen.getByText("1 Little drive to do it · 5 Keen to do it")).toBeInTheDocument();
  });

  it("the note placeholder is short; the example is in the description", () => {
    setLang("en");
    renderForm();
    for (const box of screen.getAllByPlaceholderText("What you saw or heard")) {
      expect(box).toBeInTheDocument();
    }
    expect(screen.getByText(/Evidence e\.g\. 'incident duty' at the daily/)).toBeInTheDocument();
  });
});
