import { useQuery } from "@tanstack/react-query";
import { HoldNotice } from "@/src/pages/meetings/HoldNotice";
import { CONFIDENCE_LABEL } from "@/src/pages/members/labels";
import { ApiError } from "@/src/shared/api/client";
import { findingsOf } from "@/src/shared/api/meetings";
import type { Branch, BranchBasis, RehearsalView } from "@/src/shared/api/rehearsals";
import { getAxes, teamKeys, type AxisCard } from "@/src/shared/api/team";
import { Button, Section, Skeleton, TextField } from "@forgen-team/ui";
import { t, useT } from "@/src/shared/i18n";
import { Radio } from "@/src/shared/ui/Radio";
import { SaveError } from "@/src/shared/ui/SaveError";
import type { RehearsalMutations } from "./RehearsalPage";

/** 1 상황: 연습을 만들 때 적은 상황(고칠 수 없다 — 바꾸려면 새 연습). */
export function SituationStep({ view }: { view: RehearsalView }) {
  const t = useT();
  return (
    <Section title={t("practice.situation_title")}>
      <p className="text-sm text-fg">{view.rehearsal.situation}</p>
    </Section>
  );
}

interface PredictionProps {
  view: RehearsalView;
  text: string;
  onText: (text: string) => void;
  error: string | null;
}

/** 2 내 예측: 먼저 적어야 갈래가 보인다(서버도 순서를 강제). 저장은 Footer "가능한 반응 보기"가 하고, 저장하면 잠겨 고칠 수 없다. */
export function PredictionStep({ view, text, onText, error }: PredictionProps) {
  const t = useT();
  const r = view.rehearsal;
  return (
    <Section title={t("practice.prediction_title", { name: view.memberName })}>
      {r.myPredictionAt ? (
        <p className="text-sm text-fg">「{r.myPrediction}」 <span className="text-fg-secondary">{t("practice.prediction_locked")}</span></p>
      ) : (
        <div className="flex flex-col gap-3">
          <TextField multiline label={t("practice.prediction_label")} description={t("practice.prediction_help")}
            placeholder={t("practice.prediction_placeholder")} value={text} textareaProps={{ maxLength: 300 }} onValueChange={({ value }) => onText(value)} />
          <SaveError message={error} />
        </div>
      )}
    </Section>
  );
}

interface BranchesProps {
  view: RehearsalView;
  m: RehearsalMutations;
  chosen: string | null;
  onChoose: (branchId: string) => void;
}

/** 3 가능한 반응 3~4갈래(가능성 순, 대비용). 갈래마다 근거 성향·확신도, '모름 기반' 표시. 하나를 골라 말하기 연습으로. */
export function BranchesStep({ view, m, chosen, onChoose }: BranchesProps) {
  const t = useT();
  const axes = useQuery({ queryKey: teamKeys.axes(view.rehearsal.memberId), queryFn: () => getAxes(view.rehearsal.memberId), enabled: view.branches.length > 0 });
  const findings = findingsOf(m.branches.error);
  const locked = view.rehearsal.myPredictionAt !== null;
  const title = view.branches.length ? t("practice.branches_count", { count: view.branches.length }) : t("practice.step.branches");
  return (
    <Section title={title}>
      <div className="flex flex-col gap-3">
        {view.topMissStreak ? <p role="note" className="text-sm text-warning">{t("practice.top_miss")}</p> : null}
        {!locked ? <p className="text-sm text-fg-secondary">{t("practice.branches_locked")}</p> : null}
        {m.branches.isPending ? <div aria-busy="true" aria-label={t("practice.branches_making")}><Skeleton lines={4} /></div> : null}
        {locked && view.branches.length === 0 && !m.branches.isPending ? (
          <Button variant="primary" className="self-start" onClick={() => m.branches.mutate()}>{t("practice.next.branches")}</Button>
        ) : null}
        {findings ? <HoldNotice held={m.branches.error instanceof ApiError && m.branches.error.code === "PSEUDONYM_HOLD"} findings={findings} busy={m.branches.isPending} onRetry={() => m.branches.mutate()} /> : null}
        {m.branches.isError && !findings ? <SaveError error={m.branches.error} /> : null}
        {view.branches.length > 0 ? (
          <fieldset className="flex flex-col">
            <legend className="sr-only">{t("practice.branch_pick")}</legend>
            {view.branches.map((b) => (
              <BranchRow key={b.id} branch={b} axes={axes.data ?? []} chosen={b.id === chosen} onChoose={() => onChoose(b.id)} />
            ))}
          </fieldset>
        ) : null}
      </div>
    </Section>
  );
}

function BranchRow({ branch, axes, chosen, onChoose }: { branch: Branch; axes: AxisCard[]; chosen: boolean; onChoose: () => void }) {
  const t = useT();
  return (
    <div className="border-b border-line py-2 text-sm last:border-b-0">
      <Radio name="branch" className="items-start py-1" inputClassName="mt-1 h-4 w-4 accent-accent" checked={chosen} onChange={onChoose}
        label={(
          <span className="flex flex-col gap-1">
            <span className="text-fg"><span className="font-medium">{branch.rank}</span> {branch.fromUnknown ? <span className="text-fg-secondary">{t("practice.from_unknown")}</span> : null}{branch.summary}</span>
            <span className="text-fg-secondary">「{branch.sampleReply}」</span>
            <span className="flex flex-col gap-1 text-xs text-fg-secondary">
              {branch.basis.length === 0 ? <span>{t("practice.basis_none")}</span> : branch.basis.map((x, i) => <span key={i}>{basisText(x, axes)}</span>)}
            </span>
          </span>
        )} />
    </div>
  );
}

/** "근거: 일 받는 방식(중간) 「맥락부터…」" / "모름 기반: 피드백 수용 성향에 근거 없음". 지금 언어로(그리는 BranchRow 가 useT 를 쓴다). */
function basisText(x: BranchBasis, axes: AxisCard[]): string {
  const axis = axes.find((a) => a.key === x.axisKey);
  const label = axis?.label ?? x.axisKey;
  if (!x.hypothesisId) { return t("practice.basis_unknown", { axis: label }); }
  const h = axis?.hypotheses.find((y) => y.id === x.hypothesisId);
  const quote = axis?.evidence.find((e) => x.evidenceIds.includes(e.id))?.quote;
  const level = h ? CONFIDENCE_LABEL[h.confidence] : "";
  return t("practice.basis", { text: `${label}${level ? `(${level})` : ""}${h ? ` "${h.statement}"` : ""}${quote ? ` 「${quote}」` : ""}` });
}
