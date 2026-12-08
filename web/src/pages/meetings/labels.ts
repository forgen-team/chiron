import type { CandidateState, Outcome } from "@/src/shared/api/meetings";
import { STATE_AXIS_SHORT } from "@/src/pages/state/labels";
import { t } from "@/src/shared/i18n";

/*
 * 아래 이름표들은 읽을 때마다 지금 언어로 돌려준다(getter — 그리는 컴포넌트가 useT/useLang 으로 다시 그린다).
 * 모양은 예전 그대로라 가져다 쓰는 쪽은 고치지 않아도 된다.
 */

/** 준비한 질문 결과(물었음/못 물음/답하기 싫어함 — 거부·모름도 정상 값). */
export const OUTCOME_LABEL: Record<Outcome, string> = {
  get asked() { return t("meetings.outcome.asked"); },
  get not_asked() { return t("meetings.outcome.not_asked"); },
  get declined() { return t("meetings.outcome.declined"); },
  get observed() { return t("meetings.outcome.observed"); },
  get not_observed() { return t("meetings.outcome.not_observed"); },
};

/** 민감 표시(지시 5). */
export const SENSITIVE_LABEL: Record<string, string> = {
  get health() { return t("meetings.sensitive.health"); },
  get family() { return t("meetings.sensitive.family"); },
  get religion() { return t("meetings.sensitive.religion"); },
  get politics() { return t("meetings.sensitive.politics"); },
  get sex_life() { return t("meetings.sensitive.sex_life"); },
  get union() { return t("meetings.sensitive.union"); },
  get criminal_record() { return t("meetings.sensitive.criminal_record"); },
  get other() { return t("meetings.sensitive.other"); },
};

export const STATE_LABEL: Record<CandidateState, string> = {
  get pending() { return t("meetings.candidate_state.pending"); },
  get approved() { return t("meetings.candidate_state.approved"); },
  get edited() { return t("meetings.candidate_state.edited"); },
  get discarded() { return t("meetings.candidate_state.discarded"); },
};

/** 상태 축 이름 — 상태 화면과 같은 이름. */
export const STATE_AXIS_LABEL: Record<string, string> = STATE_AXIS_SHORT;

export function sensitiveText(flags: string[]): string {
  return flags.map((f) => SENSITIVE_LABEL[f] ?? f).join("·");
}
