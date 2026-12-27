import { useEffect, useRef, useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import type { PrepResult } from "@/src/shared/api/scenarios";
import { activityLine } from "@/src/shared/api/activity";
import type { MeetingItem, MeetingView } from "@/src/shared/api/meetings";
import type { MeetingTalk } from "@/src/shared/api/meetingTalk";
import type { AxisCard, Member } from "@/src/shared/api/team";
import type { TypeRatio } from "@/src/shared/api/work";
import { Button, Section, Skeleton, TextField } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SourceMark } from "@/src/shared/ui/SourceMark";
import { useT } from "@/src/shared/i18n";
import type { ItemPatch } from "./meetingActions";
import { shortDay } from "./meetingSteps";
import { LastPromises } from "./MeetingPromises";
import { LearnSection, usePrepMutations, usePrepRowActions } from "./PrepLearn";
import { PrepMore } from "./PrepMore";
import type { TalkMutations } from "./talkActions";
import { FilledLine, MemberTopics, TalkList } from "./TalkTopics";

interface OneOnOnePrepProps {
  member: Member;
  view: MeetingView;
  /** 이 면담이 그 팀원의 준비 중인 면담이면 그 준비(고치기 가능), 아니면 null(읽기만) */
  prep: PrepResult | null;
  prepLoading: boolean;
  axes: AxisCard[];
  ratios: TypeRatio[];
  talk: UseQueryResult<MeetingTalk>;
  talkM: TalkMutations;
  onItem: (item: MeetingItem, patch: ItemPatch) => void;
  onStart: () => void;
}

/** 나만 보는 메모를 저장하기까지 기다리는 시간(입력을 멈춘 뒤). */
const PRIVATE_SAVE_MS = 800;
const PRIVATE_MAX = 20000;

/**
 * ① 준비(시안 v5 oneonone prep): 위 채운 곳 한 줄, 왼쪽 지난번 약속·팀원 안건·이야기할 것, 오른쪽 알아 갈 것·그 사이·나만 보는 메모·[1:1 시작].
 * 시안에 없는 기존 화면(면담 날짜·면담 전까지 볼 것·추정·지난 면담·상태·연습·피드백 초안)은 맨 아래 접힌 "더 보기".
 * 지난번 약속은 있을 때만 그린다(빈 화면을 보이지 않는다).
 */
export function OneOnOnePrep({ member, view, prep, prepLoading, axes, ratios, talk, talkM, onItem, onStart }: OneOnOnePrepProps) {
  const t = useT();
  const [params] = useSearchParams();
  const signal = params.get("signal") ?? "";
  const prepM = usePrepMutations(member.id, view.meeting.id, signal);
  const actions = usePrepRowActions(prepM, view);
  const planned = view.meeting.status === "planned";
  const editable = view.meeting.status !== "recorded";
  const talkError = talk.isError ? <LoadError error={talk.error} what={t("meetings.oo.talk_what")} onRetry={() => void talk.refetch()} /> : null;
  const talkLoading = talk.isPending && !talk.isError
    ? <div aria-busy="true" aria-label={t("common.loading")} className="flex flex-col gap-6"><Skeleton lines={3} /><Skeleton lines={4} /></div>
    : null;
  return (
    <div className="flex flex-col gap-6">
      {talk.data ? <FilledLine talk={talk.data} /> : null}
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_21rem]">
        <div className="flex min-w-0 flex-col gap-6">
          {talkError ?? talkLoading}
          {talk.data ? <LastPromises memberId={member.id} meetingId={view.meeting.id} since={talk.data.since} /> : null}
          {talk.data ? <MemberTopics talk={talk.data} m={talkM} editable={editable} /> : null}
          {talk.data ? <TalkList talk={talk.data} m={talkM} editable={editable} /> : null}
        </div>
        <div className="flex min-w-0 flex-col gap-6">
          <LearnSection view={view} prep={prep} prepLoading={prepLoading} axes={axes} signal={signal} m={prepM} actions={actions} />
          {talk.data ? <SinceList talk={talk.data} /> : null}
          {talk.data ? <PrivateNote key={view.meeting.id} talk={talk.data} m={talkM} /> : null}
          {planned ? <Button variant="primary" className="w-full" onClick={onStart}>{t("meetings.oo.start")}</Button> : null}
        </div>
      </div>
      <PrepMore member={member} view={view} prep={prep} axes={axes} ratios={ratios} actions={prep?.prep ? actions : undefined} onItem={onItem} />
    </div>
  );
}

/** 그 사이 {지난 1:1}: PR 머지·열림, Jira 상태(서버가 고른 줄, 최신순). */
function SinceList({ talk }: { talk: MeetingTalk }) {
  const t = useT();
  return (
    <Section title={talk.since ? t("meetings.oo.since", { day: shortDay(talk.since) }) : t("meetings.oo.since_30")}>
      {talk.sinceItems.length > 0 ? (
        <ul className="flex flex-col text-sm">
          {talk.sinceItems.map((it, i) => (
            <li key={`${it.at}-${i}`} className="flex items-start gap-3 border-t border-line py-2 first:border-t-0">
              <SourceMark kind={it.source} />
              {it.url
                ? <a href={it.url} target="_blank" rel="noopener noreferrer" className="min-w-0 flex-1 text-fg hover:underline">{activityLine(it)}</a>
                : <span className="min-w-0 flex-1 text-fg">{activityLine(it)}</span>}
            </li>
          ))}
        </ul>
      ) : <p className="py-2 text-sm text-fg-muted">{t("meetings.oo.since_none")}</p>}
    </Section>
  );
}

/**
 * 나만 보는 메모(🔒 나만 봐요): 입력을 멈추면(또는 칸을 벗어나면) 저장한다. 정리·약속·근거·AI 어디에도 들어가지 않는다.
 * 저장 전에 화면을 떠나면 그때 저장한다.
 */
function PrivateNote({ talk, m }: { talk: MeetingTalk; m: TalkMutations }) {
  const t = useT();
  const [value, setValue] = useState(talk.privateNote ?? "");
  const saved = useRef(talk.privateNote ?? "");
  const latest = useRef(value);
  const timer = useRef<number | null>(null);
  // 떠날 때(정리 함수)도 지금 mutate 를 부르도록 매 렌더 새로 둔다.
  const saveRef = useRef<(note: string) => void>(() => undefined);
  saveRef.current = (note: string) => {
    if (note === saved.current) { return; }
    const before = saved.current;
    saved.current = note;
    m.privateNote.mutate(note, { onError: () => { saved.current = before; } });
  };
  const flush = () => {
    if (timer.current !== null) { window.clearTimeout(timer.current); timer.current = null; }
    saveRef.current(latest.current);
  };
  useEffect(() => () => { if (timer.current !== null) { window.clearTimeout(timer.current); saveRef.current(latest.current); } }, []);
  const onChange = (next: string) => {
    setValue(next);
    latest.current = next;
    if (timer.current !== null) { window.clearTimeout(timer.current); }
    timer.current = window.setTimeout(() => { timer.current = null; saveRef.current(latest.current); }, PRIVATE_SAVE_MS);
  };
  const status = m.privateNote.isPending ? t("meetings.oo.saving")
    : m.privateNote.isSuccess && value === saved.current ? t("meetings.oo.saved") : "";
  return (
    <Section title={t("meetings.oo.private")} action={<span className="inline-flex items-center gap-2 text-xs text-fg-secondary"><span aria-hidden="true">🔒</span>{t("meetings.oo.private_lock")}</span>}>
      <div className="flex flex-col gap-1" aria-busy={m.privateNote.isPending || undefined}>
        <TextField multiline label={<span className="sr-only">{t("meetings.oo.private")}</span>} placeholder={t("meetings.oo.private_placeholder")}
          value={value} onValueChange={({ value: next }) => onChange(next)} textareaProps={{ rows: 5, maxLength: PRIVATE_MAX, onBlur: flush }} />
        <p role="status" className="min-h-5 text-xs text-fg-muted">{status}</p>
        {m.privateNote.isError ? <SaveError error={m.privateNote.error} /> : null}
      </div>
    </Section>
  );
}
