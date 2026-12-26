import { useState, type FormEvent, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { gapsText } from "@/src/shared/api/activity";
import type { TeamPromise } from "@/src/shared/api/promises";
import { getSlackStatus, slackKeys } from "@/src/shared/api/slack";
import { promiseCheckKey, topicCheckKey, type MeetingTalk, type Topic, type TopicSection } from "@/src/shared/api/meetingTalk";
import { Button, Checkbox, Section, TextField } from "@forgen-team/ui";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SourceMark } from "@/src/shared/ui/SourceMark";
import { useT } from "@/src/shared/i18n";
import { shortDay } from "./meetingSteps";
import type { TalkMutations } from "./talkActions";
import { agendaTopics, carryTopics, memberTopicFrom, topicHow, topicMark, topicWhy } from "./talkLines";

/** 이야깃거리 한 줄의 글자 수(서버 topicMaxText). */
const TOPIC_MAX = 300;

// 1:1 이야깃거리 부품(시안 v5 oneonone): 채운 곳 한 줄 · 팀원 안건 · 이야기할 것 · 안건 체크 · 다음 1:1 로 넘어가는 줄.
// 준비·진행·후속이 같은 줄 모양(.q: 번호 · 글 · 출처와 근거 · 꺼내는 법 · 동작)을 쓴다.

/** 시안 .filled: 슬랙 글 N개 · PR·리뷰 N개 · Jira 이슈 N개 · {지난 1:1} 이후 · 볼 수 없는 곳(연결 안 된 출처가 있으면 [연결 열기]). */
export function FilledLine({ talk }: { talk: MeetingTalk }) {
  const t = useT();
  const gaps = gapsText(talk.gaps);
  const connect = useNotConnected(talk.gaps);
  return (
    <p aria-label={t("meetings.oo.filled.label")}
      className="flex flex-wrap items-center gap-x-4 gap-y-2 border border-l-[3px] border-line border-l-accent bg-canvas px-4 py-3 text-sm text-fg-secondary">
      <span className="inline-flex items-center gap-2"><SourceMark kind="s" />{t("meetings.oo.filled.slack", { count: talk.filled.slack })}</span>
      <span className="inline-flex items-center gap-2"><SourceMark kind="g" />{t("meetings.oo.filled.github", { count: talk.filled.github })}</span>
      <span className="inline-flex items-center gap-2"><SourceMark kind="j" />{t("meetings.oo.filled.jira", { count: talk.filled.jira })}</span>
      <span className="text-fg-muted">{talk.since ? t("meetings.oo.filled.since", { day: shortDay(talk.since) }) : t("meetings.oo.filled.last30")}</span>
      {gaps ? (
        <span className="inline-flex flex-wrap items-center gap-x-3 gap-y-1 text-fg-muted lg:ml-auto">
          <span>{gaps}</span>
          {connect ? <Link to="/settings" className="text-fg-secondary underline hover:text-fg">{t("meetings.oo.filled.connect")}</Link> : null}
        </span>
      ) : null}
    </p>
  );
}

/**
 * 볼 수 없는 곳 가운데 '연결 안 됨'이 있는지(감사 r6 X7③) — 코드 호스트·Jira 가 꺼져 있거나 슬랙이 꺼져 있을 때.
 * slack_off 는 슬랙이 켜져 있어도 이 팀원에 슬랙 ID 가 없으면 오므로, 슬랙 설정이 실제로 꺼진 때만 센다(켜져 있으면 연결 단추를 보이지 않는다).
 */
function useNotConnected(gaps: readonly string[]): boolean {
  const slackGap = gaps.includes("slack_off");
  const slack = useQuery({ queryKey: slackKeys.status, queryFn: getSlackStatus, enabled: slackGap });
  if (gaps.includes("github_off") || gaps.includes("jira_off")) { return true; }
  return slackGap && slack.isSuccess && !slack.data.settings.enabled;
}

/** 이야깃거리 한 줄(시안 .q): 앞 표시 · 글 · 출처와 근거 · 꺼내는 법 · 오른쪽 동작. */
function TopicRow({ lead, topic, why, action }: { lead: ReactNode; topic: Topic; why: string; action?: ReactNode }) {
  const t = useT();
  const how = topicHow(topic);
  return (
    <li className="grid grid-cols-[1.5rem_minmax(0,1fr)_auto] gap-x-3 border-t border-line py-3 first:border-t-0">
      <span className="font-semibold tabular-nums text-accent-text" aria-hidden="true">{lead}</span>
      <div className="min-w-0">
        <p className="text-fg">{topic.text}</p>
        <p className="mt-1 flex flex-wrap items-center gap-2 text-xs text-fg-secondary">
          <SourceMark kind={topicMark(topic)} />
          {topic.url ? <a href={topic.url} target="_blank" rel="noopener noreferrer" className="hover:underline">{why}</a> : <span>{why}</span>}
        </p>
        {how ? (
          <p className="mt-1 flex gap-2 text-xs text-accent-text">
            <span aria-hidden="true">↳</span><span><span className="sr-only">{`${t("meetings.oo.how_label")}: `}</span>{how}</span>
          </p>
        ) : null}
      </div>
      <div className="flex items-start">{action}</div>
    </li>
  );
}

interface AddFormProps {
  section: TopicSection;
  label: string;
  placeholder: string;
  button: string;
  m: TalkMutations;
}

/** 줄 더하기(시안 .addrow): 입력칸 + [적기]/[더하기]. 더하는 동안 버튼이 돌고, 실패하면 아래에 이유. */
function TopicAddForm({ section, label, placeholder, button, m }: AddFormProps) {
  const [text, setText] = useState("");
  const busy = m.add.isPending && m.add.variables?.section === section;
  const failed = m.add.isError && m.add.variables?.section === section;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!text.trim() || busy) { return; }
    m.add.mutate({ section, text: text.trim() }, { onSuccess: () => setText("") });
  };
  return (
    <form aria-label={label} onSubmit={submit} className="flex flex-col gap-2 border-t border-line pt-3">
      <div className="flex items-end gap-2">
        <TextField className="min-w-0 flex-1" label={<span className="sr-only">{label}</span>} placeholder={placeholder} value={text}
          onValueChange={({ value }) => setText(value)} inputProps={{ maxLength: TOPIC_MAX }} />
        <Button type="submit" variant="secondary" size="sm" loading={busy} disabled={!text.trim()}>{button}</Button>
      </div>
      {failed ? <SaveError error={m.add.error} /> : null}
    </form>
  );
}

interface TopicsProps {
  talk: MeetingTalk;
  m: TalkMutations;
  /** 닫은(recorded) 1:1 은 읽기만 */
  editable: boolean;
}

/** 빼기 버튼(그 줄을 빼는 중이면 돈다). */
function RemoveButton({ topic, m, restore }: { topic: Topic; m: TalkMutations; restore?: boolean }) {
  const t = useT();
  const busy = m.remove.isPending && m.remove.variables?.topic.id === topic.id;
  const label = restore ? t("meetings.oo.restore") : t("meetings.oo.remove");
  return (
    <Button variant="ghost" size="sm" loading={busy} aria-label={`${label}: ${topic.text}`}
      onClick={() => m.remove.mutate({ topic, removed: !restore })}>{label}</Button>
  );
}

/** 팀원 안건(넘어왔거나 미리 들은 것): ↺ 넘어온 줄 · 아래 입력칸 [적기]. */
export function MemberTopics({ talk, m, editable }: TopicsProps) {
  const t = useT();
  const rows = talk.topics.filter((x) => x.section === "member" && !x.removed);
  return (
    <Section title={t("meetings.oo.member_topics")} description={t("meetings.oo.member_topics_hint")}>
      <div className="flex flex-col gap-1">
        {rows.length > 0 ? (
          <ul aria-label={t("meetings.oo.member_topics")}>
            {rows.map((x) => (
              <TopicRow key={x.id} topic={x} lead={x.fromMeetingId ? "↺" : "·"} why={memberTopicFrom(x)}
                action={editable ? <RemoveButton topic={x} m={m} /> : undefined} />
            ))}
          </ul>
        ) : <p className="py-2 text-sm text-fg-muted">{t("meetings.oo.member_none")}</p>}
        {editable ? (
          <TopicAddForm section="member" m={m} label={t("meetings.oo.member_add_label")} placeholder={t("meetings.oo.member_placeholder")} button={t("meetings.oo.member_add")} />
        ) : null}
        {m.remove.isError ? <SaveError error={m.remove.error} /> : null}
      </div>
    </Section>
  );
}

/** 이야기할 것(슬랙·GitHub·Jira 에서 채움): 번호 · 근거 · 꺼내는 법 · [빼기], 접힌 "뺀 것 N"에서 [되돌리기], 아래 [더하기]. */
export function TalkList({ talk, m, editable }: TopicsProps) {
  const t = useT();
  const talkRows = talk.topics.filter((x) => x.section === "talk");
  const live = talkRows.filter((x) => !x.removed);
  const removed = talkRows.filter((x) => x.removed);
  return (
    <Section title={t("meetings.oo.talk")} description={t("meetings.oo.talk_hint")}>
      <div className="flex flex-col gap-1">
        {live.length > 0 ? (
          <ol aria-label={t("meetings.oo.talk")}>
            {live.map((x, i) => (
              <TopicRow key={x.id} topic={x} lead={i + 1} why={topicWhy(x)} action={editable ? <RemoveButton topic={x} m={m} /> : undefined} />
            ))}
          </ol>
        ) : <p className="py-2 text-sm text-fg-muted">{t("meetings.oo.talk_none")}</p>}
        {removed.length > 0 ? (
          <details className="text-sm">
            <summary className="min-h-touch cursor-pointer py-2 text-fg-secondary">{t("meetings.oo.removed_count", { count: removed.length })}</summary>
            <ul aria-label={t("meetings.oo.removed")} className="opacity-80">
              {removed.map((x) => (
                <TopicRow key={x.id} topic={x} lead="–" why={topicWhy(x)} action={editable ? <RemoveButton topic={x} m={m} restore /> : undefined} />
              ))}
            </ul>
          </details>
        ) : null}
        {editable ? (
          <TopicAddForm section="talk" m={m} label={t("meetings.oo.talk_add_label")} placeholder={t("meetings.oo.talk_placeholder")} button={t("meetings.oo.talk_add")} />
        ) : null}
      </div>
    </Section>
  );
}

/** 진행의 안건 N / M: 팀원 안건 + 이야기할 것(빼지 않은 것) 체크. 체크는 바로 저장(화면 먼저). */
export function AgendaChecks({ talk, m, editable, promises = [] }: TopicsProps & { promises?: readonly TeamPromise[] }) {
  const t = useT();
  const rows = [
    ...agendaTopics(talk.topics).map((x) => ({ id: x.id, key: topicCheckKey(x.id), text: x.text })),
    ...promises.map((p) => ({ id: p.id, key: promiseCheckKey(p.id), text: t("meetings.oo.promise_agenda", { text: p.text }) })),
  ];
  const done = rows.filter((x) => talk.checks.includes(x.key)).length;
  return (
    <Section title={t("meetings.oo.agenda")} description={t("meetings.oo.agenda_count", { done, total: rows.length })}>
      {rows.length > 0 ? (
        <ul aria-label={t("meetings.oo.agenda")} className="flex flex-col">
          {rows.map((x) => {
            const checked = talk.checks.includes(x.key);
            return (
              <li key={x.id} className="border-t border-line py-2 first:border-t-0">
                <Checkbox checked={checked} disabled={!editable}
                  label={<span className={checked ? "text-fg-muted line-through" : "text-fg"}>{x.text}</span>}
                  inputProps={{ "aria-label": x.text }}
                  onCheckedChange={(v: boolean) => m.check.mutate({ key: x.key, checked: v })} />
              </li>
            );
          })}
        </ul>
      ) : <p className="py-2 text-sm text-fg-muted">{t("meetings.oo.agenda_none")}</p>}
      {m.check.isError ? <SaveError error={m.check.error} /> : null}
    </Section>
  );
}

/** 후속의 "다음 1:1 로 넘어가요": 사람이 적은 줄 중 체크 안 한 것(서버가 마치기 때 옮긴 것). */
export function CarryList({ talk }: { talk: MeetingTalk }) {
  const t = useT();
  const rows = carryTopics(talk);
  return (
    <Section title={t("meetings.oo.carry")} description={String(rows.length)}>
      {rows.length > 0 ? (
        <ul aria-label={t("meetings.oo.carry")} className="flex flex-col text-sm">
          {rows.map((x) => (
            <li key={x.id} className="flex items-start gap-3 border-t border-line py-2 first:border-t-0">
              <span className="font-semibold text-accent-text" aria-hidden="true">↺</span><span className="min-w-0 flex-1 text-fg">{x.text}</span>
            </li>
          ))}
        </ul>
      ) : <p className="py-2 text-sm text-fg-muted">{t("meetings.oo.carry_none")}</p>}
    </Section>
  );
}
