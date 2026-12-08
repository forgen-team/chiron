import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { errorMessage } from "@/src/shared/api/client";
import {
  cxKeys, getCXFeature, mergeCXFeature, unmergeCXFeature,
  type CXFeature, type CXFeatureResult,
} from "@/src/shared/api/cx";
import { t, useT } from "@/src/shared/i18n";
import { kstDate } from "@/src/shared/lib/format";
import { Button, EmptyState, List, ListDetail, ListRow, ListSkeleton, Section, Select, useToast } from "@wooo-jin/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { EvidenceRows, MonthRows, TallyRow } from "./ResultLines";
import { armFocusAfterRemoval } from "@/src/shared/lib/focusAfterRemoval";

/**
 * 기능 목록(T-split): 출시(머지) 최근 순 — 시간 순서일 뿐 기능·사람을 어떤 숫자로도 줄 세우지 않는다.
 * 행: 기능 이름 · 출시일 · 만든 사람 · 종류별 확정 수. 고르면 `?item=` 상세(결과·달별 추이·근거·PR·묶기).
 */
export function FeatureBoard({ features, item, hrefOf, onClose }: {
  features: CXFeature[];
  item: string | null;
  hrefOf: (id: string) => string;
  onClose: () => void;
}) {
  const t = useT();
  const open = features.find((f) => f.id === item) ?? null;
  const list = features.length === 0 ? <EmptyState title={t("feedback.no_prs")} /> : (
    <List aria-label={t("feedback.features")}>
      {features.map((f) => (
        <ListRow key={f.id} href={hrefOf(f.id)} selected={f.id === item} title={f.title} metaLines={2}
          meta={featureMeta(f)} badge={f.counts.pending > 0 ? { label: t("feedback.pending_badge", { count: f.counts.pending }), tone: "accent" } : undefined} />
      ))}
    </List>
  );
  return (
    <ListDetail list={list} onClose={onClose} detailTitle={open?.title}
      placeholder={<EmptyState title={t("feedback.pick")} />}
      detail={item ? <FeatureDetail id={item} features={features} /> : undefined} />
  );
}

/** 행 meta — 지금 언어로(그리는 FeatureBoard 가 useT 를 쓴다). */
function featureMeta(f: CXFeature): string {
  const who = f.members.map((m) => m.name).join("·") || t("feedback.no_member");
  const c = f.counts;
  return t("feedback.feature_meta", { date: kstDate(f.releasedAt), who, praise: c.praise, complaint: c.complaint, bug: c.bug, question: c.question });
}

function FeatureDetail({ id, features }: { id: string; features: CXFeature[] }) {
  const t = useT();
  const q = useQuery({ queryKey: cxKeys.feature(id), queryFn: () => getCXFeature(id) });
  if (q.isPending) { return <div aria-busy="true" aria-label={t("feedback.result_what")}><ListSkeleton rows={4} /></div>; }
  if (q.isError) { return <LoadError compact what={t("feedback.result_what")} error={q.error} onRetry={() => void q.refetch()} />; }
  const f = q.data;
  return (
    <div className="flex flex-col gap-6">
      <Section title={t("feedback.result")}>
        <List aria-label={t("feedback.result")}><TallyRow tally={f.tally} minSample={f.minSample} /></List>
      </Section>
      <Section title={t("feedback.months")}>
        <MonthRows months={f.months} label={t("feedback.months")} />
      </Section>
      <Section title={t("feedback.evidence")}>
        <EvidenceRows evidence={f.evidence} label={t("feedback.evidence")} showFeature={false} />
      </Section>
      <Section title="PR">
        <List aria-label="PR">
          {f.prs.map((pr) => (
            <ListRow key={pr.id} href={pr.url} external title={`#${pr.number} ${pr.title}`}
              meta={t("feedback.pr_meta", { repo: pr.repo, date: kstDate(pr.mergedAt), authors: pr.authors.map((a) => a.memberName ?? a.login).join("·") || t("feedback.no_author") })} />
          ))}
        </List>
      </Section>
      <Grouping feature={f} features={features} />
    </div>
  );
}

/** 여러 PR 을 한 기능으로: 이 기능을 다른 기능에 묶기(되돌리기 토스트) · 묶인 기능 풀기. */
function Grouping({ feature, features }: { feature: CXFeatureResult; features: CXFeature[] }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const [into, setInto] = useState("");
  const refresh = () => queryClient.invalidateQueries({ queryKey: cxKeys.all });
  const unmerge = useMutation({ mutationFn: unmergeCXFeature, onSuccess: refresh, onError: (e) => toast.show(errorMessage(e), { tone: "danger" }) });
  const merge = useMutation({
    mutationFn: (target: string) => mergeCXFeature(feature.id, target),
    onSuccess: async (root) => {
      await refresh();
      toast.undo(t("feedback.grouped", { from: feature.title, into: root.title }), () => unmerge.mutate(feature.id));
    },
    onError: (e) => toast.show(errorMessage(e), { tone: "danger" }),
  });
  const others = features.filter((f) => f.id !== feature.id);
  const partTitles = feature.prs.filter((pr) => pr.featureId !== feature.id);
  return (
    <Section title={t("feedback.group")}>
      <div className="flex flex-col gap-3">
        {feature.parts.length > 0 ? (
          <List aria-label={t("feedback.grouped_list")}>
            {feature.parts.map((part) => (
              <ListRow key={part} title={partTitles.filter((pr) => pr.featureId === part).map((pr) => `#${pr.number} ${pr.title}`).join(", ") || part}
                trailing={<Button variant="ghost" size="sm" loading={unmerge.isPending && unmerge.variables === part} onClick={(e) => { armFocusAfterRemoval(e.currentTarget); unmerge.mutate(part); }}>{t("feedback.ungroup")}</Button>} />
            ))}
          </List>
        ) : null}
        {others.length > 0 && feature.parts.length === 0 ? (
          <div className="flex flex-wrap items-end gap-2">
            <Select label={t("feedback.group_into")} value={into} onValueChange={setInto}
              options={[{ value: "", label: t("feedback.group_pick") }, ...others.map((f) => ({ value: f.id, label: f.title }))]} />
            <Button variant="secondary" disabled={!into} loading={merge.isPending} onClick={() => merge.mutate(into)}>{t("feedback.group")}</Button>
          </div>
        ) : null}
      </div>
    </Section>
  );
}
