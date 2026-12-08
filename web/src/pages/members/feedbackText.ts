import type { DraftFallback, DraftItem, FeedbackDraft, FeedbackKind } from "@/src/shared/api/feedbackDrafts";
import { t, type MessageKey } from "@/src/shared/i18n";
import { quoted } from "@/src/shared/lib/quote";
import { MODE_LABEL, shortDate } from "./labels";

/** 종류 이름(화면·복사 글 머리). "평가"·"점수" 낱말은 쓰지 않는다. */
export function kindLabel(kind: FeedbackKind): string {
  return t(kind === "strength" ? "members.fb.kind.strength" : "members.fb.kind.improve");
}

export function kindOptions() {
  return (["strength", "improve"] as const).map((k) => ({ value: k, label: kindLabel(k) }));
}

const PERIODS: { value: string; key: MessageKey }[] = [
  { value: "30", key: "members.fb.period_30" },
  { value: "90", key: "members.fb.period_90" },
  { value: "180", key: "members.fb.period_180" },
  { value: "0", key: "members.fb.period_all" },
];

export function periodOptions() {
  return PERIODS.map((p) => ({ value: p.value, label: t(p.key) }));
}

/** AI 를 바랐는데 기본 틀로 만든 까닭(상태 한 줄) — 사전 키. */
export const FALLBACK_TEXT: Record<Exclude<DraftFallback, "">, MessageKey> = {
  ai_unavailable: "members.fb.fallback.ai_unavailable",
  ai_failed: "members.fb.fallback.ai_failed",
  held: "members.fb.fallback.held",
  blocked: "members.fb.fallback.blocked",
  unusable_reply: "members.fb.fallback.unusable_reply",
  no_valid_items: "members.fb.fallback.no_valid_items",
};

/** 항목의 근거 한 줄: "11/12 · 일 받는 방식 · 행동 「…」"(영어 “…”). */
export function citeLine(item: DraftItem): string[] {
  return item.evidence.map((c) => `${shortDate(c.observedAt)} · ${c.axisLabel} · ${MODE_LABEL[c.mode]} ${quoted(c.quote)}`);
}

/**
 * 복사·면담 기록에 넣을 글(지금 언어). 비어 있는 상황·영향은 칸만 남긴다(팀장이 채움).
 * withQuotes 면 항목마다 근거 인용을 붙인다.
 */
export function draftText(draft: FeedbackDraft, withQuotes: boolean): string {
  const [situation, behavior, impact, evidence] = (["members.fb.situation", "members.fb.behavior", "members.fb.impact", "members.fb.evidence"] as const).map((k) => t(k));
  const blocks = draft.items.map((it, i) => {
    const lines = [`${i + 1}. ${situation}: ${it.situation}`.trimEnd(), `   ${behavior}: ${it.behavior}`, `   ${impact}: ${it.impact}`.trimEnd()];
    if (withQuotes) { lines.push(...citeLine(it).map((c) => `   ${evidence}: ${c}`)); }
    return lines.join("\n");
  });
  return [`[${kindLabel(draft.kind)}]`, ...blocks].join("\n");
}
