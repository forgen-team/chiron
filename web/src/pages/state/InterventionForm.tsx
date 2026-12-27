import { useEffect, useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { todayInput } from "@/src/pages/members/labels";
import { createIntervention, stateKeys, type Intervention, type InterventionKind } from "@/src/shared/api/state";
import { Button, Section, Select, TextField } from "@forgen-team/ui";
import { SaveError } from "@/src/shared/ui/SaveError";
import { DayField } from "@/src/shared/ui/DayField";
import { useT } from "@/src/shared/i18n";
import { INTERVENTION_KIND } from "./labels";

interface InterventionFormProps {
  memberId: string;
  onSaved: (iv: Intervention) => void;
  onCancel: () => void;
  /** "sheet" = 기록 시트 안(제목·버튼 줄·날짜 칸 없음, 시작한 날은 오늘). 기본 "card" = 화면 안에 끼는 카드 폼. */
  variant?: "card" | "sheet";
  /** sheet 일 때 시트 푸터의 저장 버튼이 이 폼을 제출하도록 form 에 붙이는 id. */
  formId?: string;
  /** 저장 중인지 알려 준다(시트 푸터의 저장 버튼 로딩용). */
  onBusyChange?: (busy: boolean) => void;
}

/** 조치 기록: 종류·요약·시작일 필수, 이유·끝난 날은 선택. 시트에서는 시작일 = 오늘, 끝난 날 없음. */
export function InterventionForm({ memberId, onSaved, onCancel, variant = "card", formId, onBusyChange }: InterventionFormProps) {
  const t = useT();
  const sheet = variant === "sheet";
  const queryClient = useQueryClient();
  const [kind, setKind] = useState<InterventionKind>("reduce_load");
  const [summary, setSummary] = useState("");
  const [reason, setReason] = useState("");
  const [startedOn, setStartedOn] = useState(todayInput());
  const [endedOn, setEndedOn] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const save = useMutation({
    mutationFn: () => createIntervention(memberId, { kind, summary: summary.trim(), reason: reason.trim() || undefined, startedOn, endedOn: endedOn || undefined }),
    onSuccess: async (iv) => {
      await queryClient.invalidateQueries({ queryKey: stateKeys.interventions(memberId) });
      await queryClient.invalidateQueries({ queryKey: ["state", memberId] });
      onSaved(iv);
    },
  });
  useEffect(() => {
    onBusyChange?.(save.isPending);
    return () => onBusyChange?.(false);
  }, [save.isPending, onBusyChange]);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!summary.trim()) { setProblem(t("state.action.what_needed")); return; }
    setProblem(null);
    save.mutate();
  };
  const fields = (
    <form id={formId} onSubmit={submit} aria-label={t("app.record.action_submit")} className="flex flex-col gap-4">
      <Select label={t("state.action.kind")} value={kind} onValueChange={(v) => setKind(v as InterventionKind)}
        options={Object.entries(INTERVENTION_KIND).map(([k, label]) => ({ value: k, label }))} />
      <TextField label={sheet ? t("state.action.what") : t("state.action.what_long")} required showRequiredIndicator placeholder={t("state.action.what_hint")}
        value={summary} onValueChange={({ value }) => setSummary(value)} inputProps={{ maxLength: 80 }} />
      <TextField label={sheet ? t("state.action.reason") : t("state.action.reason_long")} description={sheet ? undefined : t("state.action.reason_help")}
        value={reason} onValueChange={({ value }) => setReason(value)} inputProps={{ maxLength: 200 }} />
      {sheet ? null : (
        <div className="grid gap-4 sm:grid-cols-2">
          <DayField label={t("state.action.start")} required value={startedOn} onChange={setStartedOn} max={todayInput()} />
          <DayField label={t("state.action.end")} clearable value={endedOn} onChange={setEndedOn} max={todayInput()} />
        </div>
      )}
      <SaveError message={problem} />
      <SaveError error={save.error} />
      {sheet ? null : (
        <div className="flex gap-2">
          <Button type="submit" variant="primary" disabled={!summary.trim()} loading={save.isPending}>{t("state.action.save")}</Button>
          <Button variant="ghost" onClick={onCancel}>{t("common.close")}</Button>
        </div>
      )}
    </form>
  );
  return sheet ? fields : <Section headingLevel={3} title={t("app.record.action_submit")}>{fields}</Section>;
}
