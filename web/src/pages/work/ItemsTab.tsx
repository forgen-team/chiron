import { useMutation, useQuery } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { errorMessage } from "@/src/shared/api/client";
import { isAllocatable, type Member } from "@/src/shared/api/team";
import { deleteWorkItem, listWorkItems, listWorkTypes, restoreWorkItem, updateWorkItem, workKeys, type WorkItem, type WorkItemInput, type WorkType } from "@/src/shared/api/work";
import { EmptyState, IconButton, List, ListRow, Section, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { hours, Loading, STATUS_LABELS, useInvalidateWork, useScreenParams } from "./shared";
import { TypesSection } from "./TypesSection";
import { RowMenu, type RowMenuItem } from "@/src/shared/ui/RowMenu";

/** 일 탭: 일 기록(최신 순 — 사람·속도로 정렬하지 않는다) + 일 종류. 일 기록·끝남 기록·자세히는 주소의 시트·패널(`?new=1` `?finish=` `?item=`)로 연다. */
export function ItemsTab({ members }: { members: Member[] }) {
  const items = useQuery({ queryKey: workKeys.items, queryFn: listWorkItems });
  const types = useQuery({ queryKey: workKeys.types, queryFn: listWorkTypes });
  const t = useT();
  if (items.isPending || types.isPending) { return <Loading />; }
  if (items.isError) { return <LoadError compact what={t("work.items_what")} error={items.error} onRetry={() => void items.refetch()} />; }
  if (types.isError) { return <LoadError compact what={t("work.types_what")} error={types.error} onRetry={() => void types.refetch()} />; }
  return (
    <div className="flex flex-col gap-8">
      <Section title={t("work.records")} variant="card">
        {items.data.length === 0 ? (
          <EmptyState title={t("work.records_empty")} description={t("work.records_empty_desc")} />
        ) : (
          <List aria-label={t("work.records")}>
            {items.data.map((w) => <ItemRow key={w.id} item={w} members={members} types={types.data} />)}
          </List>
        )}
      </Section>
      <TypesSection types={types.data} />
    </div>
  );
}

function itemMeta(item: WorkItem, members: Member[], types: WorkType[], t: ReturnType<typeof useT>): string {
  const member = members.find((m) => m.id === item.memberId);
  const name = member?.displayName ?? t("work.unknown");
  const type = types.find((x) => x.key === item.typeKey)?.label ?? item.typeKey;
  const estimate = item.actualHours !== null
    ? t("work.estimate_actual", { hours: hours(item.estimateHours), actual: hours(item.actualHours) })
    : t("work.estimate", { hours: hours(item.estimateHours) });
  const notes = [member && !isAllocatable(member) ? t("work.not_allocatable") : null, item.calcExcluded ? t("work.calc_excluded") : null].filter(Boolean);
  return [name, type, estimate, STATUS_LABELS[item.status], ...notes].join(" · ");
}

function ItemRow({ item, members, types }: { item: WorkItem; members: Member[]; types: WorkType[] }) {
  const { href, go } = useScreenParams();
  const invalidate = useInvalidateWork();
  const toast = useToast();
  const t = useT();
  const update = useMutation({ mutationFn: (input: WorkItemInput) => updateWorkItem(item.id, input), onSuccess: () => invalidate() });
  // 토스트·되돌리기는 훅 단의 onSuccess 에서 건다: 목록이 새로 그려지면 이 행이 사라져 mutate() 의 콜백은 못 쓴다.
  const restore = useMutation({
    mutationFn: restoreWorkItem,
    onSuccess: () => invalidate(),
    onError: (error) => toast.show(errorMessage(error), { tone: "danger" }),
  });
  const remove = useMutation({
    mutationFn: () => deleteWorkItem(item.id),
    onSuccess: (snapshot) => {
      toast.undo(t("work.deleted", { title: item.title }), () => restore.mutate(snapshot));
      return invalidate();
    },
  });
  const open = item.status === "planned" || item.status === "in_progress";
  const drop = () => {
    const before = item.status;
    update.mutate({ status: "dropped" }, { onSuccess: () => toast.undo(t("work.dropped_toast", { title: item.title }), () => update.mutate({ status: before })) });
  };
  // 지우면 이 일에 고정한 예측(추정 점검 기록)도 함께 지워지지만, 서버가 돌려준 묶음으로 되돌릴 수 있다 → 바로 지우고 되돌리기 토스트.
  const erase = () => remove.mutate();
  const menu: RowMenuItem[] = [
    ...(item.status === "planned" ? [{ key: "start", label: t("work.start"), onSelect: () => update.mutate({ status: "in_progress" }) }] : []),
    // 그만둔 일은 열린 일 목록에서 빠진다.
    ...(open ? [{ key: "drop", label: t("work.drop"), leaves: true, onSelect: drop }] : []),
    { key: "detail", label: t("work.details"), href: href({ item: item.id }) },
    { key: "delete", label: t("work.delete"), danger: true, leaves: true, onSelect: erase },
  ];
  return (
    <>
      <ListRow title={item.title} meta={itemMeta(item, members, types, t)} metaLines={2} href={href({ item: item.id })}
        trailing={(
          <>
            {open ? <IconButton aria-label={t("work.finish_of", { title: item.title })} variant="ghost" icon={<Check className="h-4 w-4" aria-hidden="true" />} onClick={() => go({ finish: item.id })} /> : null}
            <RowMenu label={t("work.more_of", { name: item.title })} items={menu} />
          </>
        )} />
      {update.error || remove.error ? <li><SaveError error={update.error ?? remove.error} /></li> : null}
    </>
  );
}
