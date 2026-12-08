import { t } from "@/src/shared/i18n";
import { apiGet, apiPatch, apiPost, apiPut } from "./client";

/** CX 피드백(서버 /v1/cx). 확정한 피드백만 센다 — AI 후보는 '대기'로만. */

export type CXKind = "praise" | "question" | "complaint" | "bug";
/** AI 후보 종류: 네 가지 + none(피드백이 아닌 글) */
export type CXSuggestedKind = CXKind | "none";
export type CXState = "pending" | "approved" | "edited" | "discarded";

/** 설정 › CX 피드백(서버 store.CXSettings). 기본 꺼짐. */
export interface CXSettings {
  enabled: boolean;
  /** 슬랙 채널 ID(C…) */
  channels: string[];
  /** owner/name */
  repos: string[];
  days: number;
  /** 판단 보류 기준 n(칭찬+불만+버그 확정 수) */
  minSample: number;
  ackAt: string | null;
}

export interface CXSettingsInput {
  enabled: boolean;
  channels: string[];
  repos: string[];
  days: number;
  minSample: number;
  ack?: boolean;
}

export interface CXStatusCounts {
  features: number;
  prs: number;
  feedback: number;
  pending: number;
  unsuggested: number;
  lastFeedbackAt: string | null;
}

export interface CXStatus {
  settings: CXSettings;
  status: CXStatusCounts;
}

export interface CXAuthor {
  login: string;
  role: "author" | "coauthor";
  memberId: string | null;
  memberName: string | null;
}

export interface CXPR {
  id: string;
  featureId: string;
  repo: string;
  number: number;
  title: string;
  url: string;
  mergedAt: string;
  authors: CXAuthor[];
}

export interface CXCounts {
  praise: number;
  question: number;
  complaint: number;
  bug: number;
  /** 확정 전 AI 후보 수 */
  pending: number;
}

export interface CXFeature {
  id: string;
  title: string;
  releasedAt: string;
  parts: string[];
  prs: CXPR[];
  members: { id: string; name: string }[];
  counts: CXCounts;
}

/** 확정 수와 긍정 비율. positiveShare null = 판단 보류(n < minSample). */
export interface CXTally {
  praise: number;
  question: number;
  complaint: number;
  bug: number;
  /** 칭찬 + 불만 + 버그 */
  n: number;
  positiveShare: number | null;
}

export interface CXMonth extends CXTally {
  /** YYYY-MM */
  month: string;
}

/** 숫자 뒤의 피드백 한 건: 슬랙 원문 링크 + 기능 PR 링크. */
export interface CXEvidence {
  id: string;
  kind: CXKind;
  permalink: string;
  /** null = 보존 정책으로 본문을 지움(링크는 남음) */
  text: string | null;
  postedAt: string;
  featureId: string;
  featureTitle: string;
  prLinks: string[];
}

export interface CXFeatureResult extends CXFeature {
  minSample: number;
  tally: CXTally;
  months: CXMonth[];
  evidence: CXEvidence[];
}

export interface CXMemberResult {
  memberId: string;
  githubLogin: string | null;
  minSample: number;
  tally: CXTally;
  months: CXMonth[];
  features: { id: string; title: string; releasedAt: string; tally: CXTally }[];
  evidence: CXEvidence[];
}

export interface CXSuggestion {
  featureId: string | null;
  featureTitle: string | null;
  prLinks: string[];
  kind: CXSuggestedKind | null;
  confidence: number | null;
  reason: string | null;
  suggestedAt: string;
}

export interface CXFeedback {
  id: string;
  channelId: string;
  ts: string;
  permalink: string;
  text: string | null;
  postedAt: string;
  suggestion: CXSuggestion | null;
  state: CXState;
  featureId: string | null;
  featureTitle: string | null;
  prLinks: string[];
  kind: CXKind | null;
  decidedAt: string | null;
}

export type CXDecision =
  | { action: "approve" }
  | { action: "edit"; kind: CXKind; featureId: string | null }
  | { action: "discard" }
  | { action: "undo" };

export interface CXSuggestResult {
  sent: number;
  linked: number;
  rejected: number;
  remaining: number;
}

export const cxKeys = {
  all: ["cx"] as const,
  status: ["cx", "status"] as const,
  features: ["cx", "features"] as const,
  feature: (id: string) => ["cx", "feature", id] as const,
  feedback: (state: "pending" | "decided") => ["cx", "feedback", state] as const,
  member: (id: string) => ["cx", "member", id] as const,
};

export const getCXStatus = () => apiGet<CXStatus>("/cx");
export const putCXSettings = (v: CXSettingsInput) => apiPut<CXSettings>("/cx/settings", v);
export const listCXFeatures = () => apiGet<{ features: CXFeature[] }>("/cx/features").then((r) => r.features);
export const getCXFeature = (id: string) => apiGet<CXFeatureResult>(`/cx/features/${encodeURIComponent(id)}`);
export const renameCXFeature = (id: string, title: string) => apiPatch<CXFeature>(`/cx/features/${encodeURIComponent(id)}`, { title });
export const mergeCXFeature = (id: string, into: string) => apiPost<CXFeature>(`/cx/features/${encodeURIComponent(id)}/merge`, { into });
export const unmergeCXFeature = (id: string) => apiPost<CXFeature>(`/cx/features/${encodeURIComponent(id)}/unmerge`, {});
export const listCXFeedback = (state: "pending" | "decided") =>
  apiGet<{ feedback: CXFeedback[] }>(`/cx/feedback?state=${state}`).then((r) => r.feedback);
export const decideCXFeedback = (id: string, d: CXDecision) => apiPost<CXFeedback>(`/cx/feedback/${encodeURIComponent(id)}/decide`, d);
export const suggestCX = () => apiPost<CXSuggestResult>("/cx/suggest", {});
export const getCXMemberResult = (memberId: string) => apiGet<CXMemberResult>(`/cx/members/${encodeURIComponent(memberId)}`);

/** 종류 이름 — 읽을 때마다 지금 언어(getter). */
export const KIND_LABEL: Record<CXSuggestedKind, string> = {
  get praise() { return t("common.cx.kind.praise"); },
  get question() { return t("common.cx.kind.question"); },
  get complaint() { return t("common.cx.kind.complaint"); },
  get bug() { return t("common.cx.kind.bug"); },
  get none() { return t("common.cx.kind.none"); },
};
export const KINDS: CXKind[] = ["praise", "question", "complaint", "bug"];

/** 긍정 비율 글자: 판단 보류면 숫자 대신 "판단 보류". */
export function shareText(tally: CXTally): string {
  return tally.positiveShare === null ? t("common.cx.share_hold") : t("common.cx.share", { pct: Math.round(tally.positiveShare * 100) });
}

/** 표본 줄: "칭찬 3 · 불만 1 · 버그 0 · 문의 2 · 표본 4". */
export function tallyMeta(tally: CXTally): string {
  return t("common.cx.tally", { praise: tally.praise, complaint: tally.complaint, bug: tally.bug, question: tally.question, n: tally.n });
}

/** 확신도 글자(0~1 → 높음·중간·낮음 + 퍼센트). */
export function confidenceText(c: number | null): string {
  if (c === null) { return t("common.cx.confidence_none"); }
  const pct = Math.round(c * 100);
  const level = t(pct >= 75 ? "common.cx.confidence_high" : pct >= 45 ? "common.cx.confidence_medium" : "common.cx.confidence_low");
  return t("common.cx.confidence", { level, pct });
}
