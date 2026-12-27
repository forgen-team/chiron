import { useState, type FormEvent } from "react";
import type { AxisCard, EvidenceCreate, Grade, Mode, Polarity, Stance } from "@/src/shared/api/team";
import { Button, fromISODay, RadioGroup, Select, TextField, toISODay, type CalendarDay } from "@forgen-team/ui";
import { t, useT, type MessageKey } from "@/src/shared/i18n";
import { DayField } from "@/src/shared/ui/DayField";
import { SaveError } from "@/src/shared/ui/SaveError";
import { GRADE_LABEL, POLARITY_OPTIONS, sensitiveNotice, todayInput } from "./labels";

type LinkChoice = "none" | "existing" | "new";
/** 첫 줄의 "무엇": 내가 봄 = G1(행동), 본인이 말함 = G2~G4(말), 전해 들음 = G5(전언). 세부 등급은 "더 적기"의 근거 종류. */
type What = "did" | "said" | "heard";

interface EvidenceFormProps {
  axes: AxisCard[];
  initialAxis: string;
  error: string | null;
  onSubmit: (input: EvidenceCreate) => void;
  /** 시트 푸터의 저장 버튼이 이 폼을 제출하도록 form 에 붙이는 id. */
  formId?: string;
}

const GRADES: Grade[] = ["G1", "G2", "G3", "G4", "G5"];
/** 고르기 목록(label 은 사전 키 — 그릴 때 options() 로 지금 언어 문구). */
const WHAT_OPTIONS: { value: What; label: MessageKey }[] = [
  { value: "did", label: "members.ev.what_did" },
  { value: "said", label: "members.ev.what_said" },
  { value: "heard", label: "members.ev.what_heard" },
];
const SOURCE_OPTIONS: { value: EvidenceCreate["sourceKind"]; label: MessageKey }[] = [
  { value: "observation", label: "members.ev.source_observation" },
  { value: "meeting", label: "members.ev.source_meeting" },
  { value: "manual", label: "members.ev.source_manual" },
];
const STANCE_OPTIONS: { value: Stance; label: MessageKey }[] = [
  { value: "support", label: "members.stance.support" },
  { value: "contradict", label: "members.stance.contradict" },
];

function options<V extends string>(list: { value: V; label: MessageKey }[]) {
  return list.map((o) => ({ value: o.value, label: t(o.label) }));
}

function whatOf(grade: Grade): What {
  if (grade === "G1") { return "did"; }
  return grade === "G5" ? "heard" : "said";
}

/** 첫 줄 "무엇"을 바꾸면 등급을 맞춘다. 이미 말(G2~G4)이면 고른 세부 등급을 그대로 둔다. */
function gradeForWhat(what: What, current: Grade): Grade {
  if (what === "did") { return "G1"; }
  if (what === "heard") { return "G5"; }
  return whatOf(current) === "said" ? current : "G2";
}

interface Draft {
  axisKey: string;
  grade: Grade;
  hearsayMode: Mode;
  polarity: Polarity;
  quote: string;
  situation: string;
  behavior: string;
  sourceKind: EvidenceCreate["sourceKind"];
  link: LinkChoice;
  hypothesisId: string;
  stance: Stance;
  statement: string;
}

/** 근거 → API 요청. 관찰일은 호출하는 쪽이 날짜 칸에서 넘긴다. G1 은 행동, G2~G4 는 말이라 mode 는 G5(전언)만 보낸다. */
export function toRequest(d: Draft, observedAt: string): EvidenceCreate {
  const situation = d.situation.trim() || undefined;
  const input: EvidenceCreate = {
    axisKey: d.axisKey, sourceKind: d.sourceKind, observedAt, grade: d.grade,
    mode: d.grade === "G5" ? d.hearsayMode : undefined, polarity: d.polarity,
    quote: d.quote.trim(), situation, behavior: d.behavior.trim() || undefined,
  };
  if (d.link === "existing" && d.hypothesisId) { input.links = [{ hypothesisId: d.hypothesisId, stance: d.stance }]; }
  if (d.link === "new") { input.newHypothesis = { statement: d.statement.trim(), situation, stance: d.stance }; }
  return input;
}

/** 빠진 칸 안내(없으면 null). */
function problemOf(d: Draft, day: CalendarDay | undefined): string | null {
  if (!d.axisKey || !d.quote.trim()) { return t("members.ev.problem_quote"); }
  if (!day) { return t("members.ev.problem_day"); }
  if (d.link === "existing" && !d.hypothesisId) { return t("members.ev.problem_hypothesis"); }
  if (d.link === "new" && !d.statement.trim()) { return t("members.ev.problem_statement"); }
  return null;
}

/**
 * 기록 시트의 근거 폼. 기본 모양은 성향·무엇·본 것·들은 것·상황, 나머지(근거 종류 G1~G5·한 행동·일어난 날·어디서·가설 연결)는 "더 적기" 안.
 * 저장하면 승인된 근거와 같은 표에 들어가고, 고른 가설의 확신도가 바로 다시 계산된다.
 */
export function EvidenceForm({ axes, initialAxis, error, onSubmit, formId }: EvidenceFormProps) {
  const tr = useT();
  const [d, setD] = useState<Draft>({
    axisKey: initialAxis || axes[0]?.key || "", grade: "G1", hearsayMode: "said", polarity: "strength", quote: "", situation: "", behavior: "",
    sourceKind: "observation", link: "none", hypothesisId: "", stance: "support", statement: "",
  });
  const [day, setDay] = useState<CalendarDay | undefined>(() => fromISODay(todayInput()));
  const [more, setMore] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setD((v) => ({ ...v, [key]: value }));
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const found = problemOf(d, day);
    setProblem(found);
    if (!found && day) { onSubmit(toRequest(d, toISODay(day))); }
  };
  return (
    <form id={formId} aria-label={tr("app.record.evidence_submit")} onSubmit={submit} className="flex flex-col gap-4">
      {/* 성향을 바꾸면 가설 연결을 비운다(가설은 성향마다 다르다). */}
      <Select label={tr("members.trait")} value={d.axisKey} onValueChange={(v) => setD((x) => ({ ...x, axisKey: v, link: "none", hypothesisId: "" }))}
        options={axes.map((a) => ({ value: a.key, label: a.label }))} />
      <RadioGroup label={tr("members.ev.what")} name={`${formId ?? "evidence"}-what`} value={whatOf(d.grade)}
        onValueChange={(v) => setD((x) => ({ ...x, grade: gradeForWhat(v as What, x.grade) }))} options={options(WHAT_OPTIONS)} />
      {/* 주의할 점(약점·위험)도 본 행동·들은 말 그대로 적는다. 새 가설은 이 구분을 따른다. */}
      <RadioGroup label={tr("members.polarity_label")} name={`${formId ?? "evidence"}-polarity`} value={d.polarity}
        onValueChange={(v) => set("polarity", v as Polarity)} options={POLARITY_OPTIONS} />
      <TextField multiline label={tr("members.ev.quote")} required description={sensitiveNotice()} value={d.quote} textareaProps={{ maxLength: 2000 }}
        onValueChange={({ value }) => set("quote", value)} />
      <TextField label={tr("members.ev.situation")} placeholder={tr("members.ev.situation_example")} value={d.situation}
        onValueChange={({ value }) => set("situation", value)} inputProps={{ maxLength: 200 }} />
      <Button variant="ghost" size="sm" className="self-start" aria-expanded={more} onClick={() => setMore(!more)}>{tr(more ? "members.ev.less" : "members.ev.more")}</Button>
      {more ? <MoreFields draft={d} axis={axes.find((a) => a.key === d.axisKey)} set={set} day={day} onDay={setDay} /> : null}
      <SaveError message={problem} />
      <SaveError message={error} />
    </form>
  );
}

interface MoreProps {
  draft: Draft;
  axis: AxisCard | undefined;
  set: <K extends keyof Draft>(key: K, value: Draft[K]) => void;
  day: CalendarDay | undefined;
  onDay: (day: CalendarDay | undefined) => void;
}

/** "더 적기": 근거 종류(G1~G5) · 전해 들은 것이 말인지 행동인지 · 한 행동 · 일어난 날 · 어디서 · 가설 연결. */
function MoreFields({ draft, axis, set, day, onDay }: MoreProps) {
  const tr = useT();
  return (
    <>
      <Select label={tr("members.ev.grade")} value={draft.grade} onValueChange={(v) => set("grade", v as Grade)}
        options={GRADES.map((g) => ({ value: g, label: `${g} ${GRADE_LABEL[g]}` }))} />
      {draft.grade === "G5" ? (
        <RadioGroup label={tr("members.ev.hearsay")} name="evidence-hearsay" value={draft.hearsayMode} onValueChange={(v) => set("hearsayMode", v as Mode)}
          options={[{ value: "said", label: tr("members.ev.hearsay_said") }, { value: "did", label: tr("members.ev.hearsay_did") }]} />
      ) : null}
      <TextField label={tr("members.ev.behavior")} placeholder={tr("members.ev.behavior_example")} value={draft.behavior}
        onValueChange={({ value }) => set("behavior", value)} inputProps={{ maxLength: 200 }} />
      <DayField label={tr("members.ev.day")} required max={todayInput()} value={day ? toISODay(day) : ""} onChange={(v) => onDay(v ? fromISODay(v) : undefined)} />
      <Select label={tr("members.ev.where")} value={draft.sourceKind} onValueChange={(v) => set("sourceKind", v as Draft["sourceKind"])} options={options(SOURCE_OPTIONS)} />
      <HypothesisLink draft={draft} axis={axis} set={set} />
    </>
  );
}

/** 이 근거가 어떤 가설을 지지·반대하는지. 새 가설은 문장을 사용자가 직접 쓴다. */
function HypothesisLink({ draft, axis, set }: Pick<MoreProps, "draft" | "axis" | "set">) {
  const tr = useT();
  const hypotheses = axis?.hypotheses ?? [];
  return (
    <>
      <RadioGroup label={tr("members.ev.link")} name="evidence-link" value={draft.link} onValueChange={(v) => set("link", v as LinkChoice)}
        options={[
          { value: "none", label: tr("members.ev.link_none") },
          { value: "existing", label: tr("members.ev.link_existing"), disabled: hypotheses.length === 0 },
          { value: "new", label: tr("members.ev.link_new") },
        ]} />
      {draft.link === "existing" ? (
        <Select label={tr("members.ev.link_pick")} placeholder={tr("members.ev.link_placeholder")} value={draft.hypothesisId} onValueChange={(v) => set("hypothesisId", v)}
          options={hypotheses.map((h) => ({ value: h.id, label: `${h.statement}${h.situation ? ` (${h.situation})` : ""}` }))} />
      ) : null}
      {draft.link === "new" ? (
        <TextField label={tr("members.build.statement")} description={tr("members.ev.statement_hint")} required
          placeholder={tr("members.ev.statement_example")}
          value={draft.statement} onValueChange={({ value }) => set("statement", value)} inputProps={{ maxLength: 300 }} />
      ) : null}
      {draft.link === "none" ? null : (
        <RadioGroup label={tr("members.ev.stance")} name="evidence-stance" value={draft.stance} onValueChange={(v) => set("stance", v as Stance)} options={options(STANCE_OPTIONS)} />
      )}
    </>
  );
}
