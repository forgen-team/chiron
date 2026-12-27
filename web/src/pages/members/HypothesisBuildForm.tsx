import { useState } from "react";
import type { AxisCard, HypothesisCreate, Polarity } from "@/src/shared/api/team";
import { Button, Checkbox, Select, TextField } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { quoted } from "@/src/shared/lib/quote";
import { SaveError } from "@/src/shared/ui/SaveError";
import { evidenceKind, POLARITY_OPTIONS, polarityTag, shortDate } from "./labels";

/** 가설 세우기(근거는 있으나 가설 없는 축): 문장 + 강점·주의할 점 + 지지할 근거. */
export interface BuildActions {
  busy: boolean;
  error: string | null;
  onBuild: (input: Omit<HypothesisCreate, "axisKey">) => void;
}

/** 지금 쓰는 가설에 이어지지 않은, 계산에 들어가는 근거 — 기본으로 모두 고른다. */
function openEvidence(axis: AxisCard) {
  const active = new Set(axis.hypotheses.map((h) => h.id));
  return axis.evidence.filter((e) => !e.excludedAt && !e.links.some((l) => active.has(l.hypothesisId)));
}

/** 고른 근거 대부분이 주의할 점이면 주의할 점, 아니면 강점으로 시작한다(바꿀 수 있음). */
function majority(axis: AxisCard, ids: string[]): Polarity {
  const picked = axis.evidence.filter((e) => ids.includes(e.id));
  return picked.filter((e) => e.polarity === "caution").length * 2 > picked.length ? "caution" : "strength";
}

export function HypothesisBuildForm({ axis, build, onCancel }: { axis: AxisCard; build: BuildActions; onCancel: () => void }) {
  const t = useT();
  const candidates = openEvidence(axis);
  const [ids, setIds] = useState(() => candidates.map((e) => e.id));
  const [statement, setStatement] = useState("");
  const [polarity, setPolarity] = useState<Polarity>(() => majority(axis, candidates.map((e) => e.id)));
  const toggle = (id: string, on: boolean) => setIds((cur) => (on ? [...cur, id] : cur.filter((x) => x !== id)));
  return (
    <form aria-label={t("members.build")} className="flex flex-col gap-3 border border-line bg-canvas-subtle p-3"
      onSubmit={(ev) => { ev.preventDefault(); build.onBuild({ statement: statement.trim(), polarity, evidenceIds: ids }); }}>
      <TextField label={t("members.build.statement")} required placeholder={t("members.build.statement_example")} value={statement}
        onValueChange={({ value }) => setStatement(value)} inputProps={{ maxLength: 300 }} />
      <Select label={t("members.polarity_label")} value={polarity} onValueChange={(v) => setPolarity(v as Polarity)} options={POLARITY_OPTIONS} />
      <fieldset className="flex flex-col gap-1 text-sm">
        <legend className="mb-1 text-xs text-fg-secondary">{t("members.build.supporting")}</legend>
        {candidates.map((e) => (
          <Checkbox key={e.id} checked={ids.includes(e.id)} onCheckedChange={(v) => toggle(e.id, v === true)}
            label={`${shortDate(e.observedAt)} ${evidenceKind(e.mode, e.grade)} · ${polarityTag(e.polarity, e.explanationCheck)} ${quoted(e.quote)}`} />
        ))}
      </fieldset>
      <SaveError message={build.error} />
      <div className="flex gap-2">
        <Button type="submit" variant="secondary" loading={build.busy} disabled={!statement.trim()}>{t("members.build")}</Button>
        <Button variant="ghost" onClick={onCancel}>{t("common.cancel")}</Button>
      </div>
    </form>
  );
}
