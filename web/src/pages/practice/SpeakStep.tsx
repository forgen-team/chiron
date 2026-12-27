import { useState, type FormEvent } from "react";
import { HoldNotice } from "@/src/pages/meetings/HoldNotice";
import { ApiError } from "@/src/shared/api/client";
import { findingsOf } from "@/src/shared/api/meetings";
import type { RehearsalView, Turn } from "@/src/shared/api/rehearsals";
import { Button, Section, Select, TextField } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SwitchRow } from "@/src/shared/ui/SwitchRow";
import type { RehearsalMutations } from "./RehearsalPage";

interface SpeakProps {
  view: RehearsalView;
  m: RehearsalMutations;
  branchId: string | null;
  onChoose: (branchId: string) => void;
}

/** 4 말하기 연습(텍스트만, O9) + 피드백(규칙 셈 + AI 코멘트 1~2개). */
export function SpeakStep({ view, m, branchId, onChoose }: SpeakProps) {
  const t = useT();
  /** 리허설 고지(재설계): 머리 "(이름)(에이전트) · 가능한 반응 중 하나예요"와 말풍선마다 같은 글. internal/principles 가 찾는다. */
  const BUBBLE_NOTICE = t("practice.bubble_notice");
  const branch = view.branches.find((b) => b.id === branchId);
  if (!branch) {
    return <Section title={t("practice.step.speak")}><p className="text-sm text-fg-secondary">{t("practice.speak_empty")}</p></Section>;
  }
  const turns = view.turns.filter((t) => t.branchId === branch.id);
  return (
    <Section title={t("practice.step.speak")} description={`${t("practice.agent", { name: view.memberName })} · ${BUBBLE_NOTICE}`}>
      <div className="flex flex-col gap-3">
        <Select label={<span className="sr-only">{t("practice.branch_pick")}</span>} value={branch.id} onValueChange={onChoose}
          options={view.branches.map((b) => ({ value: b.id, label: `${b.rank}. ${b.summary}` }))} />
        <ol aria-label={t("practice.talk")} className="flex flex-col gap-2">
          {turns.map((t) => <TurnLine key={t.id} turn={t} memberName={view.memberName} rank={branch.rank} />)}
        </ol>
        <SpeakForm key={branch.id} m={m} branchId={branch.id} />
        <Feedback m={m} view={view} branchId={branch.id} gaveReason={branch.gaveReasonFirst === true} />
      </div>
    </Section>
  );
}

function TurnLine({ turn, memberName, rank }: { turn: Turn; memberName: string; rank: number }) {
  const t = useT();
  if (turn.speaker === "me") { return <li className="max-w-[85%] self-end bg-canvas-hover px-3 py-2 text-sm text-fg">{t("practice.me", { text: turn.text })}</li>; }
  if (turn.speaker === "coach") {
    return <li className="border border-line px-3 py-2 text-sm text-fg"><span className="text-fg-secondary">{t("practice.coach")} </span>{turn.text.split("\n").map((c, i) => <span key={i} className="block">· {c}</span>)}</li>;
  }
  return (
    <li className="flex max-w-[85%] flex-col gap-1 self-start">
      <span className="text-xs text-fg-muted">{t("practice.bubble_notice")}</span>
      <span className="border border-line bg-canvas-elevated px-3 py-2 text-sm text-fg">{t("practice.agent_line", { name: memberName, rank, text: turn.text })}</span>
    </li>
  );
}

function SpeakForm({ m, branchId }: { m: RehearsalMutations; branchId: string }) {
  const t = useT();
  const [text, setText] = useState("");
  const findings = findingsOf(m.say.error);
  const send = () => m.say.mutate({ branchId, text }, { onSuccess: () => setText("") });
  const submit = (e: FormEvent) => { e.preventDefault(); send(); };
  return (
    <form aria-label={t("practice.my_words")} onSubmit={submit} className="flex flex-col gap-2">
      <TextField multiline label={<span className="sr-only">{t("practice.my_words")}</span>} placeholder={t("practice.my_words")} value={text} textareaProps={{ maxLength: 500 }} onValueChange={({ value }) => setText(value)} />
      {findings ? <HoldNotice held={m.say.error instanceof ApiError && m.say.error.code === "PSEUDONYM_HOLD"} findings={findings} busy={m.say.isPending} onRetry={send} /> : null}
      {m.say.isError && !findings ? <SaveError error={m.say.error} /> : null}
      <Button type="submit" variant="secondary" className="self-start" loading={m.say.isPending} disabled={!text.trim()}>{t("practice.send")}</Button>
    </form>
  );
}

/** 규칙 셈 + "첫마디에 이유·맥락" 직접 체크(갈래 연습 기록에 저장, 다시 열어도 보임 — 적중률과는 따로). */
function Feedback({ view, m, branchId, gaveReason }: { view: RehearsalView; m: RehearsalMutations; branchId: string; gaveReason: boolean }) {
  const t = useT();
  const rules = view.rules[branchId];
  if (!rules || rules.myLines === 0) { return null; }
  return (
    <div className="flex flex-col gap-2 bg-canvas-subtle p-3 text-sm">
      <p className="text-fg">{t("practice.ended_question", { count: rules.endedWithQuestion, total: rules.myLines })}</p>
      <SwitchRow labelClassName="text-fg" label={t("practice.reason_first")} checked={gaveReason} disabled={m.reason.isPending} onChange={(gave) => m.reason.mutate({ branchId, gave })} />
      {rules.preferences.map((p) => <p key={p} className="text-fg-secondary">{t("practice.preference", { text: p })}</p>)}
      <SaveError error={m.reason.error} />
      <SaveError error={m.feedback.error} />
      <Button variant="secondary" className="self-start" loading={m.feedback.isPending} onClick={() => m.feedback.mutate(branchId)}>{t("practice.get_feedback")}</Button>
    </div>
  );
}
