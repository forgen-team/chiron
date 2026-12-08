import { withoutPending } from "@/src/shared/lib/pendingDeletes";
import { apiGet } from "./client";
import { confirmJoins, decideCandidate, type Candidate, type Decision, type StateCandidate } from "./meetings";
import { confirmOutcomeJoins, decideOutcomeCandidate } from "./rehearsals";
import { confirmSlackJoins, decideSlackCandidate } from "./slack";
import type { CandidateSource } from "./signals";

/**
 * 근거 후보 한 곳: 면담·슬랙·연습·판단 점검에서 나온 후보를 한 목록으로.
 * 판단(승인·고쳐서 승인·버림·되돌리기)은 출처별 기존 주소로 보낸다 — decideReviewCandidate.
 */
export interface ReviewCandidate extends Candidate {
  memberId: string;
  memberName: string;
  /** 저장된 출처 종류 — 판단 주소를 고른다(meeting → /meetings/:id, slack → /slack/pulls/:id, rehearsal → /rehearsals/:id) */
  sourceKind: "meeting" | "slack" | "rehearsal";
  sourceId: string;
  /** 화면 칩 출처(판단 점검에서 넣은 슬랙 후보는 check) */
  source: CandidateSource;
  /** 출처 날짜(면담 날·슬랙 가져온 날·연습 결과 날), 모르면 null */
  sourceAt: string | null;
  createdAt: string;
}

/** 면담에서 나온 상태 후보(확인은 /state-candidates/:id/confirm·discard). */
export interface ReviewStateCandidate extends StateCandidate {
  memberId: string;
  memberName: string;
  meetingId: string;
  sourceAt: string | null;
  createdAt: string;
}

/**
 * 성씨 붙임 확인을 기다리는 출처(면담·슬랙 가져오기·연습). 확인 전에는 승인도 자동 반영도 막힌다.
 * text 는 실제 표기(로컬에만 있는 extraction_notes 에서 옴).
 */
export interface ReviewJoins {
  sourceKind: ReviewCandidate["sourceKind"];
  sourceId: string;
  memberId: string;
  memberName: string;
  /** 이 출처에서 기다리는 후보 수(지금 필터 기준) */
  pending: number;
  /** 이미 'AI 초안' 근거로 자동으로 넣은 후보 수(빼지 않은 것) */
  auto?: number;
  joined: { text: string; token: string; display: string }[];
}

export interface ReviewList {
  candidates: ReviewCandidate[];
  stateCandidates: ReviewStateCandidate[];
  /** 대기 목록에만 채워진다. 캐시를 손으로 고치는 곳(테스트·patch)이 빼먹어도 되게 선택 값 */
  joins?: ReviewJoins[];
}

export interface ReviewFilter {
  member?: string | null;
  source?: CandidateSource | null;
  /** pending = 확인 안 한 것(기본), done = 확인한 것 */
  state?: "pending" | "done";
}

export const reviewKeys = {
  all: ["review"] as const,
  list: (f: ReviewFilter) => ["review", f.member ?? "", f.source ?? "", f.state ?? "pending"] as const,
};

/** 되돌리기를 기다리는 삭제(pendingDeletes)의 팀원 후보는 뺀다. */
export async function listReviewCandidates(f: ReviewFilter = {}): Promise<ReviewList> {
  const params = new URLSearchParams();
  if (f.member) { params.set("member", f.member); }
  if (f.source) { params.set("source", f.source); }
  if (f.state) { params.set("state", f.state); }
  const q = params.toString();
  const list = await apiGet<ReviewList>(q ? `/candidates?${q}` : "/candidates");
  return { candidates: withoutPending(list.candidates), stateCandidates: withoutPending(list.stateCandidates), joins: list.joins ?? [] };
}

/** 성씨 붙임 확인을 출처별 기존 주소로 보낸다. 슬랙은 확인 뒤 서버가 기다리던 후보를 바로 자동 반영한다. */
export async function confirmReviewJoins(j: Pick<ReviewJoins, "sourceKind" | "sourceId">): Promise<void> {
  switch (j.sourceKind) {
    case "slack": await confirmSlackJoins(j.sourceId); return;
    case "rehearsal": await confirmOutcomeJoins(j.sourceId); return;
    default: await confirmJoins(j.sourceId);
  }
}

/**
 * 근거 후보 판단을 출처별 기존 주소로 보낸다: 면담 /meetings/:id, 슬랙(판단 점검 포함) /slack/pulls/:id, 연습 /rehearsals/:id.
 */
export function decideReviewCandidate(c: Pick<ReviewCandidate, "id" | "sourceKind" | "sourceId">, d: Decision): Promise<Candidate> {
  switch (c.sourceKind) {
    case "slack": return decideSlackCandidate(c.sourceId, c.id, d);
    case "rehearsal": return decideOutcomeCandidate(c.sourceId, c.id, d);
    default: return decideCandidate(c.sourceId, c.id, d);
  }
}

/** 화면 주소의 출처 칩(`?source=practice`) ↔ API 출처(`rehearsal`). 모르는 값은 null(전체). */
export type SourceChip = "meeting" | "slack" | "practice" | "check";

export function sourceOfChip(chip: string | null): CandidateSource | null {
  switch (chip) {
    case "meeting": case "slack": case "check": return chip;
    case "practice": return "rehearsal";
    default: return null;
  }
}
