import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { AppProviders } from "@/src/app/App";
import { SwitchRow } from "../SwitchRow";

// 키트 Switch 는 width:100% 라 레이블을 좁은 칸으로 밀어 "Write with / AI" 처럼 꺾였다(qa #132).
// 레이블이 남은 폭을 쓰고(flex-1), 스위치는 제 폭만 쓰는 칸(shrink-0)에 든다.
describe("SwitchRow", () => {
  it("gives the label the free width and keeps the switch in its own fixed cell", () => {
    render(<MemoryRouter><AppProviders><SwitchRow label="Write with AI" checked={false} onChange={() => undefined} /></AppProviders></MemoryRouter>);
    const sw = screen.getByRole("switch", { name: "Write with AI" });
    const label = screen.getByText("Write with AI");
    expect(label).toHaveClass("flex-1", "min-w-0");
    const cell = label.nextElementSibling as HTMLElement;
    expect(cell).toHaveClass("shrink-0");
    expect(cell.contains(sw)).toBe(true);
  });
});
