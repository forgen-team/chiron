import { fireEvent, screen, waitFor, within } from "@testing-library/react";

/**
 * 킷 DateField(공용 DayField)에서 날짜 하나 고르기: 칸 버튼을 눌러 달력을 열고, 그 달이 보일 때까지
 * 이전·다음 달로 넘긴 뒤 그 날을 누른다. iso = "YYYY-MM-DD". 달력은 고르면 닫힌다.
 */
export async function pickDay(trigger: HTMLElement, iso: string) {
  fireEvent.click(trigger);
  const pop = await waitFor(() => {
    const dialogs = screen.getAllByRole("dialog").filter((d) => d.querySelector("[data-date-picker-date]"));
    if (dialogs.length === 0) { throw new Error("date popover not open"); }
    return dialogs[dialogs.length - 1];
  });
  const target = iso.slice(0, 7);
  for (let i = 0; i < 1200; i += 1) {
    const cells = pop.querySelectorAll<HTMLElement>("[data-date-picker-date]");
    // 달력 칸에는 앞뒤 달 날도 섞이므로 가운데 칸으로 지금 보이는 달을 본다.
    const shown = (cells[Math.floor(cells.length / 2)]?.getAttribute("data-date-picker-date") ?? "").slice(0, 7);
    if (shown === target) { break; }
    fireEvent.click(within(pop).getByRole("button", { name: shown < target ? /다음 달|Next month/ : /이전 달|Previous month/ }));
  }
  const cell = pop.querySelector<HTMLElement>(`[data-date-picker-date="${iso}"]`);
  if (!cell) { throw new Error(`no day ${iso} in the date popover`); }
  fireEvent.click(cell);
}

/** 오늘 기준 offset 달 뒤(음수면 앞) 그 달 day 일 "YYYY-MM-DD"(브라우저 시간대) — 달력을 몇 번만 넘기도록 가까운 날을 쓴다. */
export function dayInMonth(offset: number, day: number, now = new Date()): string {
  const d = new Date(now.getFullYear(), now.getMonth() + offset, day);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}
