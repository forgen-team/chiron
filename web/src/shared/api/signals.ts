import { withoutPending } from "@/src/shared/lib/pendingDeletes";
import { apiGet, apiPost } from "./client";
import type { Confidence } from "./team";

/** 서버 store.SignalView. 근거 줄·다음 행동은 규칙이 만든 글 그대로 — 점수·순위 없음. */
export interface Signal {
  id: string;
  memberId: string;
  memberName: string;
  rule: string;
  ruleLabel: string;
  title: string;
  basis: string[];
  nextStep: string;
  occurredAt: string;
  state: "open" | "snoozed" | "dismissed" | "resolved";
  /** "다룸"(delay_streak) / "확인함"(stress_new), 그 밖 규칙은 null */
  ackLabel: string | null;
  /** 같은 팀원·같은 규칙에서 지난번 넘긴 이유 */
  previousDismissReason: string | null;
}

/** 근거 후보 출처. check = 판단 점검에서 '근거 후보로 넣기'로 만든 슬랙 후보. */
export type CandidateSource = "meeting" | "slack" | "rehearsal" | "check";

/** 확인 안 한 근거 후보·상태 후보 수(팀원별, 오늘 ①). 상태 후보는 면담에서 나오므로 meeting 에 센다. */
export interface CandidateCount {
  memberId: string;
  memberName: string;
  total: number;
  bySource: Record<CandidateSource, number>;
}

/** 결과 기다리는 연습(가능한 반응까지 만들고 결과를 아직 안 적음, 오늘 ④). */
export interface WaitingRehearsal {
  rehearsalId: string;
  memberId: string;
  memberName: string;
  situation: string;
  createdAt: string;
}

export interface PlannedMeetingView {
  meetingId: string;
  memberId: string;
  memberName: string;
  scheduledAt: string | null;
  createdAt: string;
  /** 캘린더 1:1(캘린더 연결)이 붙어 있고 면담 날짜가 그 일정 날짜일 때만: 일정 시작·끝(서버 시각) */
  calendarStart?: string;
  calendarEnd?: string;
}

export interface TodayView {
  signals: Signal[];
  more: { memberId: string; memberName: string; hidden: number }[];
  /** 상태 체크가 오래됐어요(O17, 오늘 ⑤). lastCheckAt·days 가 null 이면 아직 체크가 없다 */
  quiet: { memberId: string; memberName: string; text: string; lastCheckAt: string | null; days: number | null }[];
  archived: { memberId: string; memberName: string; archivedAt: string; days: number }[];
  /** 준비한(planned) 면담 — 날짜가 오늘 이후면 다가오는 면담, 아니면 기록 안 한 면담(splitPlanned) */
  planned: PlannedMeetingView[];
  coverage: { memberId: string; memberName: string; axes: { key: string; label: string; confidence: Confidence }[] }[];
  candidates: CandidateCount[];
  waiting: WaitingRehearsal[];
}

/** YYYY-MM-DD(로컬 날짜) — 저장값이 날짜만이든 시각이든 앞 10자. */
function dayOf(value: string): string {
  return value.slice(0, 10);
}

function localToday(now: Date): string {
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, "0");
  const d = String(now.getDate()).padStart(2, "0");
  return `${y}-${m}-${d}`;
}

/**
 * 준비한 면담 나누기(서버 today-cards 와 같은 규칙): 날짜가 오늘보다 뒤면 다가오는 면담, 날짜가 없거나 오늘·지난 날이면 기록 안 한 면담.
 * 캘린더 1:1 날짜인 면담은 하루 전부터 일정이 끝날 때까지 다가오는 면담, 끝난 뒤에 기록 안 한 면담 — 그 전에는 어디에도 없다.
 */
export function splitPlanned(planned: PlannedMeetingView[], now = new Date()): { unrecorded: PlannedMeetingView[]; upcoming: PlannedMeetingView[] } {
  const today = localToday(now);
  const tomorrow = localToday(new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1));
  const unrecorded: PlannedMeetingView[] = [];
  const upcoming: PlannedMeetingView[] = [];
  for (const p of planned) {
    if (p.calendarEnd && p.scheduledAt !== null) {
      if (now.getTime() >= new Date(p.calendarEnd).getTime()) { unrecorded.push(p); } else if (dayOf(p.scheduledAt) <= tomorrow) { upcoming.push(p); }
      continue;
    }
    (p.scheduledAt !== null && dayOf(p.scheduledAt) > today ? upcoming : unrecorded).push(p);
  }
  return { unrecorded, upcoming };
}

/** 열린 신호 전부(화면에 보이는 것 + 팀원별로 접힌 것). */
export function openSignalCount(view: TodayView): number {
  return view.signals.length + view.more.reduce((sum, m) => sum + m.hidden, 0);
}

/**
 * 처리할 것 줄 수 = 섹션 배지 "오늘" = 셸 홈 카드 count. ① 근거 후보는 사람마다 1줄.
 */
export function todoTotal(view: TodayView, now = new Date()): number {
  // 옛 서버(candidates·waiting 없음)에서도 셀 수 있게 빈 배열로 본다.
  return (view.candidates ?? []).length + openSignalCount(view) + splitPlanned(view.planned ?? [], now).unrecorded.length + (view.waiting ?? []).length + quietRows(view.quiet ?? []).length;
}

type QuietLine = TodayView["quiet"][number];

/** 상태 체크 줄(오늘 ⑤): 오래된 체크는 한 사람씩, 아직 체크가 없는 팀원은 2명 이상이면 한 줄로 묶는다(새 팀원 30명이면 30줄이 됐다). */
export type QuietRow = { kind: "member"; line: QuietLine } | { kind: "none"; lines: QuietLine[] };

export function quietRows(quiet: QuietLine[]): QuietRow[] {
  const none = quiet.filter((q) => q.days === null);
  const rows: QuietRow[] = quiet.filter((q) => q.days !== null).map((line) => ({ kind: "member", line }));
  if (none.length === 1) { rows.push({ kind: "member", line: none[0] }); }
  if (none.length > 1) { rows.push({ kind: "none", lines: none }); }
  return rows;
}

export type SignalAction = "dismiss" | "snooze" | "ack" | "reopen";

export const todayKeys = {
  today: (member: string | null) => ["today", member ?? ""] as const,
  all: ["today"] as const,
};

/** 되돌리기를 기다리는 삭제(pendingDeletes)의 팀원 줄은 모두 뺀다 — 오늘·섹션 배지·팀원 목록 숫자가 같은 값을 보게. */
export function hidePendingMembers(v: TodayView): TodayView {
  return {
    ...v,
    signals: withoutPending(v.signals), more: withoutPending(v.more), quiet: withoutPending(v.quiet), archived: withoutPending(v.archived),
    planned: withoutPending(v.planned), coverage: withoutPending(v.coverage), candidates: withoutPending(v.candidates), waiting: withoutPending(v.waiting),
  };
}

export async function getToday(member: string | null): Promise<TodayView> {
  return hidePendingMembers(await apiGet<TodayView>(member ? `/today?member=${encodeURIComponent(member)}` : "/today"));
}

export function actOnSignal(id: string, action: SignalAction, reason?: string): Promise<Signal> {
  return apiPost<Signal>(`/signals/${encodeURIComponent(id)}/${action}`, reason ? { reason } : {});
}

export function laterArchived(memberId: string): Promise<void> {
  return apiPost<void>(`/archived/${encodeURIComponent(memberId)}/later`, {});
}
