import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { cxKeys, getCXStatus, putCXSettings, type CXSettings, type CXSettingsInput, type CXStatusCounts } from "@/src/shared/api/cx";
import { useDemo } from "@/src/shared/api/demo";
import { useT } from "@/src/shared/i18n";
import { kstAgo } from "@/src/shared/lib/format";
import { Button, List, ListRow, Section, Switch, TextField, useConfirm } from "@forgen-team/ui";
import { LoadError, PageSkeleton } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { touchLink } from "@/src/shared/ui/links";

/** 설정 › CX 피드백: 켜기(안내 확인) · 지정 채널·저장소·기간 · 판단 보류 기준 n. 수집기 연결 토큰은 슬랙 가져오기와 같다. */
export function CXPage() {
  const status = useQuery({ queryKey: cxKeys.status, queryFn: getCXStatus });
  const demo = useDemo();
  const t = useT();
  return (
    <Page title={t("app.title.cx")} back={{ to: "/settings", label: t("app.nav.settings") }} kind="read" ai>
      {status.isPending ? <PageSkeleton /> : null}
      {status.isError ? <LoadError error={status.error} onRetry={() => void status.refetch()} retrying={status.isFetching} /> : null}
      {status.data && demo ? <DemoBody /> : null}
      {status.data && !demo ? <Body key={JSON.stringify(status.data.settings)} settings={status.data.settings} counts={status.data.status} /> : null}
    </Page>
  );
}

/**
 * 예시 팀: 서버가 /v1/cx 쓰기를 막는다(DemoGuard) — 켜기 스위치·범위 저장 폼 대신 '꺼짐' 한 줄과 그 까닭만.
 * (수집기 토큰 링크도 뺀다 — 예시 팀의 슬랙 화면에는 토큰 버튼이 없다.)
 */
function DemoBody() {
  const t = useT();
  return (
    <Section title={t("settings.import")}>
      <List>
        <ListRow title={t("settings.cx.switch")} meta={t("settings.cx.example_off")} metaLines="all" badge={{ label: t("settings.conn.off"), tone: "neutral" }} />
      </List>
    </Section>
  );
}

const lines = (text: string) => text.split(/[\s,]+/).map((v) => v.trim()).filter(Boolean);

function Body({ settings, counts }: { settings: CXSettings; counts: CXStatusCounts }) {
  const queryClient = useQueryClient();
  const confirm = useConfirm();
  const t = useT();
  const [channels, setChannels] = useState(settings.channels.join("\n"));
  const [repos, setRepos] = useState(settings.repos.join("\n"));
  const [days, setDays] = useState(settings.days);
  const [minSample, setMinSample] = useState(settings.minSample);
  const save = useMutation({
    mutationFn: putCXSettings,
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: cxKeys.all }); },
  });
  const values = (enabled: boolean): CXSettingsInput => ({ enabled, channels: lines(channels), repos: lines(repos), days, minSample });
  async function toggle(enabled: boolean) {
    if (enabled && settings.ackAt === null) {
      // 처음 켤 때 확인받는 안내.
      if (!(await confirm({ title: t("settings.cx.turn_on_title"), description: t("settings.cx.notice"), confirmLabel: t("settings.confirm_turn_on"), tone: "neutral" }))) { return; }
      save.mutate({ ...values(enabled), ack: true });
      return;
    }
    save.mutate(values(enabled));
  }
  const submit = (e: FormEvent) => { e.preventDefault(); save.mutate(values(settings.enabled)); };
  const last = counts.lastFeedbackAt ? t("settings.cx.last", { ago: kstAgo(counts.lastFeedbackAt) }) : t("settings.cx.none_yet");
  return (
    <>
      <Section title={t("settings.import")} description={settings.enabled ? t("settings.cx.on_desc", { features: counts.features, feedback: counts.feedback, pending: counts.pending, last }) : t("settings.off_desc")}>
        <Switch label={t("settings.cx.switch")} checked={settings.enabled} disabled={save.isPending} onCheckedChange={(on) => void toggle(on)} />
        <RouterLink href="/settings/slack" className={touchLink}>{t("settings.cx.token_link")}</RouterLink>
      </Section>
      <Section title={t("settings.cx.scope")}>
        <form aria-label={t("settings.cx.form")} onSubmit={submit} className="flex flex-col gap-4">
          <TextField multiline label={t("settings.cx.channels")} description={t("settings.cx.channels_hint")} value={channels}
            onValueChange={({ value }) => setChannels(value)} />
          <TextField multiline label={t("settings.cx.repos")} description={t("settings.cx.repos_hint")} value={repos}
            onValueChange={({ value }) => setRepos(value)} />
          <div className="grid gap-4 sm:grid-cols-2">
            <TextField label={t("settings.recent_days")} description={t("settings.cx.days_hint")} value={String(days)} onValueChange={({ value }) => setDays(Number(value))}
              inputProps={{ type: "number", inputMode: "numeric", min: 1, max: 90 }} />
            <TextField label={t("settings.cx.min_sample")} description={t("settings.cx.min_sample_hint")} value={String(minSample)}
              onValueChange={({ value }) => setMinSample(Number(value))} inputProps={{ type: "number", inputMode: "numeric", min: 3, max: 100 }} />
          </div>
          <SaveError error={save.error} />
          <Button type="submit" variant="secondary" className="self-start" loading={save.isPending}>{t("settings.save")}</Button>
        </form>
      </Section>
    </>
  );
}
