import type { ReactNode } from "react";
import { Activity, NotebookPen, Pencil } from "lucide-react";
import { useLocation, useNavigate } from "react-router-dom";
import { openSignalCount, quietRows, splitPlanned, todoTotal, type QuietRow, type Signal, type SignalAction, type TodayView } from "@/src/shared/api/signals";
import { useT } from "@/src/shared/i18n";
import { IconButton, ListRow, TodaySection } from "@forgen-team/ui";
import { portraitMeta, usePortraitSummaries } from "../members/Portrait";
import { Bundle } from "./Bundle";
import { kstSlashDay, slashDay } from "./todayFormat";
import { RowMenu } from "@/src/shared/ui/RowMenu";

const enc = encodeURIComponent;
const memberPath = (id: string) => `/members/${enc(id)}`;
const icon = (Icon: typeof Pencil) => <Icon className="h-4 w-4" aria-hidden="true" />;

interface TodoBoxProps {
  view: TodayView;
  onSignal: (signal: Signal, action: SignalAction) => void;
}

/**
 * 처리할 것 상자(이번 주의 '더 보기' 안): ① 대화가 필요해 보여요 ② 기록 안 한 면담 ③ 결과 기다리는 연습 ④ 상태 체크가 오래됐어요.
 * 근거 후보는 이번 주의 '확인할 것'(WeekSide)으로 옮겼다.
 * 순서는 늘 팀원 이름순(서버) — 순위·점수 없음.
 */
export function TodoBox({ view, onSignal }: TodoBoxProps) {
  const t = useT();
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  // 근거 후보는 이번 주의 '확인할 것'으로 옮겼다 — 여기서는 세지 않는다(상단·셸 배지는 이번 주 화면 기준 weekTodoCount).
  const total = todoTotal(view) - view.candidates.length;
  const { unrecorded } = splitPlanned(view.planned);
  const go = (to: string) => () => navigate(to);
  /** 상태 체크 = 지금 주소에 기록 시트(상태 체크, 그 팀원)를 얹는다(push). */
  const stateCheck = (memberId: string) => () => {
    const p = new URLSearchParams(search);
    p.set("record", "state");
    p.set("member", memberId);
    navigate(`${pathname}?${p.toString()}`);
  };

  const bundles: ReactNode[] = [];
  const signalRows = signalRowsOf(view, onSignal, go);
  if (signalRows.length > 0) {
    bundles.push(<Bundle key="sig" name={t("today.signals")} count={openSignalCount(view)} more={{ label: t("today.see_all"), to: "/members" }} rows={signalRows} />);
  }
  if (unrecorded.length > 0) {
    bundles.push(
      <Bundle key="unrec" name={t("today.unrecorded")} count={unrecorded.length} more={{ label: t("today.see_all"), to: "/members" }}
        rows={unrecorded.map((p) => {
          const to = `${memberPath(p.memberId)}/meetings/${enc(p.meetingId)}?step=run`;
          return (
            <ListRow key={p.meetingId} href={to} title={t("today.unrecorded_row", { name: p.memberName, day: p.scheduledAt ? slashDay(p.scheduledAt) : kstSlashDay(p.createdAt) })}
              trailing={<IconButton size="sm" variant="ghost" aria-label={t("today.record_meeting", { name: p.memberName })} icon={icon(Pencil)} onClick={go(to)} />} />
          );
        })} />,
    );
  }
  if (view.waiting.length > 0) {
    bundles.push(
      <Bundle key="wait" name={t("today.waiting")} count={view.waiting.length} more={{ label: t("today.see_all"), to: "/accuracy" }}
        rows={view.waiting.map((w) => {
          const to = `${memberPath(w.memberId)}/practice/${enc(w.rehearsalId)}?step=5`;
          return (
            <ListRow key={w.rehearsalId} href={to} title={`${w.memberName} · ${w.situation}`} meta={t("today.waiting_meta", { day: kstSlashDay(w.createdAt) })}
              trailing={<IconButton size="sm" variant="ghost" aria-label={t("today.record_result", { name: w.memberName })} icon={icon(Pencil)} onClick={go(to)} />} />
          );
        })} />,
    );
  }
  const quiet = quietRows(view.quiet);
  if (quiet.length > 0) {
    bundles.push(
      <Bundle key="quiet" name={t("today.quiet")} count={quiet.length} more={{ label: t("today.see_all"), to: "/members" }}
        rows={quiet.map((row) => <QuietListRow key={row.kind === "member" ? row.line.memberId : "none"} row={row} onCheck={stateCheck} />)} />,
    );
  }

  return (
    <TodaySection title={t("today.todo")} count={total}>
      {bundles.length > 0 ? bundles : <TodaySection.Line>{t("today.nothing")}</TodaySection.Line>}
    </TodaySection>
  );
}

/** 상태 체크 한 줄: 한 사람(마지막 체크 n일 전 · 없음 + 상태 체크 버튼) 또는 아직 체크가 없는 팀원 묶음(이름 3명 + 외 n명, 팀원 목록으로). */
function QuietListRow({ row, onCheck }: { row: QuietRow; onCheck: (memberId: string) => () => void }) {
  const t = useT();
  if (row.kind === "none") {
    const names = row.lines.slice(0, 3).map((q) => q.memberName).join(", ");
    const rest = row.lines.length - 3;
    return (
      <ListRow href="/members" title={t("today.quiet_none_group", { count: row.lines.length })}
        meta={rest > 0 ? t("today.quiet_none_group_more", { names, count: rest }) : t("today.quiet_none_group_meta", { names })} />
    );
  }
  const q = row.line;
  return <QuietMemberRow q={q} onCheck={onCheck} />;
}

/** 한 사람 상태 체크 줄 — 칩 + 행동 문장 한 줄을 meta 로. */
function QuietMemberRow({ q, onCheck }: { q: Extract<QuietRow, { kind: "member" }>["line"]; onCheck: (memberId: string) => () => void }) {
  const t = useT();
  const portraits = usePortraitSummaries();
  return (
    <ListRow href={memberPath(q.memberId)} title={`${q.memberName} · ${q.days !== null ? t("today.quiet_days", { count: q.days }) : t("today.quiet_none")}`}
      meta={portraitMeta(null, portraits.get(q.memberId))} metaLines="all"
      trailing={<IconButton size="sm" variant="ghost" aria-label={t("today.state_check", { name: q.memberName })} icon={icon(Activity)} onClick={onCheck(q.memberId)} />} />
  );
}

/** ② 신호 행 + 팀원별로 접힌 신호("윤서 · 신호 n개 더" → 팀원 대화 탭). 접힌 행은 그 팀원의 마지막 신호 바로 뒤. */
function signalRowsOf(view: TodayView, onSignal: TodoBoxProps["onSignal"], go: (to: string) => () => void): ReactNode[] {
  const rows: ReactNode[] = [];
  const moreOf = new Map(view.more.map((m) => [m.memberId, m]));
  const placed = new Set<string>();
  view.signals.forEach((s, i) => {
    rows.push(<SignalRow key={s.id} signal={s} onSignal={onSignal} go={go} />);
    const last = view.signals[i + 1]?.memberId !== s.memberId;
    const more = moreOf.get(s.memberId);
    if (last && more && !placed.has(more.memberId)) {
      placed.add(more.memberId);
      rows.push(<MoreRow key={`more-${more.memberId}`} more={more} />);
    }
  });
  view.more.filter((m) => !placed.has(m.memberId)).forEach((m) => rows.push(<MoreRow key={`more-${m.memberId}`} more={m} />));
  return rows;
}

function MoreRow({ more }: { more: TodayView["more"][number] }) {
  const t = useT();
  return <ListRow href={`${memberPath(more.memberId)}`} title={t("today.more_signals", { name: more.memberName, count: more.hidden })} />;
}

/**
 * 신호 한 행(주의 점 — ListRow tone warning): "태오 · 규칙" + 근거 한 줄, 행 끝 "면담 준비" + ⋯[이번엔 넘기기 · 7일 뒤 다시 · 확인함 · 이 신호 규칙 끄기].
 * 넘기기·7일 뒤·확인함은 바로 실행하고 토스트에서 되돌린다(부모).
 */
function SignalRow({ signal, onSignal, go }: { signal: Signal; onSignal: TodoBoxProps["onSignal"]; go: (to: string) => () => void }) {
  const prep = `${memberPath(signal.memberId)}/meetings/next?signal=${enc(signal.rule)}`;
  const t = useT();
  const name = signal.memberName;
  const portraits = usePortraitSummaries();
  return (
    <ListRow tone="warning" href={`${memberPath(signal.memberId)}`} title={`${name} · ${signal.ruleLabel}`}
      meta={portraitMeta(signal.basis[0] ?? signal.title, portraits.get(signal.memberId))} metaLines="all"
      trailing={(
        <span className="flex items-center gap-1">
          <IconButton size="sm" variant="ghost" aria-label={t("today.prep", { name })} icon={icon(NotebookPen)} onClick={go(prep)} />
          <RowMenu label={t("today.signal_more", { name })} items={[
            { key: "dismiss", label: t("today.skip"), leaves: true, onSelect: () => onSignal(signal, "dismiss") },
            { key: "snooze", label: t("today.snooze"), leaves: true, onSelect: () => onSignal(signal, "snooze") },
            // 다룸·확인함은 그 표시가 있는 규칙에만(서버가 다른 규칙은 막는다).
            ...(signal.ackLabel ? [{ key: "ack", label: signal.ackLabel, leaves: true, onSelect: () => onSignal(signal, "ack") }] : []),
            { key: "rule", label: t("today.rule_off"), href: "/settings/criteria" },
          ]} />
        </span>
      )} />
  );
}
