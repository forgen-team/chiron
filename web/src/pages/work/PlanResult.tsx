import { useState } from "react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import type { Member } from "@/src/shared/api/team";
import { fixBundle, fixPlan, simulate, simulateBundle, workKeys, type BundleOption, type BundlePlan, type Plan, type PlanRow } from "@/src/shared/api/work";
import { Button, InlineMessage, List, ListRow, RadioGroup, Section, Sheet, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import type { PlanRun } from "./planParams";
import { Loading, shortDay, useScreenParams, workItemHref } from "./shared";

/**
 * 계획 결과: 방해 요인 경고(사람보다 먼저) → 사람별 끝나는 날(이름순·이유) → 일이 2개 이상이면 안 비교 → 결과 고정.
 * 숫자 속도(배수)·순위·추천은 보이지 않는다.
 */
export function PlanResult({ run, members }: { run: PlanRun; members: Member[] }) {
  const { params, go } = useScreenParams();
  const t = useT();
  const singles = useQueries({
    queries: run.singles.map((input) => ({ queryKey: workKeys.plan(input), queryFn: () => simulate(input), staleTime: Infinity })),
  });
  const bundleInput = run.bundle;
  const bundle = useQuery({
    queryKey: bundleInput ? workKeys.bundle(bundleInput) : ["work", "bundle", "none"],
    queryFn: () => simulateBundle(bundleInput!),
    enabled: bundleInput !== null,
    staleTime: Infinity,
  });
  const failed = singles.find((q) => q.isError) ?? (bundle.isError ? bundle : undefined);
  if (failed) { return <LoadError compact what={t("work.result.what")} error={failed.error} onRetry={() => { singles.forEach((q) => void q.refetch()); if (bundleInput) { void bundle.refetch(); } }} />; }
  const plans = singles.map((q) => q.data);
  if (plans.some((p) => !p) || (bundleInput && !bundle.data)) { return <Loading />; }
  const ready = plans as Plan[];
  const off = (params.get("off") ?? "").split(",").filter(Boolean);
  const toggleState = (id: string) => go({ off: (off.includes(id) ? off.filter((x) => x !== id) : [...off, id]).join(",") || null, fixed: null }, true);
  const many = ready.length > 1;
  const needsCheck = [...new Map([...ready.flatMap((p) => p.needsCheck), ...(bundle.data?.needsCheck ?? [])].map((n) => [n.workItemId, n])).values()];
  const fixed = params.get("fixed");
  return (
    <div className="flex flex-col gap-6">
      {ready[0].flowWarnings.map((f) => <InlineMessage key={f.memberId} tone="warning">{f.name} · {f.text}</InlineMessage>)}
      <Section title={t("work.result.by_person")} description={t("work.result.by_person_desc")}>
        {many ? (
          <div className="flex flex-col gap-4">
            {ready.map((p, i) => (
              <Section key={i} headingLevel={3} title={t("work.quoted", { title: p.task.title })} description={t("work.result.task_desc", { type: p.task.typeLabel, hours: p.task.estimateHours })}>
                <PersonList plan={p} onToggleState={toggleState} />
              </Section>
            ))}
          </div>
        ) : <PersonList plan={ready[0]} onToggleState={toggleState} />}
      </Section>
      {bundle.data ? <OptionCompare plan={bundle.data} /> : null}
      {needsCheck.length > 0 ? (
        <Section title={t("work.result.needs_check")} description={t("work.result.needs_check_desc", { count: needsCheck.length })}>
          <List aria-label={t("work.result.needs_check")}>
            {needsCheck.map((n) => <ListRow key={n.workItemId} href={workItemHref(n.workItemId)} title={t("work.quoted", { title: n.title })} meta={n.reason} metaLines={2} />)}
          </List>
        </Section>
      ) : null}
      <FixArea run={run} plan={ready[0]} bundle={bundle.data} members={members} fixed={fixed} />
    </div>
  );
}

function PersonList({ plan, onToggleState }: { plan: Plan; onToggleState: (memberId: string) => void }) {
  const t = useT();
  return (
    <List aria-label={t("work.result.person_ranges", { title: plan.task.title })}>
      {plan.rows.map((row) => <PersonRow key={row.memberId} row={row} onToggleState={() => onToggleState(row.memberId)} />)}
    </List>
  );
}

/** 한 사람 행: 날짜 범위 → 이유(먼저 끝낼 일·휴가·이력 수·상태 경고). 숫자 속도(배수)는 보이지 않는다. 상태로 범위를 넓혔으면 행 끝 "이번엔 끄기". */
function PersonRow({ row, onToggleState }: { row: PlanRow; onToggleState: () => void }) {
  const t = useT();
  const meta = [...row.reasons, row.history.text, row.state?.text, row.memberView ? t("work.result.member_view", { text: row.memberView.text }) : null]
    .filter(Boolean).join(" · ");
  return (
    <ListRow title={t("work.result.row", { name: row.name, p50: shortDay(row.p50Date), p90: shortDay(row.p90Date) })} meta={meta} metaLines={2}
      trailing={row.state?.canTurnOff ? <Button size="sm" variant="ghost" onClick={onToggleState}>{t(row.state.off ? "work.result.turn_on_again" : "work.result.off_this_time")}</Button> : undefined} />
  );
}

/** 안 비교: 안마다 누가 무엇을 맡는지 + 모두 끝나는 날(회차마다 가장 늦은 사람). 안의 순서는 만든 순서 — 빠른 안 표시 없음. */
function OptionCompare({ plan }: { plan: BundlePlan }) {
  const t = useT();
  return (
    <Section title={t("work.result.compare")}>
      <List aria-label={t("work.result.compare")}>
        {plan.options.map((o) => <OptionRow key={o.label} option={o} />)}
      </List>
    </Section>
  );
}

function OptionRow({ option: o }: { option: BundleOption }) {
  const t = useT();
  const title = t("work.result.option_title", { label: o.label, rows: o.rows.map((r) => `${r.name}: ${r.tasks.map((x) => x.title).join(", ")}`).join(" · ") });
  const people = o.rows.map((r) => `${r.name} ${shortDay(r.p50Date)}~${shortDay(r.p90Date)}`).join(" · ");
  return <ListRow title={title} meta={t("work.result.option_meta", { p50: shortDay(o.teamP50Date), p90: shortDay(o.teamP90Date), people })} metaLines="all" />;
}

/** 결과 고정: 고정하기 전에는 주 버튼, 고정한 뒤에는 상태 한 줄. 누구에게(일 하나) · 어느 안으로(일 여럿)는 사용자가 고른다 — 앱은 고르지 않는다. */
function FixArea({ run, plan, bundle, members, fixed }: { run: PlanRun; plan: Plan; bundle: BundlePlan | undefined; members: Member[]; fixed: string | null }) {
  const [open, setOpen] = useState(false);
  const t = useT();
  if (fixed) {
    const who = bundle ? t("work.result.option", { label: fixed }) : members.find((m) => m.id === fixed)?.displayName;
    return <InlineMessage tone="success">{who ? t("work.result.locked_who", { who }) : t("work.result.locked")}</InlineMessage>;
  }
  return (
    <div>
      <Button variant="primary" onClick={() => setOpen(true)}>{t("work.result.lock")}</Button>
      {open ? <FixSheet run={run} plan={plan} bundle={bundle} onClose={() => setOpen(false)} /> : null}
    </div>
  );
}

function FixSheet({ run, plan, bundle, onClose }: { run: PlanRun; plan: Plan; bundle: BundlePlan | undefined; onClose: () => void }) {
  const { go } = useScreenParams();
  const queryClient = useQueryClient();
  const toast = useToast();
  const [pick, setPick] = useState("");
  const t = useT();
  const fix = useMutation({
    mutationFn: async () => { await (run.bundle ? fixBundle(run.bundle, pick) : fixPlan(run.singles[0], pick)); },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: workKeys.items });
      await queryClient.invalidateQueries({ queryKey: workKeys.check });
      onClose();
      go({ fixed: pick }, true);
      toast.show(t("work.result.locked_toast"));
    },
  });
  const options = bundle
    ? bundle.options.map((o) => ({ value: o.label, label: t("work.result.option_with", { label: o.label, names: o.rows.map((r) => r.name).join(", ") }) }))
    : plan.rows.map((r) => ({ value: r.memberId, label: r.name }));
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={t(bundle ? "work.result.lock_option_title" : "work.result.lock_person_title")}
      footer={(
        <>
          <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="primary" disabled={!pick} loading={fix.isPending} onClick={() => fix.mutate()}>{t("work.result.lock")}</Button>
        </>
      )}>
      <RadioGroup label={<span className="sr-only">{t(bundle ? "work.result.pick_option" : "work.result.pick_person")}</span>} name="fix-pick" value={pick} onValueChange={setPick} options={options} />
      <SaveError error={fix.error} className="mt-2" />
    </Sheet>
  );
}
