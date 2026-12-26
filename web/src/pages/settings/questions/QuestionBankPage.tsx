import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { errorMessage } from "@/src/shared/api/client";
import { addBankScenario, scenarioKeys, setScenarioEnabled, type Scenario } from "@/src/shared/api/scenarios";
import { Button, Chip, EmptyState, List, ListRow, ListSkeleton, Menu, Select, Sheet, TextField, useToast } from "@forgen-team/ui";
import { useT } from "@/src/shared/i18n";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { SaveError } from "@/src/shared/ui/SaveError";
import { KIND_SHORT } from "../../prep/labels";
import { axesOf, useBank } from "../../prep/PrepAddForms";

/** 설정 › 질문 은행: 성향 칩(`?axis=`)으로 거른 목록, 행 ⋯ 로 끄기·다시 켜기, 페이지 동작 "질문 추가"(`?new=1` 시트). 끈 질문은 엔진이 고르지 않는다. */
export function QuestionBankPage() {
  const bank = useBank();
  const [params] = useSearchParams();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const toast = useToast();
  const t = useT();
  const refresh = () => queryClient.invalidateQueries({ queryKey: scenarioKeys.bank });
  const toggle = useMutation({ mutationFn: (s: Scenario) => setScenarioEnabled(s.id, !s.enabled), onSuccess: refresh });
  const axes = bank.data ? axesOf(bank.data) : [];
  const current = axes.find((a) => a.key === params.get("axis"))?.key ?? axes[0]?.key ?? "";
  const items = (bank.data ?? []).filter((s) => s.axisKey === current);
  const pick = (axis: string) => navigate(`${pathname}?axis=${encodeURIComponent(axis)}`, { replace: true });
  const closeSheet = () => {
    const next = new URLSearchParams(params);
    next.delete("new");
    const q = next.toString();
    navigate(q ? `${pathname}?${q}` : pathname, { replace: true });
  };
  const change = (s: Scenario) => toggle.mutate(s, { onSuccess: () => toast.show(t(s.enabled ? "settings.questions.turned_off" : "settings.questions.turned_on")) });
  return (
    <Page title={t("app.title.questions")} back={{ to: "/settings", label: t("app.nav.settings") }} kind="read">
      {axes.length > 0 ? (
        <div role="group" aria-label={t("settings.questions.trait")} className="flex flex-wrap gap-2">
          {axes.map((a) => <Chip key={a.key} selected={a.key === current} onSelectedChange={() => pick(a.key)}>{a.label}</Chip>)}
        </div>
      ) : null}
      {bank.isPending ? <div aria-busy="true" aria-label={t("common.loading")}><ListSkeleton rows={6} /></div> : null}
      {bank.isError ? <LoadError what={t("settings.questions.what")} error={bank.error} onRetry={() => void bank.refetch()} retrying={bank.isFetching} /> : null}
      {bank.data && axes.length === 0 ? <EmptyState title={t("settings.questions.empty")} description={t("settings.questions.empty_desc")} /> : null}
      <SaveError error={toggle.error} />
      {items.length > 0 ? (
        <List aria-label={t("settings.questions.list")}>
          {items.map((s) => (
            <ListRow key={s.id} metaLines={2}
              title={s.enabled ? s.text : <span className="text-fg-muted line-through">{s.text}</span>}
              meta={s.enabled ? KIND_SHORT[s.kind] : `${KIND_SHORT[s.kind]} · ${t("settings.questions.off")}`}
              trailing={<Menu label={t("settings.questions.more")} items={[{ key: "toggle", label: t(s.enabled ? "settings.turn_off" : "settings.turn_on_again"), onSelect: () => change(s) }]} />} />
          ))}
        </List>
      ) : null}
      {params.get("new") === "1" ? <AddSheet axes={axes} defaultAxis={current} onClose={closeSheet} /> : null}
    </Page>
  );
}

/** 질문 추가 시트: 질문 + 성향(질문을 근거와 잇는 데 필요). 종류는 선호(A)로 둔다. */
function AddSheet({ axes, defaultAxis, onClose }: { axes: { key: string; label: string }[]; defaultAxis: string; onClose: () => void }) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const [text, setText] = useState("");
  const [axisKey, setAxisKey] = useState(defaultAxis);
  const t = useT();
  const add = useMutation({
    mutationFn: addBankScenario,
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: scenarioKeys.bank }); onClose(); toast.show(t("settings.questions.added")); },
  });
  const ready = text.trim() !== "" && axisKey !== "";
  const submit = (e?: FormEvent) => { e?.preventDefault(); if (ready) { add.mutate({ axisKey, kind: "A_pref", text: text.trim() }); } };
  return (
    <Sheet open onOpenChange={(open) => { if (!open) { onClose(); } }} title={t("app.action.question_add")} desktop="dialog"
      footer={(
        <>
          <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="primary" loading={add.isPending} disabled={!ready} onClick={() => submit()}>{t("app.action.question_add")}</Button>
        </>
      )}>
      <form aria-label={t("app.action.question_add")} onSubmit={submit} className="flex flex-col gap-4">
        <TextField multiline label={t("settings.questions.question")} value={text} textareaProps={{ maxLength: 300 }} onValueChange={({ value }) => setText(value)} />
        <Select label={t("settings.questions.trait")} value={axisKey} onValueChange={setAxisKey} options={axes.map((a) => ({ value: a.key, label: a.label }))} />
        <SaveError message={add.isError ? errorMessage(add.error) : null} />
      </form>
    </Sheet>
  );
}
