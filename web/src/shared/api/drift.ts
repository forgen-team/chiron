import type { Basis } from "./basis";
import { apiGet } from "./client";

/**
 * 요즘 변화(서버 GET /members/{id}/drift) — 본인의 평소(모은 과거 최대 8주)와 다른 것,
 * 22시 이후·주말 기준에 걸린 것만 문장 하나씩. 글자(text)는 서버가 지금 언어로 만든다.
 * 점수·순위·남과 비교 없음.
 */

export type DriftKey = "posts" | "reply_length" | "expressive" | "reply_time" | "late_night" | "weekend";

export interface DriftPost {
  id: string;
  channel: string;
  /** null = 보존 정책으로 지운 글(링크만 남음) */
  text: string | null;
  postedAt: string;
  permalink: string;
}

export interface DriftChange {
  key: DriftKey;
  /** 그 문장의 신호 규칙 키 */
  rule: string;
  /** 예: '최근 스레드 답이 평소보다 느려졌어요(최근 7일 중앙값 2시간 · 평소 10분)' */
  text: string;
  posts: DriftPost[];
  /** '왜: <행동> N번 (날짜)' — 근거 글이 2개 이하면 weak(글이 준 것은 늘 본문) */
  basis: Basis;
}

export interface Drift {
  /** none = 아직 말할 것 없음(글 없음·비교할 과거가 짧음) · same = 평소와 같음 · changed = 다른 것 있음 */
  state: "none" | "same" | "changed";
  changes: DriftChange[];
}

export const driftKeys = {
  all: ["drift"] as const,
  one: (memberId: string) => ["drift", memberId] as const,
};

export function getDrift(memberId: string): Promise<Drift> {
  return apiGet<Drift>(`/members/${encodeURIComponent(memberId)}/drift`);
}
