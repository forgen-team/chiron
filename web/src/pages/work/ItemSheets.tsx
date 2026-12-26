import { useState, type FormEvent } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import type { Member } from "@/src/shared/api/team";
import {
  createInterruption, createWorkItem, listWorkItems, listWorkTypes, updateWorkItem, workKeys,
  type InterruptionKind, type WorkItem, type WorkType,
} from "@/src/shared/api/work";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { kstDate } from "@/src/shared/lib/format";
import { Button, Chip, EmptyState, Select, Sheet, TextField, useToast } from "@forgen-team/ui";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SwitchRow } from "@/src/shared/ui/SwitchRow";
import { hours, KIND_LABELS, STATUS_LABELS, todayISO, useInvalidateWork, useScreenParams } from "./shared";

/** PR·이슈 링크 [제안값 300자, 서버 maxExternalRefLen 과 같게]. 연동으로 PR 시각을 읽지는 않는다 — 링크만. */
const MAX_LINK_LEN = 300;

/** 시트·패널 셋: 주소의 `?new=1`(+`?member=`)·`?finish=<id>`·`?item=<id>` 로 열고, 닫으면 그 키를 지운다(replace). */
export function WorkOverlays({ members }: { members: Member[] }) {
  const { params } = useScreenParams();
  const types = useQuery({ queryKey: workKeys.types, queryFn: listWorkTypes });
  const items = useQuery({ queryKey: workKeys.items, queryFn: listWorkItems });
  const finishing = items.data?.find((w) => w.id === params.get("finish"));
  const viewing = items.data?.find((w) => w.id === params.get("item"));
  return (
    <>
      {params.get("new") === "1" && types.data ? <NewItemSheet members={members} types={types.data.filter((t) => !t.archived)} /> : null}
      {finishing ? <FinishSheet item={finishing} /> : null}
      {viewing ? <ItemPanel item={viewing} members={members} types={types.data ?? []} /> : null}
    </>
  );
}

const numberProps = { type: "number", inputMode: "decimal", min: 0.5, max: 1000, step: 0.5 } as const;

/** 일 기록 시트(필드 4: 일·종류·맡은 사람·추정 시간, 나머지 선택 항목은 접기). */
function NewItemSheet({ members, types }: { members: Member[]; types: WorkType[] }) {
  const { params, go } = useScreenParams();
  const invalidate = useInvalidateWork();
  const toast = useToast();
  const t = useT();
  const preset = params.get("member");
  const [v, setV] = useState({
    title: "", typeKey: types[0]?.key ?? "", memberId: members.find((m) => m.id === preset)?.id ?? members[0]?.id ?? "",
    estimate: "", link: "", estimateBy: "me" as "me" | "member",
  });
  const [more, setMore] = useState(false);
  const close = () => go({ new: null, member: null }, true);
  const create = useMutation({
    mutationFn: () => createWorkItem({
      memberId: v.memberId, typeKey: v.typeKey, title: v.title, estimateHours: Number(v.estimate), estimateBy: v.estimateBy,
      externalRef: v.link.trim() || undefined,
    }),
    onSuccess: async () => { await invalidate(); close(); toast.show(t("work.item_recorded")); },
  });
  const submit = (e?: FormEvent) => { e?.preventDefault(); create.mutate(); };
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { close(); } }} title={t("app.action.work_new")} desktop="dialog"
      footer={(
        <>
          <Button variant="secondary" onClick={close}>{t("common.cancel")}</Button>
          {types.length > 0 ? <Button variant="primary" loading={create.isPending} disabled={!v.memberId} onClick={() => submit()}>{t("app.action.work_new")}</Button> : null}
        </>
      )}>
      {types.length === 0 ? (
        <EmptyState title={t("work.no_types")} description={t("work.no_types_desc")} />
      ) : (
        <form aria-label={t("app.action.work_new")} onSubmit={submit} className="flex flex-col gap-4">
          <TextField label={t("work.task")} required value={v.title} onValueChange={({ value }) => setV({ ...v, title: value })} inputProps={{ maxLength: 120 }} />
          <Select label={t("work.type")} value={v.typeKey} onValueChange={(typeKey) => setV({ ...v, typeKey })} options={types.map((t) => ({ value: t.key, label: t.label }))} />
          <div role="group" aria-label={t("work.assignee")} className="flex flex-col gap-2">
            <span className="text-sm font-medium text-fg">{t("work.assignee")}</span>
            <div className="flex flex-wrap gap-2">
              {members.map((m) => (
                <Chip key={m.id} selected={v.memberId === m.id} onSelectedChange={() => setV({ ...v, memberId: m.id })}>{m.displayName}</Chip>
              ))}
            </div>
          </div>
          <TextField label={t("work.estimate_field")} required description={t("work.estimate_field_hint")} value={v.estimate} onValueChange={({ value }) => setV({ ...v, estimate: value })} inputProps={numberProps} />
          <Button variant="ghost" size="sm" className="self-start" aria-expanded={more} onClick={() => setMore(!more)}>{t(more ? "work.collapse" : "work.write_more")}</Button>
          {more ? (
            <>
              <TextField label={t("work.link")} description={t("work.link_hint")} placeholder="https://github.com/…/pull/123" value={v.link}
                onValueChange={({ value }) => setV({ ...v, link: value })} inputProps={{ type: "url", maxLength: MAX_LINK_LEN }} />
              <SwitchRow label={t("work.member_estimate")} checked={v.estimateBy === "member"} onChange={(on) => setV({ ...v, estimateBy: on ? "member" : "me" })} />
            </>
          ) : null}
          <SaveError error={create.error} />
        </form>
      )}
    </Sheet>
  );
}

const INTERRUPTIONS: InterruptionKind[] = ["review_wait", "incident", "other"];
/** Select 는 빈 값("")을 옵션 값으로 못 쓴다. */
const NO_INTERRUPTION = "none";

/** 끝남 기록 시트: 실제 걸린 시간(필수) · 방해 요인(선택 — 고르면 오늘 날짜로 가용 시간에서 뺄 시간을 함께 남긴다). */
function FinishSheet({ item }: { item: WorkItem }) {
  const { go } = useScreenParams();
  const invalidate = useInvalidateWork();
  const toast = useToast();
  const t = useT();
  const [actual, setActual] = useState("");
  const [kind, setKind] = useState("");
  const [lost, setLost] = useState("");
  const close = () => go({ finish: null }, true);
  const finish = useMutation({
    mutationFn: async () => {
      await updateWorkItem(item.id, { status: "done", actualHours: Number(actual) });
      if (kind) {
        await createInterruption({ memberId: item.memberId, kind: kind as InterruptionKind, startsOn: todayISO(), hours: Number(lost), note: item.title });
      }
    },
    onSuccess: async () => { await invalidate(); close(); toast.show(t("work.finished_toast", { title: item.title })); },
  });
  const submit = (e?: FormEvent) => { e?.preventDefault(); finish.mutate(); };
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { close(); } }} title={t("work.finish_of", { title: item.title })} desktop="dialog"
      footer={(
        <>
          <Button variant="secondary" onClick={close}>{t("common.cancel")}</Button>
          <Button variant="primary" loading={finish.isPending} onClick={() => submit()}>{t("work.finish")}</Button>
        </>
      )}>
      <form aria-label={t("work.finish")} onSubmit={submit} className="flex flex-col gap-4">
        <TextField label={t("work.actual_field")} required description={t("work.actual_field_hint")} value={actual} onValueChange={({ value }) => setActual(value)} inputProps={numberProps} />
        <Select label={t("work.interruption_optional")} value={kind || NO_INTERRUPTION} onValueChange={(k) => setKind(k === NO_INTERRUPTION ? "" : k)}
          options={[{ value: NO_INTERRUPTION, label: t("work.none") }, ...INTERRUPTIONS.map((k) => ({ value: k, label: KIND_LABELS[k] }))]} />
        {kind ? (
          <TextField label={t("work.lost")} required description={t("work.hours_24_hint")} value={lost} onValueChange={({ value }) => setLost(value)}
            inputProps={{ type: "number", inputMode: "decimal", min: 0.5, max: 24, step: 0.5 }} />
        ) : null}
        <SaveError error={finish.error} />
      </form>
    </Sheet>
  );
}

/** 일 옆 패널: 전체 정보 + PR·이슈 링크 고치기(비우면 지움). */
function ItemPanel({ item, members, types }: { item: WorkItem; members: Member[]; types: WorkType[] }) {
  const { go } = useScreenParams();
  const invalidate = useInvalidateWork();
  const toast = useToast();
  const t = useT();
  const [link, setLink] = useState(item.externalRef ?? "");
  const close = () => go({ item: null }, true);
  const save = useMutation({
    mutationFn: () => updateWorkItem(item.id, { externalRef: link.trim() }),
    onSuccess: async () => { await invalidate(); close(); toast.show(t("work.link_saved")); },
  });
  const facts: [MessageKey, string][] = [
    ["work.assignee", members.find((m) => m.id === item.memberId)?.displayName ?? t("work.unknown")],
    ["work.type", types.find((x) => x.key === item.typeKey)?.label ?? item.typeKey],
    ["work.fact.status", STATUS_LABELS[item.status]],
    ["work.fact.estimate", t("work.estimate_by", { hours: hours(item.estimateHours), by: t(item.estimateBy === "member" ? "work.by_member" : "work.by_me") })],
    ...(item.actualHours !== null ? [["work.fact.actual", t("work.hours", { hours: hours(item.actualHours) })] as [MessageKey, string]] : []),
    ...(item.startedAt ? [["work.fact.started", kstDate(item.startedAt)] as [MessageKey, string]] : []),
    ...(item.finishedAt ? [["work.fact.finished", kstDate(item.finishedAt)] as [MessageKey, string]] : []),
    ...(item.calcExcluded ? [["work.fact.calc", t("work.calc_out")] as [MessageKey, string]] : []),
  ];
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { close(); } }} title={item.title} desktop="side"
      footer={(
        <>
          <Button variant="secondary" onClick={close}>{t("common.close")}</Button>
          <Button variant="primary" loading={save.isPending} disabled={link.trim() === (item.externalRef ?? "")} onClick={() => save.mutate()}>{t("work.save_link")}</Button>
        </>
      )}>
      <div className="flex flex-col gap-6">
        <dl aria-label={t("work.info")} className="grid grid-cols-[6rem_1fr] gap-x-3 gap-y-2 text-sm">
          {facts.map(([k, val]) => (
            <div key={k} className="contents"><dt className="text-fg-muted">{t(k)}</dt><dd className="text-fg">{val}</dd></div>
          ))}
        </dl>
        <div className="flex flex-col gap-2">
          <TextField label={t("work.link")} description={t("work.link_edit_hint")} placeholder="https://github.com/…/pull/123" value={link}
            onValueChange={({ value }) => setLink(value)} inputProps={{ type: "url", maxLength: MAX_LINK_LEN }} />
          {item.externalRef ? (
            <a href={item.externalRef} target="_blank" rel="noopener noreferrer" className="inline-flex min-h-touch w-fit items-center text-sm text-accent-text hover:underline">{t("work.open_link")}</a>
          ) : null}
          <SaveError error={save.error} />
        </div>
      </div>
    </Sheet>
  );
}
