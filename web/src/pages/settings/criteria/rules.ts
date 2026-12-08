import type { RuleParams } from "@/src/shared/api/state";
import { t, type MessageKey } from "@/src/shared/i18n";

/** 규칙의 문턱 칸(표). 글자는 사전 키 — 그릴 때 t(). */
export interface RuleField { key: keyof RuleParams; label: MessageKey; hint?: MessageKey; step?: number; max?: number }

export interface RuleDef {
  key: string;
  label: MessageKey;
  fields: RuleField[];
  /** 행 한 줄 요약("14일 안에 1번 보면") — 사전 키, 자리는 규칙 값 이름 그대로. */
  summary: MessageKey;
}

/** 규칙별 이름·문턱 칸·한 줄 요약(criteria). */
export const RULES: RuleDef[] = [
  { key: "stress_new", label: "settings.rule.stress_new", summary: "settings.rule.summary.stress_new",
    fields: [{ key: "window", label: "settings.rule.field.window" }, { key: "count", label: "settings.rule.field.count_seen" }] },
  { key: "state_drop", label: "settings.rule.state_drop", summary: "settings.rule.summary.state_drop",
    fields: [{ key: "step", label: "settings.rule.field.step" }, { key: "max_gap_days", label: "settings.rule.field.max_gap_days" }] },
  { key: "state_low_streak", label: "settings.rule.state_low_streak", summary: "settings.rule.summary.state_low_streak",
    fields: [{ key: "n", label: "settings.rule.field.n", hint: "settings.rule.field.n_hint" }] },
  { key: "state_stale", label: "settings.rule.state_stale", summary: "settings.rule.summary.state_stale",
    fields: [{ key: "days", label: "settings.rule.field.days" }] },
  { key: "no_meeting", label: "settings.rule.no_meeting", summary: "settings.rule.summary.no_meeting",
    fields: [{ key: "factor", label: "settings.rule.field.factor", step: 0.1 }] },
  { key: "delay_streak", label: "settings.rule.delay_streak", summary: "settings.rule.summary.delay_streak",
    fields: [{ key: "count", label: "settings.rule.field.count_streak" }] },
  { key: "conflict_rise", label: "settings.rule.conflict_rise", summary: "settings.rule.summary.conflict_rise",
    fields: [{ key: "window", label: "settings.rule.field.window" }, { key: "count", label: "settings.rule.field.count_new" }] },
  // 슬랙 요즘 변화(본인 평소와 비교) — percent 는 정수 %.
  { key: "tone_shorter", label: "settings.rule.tone_shorter", summary: "settings.rule.summary.tone_shorter",
    fields: [{ key: "percent", label: "settings.rule.field.percent_shorter", max: 100 }] },
  { key: "tone_plainer", label: "settings.rule.tone_plainer", summary: "settings.rule.summary.tone_plainer",
    fields: [{ key: "percent", label: "settings.rule.field.percent_plainer", max: 100 }] },
  { key: "posts_drop", label: "settings.rule.posts_drop", summary: "settings.rule.summary.posts_drop",
    fields: [{ key: "percent", label: "settings.rule.field.percent_posts", max: 100 }] },
  { key: "reply_slower", label: "settings.rule.reply_slower", summary: "settings.rule.summary.reply_slower",
    fields: [{ key: "factor", label: "settings.rule.field.factor_reply", step: 0.1 }] },
  // 고정 기준 — 문턱 칸 없이 켜고 끄기만.
  { key: "late_night", label: "settings.rule.late_night", summary: "settings.rule.summary.late_night", fields: [] },
  { key: "weekend", label: "settings.rule.weekend", summary: "settings.rule.summary.weekend", fields: [] },
];

/** 규칙 이름(지금 언어 — 그리는 컴포넌트가 useT 를 쓴다). 모르는 규칙은 키 그대로. */
export function ruleLabel(key: string): string {
  const rule = RULES.find((r) => r.key === key);
  return rule ? t(rule.label) : key;
}

/** 요약 한 줄. 빈 값은 "—". */
export function ruleSummary(key: string, params: RuleParams): string {
  const rule = RULES.find((r) => r.key === key);
  if (!rule) { return ""; }
  const values: Record<string, string | number> = Object.fromEntries(["window", "count", "step", "n", "days", "factor", "percent"].map((k) => [k, params[k as keyof RuleParams] ?? "—"]));
  // 날 수(window·days)는 단위까지 사전에서 — 1 이면 "1 day"(영어 단수).
  for (const k of ["window", "days"] as const) {
    const v = params[k];
    if (typeof v === "number") { values[k] = t("settings.rule.days", { count: v }); }
  }
  return t(rule.summary, values);
}

/** 성향 6개(~) — 중요도·근거 무게는 성향에만 있다. [키, 사전 키]. */
export const TRAIT_AXES: [string, MessageKey][] = [
  ["intake", "settings.trait.intake"], ["blocked", "settings.trait.blocked"], ["feedback", "settings.trait.feedback"],
  ["motivation_drivers", "settings.trait.motivation_drivers"], ["stress_signs", "settings.trait.stress_signs"], ["channel", "settings.trait.channel"],
];

export function traitLabel(key: string): string {
  const axis = TRAIT_AXES.find(([k]) => k === key);
  return axis ? t(axis[1]) : key;
}
