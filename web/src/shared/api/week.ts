import { apiDelete, apiGet, apiPost } from "./client";
import type { Basis } from "./basis";
import type { CandidateCount } from "./signals";
import type { TeamPromise } from "./promises";

/**
 * 이번 주(홈, 서버 internal/store/week.go · GET /v1/week). 점수·순위·팀원 간 비교는 없다 —
 * 챙길 사람은 이유별 무리 순서(막힘 → 평소와 다름 → 주말 → 약속 → 1:1 → 인정), 그 안은 이름순.
 */

export type CareKind = "block" | "drift" | "weekend" | "promise" | "meeting" | "kudo";
/** s 슬랙 · g GitHub · j Jira · c 캘린더 · m 1:1·내 기록 · "" chiron 기록 */
export type CareSource = "s" | "g" | "j" | "c" | "m" | "";

export interface CareReason {
  kind: CareKind;
  source: CareSource;
  /** 신호 이유: 규칙·제목·근거 줄·다음 걸음(서버 언어) */
  rule?: string;
  signalId?: string;
  title?: string;
  basis?: string[];
  nextStep?: string;
  /** 약속 이유(기한 지남·인정할 일) */
  promise?: TeamPromise;
}

export interface CareItem {
  memberId: string;
  memberName: string;
  role: string | null;
  /** 카드 꼬리표 = 첫 이유의 종류 */
  kind: CareKind;
  reasons: CareReason[];
  /** 대하는 법 · 잘 맞는 것 중 근거가 넉넉한(3개 이상) 첫 줄 — 약한 줄은 건너뛴다 */
  howTo: string;
  /** howTo 의 '왜' 줄(howTo 가 없으면 null) */
  howToBasis: Basis | null;
  /** 피드백 주는 법 메모 */
  feedbackNote: string;
  lastMeetingAt: string | null;
  nextMeetingAt: string | null;
  /** "14:00"(서울) — 캘린더 1:1 이 붙었을 때 */
  nextMeetingTime: string | null;
}

export interface WeekOneOnOne {
  memberId: string;
  memberName: string;
  meetingId: string;
  time: string | null;
  held: boolean;
  topics: number;
  learn: number;
  openPromises: number;
}

export type FlowCell = "done" | "late" | "now" | "";

export interface WeekTeamRow {
  memberId: string;
  memberName: string;
  lastMeetingAt: string | null;
  daysSince: number | null;
  cadenceDays: number;
  /** 마지막 1:1 이 그 사람 주기 × 1.5 를 넘김 */
  late: boolean;
  nextMeetingAt: string | null;
  /** 1:1 화면(/oos): 마지막·다음 1:1 면담 id, 다음 1:1 캘린더 시각("14:00"), 다음 1:1 준비의 이야기할 것·알아 갈 것 수. 옛 서버 답에는 칸이 없다 */
  lastMeetingId?: string | null;
  nextMeetingId?: string | null;
  nextMeetingTime?: string | null;
  nextTopics?: number;
  nextLearn?: number;
  /** 준비 · 진행 · 후속 · 근거 */
  flow: [FlowCell, FlowCell, FlowCell, FlowCell];
  openPromises: number;
  signals: number;
}

export interface WeekHeatCell {
  s: number;
  g: number;
  j: number;
  oneOnOne: boolean;
  due: boolean;
  missed: boolean;
  before: boolean;
}

export interface WeekView {
  /** YYYY-MM-DD(서울) */
  today: string;
  care: CareItem[];
  oneOnOnes: WeekOneOnOne[];
  tracked: TeamPromise[];
  mine: TeamPromise[];
  overdue: number;
  confirm: CandidateCount[];
  team: WeekTeamRow[];
  heat: { days: string[]; rows: { memberId: string; memberName: string; cells: WeekHeatCell[] }[] };
}

export const weekKeys = { all: ["week"] as const };

export function getWeek(): Promise<WeekView> {
  return apiGet<WeekView>("/week");
}

/** 나중에: 챙길 사람에서 7일 동안 숨긴다. */
export function careLater(memberId: string): Promise<void> {
  return apiPost<void>(`/week/care/${encodeURIComponent(memberId)}/later`, {});
}

export function careLaterUndo(memberId: string): Promise<void> {
  return apiDelete(`/week/care/${encodeURIComponent(memberId)}/later`);
}

/** 이번 주 화면이 그리는 할 일 목록(팀원 기준 보기 = 그 사람 것만). 화면(WeekBody)과 상단 탭 배지가 같은 목록을 쓴다. */
export interface WeekShown {
  care: CareItem[];
  oneOnOnes: WeekOneOnOne[];
  tracked: TeamPromise[];
  mine: TeamPromise[];
  confirm: CandidateCount[];
}

export function weekShown(v: WeekView, focus: string | null = null): WeekShown {
  const only = <T extends { memberId: string }>(xs: T[]) => (focus ? xs.filter((x) => x.memberId === focus) : xs);
  return { care: only(v.care), oneOnOnes: only(v.oneOnOnes), tracked: only(v.tracked), mine: only(v.mine), confirm: only(v.confirm) };
}

/**
 * 상단 탭 '이번 주' 배지 = 이번 주 화면에 보이는 할 일 줄 수: 챙길 사람 카드 · 아직 안 한 오늘 1:1 · 약속 따라가기 · 내가 할 것 · 확인할 것(사람마다 한 줄).
 * 이미 한 1:1('했음' 줄)은 할 일이 아니라 세지 않는다. 팀원이 없으면 화면이 빈 상태라 0. 화면에 보이는 줄이 없으면 배지도 없다.
 */
export function weekTodoCount(v: WeekView): number {
  if (v.team.length === 0) { return 0; }
  const s = weekShown(v);
  return s.care.length + s.oneOnOnes.filter((o) => !o.held).length + s.tracked.length + s.mine.length + s.confirm.length;
}
