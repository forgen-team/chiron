import { useEffect, useRef, useState, type ReactNode } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { sensitiveNotice, todayInput } from "@/src/pages/members/labels";
import { KIND_SHORT } from "@/src/pages/prep/labels";
import { ObservationRows, type PrepRow } from "@/src/pages/prep/PrepItems";
import { MeetingStateCheck } from "@/src/pages/state/MeetingStateCheck";
import type { MeetingItem, MeetingView, Outcome } from "@/src/shared/api/meetings";
import type { MeetingTalk } from "@/src/shared/api/meetingTalk";
import type { TypeRatio } from "@/src/shared/api/work";
import { Button, Section, Skeleton, TextField } from "@forgen-team/ui";
import { DayField } from "@/src/shared/ui/DayField";
import { LevelChoice } from "@/src/shared/ui/LevelChoice";
import { LoadError } from "@/src/shared/ui/LoadState";
import { RowItem } from "@/src/shared/ui/RowItem";
import { useT } from "@/src/shared/i18n";
import { OUTCOME_LABEL } from "./labels";
import type { ItemPatch, RecordDraft } from "./meetingActions";
import type { TalkMutations } from "./talkActions";
import { agendaPromises, RunPromises, useMemberPromises } from "./MeetingPromises";
import { AgendaChecks } from "./TalkTopics";

/** 답 요지 입력 중(저장 전) 알림·칸을 벗어날 때 저장 — 이탈 가드가 저장 전 답을 알고 떠나기 전에 저장한다. */
export interface AnswerNotes {
  onChange: (item: MeetingItem, value: string) => void;
  onSave: (item: MeetingItem, value: string) => void;
}

interface OneOnOneRunProps {
  view: MeetingView;
  memberName: string;
  draft: RecordDraft;
  onDraft: (next: RecordDraft) => void;
  /** 진행에서 마치기 전이면 면담한 날 칸이 없다(마치기가 정한다) */
  planned: boolean;
  /** 추정 확인할 것(개발 직군만, 없으면 칸을 그리지 않는다) */
  ratios: TypeRatio[];
  axisLabel: (key: string) => string;
  onItem: (item: MeetingItem, patch: ItemPatch) => void;
  notes: AnswerNotes;
  /** 후속에서 인용을 누르고 왔으면 그 인용 — 함께 보는 메모의 그 자리를 고른다 */
  focusQuote: string | null;
  talk: UseQueryResult<MeetingTalk>;
  talkM: TalkMutations;
  /** 함께 보는 메모 저장 */
  noteDirty: boolean;
  onSaveNote: () => void;
  saving: boolean;
  saved: boolean;
  /** 주 버튼: [1:1 마치기](planned) 또는 [후속으로] */
  mainLabel: string;
  onMain: () => void;
  mainLoading: boolean;
  /** 저장·마치기 오류 */
  notice: ReactNode;
}

/**
 * ② 진행(시안 v5 oneonone run): 왼쪽 함께 보는 메모·물어볼 것(들은 말 그대로), ·약속(이번 1:1 에서 한 약속 + 새 약속), 오른쪽 안건 N / M 체크(넘어온 약속 포함)·지켜볼 것·[1:1 마치기].
 * 시안에 없는 기존 화면(추정 확인 답·상태 체크)은 맨 아래 접힌 "더 보기".
 */
export function OneOnOneRun(props: OneOnOneRunProps) {
  const t = useT();
  const { view, draft, onDraft, planned, ratios, axisLabel, onItem, notes, focusQuote, talk, talkM } = props;
  const promises = useMemberPromises(view.meeting.memberId);
  const editable = view.meeting.status !== "recorded";
  const noteRef = useRef<HTMLTextAreaElement>(null);
  useEffect(() => { selectInNote(noteRef.current, focusQuote); }, [focusQuote]);
  const questions = view.items.filter((it) => it.kind !== "D_observe");
  const watch: PrepRow[] = view.items.filter((it) => it.kind === "D_observe")
    .map((it) => ({ scenarioId: it.scenarioId, kind: it.kind, text: it.text, axisLabel: axisLabel(it.axisKey), reason: it.reason, outcome: it.outcome }));
  const onWatch = (row: PrepRow, seen: boolean) => {
    const item = view.items.find((it) => it.scenarioId === row.scenarioId);
    if (item) { onItem(item, { outcome: seen ? "observed" : "" }); }
  };
  const noteStatus = props.saving ? t("meetings.oo.saving") : props.saved && !props.noteDirty ? t("meetings.oo.saved") : "";
  return (
    <div className="flex flex-col gap-6">
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_21rem]">
        <div className="flex min-w-0 flex-col gap-6">
          <Section title={t("meetings.oo.shared")} description={t("meetings.oo.shared_hint")}
            action={<Button variant="secondary" size="sm" loading={props.saving} disabled={!props.noteDirty} onClick={props.onSaveNote}>{t("meetings.oo.save_note")}</Button>}>
            <div className="flex flex-col gap-3" aria-busy={props.saving || undefined}>
              {planned ? null : (
                <DayField label={t("meetings.held_at")} required value={draft.heldAt} onChange={(heldAt) => onDraft({ ...draft, heldAt })} max={todayInput()} />
              )}
              <TextField inputRef={noteRef} multiline label={<span className="sr-only">{t("meetings.oo.shared")}</span>} placeholder="- " description={sensitiveNotice()}
                textareaProps={{ rows: 10, maxLength: 15000 }} value={draft.note} onValueChange={({ value }) => onDraft({ ...draft, note: value })} />
              <p role="status" className="min-h-5 text-xs text-fg-muted">{noteStatus}</p>
            </div>
          </Section>
          {questions.length > 0 ? <AskList items={questions} axisLabel={axisLabel} onItem={onItem} notes={notes} /> : null}
          <RunPromises memberId={view.meeting.memberId} memberName={props.memberName} meetingId={view.meeting.id} editable={editable} />
        </div>
        <div className="flex min-w-0 flex-col gap-6">
          {talk.isError ? <LoadError error={talk.error} what={t("meetings.oo.talk_what")} onRetry={() => void talk.refetch()} /> : null}
          {talk.isPending && !talk.isError ? <div aria-busy="true" aria-label={t("common.loading")}><Skeleton lines={4} /></div> : null}
          {talk.data ? <AgendaChecks talk={talk.data} m={talkM} editable={editable} promises={agendaPromises(promises.data ?? [], view.meeting.id)} /> : null}
          {watch.length > 0 ? (
            <Section title={t("meetings.oo.watch")}>
              <ObservationRows rows={watch} onCheck={onWatch} />
            </Section>
          ) : null}
          {props.notice}
          <Button variant="primary" className="w-full" loading={props.mainLoading} onClick={props.onMain}>{props.mainLabel}</Button>
        </div>
      </div>
      <RunMore view={view} draft={draft} onDraft={onDraft} ratios={ratios} />
    </div>
  );
}

/** 접힌 "더 보기": 추정 확인 답(개발 직군) · 상태 체크. */
function RunMore({ view, draft, onDraft, ratios }: { view: MeetingView; draft: RecordDraft; onDraft: (next: RecordDraft) => void; ratios: TypeRatio[] }) {
  const t = useT();
  return (
    <details className="border-t border-line pt-2 print:hidden">
      <summary className="min-h-touch cursor-pointer py-2 text-sm font-medium text-fg-secondary">{t("meetings.oo.more")}</summary>
      <div className="flex flex-col gap-6 pt-2">
        {ratios.length > 0 ? (
          <Section title={t("meetings.estimate")}>
            <div className="flex flex-col gap-3">
              {ratios.map((r) => (
                <TextField key={r.typeKey} label={t("meetings.estimate_answer", { type: r.label, ratio: r.ratio })} placeholder={t("meetings.estimate_hint")}
                  value={draft.answers[r.typeKey] ?? ""} inputProps={{ maxLength: 500 }}
                  onValueChange={({ value }) => onDraft({ ...draft, answers: { ...draft.answers, [r.typeKey]: value } })} />
              ))}
            </div>
          </Section>
        ) : null}
        <MeetingStateCheck meeting={view.meeting} />
      </div>
    </details>
  );
}

/** 인용을 누르면 함께 보는 메모의 그 자리를 고른다("누르면 기록의 그 자리로"). */
function selectInNote(area: HTMLTextAreaElement | null, quote: string | null) {
  if (!area || !quote) { return; }
  const at = area.value.indexOf(quote);
  area.focus();
  if (at >= 0) { area.setSelectionRange(at, at + quote.length); }
}

const OUTCOMES: Outcome[] = ["asked", "not_asked", "declined"];

/** 물어볼 것(들은 말 그대로 적기): 축 · 종류 · 질문 · 물었음·못 물음·답하기 싫어함(고르면 바로 저장) · 들은 답(칸을 벗어나면 저장). */
function AskList({ items, axisLabel, onItem, notes }: { items: MeetingItem[]; axisLabel: (key: string) => string; onItem: (item: MeetingItem, patch: ItemPatch) => void; notes: AnswerNotes }) {
  const t = useT();
  return (
    <Section title={t("meetings.oo.ask")} description={t("meetings.oo.ask_hint")}>
      <ol className="flex flex-col">
        {items.map((it) => (
          <RowItem key={it.scenarioId} className="gap-2">
            <p className="text-xs font-semibold text-accent-text">{`${axisLabel(it.axisKey)} · ${KIND_SHORT[it.kind] ?? it.kind}`}</p>
            <p className="text-sm font-medium text-fg">{it.text}</p>
            <fieldset className="flex flex-wrap gap-1">
              <legend className="sr-only">{t("meetings.outcome_of", { text: it.text })}</legend>
              {OUTCOMES.map((o) => (
                <LevelChoice key={o} name={`outcome-${it.scenarioId}`} value={o} label={OUTCOME_LABEL[o]} title={OUTCOME_LABEL[o]}
                  checked={it.outcome === o} onPick={() => onItem(it, { outcome: o })} />
              ))}
            </fieldset>
            <AnswerNote item={it} onChange={(v) => notes.onChange(it, v)} onSave={(answerNote) => notes.onSave(it, answerNote)} />
          </RowItem>
        ))}
      </ol>
    </Section>
  );
}

/** 질문별 들은 답 한 줄(위험 표). 칸을 벗어나면 저장한다. 뽑을 때 가명 처리해 함께 보낸다. */
function AnswerNote({ item, onChange, onSave }: { item: MeetingItem; onChange: (note: string) => void; onSave: (note: string) => void }) {
  const t = useT();
  const saved = item.answerNote ?? "";
  const [value, setValue] = useState(saved);
  useEffect(() => { setValue(saved); }, [saved]);
  return (
    <TextField label={<span className="sr-only">{t("meetings.answer_of", { text: item.text })}</span>} placeholder={t("meetings.oo.heard")}
      value={value} onValueChange={({ value: next }) => { setValue(next); onChange(next); }}
      inputProps={{ maxLength: 300, onBlur: () => { if (value !== saved) { onSave(value); } } }} />
  );
}

/** 추정 확인할 것: 이 팀원 이력이 있는 일 종류 중 추정에서 많이 벗어난 것 3개까지(배수는 일 탭과 같은 값). */
export function ratiosToCheck(ratios: TypeRatio[] | undefined): TypeRatio[] {
  return (ratios ?? [])
    .filter((r) => !r.teamAverage && r.count > 0)
    .sort((a, b) => Math.abs(b.ratio - 1) - Math.abs(a.ratio - 1))
    .slice(0, 3);
}
