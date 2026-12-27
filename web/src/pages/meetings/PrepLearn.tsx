import { useEffect, useRef } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { withParam } from "@/src/app/pageActions";
import { CONFIDENCE_LABEL } from "@/src/pages/members/labels";
import { KIND_SHORT, PURPOSE_LABEL } from "@/src/pages/prep/labels";
import { BankSheet, OnceQuestionForm, axesOf, useBank } from "@/src/pages/prep/PrepAddForms";
import type { PrepRow, PrepRowActions } from "@/src/pages/prep/PrepItems";
import { errorMessage } from "@/src/shared/api/client";
import { meetingKeys, type MeetingView } from "@/src/shared/api/meetings";
import {
  addPrepItem, removePrepItem, replacePrepItem, reselectPrep, scenarioKeys, type PrepResult,
} from "@/src/shared/api/scenarios";
import type { AxisCard } from "@/src/shared/api/team";
import { Button, EmptyState, ListSkeleton, Section, useConfirm, useToast } from "@forgen-team/ui";
import { SaveError } from "@/src/shared/ui/SaveError";
import { useT } from "@/src/shared/i18n";

/** 준비를 바꾸는 요청들(대상 = 그 팀원의 준비 중인 면담). 결과(새 준비)는 query 캐시에 넣고, 면담 질문(meeting_items)도 다시 읽는다. */
export function usePrepMutations(memberId: string, meetingId: string, signal: string) {
  const queryClient = useQueryClient();
  const put = async (res: PrepResult) => {
    queryClient.setQueryData(scenarioKeys.prep(memberId), res);
    await queryClient.invalidateQueries({ queryKey: meetingKeys.one(meetingId), exact: true });
  };
  const seen = useRef(new Set<string>());
  const reselect = useMutation({ mutationFn: () => reselectPrep(memberId, signal), onSuccess: put });
  const replace = useMutation({
    mutationFn: (row: PrepRow) => replacePrepItem(memberId, row.scenarioId, [...seen.current], signal),
    onSuccess: put,
  });
  const remove = useMutation({ mutationFn: (row: PrepRow) => removePrepItem(memberId, row.scenarioId), onSuccess: put });
  const add = useMutation({ mutationFn: (input: Parameters<typeof addPrepItem>[1]) => addPrepItem(memberId, input), onSuccess: put });
  const addMany = useMutation({
    mutationFn: async (ids: string[]) => {
      let last: PrepResult | null = null;
      for (const scenarioId of ids) { last = await addPrepItem(memberId, { scenarioId }); }
      return last;
    },
    onSuccess: async (res) => { if (res) { await put(res); } },
  });
  return { reselect, replace, remove, add, addMany, seen };
}

export type PrepMutations = ReturnType<typeof usePrepMutations>;

/** 준비 줄 빼기·바꾸기(빼기는 되돌리기 토스트로 같은 자리에 다시 넣는다) — 알아 갈 것과 '더 보기'의 면담 전까지 볼 것이 같이 쓴다. */
export function usePrepRowActions(m: PrepMutations, view: MeetingView): PrepRowActions {
  const t = useT();
  const toast = useToast();
  const busyId = m.replace.isPending ? m.replace.variables?.scenarioId ?? null : m.remove.isPending ? m.remove.variables?.scenarioId ?? null : null;
  return {
    busyId,
    onReplace: (row) => m.replace.mutate(row),
    onRemove: (row) => m.remove.mutate(row, {
      onSuccess: () => toast.undo(t("meetings.question_removed"), () => m.add.mutate({
        scenarioId: row.scenarioId,
        // 같은 자리에 같은 이유·결과로 다시 넣는다(자리 정보가 없으면 맨 끝에 새로 고른 것으로).
        restore: row.position ? {
          position: row.position, reason: row.reason, pickedBy: row.pickedBy ?? "user",
          outcome: view.items.find((it) => it.scenarioId === row.scenarioId)?.outcome ?? "",
          answerNote: view.items.find((it) => it.scenarioId === row.scenarioId)?.answerNote ?? "",
        } : undefined,
      })),
    }),
  };
}

interface LearnProps {
  view: MeetingView;
  /** 이 면담이 그 팀원의 준비 중인 면담이면 그 준비(고치기 가능), 아니면 null(읽기만) */
  prep: PrepResult | null;
  prepLoading: boolean;
  axes: AxisCard[];
  signal: string;
  m: PrepMutations;
  actions: PrepRowActions;
}

/**
 * 알아 갈 것(질문 3개까지 · 민감 1개): 줄마다 축 · 수준 · 종류 · 민감 + [빼기].
 * 질문 바꾸기·다시 고르기·질문 은행·이번에만 쓸 질문은 아래 접힌 "질문 바꾸기·더하기" 안에.
 */
export function LearnSection({ view, prep, prepLoading, axes, signal, m, actions }: LearnProps) {
  const t = useT();
  const axisOf = (key: string) => axes.find((a) => a.key === key);
  const p = prep?.prep ?? null;
  const rows: PrepRow[] = p
    ? p.questions
    : view.items.filter((it) => it.kind !== "D_observe")
      .map((it) => ({ scenarioId: it.scenarioId, kind: it.kind, text: it.text, axisLabel: axisOf(it.axisKey)?.label ?? it.axisKey, reason: it.reason, sensitive: axisOf(it.axisKey)?.sensitive }));
  const keyOf = (row: PrepRow) => (p ? p.questions.find((q) => q.scenarioId === row.scenarioId)?.axisKey : view.items.find((it) => it.scenarioId === row.scenarioId)?.axisKey) ?? "";
  const metaOf = (row: PrepRow) => {
    const card = axisOf(keyOf(row));
    return [row.axisLabel, card ? CONFIDENCE_LABEL[card.confidence] : "", KIND_SHORT[row.kind] ?? row.kind, row.sensitive ? t("meetings.oo.sensitive") : ""].filter(Boolean).join(" · ");
  };
  let body;
  if (prepLoading) {
    body = <div aria-busy="true" aria-label={t("meetings.questions_loading")}><ListSkeleton rows={3} /></div>;
  } else if (rows.length === 0) {
    body = p
      ? <EmptyState title={t("meetings.none_picked")} action={<Button loading={m.reselect.isPending} onClick={() => m.reselect.mutate()}>{t("meetings.pick")}</Button>} />
      : <p className="py-2 text-sm text-fg-muted">{t("meetings.no_prepared")}</p>;
  } else {
    body = (
      <ul aria-label={t("meetings.oo.learn")} className="flex flex-col">
        {rows.map((row) => (
          <li key={row.scenarioId} className="flex items-start gap-3 border-t border-line py-3 first:border-t-0">
            <div className="min-w-0 flex-1">
              <p className="text-xs font-semibold text-accent-text">{metaOf(row)}</p>
              <p className="mt-1 text-sm text-fg">{row.text}</p>
            </div>
            {p ? (
              <Button variant="ghost" size="sm" loading={m.remove.isPending && actions.busyId === row.scenarioId}
                aria-label={`${t("meetings.oo.remove")}: ${row.text}`} onClick={() => actions.onRemove(row)}>{t("meetings.oo.remove")}</Button>
            ) : null}
          </li>
        ))}
      </ul>
    );
  }
  return (
    <Section title={t("meetings.oo.learn")} description={t("meetings.oo.learn_hint")}>
      <div className="flex flex-col gap-2">
        {body}
        {p && prep ? <LearnTools prep={prep} signal={signal} m={m} actions={actions} /> : null}
      </div>
    </Section>
  );
}

/** 접힌 "질문 바꾸기·더하기": 질문마다 [바꾸기] · [다시 고르기] · [질문 은행에서 고르기](?pick=1 시트) · 이번에만 쓸 질문. */
function LearnTools({ prep, signal, m, actions }: { prep: PrepResult; signal: string; m: PrepMutations; actions: PrepRowActions }) {
  const t = useT();
  const confirm = useConfirm();
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  const [params] = useSearchParams();
  const bank = useBank();
  const p = prep.prep!;
  useEffect(() => {
    // 바꾸기가 이미 본 질문으로 되돌아가지 않게, 이번 준비에 나온 질문을 모두 기억한다(쿨다운).
    for (const it of [...p.questions, ...p.observations]) { m.seen.current.add(it.scenarioId); }
  }, [p, m.seen]);
  const reselect = async () => {
    // 엔진이 고른 질문이 바뀔 때만 묻는다(내가 넣은 질문은 서버가 그대로 둔다).
    const overwrites = [...p.questions, ...p.observations].some((it) => it.pickedBy === "engine");
    const ok = !overwrites || await confirm({
      title: t("meetings.reselect_title"), description: t("meetings.reselect_body"), confirmLabel: t("meetings.reselect"), tone: "neutral",
    });
    if (ok) { m.reselect.mutate(); }
  };
  const closePick = () => {
    const next = new URLSearchParams(search);
    next.delete("pick");
    const query = next.toString();
    navigate(query ? `${pathname}?${query}` : pathname, { replace: true });
  };
  const taken = new Set([...p.questions, ...p.observations].map((it) => it.scenarioId));
  const axes = bank.data ? axesOf(bank.data) : [];
  const why = [
    signal && PURPOSE_LABEL[signal] ? t("meetings.for_signal", { signal: PURPOSE_LABEL[signal] }) : "",
    prep.context.settled ? t("meetings.settled") : "",
  ].filter(Boolean).join(" · ");
  const failed = [m.reselect, m.replace, m.remove].find((x) => x.isError);
  return (
    <>
      {why ? <p className="text-xs text-fg-secondary">{why}</p> : null}
      {failed ? <SaveError error={failed.error} /> : null}
      <details className="text-sm print:hidden" open={params.get("pick") === "1" || undefined}>
        <summary className="min-h-touch cursor-pointer py-2 text-fg-secondary">{t("meetings.oo.learn_tools")}</summary>
        <div className="flex flex-col gap-3 pb-2">
          {p.questions.length > 0 ? (
            <ol aria-label={t("meetings.oo.replace_list")} className="flex flex-col gap-1">
              {p.questions.map((q, i) => (
                <li key={q.scenarioId} className="flex items-center gap-2">
                  <span className="min-w-0 flex-1 truncate text-fg-secondary">{`${i + 1}. ${q.text}`}</span>
                  <Button variant="ghost" size="sm" loading={m.replace.isPending && actions.busyId === q.scenarioId}
                    aria-label={t("meetings.oo.replace_nth", { n: i + 1 })} onClick={() => actions.onReplace(q)}>{t("prep.row.replace")}</Button>
                </li>
              ))}
            </ol>
          ) : null}
          <span className="flex flex-wrap gap-1">
            <Button variant="ghost" size="sm" loading={m.reselect.isPending} onClick={() => void reselect()}>{t("meetings.reselect")}</Button>
            <Button variant="ghost" size="sm" onClick={() => navigate(withParam(pathname, search, "pick"))}>{t("meetings.pick_bank")}</Button>
          </span>
          <OnceQuestionForm axes={axes} defaultAxis={p.questions[0]?.axisKey ?? ""} busy={m.add.isPending}
            error={m.add.isError ? errorMessage(m.add.error) : null}
            onAdd={(input, done) => m.add.mutate({ new: input }, { onSuccess: done })} />
        </div>
      </details>
      <BankSheet open={params.get("pick") === "1"} taken={taken} busy={m.addMany.isPending}
        error={m.addMany.isError ? errorMessage(m.addMany.error) : null} onClose={closePick}
        onPick={(ids) => m.addMany.mutate(ids, { onSuccess: closePick })} />
    </>
  );
}
