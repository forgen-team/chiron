import { pendingDeletes } from "@/src/shared/lib/pendingDeletes";
import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "./client";

/** 직군(011). 배분·속도는 개발(dev)만 다룬다(직군). */
export type JobFamily = "dev" | "design" | "pm" | "cx" | "other";

/** 배분·속도 대상인가: 개발 직군만. 미정(null)도 대상이 아니다. */
export function isAllocatable(m: Pick<Member, "jobFamily">): boolean {
  return m.jobFamily === "dev";
}

/** 서버 store.Member 와 같은 모양. 시각은 UTC "2006-01-02T15:04:05.000Z". */
export interface Member {
  id: string;
  displayName: string;
  role: string | null;
  startedWithAt: string | null;
  meetingCadenceDays: number;
  focusHoursPerDay: number;
  principlesAckAt: string | null;
  archivedAt: string | null;
  /** 예정 면담(1:1 준비)의 날, 없으면 null */
  nextMeetingAt: string | null;
  /** 슬랙 사용자 ID(U…) — 슬랙 가져오기 대상. 비어 있으면 가져오지 않음(예전 표시 이름은 가져오지 않음). */
  slackName: string | null;
  /** 직군, 미정이면 null(배분 대상 아님) */
  jobFamily: JobFamily | null;
  /** GitHub 로그인(소문자) — 이 로그인이 만든 PR 의 기능이 '만든 기능'(CX 피드백). 없으면 null */
  githubLogin: string | null;
  /** 캘린더 이메일(소문자) — 1:1 일정의 상대를 맞출 때(캘린더 연결). 없으면 null(슬랙 프로필 이메일로) */
  calendarEmail: string | null;
  /** Jira 계정(accountId 또는 이메일) — 맡은 이슈 읽기(④). 없으면 null(슬랙 이메일로 찾음) */
  jiraAccount: string | null;
  /** GitLab username(소문자) — 활동 읽기. 없으면 null(옛 서버 답에는 칸이 없음) */
  gitlabAccount?: string | null;
  /** Bitbucket Cloud account_id 또는 Data Center user slug. 없으면 null(옛 서버 답에는 칸이 없음) */
  bitbucketAccount?: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface MemberCreate {
  displayName: string;
  role?: string;
  startedWithAt?: string;
  meetingCadenceDays?: number;
  jobFamily?: JobFamily;
  githubLogin?: string;
  calendarEmail?: string;
  /** Jira accountId 또는 이메일 */
  jiraAccount?: string;
  gitlabAccount?: string;
  bitbucketAccount?: string;
  /** 슬랙 사용자 ID — 팀원과 함께 저장 */
  slackName?: string;
  /** 부르는 이름·슬랙 표시명 — 팀원과 한 번에(한 트랜잭션) 가명 처리 목록에 들어간다. 이름에서 자동으로 생기는 표기와 같으면 그냥 넘어간다 */
  aliases?: string[];
  /** 이 화면에서 원칙을 확인했을 때만 true(첫 실행에 이미 확인했으면 보내지 않아도 된다) */
  principlesAck?: boolean;
}

export interface MemberUpdate {
  displayName?: string;
  role?: string;
  startedWithAt?: string;
  meetingCadenceDays?: number;
  archived?: boolean;
  /** "" 이면 지움 */
  slackName?: string;
  /** "" 이면 미정으로 */
  jobFamily?: JobFamily | "";
  /** "" 이면 연결 해제 */
  githubLogin?: string;
  /** "" 이면 지움 */
  calendarEmail?: string;
  /** Jira accountId 또는 이메일, "" 이면 지움 */
  jiraAccount?: string;
  /** GitLab username, "" 이면 지움 */
  gitlabAccount?: string;
  /** Bitbucket account_id·user slug, "" 이면 지움 */
  bitbucketAccount?: string;
}

/** 확신도 다섯 값. 화면에는 글자만 보인다. */
export type Confidence = "unknown" | "low" | "medium" | "high" | "conflict";
export type Grade = "G1" | "G2" | "G3" | "G4" | "G5";
export type Mode = "said" | "did";
export type Stance = "support" | "contradict";
/** 강점 | 주의할 점(약점·위험 — 관찰된 행동으로만). */
export type Polarity = "strength" | "caution";
export type ExplanationCheck = "pending" | "confirmed";
export type SourceKind = "manual" | "observation" | "meeting" | "rehearsal_outcome" | "slack";

export interface Hypothesis {
  id: string;
  axisKey: string;
  statement: string;
  situation: string | null;
  status: string;
  /** 출처: evidence(근거로 생긴 가설) | judgment(내 판단 — 확인할 가설, 근거로 세지 않음) */
  origin: "evidence" | "judgment";
  polarity: Polarity;
  /** 지금 규칙으로는 단정 문장(성격·감정 단정 등) — 지우지 않고 "단정 문장 — 근거 다시 확인" 표시만. */
  judging: boolean;
  confidence: Confidence;
  saidDidConflict: boolean;
  supportCount: number;
  contraCount: number;
  saidCount: number;
  didCount: number;
  newestAt: string | null;
}

export interface Evidence {
  id: string;
  axisKey: string;
  sourceKind: SourceKind;
  observedAt: string;
  mode: Mode;
  grade: Grade;
  quote: string;
  situation: string | null;
  behavior: string | null;
  polarity: Polarity;
  /** 해명(본인 설명)이 붙은 주의할 점: pending = 사정 있음 — 확인 필요(주의할 점 개수에 안 듦), confirmed = 팀장이 올림. 없으면 null. */
  explanationCheck: ExplanationCheck | null;
  /** behavior(한 행동 줄)가 지금 규칙으로는 단정 문장. */
  judging: boolean;
  excludedAt: string | null;
  excludeReason: string | null;
  /** 슬랙 등 자동 수집 후보가 승인 없이 근거가 된 때(028). null = 팀장이 승인·작성한 확정 근거. */
  autoAt: string | null;
  createdAt: string;
  links: { hypothesisId: string; stance: Stance }[];
}

export interface AxisCard {
  key: string;
  label: string;
  description: string;
  sensitive: boolean;
  confidence: Confidence;
  saidDidConflict: boolean;
  evidenceCount: number;
  saidCount: number;
  didCount: number;
  newestAt: string | null;
  /** 계산에 들어가는(제외 안 한) 근거의 강점·주의할 점 수 — 목록 행에 둘 다 보인다. */
  strengthCount: number;
  cautionCount: number;
  /** 해명이 붙어 '사정 있음 — 확인 필요'인 주의할 점 — cautionCount 에 들지 않는다. */
  explainedCount: number;
  /** none = 근거도 가설도 없음 · evidence_only = 근거는 있으나 가설 없음(가설 세우기) · hypothesis = 가설 있음 */
  coverage: AxisCoverage;
  hypotheses: Hypothesis[];
  evidence: Evidence[];
  /** 은퇴한 가설(확신도·시나리오·페르소나에 안 씀) */
  retired: RetiredHypothesis[];
}

export type AxisCoverage = "none" | "evidence_only" | "hypothesis";

export interface RetiredHypothesis {
  id: string;
  axisKey: string;
  statement: string;
  situation: string | null;
  retiredAt: string;
  retireReason: string;
}

export interface EvidenceCreate {
  axisKey: string;
  sourceKind: Exclude<SourceKind, "rehearsal_outcome" | "slack">;
  observedAt: string;
  grade: Grade;
  mode?: Mode;
  quote: string;
  situation?: string;
  behavior?: string;
  polarity?: Polarity;
  links?: { hypothesisId: string; stance: Stance }[];
  newHypothesis?: { statement: string; situation?: string; stance: Stance };
}

export const teamKeys = {
  members: ["members"] as const,
  member: (id: string) => ["member", id] as const,
  axes: (id: string) => ["axes", id] as const,
  principles: ["principles"] as const,
};

/** 되돌리기를 기다리는 삭제(pendingDeletes)의 팀원은 빼고 준다 — 목록·⌘K·기록 시트 어디에도 안 보이게. */
export async function listMembers(): Promise<Member[]> {
  const members = (await apiGet<{ members: Member[] }>("/members")).members;
  const hidden = new Set(pendingDeletes().map((e) => e.id));
  return members.filter((m) => !hidden.has(m.id));
}

export function getMember(id: string): Promise<Member> {
  return apiGet<Member>(`/members/${encodeURIComponent(id)}`);
}

export function createMember(input: MemberCreate): Promise<Member> {
  return apiPost<Member>("/members", input);
}

export function updateMember(id: string, input: MemberUpdate): Promise<Member> {
  return apiPatch<Member>(`/members/${encodeURIComponent(id)}`, input);
}

/** keepalive: 페이지를 떠나는 중(pagehide)에도 끝까지 보낸다 — 되돌리기 기다리던 삭제를 마저 할 때. */
export function deleteMember(id: string, opts: { keepalive?: boolean } = {}): Promise<void> {
  return apiDelete(`/members/${encodeURIComponent(id)}`, opts.keepalive ? { keepalive: true } : undefined);
}

export async function getAxes(id: string): Promise<AxisCard[]> {
  return (await apiGet<{ axes: AxisCard[] }>(`/members/${encodeURIComponent(id)}/axes`)).axes;
}

export function addEvidence(memberId: string, input: EvidenceCreate): Promise<Evidence> {
  return apiPost<Evidence>(`/members/${encodeURIComponent(memberId)}/evidence`, input);
}

export function setEvidenceExcluded(memberId: string, evidenceId: string, excluded: boolean, reason?: string): Promise<Evidence> {
  return apiPatch<Evidence>(`/members/${encodeURIComponent(memberId)}/evidence/${encodeURIComponent(evidenceId)}`, { excluded, reason });
}

/** 해명이 붙은 주의할 점을 팀장이 주의할 점으로 올린다(그때부터 개수에 든다). */
export function confirmExplainedCaution(memberId: string, evidenceId: string): Promise<Evidence> {
  return apiPost<Evidence>(`/members/${encodeURIComponent(memberId)}/evidence/${encodeURIComponent(evidenceId)}/confirm-caution`, {});
}

/** [주의할 점으로 올리기]의 되돌리기 — 다시 '사정 있음 — 확인 필요'로(개수에서 빠진다). */
export function undoConfirmExplainedCaution(memberId: string, evidenceId: string): Promise<Evidence> {
  return apiDelete<Evidence>(`/members/${encodeURIComponent(memberId)}/evidence/${encodeURIComponent(evidenceId)}/confirm-caution`);
}

/** 가설 세우기: 고른 근거(같은 성향·제외 안 함)를 지지로 잇는다. */
export interface HypothesisCreate {
  axisKey: string;
  statement: string;
  situation?: string;
  polarity: Polarity;
  evidenceIds: string[];
}

export function addHypothesis(memberId: string, input: HypothesisCreate): Promise<Hypothesis> {
  return apiPost<Hypothesis>(`/members/${encodeURIComponent(memberId)}/hypotheses`, input);
}

/** 가설 은퇴(사유 필수)·되살리기. */
export function setHypothesisRetired(memberId: string, hypothesisId: string, retired: boolean, reason?: string): Promise<Hypothesis> {
  return apiPatch<Hypothesis>(`/members/${encodeURIComponent(memberId)}/hypotheses/${encodeURIComponent(hypothesisId)}`, { retired, reason });
}

/** 원칙 문구를 확인한 때(null = 아직, 첫 실행에 한 번 보인다). */
export async function getPrinciplesAck(): Promise<string | null> {
  return (await apiGet<{ ackAt: string | null }>("/principles")).ackAt;
}

export async function ackPrinciples(): Promise<string> {
  return (await apiPut<{ ackAt: string }>("/principles", {})).ackAt;
}
