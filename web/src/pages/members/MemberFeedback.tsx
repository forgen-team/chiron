import { useQuery } from "@tanstack/react-query";
import { EvidenceRows, MonthRows, TallyRow } from "@/src/pages/feedback/ResultLines";
import { cxKeys, getCXMemberResult, getCXStatus } from "@/src/shared/api/cx";
import type { Member } from "@/src/shared/api/team";
import { Button, EmptyState, List, ListSkeleton, Section } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SectionLink, useScreenParams } from "./screen";

/**
 * 일 탭의 "만든 기능의 피드백": 이 사람이 작성·공동 작성한 PR 의 기능에 들어온 확정 CX 피드백.
 * 긍정 비율·달별 추이마다 표본 수와 근거(슬랙 원문·PR 링크), 표본이 적으면 판단 보류. 다른 팀원과 나란히 두지 않는다.
 * CX 피드백이 꺼져 있으면 그리지 않는다.
 */
export function MemberFeedback({ member }: { member: Member }) {
  const t = useT();
  const status = useQuery({ queryKey: cxKeys.status, queryFn: getCXStatus });
  if (status.data?.settings.enabled !== true) { return null; }
  return (
    <Section title={t("members.cx.title")} action={<SectionLink href="/work/feedback">{t("app.title.feedback")}</SectionLink>}>
      {member.githubLogin ? <Result memberId={member.id} /> : <NotLinked />}
    </Section>
  );
}

function NotLinked() {
  const t = useT();
  const { href } = useScreenParams();
  return (
    <EmptyState title={t("members.cx.not_linked")}
      action={<Button asChild variant="secondary"><RouterLink href={href({ edit: "1" })}>{t("app.action.member_edit")}</RouterLink></Button>} />
  );
}

function Result({ memberId }: { memberId: string }) {
  const t = useT();
  const q = useQuery({ queryKey: cxKeys.member(memberId), queryFn: () => getCXMemberResult(memberId) });
  if (q.isPending) { return <div aria-busy="true" aria-label={t("members.cx.title")}><ListSkeleton rows={2} /></div>; }
  if (q.isError) { return <LoadError compact what={t("members.cx.what")} error={q.error} onRetry={() => void q.refetch()} />; }
  const r = q.data;
  if (r.features.length === 0) { return <EmptyState title={t("members.cx.no_prs")} />; }
  return (
    <div className="flex flex-col gap-4">
      <List aria-label={t("members.cx.all")}>
        <TallyRow tally={r.tally} minSample={r.minSample} title={t("members.cx.feature_count", { count: r.features.length })} />
      </List>
      <List aria-label={t("members.cx.features")}>
        {r.features.map((f) => <TallyRow key={f.id} tally={f.tally} minSample={r.minSample} title={f.title} />)}
      </List>
      <details className="text-sm">
        <summary className="min-h-touch cursor-pointer py-2 text-fg">{t("members.cx.by_month")}</summary>
        <MonthRows months={r.months} label={t("members.cx.by_month_label")} />
      </details>
      <details className="text-sm">
        <summary className="min-h-touch cursor-pointer py-2 text-fg">{t("members.cx.evidence", { count: r.evidence.length })}</summary>
        <EvidenceRows evidence={r.evidence} label={t("members.cx.evidence_label")} />
      </details>
    </div>
  );
}
