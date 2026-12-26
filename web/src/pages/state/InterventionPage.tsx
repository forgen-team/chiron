import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";
import { usePageActionHandlers, usePageTitleParts } from "@/src/app/pageActionsContext";
import { shortDate, todayInput } from "@/src/pages/members/labels";
import {
  deleteIntervention, getIntervention, stateKeys, updateIntervention,
  type Comparison, type ComparisonCell, type Intervention, type Windows,
} from "@/src/shared/api/state";
import { Badge, Button, EmptyState, List, ListRow, Section, Table, TextField, useConfirm, useToast, type TableColumn } from "@forgen-team/ui";
import { LoadError, PageSkeleton } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { SaveError } from "@/src/shared/ui/SaveError";
import { useT } from "@/src/shared/i18n";
import { INTERVENTION_KIND } from "./labels";

/** 주소의 구간(기본 14/14/28). */
function windowsFrom(params: URLSearchParams): Windows {
  const n = (k: string, d: number) => { const v = Number(params.get(k)); return Number.isInteger(v) && v > 0 ? v : d; };
  return { before: n("before", 14), after: n("after", 14), later: n("later", 28) };
}

/** /members/:id/actions/:aid — 조치: 머리 meta 줄 · 전후 상태 체크 · 같은 기간 다른 일 · 내 메모. */
export function InterventionPage() {
  const t = useT();
  const { id = "", aid = "" } = useParams();
  const [params] = useSearchParams();
  const win = windowsFrom(params);
  const detail = useQuery({ queryKey: stateKeys.intervention(aid, win), queryFn: () => getIntervention(aid, win) });
  const iv = detail.data?.intervention;
  usePageTitleParts({ actionSummary: iv?.summary });
  return (
    <Page title={iv ? t("app.title.action_of", { summary: iv.summary }) : t("app.title.action")} kind="read" back={{ to: `/members/${encodeURIComponent(id)}?tab=state`, label: t("state.state") }}
      badge={iv?.endedOn ? <Badge tone="neutral">{t("state.ended_badge")}</Badge> : undefined}>
      {detail.isPending ? <PageSkeleton /> : null}
      {detail.isError ? <LoadError error={detail.error} onRetry={() => void detail.refetch()} retrying={detail.isFetching} /> : null}
      {detail.data ? <Detail memberId={id} iv={detail.data.intervention} cmp={detail.data.comparison} /> : null}
    </Page>
  );
}

function Detail({ memberId, iv, cmp }: { memberId: string; iv: Intervention; cmp: Comparison }) {
  const t = useT();
  const m = useInterventionActions(memberId, iv);
  usePageActionHandlers({ "action-end": iv.endedOn ? null : m.end, "action-delete": m.askDelete });
  const period = `${shortDate(iv.startedOn)}~${iv.endedOn ? shortDate(iv.endedOn) : ""}`;
  return (
    <>
      <p className="text-sm text-fg-secondary">{[INTERVENTION_KIND[iv.kind], period, iv.reason ? t("state.reason", { reason: iv.reason }) : null].filter(Boolean).join(" · ")}</p>
      <SaveError error={m.error} />
      {/* 표 아래 고정 한 줄(인과를 말하지 않는다) */}
      <Section title={t("state.compare")} description={t("state.no_cause")}>
        <ComparisonTable cmp={cmp} />
      </Section>
      <Section title={t("state.others")}>
        {cmp.otherEvents.length === 0 ? <EmptyState title={t("state.others_empty")} /> : (
          <List aria-label={t("state.others")}>
            {cmp.otherEvents.map((e) => <ListRow key={e.kind + e.id} title={`${shortDate(e.from)} · ${e.text}`} />)}
          </List>
        )}
      </Section>
      <Reflection iv={iv} />
    </>
  );
}

function useInterventionActions(memberId: string, iv: Intervention) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const toast = useToast();
  const t = useT();
  const refresh = async () => {
    await queryClient.invalidateQueries({ queryKey: ["intervention", iv.id] });
    await queryClient.invalidateQueries({ queryKey: stateKeys.interventions(memberId) });
  };
  // 끝남 표시는 되돌릴 수 있다 → 바로 실행 + 토스트 [되돌리기](끝난 날을 비운다).
  const setEnd = useMutation({ mutationFn: (endedOn: string) => updateIntervention(iv.id, { endedOn }), onSuccess: refresh });
  const remove = useMutation({
    mutationFn: () => deleteIntervention(iv.id),
    onSuccess: async () => {
      navigate(`/members/${encodeURIComponent(memberId)}?tab=state`, { replace: true });
      toast.show(t("state.deleted"));
      queryClient.removeQueries({ queryKey: ["intervention", iv.id] });
      await queryClient.invalidateQueries({ queryKey: stateKeys.member(memberId) });
    },
  });
  const end = () => setEnd.mutate(todayInput(), { onSuccess: () => toast.undo(t("state.marked_ended"), () => setEnd.mutate("")) });
  const askDelete = () => {
    void confirm({
      title: t("state.delete_title", { summary: iv.summary }), description: t("state.delete_body"),
      confirmLabel: t("state.delete"), tone: "danger",
    }).then((ok) => { if (ok) { remove.mutate(); } });
  };
  return { end, askDelete, error: setEnd.error ?? remove.error };
}

/** 체크 값 목록만(평균·차이·색 없음). */
function cellText(c: ComparisonCell, t: ReturnType<typeof useT>): string {
  if (c.count === 0) { return t("state.no_record"); }
  return [...c.values.map(String), ...Array.from({ length: c.unknown }, () => t("state.unknown"))].join(", ");
}

type Row = Comparison["rows"][number];

function ComparisonTable({ cmp }: { cmp: Comparison }) {
  const t = useT();
  const columns: TableColumn<Row>[] = [
    { key: "axis", header: t("state.state"), cell: (r) => r.label },
    ...cmp.periods.map((p, i): TableColumn<Row> => ({ key: p.label, header: p.label, cell: (r) => cellText(r.cells[i], t) })),
  ];
  return (
    <div className="flex flex-col gap-2">
      {cmp.rows.length > 0 ? <Table caption={t("state.compare")} columns={columns} rows={cmp.rows} rowKey={(r) => r.axis} /> : null}
      {cmp.shortAxes.length > 0 ? <p className="text-sm text-fg-secondary">{cmp.shortAxes.join("·")}: {cmp.shortText}</p> : null}
    </div>
  );
}

function Reflection({ iv }: { iv: Intervention }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const [text, setText] = useState(iv.reflection ?? "");
  const save = useMutation({
    mutationFn: () => updateIntervention(iv.id, { reflection: text.trim() }),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["intervention", iv.id] }); toast.show(t("state.memo_saved")); },
  });
  return (
    <Section title={t("state.memo")}>
      <form aria-label={t("state.memo")} className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
        <TextField multiline label={<span className="sr-only">{t("state.memo")}</span>} value={text} textareaProps={{ maxLength: 2000, "aria-label": t("state.memo") }}
          onValueChange={({ value }) => setText(value)} />
        <SaveError error={save.error} />
        <Button type="submit" variant="secondary" className="self-start" loading={save.isPending} disabled={text.trim() === (iv.reflection ?? "")}>{t("state.memo_save")}</Button>
      </form>
    </Section>
  );
}
