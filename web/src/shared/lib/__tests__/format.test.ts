import { describe, expect, it } from "vitest";
import { dayLabel, kstAgo, kstDate, kstDateTime, storedDay, storedFullDay } from "../format";

const NOW = new Date("2026-11-27T01:40:00.000Z"); // 한국 시간 11월 27일 10:40

describe("한국 시간 포매터(순간)", () => {
  it("shows dates and times in Asia/Seoul", () => {
    expect(kstDate("2026-11-27T01:40:00.000Z", NOW)).toBe("11월 27일");
    expect(kstDateTime("2026-11-27T01:40:00.000Z", NOW)).toBe("11월 27일 10:40");
    // UTC 로는 26일 15:30 이지만 한국은 27일 00:30
    expect(kstDateTime("2026-11-26T15:30:00.000Z", NOW)).toBe("11월 27일 00:30");
  });

  it("adds the year only outside this year", () => {
    expect(kstDate("2025-12-31T14:59:00.000Z", NOW)).toBe("2025년 12월 31일");
    expect(kstDate("2025-12-31T15:00:00.000Z", NOW)).toBe("1월 1일");
  });

  it("returns an empty string for bad values", () => {
    expect(kstDate("not a date", NOW)).toBe("");
    expect(kstDateTime("", NOW)).toBe("");
    expect(kstAgo("nope", NOW)).toBe("");
  });

  it.each([
    ["2026-11-27T01:39:30.000Z", "방금"],
    ["2026-11-27T01:45:00.000Z", "방금"],
    ["2026-11-27T01:35:00.000Z", "5분 전"],
    ["2026-11-26T22:40:00.000Z", "3시간 전"],
    ["2026-11-26T01:40:00.000Z", "1일 전"],
    ["2026-11-20T01:40:00.000Z", "7일 전"],
    ["2026-11-20T01:39:00.000Z", "11월 20일"],
  ])("kstAgo(%s) → %s", (instant, text) => {
    expect(kstAgo(instant, NOW)).toBe(text);
  });
});

describe("하루 단위 저장값", () => {
  it("reads the stored day without shifting the time zone", () => {
    expect(storedDay("2026-12-01T00:00:00.000Z")).toBe("12월 1일");
    expect(storedDay("2026-12-01")).toBe("12월 1일");
  });

  it("dayLabel adds the weekday of the stored day", () => {
    expect(dayLabel("2026-12-04")).toBe("12월 4일(금)");
    // UTC 자정 저장값 — 한국 시간으로 바꾸지 않으므로 요일도 그날 그대로
    expect(dayLabel("2026-12-06T00:00:00.000Z")).toBe("12월 6일(일)");
  });

  it("storedFullDay always shows the year", () => {
    expect(storedFullDay("2025-03-02T00:00:00.000Z")).toBe("2025년 3월 2일");
    expect(storedFullDay("2026-11-27")).toBe("2026년 11월 27일");
  });
});
