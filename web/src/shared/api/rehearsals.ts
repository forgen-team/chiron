import { apiDelete, apiGet, apiPost, apiPut } from "./client";
import type { Candidate, Decision, ExtractionNotes } from "./meetings";

/** 서버 store.Rehearsal 과 같은 모양(rehearsals). 예측을 잠그기 전에는 myPredictionAt 이 null. */
export interface Rehearsal {
  id: string;
  memberId: string;
  situation: string;
  myPrediction: string;
  myPredictionAt: string | null;
  actualReaction: string | null;
  actualBranchId: string | null;
  /** 1 맞음 · 0.5 부분 · 0 아님 */
  myPredictionHit: number | null;
  outcomeAt: string | null;
  extractionState: "none" | "pending" | "done" | "failed" | null;
  createdAt: string;
}

export interface RehearsalSummary extends Rehearsal {
  memberName: string;
  branchCount: number;
}

export interface BranchBasis {
  axisKey: string;
  hypothesisId?: string;
  evidenceIds: string[];
}

export interface Branch {
  id: string;
  rank: number;
  summary: string;
  sampleReply: string;
  basis: BranchBasis[];
  fromUnknown: boolean;
  /** "첫마디에 이유·맥락을 말했나" 직접 체크(null = 아직). D1 적중률과 따로 */
  gaveReasonFirst: boolean | null;
}

export interface Turn {
  id: string;
  branchId: string | null;
  speaker: "me" | "agent" | "coach";
  text: string;
  createdAt: string;
}

/** 피드백 규칙 부분: 셈만, 점수 없음. */
export interface FeedbackRules {
  myLines: number;
  endedWithQuestion: number;
  preferences: string[];
}

export interface RehearsalView {
  rehearsal: Rehearsal;
  memberName: string;
  branches: Branch[];
  turns: Turn[];
  rules: Record<string, FeedbackRules>;
  candidates: Candidate[];
  notes: ExtractionNotes;
  lastCall: { id: string; status: string; sentText: string; errorCode: string | null; createdAt: string } | null;
  topMissStreak: boolean;
}

/** D1 네 값 + 표본 수. 표본이 없으면 값은 null. */
export interface Rates {
  n: number;
  early: boolean;
  myHit: number | null;
  agentTop: number | null;
  coverage: number | null;
  chance: number | null;
  trend: { first: number; last: number } | null;
}

export interface Accuracy {
  overall: Rates;
  members: { memberId: string; memberName: string; rates: Rates; topMissStreak: boolean }[];
  minSample: number;
}

export type PredictionHit = "hit" | "partial" | "miss";

export const rehearsalKeys = {
  list: ["rehearsals"] as const,
  one: (id: string) => ["rehearsal", id] as const,
  accuracy: ["rehearsals", "accuracy"] as const,
};

const enc = encodeURIComponent;

export function listRehearsals(): Promise<{ rehearsals: RehearsalSummary[]; waiting: number }> {
  return apiGet("/rehearsals");
}

export function createRehearsal(memberId: string, situation: string): Promise<Rehearsal> {
  return apiPost<Rehearsal>("/rehearsals", { memberId, situation });
}

export function getRehearsal(id: string): Promise<RehearsalView> {
  return apiGet<RehearsalView>(`/rehearsals/${enc(id)}`);
}

export function deleteRehearsal(id: string): Promise<void> {
  return apiDelete(`/rehearsals/${enc(id)}`);
}

export function lockPrediction(id: string, text: string): Promise<RehearsalView> {
  return apiPut<RehearsalView>(`/rehearsals/${enc(id)}/prediction`, { text });
}

/** 갈래 만들기. 예측을 잠그기 전이면 서버가 409. */
export function generateBranches(id: string): Promise<RehearsalView> {
  return apiPost<RehearsalView>(`/rehearsals/${enc(id)}/branches`, {});
}

export function speak(id: string, branchId: string, text: string): Promise<RehearsalView> {
  return apiPost<RehearsalView>(`/rehearsals/${enc(id)}/turns`, { branchId, text });
}

export function requestFeedback(id: string, branchId: string): Promise<RehearsalView> {
  return apiPost<RehearsalView>(`/rehearsals/${enc(id)}/feedback`, { branchId });
}

export function saveOutcome(id: string, input: { actualReaction: string; actualBranchId: string | null; myPrediction: PredictionHit }): Promise<RehearsalView> {
  return apiPut<RehearsalView>(`/rehearsals/${enc(id)}/outcome`, input);
}

export function extractOutcome(id: string): Promise<RehearsalView> {
  return apiPost<RehearsalView>(`/rehearsals/${enc(id)}/extract`, {});
}

export function confirmOutcomeJoins(id: string): Promise<RehearsalView> {
  return apiPost<RehearsalView>(`/rehearsals/${enc(id)}/joins/confirm`, {});
}

export function decideOutcomeCandidate(id: string, candidateId: string, d: Decision): Promise<Candidate> {
  return apiPost<Candidate>(`/rehearsals/${enc(id)}/candidates/${enc(candidateId)}`, d);
}

export function getAccuracy(): Promise<Accuracy> {
  return apiGet<Accuracy>("/rehearsals/accuracy");
}

/** 이 갈래 연습의 "첫마디에 이유·맥락을 말했나" 체크 저장. */
export function setReasonCheck(id: string, branchId: string, gaveReason: boolean): Promise<RehearsalView> {
  return apiPut<RehearsalView>(`/rehearsals/${enc(id)}/branches/${enc(branchId)}/reason-check`, { gaveReason });
}
