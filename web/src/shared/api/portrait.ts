import { apiGet, apiPost, apiPut } from "./client";
import type { Basis } from "./basis";
import type { Confidence, SourceKind } from "./team";

/**
 * 성향 표현(서버 internal/portrait, 마이그레이션 022) — 라벨 칩 + 행동 문장, 대하는 법(잘 맞는 것·피할 것),
 * 피드백 주는 법, 밀어줄 방향. 확신·근거 수는 그 성향 축의 것(저장하지 않고 읽을 때 계산).
 * origin: ai = 초안(다시 만들기가 바꿈) · lead = 내가 쓰거나 고침(다시 만들기가 두고 감) · "" = 아직 없음.
 */

export type PortraitOrigin = "ai" | "lead" | "";

export interface PortraitCite {
  evidenceId: string;
  sourceKind: SourceKind;
  observedAt: string;
}

export interface PortraitItem {
  id: string;
  axisKey: string;
  axisLabel: string;
  text: string;
  origin: PortraitOrigin;
  editedAt: string | null;
  confidence: Confidence;
  /** 그 축의 말 + 행동 근거 수 */
  evidenceCount: number;
  evidence: PortraitCite[];
  /** '왜: <행동> N번' 과 원문(대하는 법 항목만 — 라벨은 null) */
  basis: Basis | null;
}

/** 6축 요약: 축마다 한 문장과 그 '왜' 줄. */
export interface PortraitTrait {
  axisKey: string;
  axisLabel: string;
  text: string;
  basis: Basis;
}

export type FeedbackChoiceKey = "where" | "how" | "medium";

export type FeedbackWhere = "public" | "private" | "";
export type FeedbackHow = "direct" | "question" | "";
export type FeedbackMedium = "written" | "spoken" | "";

export interface Portrait {
  memberId: string;
  line: { text: string; origin: PortraitOrigin; editedAt: string | null };
  labels: PortraitItem[];
  /** 6축 요약(AI 초안·가설 초안이 만든다 — 아직 초안이 없으면 비어 있다) */
  traits: PortraitTrait[];
  works: PortraitItem[];
  avoid: PortraitItem[];
  feedback: {
    where: FeedbackWhere; how: FeedbackHow; medium: FeedbackMedium; note: string; origin: PortraitOrigin; editedAt: string | null; evidence: PortraitCite[];
    /** 고른 칩마다 '왜' 줄(팀장이 바꾼 칩은 없다) */
    basis: Partial<Record<FeedbackChoiceKey, Basis>>;
  };
  push: {
    title: string; body: string; origin: PortraitOrigin; editedAt: string | null; evidence: PortraitCite[];
    /** '왜' 줄과 원문(방향이 없거나 팀장이 고쳐 쓴 방향은 null) */
    basis?: Basis | null;
  };
  draftedAt: string | null;
  draftSource: "ai" | "rules" | "";
  /** 초안이 읽을 수 있는 승인 근거 수(0 이면 만들 재료가 없다) */
  usableEvidence: number;
  /** 그중 자동 반영(슬랙)으로 들어온 근거 수. */
  autoEvidence: number;
  /** 근거가 바뀌어 다시 계산을 기다리거나 하는 중 — 화면은 잠시 뒤 다시 읽는다. */
  redrafting: boolean;
}

export interface PortraitSummary {
  memberId: string;
  line: string;
  labels: PortraitItem[];
}

export interface PortraitEditItem {
  /** "" = 새 항목 */
  id: string;
  axisKey: string;
  text: string;
}

export interface PortraitEdit {
  line: string;
  labels: PortraitEditItem[];
  works: PortraitEditItem[];
  avoid: PortraitEditItem[];
  feedback: { where: FeedbackWhere; how: FeedbackHow; medium: FeedbackMedium; note: string };
  push: { title: string; body: string };
}

export type DraftFallback = "" | "ai_unavailable" | "ai_failed" | "held" | "blocked" | "unusable_reply" | "no_valid_items";

export interface PortraitDraftResult {
  portrait: Portrait;
  source: "ai" | "rules";
  fallback: DraftFallback;
  evidenceCount: number;
  dropped: number;
}

export const portraitKeys = {
  all: ["portraits"] as const,
  one: (memberId: string) => ["portraits", memberId] as const,
};

const path = (memberId: string) => `/members/${encodeURIComponent(memberId)}/portrait`;

export function getPortrait(memberId: string): Promise<Portrait> {
  return apiGet<Portrait>(path(memberId));
}

export async function listPortraits(): Promise<PortraitSummary[]> {
  return (await apiGet<{ portraits: PortraitSummary[] }>("/portraits")).portraits;
}

export function savePortrait(memberId: string, edit: PortraitEdit): Promise<Portrait> {
  return apiPut<Portrait>(path(memberId), edit);
}

export function draftPortrait(memberId: string, ai: boolean): Promise<PortraitDraftResult> {
  return apiPost<PortraitDraftResult>(`${path(memberId)}/draft`, { ai });
}

/** 지금 모양을 그대로 PUT 본문으로(고친 부분만 서버가 lead 로 바꾼다). */
export function editOf(p: Portrait): PortraitEdit {
  const items = (list: PortraitItem[]) => list.map((i) => ({ id: i.id, axisKey: i.axisKey, text: i.text }));
  return {
    line: p.line.text,
    labels: items(p.labels), works: items(p.works), avoid: items(p.avoid),
    feedback: { where: p.feedback.where, how: p.feedback.how, medium: p.feedback.medium, note: p.feedback.note },
    push: { title: p.push.title, body: p.push.body },
  };
}
