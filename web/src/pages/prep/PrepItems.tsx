import type { Outcome } from "@/src/shared/api/meetings";
import { Checkbox, List, ListRow } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { KIND_SHORT } from "./labels";
import { RowMenu } from "@/src/shared/ui/RowMenu";

/** 면담 준비 한 줄 — 준비(PrepItem)든 기록된 면담의 질문(MeetingItem)이든 같은 모양으로 보인다. */
export interface PrepRow {
  scenarioId: string;
  kind: string;
  text: string;
  axisLabel: string;
  reason: string;
  sensitive?: boolean;
  outcome?: Outcome | null;
  /** 되돌리기(빼기 취소)가 같은 자리에 같은 값으로 다시 넣을 때 쓰는 값 — 준비 중인 면담의 행에만 있다 */
  position?: number;
  pickedBy?: "engine" | "user";
  answerNote?: string | null;
}

export interface PrepRowActions {
  busyId: string | null;
  onReplace: (row: PrepRow) => void;
  onRemove: (row: PrepRow) => void;
}

function rowMenu(t: ReturnType<typeof useT>, label: string, row: PrepRow, actions: PrepRowActions) {
  const busy = actions.busyId === row.scenarioId;
  return (
    <RowMenu label={label} items={[
      { key: "replace", label: t("prep.row.replace"), disabled: busy, onSelect: () => actions.onReplace(row) },
      { key: "remove", label: t("prep.row.remove"), disabled: busy, leaves: true, onSelect: () => actions.onRemove(row) },
    ]} />
  );
}

/** 이번 면담 질문: 「문장」 · 종류 · 왜, 행 ⋯ [바꾸기 · 빼기]. actions 가 없으면(기록한 면담) 읽기만. */
export function QuestionRows({ rows, actions }: { rows: PrepRow[]; actions?: PrepRowActions }) {
  const t = useT();
  return (
    <List aria-label={t("prep.questions")}>
      {rows.map((row, i) => (
        <ListRow key={row.scenarioId} title={t("prep.row.quoted", { text: row.text })} metaLines={2}
          meta={`${KIND_SHORT[row.kind] ?? row.kind} · ${row.sensitive ? t("prep.row.axis_light", { axis: row.axisLabel }) : row.axisLabel}${row.reason ? ` · ${t("prep.row.why", { reason: row.reason })}` : ""}`}
          trailing={actions ? rowMenu(t, t("prep.row.more_nth", { n: i + 1 }), row, actions) : undefined} />
      ))}
    </List>
  );
}

/** 면담 전까지 볼 것(관찰 과제): 봤으면 체크(기록 단계의 '봤음'과 같은 값). */
export function ObservationRows({ rows, actions, onCheck }: { rows: PrepRow[]; actions?: PrepRowActions; onCheck: (row: PrepRow, seen: boolean) => void }) {
  const t = useT();
  return (
    <List aria-label={t("prep.observations")}>
      {rows.map((row) => (
        <ListRow key={row.scenarioId} meta={row.axisLabel}
          title={<Checkbox label={row.text} checked={row.outcome === "observed"} onCheckedChange={(v: boolean) => onCheck(row, v)} />}
          trailing={actions ? rowMenu(t, t("prep.row.more_of", { text: row.text }), row, actions) : undefined} />
      ))}
    </List>
  );
}
