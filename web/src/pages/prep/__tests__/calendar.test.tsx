import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { AppProviders } from "@/src/app/App";
import { PrepSchedule } from "../PrepSchedule";

function show(calendar: { start: string; end: string; conflict: boolean } | null, scheduledAt: string) {
  return render(<MemoryRouter><AppProviders><PrepSchedule memberId="01M" scheduledAt={scheduledAt} calendar={calendar} /></AppProviders></MemoryRouter>);
}

describe("면담 날짜 + 캘린더 1:1", () => {
  it("shows the 1:1 time next to the day the calendar filled", () => {
    show({ start: "2099-12-02T05:00:00.000Z", end: "2099-12-02T05:30:00.000Z", conflict: false }, "2099-12-02T00:00:00.000Z");
    expect(screen.getByTestId("prep-scheduled")).toHaveTextContent("12월 2일 · 캘린더 14:00");
    expect(screen.queryByTestId("prep-calendar-conflict")).not.toBeInTheDocument();
  });

  it("keeps the day a person set and only marks the different 1:1", () => {
    show({ start: "2099-12-02T05:00:00.000Z", end: "2099-12-02T05:30:00.000Z", conflict: true }, "2099-12-04T00:00:00.000Z");
    expect(screen.getByTestId("prep-scheduled")).toHaveTextContent("12월 4일");
    expect(screen.getByTestId("prep-scheduled")).not.toHaveTextContent("캘린더");
    expect(screen.getByTestId("prep-calendar-conflict")).toHaveTextContent(/^캘린더 일정 (2099년 )?12월 2일 14:00과 달라요 · 정한 날짜를 지켜요$/);
  });
});
