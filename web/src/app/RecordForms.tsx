import { useEffect, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { fromISODay, toISODay, Skeleton, type CalendarDay } from "@forgen-team/ui";
import { DayField } from "@/src/shared/ui/DayField";
import { EvidenceForm } from "@/src/pages/members/EvidenceForm";
import { JudgmentForm } from "@/src/pages/members/JudgmentForm";
import { todayInput } from "@/src/pages/members/labels";
import { InterventionForm } from "@/src/pages/state/InterventionForm";
import { StateCheckForm } from "@/src/pages/state/StateCheckForm";
import { errorMessage } from "@/src/shared/api/client";
import { addJudgment, judgmentKeys } from "@/src/shared/api/judgment";
import { createMeeting, meetingKeys } from "@/src/shared/api/meetings";
import { reviewKeys } from "@/src/shared/api/review";
import { todayKeys } from "@/src/shared/api/signals";
import { stateKeys } from "@/src/shared/api/state";
import { addEvidence, getAxes, teamKeys, type AxisCard } from "@/src/shared/api/team";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";

export type RecordKind = "meeting" | "evidence" | "judgment" | "state" | "action";

/** 시트의 종류 목록(순서 고정) · 폼 제목 · 저장 버튼 · 저장 토스트 — 사전 키(done 이 없으면 토스트 없음). */
export const RECORD_KINDS: { key: RecordKind; label: MessageKey; submit: MessageKey; done?: MessageKey }[] = [
  { key: "meeting", label: "app.record.meeting", submit: "app.record.meeting_submit" },
  { key: "evidence", label: "app.record.evidence", submit: "app.record.evidence_submit", done: "app.record.evidence_done" },
  { key: "judgment", label: "app.record.judgment", submit: "app.record.judgment_submit", done: "app.record.judgment_done" },
  { key: "state", label: "app.record.state", submit: "app.record.state_submit", done: "app.record.state_done" },
  { key: "action", label: "app.record.action", submit: "app.record.action_submit", done: "app.record.action_done" },
];

/** 기록한 뒤 그 팀원·오늘·후보 화면이 새 값을 보도록 관련 query 를 무효화한다(기다리지 않는다). */
function invalidateRecorded(queryClient: QueryClient, memberId: string) {
  const keys = [
    teamKeys.axes(memberId), teamKeys.member(memberId), teamKeys.members, judgmentKeys.summary(memberId), judgmentKeys.checks(memberId),
    stateKeys.member(memberId), meetingKeys.list(memberId), todayKeys.all, reviewKeys.all,
  ];
  for (const queryKey of keys) { void queryClient.invalidateQueries({ queryKey }); }
}

/** 저장 중 여부를 시트 푸터에 알린다(폼이 사라지면 꺼짐). */
function useReportBusy(pending: boolean, onBusyChange: (busy: boolean) => void) {
  useEffect(() => {
    onBusyChange(pending);
    return () => onBusyChange(false);
  }, [pending, onBusyChange]);
}

interface RecordFormProps {
  kind: RecordKind;
  memberId: string;
  /** 성향 미리 고르기(?axis=). 근거·내 판단에만 쓴다. */
  axis: string;
  formId: string;
  onBusyChange: (busy: boolean) => void;
  /** 저장 성공 — 토스트 문구. 시트가 닫는다. */
  onDone: (message: string) => void;
  /** 면담 시작 — 만든 면담 id. 시트가 면담 기록 단계로 보낸다. */
  onMeeting: (meetingId: string) => void;
  onCancel: () => void;
}

/** 종류별 폼. 폼 자체는 제목·버튼 줄이 없고, 저장 버튼은 시트 푸터가 form 속성으로 제출한다. */
export function RecordForm({ kind, memberId, axis, formId, onBusyChange, onDone, onMeeting, onCancel }: RecordFormProps) {
  const queryClient = useQueryClient();
  const t = useT();
  const doneKey = RECORD_KINDS.find((k) => k.key === kind)?.done;
  const done = doneKey ? t(doneKey) : "";
  const finish = () => { invalidateRecorded(queryClient, memberId); onDone(done); };
  switch (kind) {
    case "evidence": return <EvidenceRecord memberId={memberId} axis={axis} formId={formId} onBusyChange={onBusyChange} onSaved={finish} />;
    case "judgment": return <JudgmentRecord memberId={memberId} axis={axis} formId={formId} onBusyChange={onBusyChange} onSaved={finish} />;
    case "state": return <StateCheckForm variant="sheet" formId={formId} memberId={memberId} sourceKind="observation" onBusyChange={onBusyChange} onSaved={finish} />;
    case "action": return <InterventionForm variant="sheet" formId={formId} memberId={memberId} onBusyChange={onBusyChange} onSaved={finish} onCancel={onCancel} />;
    case "meeting": return <MeetingRecord memberId={memberId} formId={formId} onBusyChange={onBusyChange} onCreated={(id) => { invalidateRecorded(queryClient, memberId); onMeeting(id); }} />;
  }
}

interface AxesRecordProps {
  memberId: string;
  axis: string;
  formId: string;
  onBusyChange: (busy: boolean) => void;
  onSaved: () => void;
}

/** 성향 목록을 불러온 뒤 render 에 넘긴다(근거·내 판단 공용). */
function WithAxes({ memberId, axis, children }: { memberId: string; axis: string; children: (axes: AxisCard[], initialAxis: string) => JSX.Element }) {
  const axes = useQuery({ queryKey: teamKeys.axes(memberId), queryFn: () => getAxes(memberId) });
  const t = useT();
  if (axes.isPending) { return <div aria-busy="true" aria-label={t("app.record.trait_list")}><Skeleton lines={4} /></div>; }
  if (axes.isError) { return <LoadError compact what={t("app.record.trait_list")} error={axes.error} onRetry={() => void axes.refetch()} retrying={axes.isFetching} />; }
  return children(axes.data, axes.data.some((a) => a.key === axis) ? axis : "");
}

function EvidenceRecord({ memberId, axis, formId, onBusyChange, onSaved }: AxesRecordProps) {
  const add = useMutation({ mutationFn: (input: Parameters<typeof addEvidence>[1]) => addEvidence(memberId, input), onSuccess: onSaved });
  useReportBusy(add.isPending, onBusyChange);
  return (
    <WithAxes memberId={memberId} axis={axis}>
      {(axes, initialAxis) => (
        <EvidenceForm formId={formId} axes={axes} initialAxis={initialAxis}
          error={add.isError ? errorMessage(add.error) : null} onSubmit={(input) => add.mutate(input)} />
      )}
    </WithAxes>
  );
}

function JudgmentRecord({ memberId, axis, formId, onBusyChange, onSaved }: AxesRecordProps) {
  const judge = useMutation({ mutationFn: (input: Parameters<typeof addJudgment>[1]) => addJudgment(memberId, input), onSuccess: onSaved });
  useReportBusy(judge.isPending, onBusyChange);
  return (
    <WithAxes memberId={memberId} axis={axis}>
      {(axes, initialAxis) => (
        <JudgmentForm variant="sheet" formId={formId} axes={axes} initialAxis={initialAxis} busy={judge.isPending}
          error={judge.isError ? errorMessage(judge.error) : null} onSubmit={(input) => judge.mutate(input)} onCancel={() => undefined} />
      )}
    </WithAxes>
  );
}

interface MeetingRecordProps {
  memberId: string;
  formId: string;
  onBusyChange: (busy: boolean) => void;
  onCreated: (meetingId: string) => void;
}

/** 면담 기록(준비 없이 한 면담): 면담한 날만 고르면 빈 기록의 면담을 만들고 기록 단계로 간다. */
function MeetingRecord({ memberId, formId, onBusyChange, onCreated }: MeetingRecordProps) {
  const [day, setDay] = useState<CalendarDay | undefined>(() => fromISODay(todayInput()));
  const [problem, setProblem] = useState<string | null>(null);
  const t = useT();
  const create = useMutation({
    mutationFn: (heldAt: string) => createMeeting(memberId, { heldAt, rawNote: "" }),
    onSuccess: (meeting) => onCreated(meeting.id),
  });
  useReportBusy(create.isPending, onBusyChange);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!day) { setProblem(t("app.record.meeting_day_missing")); return; }
    setProblem(null);
    create.mutate(toISODay(day));
  };
  return (
    <form id={formId} aria-label={t("app.record.meeting")} onSubmit={submit} className="flex flex-col gap-4">
      <DayField label={t("app.record.meeting_day")} required value={day ? toISODay(day) : ""} onChange={(v) => setDay(v ? fromISODay(v) : undefined)} />
      <SaveError message={problem} />
      <SaveError error={create.error} />
    </form>
  );
}
