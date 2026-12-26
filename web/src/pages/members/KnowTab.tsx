import { useState } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { errorMessage } from "@/src/shared/api/client";
import { addHypothesis, confirmExplainedCaution, setEvidenceExcluded, setHypothesisRetired, teamKeys, undoConfirmExplainedCaution, type AxisCard, type HypothesisCreate } from "@/src/shared/api/team";
import { insertIntoNextMeeting, targetMeeting } from "@/src/shared/api/feedbackDrafts";
import { getPortrait, portraitKeys } from "@/src/shared/api/portrait";
import { listMeetings, meetingKeys, updateMeeting } from "@/src/shared/api/meetings";
import { scenarioKeys } from "@/src/shared/api/scenarios";
import { Button, EmptyState, ErrorState, InlineMessage, List, ListRow, ListSkeleton, Section, useToast } from "@forgen-team/ui";
import { t as tNow, useT, type MessageKey } from "@/src/shared/i18n";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { WatchList } from "@/src/shared/ui/WhyLine";
import { AxisPanel, type RetireActions } from "./AxisPanel";
import { FeedbackDraftSheet } from "./FeedbackDraftSheet";
import { JudgmentPanel, RunError, resultOf, useJudgmentChecks, useRunCheck, verdictCounts, type JudgmentRow } from "./JudgmentPanel";
import { shortDate } from "./labels";
import { PortraitSection } from "./PortraitSection";
import { TraitCards } from "./TraitCards";
import type { BuildActions } from "./HypothesisBuildForm";
import { SectionLink, useScreenParams } from "./screen";
import { watchItems } from "./watch";

/**
 * 알기 탭: 이 사람을 대하는 법(PortraitSection) → 성향 6축 카드(TraitCards, [근거 보기] = `?axis=` 옆 패널), 내 판단(마지막 점검 결과) → `?judgment=` 옆 패널.
 * 성향 섹션 동작 "피드백 초안" → `?feedback=1` 시트(승인한 근거로 SBI 초안).
 * 근거가 하나도 없으면 "아직 근거가 없어요" [면담 준비].
 * 맨 아래 '더 지켜볼 것' = 근거가 1~2개뿐이라 본문에서 뺀 판단(대하는 법·6축 요약·피드백 칩, 설계 결정 21).
 */
export function KnowTab({ memberId, axes }: { memberId: string; axes: UseQueryResult<AxisCard[]> }) {
  const t = useT();
  const enc = encodeURIComponent(memberId);
  if (axes.isPending) { return <div aria-busy="true" aria-label={t("members.traits")}><ListSkeleton rows={6} /></div>; }
  if (axes.isError) { return <ErrorState title={t("members.traits_load_failed", { error: errorMessage(axes.error) })} onRetry={() => void axes.refetch()} />; }
  const noEvidence = axes.data.every((a) => a.evidenceCount === 0);
  return (
    <>
      <PortraitSection memberId={memberId} axes={axes.data} />
      <Section title={t("members.ax.title")} description={t("members.ax.hint")} aria-label={t("members.traits")} action={(
        <span className="flex gap-1">
          <FeedbackLink disabled={noEvidence} />
          <SectionLink href={`/members/${enc}/summary`}>{t("members.summary_link")}</SectionLink>
        </span>
      )}>
        {noEvidence ? (
          <EmptyState title={t("members.no_evidence")}
            action={<Button asChild variant="secondary"><RouterLink href={`/members/${enc}/meetings/next`}>{t("members.meeting_prep")}</RouterLink></Button>} />
        ) : <TraitCards memberId={memberId} axes={axes.data} />}
      </Section>
      <Judgments memberId={memberId} axes={axes.data} />
      <PortraitWatch memberId={memberId} />
      <AxisOverlay memberId={memberId} axes={axes.data} />
      <FeedbackOverlay memberId={memberId} axes={axes.data} />
    </>
  );
}

/** 더 지켜볼 것(접힘) — 성향 표현을 다시 읽지 않고 캐시를 같이 쓴다. */
function PortraitWatch({ memberId }: { memberId: string }) {
  const q = useQuery({ queryKey: portraitKeys.one(memberId), queryFn: () => getPortrait(memberId) });
  const t = useT();
  if (!q.data) { return null; }
  const items = watchItems(q.data);
  return <WatchList items={items} title={t("members.portrait.watch_title", { count: items.length })} label={t("members.portrait.watch_aria")} />;
}

/** 섹션 동작 "피드백 초안"(`?feedback=1`) — 근거가 하나도 없으면 끈다. */
function FeedbackLink({ disabled }: { disabled: boolean }) {
  const t = useT();
  const { href } = useScreenParams();
  if (disabled) { return <Button variant="ghost" size="sm" disabled>{t("members.fb.title")}</Button>; }
  return <SectionLink href={href({ feedback: "1", axis: null, judgment: null })}>{t("members.fb.title")}</SectionLink>;
}

/**
 * 피드백 초안 시트 — [면담 기록에 넣기]는 진행 중·준비 중 면담의 자유 기록 끝에 저장하고 되돌리기 토스트.
 * 넣을 면담이 없으면 자동으로 만들지 않고(리드 결정) [복사]와 따로 누르는 [면담 준비 만들어 넣기]만 둔다.
 */
function FeedbackOverlay({ memberId, axes }: { memberId: string; axes: AxisCard[] }) {
  const { params, go } = useScreenParams();
  const queryClient = useQueryClient();
  const toast = useToast();
  const open = params.get("feedback") === "1" && !params.get("record");
  const meetings = useQuery({ queryKey: meetingKeys.list(memberId), queryFn: () => listMeetings(memberId), enabled: open });
  if (!open) { return null; }
  const noMeeting = meetings.data ? targetMeeting(meetings.data) === null : meetings.isError ? false : "loading" as const;
  const refresh = (meetingId: string) => Promise.all([
    queryClient.invalidateQueries({ queryKey: meetingKeys.one(meetingId) }),
    queryClient.invalidateQueries({ queryKey: meetingKeys.list(memberId) }),
    queryClient.invalidateQueries({ queryKey: scenarioKeys.prep(memberId) }),
  ]);
  const insert = async (text: string) => {
    const { meetingId, before } = await insertIntoNextMeeting(memberId, text, noMeeting === true);
    await refresh(meetingId);
    toast.undo(tNow("members.fb.inserted"), () => {
      void updateMeeting(meetingId, { rawNote: before }).then(() => refresh(meetingId))
        .catch(() => toast.show(tNow("members.undo_failed"), { tone: "danger" }));
    });
  };
  return <FeedbackDraftSheet memberId={memberId} axes={axes} onClose={() => go({ feedback: null }, true)} onInsert={insert} noMeeting={noMeeting} />;
}

/** 성향 옆 패널 — 기록 시트가 열려 있으면(같은 `axis` 키로 성향을 미리 고름) 패널은 닫아 둔다. */
function AxisOverlay({ memberId, axes }: { memberId: string; axes: AxisCard[] }) {
  const { params, href, go } = useScreenParams();
  const m = useAxisMutations(memberId);
  const toast = useToast();
  const axis = axes.find((a) => a.key === params.get("axis"));
  if (!axis || params.get("record")) { return null; }
  // 올린 뒤 결과 한 줄 + 되돌리기(정책 23 §4): "「인용」 — 주의할 점으로 올렸어요 [되돌리기]".
  const confirmCaution = (evidenceId: string) => {
    const quote = axis.evidence.find((e) => e.id === evidenceId)?.quote ?? "";
    m.confirm.mutate(evidenceId, {
      onSuccess: () => toast.undo(tNow("members.confirm_caution_done", { quote: clipQuote(quote) }), () => {
        m.unconfirm.mutate(evidenceId, { onError: () => toast.show(tNow("members.undo_failed"), { tone: "danger" }) });
      }),
    });
  };
  return (
    <AxisPanel axis={axis} busyEvidenceId={m.exclude.isPending ? m.exclude.variables?.evidenceId ?? null : m.confirm.isPending ? m.confirm.variables ?? null : null}
      recordHref={href({ record: "evidence", axis: axis.key })} onClose={() => go({ axis: null }, true)}
      onExclude={(evidenceId, excluded, reason) => m.exclude.mutate({ evidenceId, excluded, reason })} onConfirmCaution={confirmCaution}
      retire={retireActions(m.retire)}
      build={buildActions(m.build, axis.key)} />
  );
}

function useAxisMutations(memberId: string) {
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: teamKeys.axes(memberId) });
  // 빼기·되살리기 뒤 서버가 성향을 다시 만든다 — 성향도 다시 읽어 '다시 만들고 있어요'를 띄운다.
  const exclude = useMutation({
    mutationFn: (v: { evidenceId: string; excluded: boolean; reason?: string }) => setEvidenceExcluded(memberId, v.evidenceId, v.excluded, v.reason),
    onSuccess: () => Promise.all([refresh(), queryClient.invalidateQueries({ queryKey: portraitKeys.one(memberId) })]),
  });
  const retire = useMutation({
    mutationFn: (v: { hypothesisId: string; retired: boolean; reason?: string }) => setHypothesisRetired(memberId, v.hypothesisId, v.retired, v.reason),
    onSuccess: refresh,
  });
  const build = useMutation({ mutationFn: (v: HypothesisCreate) => addHypothesis(memberId, v), onSuccess: refresh });
  const confirm = useMutation({ mutationFn: (evidenceId: string) => confirmExplainedCaution(memberId, evidenceId), onSuccess: refresh });
  const unconfirm = useMutation({ mutationFn: (evidenceId: string) => undoConfirmExplainedCaution(memberId, evidenceId), onSuccess: refresh });
  return { exclude, retire, build, confirm, unconfirm };
}

/** 토스트에 넣는 인용은 한 줄에 들어가게 앞 24자만. */
function clipQuote(quote: string): string {
  return quote.length > 24 ? `${quote.slice(0, 24).trimEnd()}…` : quote;
}

function buildActions(build: ReturnType<typeof useAxisMutations>["build"], axisKey: string): BuildActions {
  return {
    busy: build.isPending,
    error: build.isError ? errorMessage(build.error) : null,
    onBuild: (input) => build.mutate({ ...input, axisKey }),
  };
}

function retireActions(retire: ReturnType<typeof useAxisMutations>["retire"]): RetireActions {
  return {
    busyId: retire.isPending ? retire.variables?.hypothesisId ?? null : null,
    error: retire.isError ? errorMessage(retire.error) : null,
    onRetire: (hypothesisId, reason) => retire.mutate({ hypothesisId, retired: true, reason }),
    onRevive: (hypothesisId) => retire.mutate({ hypothesisId, retired: false }),
  };
}

function judgmentsOf(axes: AxisCard[]): JudgmentRow[] {
  return axes.flatMap((a) => a.hypotheses.filter((h) => h.origin === "judgment").map((h) => ({ ...h, axisLabel: a.label })));
}

type Phase = "idle" | "masking" | "checking";

const PHASE_TEXT: Record<Exclude<Phase, "idle">, MessageKey> = { masking: "members.phase.masking", checking: "members.phase.checking" };

/** 내 판단 — 섹션 동작 "판단 점검"(AI, 진행 문구)·"내 판단 기록"(기록 시트). 행 → `?judgment=` 옆 패널. */
function Judgments({ memberId, axes }: { memberId: string; axes: AxisCard[] }) {
  const t = useT();
  const { params, href, go } = useScreenParams();
  const checks = useJudgmentChecks(memberId);
  const run = useRunCheck(memberId);
  const [phase, setPhase] = useState<Phase>("idle");
  const judgments = judgmentsOf(axes);
  const latest = checks.data?.latest ?? null;
  const start = () => {
    setPhase("masking");
    const timer = window.setTimeout(() => setPhase("checking"), 1200);
    run.mutate([], { onSettled: () => { window.clearTimeout(timer); setPhase("idle"); } });
  };
  const open = judgments.find((j) => j.id === params.get("judgment"));
  return (
    <Section title={t("members.judgment")}
      action={(
        <span className="flex gap-1">
          {/* 점검할 판단이 없으면 버튼을 두지 않는다 — 꺼진 버튼이 흐린 글자로 남아 눌러지지 않는 것처럼 보였다. */}
          {judgments.length > 0 ? <Button variant="ghost" size="sm" loading={run.isPending} onClick={start}>{t("members.judgment.check")}</Button> : null}
          <SectionLink href={href({ record: "judgment", axis: null, judgment: null })}>{t("members.judgment.record")}</SectionLink>
        </span>
      )}>
      <div className="flex flex-col gap-3">
        {phase !== "idle" ? <InlineMessage>{t(PHASE_TEXT[phase])}</InlineMessage> : null}
        <RunError error={run.error} busy={run.isPending} onRetry={start} />
        {judgments.length === 0 ? <EmptyState title={t("members.judgment.empty")} /> : (
          <List aria-label={t("members.judgment")}>
            {judgments.map((j) => {
              const result = resultOf(latest, j.id);
              const meta = [
                j.axisLabel, j.judging ? t("members.judging_tag") : null, result ? verdictCounts(result) : null,
                result && latest ? t("members.judgment.checked_on", { date: shortDate(latest.createdAt) }) : t("members.judgment.unchecked"),
              ];
              return (
                <ListRow key={j.id} href={href({ judgment: j.id, axis: null })} selected={open?.id === j.id}
                  title={j.statement} meta={meta.filter(Boolean).join(" · ")} />
              );
            })}
          </List>
        )}
      </div>
      {open && !params.get("record") ? <JudgmentPanel memberId={memberId} judgment={open} onClose={() => go({ judgment: null }, true)} /> : null}
    </Section>
  );
}
