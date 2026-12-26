import { useId } from "react";
import { Link } from "react-router-dom";
import { HoldNotice } from "@/src/pages/meetings/HoldNotice";
import { sensitiveNotice } from "@/src/pages/members/labels";
import { holdOf } from "@/src/shared/api/meetings";
import type { PredictionHit, RehearsalView } from "@/src/shared/api/rehearsals";
import { Button, EmptyState, Section, Skeleton, TextField } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { Radio } from "@/src/shared/ui/Radio";
import { SaveError } from "@/src/shared/ui/SaveError";
import { HIT_LABEL, hitOf } from "./labels";
import type { RehearsalMutations } from "./RehearsalPage";

const HITS: PredictionHit[] = ["hit", "partial", "miss"];
export const NONE_BRANCH = "none";

/** 5 실제 결과 입력(Footer "결과 저장"이 저장한다): 실제 반응 · 맞은 갈래(없음 포함) · 내 예측 맞음/부분/아님. */
export interface OutcomeDraft {
  actual: string;
  /** 갈래 id, "none"(없음), 아직 안 고름 "" */
  branch: string;
  hit: PredictionHit | "";
}

export function draftOfOutcome(view: RehearsalView): OutcomeDraft {
  const r = view.rehearsal;
  return { actual: r.actualReaction ?? "", branch: r.outcomeAt ? (r.actualBranchId ?? NONE_BRANCH) : "", hit: hitOf(r.myPredictionHit) ?? "" };
}

export function outcomeReady(d: OutcomeDraft): boolean {
  return d.actual.trim() !== "" && d.branch !== "" && d.hit !== "";
}

export function OutcomeForm({ view, draft, onDraft }: { view: RehearsalView; draft: OutcomeDraft; onDraft: (d: OutcomeDraft) => void }) {
  const id = useId();
  const t = useT();
  return (
    <div className="flex flex-col gap-6">
      <Section title={t("practice.actual")}>
        <TextField multiline label={<span className="sr-only">{t("practice.actual")}</span>} placeholder={t("practice.actual_placeholder")} description={sensitiveNotice()}
          value={draft.actual} textareaProps={{ maxLength: 3000 }} onValueChange={({ value }) => onDraft({ ...draft, actual: value })} />
      </Section>
      <Section title={t("practice.matched_branch")}>
        <fieldset className="flex flex-wrap gap-x-4 text-sm">
          <legend className="sr-only">{t("practice.matched_branch")}</legend>
          {view.branches.map((b) => (
            <Radio key={b.id} className="inline-flex gap-2" inputClassName="h-4 w-4 accent-accent" name={`${id}-b`} value={b.id} label={String(b.rank)}
              checked={draft.branch === b.id} onChange={() => onDraft({ ...draft, branch: b.id })} />
          ))}
          <Radio className="inline-flex gap-2" inputClassName="h-4 w-4 accent-accent" name={`${id}-b`} value={NONE_BRANCH} label={t("practice.none")}
            checked={draft.branch === NONE_BRANCH} onChange={() => onDraft({ ...draft, branch: NONE_BRANCH })} />
        </fieldset>
      </Section>
      <Section title={t("practice.my_prediction")}>
        <fieldset className="flex flex-wrap gap-x-4 text-sm">
          <legend className="sr-only">{t("practice.my_prediction")}</legend>
          {HITS.map((h) => (
            <Radio key={h} className="inline-flex gap-2" inputClassName="h-4 w-4 accent-accent" name={`${id}-h`} value={h} label={HIT_LABEL[h]}
              checked={draft.hit === h} onChange={() => onDraft({ ...draft, hit: h })} />
          ))}
        </fieldset>
      </Section>
    </div>
  );
}

/**
 * 결과를 저장한 뒤: 근거 후보는 여기서 승인하지 않는다(근거 후보 처리는 근거 후보 화면 한 곳) —
 * 뽑는 중·보류 안내·다시 뽑기만 이 화면에 두고, 후보가 생기면 근거 후보 화면으로 보낸다.
 */
export function OutcomeSaved({ view, m }: { view: RehearsalView; m: RehearsalMutations }) {
  const t = useT();
  // 보류·중단: 방금 뽑기의 오류, 없으면 저장된 것(새로 고친 뒤에도 이유가 남는다).
  const hold = holdOf(m.extract.error, view.notes);
  const state = view.rehearsal.extractionState;
  const count = view.candidates.length;
  // 서버가 빈 목록을 null 로 줄 수 있다(면담 기록과 같은 notes 모양).
  const joined = view.notes.joined ?? [];
  if (m.extract.isPending || state === "pending") {
    return <div aria-busy="true" aria-label={t("practice.extracting")}><Skeleton lines={3} /></div>;
  }
  const retry = state === "failed" || state === "none" || state === null;
  const title = count > 0 ? t("practice.saved_with", { count }) : t("practice.saved");
  return (
    <div className="flex flex-col gap-3">
      {hold ? <HoldNotice held={hold.held} findings={hold.findings} busy={m.extract.isPending} onRetry={() => m.extract.mutate()} /> : null}
      {m.extract.isError && !hold ? <SaveError error={m.extract.error} /> : null}
      {joined.length > 0 && !view.notes.joinedAck ? (
        <div role="note" className="flex flex-col gap-2 bg-warning-subtle p-3 text-sm text-fg">
          <p>{t("practice.joined", { list: joined.map((j) => `「${j.text}」 → ${j.display}`).join(", ") })}</p>
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" loading={m.joins.isPending} onClick={() => m.joins.mutate()}>{t("practice.joined_ok")}</Button>
            <Button asChild variant="ghost"><Link to="/settings/pseudonyms">{t("practice.joined_separate")}</Link></Button>
          </div>
        </div>
      ) : null}
      <EmptyState title={title}
        description={count === 0 && state === "done" ? t("practice.no_candidates") : undefined}
        action={count > 0 ? (
          <Button asChild variant="primary"><Link to={`/review?member=${encodeURIComponent(view.rehearsal.memberId)}&source=practice`}>{t("practice.review_candidates")}</Link></Button>
        ) : retry && !hold ? (
          <Button variant="secondary" loading={m.extract.isPending} onClick={() => m.extract.mutate()}>{t("practice.extract")}</Button>
        ) : undefined} />
    </div>
  );
}
