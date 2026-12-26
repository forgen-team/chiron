import { useState } from "react";
import type { AxisCard, Evidence, Hypothesis, RetiredHypothesis } from "@/src/shared/api/team";
import { useT } from "@/src/shared/i18n";
import { kstDate } from "@/src/shared/lib/format";
import { paren, quoted } from "@/src/shared/lib/quote";
import { Button, List, Section, Sheet, TextField } from "@forgen-team/ui";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { HypothesisBuildForm, type BuildActions } from "./HypothesisBuildForm";
import { CONFIDENCE_LABEL, evidenceKind, SOURCE_LABEL, polarityTag, conflictLabel, evidenceSummary, judgmentBasis, shortDate } from "./labels";

interface AxisPanelProps {
  axis: AxisCard;
  busyEvidenceId: string | null;
  /** 패널 아래 버튼 "이 성향에 근거 기록" — 기록 시트(`?record=evidence&axis=`) 주소 */
  recordHref: string;
  onClose: () => void;
  onExclude: (evidenceId: string, excluded: boolean, reason?: string) => void;
  /** 해명이 붙어 '사정 있음 — 확인 필요'인 주의할 점을 주의할 점으로 올린다. */
  onConfirmCaution: (evidenceId: string) => void;
  retire: RetireActions;
  /** 가설 세우기(근거는 있으나 가설 없는 축) */
  build: BuildActions;
}

/** 가설 은퇴(사유 필수)·되살리기(R4). 은퇴한 가설은 확신도·시나리오·페르소나에서 빠진다. */
export interface RetireActions {
  busyId: string | null;
  error: string | null;
  onRetire: (hypothesisId: string, reason: string) => void;
  onRevive: (hypothesisId: string) => void;
}

/** 목록 한 줄(ListRow 와 같은 구분선·여백 — 안에 폼이 있어 ListRow 슬롯에 맞지 않음). */
const ROW = "border-b border-line py-3 text-sm last:border-b-0";

/** 성향 옆 패널(알기, `?axis=`): 가설 · 근거 · 모르는 것. 1024+ 옆 패널, 폰 하단 시트. */
export function AxisPanel({ axis, busyEvidenceId, recordHref, onClose, onExclude, onConfirmCaution, retire, build }: AxisPanelProps) {
  const t = useT();
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={axis.label} desktop="side"
      description={`${t("members.axis.confidence", { level: CONFIDENCE_LABEL[axis.confidence] })} · ${evidenceSummary(axis)}`}
      footer={<Button asChild variant="secondary"><RouterLink href={recordHref}>{t("members.axis.record")}</RouterLink></Button>}>
      <div className="flex flex-col gap-4">
        <Section headingLevel={3} title={t("members.hypotheses")}>
          {axis.hypotheses.length === 0 ? <NoHypothesis axis={axis} build={build} /> : (
            <List>{axis.hypotheses.map((h) => <HypothesisItem key={h.id} h={h} retire={retire} />)}</List>
          )}
          <SaveError message={retire.error} />
          <RetiredList retired={axis.retired} retire={retire} />
        </Section>
        <Section headingLevel={3} title={t("members.evidence")}>
          {axis.evidence.length === 0 ? <p className="text-sm text-fg-secondary">{t("members.evidence_empty")}</p> : (
            <List>
              {axis.evidence.map((e) => (
                <EvidenceItem key={e.id} e={e} hypotheses={axis.hypotheses} busy={busyEvidenceId === e.id} onExclude={onExclude} onConfirmCaution={onConfirmCaution} />
              ))}
            </List>
          )}
        </Section>
        <Unknowns axis={axis} />
      </div>
    </Sheet>
  );
}

function HypothesisItem({ h, retire }: { h: Hypothesis; retire: RetireActions }) {
  const t = useT();
  return (
    <li className={ROW}>
      <p className="text-fg">· {h.statement}</p>
      {h.judging ? <p className="pl-3 text-xs text-warning">{t("members.judging_tag")}</p> : null}
      {h.origin === "judgment" ? <p className="pl-3 text-xs text-fg-secondary">{judgmentBasis(h)} — {t("members.judgment.not_counted")}</p> : null}
      <p className="pl-3 text-xs text-fg-secondary">
        {polarityTag(h.polarity)} · {h.situation ? `${t("members.condition", { situation: h.situation })} · ` : ""}{t("members.axis.confidence", { level: CONFIDENCE_LABEL[h.confidence] })}
        {h.confidence === "conflict" ? ` (${conflictLabel(h.saidDidConflict)})` : ""}
        {` · ${t("members.axis.counts", { support: h.supportCount, contra: h.contraCount, said: h.saidCount, did: h.didCount })}`}
      </p>
      <RetireForm hypothesisId={h.id} retire={retire} />
    </li>
  );
}

interface EvidenceItemProps {
  e: Evidence;
  hypotheses: Hypothesis[];
  busy: boolean;
  onExclude: (evidenceId: string, excluded: boolean, reason?: string) => void;
  onConfirmCaution: (evidenceId: string) => void;
}

function EvidenceItem({ e, hypotheses, busy, onExclude, onConfirmCaution }: EvidenceItemProps) {
  const t = useT();
  const [asking, setAsking] = useState(false);
  const [reason, setReason] = useState("");
  const statement = (id: string) => hypotheses.find((h) => h.id === id)?.statement ?? t("members.hypothesis_unused");
  return (
    <li className={`${ROW} ${e.excludedAt ? "text-fg-muted" : "text-fg"}`}>
      <p>
        ▸ {shortDate(e.observedAt)} {SOURCE_LABEL[e.sourceKind]}{paren(`${evidenceKind(e.mode, e.grade)} · ${polarityTag(e.polarity, e.explanationCheck)}${e.autoAt ? ` · ${t("members.evidence_auto")}` : ""}`)} {quoted(e.quote)}
        {e.situation ? <span className="text-fg-secondary"> · {t("members.situation", { situation: e.situation })}</span> : null}
      </p>
      {e.polarity === "caution" && e.explanationCheck === "pending" && !e.excludedAt ? (
        <p role="note" className="flex flex-wrap items-center gap-1 pl-3 text-xs text-fg-secondary">
          {t("members.explained_note")}
          <Button variant="ghost" size="sm" disabled={busy} onClick={() => onConfirmCaution(e.id)}>{t("members.confirm_caution")}</Button>
        </p>
      ) : null}
      {e.judging && e.behavior ? <p className="pl-3 text-xs text-warning">{t("members.behavior", { behavior: e.behavior })} · {t("members.judging_tag")}</p> : null}
      {e.links.map((l) => (
        <p key={l.hypothesisId} className="pl-3 text-xs text-fg-secondary">{t(l.stance === "support" ? "members.stance.support" : "members.stance.contradict")}: {statement(l.hypothesisId)}</p>
      ))}
      {e.excludedAt ? (
        <p className="flex flex-wrap items-center gap-1 pl-3 text-xs">
          {t("members.excluded")}{e.excludeReason ? `: "${e.excludeReason}"` : ""} · {t("members.excluded_note")}
          <Button variant="ghost" size="sm" disabled={busy} onClick={() => onExclude(e.id, false)}>{t("members.revive")}</Button>
        </p>
      ) : asking ? (
        <form className="mt-2 flex gap-2 pl-3" onSubmit={(ev) => { ev.preventDefault(); onExclude(e.id, true, reason.trim() || undefined); setAsking(false); }}>
          <TextField label={<span className="sr-only">{t("members.exclude_reason")}</span>} placeholder={t("members.exclude_reason_optional")} value={reason} onValueChange={({ value }) => setReason(value)} inputProps={{ maxLength: 200 }} />
          <Button type="submit" variant="secondary" loading={busy}>{t("members.exclude")}</Button>
          <Button variant="ghost" onClick={() => setAsking(false)}>{t("common.cancel")}</Button>
        </form>
      ) : (
        <Button variant="ghost" size="sm" className="ml-1" onClick={() => setAsking(true)}>{t("members.exclude_ask")}</Button>
      )}
    </li>
  );
}

/**
 * 가설이 없을 때: 근거도 없으면 "아직 가설이 없어요"(모르는 것에서 다음 면담에 묻기를 권함),
 * 근거는 있으면 "근거 n건 · 가설 없음" + [가설 세우기]("근거 있음"과 "근거 없음"이 함께 나오지 않게).
 */
function NoHypothesis({ axis, build }: { axis: AxisCard; build: BuildActions }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  if (axis.coverage !== "evidence_only") { return <p className="text-sm text-fg-secondary">{t("members.no_hypothesis")}</p>; }
  return (
    <div className="flex flex-col gap-2">
      <p className="flex flex-wrap items-center gap-2 text-sm text-fg-secondary">
        {t("members.evidence_no_hypothesis", { count: axis.evidenceCount })}
        {open ? null : <Button variant="secondary" size="sm" onClick={() => setOpen(true)}>{t("members.build")}</Button>}
      </p>
      {open ? <HypothesisBuildForm axis={axis} build={build} onCancel={() => setOpen(false)} /> : null}
    </div>
  );
}

/** 모르는 것: 규칙으로만 고른 안내(AI 추론 없음). '모름'은 숨기지 않고 다음에 물을 것으로 바꾼다. */
function Unknowns({ axis }: { axis: AxisCard }) {
  const t = useT();
  const notes: string[] = [];
  if (axis.coverage === "none") { notes.push(t("members.unknown.no_evidence")); }
  if (axis.confidence === "conflict") { notes.push(t("members.unknown.conflict")); }
  if (axis.evidenceCount > 0 && axis.didCount === 0) { notes.push(t("members.unknown.no_did")); }
  if (axis.hypotheses.some((h) => h.situation) && !axis.hypotheses.some((h) => !h.situation)) {
    notes.push(t("members.unknown.only_conditional"));
  }
  if (notes.length === 0) { return null; }
  return (
    <Section headingLevel={3} title={t("members.unknowns")}>
      <ul className="flex flex-col gap-1 text-sm text-fg">{notes.map((n) => <li key={n}>· {n}</li>)}</ul>
    </Section>
  );
}

/** 가설 은퇴: 사유를 적어야 은퇴할 수 있다(지우지 않음, 되살리기 가능). */
function RetireForm({ hypothesisId, retire }: { hypothesisId: string; retire: RetireActions }) {
  const t = useT();
  const [asking, setAsking] = useState(false);
  const [reason, setReason] = useState("");
  const busy = retire.busyId === hypothesisId;
  if (!asking) {
    return <Button variant="ghost" size="sm" className="ml-1" onClick={() => setAsking(true)}>{t("members.retire_ask")}</Button>;
  }
  return (
    <form className="mt-2 flex gap-2 pl-3" onSubmit={(ev) => { ev.preventDefault(); retire.onRetire(hypothesisId, reason.trim()); setAsking(false); }}>
      <TextField label={<span className="sr-only">{t("members.retire_reason")}</span>} required placeholder={t("members.retire_reason_example")} value={reason} onValueChange={({ value }) => setReason(value)} inputProps={{ maxLength: 200 }} />
      <Button type="submit" variant="secondary" loading={busy} disabled={!reason.trim()}>{t("members.retire")}</Button>
      <Button variant="ghost" onClick={() => setAsking(false)}>{t("common.cancel")}</Button>
    </form>
  );
}

/** 은퇴한 가설: 접어서 보이고, 되살리면 다시 계산에 들어간다. */
function RetiredList({ retired, retire }: { retired: RetiredHypothesis[]; retire: RetireActions }) {
  const t = useT();
  if (retired.length === 0) { return null; }
  return (
    <details className="mt-2 text-sm">
      <summary className="min-h-touch cursor-pointer py-2 text-fg-secondary">{t("members.retired_list", { count: retired.length })}</summary>
      <List>
        {retired.map((h) => (
          <li key={h.id} className={`${ROW} text-fg-muted`}>
            <p>· {h.statement}{h.situation ? ` (${t("members.condition", { situation: h.situation })})` : ""}</p>
            <p className="flex flex-wrap items-center gap-1 pl-3 text-xs">
              {t("members.retired_on", { date: kstDate(h.retiredAt), reason: h.retireReason })}
              <Button variant="ghost" size="sm" loading={retire.busyId === h.id} onClick={() => retire.onRevive(h.id)}>{t("members.revive")}</Button>
            </p>
          </li>
        ))}
      </List>
    </details>
  );
}
