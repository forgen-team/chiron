import { useQuery } from "@tanstack/react-query";
import { EmptyState, ErrorState, List, ListRow, ListSkeleton, Section, type BadgeTone } from "@forgen-team/ui";
import { errorMessage } from "@/src/shared/api/client";
import { getWeek, weekKeys, type WeekOneOnOne, type WeekTeamRow, type WeekView } from "@/src/shared/api/week";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { portraitMeta, usePortraitSummaries } from "../members/Portrait";
import { ooCounts, slashDayWeek } from "../today/todayFormat";

const enc = encodeURIComponent;
const STEP_NAME: MessageKey[] = ["today.team.flow.prep", "today.team.flow.run", "today.team.flow.follow", "today.team.flow.evidence"];

/** 두 날(YYYY-MM-DD) 사이 날 수(b − a). */
function daysFrom(a: string, b: string): number {
  const at = (d: string) => Date.UTC(Number(d.slice(0, 4)), Number(d.slice(5, 7)) - 1, Number(d.slice(8, 10)));
  return Math.round((at(b.slice(0, 10)) - at(a.slice(0, 10))) / 86_400_000);
}

export interface OosGroups {
  /** 다음 1:1 이 오늘 뒤 6일 안(또는 날짜가 지났는데 기록 안 함) — 가까운 날·시각 순 */
  week: WeekTeamRow[];
  /** 그 뒤이거나 날짜를 안 정한 사람 — 날짜 있는 사람이 먼저, 없으면 이름순 */
  later: WeekTeamRow[];
  /** 마친 1:1 이 있는 사람 — 최근 것이 먼저 */
  past: WeekTeamRow[];
}

/**
 * 이번 주 팀 줄(GET /v1/week)을 1:1 화면의 묶음으로 나눈다. 오늘 1:1 은 서버 oneOnOnes 가 따로 준다(그 사람은 여기서 뺀다).
 */
export function groupOos(v: Pick<WeekView, "today" | "team" | "oneOnOnes">): OosGroups {
  const todayIds = new Set(v.oneOnOnes.filter((o) => !o.held).map((o) => o.memberId));
  // 날짜 있는 사람 먼저(날 → 시각, 시각 없는 줄은 그 날 끝), 같으면 이름순 — 문자 비교(로캘 정렬은 "~" 를 숫자 앞에 둔다)
  const cmp = (a: string | null | undefined, b: string | null | undefined) => (a === b ? 0 : !a ? 1 : !b ? -1 : a < b ? -1 : 1);
  const byDay = (a: WeekTeamRow, b: WeekTeamRow) => cmp(a.nextMeetingAt, b.nextMeetingAt) || cmp(a.nextMeetingTime, b.nextMeetingTime) || a.memberName.localeCompare(b.memberName);
  const week: WeekTeamRow[] = [];
  const later: WeekTeamRow[] = [];
  for (const r of v.team) {
    if (todayIds.has(r.memberId)) { continue; }
    if (r.nextMeetingAt && daysFrom(v.today, r.nextMeetingAt) <= 6) { week.push(r); } else { later.push(r); }
  }
  week.sort(byDay);
  later.sort(byDay);
  const past = v.team.filter((r) => r.lastMeetingAt).sort((a, b) => (b.lastMeetingAt ?? "").localeCompare(a.lastMeetingAt ?? "") || a.memberName.localeCompare(b.memberName));
  return { week, later, past };
}

/**
 * 1:1 구역(v5, IMPL-PLAN "다가오는 1:1 목록 — 지금 있는 준비·면담 API 로"): 이번 주 API 하나로 그린다.
 * 왼쪽 = 오늘 1:1(시각·준비한 것) → 이번 주 1:1(날짜·준비 상태) → 그 뒤·날짜 안 정함(주기 넘김 표시),
 * 오른쪽 = 지난 1:1(마지막 1:1 이 진행·후속·근거 어디까지 왔는지). 줄을 누르면 그 사람 1:1 탭의 그 면담으로 간다.
 * 점수·순위 없음 — 날짜 순, 같은 날은 시각·이름 순.
 */
export function OosPage() {
  const t = useT();
  const week = useQuery({ queryKey: weekKeys.all, queryFn: getWeek });
  return (
    <Page title={t("app.nav.oos")} kind={SECTION_KIND}>
      {week.isPending ? (
        <div aria-busy="true" aria-label={t("app.nav.oos")}><ListSkeleton rows={6} /></div>
      ) : week.isError ? (
        <ErrorState title={t("today.week.load_failed")} description={errorMessage(week.error)} onRetry={() => void week.refetch()} />
      ) : <OosBody v={week.data} />}
    </Page>
  );
}

function OosBody({ v }: { v: WeekView }) {
  const t = useT();
  if (v.team.length === 0) { return <EmptyState title={t("app.oos.empty")} description={t("app.oos.empty_hint")} />; }
  const g = groupOos(v);
  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <div className="flex min-w-0 flex-col gap-6">
        <TodaySection items={v.oneOnOnes} />
        <Section title={t("app.oos.week")}>
          {g.week.length === 0 ? <p className="text-sm text-fg-secondary">{t("app.oos.week_empty")}</p> : (
            <List aria-label={t("app.oos.week")}>{g.week.map((r) => <UpcomingRow key={r.memberId} row={r} today={v.today} />)}</List>
          )}
        </Section>
        {g.later.length > 0 ? (
          <Section title={t("app.oos.later")}>
            <List aria-label={t("app.oos.later")}>{g.later.map((r) => <UpcomingRow key={r.memberId} row={r} today={v.today} />)}</List>
          </Section>
        ) : null}
      </div>
      <Section title={t("app.oos.past")} description={t("app.oos.past_hint")}>
        {g.past.length === 0 ? <p className="text-sm text-fg-secondary">{t("app.oos.past_empty")}</p> : (
          <List aria-label={t("app.oos.past")}>{g.past.map((r) => <PastRow key={r.memberId} row={r} />)}</List>
        )}
      </Section>
    </div>
  );
}

function TodaySection({ items }: { items: WeekOneOnOne[] }) {
  const t = useT();
  const portraits = usePortraitSummaries();
  return (
    <Section title={t("app.oos.today")} description={t("today.oo.hint")}>
      {items.length === 0 ? <p className="text-sm text-fg-secondary">{t("app.oos.today_empty")}</p> : (
        <List aria-label={t("app.oos.today")}>
          {items.map((o) => {
            const ready = o.topics + o.learn > 0;
            return (
              <ListRow key={o.meetingId} href={`/members/${enc(o.memberId)}/meetings/${enc(o.meetingId)}?step=${o.held ? "run" : "prep"}`}
                title={`${o.time ?? t("today.oo.today")} · ${o.memberName}`}
                meta={portraitMeta(o.held ? t("today.oo.held") : ooCounts(t, { topics: o.topics, learn: o.learn, open: o.openPromises }), portraits.get(o.memberId))} metaLines="all"
                badge={o.held ? { label: t("app.oos.cycle_done"), tone: "neutral" } : prepBadge(t, ready)} />
            );
          })}
        </List>
      )}
    </Section>
  );
}

function prepBadge(t: ReturnType<typeof useT>, ready: boolean): { label: string; tone: BadgeTone } {
  return ready ? { label: t("app.oos.prep_ready"), tone: "success" } : { label: t("app.oos.prep_none"), tone: "neutral" };
}

/** 다가오는 1:1 한 줄: 이름 / 날짜(시각) · n일 뒤 · 준비한 것 / 어떤 사람(칩 + 한 줄, 만나기 전에 보는 것) — 배지 준비됨·준비 전(날짜 없으면 주기 넘김만). */
function UpcomingRow({ row, today }: { row: WeekTeamRow; today: string }) {
  const t = useT();
  const portraits = usePortraitSummaries();
  const topics = row.nextTopics ?? 0;
  const learn = row.nextLearn ?? 0;
  const parts: string[] = [];
  if (row.nextMeetingAt) {
    const gap = daysFrom(today, row.nextMeetingAt);
    parts.push([slashDayWeek(row.nextMeetingAt), row.nextMeetingTime].filter(Boolean).join(" "));
    parts.push(gap < 0 ? t("app.oos.days_past", { count: -gap }) : t("app.oos.in_days", { count: gap }));
  } else {
    parts.push(t("app.oos.no_day"));
    parts.push(t("app.oos.last", { when: lastWhen(t, row) }));
  }
  if (row.nextMeetingId && topics + learn > 0) { parts.push(ooCounts(t, { topics, learn })); }
  const badge = row.late && !row.nextMeetingAt
    ? { label: t("app.oos.late"), tone: "warning" as const }
    : row.nextMeetingAt ? prepBadge(t, topics + learn > 0) : undefined;
  return (
    <ListRow href={`/members/${enc(row.memberId)}/meetings/next`} title={row.memberName}
      meta={portraitMeta(parts.join(" · "), portraits.get(row.memberId))} metaLines="all" badge={badge} />
  );
}

/** 지난 1:1 한 줄: 이름 / 날짜 · n일 전 — 배지 = 마지막 1:1 의 흐름(후속 차례·근거 늦음·다 끝남). 누르면 그 면담의 후속. */
function PastRow({ row }: { row: WeekTeamRow }) {
  const t = useT();
  const href = row.lastMeetingId
    ? `/members/${enc(row.memberId)}/meetings/${enc(row.lastMeetingId)}?step=follow`
    : `/members/${enc(row.memberId)}?tab=talk`;
  const meta = [row.lastMeetingAt ? slashDayWeek(row.lastMeetingAt) : null, lastWhen(t, row)].filter(Boolean).join(" · ");
  return <ListRow href={href} title={row.memberName} meta={meta} badge={cycleBadge(t, row)} />;
}

function lastWhen(t: ReturnType<typeof useT>, row: WeekTeamRow): string {
  if (row.daysSince === null) { return t("today.team.never"); }
  if (row.daysSince === 0) { return t("today.team.today"); }
  return t("today.team.days_ago", { count: row.daysSince });
}

/**
 * 마지막 1:1 의 흐름 배지: 늦은 칸이 있으면 그 단계 늦음, 아니면 지금 칸의 단계 차례, 다 끝났으면 다 끝남.
 * (다음 준비가 시작된 줄은 [준비 차례]가 아니라 끝난 것으로 본다 — 지난 1:1 묶음은 마친 1:1 만 말한다.)
 */
export function cycleBadge(t: (key: MessageKey, params?: Record<string, string | number>) => string, row: Pick<WeekTeamRow, "flow">): { label: string; tone: BadgeTone } {
  const steps = row.flow.slice(1);
  const lateAt = steps.indexOf("late");
  if (lateAt >= 0) { return { label: t("app.oos.cycle_late", { step: t(STEP_NAME[lateAt + 1]) }), tone: "warning" }; }
  const nowAt = steps.indexOf("now");
  if (nowAt >= 0) { return { label: t("app.oos.cycle_now", { step: t(STEP_NAME[nowAt + 1]) }), tone: "accent" }; }
  return { label: t("app.oos.cycle_done"), tone: "neutral" };
}
