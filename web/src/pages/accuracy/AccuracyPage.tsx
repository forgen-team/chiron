import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router-dom";
import { HIT_LABEL, hitOf, percent } from "@/src/pages/practice/labels";
import { kstSlashDay } from "@/src/pages/today/todayFormat";
import { getAccuracy, listRehearsals, rehearsalKeys, type Accuracy, type Rates, type RehearsalSummary } from "@/src/shared/api/rehearsals";
import { Button, Chip, EmptyState, InlineMessage, List, ListRow, ListSkeleton, Section, Skeleton } from "@forgen-team/ui";
import { t, useT } from "@/src/shared/i18n";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page, SECTION_KIND } from "@/src/shared/ui/Page";

const enc = encodeURIComponent;

const NO_RATES: Rates = { n: 0, early: true, myHit: null, agentTop: null, coverage: null, chance: null, trend: null };

/**
 * 연습 적중률(대응표): 결과를 기록한 연습 n건의 네 값 + 전체 연습 목록.
 * '부분'은 0.5 로 센다. 팀원 칩(`?member=`)으로 한 사람만 — 비교 정렬 없음, 목록은 서버 순서.
 */
export function AccuracyPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const t = useT();
  const member = params.get("member");
  const accuracy = useQuery({ queryKey: rehearsalKeys.accuracy, queryFn: getAccuracy });
  const list = useQuery({ queryKey: rehearsalKeys.list, queryFn: listRehearsals });
  const pick = (id: string | null) => {
    const next = new URLSearchParams(params);
    if (id) { next.set("member", id); } else { next.delete("member"); }
    const q = next.toString();
    navigate({ search: q ? `?${q}` : "" }, { replace: true });
  };
  const rehearsals = list.data?.rehearsals ?? [];
  const shown = member ? rehearsals.filter((r) => r.memberId === member) : rehearsals;
  return (
    <Page title={t("app.title.accuracy")} kind={SECTION_KIND}>
      {list.data ? <MemberChips rehearsals={rehearsals} member={member} onPick={pick} /> : null}
      <RatesSection query={accuracy} member={member} />
      <Section title={t("accuracy.practice")}>
        {list.isPending ? <div aria-busy="true" aria-label={t("accuracy.list_what")}><ListSkeleton rows={4} /></div> : null}
        {list.isError ? <LoadError what={t("accuracy.list_what")} error={list.error} onRetry={() => void list.refetch()} /> : null}
        {list.data && shown.length === 0 ? <EmptyState title={t("accuracy.empty")} action={<Button asChild variant="secondary"><RouterLink href="/members">{t("accuracy.start")}</RouterLink></Button>} /> : null}
        {shown.length > 0 ? (
          <List aria-label={t("accuracy.practice")}>
            {shown.map((r) => (
              <ListRow key={r.id} href={`/members/${enc(r.memberId)}/practice/${enc(r.id)}`} title={`${r.memberName} · ${r.situation}`} meta={resultText(r)} />
            ))}
          </List>
        ) : null}
      </Section>
    </Page>
  );
}

/** "11/12 · 내 예측 맞음" / "11/25 · 결과 기다림". 지금 언어로(그리는 AccuracyPage 가 useT 를 쓴다). */
function resultText(r: RehearsalSummary): string {
  const hit = hitOf(r.myPredictionHit);
  if (r.outcomeAt) { return `${kstSlashDay(r.outcomeAt)} · ${hit ? t("accuracy.my_hit", { hit: HIT_LABEL[hit] }) : t("accuracy.recorded")}`; }
  return `${kstSlashDay(r.createdAt)} · ${t("accuracy.waiting")}`;
}

function MemberChips({ rehearsals, member, onPick }: { rehearsals: RehearsalSummary[]; member: string | null; onPick: (id: string | null) => void }) {
  const t = useT();
  const people = new Map<string, string>();
  rehearsals.forEach((r) => people.set(r.memberId, r.memberName));
  const sorted = [...people].sort((a, b) => a[1].localeCompare(b[1], "ko"));
  if (sorted.length === 0) { return null; }
  return (
    <div role="group" aria-label={t("accuracy.members")} className="flex flex-wrap gap-2">
      <Chip selected={!member} onSelectedChange={() => onPick(null)}>{t("accuracy.all_members")}</Chip>
      {sorted.map(([id, name]) => <Chip key={id} selected={member === id} onSelectedChange={() => onPick(id)}>{name}</Chip>)}
    </div>
  );
}

function RatesSection({ query, member }: { query: UseQueryResult<Accuracy>; member: string | null }) {
  const t = useT();
  if (query.isPending) {
    return <Section title={t("accuracy.with_results")}><div aria-busy="true" aria-label={t("accuracy.rates_what")}><Skeleton lines={3} /></div></Section>;
  }
  if (query.isError) {
    return <Section title={t("accuracy.with_results")}><LoadError what={t("accuracy.rates_what")} error={query.error} onRetry={() => void query.refetch()} /></Section>;
  }
  const row = member ? query.data.members.find((m) => m.memberId === member) : undefined;
  const rates = member ? row?.rates ?? NO_RATES : query.data.overall;
  return (
    <Section title={t("accuracy.with_results_n", { count: rates.n })} description={rates.n > 0 && rates.early ? t("accuracy.early") : undefined}>
      {rates.n === 0 ? <EmptyState title={t("accuracy.no_results")} /> : <RatesGrid rates={rates} />}
      {row?.topMissStreak ? <InlineMessage tone="warning">{t("accuracy.top_miss")}</InlineMessage> : null}
    </Section>
  );
}

/** kv 4칸: 내 예측 적중률(앞 10건 → 뒤 10건) · 에이전트 1순위 · 갈래 포괄률 · 우연 기준선. */
function RatesGrid({ rates }: { rates: Rates }) {
  const t = useT();
  const cells: [string, string, string | null][] = [
    [t("accuracy.cell.my_hit"), percent(rates.myHit), rates.trend ? t("accuracy.cell.trend", { first: percent(rates.trend.first), last: percent(rates.trend.last) }) : null],
    [t("accuracy.cell.agent_top"), percent(rates.agentTop), null],
    [t("accuracy.cell.coverage"), percent(rates.coverage), null],
    [t("accuracy.cell.chance"), percent(rates.chance), null],
  ];
  return (
    <dl className="grid grid-cols-2 border-l border-t border-line lg:grid-cols-4">
      {cells.map(([k, v, sub]) => (
        <div key={k} className="flex flex-col gap-1 border-b border-r border-line px-4 py-3">
          <dt className="text-xs text-fg-secondary">{k}</dt>
          <dd className="text-xl font-semibold text-fg">{v}</dd>
          {sub ? <dd className="text-xs text-fg-secondary">{sub}</dd> : null}
        </div>
      ))}
    </dl>
  );
}
