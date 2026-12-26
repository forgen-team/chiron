import { Children, useState, type ReactNode } from "react";
import { GRADE_LABEL, evidenceKind, POLARITY_OPTIONS, polarityTag } from "@/src/pages/members/labels";
import type { Candidate, Decision } from "@/src/shared/api/meetings";
import type { Grade, Polarity } from "@/src/shared/api/team";
import { Button, Select, TextField } from "@forgen-team/ui";
import { SwitchRow } from "@/src/shared/ui/SwitchRow";
import { useT } from "@/src/shared/i18n";
import { STATE_LABEL, sensitiveText } from "./labels";

interface CandidateCardProps {
  candidate: Candidate;
  axisLabel: string;
  busy: boolean;
  onDecide: (d: Decision) => void;
  onShowInNote: (quote: string) => void;
  /** 고쳐서 승인할 때 고를 수 있는 근거 종류(슬랙 후보는 말 G2 이하만). 없으면 전부. */
  grades?: Grade[];
  /** 고쳐서 승인에서 고를 수 있는 성향. 새 가설 후보에만 보인다(지지·반대 후보는 그 가설의 성향을 따른다). */
  axisOptions?: { value: string; label: string }[];
}

const GRADES: Grade[] = ["G1", "G2", "G3", "G4", "G5"];

/**
 * 후보 여러 장을 구분선으로 나눈 목록(카드 안 카드 대신). 카드 자체는 테두리·여백이 없어서
 * 다른 화면(슬랙 근거 후보 등)이 출처 줄을 붙여 감싸도 모양이 겹치지 않는다.
 */
export function CandidateStack({ children }: { children: ReactNode }) {
  return (
    <ul role="list" className="flex flex-col">
      {Children.map(children, (child) => <li className="border-b border-line py-4 first:pt-1 last:border-b-0">{child}</li>)}
    </ul>
  );
}

/** 근거 후보 한 장(오른쪽): 인용 · 말/행동 · 상황 · 가설 제안 → 승인 / 고쳐서 승인 / 버림. */
export function CandidateCard({ candidate, axisLabel, busy, onDecide, onShowInNote, grades = GRADES, axisOptions }: CandidateCardProps) {
  const t = useT();
  const p = candidate.payload;
  const [editing, setEditing] = useState(false);
  const [makeHypothesis, setMakeHypothesis] = useState(false);
  const [statement, setStatement] = useState(p.proposedStatement ?? "");
  const decided = candidate.state !== "pending";
  const hypothesis = makeHypothesis && statement.trim() ? { statement: statement.trim(), situation: p.situation || undefined } : undefined;

  return (
    <article aria-label={t("meetings.candidate_of", { axis: axisLabel })} className="flex flex-col gap-2 text-sm">
      <p className="text-xs text-fg-secondary">{axisLabel} · {evidenceKind(p.mode, p.grade)} · {polarityTag(p.polarity)}</p>
      <button type="button" className="w-fit text-left text-fg hover:underline" onClick={() => onShowInNote(p.quote)}>{t("meetings.quoted", { text: p.quote })}</button>
      <CandidateFacts candidate={candidate} />
      {!decided && p.relation === "new" && p.proposedStatement && !p.sensitiveFlags.length ? (
        <HypothesisProposal checked={makeHypothesis} statement={statement} onCheck={setMakeHypothesis} onStatement={setStatement} />
      ) : null}
      {decided ? (
        <div className="flex items-center gap-2">
          <span className="text-fg-secondary">{STATE_LABEL[candidate.state]}</span>
          <Button variant="ghost" size="sm" loading={busy} onClick={() => onDecide({ action: "undo" })}>{t("meetings.undo")}</Button>
        </div>
      ) : editing ? (
        <EditForm candidate={candidate} busy={busy} grades={grades} axisOptions={p.relation === "new" ? axisOptions : undefined} onCancel={() => setEditing(false)}
          onSave={(fields) => onDecide({ action: "edit", hypothesis, ...fields })} />
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" loading={busy} disabled={!p.quoteVerified} onClick={() => onDecide({ action: "approve", hypothesis })}>{t("meetings.approve")}</Button>
          <Button variant="ghost" disabled={busy} onClick={() => setEditing(true)}>{t("meetings.edit_approve")}</Button>
          <Button variant="ghost" disabled={busy} onClick={() => onDecide({ action: "discard" })}>{t("meetings.discard")}</Button>
        </div>
      )}
    </article>
  );
}

/** 상황 · 행동 · 기존 가설과의 관계 · 확인 필요 표시. */
function CandidateFacts({ candidate }: { candidate: Candidate }) {
  const t = useT();
  const p = candidate.payload;
  return (
    <>
      {p.situation ? <p className="text-fg-secondary">{t(p.situationNew ? "meetings.situation_new" : "meetings.situation", { situation: p.situation })}</p> : null}
      {p.behavior ? <p className="text-fg-secondary">{t("meetings.behavior", { behavior: p.behavior })}</p> : null}
      {p.relation !== "new" && p.hypothesisStatement ? (
        <p className="text-fg-secondary">{t(p.relation === "support" ? "meetings.supports" : "meetings.opposes", { statement: p.hypothesisStatement })}</p>
      ) : null}
      {p.userInterpretation ? <p className="text-xs text-fg-muted">{t("meetings.interpretation")}</p> : null}
      {p.explained && p.polarity === "caution" ? <p role="note" className="text-xs text-fg-secondary">{t("meetings.explained")}</p> : null}
      {p.sensitiveFlags.length ? <p className="text-xs text-warning">{t("meetings.sensitive_note", { flags: sensitiveText(p.sensitiveFlags) })}</p> : null}
      {!p.quoteVerified ? <p role="note" className="text-xs text-warning">{t("meetings.quote_mismatch")}</p> : null}
      {p.needsCheck.length ? <p role="note" className="text-xs text-warning">{t("meetings.needs_check", { marks: p.needsCheck.join(", ") })}</p> : null}
    </>
  );
}

interface ProposalProps {
  checked: boolean;
  statement: string;
  onCheck: (v: boolean) => void;
  onStatement: (v: string) => void;
}

/** 가설 제안 확인(새 가설은 사용자가 문장을 확인해야 생긴다). 기본은 만들지 않음. */
function HypothesisProposal({ checked, statement, onCheck, onStatement }: ProposalProps) {
  const t = useT();
  return (
    <div className="flex flex-col gap-1 border border-line bg-canvas-subtle p-3">
      <SwitchRow labelClassName="text-fg" label={t("meetings.proposal")} checked={checked} onChange={onCheck} />
      <TextField label={<span className="sr-only">{t("meetings.proposal_text")}</span>} value={statement} disabled={!checked} onValueChange={({ value }) => onStatement(value)} inputProps={{ maxLength: 300 }} />
      <p className="text-xs text-fg-muted">{t("meetings.proposal_hint")}</p>
    </div>
  );
}

interface EditFormProps {
  candidate: Candidate;
  busy: boolean;
  grades: Grade[];
  axisOptions?: { value: string; label: string }[];
  onCancel: () => void;
  onSave: (fields: Pick<Decision, "quote" | "grade" | "mode" | "situation" | "behavior" | "polarity" | "axisKey">) => void;
}

/** 고쳐서 승인: 인용은 기록에 있는 그대로의 조각이어야 저장된다(서버가 다시 확인). */
function EditForm({ candidate, busy, grades, axisOptions, onCancel, onSave }: EditFormProps) {
  const t = useT();
  const p = candidate.payload;
  const [axisKey, setAxisKey] = useState(p.axisKey);
  const [quote, setQuote] = useState(p.quote);
  const [grade, setGrade] = useState<Grade>(p.grade);
  const [polarity, setPolarity] = useState<Polarity>(p.polarity ?? "strength");
  const [situation, setSituation] = useState(p.situation ?? "");
  const [behavior, setBehavior] = useState(p.behavior ?? "");
  return (
    <form aria-label={t("meetings.edit_approve")} className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); onSave({ quote, grade, situation, behavior, polarity, ...(grade === "G5" ? { mode: p.mode } : {}), ...(axisKey !== p.axisKey ? { axisKey } : {}) }); }}>
      {axisOptions?.length ? <Select label={t("meetings.edit.trait")} value={axisKey} onValueChange={setAxisKey} options={axisOptions} /> : null}
      <TextField multiline label={t("meetings.edit.quote")} value={quote} onValueChange={({ value }) => setQuote(value)} />
      <Select label={t("meetings.edit.grade")} value={grade} onValueChange={(v) => setGrade(v as Grade)}
        options={grades.map((g) => ({ value: g, label: GRADE_LABEL[g] }))} />
      <Select label={t("meetings.edit.polarity")} value={polarity} onValueChange={(v) => setPolarity(v as Polarity)} options={POLARITY_OPTIONS} />
      <TextField label={<span className="sr-only">{t("meetings.edit.situation")}</span>} placeholder={t("meetings.edit.situation_hint")} value={situation}
        onValueChange={({ value }) => setSituation(value)} inputProps={{ maxLength: 200 }} />
      <TextField label={<span className="sr-only">{t("meetings.edit.behavior")}</span>} placeholder={t("meetings.edit.behavior")} value={behavior}
        onValueChange={({ value }) => setBehavior(value)} inputProps={{ maxLength: 200 }} />
      <div className="flex gap-2">
        <Button type="submit" variant="secondary" loading={busy}>{t("meetings.edit_approve")}</Button>
        <Button variant="ghost" onClick={onCancel}>{t("common.cancel")}</Button>
      </div>
    </form>
  );
}
