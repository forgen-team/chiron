import { useState } from "react";
import { CandidateCard } from "@/src/pages/meetings/CandidateCard";
import { STATE_AXIS_SHORT } from "@/src/pages/state/labels";
import { LevelPicker } from "@/src/pages/state/StateCheckForm";
import type { Decision } from "@/src/shared/api/meetings";
import type { ReviewCandidate, ReviewStateCandidate } from "@/src/shared/api/review";
import type { Grade } from "@/src/shared/api/team";
import { Button } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { quoted } from "@/src/shared/lib/quote";
import { touchLink } from "@/src/shared/ui/links";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { memberHref, sourceHref, sourceText, type ReviewItem } from "./reviewModel";

/** 슬랙 글은 팀원이 한 '말' — 고쳐서 승인할 때도 과거 사례(말) 이하만. 판단 점검 후보도 슬랙 글이다. */
const SLACK_GRADES: Grade[] = ["G2", "G3", "G4", "G5"];

export interface ItemHandlers {
  axisLabel: (memberId: string, key: string) => string;
  /** 고쳐서 승인에서 고를 수 있는 그 팀원의 성향(AI 가 가장 가까운 축에 붙인 후보를 사람이 고친다) */
  axisOptions?: (memberId: string) => { value: string; label: string }[];
  busyId: string | null;
  onDecide: (c: ReviewCandidate, d: Decision) => void;
  /** level null = 모름 */
  onConfirmState: (c: ReviewStateCandidate, level: number | null) => void;
  onDiscardState: (c: ReviewStateCandidate) => void;
  onUndoState: (c: ReviewStateCandidate) => void;
  /** 원문 패널에 이 후보를 연다(넓은 화면) */
  onFocus: (id: string) => void;
}

/** 후보 한 장 — 고른 장은 옅은 바탕(원문 패널이 이 장을 보인다). */
export function ReviewItemView({ item, selected, ...h }: ItemHandlers & { item: ReviewItem; selected: boolean }) {
  return (
    <div data-selected={selected || undefined} className={cn("-mx-2 px-2", selected && "bg-canvas-hover")} onClick={() => h.onFocus(item.id)}>
      {item.kind === "state" ? <StateItem c={item.c} item={item} {...h} /> : <EvidenceItem c={item.c} item={item} {...h} />}
    </div>
  );
}

/** 카드 머리 한 줄: 팀원 → 그 팀원 화면, 출처 → 그 1:1·연습 화면(화면이 없는 출처는 글자만). */
function SourceLine({ item, extra }: { item: ReviewItem; extra?: string }) {
  const t = useT();
  const href = sourceHref(item);
  const source = sourceText(item);
  return (
    <p className="flex flex-wrap items-center gap-x-1 text-xs text-fg-secondary">
      <RouterLink href={memberHref(item)} className={touchLink} aria-label={t("review.open_member", { name: item.c.memberName })}>{item.c.memberName}</RouterLink>
      {extra ? <span>· {extra}</span> : null}
      <span aria-hidden="true">·</span>
      {href ? <RouterLink href={href} className={touchLink} aria-label={t("review.open_source", { source })}>{source}</RouterLink> : <span>{source}</span>}
    </p>
  );
}

/** 서버가 기본으로 버린 민감 후보(판단한 적 없음)·아직 판단 전인 민감 후보는 접어 둔다. */
function isSensitive(c: ReviewCandidate): boolean {
  const flagged = c.sensitiveFlags.length > 0 || c.payload.sensitiveFlags.length > 0 || c.payload.defaultDiscard;
  return flagged && (c.state === "pending" || (c.state === "discarded" && !c.decidedAt));
}

function EvidenceItem({ c, item, axisLabel, axisOptions, busyId, onDecide, onFocus }: ItemHandlers & { c: ReviewCandidate; item: ReviewItem }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const busy = busyId === c.id;
  const head = `${c.memberName} · ${axisLabel(c.memberId, c.payload.axisKey)}`;
  if (isSensitive(c) && !open) {
    return (
      <article aria-label={t("review.candidate", { head })} className="flex flex-col gap-2 text-sm">
        <SourceLine item={item} extra={axisLabel(c.memberId, c.payload.axisKey)} />
        <p className="text-fg">{t("review.sensitive")}</p>
        <div className="flex flex-wrap gap-2">
          <Button variant="ghost" onClick={() => setOpen(true)}>{t("review.expand")}</Button>
          {c.state === "pending" ? <Button variant="ghost" loading={busy} onClick={() => onDecide(c, { action: "discard" })}>{t("review.discard")}</Button> : null}
        </div>
      </article>
    );
  }
  return (
    <div className="flex flex-col gap-1">
      <SourceLine item={item} />
      <CandidateCard candidate={c} axisLabel={head} axisOptions={axisOptions?.(c.memberId)} busy={busy}
        grades={c.sourceKind === "slack" ? SLACK_GRADES : undefined}
        onDecide={(d) => onDecide(c, d)} onShowInNote={() => onFocus(c.id)} />
    </div>
  );
}

const STATE_DONE: Record<Exclude<ReviewStateCandidate["state"], "pending">, MessageKey> = { confirmed: "review.approved", discarded: "review.discarded" };

/** 상태 후보: 성향이 아닌 상태 + 인용. 단계는 사용자가 1~5·모름에서 고른다(AI 는 단계를 내지 않는다, S6.5-2). 판단한 장은 [되돌리기]. */
function StateItem({ c, item, busyId, onConfirmState, onDiscardState, onUndoState }: ItemHandlers & { c: ReviewStateCandidate; item: ReviewItem }) {
  const t = useT();
  /** undefined = 아직 안 고름, null = 모름 */
  const [level, setLevel] = useState<number | null | undefined>(undefined);
  const axis = STATE_AXIS_SHORT[c.axisKey] ?? c.axisKey;
  const busy = busyId === c.id;
  return (
    <article aria-label={t("review.state_candidate_of", { axis })} className="flex flex-col gap-2 text-sm">
      <SourceLine item={item} extra={`${t("review.state_candidate")} · ${axis}`} />
      <p className="text-fg">{quoted(c.quote)}{c.statedLevel ? <span className="text-fg-secondary">{t("review.stated_level", { level: c.statedLevel })}</span> : null}</p>
      {c.state === "pending" ? (
        <>
          <LevelPicker id={`lvl-${c.id}`} axis={c.axisKey} level={level} onPick={setLevel} />
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" disabled={level === undefined} loading={busy} onClick={() => level !== undefined && onConfirmState(c, level)}>{t("review.approve")}</Button>
            <Button variant="ghost" disabled={busy} onClick={() => onDiscardState(c)}>{t("review.discard")}</Button>
          </div>
        </>
      ) : (
        <div className="flex items-center gap-2">
          <span className="text-fg-secondary">{t(STATE_DONE[c.state])}</span>
          <Button variant="ghost" size="sm" loading={busy} onClick={() => onUndoState(c)}>{t("review.undo")}</Button>
        </div>
      )}
    </article>
  );
}
