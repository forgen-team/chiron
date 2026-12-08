/** 이번 주(v5 ⑦) 화면의 글자 조각 — 머리 날짜, 이니셜, 챙길 사람 카드의 이유·근거 줄·'이렇게' 한 줄. */
import type { CareItem, CareReason } from "@/src/shared/api/week";
import type { TeamPromise } from "@/src/shared/api/promises";
import { getLang, t, type MessageKey } from "@/src/shared/i18n";
import { kstDate, storedDay } from "@/src/shared/lib/format";
import type { SourceMarkKind } from "@/src/shared/ui/SourceMark";

/** "YYYY-MM-DD" → "12월 2일 수요일" / "Wed, Dec 2" (시간대를 바꾸지 않는다). */
export function weekHeadDate(day: string): string {
  const [y, m, d] = day.split("-").map(Number);
  const date = new Date(Date.UTC(y, m - 1, d));
  const opts: Intl.DateTimeFormatOptions = getLang() === "en"
    ? { timeZone: "UTC", weekday: "short", month: "short", day: "numeric" }
    : { timeZone: "UTC", month: "long", day: "numeric", weekday: "long" };
  return new Intl.DateTimeFormat(getLang() === "en" ? "en-US" : "ko-KR", opts).format(date);
}

/** 아바타 글자: 한글 이름은 성을 뺀 두 글자, 그 밖은 단어 첫 글자(최대 2). */
export function initials(name: string): string {
  const s = name.trim();
  if (/^[가-힣]{3,4}$/.test(s)) { return s.slice(1, 3); }
  if (/^[가-힣]+$/.test(s)) { return s.slice(0, 2); }
  return s.split(/\s+/).map((w) => w[0] ?? "").join("").slice(0, 2).toUpperCase();
}

export interface CareLine {
  source: SourceMarkKind | null;
  text: string;
  when: string;
}

const SOURCES: readonly string[] = ["s", "g", "j", "c", "m"];
const markOf = (s: string): SourceMarkKind | null => (SOURCES.includes(s) ? s as SourceMarkKind : null);

function promiseLines(r: CareReason, p: TeamPromise, linkText: (p: TeamPromise) => string): CareLine[] {
  if (r.kind === "kudo") {
    return [{ source: markOf(r.source) ?? "m", text: t("today.care.ev.kudo", { text: p.text }), when: p.doneAt ? kstDate(p.doneAt) : "" }]; // 같은 카드의 기한(storedDay "Nov 29"/"11월 29일")과 같은 꼴(oss-r6 Y1)
  }
  const lines: CareLine[] = [{ source: "m", text: t("today.care.ev.promise", { text: p.text }), when: p.dueOn ? storedDay(p.dueOn) : "" }];
  if (p.link) { lines.push({ source: p.link.source, text: linkText(p), when: "" }); }
  return lines;
}

/** 근거 줄(최대 4): 약속 이유는 약속·붙인 키, 신호 이유는 신호의 근거 줄(이유마다 2줄까지). */
export function careLines(item: CareItem, linkText: (p: TeamPromise) => string): CareLine[] {
  const out: CareLine[] = [];
  for (const r of item.reasons) {
    if (r.promise) { out.push(...promiseLines(r, r.promise, linkText)); continue; }
    for (const b of (r.basis ?? []).slice(0, 2)) { out.push({ source: markOf(r.source), text: b, when: "" }); }
  }
  return out.slice(0, 4);
}

/** 이유 문장: 신호 제목 · 약속 문장, 오늘 1:1 이면 그 한 마디를 끝에. */
export function careWhy(item: CareItem, today: string): string {
  const parts = item.reasons.map((r) => {
    if (r.promise && r.kind === "kudo") { return t("today.care.why.kudo", { text: r.promise.text }); }
    if (r.promise) { return t("today.care.why.promise", { text: r.promise.text, date: r.promise.dueOn ? storedDay(r.promise.dueOn) : "" }); }
    return r.title ? `${r.title}.`.replace(/\.\.$/, ".") : "";
  }).filter(Boolean);
  if (item.nextMeetingAt === today) {
    parts.push(item.nextMeetingTime ? t("today.care.why.today_at", { time: item.nextMeetingTime }) : t("today.care.why.today"));
  }
  return parts.join(" ");
}

/**
 * '이렇게' 한 줄: 인정할 일이면 피드백 주는 법 메모, 그 밖은 대하는 법(잘 맞는 것) 첫 줄(근거 3개 이상인 줄만 — 서버가 고른다) → 신호의 다음 걸음 → 종류별 기본 문장.
 */
export function careNext(item: CareItem): string {
  const fallback = t(`today.care.next.${item.kind}` as MessageKey);
  if (item.kind === "kudo") { return item.feedbackNote || fallback; }
  const step = item.reasons.find((r) => r.nextStep)?.nextStep;
  return item.howTo || step || fallback;
}
