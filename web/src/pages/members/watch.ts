import type { FeedbackChoiceKey, Portrait, PortraitItem } from "@/src/shared/api/portrait";
import { t, type MessageKey } from "@/src/shared/i18n";
import type { WatchItem } from "@/src/shared/ui/WhyLine";

/**
 * 설계 결정 21: 근거가 1~2개뿐인 판단은 본문에서 빼고 '더 지켜볼 것'에 접는다.
 * 팀장이 쓰거나 고친 것(origin lead)은 팀장의 판단이라 늘 본문에 둔다.
 */
export function inBody(item: Pick<PortraitItem, "basis" | "origin">): boolean {
  return item.origin === "lead" || !item.basis || !item.basis.weak;
}

export const CHOICE_LABEL: Record<FeedbackChoiceKey, Record<string, MessageKey>> = {
  where: { public: "members.portrait.where_public", private: "members.portrait.where_private" },
  how: { direct: "members.portrait.how_direct", question: "members.portrait.how_question" },
  medium: { written: "members.portrait.medium_written", spoken: "members.portrait.medium_spoken" },
};

export const CHOICE_KEYS: FeedbackChoiceKey[] = ["where", "how", "medium"];

/** 피드백 칩이 본문에 켜질지 — 근거가 약한 AI 칩은 끄고 '더 지켜볼 것'으로. */
export function chipInBody(p: Portrait, k: FeedbackChoiceKey): boolean {
  const b = p.feedback.basis?.[k];
  return p.feedback[k] !== "" && (p.feedback.origin === "lead" && !b ? true : !b || !b.weak);
}

/** 밀어줄 방향이 본문에 설지 — 근거가 약한 AI 방향은 '더 지켜볼 것'으로. */
export function pushInBody(p: Portrait): boolean {
  return p.push.title !== "" && inBody({ basis: p.push.basis ?? null, origin: p.push.origin });
}

/** 이 사람 화면의 약한 판단 전부: 6축 요약 → 잘 맞는 것 → 피할 것 → 피드백 칩 → 밀어줄 방향. */
export function watchItems(p: Portrait): WatchItem[] {
  const out: WatchItem[] = [];
  for (const tr of p.traits ?? []) {
    if (tr.basis.weak) { out.push({ key: `trait-${tr.axisKey}`, where: tr.axisLabel, text: tr.text, basis: tr.basis }); }
  }
  const items = (list: PortraitItem[], title: MessageKey) => {
    for (const it of list) {
      if (!inBody(it) && it.basis) { out.push({ key: it.id, where: `${t(title)} · ${it.axisLabel}`, text: it.text, basis: it.basis }); }
    }
  };
  items(p.works, "members.portrait.works");
  items(p.avoid, "members.portrait.avoid");
  for (const k of CHOICE_KEYS) {
    const b = p.feedback.basis?.[k];
    const v = p.feedback[k];
    if (v && b && !chipInBody(p, k)) {
      out.push({ key: `fb-${k}`, where: t("members.portrait.feedback"), text: t(CHOICE_LABEL[k][v]), basis: b });
    }
  }
  if (p.push.title && p.push.basis && !pushInBody(p)) {
    out.push({ key: "push", where: t("members.portrait.push"), text: p.push.title, basis: p.push.basis });
  }
  return out;
}
