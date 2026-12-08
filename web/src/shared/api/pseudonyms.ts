import { apiDelete, apiGet, apiPost } from "./client";

export type PseudonymKind = "person" | "org" | "team" | "project" | "customer" | "place" | "other";

/** 서버 store.PseudonymEntry(pseudonym_entries). */
export interface PseudonymEntry {
  id: string;
  kind: PseudonymKind;
  memberId: string | null;
  memberName: string | null;
  surface: string;
  token: string;
  auto: boolean;
  /** '슬랙에서 자동': 슬랙 사람 목록에서 들어온 표기. 지우면 다음 수집에도 다시 넣지 않는다. */
  slack: boolean;
}

/** 사전에 없어 ⟦X1⟧ 로 가려 보낸 낱말(원문은 로컬에만). 이름으로 등록하거나 예외로 돌리면 빠진다. */
export interface MaskedWord {
  word: string;
  seen: number;
  firstAt: string;
  lastAt: string;
}

export interface PseudonymException {
  id: string;
  word: string;
  createdAt: string;
}

export interface PseudonymCreate {
  kind: PseudonymKind;
  surface: string;
  memberId?: string;
  token?: string;
  self?: boolean;
}

/**
 * 전송 기록(ai_calls). 보낸 글·응답은 가명본 그대로, 보류·중단은 보낸 글이 비어 있다.
 * pending 은 보내기 전에 먼저 쓴 행(결과 전), interrupted 는 보내는 도중 서버가 멈춰 다음 시작에 정리된 행(보냈을 수 있음, 결과 모름).
 */
export interface AICall {
  id: string;
  purpose: string;
  memberId: string | null;
  sourceKind: string | null;
  sourceId: string | null;
  sentText: string;
  leakCheck: string;
  responseText: string | null;
  model: string | null;
  latencyMs: number | null;
  status: "ok" | "failed" | "held" | "blocked" | "pending" | "interrupted";
  errorCode: string | null;
  createdAt: string;
}

export const pseudonymKeys = {
  dict: ["pseudonyms"] as const,
  calls: ["ai-calls"] as const,
};

export async function getPseudonyms(): Promise<{ entries: PseudonymEntry[]; exceptions: PseudonymException[]; masked: MaskedWord[] }> {
  const d = await apiGet<{ entries: PseudonymEntry[]; exceptions: PseudonymException[]; masked?: MaskedWord[] }>("/pseudonyms");
  return { ...d, masked: d.masked ?? [] };
}

/** 가린 낱말을 등록하지 않고 목록에서 치운다(낱말은 실명일 수 있어 주소가 아니라 본문으로). */
export function dismissMasked(word: string): Promise<void> {
  return apiPost<void>("/pseudonyms/masked/dismiss", { word });
}

export function addPseudonym(input: PseudonymCreate): Promise<PseudonymEntry> {
  return apiPost<PseudonymEntry>("/pseudonyms", input);
}

export function deletePseudonym(id: string): Promise<void> {
  return apiDelete(`/pseudonyms/${encodeURIComponent(id)}`);
}

export function addException(word: string): Promise<PseudonymException> {
  return apiPost<PseudonymException>("/pseudonym-exceptions", { word });
}

export function deleteException(id: string): Promise<void> {
  return apiDelete(`/pseudonym-exceptions/${encodeURIComponent(id)}`);
}

export async function listAICalls(limit = 50): Promise<AICall[]> {
  return (await apiGet<{ calls: AICall[] }>(`/ai-calls?limit=${limit}`)).calls;
}
