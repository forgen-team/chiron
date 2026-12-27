import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { errorMessage } from "@/src/shared/api/client";
import { addHypothesis, setHypothesisRetired, teamKeys, type AxisCard, type Confidence, type Hypothesis } from "@/src/shared/api/team";
import { addPrepItem, getPrep, listBank, scenarioKeys, type Scenario } from "@/src/shared/api/scenarios";
import { getPortrait, portraitKeys, type PortraitTrait } from "@/src/shared/api/portrait";
import { Button, InlineMessage, TextField, useToast } from "@forgen-team/ui";
import { t as tNow, useT } from "@/src/shared/i18n";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { WhyLine } from "@/src/shared/ui/WhyLine";
import { KIND_SHORT, QUESTION_KINDS } from "../prep/labels";
import { balanceParts, evidenceSummary, leadHypothesis } from "./labels";
import { ConfidenceMark } from "./Portrait";
import { useScreenParams } from "./screen";

/**
 * 성향 6축 카드(v5 사람 탭): 축마다 6축 요약 한 문장 + '왜: <행동> N번 (날짜)'(누르면 원문, 설계 결정 21).
 * 머리의 확신도 그 '왜' 줄과 같은 수로 읽는다(cardLevel). 요약의 근거가 1~2개뿐이면 문장을 빼고(알기 탭 맨 아래 '더 지켜볼 것') '근거가 아직 적어요'만.
 * 초안이 아직 없으면 예전처럼 대표 가설·주의할 점/단정 표시·근거 수·최근 인용.
 * [근거 보기] = `?axis=` 옆 패널, [고치기] = 새 문장으로 가설을 세우고 이전 것은 은퇴(이유 '문장을 고침'),
 * [아니에요] = 이유를 받아 은퇴. 확신이 모름·낮음이면 질문 은행의 질문 하나 + [1:1 준비에 넣기].
 * 열 수는 목록이 받은 폭으로(globals.css trait-cards — 560px 2열, 900px 3열).
 * 머리 칩을 누르면 `ax-<key>` 카드로 옮겨 잠깐 강조(data-hl).
 */
export function TraitCards({ memberId, axes }: { memberId: string; axes: AxisCard[] }) {
  const bank = useQuery({ queryKey: scenarioKeys.bank, queryFn: () => listBank(), staleTime: 60_000 });
  const prep = useQuery({ queryKey: scenarioKeys.prep(memberId), queryFn: () => getPrep(memberId) });
  const inPrep = new Set((prep.data?.prep?.questions ?? []).map((q) => q.scenarioId));
  const portrait = useQuery({ queryKey: portraitKeys.one(memberId), queryFn: () => getPortrait(memberId) });
  const traits = new Map((portrait.data?.traits ?? []).map((tr) => [tr.axisKey, tr]));
  const t = useT();
  return (
    <div className="trait-cards-box"><ul aria-label={t("members.traits")} className="trait-cards">
      {axes.map((a) => (
        <TraitCard key={a.key} memberId={memberId} axis={a} inPrep={inPrep} trait={traits.get(a.key)} summarized={traits.size > 0}
          question={lowLevel(cardLevel(a, traits.get(a.key), traits.size > 0)) ? questionFor(bank.data ?? [], a.key) : null} />
      ))}
    </ul></div>
  );
}

/**
 * 카드 머리의 확신: 6축 요약이 있으면 본문 '왜' 줄과 같은 수(근거 수·서로 다른 날)로 읽는다 —
 * 요약이 약하면 낮음, 요약이 없는 축은 모름. 요약이 아직 없으면(초안 전) 가설 기준. 가설 기준 확신은 축 패널에.
 */
function cardLevel(a: AxisCard, trait: PortraitTrait | undefined, summarized: boolean): Confidence {
  if (!summarized) { return a.confidence; }
  return trait ? trait.basis.confidence : "unknown";
}

function lowLevel(level: Confidence): boolean {
  return level === "unknown" || level === "low";
}

/** 그 축의 질문(A·B·C) 하나 — 은행 순서 그대로 첫 번째. */
function questionFor(bank: Scenario[], axisKey: string): Scenario | null {
  return bank.find((s) => s.axisKey === axisKey && s.enabled && QUESTION_KINDS.includes(s.kind)) ?? null;
}

type Mode = "view" | "edit" | "retire";

function TraitCard({ memberId, axis: a, question, inPrep, trait, summarized }: {
  memberId: string; axis: AxisCard; question: Scenario | null; inPrep: Set<string>; trait?: PortraitTrait; summarized: boolean;
}) {
  const t = useT();
  const { href } = useScreenParams();
  const lead = leadHypothesis(a.hypotheses.filter((h) => h.origin === "evidence"));
  const [mode, setMode] = useState<Mode>("view");
  const quote = newestQuote(a);
  const balance = balanceParts(a);
  return (
    <li id={`ax-${a.key}`} aria-label={a.label}
      className="flex min-w-0 scroll-mt-24 flex-col gap-2 border border-line bg-canvas p-4 transition-colors data-[hl]:border-accent data-[hl]:bg-accent-subtle">
      <header className="flex items-center justify-between gap-2">
        <h3 className="min-w-0 truncate text-sm font-semibold text-fg">{a.label}</h3>
        <ConfidenceMark level={cardLevel(a, trait, summarized)} />
      </header>
      {summarized ? <Summary trait={trait} axis={a} /> : lead ? (
        <p className="text-sm text-fg">{lead.statement}</p>
      ) : (
        <p className="text-sm text-fg-muted">{a.coverage === "evidence_only" ? t("members.evidence_no_hypothesis", { count: a.evidenceCount }) : t("members.ask_next")}</p>
      )}
      {!summarized && lead && (lead.polarity === "caution" || lead.judging || a.sensitive) ? (
        <div className="flex flex-wrap gap-1">
          {lead.polarity === "caution" ? <Tag tone="warning">{t("members.ax.caution")}</Tag> : null}
          {lead.judging ? <Tag tone="warning">{t("members.judging_tag")}</Tag> : null}
          {a.sensitive ? <Tag>{t("members.ax.sensitive")}</Tag> : null}
        </div>
      ) : null}
      {summarized || a.coverage === "evidence_only" ? null : <p className="text-xs text-fg-secondary">{evidenceSummary(a)}</p>}
      {!summarized && balance ? (
        <p className="text-xs text-fg-secondary">{balance.map((part, i) => <span key={i}>{i > 0 ? " · " : null}<span className="whitespace-nowrap">{part}</span></span>)}</p>
      ) : null}
      {!summarized && quote ? <p className="line-clamp-2 border-l-2 border-line pl-2 text-xs text-fg-secondary">“{quote}”</p> : null}
      {question && mode === "view" ? <AskBlock memberId={memberId} question={question} added={inPrep.has(question.id)} /> : null}
      {mode === "edit" && lead ? <EditForm memberId={memberId} axis={a} lead={lead} onDone={() => setMode("view")} /> : null}
      {mode === "retire" && lead ? <RetireForm memberId={memberId} lead={lead} onDone={() => setMode("view")} /> : null}
      {mode === "view" ? (
        <div className="mt-auto flex flex-wrap gap-1 pt-1">
          <Button asChild variant="ghost" size="sm"><RouterLink href={href({ axis: a.key, judgment: null })}>{t("members.ax.evidence")}</RouterLink></Button>
          {lead ? <Button variant="ghost" size="sm" onClick={() => setMode("edit")}>{t("members.ax.edit")}</Button> : null}
          {lead ? <Button variant="ghost" size="sm" onClick={() => setMode("retire")}>{t("members.ax.not_true")}</Button> : null}
        </div>
      ) : null}
    </li>
  );
}

/** 6축 요약: 근거가 넉넉하면 문장 + '왜' 줄, 약하면 '근거가 아직 적어요', 없으면 다음에 물을 것. */
function Summary({ trait, axis: a }: { trait?: PortraitTrait; axis: AxisCard }) {
  const t = useT();
  if (trait && !trait.basis.weak) {
    return (
      <div className="flex flex-col gap-1">
        <p className="text-sm text-fg">{trait.text}</p>
        {a.sensitive ? <div><Tag>{t("members.ax.sensitive")}</Tag></div> : null}
        <WhyLine basis={trait.basis} label={trait.text} />
      </div>
    );
  }
  return <p className="text-sm text-fg-muted">{trait ? t("members.ax.watch") : t("members.ask_next")}</p>;
}

function Tag({ children, tone = "neutral" }: { children: string; tone?: "neutral" | "warning" }) {
  return <span className={`border px-1 text-xs ${tone === "warning" ? "border-warning text-warning" : "border-line text-fg-secondary"}`}>{children}</span>;
}

/** 쓰는(제외 안 한) 근거 중 가장 최근 인용. */
function newestQuote(a: AxisCard): string | null {
  const usable = a.evidence.filter((e) => !e.excludedAt && e.quote);
  usable.sort((x, y) => y.observedAt.localeCompare(x.observedAt));
  return usable[0]?.quote ?? null;
}

function useRefresh(memberId: string) {
  const queryClient = useQueryClient();
  return () => Promise.all([
    queryClient.invalidateQueries({ queryKey: teamKeys.axes(memberId) }),
    queryClient.invalidateQueries({ queryKey: portraitKeys.all }),
  ]);
}

/** 고치기: 같은 근거로 새 문장의 가설을 세우고 이전 가설은 은퇴('문장을 고침') — 기록은 은퇴 목록에 남는다. */
function EditForm({ memberId, axis, lead, onDone }: { memberId: string; axis: AxisCard; lead: Hypothesis; onDone: () => void }) {
  const t = useT();
  const refresh = useRefresh(memberId);
  const [text, setText] = useState(lead.statement);
  const save = useMutation({
    mutationFn: async (statement: string) => {
      const evidenceIds = axis.evidence.filter((e) => !e.excludedAt && e.links.some((l) => l.hypothesisId === lead.id && l.stance === "support")).map((e) => e.id);
      await addHypothesis(memberId, { axisKey: axis.key, statement, situation: lead.situation ?? undefined, polarity: lead.polarity, evidenceIds });
      await setHypothesisRetired(memberId, lead.id, true, tNow("members.ax.edited_reason"));
    },
    onSuccess: async () => { await refresh(); onDone(); },
  });
  const changed = text.trim() !== "" && text.trim() !== lead.statement;
  return (
    <form className="flex flex-col gap-2" onSubmit={(ev) => { ev.preventDefault(); if (changed) { save.mutate(text.trim()); } }}>
      <TextField label={<span className="sr-only">{t("members.ax.edit")}</span>} multiline value={text} onValueChange={({ value }) => setText(value)} textareaProps={{ rows: 2, maxLength: 200 }} />
      {save.isError ? <InlineMessage tone="danger">{errorMessage(save.error)}</InlineMessage> : null}
      <div className="flex gap-1">
        <Button type="submit" variant="primary" size="sm" disabled={!changed} loading={save.isPending}>{t("members.portrait.save")}</Button>
        <Button variant="ghost" size="sm" onClick={onDone}>{t("members.portrait.cancel")}</Button>
      </div>
    </form>
  );
}

/** 아니에요: 이유(필수)를 받아 은퇴. */
function RetireForm({ memberId, lead, onDone }: { memberId: string; lead: Hypothesis; onDone: () => void }) {
  const t = useT();
  const refresh = useRefresh(memberId);
  const [reason, setReason] = useState("");
  const retire = useMutation({
    mutationFn: (r: string) => setHypothesisRetired(memberId, lead.id, true, r),
    onSuccess: async () => { await refresh(); onDone(); },
  });
  return (
    <form className="flex flex-col gap-2" onSubmit={(ev) => { ev.preventDefault(); if (reason.trim()) { retire.mutate(reason.trim()); } }}>
      <TextField label={t("members.ax.not_true_reason")} required value={reason} onValueChange={({ value }) => setReason(value)} inputProps={{ maxLength: 200 }} />
      {retire.isError ? <InlineMessage tone="danger">{errorMessage(retire.error)}</InlineMessage> : null}
      <div className="flex gap-1">
        <Button type="submit" variant="primary" size="sm" disabled={!reason.trim()} loading={retire.isPending}>{t("members.ax.not_true")}</Button>
        <Button variant="ghost" size="sm" onClick={onDone}>{t("members.portrait.cancel")}</Button>
      </div>
    </form>
  );
}

/** 확신이 모름·낮음: 다음 1:1 에서 물을 질문 + [1:1 준비에 넣기](예정 면담이 없으면 서버가 만든다). */
function AskBlock({ memberId, question, added }: { memberId: string; question: Scenario; added: boolean }) {
  const t = useT();
  const toast = useToast();
  const queryClient = useQueryClient();
  const add = useMutation({
    mutationFn: () => addPrepItem(memberId, { scenarioId: question.id }),
    onSuccess: (res) => {
      queryClient.setQueryData(scenarioKeys.prep(memberId), res);
      toast.show(tNow("members.ax.added"));
    },
  });
  return (
    <div className="flex flex-col gap-1 bg-canvas-subtle p-2">
      <p className="text-xs text-fg-muted">{t("members.ax.ask", { kind: KIND_SHORT[question.kind] ?? question.kind })}</p>
      <p className="text-sm text-fg">{question.text}</p>
      {add.isError ? <InlineMessage tone="danger">{errorMessage(add.error)}</InlineMessage> : null}
      <div>
        {added ? <span className="text-xs text-fg-secondary">{t("members.ax.in_prep")}</span>
          : <Button variant="secondary" size="sm" loading={add.isPending} onClick={() => add.mutate()}>{t("members.ax.add_prep")}</Button>}
      </div>
    </div>
  );
}
