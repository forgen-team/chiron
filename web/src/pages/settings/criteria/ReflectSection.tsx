import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getReflectSettings, reflectKeys, setReflectHypothesisDays } from "@/src/shared/api/reflect";
import { Button, Section, TextField, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { Loaded, ReasonField } from "./shared";

/** [제안값] 서버 store.Min/MaxReflectHypothesisDays 와 같다(30일 ~ 365일, 계산에서 빠지는 나이). */
const MIN_DAYS = 30;
const MAX_DAYS = 365;

/** 가설 다시 보기(내 관리 돌아보기 /reflect): 마지막 뒷받침 근거가 이보다 오래된 가설을 다시 볼 목록에 둔다. 사유(필수)와 함께 저장. */
export function ReflectSection() {
  const q = useQuery({ queryKey: reflectKeys.settings, queryFn: getReflectSettings });
  const t = useT();
  return (
    <Section title={t("settings.criteria.reflect")}>
      <Loaded q={q} what={t("settings.criteria.reflect")}>{(data) => <ReflectForm key={data.hypothesisDays} days={data.hypothesisDays} />}</Loaded>
    </Section>
  );
}

function ReflectForm({ days }: { days: number }) {
  const [value, setValue] = useState(days);
  const [reason, setReason] = useState("");
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const save = useMutation({
    mutationFn: () => setReflectHypothesisDays(value, reason.trim()),
    onSuccess: async () => {
      setReason("");
      toast.show(t("settings.criteria.reflect_saved"));
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: reflectKeys.settings }),
        queryClient.invalidateQueries({ queryKey: reflectKeys.view }),
      ]);
    },
  });
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    save.mutate();
  };
  return (
    <form onSubmit={submit} aria-label={t("settings.criteria.reflect")} className="flex flex-col gap-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <TextField label={t("settings.criteria.reflect_field")} description={t("settings.criteria.days_range", { min: MIN_DAYS, max: MAX_DAYS })} value={String(value)}
          onValueChange={({ value: v }) => setValue(Number(v))} inputProps={{ type: "number", inputMode: "numeric", min: MIN_DAYS, max: MAX_DAYS }} />
        <ReasonField required value={reason} onChange={setReason} />
      </div>
      <SaveError error={save.error} />
      <Button type="submit" variant="secondary" className="self-start" disabled={!reason.trim() || value === days} loading={save.isPending}>{t("settings.save")}</Button>
    </form>
  );
}
