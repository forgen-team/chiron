import { useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { listMeetings, meetingKeys, type Meeting } from "@/src/shared/api/meetings";
import { createRehearsal, listRehearsals, rehearsalKeys, type RehearsalSummary } from "@/src/shared/api/rehearsals";
import { getPrep, scenarioKeys } from "@/src/shared/api/scenarios";
import { Button, EmptyState, List, ListRow, ListSkeleton, Section, Sheet, TextField } from "@forgen-team/ui";
import { t as tNow, useT, type MessageKey } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { meetingDay, shortDate } from "./labels";
import { SectionLink, useScreenParams } from "./screen";

/**
 * 1:1 기록(1:1 탭 아래, 옛 대화 탭 주소 ?tab=talk): 다음 면담 · 연습 · 지난 면담. 신호(대화가 필요해 보여요)는 사람 탭의 요즘 변화(DriftSection).
 * 새 연습은 `?new=1` 시트.
 */
export function TalkTab({ memberId }: { memberId: string }) {
  const { params, go } = useScreenParams();
  const meetings = useQuery({ queryKey: meetingKeys.list(memberId), queryFn: () => listMeetings(memberId) });
  return (
    <>
      <NextMeeting memberId={memberId} meetings={meetings.data} loading={meetings.isPending} />
      <Practice memberId={memberId} />
      <PastMeetings memberId={memberId} meetings={meetings} />
      {params.get("new") === "1" ? <NewPracticeSheet memberId={memberId} onClose={() => go({ new: null }, true)} /> : null}
    </>
  );
}

const enc = encodeURIComponent;

/** 면담 날짜: 면담한 날 → 예정일 → 만든 날. */
function dayOf(m: Meeting): string {
  return m.heldAt ?? m.scheduledAt ?? m.createdAt;
}

function NextMeeting({ memberId, meetings, loading }: { memberId: string; meetings: Meeting[] | undefined; loading: boolean }) {
  const t = useT();
  const next = meetings?.find((m) => m.status === "planned");
  const prep = useQuery({ queryKey: scenarioKeys.prep(memberId), queryFn: () => getPrep(memberId), enabled: Boolean(next) });
  const p = prep.data?.prep;
  const prepared = Boolean(p && next && p.meetingId === next.id && p.questions.length + p.observations.length > 0);
  let body: ReactNode;
  if (loading) {
    body = <div aria-busy="true" aria-label={t("members.talk.next")}><ListSkeleton rows={1} /></div>;
  } else if (!next) {
    body = <EmptyState title={t("members.talk.no_next")} action={<Button asChild variant="secondary"><RouterLink href={`/members/${enc(memberId)}/meetings/next`}>{t("members.meeting_prep")}</RouterLink></Button>} />;
  } else {
    body = (
      <List aria-label={t("members.talk.next")}>
        <ListRow href={`/members/${enc(memberId)}/meetings/${enc(next.id)}?step=prep`}
          title={next.scheduledAt ? t("members.talk.meeting_on", { day: meetingDay(next.scheduledAt) }) : t("members.talk.no_date")}
          meta={t(prepared ? "members.talk.prepared" : "members.talk.not_prepared")} />
      </List>
    );
  }
  return <Section title={t("members.talk.next")} action={<SectionLink href={`/members/${enc(memberId)}/meetings/next`}>{t("members.meeting_prep")}</SectionLink>}>{body}</Section>;
}

/** 연습 상태 글자(대화): 결과 기록함 · 결과 기다림 · n/5 단계. */
function practiceStatus(r: RehearsalSummary): string {
  if (r.outcomeAt) { return tNow("members.talk.result_done"); }
  if (r.branchCount > 0) { return tNow("members.talk.result_waiting"); }
  return tNow("members.talk.step", { n: r.myPredictionAt ? 3 : 2 });
}

const waiting = (r: RehearsalSummary) => !r.outcomeAt && r.branchCount > 0;

function Practice({ memberId }: { memberId: string }) {
  const t = useT();
  const { href } = useScreenParams();
  const list = useQuery({ queryKey: rehearsalKeys.list, queryFn: listRehearsals });
  let body: ReactNode;
  if (list.isPending) {
    body = <div aria-busy="true" aria-label={t("app.title.practice")}><ListSkeleton rows={2} /></div>;
  } else if (list.isError) {
    body = <LoadError compact what={t("members.talk.practice_what")} error={list.error} onRetry={() => void list.refetch()} retrying={list.isFetching} />;
  } else {
    const mine = list.data.rehearsals.filter((r) => r.memberId === memberId);
    // 결과 기다리는 연습 먼저(그 안에서는 서버 순서 그대로).
    const sorted = [...mine.filter((r) => waiting(r)), ...mine.filter((r) => !waiting(r))];
    body = sorted.length === 0 ? <EmptyState title={t("members.talk.no_practice")} action={<Button asChild variant="secondary"><RouterLink href={href({ new: "1" })}>{t("members.talk.new_practice")}</RouterLink></Button>} /> : (
      <List aria-label={t("app.title.practice")}>
        {sorted.map((r) => (
          <ListRow key={r.id} href={`/members/${enc(memberId)}/practice/${enc(r.id)}${waiting(r) ? "?step=5" : ""}`}
            title={r.situation} meta={`${shortDate(r.createdAt)} · ${practiceStatus(r)}`} />
        ))}
      </List>
    );
  }
  return <Section title={t("app.title.practice")} action={<SectionLink href={href({ new: "1" })}>{t("members.talk.new_practice")}</SectionLink>}>{body}</Section>;
}

const PAST_STATUS: Record<Meeting["status"], MessageKey> = {
  planned: "members.talk.past.planned", held: "members.talk.past.held", recorded: "members.talk.past.recorded", skipped: "members.talk.past.skipped",
};

function pastMeta(m: Meeting): string {
  if (m.status === "held" && m.extractionState === "done") { return tNow("members.talk.past.reviewing"); }
  return tNow(PAST_STATUS[m.status]);
}

function PastMeetings({ memberId, meetings }: { memberId: string; meetings: UseQueryResult<Meeting[]> }) {
  const t = useT();
  let body: ReactNode;
  if (meetings.isPending) {
    body = <div aria-busy="true" aria-label={t("members.talk.past")}><ListSkeleton rows={2} /></div>;
  } else if (meetings.isError) {
    body = <LoadError compact what={t("members.talk.past_what")} error={meetings.error} onRetry={() => void meetings.refetch()} retrying={meetings.isFetching} />;
  } else {
    const past = meetings.data.filter((m) => m.status !== "planned").sort((a, b) => dayOf(b).localeCompare(dayOf(a)));
    body = past.length === 0 ? <EmptyState title={t("members.talk.no_past")} /> : (
      <List aria-label={t("members.talk.past")}>
        {past.map((m) => (
          <ListRow key={m.id} href={`/members/${enc(memberId)}/meetings/${enc(m.id)}?step=follow`} title={t("members.talk.meeting_on", { day: meetingDay(dayOf(m)) })} meta={pastMeta(m)} />
        ))}
      </List>
    );
  }
  return <Section title={t("members.talk.past")}>{body}</Section>;
}

/** 새 연습 시트(`?new=1`): 연습할 상황 → 연습 시작 → 그 연습으로 replace. */
function NewPracticeSheet({ memberId, onClose }: { memberId: string; onClose: () => void }) {
  const t = useT();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [situation, setSituation] = useState("");
  const create = useMutation({
    mutationFn: () => createRehearsal(memberId, situation.trim()),
    onSuccess: async (r) => {
      await queryClient.invalidateQueries({ queryKey: rehearsalKeys.list });
      navigate(`/members/${enc(memberId)}/practice/${enc(r.id)}`, { replace: true });
    },
  });
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={t("members.talk.new_practice")} desktop="dialog"
      footer={(
        <>
          <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="primary" loading={create.isPending} disabled={!situation.trim()} onClick={() => create.mutate()}>{t("members.talk.start_practice")}</Button>
        </>
      )}>
      <div className="flex flex-col gap-3">
        <TextField multiline label={t("members.talk.situation")} placeholder={t("members.talk.situation_example")} value={situation}
          onValueChange={({ value }) => setSituation(value)} textareaProps={{ maxLength: 500, rows: 3 }} />
        <SaveError error={create.error} />
      </div>
    </Sheet>
  );
}
