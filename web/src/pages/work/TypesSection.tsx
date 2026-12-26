import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { createWorkType, updateWorkType, workKeys, type WorkType } from "@/src/shared/api/work";
import { Button, List, ListRow, Menu, Section, TextField, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { RowItem } from "@/src/shared/ui/RowItem";
import { SaveError } from "@/src/shared/ui/SaveError";
import { useInPlaceEdit } from "./useInPlaceEdit";

/** 일 종류 섹션: 추가·이름 고치기·보관. 보관한 종류의 이력은 계산에 남고, 새 일에서만 빠진다(보관은 되돌리기 토스트). */
export function TypesSection({ types }: { types: WorkType[] }) {
  const queryClient = useQueryClient();
  const [label, setLabel] = useState("");
  const t = useT();
  const create = useMutation({
    mutationFn: () => createWorkType(label),
    onSuccess: async () => { setLabel(""); await queryClient.invalidateQueries({ queryKey: workKeys.types }); },
  });
  const submit = (e: FormEvent) => { e.preventDefault(); create.mutate(); };
  return (
    <Section title={t("work.types")} variant="card">
      {types.length > 0 ? (
        <List aria-label={t("work.types")}>
          {types.map((x) => <TypeRow key={x.key} type={x} />)}
        </List>
      ) : null}
      <form aria-label={t("work.type_add_form")} onSubmit={submit} className="mt-3 flex flex-wrap items-start gap-2">
        <TextField label={<span className="sr-only">{t("work.new_type")}</span>} className="min-w-[12rem] max-w-xs flex-1" placeholder={t("work.new_type")} required value={label}
          onValueChange={({ value }) => setLabel(value)} inputProps={{ maxLength: 40 }} />
        <Button type="submit" variant="secondary" loading={create.isPending}>{t("work.add")}</Button>
      </form>
      <SaveError error={create.error} className="mt-2" />
    </Section>
  );
}

function TypeRow({ type }: { type: WorkType }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const [label, setLabel] = useState(type.label);
  const edit = useInPlaceEdit(() => setLabel(type.label));
  const t = useT();
  const update = useMutation({
    mutationFn: (input: { label?: string; archived?: boolean }) => updateWorkType(type.key, input),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: workKeys.types }),
  });
  const rename = (e: FormEvent) => {
    e.preventDefault();
    update.mutate({ label }, { onSuccess: edit.close });
  };
  const toggleArchive = () => {
    const archived = !type.archived;
    update.mutate({ archived }, {
      onSuccess: () => toast.undo(t(archived ? "work.archived_toast" : "work.unarchived_toast", { label: type.label }), () => update.mutate({ archived: !archived })),
    });
  };
  if (edit.editing) {
    // 폼 시작선을 행 글자 시작선(ListRow 안쪽 여백 --space-4)에 맞춘다(G4).
    return (
      <RowItem className="px-[var(--space-4)]">
        <form {...edit.formProps} aria-label={t("work.rename_of", { label: type.label })} onSubmit={rename} className="flex flex-wrap items-start gap-2">
          <TextField label={<span className="sr-only">{t("work.name_of", { label: type.label })}</span>} className="min-w-[12rem] max-w-xs flex-1" required value={label}
            onValueChange={({ value }) => setLabel(value)} inputProps={{ maxLength: 40 }} />
          <Button type="submit" variant="secondary" loading={update.isPending}>{t("work.save")}</Button>
          <Button variant="ghost" onClick={edit.cancel}>{t("common.cancel")}</Button>
        </form>
        <SaveError error={update.error} />
      </RowItem>
    );
  }
  return (
    <>
      <ListRow title={type.label} onClick={edit.open} liProps={edit.rowProps} badge={type.archived ? { label: t("work.archived_badge") } : undefined}
        trailing={(
          <Menu label={t("work.more_of", { name: type.label })} items={[
            { key: "rename", label: t("work.rename"), onSelect: edit.open },
            { key: "archive", label: t(type.archived ? "work.unarchive" : "work.archive"), onSelect: toggleArchive },
          ]} />
        )} />
      {update.error ? <li><SaveError error={update.error} /></li> : null}
    </>
  );
}
