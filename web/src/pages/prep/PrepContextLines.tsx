import type { PrepContext } from "@/src/shared/api/scenarios";
import { t } from "@/src/shared/i18n";
import { daysSince } from "./labels";

/** "오늘" / "n일 전"(하루 단위). 지금 언어로 — 그리는 컴포넌트가 useT 로 다시 그린다. */
export function ago(iso: string): string {
  const n = daysSince(iso);
  return n === 0 ? t("prep.today") : t("prep.days_ago", { count: n });
}

/**
 * 상태 체크 줄(상태 축과 면담 준비): 상태 축은 질문 3개에 넣지 않고, 마지막 확정 체크가
 * 상태 최근성(기본 21일)을 넘었으면 "이번 면담 뒤 상태 체크하기", 열린 조치가 있으면 "조치 뒤 체크 n건".
 * 판단은 서버가 확정된 state_checks 로만 한다(AI 후보는 쓰지 않음).
 */
export function stateCheckLine(context: PrepContext): string {
  const check = context.lastStateCheckAt;
  const intervention = context.openIntervention;
  return [
    t("prep.state_check.line", { when: check ? t("prep.state_check.last", { ago: ago(check) }) : t("prep.state_check.none") }),
    context.stateCheckDue ? ` — ${t("prep.state_check.due", { days: context.stateRecencyDays })}` : "",
    intervention ? ` · ${t("prep.state_check.open_action", { summary: intervention.summary, count: intervention.checksAfter })}` : "",
  ].join("");
}
