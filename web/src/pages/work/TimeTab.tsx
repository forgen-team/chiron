import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { teamKeys } from "@/src/shared/api/team";
import {
  createInterruption, deleteInterruption, getAvailability, updateFocusHours, workKeys,
  type Interruption, type InterruptionInput, type InterruptionKind, type MemberAvailability,
} from "@/src/shared/api/work";
import { useT } from "@/src/shared/i18n";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { dayLabel } from "@/src/shared/lib/format";
import { Button, EmptyState, List, ListRow, Section, Select, Table, TextField, useToast, type TableColumn } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { DayField } from "@/src/shared/ui/DayField";
import { HolidaysSection } from "./HolidaysSection";
import { hours, KIND_LABELS, Loading, percent, todayISO, useInvalidateWork } from "./shared";
import { RowMenu } from "@/src/shared/ui/RowMenu";

/** 가용 시간 탭: 사람별 앞으로 14일 집중 가능 시간(휴가·온콜을 뺀 값, 이름순) 표 · 방해 요인 기록 · 공휴일. */
export function TimeTab() {
  const from = todayISO();
  const query = useQuery({ queryKey: workKeys.availability(from), queryFn: () => getAvailability(from) });
  const t = useT();
  if (query.isPending) { return <Loading />; }
  if (query.isError) { return <LoadError compact what={t("work.time_what")} error={query.error} onRetry={() => void query.refetch()} />; }
  const members = query.data;
  return (
    <div className="flex flex-col gap-8">
      {members.length === 0 ? (
        <EmptyState title={t("work.time_empty")} />
      ) : (
        <>
          <Section title={t("work.focus_next", { count: members[0].days.length })} description={holidayLine(members[0], t)}>
            <AvailabilityTable members={members} />
          </Section>
          <InterruptionsSection members={members} />
          <InterruptionForm members={members} />
        </>
      )}
      <HolidaysSection />
    </div>
  );
}

/** 공휴일은 모두에게 같으므로 한 줄로만(아래 「공휴일」 섹션이 고치는 자리). */
type T = ReturnType<typeof useT>;

function holidayLine(member: MemberAvailability, t: T): string {
  const days = member.days.filter((d) => d.holiday !== null);
  return days.length > 0
    ? t("work.holiday_line", { days: days.map((d) => `${dayLabel(d.date)}${d.holiday ? ` ${d.holiday}` : ""}`).join(", ") })
    : t("work.no_holiday");
}

/** 행 = 팀원, 열 = 하루 집중 시간·앞으로 N일 막대(표). 600 미만에서는 키트가 행 목록으로 바꾼다. */
function AvailabilityTable({ members }: { members: MemberAvailability[] }) {
  const t = useT();
  const columns: TableColumn<MemberAvailability>[] = [
    { key: "name", header: t("work.member"), cell: (m) => <MemberCell member={m} /> },
    { key: "focus", header: t("work.col_focus"), cell: (m) => <FocusHoursEditor member={m} /> },
    { key: "days", header: t("work.col_days", { count: members[0].days.length }), cell: (m) => <CapacityStrip member={m} /> },
  ];
  return <Table caption={t("work.table_caption")} columns={columns} rows={members} rowKey={(m) => m.memberId} />;
}

/** 이름 + 최근 30일 방해 요인 합계(+ 많으면 한 줄 경고). */
function MemberCell({ member }: { member: MemberAvailability }) {
  const r = member.recent;
  const t = useT();
  const recent = t("work.recent", { review: hours(r.reviewWaitHours), incident: hours(r.incidentHours), other: hours(r.otherHours) });
  return (
    <div className="flex flex-col gap-1">
      <RouterLink href={`/members/${encodeURIComponent(member.memberId)}`} className="inline-flex min-h-touch w-fit items-center text-fg hover:underline">{member.name}</RouterLink>
      <span className="text-xs font-normal text-fg-secondary">
        {r.availableHours > 0 ? t("work.recent_share", { text: recent, share: percent(r.share) }) : recent}
      </span>
      {r.heavy ? <span className="text-xs font-normal text-warning">{t("work.heavy")}</span> : null}
    </div>
  );
}

/**
 * 막대(의존성 없는 SVG). 높이 = 그날 집중 가능 시간, 주말·공휴일·휴가는 빈 칸.
 * 데이터 표시라 강조색 대신 무채색 토큰만 쓴다. 칸 너비를 px 그대로 써서 날짜 글자가 줄지 않는다(12px).
 */
function CapacityStrip({ member }: { member: MemberAvailability }) {
  const w = 24;
  const h = 40;
  const max = Math.max(member.focusHoursPerDay, 1);
  const width = member.days.length * w;
  const t = useT();
  const dayValue = (d: MemberAvailability["days"][number]) => {
    if (d.holiday === null) { return t("work.hours", { hours: hours(d.hours) }); }
    return d.holiday ? t("work.strip_holiday_named", { name: d.holiday }) : t("work.strip_holiday");
  };
  const summary = member.days.map((d) => `${dayLabel(d.date)} ${dayValue(d)}`).join(", ");
  return (
    <svg role="img" aria-label={t("work.strip_label", { title: t("work.focus_next", { count: member.days.length }), summary })} width={width} height={h + 16} viewBox={`0 0 ${width} ${h + 16}`} className="block max-w-full">
      {member.days.map((d, i) => {
        const bh = (d.hours / max) * h;
        return (
          <g key={d.date}>
            <rect x={i * w + 3} y={h - bh} width={w - 6} height={Math.max(bh, 0)} rx={2} className={d.workday ? "fill-fg-muted" : "fill-line"} />
            {!d.workday || d.hours === 0 ? <rect x={i * w + 3} y={h - 2} width={w - 6} height={2} className="fill-line-strong" /> : null}
            <text x={i * w + w / 2} y={h + 13} textAnchor="middle" className="fill-fg-muted text-xs">{Number(d.date.slice(8, 10))}</text>
          </g>
        );
      })}
    </svg>
  );
}

function FocusHoursEditor({ member }: { member: MemberAvailability }) {
  const queryClient = useQueryClient();
  const invalidate = useInvalidateWork();
  const [value, setValue] = useState(String(member.focusHoursPerDay));
  const t = useT();
  const save = useMutation({
    mutationFn: () => updateFocusHours(member.memberId, Number(value)),
    onSuccess: async () => { await invalidate(); await queryClient.invalidateQueries({ queryKey: teamKeys.members }); },
  });
  return (
    <div className="flex flex-wrap items-center gap-2">
      <TextField label={<span className="sr-only">{t("work.focus_label", { name: member.name })}</span>} suffix={t("work.hours_suffix")} className="w-32" value={value} onValueChange={({ value: v }) => setValue(v)}
        inputProps={{ type: "number", inputMode: "decimal", min: 0.5, max: 24, step: 0.5 }} />
      {Number(value) !== member.focusHoursPerDay ? <Button variant="secondary" size="sm" loading={save.isPending} onClick={() => save.mutate()}>{t("work.save")}</Button> : null}
      <SaveError error={save.error} className="w-full" />
    </div>
  );
}

function interruptionTitle(it: Interruption, t: T): string {
  const range = `${dayLabel(it.startsOn)}${it.endsOn && it.endsOn !== it.startsOn ? `~${dayLabel(it.endsOn)}` : ""}`;
  return it.hours !== null && it.kind !== "leave"
    ? t("work.interruption_hours", { range, kind: KIND_LABELS[it.kind], hours: hours(it.hours) })
    : t("work.interruption", { range, kind: KIND_LABELS[it.kind] });
}

/** 지운 방해 요인을 다시 만들 입력(되돌리기용). workItemId 는 서버가 받지만 화면 타입에는 없어 함께 넘긴다. */
function inputOf(it: Interruption): InterruptionInput & { workItemId?: string | null } {
  return {
    memberId: it.memberId, kind: it.kind, startsOn: it.startsOn.slice(0, 10), endsOn: it.endsOn?.slice(0, 10), hours: it.hours ?? undefined,
    planned: it.planned, note: it.note ?? undefined, workItemId: it.workItemId,
  };
}

/** 최근·예정 방해 요인 — 팀원마다 나누지 않고 한 목록(제목 앞에 팀원 이름). */
function InterruptionsSection({ members }: { members: MemberAvailability[] }) {
  const invalidate = useInvalidateWork();
  const toast = useToast();
  const t = useT();
  const restore = useMutation({ mutationFn: (input: InterruptionInput) => createInterruption(input), onSuccess: () => invalidate() });
  const remove = useMutation({ mutationFn: deleteInterruption, onSuccess: () => invalidate() });
  const rows = members.flatMap((m) => m.interruptions.map((it) => ({ name: m.name, it })));
  if (rows.length === 0) { return <Section title={t("work.interruptions")} description={t("work.interruptions_none")} />; }
  const erase = (name: string, it: Interruption) => remove.mutate(it.id, {
    onSuccess: () => toast.undo(t("work.interruption_removed", { name, title: interruptionTitle(it, t) }), () => restore.mutate(inputOf(it))),
  });
  return (
    <Section title={t("work.interruptions")}>
      <List aria-label={t("work.interruptions")}>
        {rows.map(({ name, it }) => (
          <ListRow key={it.id} title={`${name} · ${interruptionTitle(it, t)}`} meta={`${t(it.planned ? "work.planned" : "work.happened")}${it.note ? ` · ${it.note}` : ""}`}
            trailing={<RowMenu label={t("work.more_of", { name: `${name} ${interruptionTitle(it, t)}` })} items={[{ key: "delete", label: t("work.remove"), danger: true, leaves: true, onSelect: () => erase(name, it) }]} />} />
        ))}
      </List>
      <SaveError error={remove.error ?? restore.error} />
    </Section>
  );
}

const KINDS: InterruptionKind[] = ["leave", "oncall", "review_wait", "incident", "other"];

function InterruptionForm({ members }: { members: MemberAvailability[] }) {
  const invalidate = useInvalidateWork();
  const t = useT();
  const empty = { memberId: members[0]?.memberId ?? "", kind: "leave" as InterruptionKind, startsOn: todayISO(), endsOn: "", hours: "", note: "" };
  const [v, setV] = useState(empty);
  const create = useMutation({
    mutationFn: () => createInterruption({
      memberId: v.memberId, kind: v.kind, startsOn: v.startsOn, endsOn: v.endsOn || undefined,
      hours: v.kind === "leave" ? undefined : Number(v.hours), note: v.note || undefined,
    }),
    onSuccess: async () => { setV({ ...empty, memberId: v.memberId }); await invalidate(); },
  });
  const submit = (e: FormEvent) => { e.preventDefault(); create.mutate(); };
  const leave = v.kind === "leave";
  return (
    <Section title={t("work.interruption_form")}>
      <form aria-label={t("work.interruption_form")} onSubmit={submit} className="grid gap-4 sm:grid-cols-3">
        <Select label={t("work.member")} value={v.memberId} onValueChange={(memberId) => setV({ ...v, memberId })} options={members.map((m) => ({ value: m.memberId, label: m.name }))} />
        <Select label={t("work.kind")} value={v.kind} onValueChange={(kind) => setV({ ...v, kind: kind as InterruptionKind })} options={KINDS.map((k) => ({ value: k, label: KIND_LABELS[k] }))} />
        <TextField label={t("work.hours_off")} description={t(leave ? "work.leave_hint" : "work.hours_24_hint")} disabled={leave} required={!leave}
          value={v.hours} onValueChange={({ value }) => setV({ ...v, hours: value })} inputProps={{ type: "number", inputMode: "decimal", min: 0.5, max: 24, step: 0.5 }} />
        <DayField label={t("work.starts")} required value={v.startsOn} onChange={(startsOn) => setV({ ...v, startsOn })} />
        <DayField label={t("work.ends")} description={t("work.ends_hint")} clearable value={v.endsOn} onChange={(endsOn) => setV({ ...v, endsOn })} />
        <TextField label={t("work.note")} description={t("work.note_hint")} value={v.note} onValueChange={({ value }) => setV({ ...v, note: value })} inputProps={{ maxLength: 200 }} />
        <SaveError error={create.error} className="sm:col-span-3" />
        <div className="flex justify-end sm:col-span-3">
          <Button type="submit" variant="primary" loading={create.isPending} disabled={!v.memberId}>{t("work.record")}</Button>
        </div>
      </form>
    </Section>
  );
}
