import type { ReactNode } from "react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { PrepSchedule } from "@/src/pages/prep/PrepSchedule";
import type { MeetingView } from "@/src/shared/api/meetings";
import type { MeetingTalk } from "@/src/shared/api/meetingTalk";
import { getPrep, scenarioKeys } from "@/src/shared/api/scenarios";
import { Button, Section, Skeleton, useToast } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { useT } from "@/src/shared/i18n";
import { GrowthKeep } from "./GrowthKeep";
import { carryTopics, recapText } from "./talkLines";
import { madeHere, recapPromiseLines, TrackPromises, useMemberPromises } from "./MeetingPromises";
import { CarryList } from "./TalkTopics";

interface OneOnOneFollowProps {
  view: MeetingView;
  /** 근거로 남길까요?(ReviewStep — 뽑기·보류 상태를 가진 화면이 만든다) */
  review: ReactNode;
  /** 함께 보는 메모(저장 전 초안 포함) — 정리에 들어가는 유일한 메모 */
  sharedNote: string;
  talk: UseQueryResult<MeetingTalk>;
  closeLabel: string;
  onClose: () => void;
  closing: boolean;
  /** 저장·닫기 오류 */
  notice: ReactNode;
}

/**
 * ③ 후속(시안 v5 oneonone follow): 왼쪽 근거로 남길까요?·팀원에게 보낼 정리, 오른쪽 따라갈 것(이번 1:1 의 약속)·다음 1:1 로 넘어가요·다음 1:1·[저장하고 마치기].
 */
export function OneOnOneFollow({ view, review, sharedNote, talk, closeLabel, onClose, closing, notice }: OneOnOneFollowProps) {
  const t = useT();
  const carry = talk.data ? carryTopics(talk.data) : [];
  const promises = useMemberPromises(view.meeting.memberId);
  const made = madeHere(promises.data ?? [], view.meeting.id);
  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_21rem]">
      <div className="flex min-w-0 flex-col gap-6">
        {review}
        <GrowthKeep memberId={view.meeting.memberId} sharedNote={sharedNote} />
        {view.lastCall ? (
          <details className="text-sm">
            <summary className="min-h-touch cursor-pointer py-2 text-fg-secondary">{t("meetings.sent")}</summary>
            <pre className="mt-1 max-h-80 overflow-auto whitespace-pre-wrap border border-line bg-canvas-subtle p-3 text-xs text-fg">{view.lastCall.sentText || t("meetings.not_sent")}</pre>
          </details>
        ) : null}
        <Recap text={recapText(sharedNote, carry, recapPromiseLines(made))} />
      </div>
      <div className="flex min-w-0 flex-col gap-6">
        {talk.isError ? <LoadError error={talk.error} what={t("meetings.oo.talk_what")} onRetry={() => void talk.refetch()} /> : null}
        {talk.isPending && !talk.isError ? <div aria-busy="true" aria-label={t("common.loading")}><Skeleton lines={3} /></div> : null}
        <TrackPromises promises={made} />
        {talk.data ? <CarryList talk={talk.data} /> : null}
        {view.meeting.status === "planned" ? null : <NextOneOnOne memberId={view.meeting.memberId} />}
        {notice}
        <Button variant="primary" className="w-full" loading={closing} onClick={onClose}>{closeLabel}</Button>
      </div>
    </div>
  );
}

/** 팀원에게 보낼 정리(복사해서 직접 보내요 · chiron 은 보내지 않아요): 클립보드에만 넣는다. */
function Recap({ text }: { text: string }) {
  const t = useT();
  const toast = useToast();
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      toast.show(t("meetings.oo.copied"));
    } catch {
      toast.show(t("meetings.oo.copy_failed"), { tone: "danger" });
    }
  };
  return (
    <Section title={t("meetings.oo.recap")} description={t("meetings.oo.recap_hint")}
      action={<Button variant="secondary" size="sm" onClick={() => void copy()}>{t("meetings.oo.copy")}</Button>}>
      <pre aria-label={t("meetings.oo.recap")} className="whitespace-pre-wrap border border-line bg-canvas p-4 font-sans text-sm leading-relaxed text-fg">{text}</pre>
    </Section>
  );
}

/** 다음 1:1 날짜: 그 팀원의 준비 중인 1:1(마치기가 이미 만들었다)의 날짜 — 준비 화면과 같은 날짜 칸(PrepSchedule). */
function NextOneOnOne({ memberId }: { memberId: string }) {
  const t = useT();
  const prep = useQuery({ queryKey: scenarioKeys.prep(memberId), queryFn: () => getPrep(memberId) });
  const scheduledAt = prep.data?.prep?.scheduledAt ?? null;
  return (
    <Section title={t("meetings.oo.next")}>
      {prep.isError ? <LoadError error={prep.error} what={t("meetings.oo.next")} onRetry={() => void prep.refetch()} /> : null}
      {prep.isPending && !prep.isError ? <div aria-busy="true" aria-label={t("common.loading")}><Skeleton lines={1} /></div> : null}
      {prep.data ? <PrepSchedule key={scheduledAt ?? ""} memberId={memberId} scheduledAt={scheduledAt} calendar={prep.data.prep?.calendar} label={t("label.date")} /> : null}
    </Section>
  );
}
