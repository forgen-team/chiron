import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { daysAgo, shortDate } from "@/src/pages/members/labels";
import { SectionLink, useScreenParams } from "@/src/pages/members/screen";
import { getMemberState, getTimeline, listInterventions, stateKeys, type Intervention, type MemberState, type Timeline } from "@/src/shared/api/state";
import { Chip, EmptyState, List, ListRow, ListSkeleton, Section, Skeleton } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { useT } from "@/src/shared/i18n";
import { CheckHistory } from "./CheckHistory";
import { StateChart } from "./StateChart";
import { INTERVENTION_KIND, STATE_AXES, STATE_AXIS_SHORT } from "./labels";

const WEEKS = ["4", "8", "12"] as const;

/**
 * 상태 탭(옛 상태 타임라인 화면 `/members/:id/state` 와 상태 요약을 옮김): 지금 · 흐름(4·8·12주 `?weeks=`) · 조치 · 체크 기록.
 * 상태 체크·조치 기록은 기록 시트(`?record=state|action`). 상태 후보 확인은 근거 후보 화면(`/review`)에서 한다.
 */
export function StateTab({ memberId }: { memberId: string }) {
  const t = useT();
  const { params, href } = useScreenParams();
  const weeks = Number(WEEKS.find((w) => w === params.get("weeks")) ?? 8);
  const state = useQuery({ queryKey: stateKeys.member(memberId), queryFn: () => getMemberState(memberId) });
  const timeline = useQuery({ queryKey: stateKeys.timeline(memberId, weeks), queryFn: () => getTimeline(memberId, weeks) });
  return (
    <>
      <Section title={t("state.now")} action={<SectionLink href={href({ record: "state" })}>{t("app.record.state")}</SectionLink>}>
        {state.isPending ? <div aria-busy="true" aria-label={t("common.loading")}><Skeleton lines={2} /></div> : null}
        {state.isError ? <LoadError compact what={t("state.what")} error={state.error} onRetry={() => void state.refetch()} retrying={state.isFetching} /> : null}
        {state.data ? <Now state={state.data} /> : null}
      </Section>
      <Section title={t("state.flow")} description={timeline.data?.notice}>
        <div className="flex flex-col gap-3">
          <WeekChips weeks={weeks} />
          <Flow timeline={timeline.data} error={timeline.error} retry={() => void timeline.refetch()} />
        </div>
      </Section>
      <Section title={t("state.actions")} action={<SectionLink href={href({ record: "action" })}>{t("app.record.action_submit")}</SectionLink>}>
        <Interventions memberId={memberId} />
      </Section>
      <Section title={t("state.history")}>
        {state.isPending ? <div aria-busy="true" aria-label={t("state.history")}><ListSkeleton rows={3} /></div> : null}
        {state.data ? <CheckHistory memberId={memberId} checks={state.data.checks} /> : null}
      </Section>
    </>
  );
}

/** 4값 kv + "M/D 체크 · n일 전"(가장 최근 확정 체크). */
function Now({ state }: { state: MemberState }) {
  const t = useT();
  const byKey = new Map(state.axes.map((a) => [a.key, a]));
  const latest = state.axes.map((a) => a.current?.observedAt).filter((d): d is string => Boolean(d)).sort().at(-1);
  return (
    <div className="flex flex-col gap-2">
      <dl aria-label={t("state.now_label")} className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        {STATE_AXES.map((key) => {
          const c = byKey.get(key)?.current;
          return (
            <div key={key} className="flex flex-col gap-1">
              <dt className="text-xs text-fg-secondary">{STATE_AXIS_SHORT[key]}</dt>
              <dd className="text-base font-semibold text-fg">{c ? c.level ?? t("state.unknown") : "—"}{c?.stale ? <span className="ml-1 text-xs font-normal text-warning">{t("state.stale")}</span> : null}</dd>
            </div>
          );
        })}
      </dl>
      <p className="text-sm text-fg-secondary">{latest ? t("state.latest", { day: shortDate(latest), ago: daysAgo(latest) }) : t("state.no_checks")}</p>
    </div>
  );
}

function WeekChips({ weeks }: { weeks: number }) {
  const t = useT();
  const { go } = useScreenParams();
  return (
    <div role="group" aria-label={t("state.period")} className="flex flex-wrap gap-2">
      {WEEKS.map((w) => <Chip key={w} selected={weeks === Number(w)} onSelectedChange={() => go({ weeks: w }, true)}>{t("state.weeks", { n: w })}</Chip>)}
    </div>
  );
}

function Flow({ timeline, error, retry }: { timeline: Timeline | undefined; error: unknown; retry: () => void }) {
  const t = useT();
  if (error) { return <LoadError compact what={t("state.flow_what")} error={error} onRetry={retry} />; }
  if (!timeline) { return <div aria-busy="true" aria-label={t("state.flow")}><Skeleton lines={4} className="h-72" /></div>; }
  return (
    <>
      <StateChart timeline={timeline} axes={[...STATE_AXES]} showActions showEvents />
      {timeline.turns.length > 0 ? (
        <List aria-label={t("state.turns")}>
          {timeline.turns.map((turn) => (
            <ListRow key={turn.axis + turn.at + turn.kind} title={`${shortDate(turn.at)} ${turn.text}`} metaLines={2}
              meta={turn.linked.length > 0 ? t("state.around", { items: turn.linked.map((e) => `${shortDate(e.from)} ${e.text}`).join(" · ") }) : undefined} />
          ))}
        </List>
      ) : null}
    </>
  );
}

function interventionMeta(iv: Intervention, t: ReturnType<typeof useT>): string {
  return `${INTERVENTION_KIND[iv.kind]} · ${shortDate(iv.startedOn)}~${iv.endedOn ? `${shortDate(iv.endedOn)} · ${t("state.ended")}` : ""}`;
}

/** 조치 목록 — 이 팀원 것만. */
function Interventions({ memberId }: { memberId: string }) {
  const t = useT();
  const list = useQuery({ queryKey: stateKeys.interventions(memberId), queryFn: () => listInterventions(memberId) });
  let body: ReactNode;
  if (list.isPending) {
    body = <div aria-busy="true" aria-label={t("state.actions")}><ListSkeleton rows={2} /></div>;
  } else if (list.isError) {
    body = <LoadError compact what={t("state.actions_what")} error={list.error} onRetry={() => void list.refetch()} retrying={list.isFetching} />;
  } else if (list.data.length === 0) {
    body = <EmptyState title={t("state.actions_empty")} />;
  } else {
    body = (
      <List aria-label={t("state.actions_list")}>
        {list.data.map((iv) => (
          <ListRow key={iv.id} href={`/members/${encodeURIComponent(memberId)}/actions/${encodeURIComponent(iv.id)}`}
            title={iv.summary} meta={interventionMeta(iv, t)} />
        ))}
      </List>
    );
  }
  return body;
}
