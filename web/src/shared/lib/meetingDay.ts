/**
 * 면담 예정일 표시(R2). 예정일은 하루 단위로 "YYYY-MM-DDT00:00:00.000Z" 로 저장되므로 앞 10자가 그 날이다.
 * 지난 날은 '지남'만 붙이고 신호는 만들지 않는다. 글자는 화면 언어(한국어 "12월 1일", 영어 "Dec 1").
 */
import { getLang, t } from "@/src/shared/i18n";

function localDay(now: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

/** "12월 1일" / "Dec 1" */
export function monthDay(iso: string): string {
  const [y, m, d] = iso.slice(0, 10).split("-").map(Number);
  if (getLang() === "en") {
    return new Intl.DateTimeFormat("en-US", { timeZone: "UTC", month: "short", day: "numeric" }).format(new Date(Date.UTC(y, m - 1, d)));
  }
  return `${m}월 ${d}일`;
}

/** 예정일이 오늘(사용자 시간대)보다 앞인가. 오늘은 지난 것이 아니다. */
export function isPastDay(iso: string, now = new Date()): boolean {
  return iso.slice(0, 10) < localDay(now);
}

/** "다음 면담 12월 1일" / "다음 면담 11월 20일 · 지남" (영어 "Next 1:1 Dec 1 · past") */
export function nextMeetingText(iso: string, now = new Date()): string {
  return t(isPastDay(iso, now) ? "common.next_meeting_past" : "common.next_meeting", { day: monthDay(iso) });
}
