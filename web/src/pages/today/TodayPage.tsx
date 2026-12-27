import { useId, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router-dom";
import { ChevronDown, ChevronRight } from "lucide-react";
import { errorMessage } from "@/src/shared/api/client";
import { actOnSignal, getToday, laterArchived, todayKeys, type Signal, type SignalAction, type TodayView } from "@/src/shared/api/signals";
import { getWeek, weekKeys, weekShown, type WeekView } from "@/src/shared/api/week";
import { Button, EmptyState, ErrorState, ListSkeleton, TodayColumns, useToast } from "@forgen-team/ui";
import { useDeleteMember } from "@/src/pages/members/useDeleteMember";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { DemoHint } from "@/src/shared/ui/DemoHint";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";
import { FirstUseNote } from "./FirstUseNote";
import { ReadBox } from "./ReadBox";
import { TodoBox } from "./TodoBox";
import { WeekCare } from "./WeekCare";
import { WeekHeat } from "./WeekHeat";
import { WeekSide } from "./WeekSide";
import { WeekTeam } from "./WeekTeam";
import { weekHeadDate } from "./weekText";

const DONE_TEXT: Record<Exclude<SignalAction, "reopen">, MessageKey> = {
  dismiss: "today.done.dismiss",
  snooze: "today.done.snooze",
  ack: "today.done.ack",
};

type Archived = TodayView["archived"][number];

/**
 * 이번 주(홈, v5 ⑦): 날짜 줄 → (팀원을 골랐으면) 그 사람 기준 띠 → 챙길 사람 | 오늘 1:1 · 약속 따라가기 · 내가 할 것 · 확인할 것
 * → 팀 한눈에 → 지난 4주 열지도 → 접힌 '더 보기'(옛 오늘 화면의 처리할 것 · 읽을 것).
 * 팀원 기준 보기는 주소 ?focus=<팀원 id>(뒤로 가기로 풀린다). 페이지 동작(기록 · 설정)은 pageActionsFor 가 정한다.
 */
export function TodayPage() {
  const t = useT();
  const week = useQuery({ queryKey: weekKeys.all, queryFn: getWeek });
  return (
    <Page title={t("app.nav.today")} kind={SECTION_KIND}>
      <FirstUseNote />
      {week.isPending ? (
        <div aria-busy="true" aria-label={t("app.nav.today")}><ListSkeleton rows={6} /></div>
      ) : week.isError ? (
        <ErrorState title={t("today.week.load_failed")} description={errorMessage(week.error)} onRetry={() => void week.refetch()} />
      ) : <WeekBody v={week.data} />}
      <MoreBox />
    </Page>
  );
}

function WeekBody({ v }: { v: WeekView }) {
  const t = useT();
  const [params, setParams] = useSearchParams();
  const focusRow = v.team.find((r) => r.memberId === params.get("focus")) ?? null;
  const focus = focusRow?.memberId ?? null;
  const setFocus = (id: string | null) => {
    const next = new URLSearchParams(params);
    if (id) { next.set("focus", id); } else { next.delete("focus"); }
    setParams(next);
  };
  if (v.team.length === 0) {
    return (
      <EmptyState title={t("today.empty")} description={<DemoHint />}
        action={<Button asChild variant="secondary"><Link to="/members?new=1">{t("app.action.member_add")}</Link></Button>} />
    );
  }
  // 상단 탭 배지(weekTodoCount)와 같은 목록 — 보이는 줄과 배지 수가 늘 같다.
  const shown = weekShown(v, focus);
  const oo = v.oneOnOnes.filter((o) => !o.held).length;
  return (
    <>
      <p className="text-sm text-fg-secondary">
        {t("today.week.sub", { date: weekHeadDate(v.today), oo: t("today.week.sub_oo", { count: oo }), late: t("today.week.sub_late", { count: v.overdue }) })}
      </p>
      {focusRow ? (
        <div className="flex flex-wrap items-center gap-3 border border-line bg-canvas-subtle px-4 py-2 text-sm" role="status">
          <span className="text-fg-secondary">{t("today.week.focus")}</span>
          <span className="font-semibold text-fg">{focusRow.memberName}</span>
          <Link to={`/members/${encodeURIComponent(focusRow.memberId)}`} className="text-fg-secondary underline">{t("today.week.focus_open")}</Link>
          <Button size="sm" variant="ghost" className="ml-auto" onClick={() => setFocus(null)}>{t("today.week.focus_all")}</Button>
        </div>
      ) : null}
      <div className="grid gap-6 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <WeekCare items={shown.care} today={v.today} team={focusRow ? [focusRow] : v.team} />
        <WeekSide oneOnOnes={shown.oneOnOnes} tracked={shown.tracked} mine={shown.mine} confirm={shown.confirm} />
      </div>
      <WeekTeam rows={v.team} focus={focus} onFocus={setFocus} />
      <WeekHeat heat={focus ? { ...v.heat, rows: v.heat.rows.filter((r) => r.memberId === focus) } : v.heat} today={v.today} />
    </>
  );
}

/** 접힌 '더 보기': 옛 오늘 화면의 처리할 것(신호·기록 안 한 면담·결과 기다리는 연습·상태 체크) · 읽을 것(다가오는 면담·적중률·돌아보기·함께 일하지 않게 된 팀원). */
function MoreBox() {
  const t = useT();
  const id = useId();
  const [open, setOpen] = useState(false);
  return (
    <div className="flex flex-col gap-4 border-t border-line pt-4">
      <button type="button" className="inline-flex min-h-touch w-fit items-center gap-1 text-sm font-semibold text-fg-secondary hover:text-fg"
        aria-expanded={open} aria-controls={id} onClick={() => setOpen((o) => !o)}>
        {open ? <ChevronDown className="h-4 w-4" aria-hidden="true" /> : <ChevronRight className="h-4 w-4" aria-hidden="true" />}
        {open ? t("today.more.hide") : t("today.more.show")}
      </button>
      <div id={id} hidden={!open}>{open ? <MoreBody /> : null}</div>
    </div>
  );
}

function MoreBody() {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const today = useQuery({ queryKey: todayKeys.today(null), queryFn: () => getToday(null) });
  const refresh = () => Promise.all([queryClient.invalidateQueries({ queryKey: todayKeys.all }), queryClient.invalidateQueries({ queryKey: weekKeys.all })]);
  const failed = (error: unknown) => toast.show(errorMessage(error), { tone: "danger" });

  const act = useMutation({
    mutationFn: ({ signal, action }: { signal: Signal; action: SignalAction }) => actOnSignal(signal.id, action),
    onSuccess: async (_s, { signal, action }) => {
      await refresh();
      if (action !== "reopen") {
        toast.undo(t(DONE_TEXT[action], { name: signal.memberName }), () => act.mutate({ signal, action: "reopen" }));
      }
    },
    onError: failed,
  });
  const later = useMutation({
    mutationFn: (a: Archived) => laterArchived(a.memberId),
    onSuccess: async () => { await refresh(); toast.show(t("today.later_done")); },
    onError: failed,
  });
  // 삭제는 팀원 화면·목록과 같은 흐름(일반 확인 + 되돌리기 토스트)
  const del = useDeleteMember();

  if (today.isPending) { return <div aria-busy="true" aria-label={t("today.screen")}><ListSkeleton rows={4} /></div>; }
  if (today.isError) {
    return <ErrorState title={t("today.load_failed")} description={errorMessage(today.error)} onRetry={() => void today.refetch()} />;
  }
  return (
    <TodayColumns todo={<TodoBox view={today.data} onSignal={(signal, action) => act.mutate({ signal, action })} />}
      read={<ReadBox view={today.data} onLater={(a) => later.mutate(a)} onDelete={(a) => void del({ id: a.memberId, displayName: a.memberName })} />} />
  );
}
