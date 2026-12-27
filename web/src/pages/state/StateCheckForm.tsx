import { useEffect, useId, useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { todayInput } from "@/src/pages/members/labels";
import { createChecks, type BasisMode, type ChecksInput, type StateCheck } from "@/src/shared/api/state";
import { Button, Section, TextField } from "@forgen-team/ui";
import { LevelChoice } from "@/src/shared/ui/LevelChoice";
import { Radio } from "@/src/shared/ui/Radio";
import { SaveError } from "@/src/shared/ui/SaveError";
import { DayField } from "@/src/shared/ui/DayField";
import { useT } from "@/src/shared/i18n";
import { MODE_TEXT, STATE_AXES, STATE_AXIS_SHORT, STATE_SCALE } from "./labels";

/** 상태 한 줄의 입력. level: undefined = 안 고름(건너뜀), null = 모름. */
interface Row { level: number | null | undefined; note: string }

type Rows = Record<string, Row>;

const emptyRows = (): Rows => Object.fromEntries(STATE_AXES.map((a) => [a, { level: undefined, note: "" }]));

interface StateCheckFormProps {
  memberId: string;
  sourceKind: ChecksInput["sourceKind"];
  sourceId?: string;
  /** 본·들은 날 기본값(면담 기록이면 면담한 날). */
  defaultDate?: string;
  heading?: string;
  /** 저장 버튼을 주 버튼으로(시트처럼 이 폼이 화면의 주 동작일 때). 다른 화면 안에 끼면 false. */
  primary?: boolean;
  onSaved?: (checks: StateCheck[]) => void;
  onCancel?: () => void;
  /** "sheet" = 기록 시트 안(제목·버튼 줄 없음, 근거 한 줄 하나). 기본 "card" = 화면 안에 끼는 카드 폼. */
  variant?: "card" | "sheet";
  /** sheet 일 때 시트 푸터의 저장 버튼이 이 폼을 제출하도록 form 에 붙이는 id. */
  formId?: string;
  /** 저장 중인지 알려 준다(시트 푸터의 저장 버튼 로딩용). */
  onBusyChange?: (busy: boolean) => void;
}

/** 값 저장: 성공하면 그 팀원의 상태 query 를 다시 불러오고 onDone. */
function useSaveChecks(memberId: string, onDone: (checks: StateCheck[]) => void, onBusyChange?: (busy: boolean) => void) {
  const queryClient = useQueryClient();
  const save = useMutation({
    mutationFn: (input: ChecksInput) => createChecks(memberId, input),
    onSuccess: async (checks) => {
      await queryClient.invalidateQueries({ queryKey: ["state", memberId] });
      onDone(checks);
    },
  });
  useEffect(() => {
    onBusyChange?.(save.isPending);
    return () => onBusyChange?.(false);
  }, [save.isPending, onBusyChange]);
  return save;
}

/**
 * 상태 체크 입력((9)): 4값 × ①~⑤·모름 + 근거 한 줄, 근거 구분(본인이 말함/내가 봄) 필수.
 * 고른 값만 저장한다(건너뛰어도 돼요). variant="sheet" 면 기록 시트용(근거 한 줄 하나를 고른 값 모두에 적용).
 */
export function StateCheckForm(props: StateCheckFormProps) {
  return props.variant === "sheet" ? <StateCheckSheetForm {...props} /> : <StateCheckCardForm {...props} />;
}

/** 기록 시트의 상태 체크: 값 4개 + 근거 한 줄 + 근거 구분. 본·들은 날은 오늘. */
function StateCheckSheetForm({ memberId, sourceKind, sourceId, defaultDate, formId, onSaved, onBusyChange }: StateCheckFormProps) {
  const t = useT();
  const id = useId();
  const [levels, setLevels] = useState<Record<string, number | null | undefined>>({});
  const [note, setNote] = useState("");
  const [mode, setMode] = useState<BasisMode>("said");
  const [problem, setProblem] = useState<string | null>(null);
  const save = useSaveChecks(memberId, (checks) => onSaved?.(checks), onBusyChange);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const picked = STATE_AXES.filter((a) => levels[a] !== undefined);
    const issue = picked.length === 0 ? t("state.form.pick_one") : !note.trim() ? t("state.form.note_needed") : null;
    setProblem(issue);
    if (issue) { return; }
    save.mutate({
      observedAt: defaultDate ?? todayInput(), sourceKind, sourceId,
      checks: picked.map((a) => ({ axisKey: a, level: levels[a] ?? null, basisNote: note.trim(), basisMode: mode })),
    });
  };
  return (
    <form id={formId} onSubmit={submit} aria-label={t("app.record.state")} className="flex flex-col gap-4">
      {STATE_AXES.map((axis) => (
        <div key={axis} className="flex flex-col gap-2">
          <AxisName axis={axis} />
          <LevelPicker id={`${id}-${axis}`} axis={axis} level={levels[axis]} onPick={(level) => setLevels((l) => ({ ...l, [axis]: level }))} />
        </div>
      ))}
      <TextField label={t("state.note")} description={t("state.note_example")} placeholder={t("state.note_hint")} value={note} onValueChange={({ value }) => setNote(value)} inputProps={{ maxLength: 200 }} />
      <BasisChoice name={`${id}-mode`} mode={mode} onChange={setMode} />
      <SaveError message={problem} />
      <SaveError error={save.error} />
    </form>
  );
}

function BasisChoice({ name, mode, onChange }: { name: string; mode: BasisMode | ""; onChange: (m: BasisMode) => void }) {
  const t = useT();
  return (
    <fieldset className="flex flex-wrap items-center gap-3 text-sm">
      <legend className="mb-2 text-sm font-medium text-fg">{t("state.basis")}</legend>
      {(["said", "did"] as const).map((m) => (
        <Radio key={m} className="gap-2" name={name} value={m} label={MODE_TEXT[m]} checked={mode === m} onChange={() => onChange(m)} />
      ))}
    </fieldset>
  );
}

function StateCheckCardForm({ memberId, sourceKind, sourceId, defaultDate, heading: givenHeading, primary = true, onSaved, onCancel, onBusyChange }: StateCheckFormProps) {
  const t = useT();
  const heading = givenHeading ?? t("app.record.state");
  const id = useId();
  const [rows, setRows] = useState<Rows>(emptyRows);
  const [mode, setMode] = useState<BasisMode | "">("");
  const [date, setDate] = useState(defaultDate ?? todayInput());
  const [problem, setProblem] = useState<string | null>(null);
  const save = useSaveChecks(memberId, (checks) => {
    setRows(emptyRows());
    setProblem(null);
    onSaved?.(checks);
  }, onBusyChange);
  const set = (axis: string, change: Partial<Row>) => setRows((r) => ({ ...r, [axis]: { ...r[axis], ...change } }));

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const picked = STATE_AXES.filter((a) => rows[a].level !== undefined);
    const issue = picked.length === 0 ? t("state.form.pick_level")
      : picked.some((a) => !rows[a].note.trim()) ? t("state.form.note_each")
        : mode === "" ? t("state.form.pick_mode", { said: MODE_TEXT.said, did: MODE_TEXT.did }) : null;
    setProblem(issue);
    if (issue || mode === "") { return; }
    save.mutate({
      observedAt: date, sourceKind, sourceId,
      checks: picked.map((a) => ({ axisKey: a, level: rows[a].level ?? null, basisNote: rows[a].note.trim(), basisMode: mode })),
    });
  };

  return (
    <Section headingLevel={3} title={heading} description={`${t("state.form.skip_ok")} · ${t("state.note_example")}`}>
      <form onSubmit={submit} aria-label={heading} className="flex flex-col gap-4">
        {STATE_AXES.map((axis) => <AxisRow key={axis} id={`${id}-${axis}`} axis={axis} row={rows[axis]} onChange={(c) => set(axis, c)} />)}
        <div className="flex flex-wrap items-end gap-x-6 gap-y-3">
          <BasisChoice name={`${id}-mode`} mode={mode} onChange={setMode} />
          <DayField label={t("state.form.date")} required value={date} onChange={setDate} max={todayInput()} />
        </div>
        <SaveError message={problem} />
        <SaveError error={save.error} />
        <div className="flex gap-2">
          <Button type="submit" variant={primary ? "primary" : "secondary"} loading={save.isPending}>{t("state.form.save")}</Button>
          {onCancel ? <Button variant="ghost" onClick={onCancel}>{t("common.close")}</Button> : null}
        </div>
      </form>
    </Section>
  );
}

const LEVELS = [1, 2, 3, 4, 5] as const;

/** 값 하나의 1~5·모름 고르기. level: undefined = 안 고름, null = 모름. */
export function LevelPicker({ id, axis, level, onPick }: { id: string; axis: string; level: number | null | undefined; onPick: (level: number | null) => void }) {
  const t = useT();
  const [low, , high] = STATE_SCALE[axis] ?? ["", "", ""];
  const label = STATE_AXIS_SHORT[axis] ?? axis;
  return (
    <fieldset className="flex flex-wrap items-center gap-1">
      <legend className="sr-only">{t("state.level_of", { axis: label })}</legend>
      {LEVELS.map((n) => (
        <LevelChoice key={n} name={id} value={String(n)} label={String(n)} title={`${label} ${n}${n === 1 && low ? ` (${low})` : n === 5 && high ? ` (${high})` : ""}`}
          checked={level === n} onPick={() => onPick(n)} />
      ))}
      <LevelChoice name={id} value="unknown" label={t("state.level_unknown")} title={`${label} ${t("state.unknown")}`} checked={level === null} onPick={() => onPick(null)} />
    </fieldset>
  );
}

/**
 * 값 이름 줄: 이름은 줄을 통째로 쓰고(낱말 중간에서 끊기지 않게), 1·5 의 뜻은 그 아래 작은 글씨.
 * 영어 이름(Motivation·Engagement)이 가장 길어 이름과 버튼을 한 줄에 두지 않는다.
 */
function AxisName({ axis }: { axis: string }) {
  const t = useT();
  const [low, , high] = STATE_SCALE[axis] ?? ["", "", ""];
  return (
    <div className="flex flex-col">
      <span className="text-sm font-medium text-fg">{STATE_AXIS_SHORT[axis] ?? axis}</span>
      {low && high ? <span className="text-xs text-fg-muted">{t("state.scale_ends", { low, high })}</span> : null}
    </div>
  );
}

/** 값 한 줄: 이름 줄 → 1~5·모름 버튼 줄 → 근거 한 줄(칸 폭을 다 씀). 좁은 칸에서도 버튼이 한 줄에 들어간다. */
function AxisRow({ id, axis, row, onChange }: { id: string; axis: string; row: Row; onChange: (c: Partial<Row>) => void }) {
  const t = useT();
  const label = STATE_AXIS_SHORT[axis];
  return (
    <div className="flex flex-col gap-2">
      <AxisName axis={axis} />
      <LevelPicker id={id} axis={axis} level={row.level} onPick={(level) => onChange({ level })} />
      <TextField label={<span className="sr-only">{t("state.note_of", { axis: label })}</span>} placeholder={t("state.note_hint")}
        value={row.note} onValueChange={({ value }) => onChange({ note: value })} inputProps={{ maxLength: 200 }} />
    </div>
  );
}
