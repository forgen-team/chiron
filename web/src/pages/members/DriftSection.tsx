import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { NotebookPen } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { driftKeys, getDrift, type Drift, type DriftChange } from "@/src/shared/api/drift";
import { actOnSignal, getToday, todayKeys, type Signal, type SignalAction } from "@/src/shared/api/signals";
import { IconButton, List, ListRow, Section, Skeleton, useToast } from "@forgen-team/ui";
import { t as tNow, useT, type MessageKey } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RowMenu, type RowMenuItem } from "@/src/shared/ui/RowMenu";
import { SaveError } from "@/src/shared/ui/SaveError";
import { WatchList, WhyLine } from "@/src/shared/ui/WhyLine";

/**
 * 요즘 변화(v5 사람 탭):
 * ① 평소(모은 과거 최대 8주)와 다른 것·22시 이후·주말 기준에 걸린 것만 문장 하나씩 — 밑에 '왜: <행동> N번 (날짜)'
 *    (누르면 근거 글). 근거 글이 1~2개뿐인 문장은 섹션 맨 아래 '더 지켜볼 것'에 접는다.
 *    같은 규칙의 열린 신호가 있으면 그 문장 줄에 신호 동작(면담 준비 · ⋯ 넘기기·7일 뒤·확인함·규칙 끄기)을 붙인다(한 줄로).
 * ② 문장이 없는 다른 열린 신호(상태·일정 등)는 위에 신호 행으로.
 * 다른 게 없으면 '평소와 같아요' 한 줄. 신호도 말할 것도 없으면(글 없음·비교할 과거가 짧음) 섹션을 그리지 않는다.
 */
export function DriftSection({ memberId, className }: { memberId: string; className?: string }) {
  const t = useT();
  const today = useQuery({ queryKey: todayKeys.today(memberId), queryFn: () => getToday(memberId) });
  const drift = useQuery({ queryKey: driftKeys.one(memberId), queryFn: () => getDrift(memberId) });
  const actions = useSignalActions(memberId);
  const signals = (today.data?.signals ?? []).filter((s) => s.memberId === memberId);
  if (drift.isSuccess && drift.data.state === "none" && signals.length === 0) { return null; }
  // 약한 문장(더 지켜볼 것)의 신호도 위 신호 행으로 따로 올리지 않는다 — 본문에 근거 부족한 판단을 두지 않는다.
  const changeRules = new Set((drift.data?.changes ?? []).map((c) => c.rule));
  const others = signals.filter((s) => !changeRules.has(s.rule));
  const signalOf = new Map(signals.map((s) => [s.rule, s]));
  const title = t("members.drift.title");
  return (
    <Section title={title} variant="card" aria-label={title} className={className}>
      <SaveError error={actions.error} />
      {others.length > 0 ? <SignalRows signals={others} actions={actions} /> : null}
      <Changes drift={drift} signalOf={signalOf} actions={actions} />
    </Section>
  );
}

const enc = encodeURIComponent;

const UNDO_TEXT: Record<Exclude<SignalAction, "reopen">, MessageKey> = {
  dismiss: "members.talk.undo_dismiss",
  snooze: "members.talk.undo_snooze",
  ack: "members.talk.undo_ack",
};

type SignalActions = ReturnType<typeof useSignalActions>;

/** 신호 동작: 바로 처리하고 토스트에서 되돌린다. 아이콘 "면담 준비" = 신호 목적을 들고 다음 면담. */
function useSignalActions(memberId: string) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const toast = useToast();
  const act = useMutation({
    mutationFn: (v: { id: string; action: SignalAction }) => actOnSignal(v.id, v.action),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: todayKeys.all }),
  });
  const run = (s: Signal, action: Exclude<SignalAction, "reopen">) => act.mutate({ id: s.id, action }, {
    onSuccess: () => toast.undo(action === "ack" && s.ackLabel ? tNow("members.talk.undo_ack_as", { label: s.ackLabel }) : tNow(UNDO_TEXT[action]), () => act.mutate({ id: s.id, action: "reopen" })),
  });
  return {
    error: act.error,
    prep: (s: Signal) => navigate(`/members/${enc(memberId)}/meetings/next?signal=${enc(s.rule)}`),
    items: (s: Signal): RowMenuItem[] => [
      { key: "dismiss", label: tNow("members.talk.dismiss"), leaves: true, onSelect: () => run(s, "dismiss") },
      { key: "snooze", label: tNow("members.talk.snooze"), leaves: true, onSelect: () => run(s, "snooze") },
      ...(s.ackLabel ? [{ key: "ack", label: s.ackLabel, leaves: true, onSelect: () => run(s, "ack") }] : []),
      { key: "rule", label: tNow("members.talk.rule_off"), href: "/settings/criteria" },
    ],
  };
}

function SignalTrailing({ signal: s, actions }: { signal: Signal; actions: SignalActions }) {
  const t = useT();
  return (
    <>
      <IconButton variant="ghost" aria-label={t("members.talk.signal_prep", { title: s.title })} icon={<NotebookPen className="h-4 w-4" aria-hidden="true" />}
        onClick={() => actions.prep(s)} />
      <RowMenu label={t("members.more_of", { name: s.title })} items={actions.items(s)} />
    </>
  );
}

/** 문장이 없는 신호 행. */
function SignalRows({ signals, actions }: { signals: Signal[]; actions: SignalActions }) {
  const t = useT();
  return (
    <List aria-label={t("members.talk.signals")}>
      {signals.map((s) => (
        <ListRow key={s.id} tone="warning" title={s.title} meta={[s.ruleLabel, ...s.basis].join(" · ")} metaLines={2}
          trailing={<SignalTrailing signal={s} actions={actions} />} />
      ))}
    </List>
  );
}

/** 평소와 다른 것: 불러오는 중·실패·문장 목록(+ 약한 문장은 '더 지켜볼 것')·'평소와 같아요'. */
function Changes({ drift, signalOf, actions }: { drift: UseQueryResult<Drift>; signalOf: Map<string, Signal>; actions: SignalActions }) {
  const t = useT();
  if (drift.isPending) { return <div aria-busy="true" aria-label={t("members.drift.what")}><Skeleton lines={2} /></div>; }
  if (drift.isError) { return <LoadError compact what={t("members.drift.what")} error={drift.error} onRetry={() => void drift.refetch()} retrying={drift.isFetching} />; }
  if (drift.data.state === "same") { return <p className="text-sm text-fg-secondary">{t("members.drift.same")}</p>; }
  if (drift.data.changes.length === 0) { return null; }
  const strong = drift.data.changes.filter((c) => !c.basis?.weak);
  const weak = drift.data.changes.filter((c) => c.basis?.weak);
  return (
    <>
      {strong.length > 0 ? (
        <ul aria-label={t("members.drift.changes")} className="flex flex-col">
          {strong.map((c) => <ChangeRow key={c.key} change={c} signal={signalOf.get(c.rule)} actions={actions} />)}
        </ul>
      ) : <p className="text-sm text-fg-secondary">{t("members.drift.same")}</p>}
      {/* 카드 제목("요즘 변화")이 이미 자리를 말하므로 항목마다 머리를 달지 않는다(oss-r6 Y7). */}
      <WatchList title={t("members.drift.watch_title", { count: weak.length })} label={t("members.drift.watch_aria")}
        items={weak.map((c) => ({ key: c.key, text: c.text, basis: c.basis }))} />
    </>
  );
}

/** 한 문장 + '왜' 줄(누르면 근거 글) + (열린 신호가 있으면) 주의 점과 신호 동작. */
function ChangeRow({ change: c, signal, actions }: { change: DriftChange; signal?: Signal; actions: SignalActions }) {
  return (
    <li aria-label={c.text} data-signal={signal ? "" : undefined} className="flex flex-col gap-1 border-t border-line py-2 first:border-t-0">
      <div className="flex items-center gap-2 text-sm">
        {signal ? <span aria-hidden="true" className="h-2 w-2 shrink-0 bg-warning" /> : null}
        <span className="min-w-0 flex-1 text-fg">{c.text}</span>
        {signal ? <SignalTrailing signal={signal} actions={actions} /> : null}
      </div>
      <WhyLine basis={c.basis} label={c.text} className={signal ? "pl-4" : undefined} />
    </li>
  );
}
