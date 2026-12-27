import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { slashDay, kstSlashDay } from "@/src/pages/today/todayFormat";
import { getReflect, reflectKeys, type ReflectHypothesis, type ReflectMeeting, type ReflectPolarity, type ReflectView } from "@/src/shared/api/reflect";
import { Button, EmptyState, List, ListRow, ListSkeleton, Section } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";

const enc = encodeURIComponent;

/** 줄 끝 "무엇을 하면 되는지" 버튼의 행선지(재설계 밖 화면 /reflect — 각 줄은 한 사람의 사실 하나). */
export const reflectTo = {
  prepare: (memberId: string) => `/members/${enc(memberId)}/meetings/next`,
  evidence: (memberId: string, axisKey: string) => `/reflect?record=evidence&member=${enc(memberId)}&axis=${enc(axisKey)}`,
  hypothesis: (memberId: string, axisKey: string) => `/members/${enc(memberId)}?tab=know&axis=${enc(axisKey)}`,
  record: (memberId: string, meetingId: string) => `/members/${enc(memberId)}/meetings/${enc(meetingId)}?step=run`,
};

/**
 * 내 관리 돌아보기(/reflect): 팀장 자신을 위한 화면 — 면담을 오래 못 한 사람 · 근거가 한쪽으로 치우친 성향(+ 판단 보류) ·
 * 다시 볼 가설 · 기록 안 한 면담. 팀원끼리 견주지 않고 순위·점수가 없다. 순서는 서버의 사실 순서(오래된 순·이름순).
 */
export function ReflectPage() {
  const t = useT();
  const q = useQuery({ queryKey: reflectKeys.view, queryFn: getReflect });
  return (
    <Page title={t("app.title.reflect")} kind="read">
      {q.isPending ? <div aria-busy="true" aria-label={t("app.title.reflect")}><ListSkeleton rows={6} /></div> : null}
      {q.isError ? <LoadError what={t("reflect.what")} error={q.error} onRetry={() => void q.refetch()} /> : null}
      {q.data ? <ReflectBody view={q.data} /> : null}
    </Page>
  );
}

function ReflectBody({ view }: { view: ReflectView }) {
  const t = useT();
  const { meetings, polarity, polarityHeld, hypotheses, unrecorded, criteria } = view;
  const nothing = meetings.length + polarity.length + polarityHeld.length + hypotheses.length + unrecorded.length === 0;
  if (nothing) { return <EmptyState title={t("reflect.empty")} />; }
  return (
    <>
      <Group title={t("reflect.meetings")} count={meetings.length} description={t("reflect.meetings_help")}>
        {meetings.map((m) => <MeetingRow key={m.memberId} m={m} />)}
      </Group>
      <Group title={t("reflect.polarity")} count={polarity.length} description={t("reflect.polarity_help", { count: criteria.polarityMinEvidence })}>
        {polarity.map((p) => <PolarityRow key={`${p.memberId}:${p.axisKey}`} p={p} />)}
      </Group>
      <Group title={t("reflect.hypotheses")} count={hypotheses.length} description={t("reflect.hypotheses_help", { count: criteria.hypothesisDays })}
        action={<Button asChild variant="ghost" size="sm"><RouterLink href="/settings/criteria">{t("reflect.change_criteria")}</RouterLink></Button>}>
        {hypotheses.map((h) => <HypothesisRow key={h.hypothesisId} h={h} />)}
      </Group>
      <Group title={t("reflect.unrecorded")} count={unrecorded.length}>
        {unrecorded.map((p) => (
          <ListRow key={p.meetingId} href={reflectTo.record(p.memberId, p.meetingId)} title={t("reflect.unrecorded_row", { name: p.memberName, day: p.scheduledAt ? slashDay(p.scheduledAt) : kstSlashDay(p.createdAt) })}
            trailing={<Go to={reflectTo.record(p.memberId, p.meetingId)} label={t("reflect.record")} who={p.memberName} />} />
        ))}
      </Group>
      <Group title={t("reflect.held")} count={polarityHeld.length} description={t("reflect.held_help", { count: criteria.polarityMinEvidence })}>
        {polarityHeld.map((p) => <PolarityRow key={`${p.memberId}:${p.axisKey}`} p={p} held />)}
      </Group>
    </>
  );
}

/** 줄이 있는 묶음만 그린다. 제목 옆 개수는 줄 수. */
function Group({ title, count, description, action, children }: { title: string; count: number; description?: string; action?: ReactNode; children: ReactNode }) {
  if (count === 0) { return null; }
  return (
    <Section title={`${title} ${count}`} description={description} action={action}>
      <List aria-label={title}>{children}</List>
    </Section>
  );
}

/** 행 끝 글자 버튼(링크). 이름은 "동작 + 대상". */
function Go({ to, label, who }: { to: string; label: string; who: string }) {
  const t = useT();
  return <Button asChild variant="secondary" size="sm"><RouterLink href={to} aria-label={t("reflect.go", { who, label })}>{label}</RouterLink></Button>;
}

function MeetingRow({ m }: { m: ReflectMeeting }) {
  const t = useT();
  const fact = m.lastMeetingAt ? t("reflect.last_meeting", { day: slashDay(m.since), count: m.days }) : t("reflect.no_meeting", { count: m.days });
  return (
    <ListRow href={`/members/${enc(m.memberId)}`} title={m.memberName} meta={`${fact} · ${t("reflect.cadence", { count: m.cadenceDays, factor: m.factor })}`}
      trailing={<Go to={reflectTo.prepare(m.memberId)} label={t("reflect.prep")} who={m.memberName} />} />
  );
}

function PolarityRow({ p, held = false }: { p: ReflectPolarity; held?: boolean }) {
  const t = useT();
  const side = p.caution === 0 ? t("reflect.strength_only", { count: p.strength }) : t("reflect.caution_only", { count: p.caution });
  return (
    <ListRow href={reflectTo.hypothesis(p.memberId, p.axisKey)} title={`${p.memberName} · ${p.axisLabel}`} meta={held ? `${side} · ${t("reflect.held")}` : side}
      trailing={<Go to={reflectTo.evidence(p.memberId, p.axisKey)} label={t("reflect.record_evidence")} who={`${p.memberName} ${p.axisLabel}`} />} />
  );
}

function HypothesisRow({ h }: { h: ReflectHypothesis }) {
  const t = useT();
  const age = h.lastSupportAt ? t("reflect.last_support", { day: slashDay(h.lastSupportAt), count: h.days }) : t("reflect.no_support", { count: h.days });
  return (
    <ListRow href={reflectTo.hypothesis(h.memberId, h.axisKey)} title={`${h.memberName} · ${h.axisLabel}`} meta={`${h.statement} · ${age}`} metaLines={2}
      trailing={<Go to={reflectTo.hypothesis(h.memberId, h.axisKey)} label={t("reflect.revisit")} who={`${h.memberName} ${h.axisLabel}`} />} />
  );
}
