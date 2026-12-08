import type { Meeting, MeetingView } from "@/src/shared/api/meetings";
import { getLang, t } from "@/src/shared/i18n";

/** 1:1 3단계(주소 ?step=): 준비 · 진행 · 후속(v5 시안). */
export type Step = "prep" | "run" | "follow";

export const STEPS: Step[] = ["prep", "run", "follow"];

/** 단계 이름 — 읽을 때 지금 언어로(getter). */
export const STEP_LABEL: Record<Step, string> = {
  get prep() { return t("meetings.step.prep"); },
  get run() { return t("meetings.step.run"); },
  get follow() { return t("meetings.step.follow"); },
};

/** 옛 주소 값(기록 record·후보 확인 review)도 받는다 — 옛 링크·북마크가 깨지지 않게. */
const LEGACY: Record<string, Step> = { record: "run", review: "follow" };

/**
 * 면담 상태로 정한 지금 단계: 준비 중(planned) → 준비, 그 밖(마친 held·닫은 recorded) → 후속.
 * 1:1 마치기가 held 로 바꾸고 후속으로 가므로, 마친 1:1 은 추출 전이어도 후속(후보 뽑기 버튼이 거기 있다).
 */
export function reachedStep(m: Meeting): Step {
  return m.status === "planned" ? "prep" : "follow";
}

/** 주소의 ?step= 이 올바르면 그 단계(옛 값은 새 값으로), 아니면 면담 상태의 기본 단계. */
export function stepOf(value: string | null, m: Meeting): Step {
  if (value && LEGACY[value]) { return LEGACY[value]; }
  return STEPS.find((s) => s === value) ?? reachedStep(m);
}

/** 확인 안 한 후보 수(근거 후보 + 상태 후보). */
export function pendingCount(view: MeetingView): number {
  return view.candidates.filter((c) => c.state === "pending").length + view.stateCandidates.filter((c) => c.state === "pending").length;
}

/** 단계마다 끝났는가(✓): 지금 단계 앞은 끝남, 닫았고(recorded) 후보를 모두 확인했으면 셋 다 끝남. */
export function stepDone(step: Step, view: MeetingView): boolean {
  const m = view.meeting;
  const allDone = m.status === "recorded" && pendingCount(view) === 0;
  return allDone || STEPS.indexOf(step) < STEPS.indexOf(reachedStep(m));
}

const WEEKDAYS = ["일", "월", "화", "수", "목", "금", "토"];

/** 하루 단위 저장값 → "12/3(수)" / "Wed 12/3"(제목 조각, 시간대를 바꾸지 않는다). 팀원 화면도 쓴다. */
export function shortDay(day: string): string {
  const [y, m, d] = day.slice(0, 10).split("-").map(Number);
  const date = new Date(Date.UTC(y, m - 1, d));
  const weekday = getLang() === "en"
    ? new Intl.DateTimeFormat("en-US", { timeZone: "UTC", weekday: "short" }).format(date)
    : WEEKDAYS[date.getUTCDay()];
  return t("meetings.day", { m, d, weekday });
}

/** 면담 날짜 글자: 면담한 날, 없으면 예정일, 둘 다 없으면 null. */
export function meetingDayOf(m: Meeting): string | null {
  const day = m.heldAt ?? m.scheduledAt;
  return day ? shortDay(day) : null;
}

/** 1:1 마치기의 면담한 날: 정해 둔 날이 오늘이거나 지났으면 그날, 아니면(없거나 앞날) 오늘. */
export function finishDay(m: Pick<Meeting, "scheduledAt">, today: string): string {
  const planned = m.scheduledAt?.slice(0, 10);
  return planned && planned <= today ? planned : today;
}

/** 지금 검색값에서 step 을 바꾸고 시트·인쇄 키를 뺀 주소. */
export function stepHref(pathname: string, search: string, step: Step): string {
  const params = new URLSearchParams(search);
  params.delete("pick");
  params.delete("print");
  params.delete("feedback");
  params.set("step", step);
  return `${pathname}?${params.toString()}`;
}
