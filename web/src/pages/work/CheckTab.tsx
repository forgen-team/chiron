import { useState, type FormEvent } from "react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import type { Member } from "@/src/shared/api/team";
import { createEstimateReview, getCoverage, getRatios, workKeys, type Coverage, type CoverageGroup, type TypeRatio } from "@/src/shared/api/work";
import { kstDate } from "@/src/shared/lib/format";
import { Button, EmptyState, InlineMessage, List, ListRow, Section, Select, TextField, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { hours, Loading, percent, workItemHref } from "./shared";

/**
 * 점검 탭: 추정 점검(시작 전에 고정한 범위 안에 실제 시간이 들어왔는지) + 추정 확인 기록 전체.
 * 점검은 추정 방식을 보는 것이라 사람 이름은 보이지 않는다. 수치는 늘 표본 수와 함께.
 */
export function CheckTab({ members }: { members: Member[] }) {
  return (
    <div className="flex flex-col gap-8">
      <CoverageSections />
      <ReviewsSection members={members} />
    </div>
  );
}

function CoverageSections() {
  const query = useQuery({ queryKey: workKeys.check, queryFn: getCoverage });
  const t = useT();
  if (query.isPending) { return <Loading />; }
  if (query.isError) { return <LoadError compact what={t("work.check.what")} error={query.error} onRetry={() => void query.refetch()} />; }
  const cov = query.data;
  if (cov.overall.n === 0) { return <EmptyState title={t("work.check.empty")} description={t("work.check.empty_desc")} />; }
  const over = cov.items.filter((i) => i.actualHours < i.p05Hours || i.actualHours > i.p95Hours);
  return (
    <>
      <Summary cov={cov} over={over.length} />
      {cov.byType.length > 1 ? <ByType groups={cov.byType} /> : null}
      <Section title={t("work.check.over")}>
        {over.length === 0 ? <p className="text-sm text-fg-muted">{t("work.check.over_none")}</p> : (
          <List aria-label={t("work.check.over")}>
            {over.map((it) => (
              <ListRow key={it.workItemId} href={workItemHref(it.workItemId)} title={it.title} metaLines={2}
                meta={t("work.check.over_meta", { type: it.typeLabel, lo: hours(it.p05Hours), hi: hours(it.p95Hours), actual: hours(it.actualHours), date: kstDate(it.madeAt) })}
                trailing={<RangeBar item={it} max={Math.max(...over.map((i) => Math.max(i.p95Hours, i.actualHours)), 1)} />} />
            ))}
          </List>
        )}
      </Section>
    </>
  );
}

function rateLine(g: CoverageGroup, t: ReturnType<typeof useT>): string {
  return t("work.check.rate_line", { n: g.n, in90: g.in90, rate90: percent(g.rate90), in50: g.in50, rate50: percent(g.rate50) });
}

function Fact({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="flex flex-col gap-1">
      <dt className="text-xs text-fg-muted">{label}</dt>
      <dd className="text-xl font-semibold text-fg">{value}</dd>
      {hint ? <dd className="text-xs text-fg-muted">{hint}</dd> : null}
    </div>
  );
}

function Summary({ cov, over }: { cov: Coverage; over: number }) {
  const [lo90, hi90] = cov.target90;
  const [lo50, hi50] = cov.target50;
  const t = useT();
  const retired = cov.retired > 0 ? t("work.check.retired", { days: cov.retiredDays, count: cov.retired }) : undefined;
  return (
    <Section title={t("work.check.done_n", { count: cov.overall.n })} description={retired}>
      <div className="flex flex-col gap-3">
        <dl aria-label={t("work.check.what")} className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          <Fact label={t("work.check.in90")} value={percent(cov.overall.rate90)} hint={t("work.check.fact_hint", { count: cov.overall.in90, lo: percent(lo90), hi: percent(hi90) })} />
          <Fact label={t("work.check.in50")} value={percent(cov.overall.rate50)} hint={t("work.check.fact_hint", { count: cov.overall.in50, lo: percent(lo50), hi: percent(hi50) })} />
          <Fact label={t("work.check.outside")} value={t("work.check.done_count", { count: over })} />
          <Fact label={t("work.check.min_sample")} value={t("work.check.min_sample_value", { count: cov.minSample })} />
        </dl>
        {cov.smallSample ? <InlineMessage tone="warning">{t("work.check.small_sample", { n: cov.overall.n, min: cov.minSample })}</InlineMessage> : null}
      </div>
    </Section>
  );
}

function ByType({ groups }: { groups: CoverageGroup[] }) {
  const t = useT();
  return (
    <Section title={t("work.check.by_type")}>
      <List aria-label={t("work.check.by_type_list")}>
        {groups.map((g) => <ListRow key={g.typeKey ?? g.label} title={g.label} meta={rateLine(g, t)} metaLines={2} />)}
      </List>
    </Section>
  );
}

/**
 * 일마다 범위 막대(SVG): 옅은 막대 = 90% 범위, 진한 막대 = 50% 범위, 점 = 실제(범위 밖이면 빨강).
 * 데이터 표시라 무채색 토큰만 — 좋고 나쁨이나 순위로 읽히지 않게 강조색을 쓰지 않는다.
 */
function RangeBar({ item, max }: { item: Coverage["items"][number]; max: number }) {
  const W = 240;
  const x = (v: number) => Math.min(W - 4, Math.max(4, (v / max) * (W - 8) + 4));
  const inside = item.actualHours >= item.p05Hours && item.actualHours <= item.p95Hours;
  const t = useT();
  return (
    <svg role="img" aria-label={t("work.check.range_bar", { lo: hours(item.p05Hours), hi: hours(item.p95Hours), actual: hours(item.actualHours) })} viewBox={`0 0 ${W} 16`} className="h-4 w-32 sm:w-60">
      <rect x={x(item.p05Hours)} y={6} width={Math.max(1, x(item.p95Hours) - x(item.p05Hours))} height={4} rx={2} className="fill-line" />
      <rect x={x(item.p25Hours)} y={5} width={Math.max(1, x(item.p75Hours) - x(item.p25Hours))} height={6} rx={2} className="fill-line-strong" />
      <circle cx={x(item.actualHours)} cy={8} r={4} className={inside ? "fill-fg" : "fill-danger"} />
    </svg>
  );
}

interface ReviewLine { id: string; reviewedAt: string; memberName: string; typeLabel: string; text: string; meta: string }

/**
 * 추정 확인 기록 전체: 면담에서 「이런 종류의 일은 보통 이 정도 걸린다고 보는데 맞아?」라고 묻고 들은 답.
 * 팀원의 답은 자동으로 반영하지 않는다 — 계획 결과에 나란히 보일 뿐이다. 앱은 팀원에게 아무것도 보내지 않는다.
 */
function ReviewsSection({ members }: { members: Member[] }) {
  const [adding, setAdding] = useState(false);
  const t = useT();
  const results = useQueries({ queries: members.map((m) => ({ queryKey: workKeys.ratios(m.id), queryFn: () => getRatios(m.id) })) });
  const failed = results.find((r) => r.isError);
  const pending = results.some((r) => r.isPending);
  const lines: ReviewLine[] = results.flatMap((r, i) => (r.data ?? []).flatMap((ratio) => ratio.reviews.map((rv) => ({
    id: rv.id, reviewedAt: rv.reviewedAt, memberName: members[i].displayName, typeLabel: ratio.label, text: rv.memberView,
    meta: rv.correctedRatio !== null ? t("work.check.shown_corrected", { shown: rv.shownRatio, corrected: rv.correctedRatio }) : t("work.check.shown", { shown: rv.shownRatio }),
  })))).sort((a, b) => b.reviewedAt.localeCompare(a.reviewedAt));
  return (
    <Section title={t("work.check.reviews")} action={<Button variant="ghost" size="sm" onClick={() => setAdding(!adding)}>{t(adding ? "work.collapse" : "work.check.add_record")}</Button>}>
      {adding ? <ReviewForm members={members} results={results.map((r) => r.data)} onDone={() => setAdding(false)} /> : null}
      {failed ? <LoadError compact what={t("work.check.reviews_what")} error={failed.error} onRetry={() => results.forEach((r) => void r.refetch())} /> : null}
      {pending && !failed ? <Loading /> : null}
      {!pending && !failed && lines.length === 0 ? <p className="text-sm text-fg-muted">{t("work.check.reviews_empty")}</p> : null}
      {lines.length > 0 ? (
        <List aria-label={t("work.check.reviews")}>
          {lines.map((l) => <ListRow key={l.id} title={`${kstDate(l.reviewedAt)} · ${l.memberName} · ${l.typeLabel}`} meta={t("work.check.review_meta", { text: l.text, meta: l.meta })} metaLines={2} />)}
        </List>
      ) : null}
    </Section>
  );
}

function ReviewForm({ members, results, onDone }: { members: Member[]; results: (TypeRatio[] | undefined)[]; onDone: () => void }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const [memberId, setMemberId] = useState("");
  const [typeKey, setTypeKey] = useState("");
  const [view, setView] = useState("");
  const [corrected, setCorrected] = useState("");
  const t = useT();
  const ratios = results[members.findIndex((m) => m.id === memberId)] ?? [];
  const ratio = ratios.find((r) => r.typeKey === typeKey);
  const save = useMutation({
    mutationFn: () => createEstimateReview(memberId, { typeKey, shownRatio: ratio?.ratio ?? 1, memberView: view, correctedRatio: corrected ? Number(corrected) : undefined }),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["work"] }); toast.show(t("work.check.review_saved")); onDone(); },
  });
  const submit = (e: FormEvent) => { e.preventDefault(); if (ratio) { save.mutate(); } };
  return (
    <form aria-label={t("work.check.review_form")} onSubmit={submit} className="mb-4 flex flex-col gap-3">
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t("work.member")} placeholder={t("work.pick")} value={memberId} onValueChange={(id) => { setMemberId(id); setTypeKey(""); }}
          options={members.map((m) => ({ value: m.id, label: m.displayName }))} />
        <Select label={t("work.check.type")} placeholder={t("work.pick")} value={typeKey} onValueChange={setTypeKey} disabled={!memberId}
          options={ratios.map((r) => ({ value: r.typeKey, label: r.label, description: t("work.check.ratio_now", { ratio: r.ratio }) }))} />
      </div>
      <div className="grid gap-4 sm:grid-cols-[1fr_12rem]">
        <TextField label={t("work.check.answer")} description={t("work.check.answer_hint")} required placeholder={t("work.check.answer_placeholder")} value={view} onValueChange={({ value }) => setView(value)} inputProps={{ maxLength: 500 }} />
        <TextField label={t("work.check.corrected")} description={t("work.check.corrected_hint")} value={corrected} onValueChange={({ value }) => setCorrected(value)}
          inputProps={{ type: "number", inputMode: "decimal", min: 0.1, max: 10, step: 0.1 }} />
      </div>
      <SaveError error={save.error} />
      <Button type="submit" variant="secondary" className="self-start" disabled={!ratio} loading={save.isPending}>{t("work.check.submit")}</Button>
    </form>
  );
}
