import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import { usePageActionHandlers } from "@/src/app/pageActionsContext";
import { getMemberSummary, judgmentKeys, type MemberSummary, type SummaryAxis, type SummaryHypothesis, type SummaryState } from "@/src/shared/api/judgment";
import { useT } from "@/src/shared/i18n";
import { kstDate } from "@/src/shared/lib/format";
import { paren, quoted } from "@/src/shared/lib/quote";
import { EmptyState, Section, Skeleton } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { CONFIDENCE_LABEL, evidenceKind, SOURCE_LABEL, polarityTag, conflictLabel, judgmentBasis, shortDate } from "./labels";

/**
 * 팀원 요약(/members/:id/summary): 알려진 것 · 확실하지 않은 것(내 판단 포함) · 모르는 것 · 지금 상태.
 * 승인된 근거와 내가 적은 판단으로 바로 만든다(AI 문장 없음). 인쇄는 페이지 동작.
 */
export function SummaryPage() {
  const t = useT();
  const { id = "" } = useParams();
  const summary = useQuery({ queryKey: judgmentKeys.summary(id), queryFn: () => getMemberSummary(id) });
  const name = summary.data?.member.displayName ?? t("members.col_member");
  usePageActionHandlers({ "summary-print": () => window.print() });
  return (
    <Page title={t("app.title.summary_of", { name })} back={{ to: `/members/${encodeURIComponent(id)}`, label: name }} kind="read" reading
      className="bg-canvas text-fg print:[&>div:first-child>a]:hidden">
      {summary.isPending ? <div aria-busy="true" aria-label={t("app.title.summary")} className="flex flex-col gap-6"><Skeleton lines={3} /><Skeleton lines={3} /><Skeleton lines={2} /></div> : null}
      {summary.isError ? <LoadError error={summary.error} notFound={t("members.not_found_short")} onRetry={() => void summary.refetch()} retrying={summary.isFetching} /> : null}
      {summary.data ? <SummaryBody memberId={id} data={summary.data} /> : null}
    </Page>
  );
}

function SummaryBody({ memberId, data }: { memberId: string; data: MemberSummary }) {
  const t = useT();
  const known = data.axes.filter((a) => a.known.length > 0);
  const uncertain = data.axes.filter((a) => a.uncertain.length > 0);
  const unknown = data.axes.filter((a) => a.unknown.length > 0);
  return (
    <>
      <p className="text-xs text-fg-muted">{t("members.summary.as_of", { date: kstDate(data.generatedAt) })}{data.member.role ? ` · ${data.member.role}` : ""}</p>
      <Column title={t("members.summary.known")} empty={t("members.summary.known_empty")} count={known.length}>
        {known.map((a) => <AxisBlock key={a.key} axis={a} items={a.known} memberId={memberId} />)}
      </Column>
      <Column title={t("members.summary.uncertain")} empty={t("members.summary.uncertain_empty")} count={uncertain.length}>
        {uncertain.map((a) => <AxisBlock key={a.key} axis={a} items={a.uncertain} memberId={memberId} />)}
      </Column>
      <Column title={t("members.unknowns")} empty={t("members.summary.unknown_empty")} count={unknown.length}>
        {unknown.map((a) => (
          <Section key={a.key} headingLevel={3} title={a.label} className="break-inside-avoid">
            <ul className="text-sm text-fg-secondary">{a.unknown.map((u) => <li key={u}>· {u}</li>)}</ul>
          </Section>
        ))}
      </Column>
      <Column title={t("members.summary.state")} empty={t("members.summary.state_empty")} count={data.states.length}>
        <ul className="flex flex-col gap-1 text-sm">{data.states.map((s) => <StateLine key={s.axisKey} s={s} />)}</ul>
      </Column>
    </>
  );
}

/** 요약 한 칸. 비었는지는 count 로 판단한다 — 자식 모양(배열·목록 하나)으로 짐작하면 "지금 상태"처럼 <ul> 하나로 감싼 칸의 빈 문구가 빠진다. */
function Column({ title, empty, count, children }: { title: string; empty: string; count: number; children: ReactNode }) {
  const none = count === 0;
  return (
    <Section title={title}>
      {none ? <div className="items-start py-2 text-left"><EmptyState title={empty} /></div> : <div className="flex flex-col gap-3">{children}</div>}
    </Section>
  );
}

function AxisBlock({ axis, items, memberId }: { axis: SummaryAxis; items: SummaryHypothesis[]; memberId: string }) {
  return (
    <Section headingLevel={3} className="break-inside-avoid"
      title={<Link className="hover:underline" to={`/members/${encodeURIComponent(memberId)}?axis=${encodeURIComponent(axis.key)}`}>{axis.label}</Link>}>
      <ul className="flex flex-col gap-2">{items.map((h) => <HypothesisLine key={h.id} h={h} />)}</ul>
    </Section>
  );
}

function HypothesisLine({ h }: { h: SummaryHypothesis }) {
  const t = useT();
  const basis = h.origin === "judgment" ? judgmentBasis(h) : t("members.evidence.count", { count: h.supportCount + h.contraCount });
  const conflict = h.confidence === "conflict" ? ` (${conflictLabel(h.saidDidConflict)})` : "";
  return (
    <li className="text-sm">
      <p>· {h.statement}{h.situation ? <span className="text-fg-secondary"> — {t("members.condition", { situation: h.situation })}</span> : null}</p>
      {h.judging ? <p className="pl-3 text-xs text-warning">{t("members.judging_tag")}</p> : null}
      <p className="pl-3 text-xs text-fg-secondary">{polarityTag(h.polarity)} · {t("members.axis.confidence", { level: CONFIDENCE_LABEL[h.confidence] })}{conflict} · {basis}</p>
      {h.evidence.map((e) => (
        <p key={e.id} className="pl-3 text-xs text-fg-secondary">
          ▸ {shortDate(e.observedAt)} {SOURCE_LABEL[e.sourceKind]}{paren(`${evidenceKind(e.mode, e.grade)} · ${polarityTag(e.polarity, e.explanationCheck)}`)}{e.stance === "contradict" ? ` ${t("members.stance.contradict")}` : ""} {quoted(e.quote)}
        </p>
      ))}
    </li>
  );
}

function StateLine({ s }: { s: SummaryState }) {
  const t = useT();
  if (s.level === null && !s.observedAt) { return <li className="text-fg-secondary">{s.label}: {t("members.summary.no_check")}</li>; }
  const scale = s.scaleLow && s.scaleHigh ? ` (1 ${s.scaleLow} ~ 5 ${s.scaleHigh})` : "";
  return (
    <li>
      {s.label}: {s.level ?? t("members.confidence.unknown")}{scale} · {s.observedAt ? shortDate(s.observedAt) : ""}
      {s.basisNote ? <span className="text-fg-secondary"> — {s.basisNote}</span> : null}
    </li>
  );
}
