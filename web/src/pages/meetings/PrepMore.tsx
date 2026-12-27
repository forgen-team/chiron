import { useQuery } from "@tanstack/react-query";
import { useLocation, useNavigate } from "react-router-dom";
import { withParam } from "@/src/app/pageActions";
import { ago } from "@/src/pages/prep/PrepContextLines";
import { ObservationRows, type PrepRow, type PrepRowActions } from "@/src/pages/prep/PrepItems";
import { PrepSchedule } from "@/src/pages/prep/PrepSchedule";
import { listMeetings, meetingKeys, type MeetingItem, type MeetingView } from "@/src/shared/api/meetings";
import { listRehearsals, rehearsalKeys, type RehearsalSummary } from "@/src/shared/api/rehearsals";
import type { PrepItem, PrepResult } from "@/src/shared/api/scenarios";
import { getMemberState, stateKeys } from "@/src/shared/api/state";
import type { AxisCard, Member } from "@/src/shared/api/team";
import type { TypeRatio } from "@/src/shared/api/work";
import { storedDay } from "@/src/shared/lib/format";
import { Button, List, ListRow, Section } from "@forgen-team/ui";
import { touchLink } from "@/src/shared/ui/links";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { useT } from "@/src/shared/i18n";
import type { ItemPatch } from "./meetingActions";

interface PrepMoreProps {
  member: Member;
  view: MeetingView;
  prep: PrepResult | null;
  axes: AxisCard[];
  /** 추정 확인할 것(개발 직군만) */
  ratios: TypeRatio[];
  /** 준비 중인 면담이면 줄 바꾸기·빼기 */
  actions?: PrepRowActions;
  onItem: (item: MeetingItem, patch: ItemPatch) => void;
}

/**
 * 준비 맨 아래 접힌 "더 보기"(오너: 시안에 없는 기존 화면은 '더 보기'에): 면담 날짜 · 면담 전까지 볼 것 · 추정 확인할 것 ·
 * 지난 면담에서 남긴 것 · 상태 · 연습 · 피드백 초안(`?feedback=1` 시트 — 넣으면 함께 보는 메모 끝에 붙는다).
 */
export function PrepMore({ member, view, prep, axes, ratios, actions, onItem }: PrepMoreProps) {
  const t = useT();
  const label = (key: string) => axes.find((a) => a.key === key)?.label ?? key;
  const itemOf = (id: string) => view.items.find((it) => it.scenarioId === id);
  // 준비 중인 면담은 준비의 관찰 과제를, 마친 면담은 그때 쓴 것(meeting_items)을 보인다.
  const observations: PrepRow[] = prep?.prep
    ? prep.prep.observations.map((it: PrepItem) => ({ ...it, outcome: itemOf(it.scenarioId)?.outcome ?? null, answerNote: itemOf(it.scenarioId)?.answerNote ?? null }))
    : view.items.filter((it) => it.kind === "D_observe")
      .map((it) => ({ scenarioId: it.scenarioId, kind: it.kind, text: it.text, axisLabel: label(it.axisKey), reason: it.reason, outcome: it.outcome }));
  const onCheck = (row: PrepRow, seen: boolean) => {
    const item = itemOf(row.scenarioId);
    if (item) { onItem(item, { outcome: seen ? "observed" : "" }); }
  };
  return (
    <details className="border-t border-line pt-2 print:hidden">
      <summary className="min-h-touch cursor-pointer py-2 text-sm font-medium text-fg-secondary">{t("meetings.oo.more")}</summary>
      <div className="flex flex-col gap-6 pt-2">
        {prep?.prep ? <PrepSchedule key={prep.prep.scheduledAt ?? ""} memberId={member.id} scheduledAt={prep.prep.scheduledAt} calendar={prep.prep.calendar} /> : null}
        {observations.length > 0 ? (
          <Section title={t("meetings.observe")}>
            <ObservationRows rows={observations} actions={actions} onCheck={onCheck} />
          </Section>
        ) : null}
        {member.jobFamily === "dev" && ratios.length > 0 ? (
          <Section title={t("meetings.estimates")}>
            <List>{ratios.map((r) => <ListRow key={r.typeKey} title={t("meetings.estimate_now", { type: r.label, ratio: r.ratio })} meta={t("meetings.history", { count: r.count })} />)}</List>
          </Section>
        ) : null}
        <LastMeeting memberId={member.id} meetingId={view.meeting.id} />
        <StateLine memberId={member.id} prep={prep} />
        <Practice memberId={member.id} />
        <FeedbackAction />
      </div>
    </details>
  );
}

/** "피드백 초안"(`?feedback=1`, 시트) — 승인한 근거로 SBI 초안. */
function FeedbackAction() {
  const t = useT();
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  return <Button variant="secondary" size="sm" className="w-fit" onClick={() => navigate(withParam(pathname, search, "feedback", "1", ["pick"]))}>{t("meetings.feedback")}</Button>;
}

/** 지난 면담에서 남긴 것: 이 면담 전 마지막으로 마친 면담의 함께 보는 메모 첫 줄 → 그 면담의 진행(메모). */
function LastMeeting({ memberId, meetingId }: { memberId: string; meetingId: string }) {
  const t = useT();
  const list = useQuery({ queryKey: meetingKeys.list(memberId), queryFn: () => listMeetings(memberId) });
  const last = (list.data ?? [])
    .filter((x) => x.id !== meetingId && (x.status === "held" || x.status === "recorded") && x.heldAt)
    .sort((a, b) => (b.heldAt ?? "").localeCompare(a.heldAt ?? ""))[0];
  if (!list.data) { return null; }
  const firstLine = last?.rawNote?.split("\n").find((l) => l.trim())?.trim();
  return (
    <Section title={t("meetings.last")}>
      <List>
        {last ? (
          <ListRow title={firstLine || t("meetings.last_empty")} meta={`${storedDay(last.heldAt!)} · ${ago(last.heldAt!)}`}
            href={`/members/${encodeURIComponent(memberId)}/meetings/${encodeURIComponent(last.id)}?step=run`} />
        ) : <ListRow title={t("meetings.last_none")} />}
      </List>
    </Section>
  );
}

/** 상태: 마지막 확정 체크(AI 후보 아님) · 성향이 아닌 상태 4개의 지금 값 · 최근성을 넘었으면 "이번 면담 뒤 체크". */
function StateLine({ memberId, prep }: { memberId: string; prep: PrepResult | null }) {
  const t = useT();
  const state = useQuery({ queryKey: stateKeys.member(memberId), queryFn: () => getMemberState(memberId) });
  if (!state.data) { return null; }
  const checks = state.data.checks.filter((c) => !c.excludedAt);
  const lastAt = checks.map((c) => c.observedAt).sort().at(-1) ?? null;
  const values = state.data.axes.filter((a) => a.current).map((a) => `${a.label} ${a.current!.level ?? t("meetings.unknown")}`).join(" · ");
  const due = prep?.context.stateCheckDue ?? (lastAt === null || state.data.axes.some((a) => a.current?.stale));
  const intervention = prep?.context.openIntervention;
  const meta = [values, intervention ? t("meetings.after_action", { summary: intervention.summary, count: intervention.checksAfter }) : ""].filter(Boolean).join(" · ");
  return (
    <Section title={t("meetings.state")}>
      <List>
        <ListRow title={lastAt ? t("meetings.last_check", { ago: ago(lastAt) }) : t("meetings.no_state")} meta={meta || undefined}
          badge={due ? { label: t("meetings.check_after"), tone: "warning" } : undefined} />
      </List>
    </Section>
  );
}

function practiceStep(r: RehearsalSummary, t: ReturnType<typeof useT>): string {
  if (r.outcomeAt) { return t("meetings.practice.recorded"); }
  if (r.branchCount > 0) { return t("meetings.practice.waiting"); }
  return r.myPredictionAt ? t("meetings.practice.reactions") : t("meetings.practice.prediction");
}

/** 연습: 이 사람 연습(결과 기다림·진행 중 먼저) → 연습 화면, 섹션 동작 "새 연습". */
function Practice({ memberId }: { memberId: string }) {
  const t = useT();
  const list = useQuery({ queryKey: rehearsalKeys.list, queryFn: listRehearsals });
  const mine = (list.data?.rehearsals ?? []).filter((r) => r.memberId === memberId && !r.outcomeAt);
  const enc = encodeURIComponent(memberId);
  return (
    <Section title={t("app.title.practice")} action={<RouterLink href={`/members/${enc}?tab=talk&new=1`} className={touchLink}>{t("meetings.practice.new")}</RouterLink>}>
      <List>
        {mine.length > 0
          ? mine.map((r) => <ListRow key={r.id} title={r.situation} meta={practiceStep(r, t)} href={`/members/${enc}/practice/${encodeURIComponent(r.id)}`} />)
          : <ListRow title={t("meetings.practice.none")} />}
      </List>
    </Section>
  );
}
