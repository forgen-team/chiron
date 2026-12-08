import { apiGet, apiPost } from "./client";
import type { Candidate } from "./meetings";
import type { Confidence, ExplanationCheck, Grade, Hypothesis, Member, Mode, Polarity, SourceKind, Stance } from "./team";

/**
 * 내 판단 · 판단 점검 · 팀원 요약(서버 010).
 * 판단은 확인할 가설이다 — 판단 자체는 근거로 세지 않아 확신도는 '모름'에서 시작한다.
 */

export interface JudgmentCreate {
  axisKey: string;
  statement: string;
  situation?: string;
  polarity?: Polarity;
}

export type Verdict = "supports" | "contradicts";
export type Outcome = "contradicted" | "supported" | "no_basis";

/** 점검이 찾은 인용 하나(서버 store.JudgeFinding). quote 가 "" 이면 보존 설정으로 원문을 지움. */
export interface JudgeFinding {
  id: string;
  hypothesisId: string;
  verdict: Verdict;
  sourceKind: "evidence" | "slack";
  quote: string;
  reason: string | null;
  evidenceId: string | null;
  evidenceDay: string | null;
  evidenceGrade: Grade | null;
  evidenceMode: Mode | null;
  slackMessageId: string | null;
  slackChannel: string | null;
  slackPostedAt: string | null;
  slackPermalink: string | null;
  candidateId: string | null;
  candidateState: string | null;
}

export interface JudgmentInfo {
  id: string;
  axisKey: string;
  axisLabel: string;
  statement: string;
  situation: string | null;
  confidence: Confidence;
  supportCount: number;
  contraCount: number;
  retired: boolean;
}

export interface JudgmentResult {
  judgment: JudgmentInfo;
  outcome: Outcome;
  findings: JudgeFinding[];
}

export interface CheckView {
  id: string;
  createdAt: string;
  state: "done" | "failed";
  scope: { evidenceIds: string[]; slackMessageIds: string[]; slackSince: string; slackDays: number };
  notes: { callId?: string; rejected: Record<string, number>; errorCode?: string; noSources?: boolean };
  /** 어긋남 → 뒷받침 → 근거 없음 순(서버가 정렬) */
  results: JudgmentResult[];
}

export interface CheckListItem {
  id: string;
  createdAt: string;
  state: string;
  judgmentCount: number;
  evidenceCount: number;
  messageCount: number;
}

export interface SummaryEvidence {
  id: string;
  observedAt: string;
  sourceKind: SourceKind;
  mode: Mode;
  grade: Grade;
  quote: string;
  stance: Stance;
  polarity: Polarity;
  /** 해명이 붙은 주의할 점이면 pending | confirmed. */
  explanationCheck?: ExplanationCheck | null;
}

export interface SummaryHypothesis {
  id: string;
  statement: string;
  situation: string | null;
  origin: Hypothesis["origin"];
  polarity: Polarity;
  judging: boolean;
  confidence: Confidence;
  saidDidConflict: boolean;
  supportCount: number;
  contraCount: number;
  evidence: SummaryEvidence[];
}

export interface SummaryAxis {
  key: string;
  label: string;
  sensitive: boolean;
  known: SummaryHypothesis[];
  uncertain: SummaryHypothesis[];
  unknown: string[];
}

export interface SummaryState {
  axisKey: string;
  label: string;
  scaleLow: string | null;
  scaleHigh: string | null;
  checkId: string | null;
  level: number | null;
  observedAt: string | null;
  basisNote: string | null;
  basisMode: Mode | null;
}

export interface MemberSummary {
  member: Member;
  generatedAt: string;
  axes: SummaryAxis[];
  states: SummaryState[];
}

export const judgmentKeys = {
  checks: (memberId: string) => ["judgment-checks", memberId] as const,
  summary: (memberId: string) => ["member-summary", memberId] as const,
};

const base = (memberId: string) => `/members/${encodeURIComponent(memberId)}`;

export function addJudgment(memberId: string, input: JudgmentCreate): Promise<Hypothesis> {
  return apiPost<Hypothesis>(`${base(memberId)}/judgments`, input);
}

export function getJudgmentChecks(memberId: string): Promise<{ latest: CheckView | null; checks: CheckListItem[] }> {
  return apiGet(`${base(memberId)}/judgment-checks`);
}

export function getJudgmentCheck(memberId: string, checkId: string): Promise<CheckView> {
  return apiGet(`${base(memberId)}/judgment-checks/${encodeURIComponent(checkId)}`);
}

/** 점검 실행: hypothesisIds 가 비면 쓰는 중인 내 판단 전부. */
export function runJudgmentCheck(memberId: string, hypothesisIds: string[] = []): Promise<CheckView> {
  return apiPost(`${base(memberId)}/judgment-checks`, { hypothesisIds });
}

/** 슬랙 인용 → 근거 후보(승인은 슬랙 근거 후보 화면에서). */
export function addFindingCandidate(memberId: string, checkId: string, findingId: string): Promise<Candidate> {
  return apiPost(`${base(memberId)}/judgment-checks/${encodeURIComponent(checkId)}/findings/${encodeURIComponent(findingId)}/candidate`, {});
}

export function getMemberSummary(memberId: string): Promise<MemberSummary> {
  return apiGet(`${base(memberId)}/summary`);
}
