import type { FormEvent, ReactNode } from "react";
import { useMutation, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { tuningKeys, type RuleParams } from "@/src/shared/api/state";
import { Button, Sheet, Skeleton, TextField } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { RULES } from "./rules";

/** 열린 시트: 주소 `?edit=<종류>:<값>`(열기는 push, 닫기·저장 뒤는 replace). */
export function useEditParam() {
  const [params] = useSearchParams();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  return {
    edit: params.get("edit"),
    open: (value: string) => navigate(`${pathname}?edit=${value}`),
    close: () => navigate(pathname, { replace: true }),
  };
}

/** 저장 한 번: 실행 → 신호·가중치 설정을 다시 읽는다(미리 보기 포함). 바꾼 것은 서버가 조절 기록(tuning_log)에 남긴다. */
export function useTuningSave() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (run: () => Promise<unknown>) => run(),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: tuningKeys.signals }),
        queryClient.invalidateQueries({ queryKey: tuningKeys.weights }),
      ]);
    },
  });
}

/** 설정을 불러오는 동안·실패했을 때의 모양을 한곳에서(빈 상태와 구분). */
export function Loaded<T>({ q, what, children }: { q: UseQueryResult<T>; what: string; children: (data: T) => ReactNode }) {
  const t = useT();
  if (q.isPending) { return <div aria-busy="true" aria-label={t("common.loading")}><Skeleton lines={3} /></div>; }
  if (q.isError) { return <LoadError compact what={what} error={q.error} onRetry={() => void q.refetch()} retrying={q.isFetching} />; }
  return <>{children(q.data)}</>;
}

interface ReasonSheetProps {
  title: string;
  description?: string;
  submitLabel: string;
  onClose: () => void;
  onSubmit: () => void;
  pending: boolean;
  error: unknown;
  disabled?: boolean;
  children: ReactNode;
}

/** 값 바꾸기 시트 공통: 제목 · 입력 · [취소][저장]. 사유 칸은 부르는 쪽이 children 에 둔다. */
export function ReasonSheet({ title, description, submitLabel, onClose, onSubmit, pending, error, disabled, children }: ReasonSheetProps) {
  const submit = (e?: FormEvent) => { e?.preventDefault(); if (!disabled) { onSubmit(); } };
  const t = useT();
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={title} description={description} desktop="dialog"
      footer={(
        <>
          <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="primary" loading={pending} disabled={disabled} onClick={() => submit()}>{submitLabel}</Button>
        </>
      )}>
      <form aria-label={title} onSubmit={submit} className="flex flex-col gap-4">
        {children}
        <SaveError error={error} />
      </form>
    </Sheet>
  );
}

/** 규칙 문턱 칸들(숫자). 고정 기준 규칙(late_night·weekend)은 칸이 없다. */
export function ParamFields({ ruleKey, params, onChange }: { ruleKey: string; params: RuleParams; onChange: (p: RuleParams) => void }) {
  const fields = RULES.find((r) => r.key === ruleKey)?.fields ?? [];
  const t = useT();
  return (
    <>
      {fields.map((f) => (
        <TextField key={f.key} label={t(f.label)} description={f.hint ? t(f.hint) : undefined} value={String(params[f.key] ?? "")}
          onValueChange={({ value }) => onChange({ ...params, [f.key]: Number(value) })}
          inputProps={{ type: "number", inputMode: "decimal", min: f.step ? 0.1 : 1, max: f.max, step: f.step ?? 1 }} />
      ))}
    </>
  );
}

export function ReasonField({ value, onChange, required }: { value: string; onChange: (v: string) => void; required?: boolean }) {
  const t = useT();
  return (
    <TextField label={t(required ? "settings.criteria.reason" : "settings.criteria.reason_optional")} required={required} showRequiredIndicator={required} value={value}
      onValueChange={({ value: v }) => onChange(v)} inputProps={{ maxLength: 200 }} />
  );
}
