import type { PredictionHit } from "@/src/shared/api/rehearsals";
import { t, type MessageKey } from "@/src/shared/i18n";

/** 내 예측 맞음·부분·아님 — 읽을 때 지금 언어로(그리는 컴포넌트가 useT/useLang 을 쓴다). */
export const HIT_LABEL: Record<PredictionHit, string> = {
  get hit() { return t("practice.hit.hit"); },
  get partial() { return t("practice.hit.partial"); },
  get miss() { return t("practice.hit.miss"); },
};

/** 저장된 1·0.5·0 → 고른 값. */
export function hitOf(v: number | null): PredictionHit | null {
  if (v === null) { return null; }
  if (v >= 1) { return "hit"; }
  return v > 0 ? "partial" : "miss";
}

/** 비율 → "50%" (없으면 "—"). */
export function percent(v: number | null): string {
  return v === null ? "—" : `${Math.round(v * 100)}%`;
}

/** 연습 단계. 폰에서는 한 번에 한 단계. 그릴 때 t(key). */
export const STEPS: readonly MessageKey[] = [
  "practice.step.situation", "practice.step.prediction", "practice.step.branches", "practice.step.speak", "practice.step.outcome",
];
export type StepIndex = 0 | 1 | 2 | 3 | 4;
