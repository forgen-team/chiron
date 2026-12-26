import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { listBank, scenarioKeys, type NewScenario, type Scenario } from "@/src/shared/api/scenarios";
import { Button, Checkbox, Chip, EmptyState, List, ListRow, ListSkeleton, Select, Sheet, TextField } from "@forgen-team/ui";
import { cn } from "@/src/shared/lib/cn";
import { LoadError } from "@/src/shared/ui/LoadState";
import { touchLink } from "@/src/shared/ui/links";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { useT } from "@/src/shared/i18n";
import { KIND_SHORT } from "./labels";

/** 질문 은행에서 성향 목록(은행 순서)을 뽑는다 — 성향 이름은 은행 항목이 함께 준다. */
export function axesOf(bank: Scenario[]): { key: string; label: string }[] {
  const seen = new Map<string, string>();
  for (const s of bank) { if (!seen.has(s.axisKey)) { seen.set(s.axisKey, s.axisLabel); } }
  return [...seen].map(([key, label]) => ({ key, label }));
}

export function useBank() {
  return useQuery({ queryKey: scenarioKeys.bank, queryFn: () => listBank() });
}

interface OnceProps {
  axes: { key: string; label: string }[];
  defaultAxis: string;
  busy: boolean;
  error: string | null;
  onAdd: (input: NewScenario, done: () => void) => void;
}

/** 질문 목록 맨 아래 인라인 한 줄 "이번에만 쓸 질문"(옛 직접 쓰기 ?write=1). 성향은 질문을 근거와 잇는 데 필요해 함께 고른다. */
export function OnceQuestionForm({ axes, defaultAxis, busy, error, onAdd }: OnceProps) {
  const t = useT();
  const [axisKey, setAxisKey] = useState("");
  const [text, setText] = useState("");
  const axis = axisKey || defaultAxis || axes[0]?.key || "";
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!text.trim() || !axis) { return; }
    onAdd({ axisKey: axis, kind: "A_pref", text: text.trim() }, () => setText(""));
  };
  return (
    <form aria-label={t("prep.once")} onSubmit={submit} className="flex flex-col gap-2 print:hidden">
      <div className="flex flex-wrap items-end gap-2">
        <Select label={<span className="sr-only">{t("prep.trait")}</span>} className="w-full sm:w-64" value={axis} onValueChange={setAxisKey}
          options={axes.map((a) => ({ value: a.key, label: a.label }))} />
        <TextField label={<span className="sr-only">{t("prep.once")}</span>} placeholder={t("prep.once")} className="min-w-0 flex-1"
          value={text} onValueChange={({ value }) => setText(value)} inputProps={{ maxLength: 300 }} />
        <Button type="submit" variant="secondary" loading={busy} disabled={!text.trim() || !axis}>{t("prep.add")}</Button>
      </div>
      <SaveError message={error} />
    </form>
  );
}

interface BankSheetProps {
  open: boolean;
  taken: Set<string>;
  busy: boolean;
  error: string | null;
  onClose: () => void;
  onPick: (scenarioIds: string[]) => void;
}

/** 질문 은행에서 고르기 시트(?pick=1): 성향 칩 → 켜 둔 질문(이번 준비에 없는 것) 체크 → [질문 넣기]. */
export function BankSheet({ open, taken, busy, error, onClose, onPick }: BankSheetProps) {
  const t = useT();
  const bank = useBank();
  const axes = bank.data ? axesOf(bank.data) : [];
  const [axisKey, setAxisKey] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const current = axisKey || axes[0]?.key || "";
  const items = (bank.data ?? []).filter((s) => s.axisKey === current && s.enabled && !taken.has(s.id));
  const toggle = (id: string, on: boolean) => setPicked((p) => (on ? [...p, id] : p.filter((x) => x !== id)));
  const footer = (
    <>
      <Button variant="ghost" onClick={onClose}>{t("common.cancel")}</Button>
      <Button variant="primary" loading={busy} disabled={picked.length === 0} onClick={() => onPick(picked)}>{t("prep.bank.submit")}</Button>
    </>
  );
  return (
    <Sheet open={open} onOpenChange={(v) => { if (!v) { onClose(); } }} title={t("prep.bank.title")} description={t("prep.bank_notice")} footer={footer}>
      <div className="flex flex-col gap-3">
        {bank.isError ? <LoadError what={t("prep.bank.what")} error={bank.error} onRetry={() => void bank.refetch()} /> : null}
        {axes.length > 0 ? (
          <div role="group" aria-label={t("prep.trait")} className="flex flex-wrap gap-2">
            {axes.map((a) => <Chip key={a.key} selected={a.key === current} onSelectedChange={() => setAxisKey(a.key)}>{a.label}</Chip>)}
          </div>
        ) : null}
        {bank.isPending ? <ListSkeleton rows={3} /> : null}
        {bank.data && items.length === 0 ? <EmptyState title={t("prep.bank.empty")} /> : null}
        {items.length > 0 ? (
          <List aria-label={t("prep.bank.list")}>
            {items.map((s) => (
              <ListRow key={s.id} meta={KIND_SHORT[s.kind]}
                title={<Checkbox label={s.text} checked={picked.includes(s.id)} onCheckedChange={(v: boolean) => toggle(s.id, v)} />} />
            ))}
          </List>
        ) : null}
        <SaveError message={error} />
        <RouterLink href="/settings/questions" className={cn(touchLink, "w-fit")}>{t("prep.bank.manage")}</RouterLink>
      </div>
    </Sheet>
  );
}
