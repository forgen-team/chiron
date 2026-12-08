/** 오늘 화면의 짧은 날짜 글자(시안 "11/20", "12/3(수)" — 영어 "12/3 Thu"). */
import { getLang, type MessageKey, type Params } from "@/src/shared/i18n";

const WEEKDAYS = ["일", "월", "화", "수", "목", "금", "토"];

const enWeekday = new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short" });

const seoulFormat = new Intl.DateTimeFormat("ko-KR", { timeZone: "Asia/Seoul", month: "numeric", day: "numeric" });

/** 하루 단위 저장값(면담 예정일 "2026-11-20T00:00:00.000Z") → "11/20". 시간대를 바꾸지 않는다. */
export function slashDay(day: string): string {
  const [, m, d] = day.slice(0, 10).split("-").map(Number);
  return `${m}/${d}`;
}

/** 하루 단위 저장값 → "12/3(수)" / "12/3 Thu"(서버 today-cards 의 screen.today.day_weekday 와 같은 꼴). */
export function slashDayWeek(day: string): string {
  const [y, m, d] = day.slice(0, 10).split("-").map(Number);
  const date = new Date(Date.UTC(y, m - 1, d));
  if (getLang() === "en") { return `${m}/${d} ${enWeekday.format(date)}`; }
  return `${m}/${d}(${WEEKDAYS[date.getUTCDay()]})`;
}

/** 서버 시각(createdAt·archivedAt) → 한국 시간 "11/25". 잘못된 값은 빈 문자열. */
export function kstSlashDay(instant: string): string {
  const date = new Date(instant);
  if (Number.isNaN(date.getTime())) { return ""; }
  const parts = seoulFormat.formatToParts(date);
  const get = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value ?? "";
  return `${get("month")}/${get("day")}`;
}

type Translate = (key: MessageKey, params?: Params) => string;

/** 1:1 한 줄의 준비 개수 "2 topics · 1 to learn" — 칸마다 사전 복수형(1 이면 단수). open 을 주면 "· 1 open promise" 까지. */
export function ooCounts(t: Translate, c: { topics: number; learn: number; open?: number }): string {
  const topics = t("today.oo.topics", { count: c.topics });
  const learn = t("today.oo.learn", { count: c.learn });
  return c.open === undefined
    ? t("app.oos.agenda", { topics, learn })
    : t("today.oo.meta", { topics, learn, open: t("today.oo.open", { count: c.open }) });
}
