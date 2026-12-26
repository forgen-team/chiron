import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { GRADE_LABEL } from "@/src/pages/members/labels";
import { resetWeights, setStateRecency, setWeight, type GradeKey, type WeightSettings } from "@/src/shared/api/state";
import { Button, List, ListRow, Section, TextField, useConfirm, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { Loaded, ReasonField, ReasonSheet, useEditParam, useTuningSave } from "./shared";
import { TRAIT_AXES, traitLabel } from "./rules";

const GRADES: GradeKey[] = ["G1", "G2", "G3", "G4", "G5"];

const rowOf = (data: WeightSettings, axisKey: string) => data.rows.find((r) => r.axisKey === axisKey && r.memberId === null);

/** 근거 무게: 근거 종류별 기본 무게(확신도 계산에 쓰임). 성향마다 다르게는 "성향 중요도" 행의 시트에서. 끝에 "근거 무게를 기본값으로". */
export function GradeSection({ q }: { q: UseQueryResult<WeightSettings> }) {
  const confirm = useConfirm();
  const toast = useToast();
  const save = useTuningSave();
  const t = useT();
  const reset = async () => {
    if (!(await confirm({
      title: t("settings.criteria.grade_reset"),
      description: t("settings.criteria.grade_reset_desc"),
      confirmLabel: t("settings.criteria.to_default"), tone: "neutral",
    }))) { return; }
    save.mutate(resetWeights, { onSuccess: () => toast.show(t("settings.criteria.grade_reset_done")) });
  };
  return (
    <Section title={t("settings.criteria.grade")}>
      <Loaded q={q} what={t("settings.criteria.grade")}>
        {(data) => (
          <div className="flex flex-col gap-3">
            <List aria-label={t("settings.criteria.grade")}>
              {GRADES.map((g) => <ListRow key={g} title={GRADE_LABEL[g]} meta={t("settings.criteria.weight_meta", { value: data.defaultGradeWeights[g] })} />)}
            </List>
            <SaveError error={save.error} />
            <Button variant="ghost" size="sm" className="self-start" loading={save.isPending} onClick={() => void reset()}>{t("settings.criteria.grade_reset")}</Button>
          </div>
        )}
      </Loaded>
    </Section>
  );
}

/** 성향 중요도: 성향 6개 행(`?edit=axis:<key>` 시트 — 중요도 + 이 성향의 근거 무게 + 사유). */
export function AxisSection({ q }: { q: UseQueryResult<WeightSettings> }) {
  const { open } = useEditParam();
  const t = useT();
  return (
    <Section title={t("settings.criteria.axis")}>
      <Loaded q={q} what={t("settings.criteria.axis")}>
        {(data) => (
          <List aria-label={t("settings.criteria.axis")}>
            {TRAIT_AXES.map(([key, label]) => (
              <ListRow key={key} title={t(label)} meta={t("settings.criteria.importance_meta", { value: rowOf(data, key)?.importance ?? 1 })} onClick={() => open(`axis:${key}`)} />
            ))}
          </List>
        )}
      </Loaded>
    </Section>
  );
}

/** 성향 시트: 중요도 0~3 · 근거 종류별 무게 0~2 · 사유(필수). */
export function AxisSheet({ axisKey, data, close }: { axisKey: string; data: WeightSettings; close: () => void }) {
  const row = rowOf(data, axisKey);
  const [importance, setImportance] = useState(row?.importance ?? 1);
  const [grades, setGrades] = useState<Partial<Record<GradeKey, number>>>({ ...data.defaultGradeWeights, ...row?.gradeWeights });
  const [reason, setReason] = useState("");
  const save = useTuningSave();
  const toast = useToast();
  const t = useT();
  const label = traitLabel(axisKey);
  return (
    <ReasonSheet title={t("settings.criteria.axis_importance", { axis: label })} description={t("settings.criteria.axis_sheet_desc")} submitLabel={t("settings.save")} onClose={close}
      pending={save.isPending} error={save.error} disabled={!reason.trim()}
      onSubmit={() => save.mutate(() => setWeight(axisKey, { importance, gradeWeights: grades, reason: reason.trim() }), { onSuccess: () => { close(); toast.show(t("settings.criteria.axis_saved")); } })}>
      <TextField label={t("settings.criteria.axis")} value={String(importance)} onValueChange={({ value }) => setImportance(Number(value))}
        inputProps={{ type: "number", inputMode: "decimal", min: 0, max: 3, step: 0.1 }} />
      <div className="grid grid-cols-2 gap-3">
        {GRADES.map((g) => (
          <TextField key={g} label={GRADE_LABEL[g]} value={String(grades[g] ?? "")} onValueChange={({ value }) => setGrades({ ...grades, [g]: Number(value) })}
            inputProps={{ type: "number", inputMode: "decimal", min: 0, max: 2, step: 0.1, "aria-label": t("settings.criteria.grade_weight", { grade: GRADE_LABEL[g] }) }} />
        ))}
      </div>
      <ReasonField required value={reason} onChange={setReason} />
    </ReasonSheet>
  );
}

/** 상태 체크 최근성(기본 21일): 이보다 오래된 체크는 오늘에 보이고, 배분 경고·나쁨 지속 신호에는 안 쓰인다. 사유(필수)와 함께 저장. */
export function RecencySection({ q }: { q: UseQueryResult<WeightSettings> }) {
  const t = useT();
  return (
    <Section title={t("settings.criteria.recency")}>
      <Loaded q={q} what={t("settings.criteria.recency")}>{(data) => <RecencyForm key={data.stateRecencyDays} days={data.stateRecencyDays} />}</Loaded>
    </Section>
  );
}

function RecencyForm({ days }: { days: number }) {
  const [value, setValue] = useState(days);
  const [reason, setReason] = useState("");
  const save = useTuningSave();
  const toast = useToast();
  const t = useT();
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    save.mutate(() => setStateRecency(value, reason.trim()), { onSuccess: () => { setReason(""); toast.show(t("settings.criteria.recency_saved")); } });
  };
  return (
    <form onSubmit={submit} aria-label={t("settings.criteria.recency")} className="flex flex-col gap-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <TextField label={t("settings.criteria.recency_field")} description={t("settings.criteria.days_range", { min: 7, max: 90 })} value={String(value)} onValueChange={({ value: v }) => setValue(Number(v))}
          inputProps={{ type: "number", inputMode: "numeric", min: 7, max: 90 }} />
        <ReasonField required value={reason} onChange={setReason} />
      </div>
      <SaveError error={save.error} />
      <Button type="submit" variant="secondary" className="self-start" disabled={!reason.trim() || value === days} loading={save.isPending}>{t("settings.save")}</Button>
    </form>
  );
}
