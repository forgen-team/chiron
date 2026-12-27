import { useState } from "react";
import { useClaudeStatus } from "@/src/app/ClaudeStatusBanner";
import { useMutation } from "@tanstack/react-query";
import { makeFeedbackDraft, type DraftItem, type FeedbackDraft, type FeedbackKind } from "@/src/shared/api/feedbackDrafts";
import type { AxisCard } from "@/src/shared/api/team";
import { Badge, Button, Checkbox, EmptyState, InlineMessage, RadioGroup, Section, Select, Sheet, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { touchLink } from "@/src/shared/ui/links";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SwitchRow } from "@/src/shared/ui/SwitchRow";
import { FALLBACK_TEXT, citeLine, draftText, kindLabel, kindOptions, periodOptions } from "./feedbackText";

const ALL = "all";

interface FeedbackDraftSheetProps {
  memberId: string;
  /** 성향 카드(고르기 목록) */
  axes: AxisCard[];
  onClose: () => void;
  /** [면담 기록에 넣기] — 다음(진행 중) 면담의 자유 기록 끝에 덧붙인다. 토스트는 부르는 쪽이 띄운다. */
  onInsert: (text: string) => Promise<unknown>;
  /**
   * 넣을 면담이 없을 때(팀원 화면): [면담 기록에 넣기] 대신 따로 누르는 [면담 준비 만들어 넣기]만 둔다 — 누를 때만 면담 준비를 만든다.
   * "loading" 이면 넣을 면담을 아직 찾는 중(버튼 꺼짐).
   */
  noMeeting?: boolean | "loading";
}

/**
 * 피드백 초안 시트(`?feedback=1`, 1024+ 옆 패널 · 폰 하단 시트): 종류(강점·개선)·성향·기간을 고르면
 * 승인한 근거로 SBI 초안을 만든다. 항목마다 근거 인용이 붙고, [복사]·[면담 기록에 넣기] 로 쓴다. 저장하지 않는다.
 */
export function FeedbackDraftSheet({ memberId, axes, onClose, onInsert, noMeeting = false }: FeedbackDraftSheetProps) {
  const t = useT();
  const toast = useToast();
  const [kind, setKind] = useState<FeedbackKind>("strength");
  const [axisKey, setAxisKey] = useState(ALL);
  const [days, setDays] = useState("90");
  // AI 로 쓰기: Claude 가 준비됐으면 켜짐이 기본, 준비 안 됨(예시 모드 포함)이면 끄고 못 켠다 —
  // 그때는 보내지도 않는다(서버도 같은 판단). 상태를 모르는 동안(첫 불러오기)도 준비 안 됨으로 본다.
  const status = useClaudeStatus().data;
  const ready = status?.claude.ready === true;
  const [aiChoice, setAi] = useState(true);
  const ai = ready && aiChoice;
  const [withQuotes, setWithQuotes] = useState(true);
  const make = useMutation({
    mutationFn: (v: { days: string }) => makeFeedbackDraft(memberId, { kind, axisKey: axisKey === ALL ? "" : axisKey, days: Number(v.days), ai }),
  });
  const insert = useMutation({ mutationFn: (text: string) => onInsert(text) });
  const draft = make.data ?? null;
  const usable = draft !== null && draft.items.length > 0;
  const pick = <T,>(set: (v: T) => void) => (v: T) => { set(v); make.reset(); insert.reset(); };
  const copy = async () => {
    if (!draft) { return; }
    try {
      await navigator.clipboard.writeText(draftText(draft, withQuotes));
      toast.show(t("members.fb.copied"));
    } catch {
      toast.show(t("members.fb.copy_failed"), { tone: "danger" });
    }
  };
  const footer = (
    <span className="flex flex-wrap justify-end gap-2">
      <Button variant="secondary" disabled={!usable} onClick={() => void copy()}>{t("members.fb.copy")}</Button>
      {noMeeting === true ? (
        <Button variant="ghost" disabled={!usable} loading={insert.isPending} onClick={() => { if (draft) { insert.mutate(draftText(draft, withQuotes)); } }}>{t("members.fb.insert_new")}</Button>
      ) : (
        <Button disabled={!usable || noMeeting === "loading"} loading={insert.isPending} onClick={() => { if (draft) { insert.mutate(draftText(draft, withQuotes)); } }}>{t("members.fb.insert")}</Button>
      )}
    </span>
  );
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={t("members.fb.title")} desktop="side" footer={footer}>
      <div className="flex flex-col gap-4">
        <RadioGroup label={t("members.fb.kind")} name="feedback-kind" value={kind} onValueChange={pick((v: string) => setKind(v as FeedbackKind))} options={kindOptions()} />
        <Select label={t("members.trait")} value={axisKey} onValueChange={pick(setAxisKey)}
          options={[{ value: ALL, label: t("members.fb.all_traits") }, ...axes.map((a) => ({ value: a.key, label: a.label }))]} />
        <RadioGroup label={t("members.fb.period")} name="feedback-period" value={days} onValueChange={pick(setDays)} options={periodOptions()} />
        <div className="flex flex-col">
          <SwitchRow label={t("members.fb.ai")} checked={ai} disabled={!ready} onChange={pick(setAi)} />
          {status && !ready ? <p className="text-sm text-fg-secondary">{t(status.demo ? "members.fb.ai_off_demo" : "members.fb.ai_off")}</p> : null}
        </div>
        <Button variant="secondary" className="self-start" loading={make.isPending} onClick={() => make.mutate({ days })}>{t("members.fb.make")}</Button>
        <SaveError error={make.error} />
        {make.isPending && ai ? <InlineMessage>{t("members.fb.writing")}</InlineMessage> : null}
        {draft ? (
          <DraftResult draft={draft} canWiden={days !== "0"} withQuotes={withQuotes} onQuotes={setWithQuotes}
            onWiden={() => { setDays("0"); make.mutate({ days: "0" }); }} />
        ) : null}
        <SaveError error={insert.error} />
      </div>
    </Sheet>
  );
}

interface DraftResultProps {
  draft: FeedbackDraft;
  canWiden: boolean;
  withQuotes: boolean;
  onQuotes: (on: boolean) => void;
  onWiden: () => void;
}

function DraftResult({ draft, canWiden, withQuotes, onQuotes, onWiden }: DraftResultProps) {
  const t = useT();
  if (draft.items.length === 0) {
    return (
      <EmptyState title={t("members.fb.empty")}
        action={canWiden ? <Button variant="secondary" onClick={onWiden}>{t("members.fb.widen")}</Button> : undefined} />
    );
  }
  const meta = [
    t("members.evidence.count", { count: draft.evidenceCount }), draft.dropped > 0 ? t("members.fb.dropped", { count: draft.dropped }) : null,
  ].filter(Boolean).join(" · ");
  return (
    <Section headingLevel={3} title={kindLabel(draft.kind)} description={meta}
      action={<Badge tone="neutral">{t(draft.source === "ai" ? "members.fb.source_ai" : "members.fb.source_basic")}</Badge>}>
      <div className="flex flex-col gap-3">
        {draft.fallback ? (
          <InlineMessage>
            {t(FALLBACK_TEXT[draft.fallback])}
            {draft.fallback === "held" || draft.fallback === "blocked" ? <> · <RouterLink href="/settings/pseudonyms" className={touchLink}>{t("app.title.pseudonyms")}</RouterLink></> : null}
          </InlineMessage>
        ) : null}
        <ol aria-label={kindLabel(draft.kind)} className="flex flex-col">
          {draft.items.map((it, i) => <DraftRow key={i} n={i + 1} item={it} withQuotes={withQuotes} />)}
        </ol>
        <Checkbox label={t("members.fb.with_quotes")} checked={withQuotes} onCheckedChange={(v) => onQuotes(v === true)} />
      </div>
    </Section>
  );
}

const ROW = "border-b border-line py-3 text-sm last:border-b-0";

function DraftRow({ n, item, withQuotes }: { n: number; item: DraftItem; withQuotes: boolean }) {
  const t = useT();
  return (
    <li className={ROW} aria-label={t("members.fb.item", { n })}>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1">
        <dt className="text-fg-secondary">{t("members.fb.situation")}</dt>
        <dd>{item.situation || <span className="text-fg-muted">{t("members.fb.situation_hint")}</span>}</dd>
        <dt className="text-fg-secondary">{t("members.fb.behavior")}</dt>
        <dd>{item.behavior}</dd>
        <dt className="text-fg-secondary">{t("members.fb.impact")}</dt>
        <dd>{item.impact || <span className="text-fg-muted">{t("members.fb.impact_hint")}</span>}</dd>
      </dl>
      {withQuotes ? (
        <ul aria-label={t("members.fb.evidence")} className="mt-2 flex flex-col gap-1 text-xs text-fg-secondary">
          {citeLine(item).map((c, i) => <li key={i}>{t("members.fb.evidence")} {c}</li>)}
        </ul>
      ) : null}
    </li>
  );
}
