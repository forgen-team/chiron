import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import type { Member } from "@/src/shared/api/team";
import { listWorkItems, listWorkTypes, workKeys, type WorkItem, type WorkType } from "@/src/shared/api/work";
import { Button, Chip, EmptyState, IconButton, Section, Select, TextField } from "@forgen-team/ui";
import { DayField } from "@/src/shared/ui/DayField";
import { X } from "lucide-react";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RowItem } from "@/src/shared/ui/RowItem";
import { SaveError } from "@/src/shared/ui/SaveError";
import { PlanResult } from "./PlanResult";
import { blankJob, draftFrom, MAX_JOBS, newSeed, OPTION_LABELS, paramsFor, runFrom, type JobDraft, type PlanDraft } from "./planParams";
import { Loading, todayISO, useScreenParams } from "./shared";

/**
 * 계획 탭: 나눌 일 → 맡을 수 있는 사람 → 「범위 보기」 → 사람별 끝나는 날(일이 2개 이상이면 안 비교) → 「결과 고정」.
 * 결과는 이름순·날짜 범위·이유만 — 순위·배수·추천 없음. 입력과 시드는 주소에 남겨 같은 주소 = 같은 결과.
 */
export function PlanTab({ members }: { members: Member[] }) {
  const { params } = useScreenParams();
  const types = useQuery({ queryKey: workKeys.types, queryFn: listWorkTypes });
  const items = useQuery({ queryKey: workKeys.items, queryFn: listWorkItems });
  const t = useT();
  if (types.isPending || items.isPending) { return <Loading />; }
  if (types.isError) { return <LoadError compact what={t("work.types_what")} error={types.error} onRetry={() => void types.refetch()} />; }
  if (items.isError) { return <LoadError compact what={t("work.items_what")} error={items.error} onRetry={() => void items.refetch()} />; }
  const active = types.data.filter((x) => !x.archived);
  if (active.length === 0) {
    return <EmptyState title={t("work.no_types")} description={t("work.no_types_desc")} />;
  }
  const devIds = new Set(members.map((m) => m.id));
  const planned = items.data.filter((w) => w.status === "planned" && devIds.has(w.memberId));
  const run = runFrom(params);
  // 결과를 바꾸는 키만 열쇠로 — 이름 순서·끄기 같은 보기 값이 아니라 입력이 바뀔 때(뒤로 가기 포함)만 폼을 다시 맞춘다.
  const formKey = ["start", "c", "pa", "pb", "pc", ...Array.from({ length: MAX_JOBS }, (_, i) => [`w${i}`, `t${i}`, `k${i}`, `e${i}`, `s${i}`]).flat()]
    .map((k) => params.get(k) ?? "").join("|");
  return (
    <>
      <PlanForm key={formKey} members={members} types={active} planned={planned} />
      {run ? <PlanResult run={run} members={members} /> : null}
    </>
  );
}

function initialDraft(params: URLSearchParams, members: Member[], types: WorkType[]): PlanDraft {
  const d = draftFrom(params);
  const type = types[0]?.key ?? "";
  const start = d.start || todayISO();
  const jobs = (d.jobs.length > 0 ? d.jobs : [blankJob(type)]).map((j) => ({ ...j, start: j.start || start }));
  const options = d.options.length >= 2 ? d.options : [jobs.map(() => ""), jobs.map(() => "")];
  return { jobs, options, start, candidates: d.candidates.length > 0 ? d.candidates : members.map((m) => m.id) };
}

function PlanForm({ members, types, planned }: { members: Member[]; types: WorkType[]; planned: WorkItem[] }) {
  const { params, go } = useScreenParams();
  const [d, setD] = useState<PlanDraft>(() => initialDraft(params, members, types));
  const [message, setMessage] = useState<string | null>(null);
  const t = useT();
  const many = d.jobs.length > 1;
  const typeKey = types[0]?.key ?? "";
  // 새 줄의 시작일은 첫 줄의 것(없으면 오늘) — 행마다 바꿀 수 있다.
  const addJob = () => setD({ ...d, jobs: [...d.jobs, blankJob(typeKey, d.jobs[0]?.start || todayISO())], options: d.options.map((o) => [...o, ""]) });
  const removeJob = (i: number) => setD({ ...d, jobs: d.jobs.filter((_, j) => j !== i), options: d.options.map((o) => o.filter((_, j) => j !== i)) });
  const editJob = (i: number, patch: Partial<JobDraft>) => setD({ ...d, jobs: d.jobs.map((j, k) => (k === i ? { ...j, ...patch } : j)) });
  const assign = (o: number, i: number, memberId: string) => setD({ ...d, options: d.options.map((opt, p) => (p === o ? opt.map((m, j) => (j === i ? memberId : m)) : opt)) });
  const toggle = (id: string, on: boolean) => setD({ ...d, candidates: on ? [...d.candidates, id] : d.candidates.filter((c) => c !== id) });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (many && d.options.some((o) => o.slice(0, d.jobs.length).some((id) => !id))) {
      setMessage(t("work.plan.need_options"));
      return;
    }
    if (d.jobs.some((j) => !j.start)) {
      setMessage(t("work.plan.need_start"));
      return;
    }
    setMessage(null);
    go(paramsFor(d, newSeed()), true);
  };
  const names = [...members].sort((a, b) => a.displayName.localeCompare(b.displayName, "ko"));
  return (
    <form aria-label={t("work.tab.plan")} onSubmit={submit} className="flex flex-col gap-6">
      <Section title={t("work.plan.jobs")}
        action={<Button variant="ghost" size="sm" disabled={d.jobs.length >= MAX_JOBS} onClick={addJob}>{t("work.plan.add_job")}</Button>}>
        <ul className="flex flex-col" aria-label={t("work.plan.jobs")}>
          {d.jobs.map((j, i) => (
            <JobRow key={i} index={i} job={j} jobs={d.jobs} types={types} planned={planned} members={names}
              options={many ? d.options : []} onEdit={(patch) => editJob(i, patch)} onAssign={(o, id) => assign(o, i, id)}
              onRemove={many ? () => removeJob(i) : undefined} />
          ))}
        </ul>
        {many ? <OptionButtons d={d} setD={setD} /> : null}
      </Section>
      <Section title={t("work.plan.candidates")}>
        <div role="group" aria-label={t("work.plan.candidates")} className="flex flex-wrap gap-2">
          {names.map((m) => (
            <Chip key={m.id} selected={d.candidates.includes(m.id)} onSelectedChange={(on) => toggle(m.id, on)}>{m.displayName}</Chip>
          ))}
        </div>
      </Section>
      <SaveError message={message} />
      <div>
        <Button type="submit" variant="primary" disabled={d.candidates.length === 0}>{t("work.plan.show_range")}</Button>
      </div>
    </form>
  );
}

/** Select 는 빈 값("")을 옵션 값으로 못 쓴다 — 「새 일」은 이 표시 값으로 고르고 주소에는 비워 둔다. */
const NEW_JOB = "new";

interface JobRowProps {
  index: number;
  job: JobDraft;
  jobs: JobDraft[];
  types: WorkType[];
  planned: WorkItem[];
  members: Member[];
  /** options[o][i] — 일이 하나면 빈 배열. */
  options: string[][];
  onEdit: (patch: Partial<JobDraft>) => void;
  onAssign: (option: number, memberId: string) => void;
  onRemove?: () => void;
}

/** 한 줄 = 일 하나: (기록된 일 고르기) · 일 · 종류 · 추정 · 시작, 일이 여럿이면 안마다 맡을 사람. */
function JobRow({ index: i, job, jobs, types, planned, members, options, onEdit, onAssign, onRemove }: JobRowProps) {
  // 다른 줄에서 이미 고른 기록된 일은 빼고 보인다(같은 일을 두 번 묶지 않게).
  const taken = new Set(jobs.filter((_, j) => j !== i).map((x) => x.item).filter(Boolean));
  const choices = planned.filter((w) => !taken.has(w.id));
  const n = i + 1;
  const t = useT();
  return (
    <RowItem className="gap-3 py-4" aria-label={t("work.plan.job_n", { n })}>
      <div className="flex flex-wrap items-end gap-3">
        {choices.length > 0 || job.item ? (
          <Select label={t("work.plan.recorded_job", { n })} className="min-w-[10rem] flex-1" value={job.item || NEW_JOB} onValueChange={(item) => onEdit({ item: item === NEW_JOB ? "" : item })}
            options={[{ value: NEW_JOB, label: t("work.plan.new_job") }, ...choices.map((w) => ({ value: w.id, label: t("work.plan.job_choice", { title: w.title, hours: w.estimateHours }) }))]} />
        ) : null}
        {job.item ? null : (
          <>
            <TextField label={t("work.task")} required className="min-w-[10rem] flex-[2]" placeholder={t("work.plan.title_placeholder")} value={job.title}
              onValueChange={({ value }) => onEdit({ title: value })} inputProps={{ maxLength: 120 }} />
            <Select label={t("work.type")} className="min-w-[8rem] flex-1" value={job.type} onValueChange={(type) => onEdit({ type })}
              options={types.map((x) => ({ value: x.key, label: x.label }))} />
            <TextField label={t("work.plan.est")} required className="w-28" description={t("work.plan.est_hint")} value={job.est} onValueChange={({ value }) => onEdit({ est: value })}
              inputProps={{ type: "number", inputMode: "decimal", min: 0.5, max: 1000, step: 0.5 }} />
          </>
        )}
        <DayField label={t("work.plan.start_n", { n })} required value={job.start} onChange={(start) => onEdit({ start })} />
        {onRemove ? <IconButton aria-label={t("work.plan.remove_job", { n })} variant="ghost" icon={<X className="h-4 w-4" aria-hidden="true" />} onClick={onRemove} /> : null}
      </div>
      {options.length > 0 ? (
        <div className="flex flex-wrap items-end gap-3">
          {options.map((opt, o) => (
            <Select key={o} label={t("work.plan.option_n", { n, option: OPTION_LABELS[o] })} placeholder={t("work.plan.assignee_placeholder")} className="min-w-[9rem]" value={opt[i] ?? ""} onValueChange={(id) => onAssign(o, id)}
              options={members.map((m) => ({ value: m.id, label: m.displayName }))} />
          ))}
        </div>
      ) : null}
    </RowItem>
  );
}

/** 안 C 더하기·빼기(안은 2~3개). */
function OptionButtons({ d, setD }: { d: PlanDraft; setD: (d: PlanDraft) => void }) {
  const n = d.options.length;
  const t = useT();
  return (
    <div className="mt-2 flex flex-wrap gap-2">
      {n < OPTION_LABELS.length ? (
        <Button variant="ghost" size="sm" onClick={() => setD({ ...d, options: [...d.options, d.jobs.map(() => "")] })}>{t("work.plan.add_option", { option: OPTION_LABELS[n] })}</Button>
      ) : null}
      {n > 2 ? <Button variant="ghost" size="sm" onClick={() => setD({ ...d, options: d.options.slice(0, n - 1) })}>{t("work.plan.remove_option", { option: OPTION_LABELS[n - 1] })}</Button> : null}
    </div>
  );
}
