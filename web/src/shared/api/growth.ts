import { apiDelete, apiGet, apiPost, apiPut } from "./client";

/**
 * 성장 기록(서버 internal/store/growth.go, 마이그레이션 027) — 팀원 페이지 '성장 기록' 탭.
 * goal: 이번 분기 목표(없으면 null — 화면은 push, 즉 성향 표현의 밀어줄 방향을 보여 준다).
 * items: 칸(kind)별 줄 — 내가 적은 기록(origin note)과 이번 분기의 승인된 근거(origin evidence:
 * 주의할 점 → 어려웠던 것, 행동 강점 → 해낸 것). 점수·팀원 간 비교는 없다.
 */

export type GrowthKind = "thx" | "did" | "hard";

export const GROWTH_KINDS: readonly GrowthKind[] = ["thx", "did", "hard"];

export interface GrowthItem {
  id: string;
  kind: GrowthKind;
  text: string;
  /** 있었던 날 YYYY-MM-DD */
  on: string;
  /** 출처 점: s = 슬랙 근거, m = 1:1·직접 적은 것 */
  source: "s" | "m";
  origin: "note" | "evidence";
  axisKey: string | null;
}

export interface Growth {
  quarter: string;
  from: string;
  to: string;
  goal: { title: string; body: string; updatedAt: string } | null;
  push: { title: string; body: string } | null;
  items: GrowthItem[];
}

export const growthKeys = {
  member: (memberId: string) => ["growth", memberId] as const,
};

const base = (memberId: string) => `/members/${encodeURIComponent(memberId)}/growth`;

export function getGrowth(memberId: string): Promise<Growth> {
  return apiGet<Growth>(base(memberId));
}

export function setGrowthGoal(memberId: string, goal: { title: string; body: string }): Promise<Growth> {
  return apiPut<Growth>(base(memberId), goal);
}

export function addGrowthNote(memberId: string, note: { kind: GrowthKind; text: string }): Promise<Growth> {
  return apiPost<Growth>(`${base(memberId)}/notes`, note);
}

export function deleteGrowthNote(memberId: string, noteId: string): Promise<void> {
  return apiDelete(`${base(memberId)}/notes/${encodeURIComponent(noteId)}`);
}
