/**
 * 화면에 보이는 날짜·시각 문구. 두 종류를 함수 이름으로 나눈다 — 섞지 말 것.
 *
 * 1. 순간(instant): 서버가 준 시각(createdAt·lastUsedAt·startedAt 처럼 "2026-11-27T01:40:00.000Z").
 *    한국 시간(Asia/Seoul)으로 바꿔 보인다 → kstDate · kstDateTime · kstAgo.
 *    "UTC" 를 붙인 원문(slice(0, 16))을 화면에 그대로 내보내지 않는다.
 * 2. 하루 단위 저장값(day): 면담 예정일처럼 날짜만 뜻하는 값. 서버는 그날의 UTC 자정("…T00:00:00.000Z")으로 저장하므로
 *    시간대를 바꾸면 하루가 밀릴 수 있다 → 앞 10자를 그대로 읽는 storedDay(= meetingDay.monthDay 규칙).
 *
 * 글자는 화면 언어(getLang)를 따른다: 한국어는 "11월 27일", 영어는 Intl(en-US)로 "Nov 27". 시간대는 언어와 무관하게 Asia/Seoul.
 */
import { getLang, t } from "@/src/shared/i18n";
import { monthDay } from "./meetingDay";

const TIME_ZONE = "Asia/Seoul";
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
/** 이보다 오래되면 kstAgo 는 "n일 전" 대신 날짜를 보인다. */
const AGO_DAYS = 7;

const partsFormat = new Intl.DateTimeFormat("ko-KR", {
  timeZone: TIME_ZONE, year: "numeric", month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
});

interface KstParts { year: number; month: number; day: number; time: string }

function kstParts(instant: string | Date): KstParts | null {
  const date = typeof instant === "string" ? new Date(instant) : instant;
  if (Number.isNaN(date.getTime())) { return null; }
  const get = (type: Intl.DateTimeFormatPartTypes) => partsFormat.formatToParts(date).find((p) => p.type === type)?.value ?? "";
  // 일부 ICU 는 h23 자정을 "24" 로 낸다.
  const hour = get("hour") === "24" ? "00" : get("hour");
  return { year: Number(get("year")), month: Number(get("month")), day: Number(get("day")), time: `${hour}:${get("minute")}` };
}

/** 영어 날짜 글자 — 날짜 부분(y·m·d)만 UTC 로 그려 시간대가 다시 밀지 않게 한다. */
function enDay(year: number, month: number, day: number, withYear: boolean): string {
  return new Intl.DateTimeFormat("en-US", { timeZone: "UTC", month: "short", day: "numeric", ...(withYear ? { year: "numeric" } : {}) })
    .format(new Date(Date.UTC(year, month - 1, day)));
}

/** "11월 27일" / "Nov 27" — 올해(한국 시간)가 아니면 "2025년 11월 27일" / "Nov 27, 2025". 잘못된 값은 빈 문자열. */
export function kstDate(instant: string | Date, now: Date = new Date()): string {
  const p = kstParts(instant);
  if (!p) { return ""; }
  const withYear = p.year !== kstParts(now)?.year;
  if (getLang() === "en") { return enDay(p.year, p.month, p.day, withYear); }
  return `${withYear ? `${p.year}년 ` : ""}${p.month}월 ${p.day}일`;
}

/** "11월 27일 10:40" (한국 시간, 24시간제). */
export function kstDateTime(instant: string | Date, now: Date = new Date()): string {
  const p = kstParts(instant);
  if (!p) { return ""; }
  return `${kstDate(instant, now)} ${p.time}`;
}

/** "14:00" (한국 시간, 24시간제). 잘못된 값은 빈 문자열. */
export function kstTime(instant: string | Date): string {
  return kstParts(instant)?.time ?? "";
}

/** "방금" · "n분 전" · "n시간 전" · "n일 전"(영어 "just now" · "5 minutes ago" …), 7일 넘으면 kstDate. 앞으로의 시각(시계 차이)도 "방금". */
export function kstAgo(instant: string | Date, now: Date = new Date()): string {
  const date = typeof instant === "string" ? new Date(instant) : instant;
  if (Number.isNaN(date.getTime())) { return ""; }
  const elapsed = now.getTime() - date.getTime();
  if (elapsed < MINUTE) { return t("common.date.just_now"); }
  if (elapsed < HOUR) { return t("common.date.minutes_ago", { count: Math.floor(elapsed / MINUTE) }); }
  if (elapsed < DAY) { return t("common.date.hours_ago", { count: Math.floor(elapsed / HOUR) }); }
  return elapsed <= AGO_DAYS * DAY ? t("common.date.days_ago", { count: Math.floor(elapsed / DAY) }) : kstDate(date, now);
}

/** 하루 단위 저장값("2026-12-01T00:00:00.000Z" 또는 "2026-12-01") → "12월 1일" / "Dec 1". 시간대를 바꾸지 않는다. */
export function storedDay(day: string): string {
  return monthDay(day);
}

const WEEKDAYS = ["일", "월", "화", "수", "목", "금", "토"];

/** 하루 단위 저장값 → "12월 4일(금)" / "Fri, Dec 4". 요일이 중요한 곳(배분 범위·공휴일·방해 요인)용. 시간대를 바꾸지 않는다. */
export function dayLabel(day: string): string {
  const date = new Date(`${day.slice(0, 10)}T00:00:00Z`);
  if (getLang() === "en") {
    return `${new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short" }).format(date)}, ${storedDay(day)}`;
  }
  return `${storedDay(day)}(${WEEKDAYS[date.getUTCDay()]})`;
}

/** 하루 단위 저장값 → "2025년 3월 2일" / "Mar 2, 2025"(함께 일한 시작일처럼 연도가 늘 필요한 날). 시간대를 바꾸지 않는다. */
export function storedFullDay(day: string): string {
  const [y, m, d] = day.slice(0, 10).split("-").map(Number);
  if (getLang() === "en") { return enDay(y, m, d, true); }
  return `${y}년 ${m}월 ${d}일`;
}
