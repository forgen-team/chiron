import { useQuery } from "@tanstack/react-query";
import { getMeeting, meetingKeys } from "@/src/shared/api/meetings";
import { getRehearsal, rehearsalKeys } from "@/src/shared/api/rehearsals";
import { getSlackMember, slackKeys } from "@/src/shared/api/slack";
import { kstSlashDay } from "@/src/pages/today/todayFormat";
import { Section, Skeleton } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { inlineLink } from "@/src/shared/ui/links";
import { LoadError } from "@/src/shared/ui/LoadState";
import { quoteRange, sourceText, type ReviewItem } from "./reviewModel";

/**
 * 오른쪽 원문 패널(시안 `originPanel`, 1024 이상): 고른 후보의 원문에서 인용을 <mark> 로.
 * 면담 = 면담 기록 원문, 연습 = 실제 반응, 슬랙 = 그 메시지의 '슬랙 #채널 · 날짜 · 원문 링크'(원문 글은 앱에 남기지 않는다).
 */
export function OriginPanel({ item }: { item: ReviewItem }) {
  const t = useT();
  return (
    <aside aria-label={t("review.origin")} className="lg:sticky lg:top-4">
      <Section variant="card" title={t("review.origin")} headingLevel={2}>
        <div className="flex flex-col gap-2 text-sm">
          <p className="text-xs text-fg-secondary">{item.c.memberName} · {sourceText(item)}</p>
          <OriginBody item={item} />
        </div>
      </Section>
    </aside>
  );
}

function OriginBody({ item }: { item: ReviewItem }) {
  if (item.kind === "state") { return <MeetingOrigin meetingId={item.c.meetingId} quote={item.c.quote} />; }
  const c = item.c;
  if (c.sourceKind === "rehearsal") { return <RehearsalOrigin rehearsalId={c.sourceId} quote={c.payload.quote} />; }
  if (c.sourceKind === "slack") { return <SlackOrigin memberId={c.memberId} candidateId={c.id} quote={c.payload.quote} />; }
  return <MeetingOrigin meetingId={c.sourceId} quote={c.payload.quote} start={c.payload.quoteStart} end={c.payload.quoteEnd} />;
}

function MeetingOrigin({ meetingId, quote, start, end }: { meetingId: string; quote: string; start?: number; end?: number }) {
  const t = useT();
  const q = useQuery({ queryKey: meetingKeys.one(meetingId), queryFn: () => getMeeting(meetingId) });
  if (q.isPending) { return <Loading />; }
  if (q.isError) { return <LoadError what={t("review.origin_what")} error={q.error} onRetry={() => void q.refetch()} />; }
  return <Marked text={q.data.meeting.rawNote ?? ""} quote={quote} start={start} end={end} />;
}

function RehearsalOrigin({ rehearsalId, quote }: { rehearsalId: string; quote: string }) {
  const t = useT();
  const q = useQuery({ queryKey: rehearsalKeys.one(rehearsalId), queryFn: () => getRehearsal(rehearsalId) });
  if (q.isPending) { return <Loading />; }
  if (q.isError) { return <LoadError what={t("review.origin_what")} error={q.error} onRetry={() => void q.refetch()} />; }
  return <Marked text={q.data.rehearsal.actualReaction ?? ""} quote={quote} />;
}

/** 슬랙: 기존 슬랙 후보 화면처럼 '슬랙 #채널 · 날짜 · 원문 링크' + 인용. 여러 메시지에 걸친 인용은 링크 없음. */
function SlackOrigin({ memberId, candidateId, quote }: { memberId: string; candidateId: string; quote: string }) {
  const t = useT();
  const q = useQuery({ queryKey: slackKeys.member(memberId), queryFn: () => getSlackMember(memberId) });
  if (q.isPending) { return <Loading />; }
  if (q.isError) { return <LoadError what={t("review.origin_what")} error={q.error} onRetry={() => void q.refetch()} />; }
  const origin = q.data.pulls.flatMap((p) => p.candidates).find((c) => c.id === candidateId)?.origin ?? null;
  return (
    <>
      {origin ? (
        <p className="text-xs text-fg-secondary">
          {t("review.slack_origin", { channel: origin.channel, day: kstSlashDay(origin.postedAt) })}
          <a href={origin.permalink} target="_blank" rel="noopener noreferrer" className={inlineLink}>{t("review.origin_link")}</a>
        </p>
      ) : <p className="text-xs text-fg-muted">{t("review.slack_multi")}</p>}
      <p className="whitespace-pre-wrap break-words text-fg"><mark>{quote}</mark></p>
    </>
  );
}

function Marked({ text, quote, start, end }: { text: string; quote: string; start?: number; end?: number }) {
  const range = quoteRange(text, quote, start, end);
  if (!range) {
    return (
      <>
        {text ? <p className="whitespace-pre-wrap break-words text-fg">{text}</p> : null}
        <p className="whitespace-pre-wrap break-words text-fg"><mark>{quote}</mark></p>
      </>
    );
  }
  const [s, e] = range;
  return (
    <p className="whitespace-pre-wrap break-words text-fg">
      {text.slice(0, s)}<mark>{text.slice(s, e)}</mark>{text.slice(e)}
    </p>
  );
}

function Loading() {
  const t = useT();
  return <div aria-busy="true" aria-label={t("review.origin")}><Skeleton lines={4} /></div>;
}
