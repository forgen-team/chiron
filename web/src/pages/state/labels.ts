import type { BasisMode, InterventionKind, StateCheck } from "@/src/shared/api/state";
import { t } from "@/src/shared/i18n";
import { storedDay } from "@/src/shared/lib/format";
import { quoted } from "@/src/shared/lib/quote";

/*
 * 아래 이름표들은 읽을 때마다 지금 언어로 돌려준다(getter — 그리는 컴포넌트가 useT/useLang 으로 다시 그린다).
 * 모양은 예전 그대로라 가져다 쓰는 쪽(근거 후보 화면 등)은 고치지 않아도 된다.
 */

/** 상태 축 4개(고정) — 화면 순서. */
export const STATE_AXES = ["st_stress", "st_motivation", "st_energy", "st_engagement"] as const;

export const STATE_AXIS_SHORT: Record<string, string> = {
  get st_stress() { return t("state.axis.stress"); },
  get st_motivation() { return t("state.axis.motivation"); },
  get st_energy() { return t("state.axis.energy"); },
  get st_engagement() { return t("state.axis.engagement"); },
};

function scale(axis: "stress" | "motivation" | "energy" | "engagement"): [string, string, string] {
  return [t(`state.scale.${axis}_low`), t("state.scale.mid"), t(`state.scale.${axis}_high`)];
}

/** 5단계 범례(표: 1·3·5). 축 이름과 같이만 보인다. */
export const STATE_SCALE: Record<string, [string, string, string]> = {
  get st_stress() { return scale("stress"); },
  get st_motivation() { return scale("motivation"); },
  get st_energy() { return scale("energy"); },
  get st_engagement() { return scale("engagement"); },
};

export const MODE_TEXT: Record<BasisMode, string> = {
  get said() { return t("state.mode.said"); },
  get did() { return t("state.mode.did"); },
};

export const INTERVENTION_KIND: Record<InterventionKind, string> = {
  get reduce_load() { return t("state.kind.reduce_load"); },
  get role_change() { return t("state.kind.role_change"); },
  get praise_public() { return t("state.kind.praise_public"); },
  get praise_private() { return t("state.kind.praise_private"); },
  get meeting() { return t("state.kind.meeting"); },
  get rest() { return t("state.kind.rest"); },
  get support() { return t("state.kind.support"); },
  get other() { return t("state.kind.other"); },
};

/** "스트레스 4" / "에너지 모름". */
export function checkValue(c: { axisKey: string; level: number | null }): string {
  return `${STATE_AXIS_SHORT[c.axisKey] ?? c.axisKey} ${c.level ?? t("state.unknown")}`;
}

/** 체크 기록 한 줄: "11월 24일 스트레스 4 「장애 당번 겹침」(본인이 말함)" — 본 날은 하루 단위 값(storedDay). */
export function checkLine(c: StateCheck): string {
  // 인용 표시는 quoted 가 붙인다 — 메모에 이미 따옴표가 있으면 겹치지 않게(oss-r7 M6).
  return t("state.check_line", { day: storedDay(c.observedAt), value: checkValue(c), note: quoted(c.basisNote), mode: MODE_TEXT[c.basisMode] });
}
