import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { overrideCheck, setCheckExcluded, type BasisMode, type StateCheck } from "@/src/shared/api/state";
import { storedDay } from "@/src/shared/lib/format";
import { Button, EmptyState, List, Menu, TextField, type MenuItemDef } from "@forgen-team/ui";
import { cn } from "@/src/shared/lib/cn";
import { Radio } from "@/src/shared/ui/Radio";
import { RowItem } from "@/src/shared/ui/RowItem";
import { SaveError } from "@/src/shared/ui/SaveError";
import { useT } from "@/src/shared/i18n";
import { MODE_TEXT, checkLine, checkValue } from "./labels";

/**
 * 체크 기록(아래): 최신 순. 고치기는 새 값 + 사유(원래 값은 이력에 남음),
 * 제외는 사유와 함께 — 그래프·신호에서 빠지고 되살릴 수 있다.
 */
export function CheckHistory({ memberId, checks }: { memberId: string; checks: StateCheck[] }) {
  const t = useT();
  const replaced = new Map(checks.filter((c) => c.supersedesId).map((c) => [c.supersedesId as string, c]));
  if (checks.length === 0) { return <EmptyState title={t("state.no_checks")} />; }
  return (
    <List aria-label={t("state.history")}>
      {checks.map((c) => <HistoryRow key={c.id} memberId={memberId} check={c} replacedBy={replaced.get(c.id)} />)}
    </List>
  );
}

type Editing = "none" | "fix" | "exclude";

function HistoryRow({ memberId, check, replacedBy }: { memberId: string; check: StateCheck; replacedBy?: StateCheck }) {
  const t = useT();
  const [editing, setEditing] = useState<Editing>("none");
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["state", memberId] });
  const restore = useMutation({ mutationFn: () => setCheckExcluded(check.id, false), onSuccess: refresh });
  const latest = !replacedBy && !check.excludedAt;
  // 행 ⋯: 최신 값이면 고치기·제외, 제외한 체크면 되살리기(행 동작).
  const menu: MenuItemDef[] = [
    ...(latest ? [{ key: "fix", label: t("state.fix"), onSelect: () => setEditing("fix") }, { key: "exclude", label: t("state.exclude"), onSelect: () => setEditing("exclude") }] : []),
    ...(check.excludedAt ? [{ key: "restore", label: t("state.restore"), disabled: restore.isPending, onSelect: () => restore.mutate() }] : []),
  ];
  const notes = [
    check.supersedesId ? t("state.fixed_note", { reason: check.overrideReason ?? "" }) : null,
    replacedBy ? t("state.replaced", { value: checkValue(replacedBy) }) : null,
    check.excludedAt ? t("state.excluded_note", { reason: check.excludeReason ?? "" }) : null,
  ].filter(Boolean);
  return (
    <RowItem className="text-sm">
      <div className="flex min-h-touch flex-wrap items-center gap-x-2 gap-y-1">
        <div className="min-w-0 flex-1">
          <p className={cn(check.excludedAt || replacedBy ? "text-fg-muted" : "text-fg", check.excludedAt && "line-through")}>{checkLine(check)}</p>
          {notes.length > 0 ? <p className="mt-1 text-xs text-fg-muted">{notes.join(" · ")}</p> : null}
        </div>
        {menu.length > 0 ? <Menu label={t("state.check_more", { day: storedDay(check.observedAt) })} items={menu} /> : null}
      </div>
      <SaveError error={restore.error} />
      {editing === "fix" ? <FixForm check={check} onDone={() => { setEditing("none"); void refresh(); }} onCancel={() => setEditing("none")} /> : null}
      {editing === "exclude" ? <ExcludeForm check={check} onDone={() => { setEditing("none"); void refresh(); }} onCancel={() => setEditing("none")} /> : null}
    </RowItem>
  );
}

/** 줄 안에서 펼치는 입력 칸 — 상자 대신 옅은 면 한 겹. */
const INLINE_PANEL = "flex flex-col gap-3 rounded-lg bg-canvas-subtle p-3";

function FixForm({ check, onDone, onCancel }: { check: StateCheck; onDone: () => void; onCancel: () => void }) {
  const t = useT();
  const [level, setLevel] = useState<number | null>(check.level);
  const [note, setNote] = useState(check.basisNote);
  const [mode, setMode] = useState<BasisMode>(check.basisMode);
  const [reason, setReason] = useState("");
  const save = useMutation({ mutationFn: () => overrideCheck(check.id, { level, basisNote: note.trim(), basisMode: mode, reason: reason.trim() }), onSuccess: onDone });
  const submit = (e: FormEvent) => { e.preventDefault(); save.mutate(); };
  return (
    <form onSubmit={submit} aria-label={t("state.fix_of", { day: storedDay(check.observedAt) })} className={INLINE_PANEL}>
      <fieldset className="flex flex-wrap items-center gap-3">
        <legend className="mb-1 text-sm font-medium text-fg">{t("state.fix.level")}</legend>
        {[1, 2, 3, 4, 5].map((n) => (
          <Radio key={n} className="gap-1" name={`fix-${check.id}`} label={n} checked={level === n} onChange={() => setLevel(n)} />
        ))}
        <Radio className="gap-1" name={`fix-${check.id}`} label={t("state.level_unknown")} checked={level === null} onChange={() => setLevel(null)} />
      </fieldset>
      <TextField label={<span className="sr-only">{t("state.note")}</span>} value={note} onValueChange={({ value }) => setNote(value)} inputProps={{ maxLength: 200 }} />
      <div className="flex flex-wrap gap-4">
        {(["said", "did"] as const).map((m) => (
          <Radio key={m} className="gap-1" name={`fixmode-${check.id}`} label={MODE_TEXT[m]} checked={mode === m} onChange={() => setMode(m)} />
        ))}
      </div>
      <TextField label={t("state.fix.reason")} required showRequiredIndicator placeholder={t("state.fix.reason_hint")}
        value={reason} onValueChange={({ value }) => setReason(value)} inputProps={{ maxLength: 200 }} />
      <SaveError error={save.error} />
      <div className="flex gap-2">
        <Button type="submit" variant="secondary" disabled={!reason.trim() || !note.trim()} loading={save.isPending}>{t("state.fix.save")}</Button>
        <Button variant="ghost" onClick={onCancel}>{t("common.cancel")}</Button>
      </div>
    </form>
  );
}

function ExcludeForm({ check, onDone, onCancel }: { check: StateCheck; onDone: () => void; onCancel: () => void }) {
  const t = useT();
  const [reason, setReason] = useState("");
  const save = useMutation({ mutationFn: () => setCheckExcluded(check.id, true, reason.trim()), onSuccess: onDone });
  const submit = (e: FormEvent) => { e.preventDefault(); save.mutate(); };
  return (
    <form onSubmit={submit} aria-label={t("state.exclude_form")} className={INLINE_PANEL}>
      <TextField label={t("state.exclude.reason")} required showRequiredIndicator description={t("state.exclude.help")}
        placeholder={t("state.exclude.reason_hint")} value={reason} onValueChange={({ value }) => setReason(value)} inputProps={{ maxLength: 200 }} />
      <SaveError error={save.error} />
      <div className="flex gap-2">
        <Button type="submit" variant="secondary" disabled={!reason.trim()} loading={save.isPending}>{t("state.exclude")}</Button>
        <Button variant="ghost" onClick={onCancel}>{t("common.cancel")}</Button>
      </div>
    </form>
  );
}
