import { useState } from "react";
import { useMutation, useQueries, useQuery, useQueryClient, type UseMutationResult } from "@tanstack/react-query";
import { HoldNotice } from "@/src/pages/meetings/HoldNotice";
import { ApiError } from "@/src/shared/api/client";
import {
  addFindingCandidate, getJudgmentCheck, getJudgmentChecks, judgmentKeys, runJudgmentCheck,
  type CheckListItem, type CheckView, type JudgeFinding, type JudgmentResult,
} from "@/src/shared/api/judgment";
import { findingsOf } from "@/src/shared/api/meetings";
import { reviewKeys } from "@/src/shared/api/review";
import { teamKeys, type Hypothesis } from "@/src/shared/api/team";
import { Button, EmptyState, InlineMessage, List, ListRow, ListSkeleton, Section, Sheet } from "@forgen-team/ui";
import { t as tNow, useT, type MessageKey } from "@/src/shared/i18n";
import { quoted } from "@/src/shared/lib/quote";
import { SaveError } from "@/src/shared/ui/SaveError";
import { evidenceKind, SOURCE_LABEL, shortDate } from "./labels";

/** 지난 점검 상세를 불러올 최대 개수(옆 패널 "지난 점검"). */
const PAST_LIMIT = 10;

/** 내 판단 = 성향 카드의 judgment 출처 가설(+ 성향 이름). */
export interface JudgmentRow extends Hypothesis { axisLabel: string }

export function useJudgmentChecks(memberId: string) {
  return useQuery({ queryKey: judgmentKeys.checks(memberId), queryFn: () => getJudgmentChecks(memberId) });
}

/** 점검 실행(전부 또는 판단 하나). 끝나면 점검 목록·성향을 다시 읽는다. */
export function useRunCheck(memberId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ids: string[]) => runJudgmentCheck(memberId, ids),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: judgmentKeys.checks(memberId) });
      await queryClient.invalidateQueries({ queryKey: teamKeys.axes(memberId) });
    },
  });
}

/** 점검 결과 중 이 판단의 것(없으면 null). */
export function resultOf(check: CheckView | null | undefined, judgmentId: string): JudgmentResult | null {
  return check?.results.find((r) => r.judgment.id === judgmentId) ?? null;
}

/** "어긋남 1 · 뒷받침 2". */
export function verdictCounts(result: JudgmentResult): string {
  const n = (v: JudgeFinding["verdict"]) => result.findings.filter((f) => f.verdict === v).length;
  return tNow("members.check.verdicts", { against: n("contradicts"), support: n("supports") });
}

/** 점검 실행 실패: 전송 보류(가명 처리)면 그 자리 안내, 아니면 오류 한 줄. */
export function RunError({ error, busy, onRetry }: { error: unknown; busy: boolean; onRetry: () => void }) {
  if (!error) { return null; }
  const findings = findingsOf(error);
  if (findings) {
    return <HoldNotice held={error instanceof ApiError && error.code === "PSEUDONYM_HOLD"} findings={findings} busy={busy} onRetry={onRetry} />;
  }
  return <SaveError error={error} />;
}

interface JudgmentPanelProps {
  memberId: string;
  judgment: JudgmentRow;
  onClose: () => void;
}

/**
 * 판단 옆 패널(`?judgment=`, 옛 판단 점검 화면 `/members/:id/judgment`·`?check=` 을 옮김): 그 판단의 점검 결과(어긋남·뒷받침),
 * 슬랙 인용은 "근거 후보로 넣기", 지난 점검 목록, 패널 버튼 "다시 점검".
 */
export function JudgmentPanel({ memberId, judgment, onClose }: JudgmentPanelProps) {
  const t = useT();
  const checks = useJudgmentChecks(memberId);
  const run = useRunCheck(memberId);
  const [picked, setPicked] = useState<string | null>(null);
  const list = (checks.data?.checks ?? []).slice(0, PAST_LIMIT);
  const details = useQueries({
    queries: list.map((c) => ({ queryKey: [...judgmentKeys.checks(memberId), c.id], queryFn: () => getJudgmentCheck(memberId, c.id) })),
  });
  const withThis = list.flatMap((c, i) => {
    const view = details[i]?.data;
    const result = resultOf(view, judgment.id);
    return view && result ? [{ item: c, view, result }] : [];
  });
  const shown = withThis.find((w) => w.item.id === picked) ?? withThis[0] ?? null;
  const loading = checks.isPending || details.some((d) => d.isPending);
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={t("members.judgment")} desktop="side"
      footer={<Button variant="secondary" loading={run.isPending} onClick={() => run.mutate([judgment.id], { onSuccess: () => setPicked(null) })}>{t("members.check.again")}</Button>}>
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-1">
          <p className="text-base font-medium text-fg">{judgment.statement}</p>
          <p className="text-sm text-fg-secondary">
            {[
              judgment.axisLabel, judgment.situation ? t("members.condition", { situation: judgment.situation }) : null,
              shown ? t("members.judgment.checked_on", { date: shortDate(shown.view.createdAt) }) : t("members.judgment.unchecked"),
            ].filter(Boolean).join(" · ")}
          </p>
        </div>
        <RunError error={run.error} busy={run.isPending} onRetry={() => run.mutate([judgment.id])} />
        {loading ? <div aria-busy="true" aria-label={t("members.check.results")}><ListSkeleton rows={3} /></div> : null}
        {!loading && checks.isError ? <SaveError error={checks.error} /> : null}
        {!loading && !checks.isError && !shown ? <EmptyState title={t("members.check.never")} /> : null}
        {shown ? <CheckResult memberId={memberId} view={shown.view} result={shown.result} /> : null}
        {withThis.length > 1 ? <PastChecks items={withThis} current={shown?.item.id ?? null} onPick={setPicked} /> : null}
      </div>
    </Sheet>
  );
}

function CheckResult({ memberId, view, result }: { memberId: string; view: CheckView; result: JudgmentResult }) {
  const t = useT();
  const dropped = Object.values(view.notes.rejected ?? {}).reduce((a, b) => a + b, 0);
  const against = result.findings.filter((f) => f.verdict === "contradicts");
  const support = result.findings.filter((f) => f.verdict === "supports");
  return (
    <>
      {view.state === "failed" ? <InlineMessage tone="danger">{t("members.check.failed", { code: view.notes.errorCode ?? t("members.check.error") })}</InlineMessage> : null}
      {view.notes.noSources ? <InlineMessage>{t("members.check.no_sources")}</InlineMessage> : null}
      <FindingSection title={t("members.check.against")} memberId={memberId} checkId={view.id} findings={against} />
      <FindingSection title={t("members.check.support")} memberId={memberId} checkId={view.id} findings={support} />
      {dropped > 0 ? <p className="text-xs text-fg-muted">{t("members.check.dropped", { count: dropped })}</p> : null}
    </>
  );
}

function FindingSection({ title, memberId, checkId, findings }: { title: string; memberId: string; checkId: string; findings: JudgeFinding[] }) {
  const t = useT();
  return (
    <Section headingLevel={3} title={title}>
      <List aria-label={title}>
        {findings.length === 0 ? <ListRow title={t("members.evidence.none")} /> : findings.map((f) => (
          <ListRow key={f.id} metaLines={2}
            title={f.quote ? quoted(f.quote) : t("members.check.quote_removed")}
            meta={[sourceText(f), f.reason ? t("members.check.ai_note", { reason: f.reason }) : null].filter(Boolean).join(" · ")}
            trailing={f.sourceKind === "slack" ? <CandidateAction memberId={memberId} checkId={checkId} f={f} /> : undefined} />
        ))}
      </List>
    </Section>
  );
}

function sourceText(f: JudgeFinding): string {
  if (f.sourceKind === "evidence") {
    const what = f.evidenceGrade && f.evidenceMode ? ` · ${evidenceKind(f.evidenceMode, f.evidenceGrade)}` : "";
    return `${tNow("members.check.approved_evidence")}${f.evidenceDay ? ` ${shortDate(f.evidenceDay)}` : ""}${what}`;
  }
  return `${SOURCE_LABEL.slack}${f.slackChannel ? ` #${f.slackChannel}` : ""}${f.slackPostedAt ? ` · ${shortDate(f.slackPostedAt)}` : ""}`;
}

const CANDIDATE_STATE: Record<string, MessageKey> = {
  pending: "members.check.candidate.pending", approved: "members.check.candidate.approved",
  edited: "members.check.candidate.edited", discarded: "members.check.candidate.discarded",
};

/** 슬랙 인용 → 근거 후보(승인은 근거 후보 화면 `/review`). 이미 넣었으면 그 상태 글자. */
function CandidateAction({ memberId, checkId, f }: { memberId: string; checkId: string; f: JudgeFinding }) {
  const t = useT();
  const queryClient = useQueryClient();
  const add: UseMutationResult<unknown, Error, void> = useMutation({
    mutationFn: () => addFindingCandidate(memberId, checkId, f.id),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: judgmentKeys.checks(memberId) });
      await queryClient.invalidateQueries({ queryKey: reviewKeys.all });
    },
  });
  const state = f.candidateState ?? (add.isSuccess ? "pending" : null);
  if (state) { return <span className="text-xs text-fg-secondary">{CANDIDATE_STATE[state] ? t(CANDIDATE_STATE[state]) : state}</span>; }
  return (
    <span className="flex flex-col items-end gap-1">
      <Button variant="ghost" size="sm" loading={add.isPending} disabled={!f.quote} onClick={() => add.mutate()}>{t("members.check.add_candidate")}</Button>
      <SaveError error={add.error} className="text-xs" />
    </span>
  );
}

interface PastItem { item: CheckListItem; view: CheckView; result: JudgmentResult }

function PastChecks({ items, current, onPick }: { items: PastItem[]; current: string | null; onPick: (id: string) => void }) {
  const t = useT();
  return (
    <Section headingLevel={3} title={t("members.check.past")}>
      <List aria-label={t("members.check.past")}>
        {items.map(({ item, view, result }) => (
          <ListRow key={item.id} selected={item.id === current} onClick={() => onPick(item.id)}
            title={t("members.judgment.checked_on", { date: shortDate(item.createdAt) })} meta={view.state === "failed" ? t("members.check.unfinished") : verdictCounts(result)} />
        ))}
      </List>
    </Section>
  );
}
