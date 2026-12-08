import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { AppProviders } from "@/src/app/App";
import { todayInput } from "@/src/pages/members/labels";
import { dayInMonth, pickDay } from "@/src/test-utils/pickDay";
import { DayField } from "../DayField";

function Harness({ initial, max, min, clearable, onChange }: { initial: string; max?: string; min?: string; clearable?: boolean; onChange: (v: string) => void }) {
  const [value, setValue] = useState(initial);
  return <DayField label="본 날" value={value} max={max} min={min} clearable={clearable} onChange={(v) => { onChange(v); setValue(v); }} />;
}

function show(props: Omit<Parameters<typeof Harness>[0], "onChange">) {
  const onChange = vi.fn();
  render(<MemoryRouter><AppProviders><Harness {...props} onChange={onChange} /></AppProviders></MemoryRouter>);
  return onChange;
}

const shift = (iso: string, days: number) => {
  const d = new Date(`${iso}T00:00:00`);
  d.setDate(d.getDate() + days);
  return todayInput(d);
};

describe("DayField", () => {
  it("width: one fixed width whether empty or filled, and a caller class does not change it", () => {
    const { container, rerender } = render(<MemoryRouter><AppProviders><DayField label="빈 칸" value="" onChange={() => {}} className="sm:col-span-2" /></AppProviders></MemoryRouter>);
    const box = () => container.querySelector(".fg-date")!.parentElement!;
    expect(box()).toHaveClass("w-48", "sm:col-span-2");
    rerender(<MemoryRouter><AppProviders><DayField label="빈 칸" value="2026-11-27" onChange={() => {}} className="sm:col-span-2" /></AppProviders></MemoryRouter>);
    expect(box()).toHaveClass("w-48");
  });

  it("max: days after max are switched off in the calendar and picking one does nothing; an earlier day is taken", async () => {
    const today = todayInput();
    const onChange = show({ initial: today, max: today });
    await pickDay(screen.getByLabelText("본 날"), shift(today, 1));
    expect(onChange).not.toHaveBeenCalled();
    const after = document.querySelector(`[data-date-picker-date="${shift(today, 1)}"]`);
    expect(after).toHaveAttribute("aria-disabled", "true");
    expect(document.querySelector(`[data-date-picker-date="${today}"]`)).not.toHaveAttribute("aria-disabled", "true");
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    const before = shift(today, -1);
    await pickDay(screen.getByLabelText("본 날"), before);
    expect(onChange).toHaveBeenCalledWith(before);
  });

  it("min: days before min are switched off in the calendar", async () => {
    const min = dayInMonth(0, 10);
    show({ initial: dayInMonth(0, 15), min });
    fireEvent.click(screen.getByLabelText("본 날"));
    await waitFor(() => expect(document.querySelector(`[data-date-picker-date="${dayInMonth(0, 9)}"]`)).toHaveAttribute("aria-disabled", "true"));
    expect(document.querySelector(`[data-date-picker-date="${min}"]`)).not.toHaveAttribute("aria-disabled", "true");
  });

  it("clearable: '날짜 지우기' empties the value", () => {
    const onChange = show({ initial: "2026-11-02", clearable: true });
    fireEvent.click(screen.getByRole("button", { name: "날짜 지우기" }));
    expect(onChange).toHaveBeenCalledWith("");
    expect(screen.queryByRole("button", { name: "날짜 지우기" })).not.toBeInTheDocument();
  });
});

describe("DayField is the only date field", () => {
  it("no screen uses the kit DateField directly — DayField sets one width for every date field", () => {
    const files = import.meta.glob(["/src/**/*.tsx", "!/src/**/__tests__/**", "!/src/shared/ui/DayField.tsx"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;
    const direct = Object.entries(files).filter(([, src]) => /<DateField\b/.test(src)).map(([path]) => path);
    expect(Object.keys(files).length).toBeGreaterThan(20);
    expect(direct).toEqual([]);
  });
});
