import { useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { useClaudeStatus } from "@/src/app/ClaudeStatusBanner";
import { StateCandidateList } from "@/src/pages/state/StateCandidateList";
import { ApiError, errorMessage } from "@/src/shared/api/client";
import { meetingKeys, type Candidate, type Decision, type MeetingView } from "@/src/shared/api/meetings";
import { useMediaQuery } from "@/src/shared/lib/useMediaQuery";
import { Button, EmptyState, ListSkeleton, Section } from "@forgen-team/ui";
import { SaveError } from "@/src/shared/ui/SaveError";
import { useT } from "@/src/shared/i18n";
import { CandidateCard, CandidateStack } from "./CandidateCard";
import { pendingCount } from "./meetingSteps";

interface ReviewStepProps {
  view: MeetingView;
  axisLabel: (key: string) => string;
  /** 고쳐서 승인에서 고를 수 있는 성향(AI 가 가장 가까운 축에 붙인 후보를 사람이 고친다) */
  axisOptions?: { value: string; label: string }[];
  extracting: boolean;
  /** 마지막 뽑기 오류 — AI 꺼짐·응답 실패(보류·중단은 hold 로 따로) */
  extractError: unknown;
  /** 전송 보류·중단 안내. 저장된 보류라 새로 고쳐도 남는다. */
  hold?: ReactNode;
  busyId: string | null;
  decideError: string | null;
  onExtract: () => void;
  onReextract: () => void;
  onConfirmJoins: () => void;
  onDecide: (candidateId: string, d: Decision) => void;
  onShowInNote: (quote: string) => void;
  /** 메모가 없을 때 진행(함께 보는 메모)으로 */
  onGoRun: () => void;
}

/**
 * 후속의 "근거로 남길까요?"(남긴 것만 근거가 돼요): 이 1:1 의 근거 후보·상태 후보 — 근거 후보 화면과 같은 부품(CandidateCard·StateCandidateList).
 * 뽑기 전이면 [후보 뽑기], 폰은 한 장씩. 다음 1:1 날짜는 후속 오른쪽에서 정한다.
 */
export function ReviewStep(props: ReviewStepProps) {
  const t = useT();
  const m = props.view.meeting;
  const extracted = !props.extracting && m.extractionState === "done";
  return (
    <Section title={t("meetings.oo.keep")} description={t("meetings.oo.keep_hint")}
      action={extracted && !props.extractError ? <Button variant="ghost" size="sm" onClick={props.onReextract}>{t("meetings.suggest_again_all")}</Button> : undefined}>
      <ReviewContent {...props} />
    </Section>
  );
}

function ReviewContent(props: ReviewStepProps) {
  const t = useT();
  const { view, extracting, extractError, hold, onExtract, onGoRun } = props;
  const status = useClaudeStatus();
  const m = view.meeting;
  const state = m.extractionState;
  const notRecorded = m.status === "planned" || !(m.rawNote ?? "").trim();
  if (extracting || state === "pending") {
    return <div aria-busy="true" aria-label={t("meetings.suggesting")}><ListSkeleton rows={3} /></div>;
  }
  if (notRecorded && (state === null || state === "none")) {
    return <EmptyState title={t("meetings.none_yet")} action={<Button onClick={onGoRun}>{t("meetings.to_record")}</Button>} />;
  }
  // 화면 위 Claude 배너가 이미 이유를 말하고 있으면 본문은 다음 행동만(같은 문장 두 번 X, r4 B3-8)
  const bannerSaysWhy = Boolean(status.data && !status.data.demo && !status.data.claude.ready);
  const failure = extractFailure(extractError, state, t, bannerSaysWhy);
  if (failure) {
    return <EmptyState title={failure.title} description={failure.description} action={<Button onClick={onExtract}>{t("meetings.suggest_again")}</Button>} />;
  }
  if (state === null || state === "none") {
    // 보류됐으면 "아직 안 뽑음"이 아니라 왜 멈췄는지와 다시 뽑기(안내 안의 버튼)를 보인다.
    return hold ? <>{hold}</> : <EmptyState title={t("meetings.not_suggested")} action={<Button variant="secondary" onClick={onExtract}>{t("meetings.suggest")}</Button>} />;
  }
  return (
    <div className="flex flex-col gap-4">
      {hold}
      <ReviewBody {...props} />
    </div>
  );
}

/** AI 꺼짐·응답 실패: 저장은 됐고 후보만 못 뽑았다(상태). */
function extractFailure(error: unknown, state: MeetingView["meeting"]["extractionState"], t: ReturnType<typeof useT>, bannerSaysWhy: boolean): { title: string; description?: string } | null {
  if (error instanceof ApiError && error.code === "GENERATION_UNAVAILABLE") {
    return { title: t("meetings.no_ai"), description: bannerSaysWhy ? t("meetings.no_ai_next") : errorMessage(error) };
  }
  if (error) { return { title: t("meetings.suggest_failed"), description: errorMessage(error) }; }
  if (state === "failed") { return { title: t("meetings.suggest_failed") }; }
  return null;
}

function ReviewBody(props: ReviewStepProps) {
  const t = useT();
  const { view } = props;
  const pending = view.candidates.filter((c) => c.state === "pending");
  // 민감 후보는 서버가 기본으로 버린다(판단한 적 없음 = decidedAt 없음) — 접어 두고 필요하면 되살려 승인.
  const sensitive = view.candidates.filter((c) => c.state === "discarded" && !c.decidedAt);
  const decided = view.candidates.filter((c) => c.state !== "pending" && !(c.state === "discarded" && !c.decidedAt));
  const joined = view.notes.joined ?? [];
  const allChecked = pendingCount(view) === 0;
  const empty = view.candidates.length + view.stateCandidates.length === 0;
  return (
    <div className="flex flex-col gap-4">
      {joined.length > 0 && !view.notes.joinedAck ? <JoinsNotice joined={joined} onConfirm={props.onConfirmJoins} /> : null}
      <SaveError message={props.decideError} />
      {allChecked ? <EmptyState title={empty ? t("meetings.no_new") : t("meetings.all_checked")} /> : null}
      {pending.length > 0 ? <PendingCards {...props} list={pending} /> : null}
      <StateCandidates view={view} />
      {sensitive.length > 0 ? (
        <details className="text-sm">
          <summary className="min-h-touch cursor-pointer py-2 text-fg-secondary">{t("meetings.sensitive_count", { count: sensitive.length })}</summary>
          <Cards {...props} list={sensitive} />
        </details>
      ) : null}
      {decided.length > 0 ? <Section headingLevel={3} title={t("meetings.checked", { count: decided.length })}><Cards {...props} list={decided} /></Section> : null}
    </div>
  );
}

/** 넓은 화면은 모두, 폰은 한 장씩(n/N · 이전·다음 후보). */
function PendingCards(props: ReviewStepProps & { list: Candidate[] }) {
  const t = useT();
  const wide = useMediaQuery("(min-width: 1024px)");
  const [index, setIndex] = useState(0);
  const { list } = props;
  if (wide || list.length === 1) { return <Cards {...props} list={list} />; }
  const i = Math.min(index, list.length - 1);
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm text-fg-secondary" aria-live="polite">{i + 1}/{list.length}</p>
      <Cards {...props} list={[list[i]]} />
      <div className="flex gap-2">
        {i > 0 ? <Button variant="ghost" onClick={() => setIndex(i - 1)}>{t("meetings.prev_candidate")}</Button> : null}
        {i < list.length - 1 ? <Button variant="ghost" onClick={() => setIndex(i + 1)}>{t("meetings.next_candidate")}</Button> : null}
      </div>
    </div>
  );
}

function Cards({ list, axisLabel, axisOptions, busyId, onDecide, onShowInNote }: ReviewStepProps & { list: Candidate[] }) {
  return (
    <CandidateStack>
      {list.map((c) => (
        <CandidateCard key={c.id} candidate={c} axisLabel={axisLabel(c.payload.axisKey)} axisOptions={axisOptions} busy={busyId === c.id}
          onDecide={(d) => onDecide(c.id, d)} onShowInNote={onShowInNote} />
      ))}
    </CandidateStack>
  );
}

/** pseudo 의 surname_joined: 성+이름을 같은 사람으로 보고 바꿨다 — 다른 사람일 수 있어 확인받는다. */
function JoinsNotice({ joined, onConfirm }: { joined: MeetingView["notes"]["joined"]; onConfirm: () => void }): ReactNode {
  const t = useT();
  return (
    <div role="note" className="flex flex-col gap-2 border border-line bg-warning-subtle p-3 text-sm text-fg">
      <p>{t("meetings.joins")}</p>
      <ul className="list-inside list-disc">
        {joined.map((j) => <li key={j.text + j.token}>{t("meetings.joins_line", { text: j.text, name: j.display })}</li>)}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" onClick={onConfirm}>{t("meetings.joins_ok")}</Button>
        <Button asChild variant="ghost"><Link to="/settings/pseudonyms">{t("meetings.joins_split")}</Link></Button>
      </div>
    </div>
  );
}

/** 상태 후보: 성향이 아닌 상태 + 인용만(단계는 사용자가 정한다). 승인해야 상태 체크가 된다(S6.5-2). */
function StateCandidates({ view }: { view: MeetingView }) {
  const queryClient = useQueryClient();
  const refresh = () => void queryClient.invalidateQueries({ queryKey: meetingKeys.one(view.meeting.id), exact: true });
  return <StateCandidateList memberId={view.meeting.memberId} candidates={view.stateCandidates} onDecided={refresh} />;
}
