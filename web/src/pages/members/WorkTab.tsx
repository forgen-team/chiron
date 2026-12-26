import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { hours, STATUS_LABELS, workItemHref } from "@/src/pages/work/shared";
import { isAllocatable, type Member } from "@/src/shared/api/team";
import { getRatios, listWorkItems, listWorkTypes, workKeys, type WorkItem } from "@/src/shared/api/work";
import { Button, EmptyState, List, ListRow, ListSkeleton, Section } from "@forgen-team/ui";
import { t as tNow, useT } from "@/src/shared/i18n";
import { quoted } from "@/src/shared/lib/quote";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { JOB_LABEL, shortDate } from "./labels";
import { MemberFeedback } from "./MemberFeedback";
import { SectionLink, useScreenParams } from "./screen";

/**
 * 일 탭: 맡은 일 · 끝난 일(추정 → 실제) · 면담에서 확인할 추정(일 종류별 배수 — 배수는 여기만) · 추정 확인 기록.
 * 직군이 개발이 아니면 배분 대상이 아니다. 끝에 "만든 기능의 피드백"(CX 피드백이 켜져 있을 때, 직군과 관계없이).
 */
export function WorkTab({ member }: { member: Member }) {
  const t = useT();
  const { href } = useScreenParams();
  if (!isAllocatable(member)) {
    const title = member.jobFamily ? t("members.work.not_target", { job: JOB_LABEL[member.jobFamily] }) : t("members.work.not_target_none");
    return (
      <>
        <EmptyState title={title}
          action={<Button asChild variant="secondary"><RouterLink href={href({ edit: "1" })}>{t("app.action.member_edit")}</RouterLink></Button>} />
        <MemberFeedback member={member} />
      </>
    );
  }
  return (
    <>
      <DevWork memberId={member.id} />
      <MemberFeedback member={member} />
    </>
  );
}

function DevWork({ memberId }: { memberId: string }) {
  const t = useT();
  const items = useQuery({ queryKey: workKeys.items, queryFn: listWorkItems });
  const types = useQuery({ queryKey: workKeys.types, queryFn: listWorkTypes });
  const ratios = useQuery({ queryKey: workKeys.ratios(memberId), queryFn: () => getRatios(memberId) });
  const typeLabel = (key: string) => types.data?.find((t) => t.key === key)?.label ?? key;
  const mine = (items.data ?? []).filter((w) => w.memberId === memberId);
  const open = mine.filter((w) => w.status === "planned" || w.status === "in_progress");
  const done = mine.filter((w) => w.status === "done");
  const reviews = (ratios.data ?? []).flatMap((r) => r.reviews.map((v) => ({ ...v, label: r.label })))
    .sort((a, b) => b.reviewedAt.localeCompare(a.reviewedAt));
  const itemsState = items.isPending ? "loading" : items.isError ? <LoadError compact what={t("members.work.items_what")} error={items.error} onRetry={() => void items.refetch()} /> : null;
  const ratiosState = ratios.isPending ? "loading" : ratios.isError ? <LoadError compact what={t("members.work.ratios_what")} error={ratios.error} onRetry={() => void ratios.refetch()} /> : null;
  return (
    <>
      <Section title={t("members.work.open")} action={<SectionLink href={`/work?tab=items&new=1&member=${encodeURIComponent(memberId)}`}>{t("app.action.work_new")}</SectionLink>}>
        <Rows state={itemsState} empty={t("members.work.open_empty")} label={t("members.work.open")}
          action={<Button asChild variant="secondary"><RouterLink href={`/work?tab=items&new=1&member=${encodeURIComponent(memberId)}`}>{t("app.action.work_new")}</RouterLink></Button>}>
          {open.map((w) => (
            <ListRow key={w.id} href={workItemHref(w.id)} title={w.title}
              meta={`${typeLabel(w.typeKey)} · ${t("members.work.estimate", { hours: hours(w.estimateHours) })} · ${STATUS_LABELS[w.status]}`} />
          ))}
        </Rows>
      </Section>
      <Section title={t("members.work.done")}>
        <Rows state={itemsState} empty={t("members.work.done_empty")} label={t("members.work.done")}
          action={<Button asChild variant="secondary"><RouterLink href="/work?tab=items">{t("members.work.view")}</RouterLink></Button>}>
          {done.map((w) => <ListRow key={w.id} href={workItemHref(w.id)} title={w.title} meta={doneMeta(w, typeLabel(w.typeKey))} />)}
        </Rows>
      </Section>
      <Section title={t("members.work.ratios")}>
        <Rows state={ratiosState} empty={t("members.work.ratios_empty")} label={t("members.work.ratios")}>
          {(ratios.data ?? []).map((r) => (
            <ListRow key={r.typeKey} title={`${r.label} · ${t("members.work.ratio", { ratio: r.ratio.toFixed(1) })}`}
              meta={[
                t("members.work.history", { count: r.count }), r.teamAverage ? t("members.work.team_average") : null,
                r.lowHistory && !r.teamAverage ? t("members.work.low_history") : null,
              ].filter(Boolean).join(" · ")} />
          ))}
        </Rows>
      </Section>
      <Section title={t("members.work.reviews")}>
        <Rows state={ratiosState} empty={t("members.work.reviews_empty")} label={t("members.work.reviews")}>
          {reviews.map((v) => (
            <ListRow key={v.id} title={`${shortDate(v.reviewedAt)} · ${v.label}`}
              meta={[
                quoted(v.memberView),
                v.correctedRatio !== null ? t("members.work.corrected", { from: v.shownRatio.toFixed(1), to: v.correctedRatio.toFixed(1) }) : null,
              ].filter(Boolean).join(" · ")} />
          ))}
        </Rows>
      </Section>
    </>
  );
}

function doneMeta(w: WorkItem, type: string): string {
  const estimate = w.actualHours !== null
    ? tNow("members.work.estimate_actual", { estimate: hours(w.estimateHours), actual: hours(w.actualHours) })
    : tNow("members.work.estimate", { hours: hours(w.estimateHours) });
  return `${type} · ${estimate}${w.finishedAt ? ` · ${tNow("members.work.finished_on", { date: shortDate(w.finishedAt) })}` : ""}`;
}

/** 목록 자리: 불러오는 중 · 실패 · 빈 목록 · 행. */
function Rows({ state, empty, label, action, children }: { state: ReactNode; empty: string; label: string; action?: ReactNode; children: ReactNode[] }) {
  if (state === "loading") { return <div aria-busy="true" aria-label={label}><ListSkeleton rows={2} /></div>; }
  if (state) { return <>{state}</>; }
  if (children.length === 0) { return <EmptyState title={empty} action={action} />; }
  return <List aria-label={label}>{children}</List>;
}
