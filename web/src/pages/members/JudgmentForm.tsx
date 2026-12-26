import { useId, useState, type FormEvent } from "react";
import type { JudgmentCreate } from "@/src/shared/api/judgment";
import type { AxisCard, Polarity } from "@/src/shared/api/team";
import { Button, RadioGroup, Section, Select, TextField } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { POLARITY_OPTIONS, sensitiveNotice } from "./labels";

interface JudgmentFormProps {
  axes: AxisCard[];
  /** 열려 있던 성향(있으면 그 성향으로 시작) — 성향은 사용자가 고른다(AI 추천 없음). */
  initialAxis: string;
  busy: boolean;
  error: string | null;
  onSubmit: (input: JudgmentCreate) => void;
  onCancel: () => void;
  /** "sheet" = 기록 시트 안(제목·버튼 줄·상황 칸 없음). 기본 "card" = 옛 화면의 카드 폼. */
  variant?: "card" | "sheet";
  /** sheet 일 때 시트 푸터의 저장 버튼이 이 폼을 제출하도록 form 에 붙이는 id. */
  formId?: string;
}

/** 이미 쓴 상황 태그(가설의 조건) — 같은 말로 고르기 쉽게. */
function situationTags(axes: AxisCard[]): string[] {
  const tags = new Set<string>();
  for (const a of axes) {
    for (const h of a.hypotheses) { if (h.situation) { tags.add(h.situation); } }
  }
  return [...tags].sort((x, y) => x.localeCompare(y, "ko"));
}

/** 내 판단 적기. variant="sheet" 면 기록 시트용(성향·내 판단), 아니면 옛 카드 폼(성향·상황·판단). */
export function JudgmentForm(props: JudgmentFormProps) {
  return props.variant === "sheet" ? <JudgmentSheetForm {...props} /> : <JudgmentCardForm {...props} />;
}

function JudgmentSheetForm({ axes, initialAxis, error, onSubmit, formId }: JudgmentFormProps) {
  const t = useT();
  const [axisKey, setAxisKey] = useState(initialAxis);
  const [statement, setStatement] = useState("");
  const [polarity, setPolarity] = useState<Polarity>("strength");
  const [problem, setProblem] = useState<string | null>(null);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!axisKey || !statement.trim()) { setProblem(t("members.judgment.problem")); return; }
    setProblem(null);
    onSubmit({ axisKey, statement: statement.trim(), polarity });
  };
  return (
    <form id={formId} aria-label={t("members.judgment.record")} onSubmit={submit} className="flex flex-col gap-4">
      <Select label={t("members.trait")} placeholder={t("members.choose")} value={axisKey} onValueChange={setAxisKey} options={axes.map((a) => ({ value: a.key, label: a.label }))} />
      <TextField multiline label={t("members.judgment")} required description={t("members.judgment.hint")} value={statement}
        textareaProps={{ maxLength: 300 }} onValueChange={({ value }) => setStatement(value)} />
      <RadioGroup label={t("members.polarity_label")} name={`${formId ?? "judgment"}-polarity`} value={polarity}
        onValueChange={(v) => setPolarity(v as Polarity)} options={POLARITY_OPTIONS} />
      <SaveError message={problem} />
      <SaveError message={error} />
    </form>
  );
}

/** 내 판단 적기: 성향·상황을 고르고 판단을 적으면 '내 판단' 출처의 가설로 등록된다(확신도 '모름'). */
function JudgmentCardForm({ axes, initialAxis, busy, error, onSubmit, onCancel }: JudgmentFormProps) {
  const t = useT();
  const id = useId();
  const [axisKey, setAxisKey] = useState(initialAxis);
  const [situation, setSituation] = useState("");
  const [statement, setStatement] = useState("");
  const tags = situationTags(axes);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onSubmit({ axisKey, statement: statement.trim(), situation: situation.trim() || undefined });
  };
  return (
    <Section variant="card" title={t("members.judgment.write")} className="min-w-0">
      <form aria-label={t("members.judgment.write")} onSubmit={submit} className="flex flex-col gap-4">
        <p className="text-sm text-fg-secondary">{t("members.judgment.note")}</p>
        <Select label={t("members.judgment.which_trait")} placeholder={t("members.choose")} required value={axisKey} onValueChange={setAxisKey}
          options={axes.map((a) => ({ value: a.key, label: a.label }))} />
        <TextField label={t("members.judgment.situation")} description={t("members.judgment.situation_hint")} placeholder={t("members.judgment.situation_example")} value={situation}
          onValueChange={({ value }) => setSituation(value)} inputProps={{ list: `${id}-tags`, maxLength: 200 }} />
        <datalist id={`${id}-tags`}>{tags.map((t) => <option key={t} value={t} />)}</datalist>
        <TextField multiline label={t("members.judgment.statement")} required
          placeholder={t("members.judgment.statement_example")} value={statement} textareaProps={{ maxLength: 300 }} onValueChange={({ value }) => setStatement(value)} />
        <p className="text-xs text-fg-muted">{sensitiveNotice()}</p>
        <SaveError message={error} />
        <div className="flex gap-2">
          <Button type="submit" variant="primary" loading={busy} disabled={!axisKey || !statement.trim()}>{t("members.judgment.save")}</Button>
          <Button variant="ghost" onClick={onCancel}>{t("common.cancel")}</Button>
        </div>
      </form>
    </Section>
  );
}
