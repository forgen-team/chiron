import type { ScenarioKind } from "@/src/shared/api/scenarios";
import { t } from "@/src/shared/i18n";

/*
 * 아래 이름표들은 읽을 때마다 지금 언어로 돌려준다(getter — 그리는 컴포넌트가 useT/useLang 으로 다시 그린다).
 * 모양은 예전 그대로라 가져다 쓰는 쪽(설정의 질문 은행, 면담 화면)은 고치지 않아도 된다.
 */

/** 종류 글자("B·과거 사례"). */
export const KIND_LABEL: Record<ScenarioKind, string> = {
  get A_pref() { return t("prep.kind_label.a_pref"); },
  get B_past() { return t("prep.kind_label.b_past"); },
  get C_situation() { return t("prep.kind_label.c_situation"); },
  get D_observe() { return t("prep.kind_label.d_observe"); },
};

/** 면담 화면 질문 줄의 짧은 종류 글자("과거 사례 · 왜: …"). 설정의 질문 은행도 쓴다. */
export const KIND_SHORT: Record<string, string> = {
  get A_pref() { return t("prep.kind.a_pref"); },
  get B_past() { return t("prep.kind.b_past"); },
  get C_situation() { return t("prep.kind.c_situation"); },
  get D_observe() { return t("prep.kind.d_observe"); },
};

export const QUESTION_KINDS: ScenarioKind[] = ["A_pref", "B_past", "C_situation"];
export const ALL_KINDS: ScenarioKind[] = [...QUESTION_KINDS, "D_observe"];

/** 신호 목적 이름(규칙, 주소 ?signal= 값). */
export const PURPOSE_LABEL: Record<string, string> = {
  get delay_streak() { return t("prep.purpose.delay_streak"); },
  get no_meeting() { return t("prep.purpose.no_meeting"); },
  get conflict_rise() { return t("prep.purpose.conflict_rise"); },
  get stress_new() { return t("prep.purpose.stress_new"); },
  get state_drop() { return t("prep.purpose.state_drop"); },
  get state_low_streak() { return t("prep.purpose.state_low_streak"); },
  get state_stale() { return t("prep.purpose.state_stale"); },
  get tone_shorter() { return t("prep.purpose.tone_shorter"); },
  get tone_plainer() { return t("prep.purpose.tone_plainer"); },
  get posts_drop() { return t("prep.purpose.posts_drop"); },
  get reply_slower() { return t("prep.purpose.reply_slower"); },
  get late_night() { return t("prep.purpose.late_night"); },
  get weekend() { return t("prep.purpose.weekend"); },
};

/** 저장된 UTC 시각 → 오늘(사용자 시간대 날짜) 기준 지난 날 수. */
export function daysSince(iso: string, now = new Date()): number {
  const today = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate());
  const d = new Date(iso);
  // 날짜만("YYYY-MM-DD")은 UTC 자정으로 읽히므로 UTC 날짜, 시각이 있으면 오늘과 같은 현지 날짜로 센다
  // (섞으면 한국 시간 0~9시에 하루가 더 세어졌다).
  const day = /^\d{4}-\d{2}-\d{2}$/.test(iso)
    ? Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate())
    : Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  return Math.max(0, Math.round((today - day) / 86_400_000));
}
