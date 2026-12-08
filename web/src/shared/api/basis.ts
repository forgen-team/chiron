import type { Confidence, SourceKind } from "./team";

/**
 * 판단 밑 '왜' 줄(서버 store.Basis, 설계 결정 21): 관찰된 행동(why)·근거 수(count)·서울 날짜(days, 최근부터)와
 * 그 판단에 쓴 원문(posts — 슬랙 메시지 전문, 사람 부르기는 이름으로; 메시지가 없으면 근거 인용).
 * weak = 근거가 2개 이하 → 본문이 아니라 맨 아래 '더 지켜볼 것'에 접어 둔다.
 */
export interface BasisPost {
  evidenceId: string;
  sourceKind: SourceKind;
  at: string;
  /** 슬랙 채널(없으면 null) */
  place: string | null;
  text: string;
  permalink: string | null;
}

export interface Basis {
  why: string;
  count: number;
  days: string[];
  weak: boolean;
  /** 같은 두 수(근거 수·서로 다른 날)로 읽은 확신: 약하면 low, 5일 이상이면 high, 그 사이 medium */
  confidence: Confidence;
  posts: BasisPost[];
}

/** 근거가 넉넉해 본문에 둘 판단인지(근거 정보가 없는 옛 응답은 본문에 둔다). */
export function strongBasis(b: Basis | null | undefined): boolean {
  return !b || !b.weak;
}
