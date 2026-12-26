import { useQuery } from "@tanstack/react-query";
import { Badge, Section } from "@forgen-team/ui";
import { PromiseAddForm, STATE_TONE, useLinkText, useStateText } from "@/src/pages/members/Promises";
import { listMemberPromises, promiseKeys, type TeamPromise } from "@/src/shared/api/promises";
import { t as tt, useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SourceMark, type SourceMarkKind } from "@/src/shared/ui/SourceMark";
import { shortDay } from "./meetingSteps";

/**
 * 1:1 의 약속(v5 ⑤ + ⑥): 준비 "지난번 약속", 진행 "약속"(이번 1:1 에서 한 약속 + 새 약속), 후속 "따라갈 것".
 * 약속은 팀원 약속 탭·약속 구역과 같은 목록(promiseKeys.member)을 읽는다 — 1:1 에서 적으면 그쪽에도 바로 보인다.
 */

export function useMemberPromises(memberId: string) {
  return useQuery({ queryKey: promiseKeys.member(memberId), queryFn: () => listMemberPromises(memberId) });
}

/** 지난번 약속: 다른 1:1·탭에서 적은 약속 중 아직 안 끝난 것과, 지난 1:1 뒤에 끝난 것. */
export function lastPromises(list: readonly TeamPromise[], meetingId: string, since: string | null): TeamPromise[] {
  return list.filter((p) => p.meetingId !== meetingId && (p.state !== "done" || (since !== null && p.doneAt !== null && p.doneAt >= since)));
}

/** 이번 1:1 에서 한 약속. */
export function madeHere(list: readonly TeamPromise[], meetingId: string): TeamPromise[] {
  return list.filter((p) => p.meetingId === meetingId);
}

/** 진행의 안건에 오르는 약속: 다음 1:1 로 넘긴(carried) 것 중 아직 안 끝난 것(이번 1:1 에서 만든 것은 빼고). */
export function agendaPromises(list: readonly TeamPromise[], meetingId: string): TeamPromise[] {
  return list.filter((p) => p.carriedAt !== null && p.state !== "done" && p.meetingId !== meetingId);
}

function promiseMark(p: TeamPromise): SourceMarkKind {
  return p.link ? p.link.source : "m";
}

function whoText(p: TeamPromise): string {
  return p.owner === "lead" ? tt("members.promise.yours") : tt("meetings.oo.promise_of", { name: p.memberName });
}

/** 팀원에게 보낼 정리의 약속 줄: "- 누구: 내용 (12/9까지)". */
export function recapPromiseLines(list: readonly TeamPromise[]): string[] {
  return list.map((p) => tt("meetings.oo.recap_promise", {
    who: p.owner === "lead" ? tt("members.promise.owner_me") : p.memberName,
    text: p.text,
    due: p.dueOn ? tt("meetings.oo.recap_due", { date: shortDay(p.dueOn) }) : "",
  }));
}

function PromiseLine({ p }: { p: TeamPromise }) {
  const stateText = useStateText();
  const linkText = useLinkText();
  return (
    <li className="flex items-start gap-3 border-t border-line py-2 first:border-t-0">
      <SourceMark kind={promiseMark(p)} />
      <div className="min-w-0 flex-1">
        <p className="break-words text-sm text-fg">{p.text}</p>
        <p className="text-xs text-fg-secondary">{p.link ? `${whoText(p)} · ${linkText(p)}` : whoText(p)}</p>
      </div>
      <span className="shrink-0"><Badge tone={STATE_TONE[p.state]}>{stateText(p)}</Badge></span>
    </li>
  );
}

/** ① 준비 "지난번 약속"(Jira·코드 호스트 상태) — 없으면 섹션을 그리지 않는다. */
export function LastPromises({ memberId, meetingId, since }: { memberId: string; meetingId: string; since: string | null }) {
  const t = useT();
  const q = useMemberPromises(memberId);
  if (q.isError) { return <LoadError error={q.error} what={t("meetings.oo.last_promises")} onRetry={() => void q.refetch()} />; }
  const rows = q.data ? lastPromises(q.data, meetingId, since) : [];
  if (rows.length === 0) { return null; }
  return (
    <Section title={t("meetings.oo.last_promises")} description={t("meetings.oo.last_promises_hint")}>
      <ul aria-label={t("meetings.oo.last_promises")} className="flex flex-col">
        {rows.map((p) => <PromiseLine key={p.id} p={p} />)}
      </ul>
    </Section>
  );
}

/** ② 진행 "약속": 이번 1:1 에서 한 약속 + 새 약속(만든 1:1 = 이 면담). */
export function RunPromises({ memberId, memberName, meetingId, editable }: { memberId: string; memberName: string; meetingId: string; editable: boolean }) {
  const t = useT();
  const q = useMemberPromises(memberId);
  const rows = q.data ? madeHere(q.data, meetingId) : [];
  return (
    <Section title={t("meetings.oo.promises")} description={t("meetings.oo.promises_hint")}>
      <div className="flex flex-col gap-4">
        {q.isError ? <LoadError error={q.error} what={t("meetings.oo.promises")} onRetry={() => void q.refetch()} /> : null}
        {rows.length > 0 ? (
          <ul aria-label={t("meetings.oo.promises")} className="flex flex-col">
            {rows.map((p) => <PromiseLine key={p.id} p={p} />)}
          </ul>
        ) : q.data ? <p className="text-sm text-fg-muted">{t("meetings.oo.promises_none")}</p> : null}
        {editable ? <PromiseAddForm memberId={memberId} memberName={memberName} meetingId={meetingId} /> : null}
      </div>
    </Section>
  );
}

/** ③ 후속 "따라갈 것": 이번 1:1 에서 한 약속 중 안 끝난 것 — 없으면 섹션을 그리지 않는다. */
export function TrackPromises({ promises }: { promises: readonly TeamPromise[] }) {
  const t = useT();
  const rows = promises.filter((p) => p.state !== "done");
  if (rows.length === 0) { return null; }
  return (
    <Section title={t("meetings.oo.track")} description={t("meetings.oo.track_hint")}>
      <ul aria-label={t("meetings.oo.track")} className="flex flex-col">
        {rows.map((p) => <PromiseLine key={p.id} p={p} />)}
      </ul>
    </Section>
  );
}
