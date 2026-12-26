import { useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router-dom";
import { usePageActionHandlers } from "@/src/app/pageActionsContext";
import { errorMessage } from "@/src/shared/api/client";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { dataKeys, exportHref, getRetention, resetAll, setRetention, type RawNotePolicy, type Retention } from "@/src/shared/api/data";
import { listMembers, teamKeys } from "@/src/shared/api/team";
import { kstDate } from "@/src/shared/lib/format";
import { Button, List, ListRow, RadioGroup, Section, Select, Skeleton, useConfirm, useToast } from "@forgen-team/ui";
import { LoadError } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { SaveError } from "@/src/shared/ui/SaveError";
import { PRINCIPLE_KEYS, usePrinciplesAck } from "./Principles";

/** 설정 › 데이터: 원칙 · 내보내기(?member= 미리 고름) · 면담 원문 보관. 페이지 동작 "전체 삭제"(위험)는 확인 창 → 삭제. */
export function DataPage() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const toast = useToast();
  const reset = useMutation({ mutationFn: resetAll });
  const t = useT();
  const wipe = async () => {
    const members = await queryClient.fetchQuery({ queryKey: teamKeys.members, queryFn: listMembers, staleTime: 0 });
    const ok = await confirm({
      title: t("settings.data.reset_title"), description: t("settings.data.reset_desc", { count: members.length }),
      confirmLabel: t("app.action.data_reset"), tone: "danger", typeToConfirm: t("common.reset_word"),
    });
    if (!ok) { return; }
    try {
      await reset.mutateAsync();
    } catch (error) {
      toast.show(errorMessage(error), { tone: "danger" });
      return;
    }
    void queryClient.invalidateQueries();
    navigate("/", { replace: true });
    toast.show(t("settings.data.reset_done"));
  };
  usePageActionHandlers({ "data-reset": () => void wipe().catch((error: unknown) => toast.show(errorMessage(error), { tone: "danger" })) });
  return (
    <Page title={t("app.title.data")} back={{ to: "/settings", label: t("app.nav.settings") }} kind="read">
      <PrinciplesSection />
      <ExportSection />
      <RetentionSection />
    </Page>
  );
}

function PrinciplesSection() {
  const ack = usePrinciplesAck();
  const t = useT();
  return (
    <Section title={t("settings.data.principles")} description={ack.data ? t("settings.data.principles_acked", { date: kstDate(ack.data) }) : undefined}>
      <List aria-label={t("settings.data.principles")}>
        {PRINCIPLE_KEYS.map((key) => <ListRow key={key} title={t(key)} />)}
      </List>
    </Section>
  );
}

function ExportSection() {
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const [params] = useSearchParams();
  // 팀원 화면의 '내보내기'(?member=)로 오면 그 팀원을 골라 둔다.
  const [member, setMember] = useState(() => params.get("member") ?? "");
  const t = useT();
  return (
    <Section title={t("settings.data.export")}>
      <div className="flex flex-col gap-4">
        <p role="note" className="bg-warning-subtle px-3 py-2 text-sm text-fg">{t("settings.data.export_warning")}</p>
        <div className="flex flex-wrap gap-2">
          <Button asChild variant="secondary"><a href={exportHref("json")} download>{t("settings.data.export_all_json")}</a></Button>
          <Button asChild variant="secondary"><a href={exportHref("md")} download>{t("settings.data.export_all_md")}</a></Button>
        </div>
        <div className="flex flex-wrap items-end gap-2">
          <Select label={t("settings.data.by_member")} className="min-w-48" placeholder={t("settings.pick_member")} value={member} onValueChange={setMember}
            options={(members.data ?? []).map((m) => ({ value: m.id, label: m.displayName }))} />
          {member ? (
            <>
              <Button asChild variant="secondary"><a href={exportHref("md", member)} download>Markdown</a></Button>
              <Button asChild variant="secondary"><a href={exportHref("json", member)} download>JSON</a></Button>
            </>
          ) : null}
        </div>
      </div>
    </Section>
  );
}

const POLICIES: { value: RawNotePolicy; label: MessageKey }[] = [
  { value: "keep", label: "settings.data.keep" },
  { value: "purge_90d", label: "settings.data.purge_90d" },
];

function RetentionSection() {
  const queryClient = useQueryClient();
  const retention = useQuery({ queryKey: dataKeys.retention, queryFn: getRetention });
  const t = useT();
  const change = useMutation({
    mutationFn: setRetention,
    onSuccess: (r: Retention) => queryClient.setQueryData(dataKeys.retention, r),
  });
  let body: ReactNode;
  if (retention.isPending) {
    body = <div aria-busy="true" aria-label={t("common.loading")}><Skeleton lines={3} /></div>;
  } else if (retention.isError) {
    body = <LoadError compact what={t("settings.data.retention_what")} error={retention.error} onRetry={() => void retention.refetch()} retrying={retention.isFetching} />;
  } else {
    body = (
      <div className="flex flex-col gap-2 text-sm">
        <RadioGroup label={<span className="sr-only">{t("settings.data.raw_note")}</span>} options={POLICIES.map((p) => ({ value: p.value, label: t(p.label) }))} value={retention.data.rawNote}
          onValueChange={(v) => change.mutate(v as RawNotePolicy)} />
        {retention.data.rawNote === "purge_90d" ? <p className="text-fg-muted">{t("settings.data.scheduled_purges", { count: retention.data.scheduledPurges })}</p> : null}
        <p className="text-fg-muted">{t("settings.data.ai_call_days", { days: retention.data.aiCallDays })}</p>
      </div>
    );
  }
  return (
    <Section title={t("settings.data.raw_note")}>
      {body}
      <SaveError error={change.error} className="mt-2" />
    </Section>
  );
}
