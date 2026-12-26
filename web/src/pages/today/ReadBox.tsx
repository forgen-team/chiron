import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { percent } from "@/src/pages/practice/labels";
import { getReflect, reflectCount, reflectKeys, type ReflectView } from "@/src/shared/api/reflect";
import { getAccuracy, rehearsalKeys } from "@/src/shared/api/rehearsals";
import { splitPlanned, type TodayView } from "@/src/shared/api/signals";
import { t, useT, type MessageKey } from "@/src/shared/i18n";
import { kstTime } from "@/src/shared/lib/format";
import { ErrorState, ListRow, Skeleton, TodaySection } from "@forgen-team/ui";
import { Bundle } from "./Bundle";
import { kstSlashDay, slashDayWeek } from "./todayFormat";
import { RowMenu } from "@/src/shared/ui/RowMenu";

const enc = encodeURIComponent;

interface ReadBoxProps {
  view: TodayView;
  onLater: (member: TodayView["archived"][number]) => void;
  onDelete: (member: TodayView["archived"][number]) => void;
}

/** 읽을 것 상자: 다가오는 면담 · 연습 적중률 · 내 관리 돌아보기 · 함께 일하지 않게 된 팀원(맨 아래). */
export function ReadBox({ view, onLater, onDelete }: ReadBoxProps) {
  const t = useT();
  const { upcoming } = splitPlanned(view.planned);
  const bundles: ReactNode[] = [];
  if (upcoming.length > 0) {
    bundles.push(
      <Bundle key="up" name={t("today.upcoming")} count={upcoming.length} more={{ label: t("today.see_all"), to: "/members" }}
        rows={upcoming.map((p) => (
          <ListRow key={p.meetingId} href={`/members/${enc(p.memberId)}/meetings/${enc(p.meetingId)}?step=prep`}
            title={`${p.memberName} · ${p.scheduledAt ? slashDayWeek(p.scheduledAt) : ""}`}
            meta={p.calendarStart ? t("today.calendar_meta", { time: kstTime(p.calendarStart) }) : undefined} />
        ))} />,
    );
  }
  bundles.push(<AccuracyBundle key="acc" />);
  bundles.push(<ReflectBundle key="reflect" />);
  if (view.archived.length > 0) {
    bundles.push(
      <Bundle key="arch" name={t("today.archived")} count={view.archived.length} more={{ label: t("today.see_all"), to: "/members?show=archived" }}
        rows={view.archived.map((a) => (
          <ListRow key={a.memberId} href={`/members/${enc(a.memberId)}`} title={a.memberName} meta={t("today.archived_since", { day: kstSlashDay(a.archivedAt) })}
            trailing={<RowMenu label={t("today.member_more", { name: a.memberName })} items={[
              { key: "later", label: t("today.ask_later"), leaves: true, onSelect: () => onLater(a) },
              { key: "delete", label: t("app.action.member_delete"), danger: true, leaves: true, onSelect: () => onDelete(a) },
            ]} />} />
        ))} />,
    );
  }
  return <TodaySection title={t("today.read")}>{bundles}</TodaySection>;
}

/** 연습 적중률 한 행(→ /accuracy). 실패는 이 묶음 자리에서만 보인다. */
function AccuracyBundle() {
  const t = useT();
  const name = t("today.accuracy");
  const accuracy = useQuery({ queryKey: rehearsalKeys.accuracy, queryFn: getAccuracy });
  const more = { label: t("today.details"), to: "/accuracy", always: true };
  if (accuracy.isPending) {
    return <Bundle name={name} more={more} rows={[<li key="s" aria-busy="true" aria-label={name} className="px-4 py-2"><Skeleton lines={2} /></li>]} />;
  }
  if (accuracy.isError) {
    return (
      <Bundle name={name} more={more}
        rows={[<li key="e"><ErrorState compact title={t("today.accuracy_failed")} onRetry={() => void accuracy.refetch()} /></li>]} />
    );
  }
  const r = accuracy.data.overall;
  const meta = r.n > 0 ? t("today.accuracy_meta", { my: percent(r.myHit), top: percent(r.agentTop), coverage: percent(r.coverage) }) : undefined;
  return <Bundle name={name} more={more} rows={[<ListRow key="r" href="/accuracy" title={t("today.accuracy_title", { count: r.n })} meta={meta} />]} />;
}

const REFLECT_PARTS: [keyof Pick<ReflectView, "meetings" | "polarity" | "hypotheses" | "unrecorded">, MessageKey][] = [
  ["meetings", "today.reflect.meetings"], ["polarity", "today.reflect.polarity"], ["hypotheses", "today.reflect.hypotheses"], ["unrecorded", "today.reflect.unrecorded"],
];

/** "오래 못 한 면담 2 · 다시 볼 가설 1" — 0 인 것은 뺀다. 지금 언어로(그리는 ReflectBundle 이 useT 를 쓴다). */
export function reflectSummary(v: ReflectView): string {
  return REFLECT_PARTS.filter(([k]) => v[k].length > 0).map(([k, key]) => `${t(key)} ${v[k].length}`).join(" · ");
}

/** 내 관리 돌아보기 요약 한 줄(머리 "내 관리 돌아보기 · n가지", "자세히" → /reflect). 실패는 이 묶음 자리에서만 보인다. */
function ReflectBundle() {
  const t = useT();
  const reflect = useQuery({ queryKey: reflectKeys.view, queryFn: getReflect });
  const name = t("today.reflect");
  const more = { label: t("today.details"), to: "/reflect", always: true };
  if (reflect.isPending) {
    return <Bundle name={name} more={more} rows={[<li key="s" aria-busy="true" aria-label={name} className="px-4 py-2"><Skeleton lines={1} /></li>]} />;
  }
  if (reflect.isError) {
    return (
      <Bundle name={name} more={more}
        rows={[<li key="e"><ErrorState compact title={t("today.reflect_failed")} onRetry={() => void reflect.refetch()} /></li>]} />
    );
  }
  const n = reflectCount(reflect.data);
  return (
    <Bundle name={name} label={t("today.reflect_count", { count: n })} more={more}
      rows={[<ListRow key="r" href="/reflect" title={n > 0 ? reflectSummary(reflect.data) : t("today.reflect_none")} />]} />
  );
}
