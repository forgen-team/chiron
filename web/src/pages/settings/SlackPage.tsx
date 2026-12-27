import { useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { HoldNotice } from "@/src/pages/meetings/HoldNotice";
import { ApiError, getStatus } from "@/src/shared/api/client";
import { useDemo } from "@/src/shared/api/demo";
import { findingsOf } from "@/src/shared/api/meetings";
import {
  createCollectorToken, extractSlackPull, getSlackStatus, putSlackPeopleSettings, putSlackSettings, revokeCollectorToken, slackErrorText, slackKeys,
  slackPeopleReads, slackPeopleStores,
  type CollectorToken, type SlackPull, type SlackSettings, type SlackSettingsInput, type SlackStatus,
} from "@/src/shared/api/slack";
import { isWitems } from "@/src/shared/config/runtime";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { kstAgo, kstDateTime } from "@/src/shared/lib/format";
import { Button, EmptyState, List, ListRow, Menu, Section, Sheet, Switch, TextField, useConfirm } from "@forgen-team/ui";
import { touchLink } from "@/src/shared/ui/links";
import { SlackFetchNow } from "./SlackFetchNow";
import { LoadError, PageSkeleton } from "@/src/shared/ui/LoadState";
import { Page } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { SaveError } from "@/src/shared/ui/SaveError";
import { rich } from "./rich";

/** 수집기 주소: Witems 는 앱 API 주소, 단독판은 이 컴퓨터(서버가 알려 준 지금 포트, 옛 서버면 기본 4720). */
export const COLLECTOR_TARGET_WITEMS = "https://host.example.com/apps-api/chiron";
export const COLLECTOR_TARGET_LOCAL = "http://127.0.0.1:4720";

/** 설치 안내에 적을 수집기 주소: Witems → 앱 API 주소, 단독판 → /v1/status 의 localUrl(없으면 기본 주소). */
export function collectorTarget(witems: boolean, localUrl: string | undefined): string {
  if (witems) { return COLLECTOR_TARGET_WITEMS; }
  return localUrl ?? COLLECTOR_TARGET_LOCAL;
}

/** 연결 › 슬랙 가져오기: 가져오기(스위치·간격) · 수집기 연결(토큰) · 가져온 결과(팀원 행 → 근거 후보 화면). */
export function SlackPage() {
  const t = useT();
  return (
    <Page title={t("app.title.slack")} back={{ to: "/settings", label: t("app.nav.settings") }} kind="read" ai>
      <SlackSettingsBody />
    </Page>
  );
}

/*
 * 예시 팀(useDemo)은 아무것도 읽지 않고 서버도 /v1/slack 쓰기를 막는다(DemoGuard) — 그래서 이 화면은 스위치 대신
 * '예시 데이터' 배지를, 가져온 결과에도 예시 표식을 달고(N4), 눌러도 막히는 버튼(지금 가져오기·간격·토큰 만들기/새로 만들기/끊기·
 * 다시 뽑기)은 그리지 않는다.
 */

function SlackSettingsBody() {
  const status = useQuery({ queryKey: slackKeys.status, queryFn: getSlackStatus });
  const demo = useDemo();
  if (status.isPending) {
    return <PageSkeleton />;
  }
  if (status.isError) {
    return <LoadError error={status.error} onRetry={() => void status.refetch()} retrying={status.isFetching} />;
  }
  const s = status.data;
  return (
    <>
      <ImportSection settings={s.settings} people={s.people} demo={demo} />
      <CollectorSection collector={s.collector} demo={demo} />
      <ResultSection status={s} demo={demo} />
    </>
  );
}

function ImportSection({ settings, people, demo }: { settings: SlackSettings; people: SlackStatus["people"]; demo: boolean }) {
  const queryClient = useQueryClient();
  const confirm = useConfirm();
  const t = useT();
  const [intervalOpen, setIntervalOpen] = useState(false);
  const save = useMutation({
    mutationFn: putSlackSettings,
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: slackKeys.status }); },
  });
  const current: SlackSettingsInput = { enabled: settings.enabled, intervalHours: settings.intervalHours, days: settings.days, dailyCap: settings.dailyCap };
  async function toggle(enabled: boolean) {
    if (enabled && settings.ackAt === null) {
      // 처음 켤 때 확인받는 안내. "가명 처리" 는 쉬운 말로.
      if (!(await confirm({ title: t("settings.slack.turn_on_title"), description: t("settings.slack.notice"), confirmLabel: t("settings.confirm_turn_on"), tone: "neutral" }))) { return; }
      save.mutate({ ...current, enabled, ack: true });
      return;
    }
    save.mutate({ ...current, enabled });
  }
  return (
    <Section title={t("settings.import")}>
      <div className="flex flex-col gap-3">
        {demo ? (
          // 예시 팀: 켜고 끌 것이 없다 — 연결 목록의 슬랙 줄과 같은 '예시 데이터', 사람 목록은 받은 게 없어 '꺼짐'.
          <List>
            <ListRow title={t("settings.slack.messages_row")} meta={t("settings.slack.example_meta")} metaLines="all" badge={{ label: t("settings.conn.example"), tone: "neutral" }} />
            <ListRow title={t("settings.slack.people_row")} meta={peopleText(people, t)} metaLines="all" badge={{ label: t("settings.conn.off"), tone: "neutral" }} />
          </List>
        ) : (
          <List>
            <ListRow title={t("settings.slack.messages_row")} meta={settings.enabled ? t("settings.slack.on_every", { count: settings.intervalHours }) : t("settings.off_desc")} metaLines="all"
              trailing={<Switch checked={settings.enabled} disabled={save.isPending} onCheckedChange={(on) => void toggle(on)} inputProps={{ "aria-label": t("settings.slack.messages_row") }} />} />
            <PeopleRow people={people} />
          </List>
        )}
        <SaveError error={save.error} />
        {demo ? null : (
          <>
            <SlackFetchNow />
            <Button variant="ghost" size="sm" className="self-start" onClick={() => setIntervalOpen(true)}>{t("settings.slack.interval")}</Button>
            <Sheet open={intervalOpen} onOpenChange={setIntervalOpen} title={t("settings.slack.interval")} desktop="dialog">
              <IntervalForm key={JSON.stringify(settings)} settings={settings} saving={save.isPending}
                onSave={(v) => save.mutate(v, { onSuccess: () => setIntervalOpen(false) })} />
            </Sheet>
          </>
        )}
      </div>
    </Section>
  );
}

function IntervalForm({ settings, onSave, saving }: { settings: SlackSettings; onSave: (v: SlackSettingsInput) => void; saving: boolean }) {
  const [values, setValues] = useState<SlackSettingsInput>({ enabled: settings.enabled, intervalHours: settings.intervalHours, days: settings.days, dailyCap: settings.dailyCap });
  const num = (key: "intervalHours" | "days" | "dailyCap") => ({ value }: { value: string }) => setValues((v) => ({ ...v, [key]: Number(value) }));
  const submit = (e: FormEvent) => { e.preventDefault(); onSave(values); };
  const t = useT();
  return (
    <form aria-label={t("settings.slack.interval_form")} onSubmit={submit} className="flex flex-col gap-4">
      <div className="grid gap-4 sm:grid-cols-3">
        <TextField label={t("settings.slack.every_hours")} description={t("settings.slack.every_hours_hint")} value={String(values.intervalHours)} onValueChange={num("intervalHours")}
          inputProps={{ type: "number", inputMode: "numeric", min: 6, max: 168 }} />
        <TextField label={t("settings.slack.days")} description={t("settings.slack.days_hint")} value={String(values.days)} onValueChange={num("days")}
          inputProps={{ type: "number", inputMode: "numeric", min: 1, max: 30 }} />
        <TextField label={t("settings.slack.daily_cap")} description={t("settings.slack.daily_cap_hint")} value={String(values.dailyCap)} onValueChange={num("dailyCap")}
          inputProps={{ type: "number", inputMode: "numeric", min: 1, max: 100 }} />
      </div>
      <Button type="submit" variant="secondary" className="self-start" loading={saving}>{t("settings.save")}</Button>
    </form>
  );
}

type T = ReturnType<typeof useT>;

function collectorText(collector: CollectorToken | null, t: T): string {
  if (!collector) { return t("settings.slack.collector_none"); }
  const used = collector.lastUsedAt ? kstAgo(collector.lastUsedAt) : t("settings.not_yet");
  return t("settings.slack.collector_on", { created: kstDateTime(collector.createdAt), used });
}

function peopleText(people: SlackStatus["people"], t: T): ReactNode {
  if (!people?.enabled) {
    return <>{slackPeopleReads()}<span className="block">{slackPeopleStores()}</span></>;
  }
  if (!people.syncedAt) { return t("settings.slack.people_waiting"); }
  return t("settings.slack.people_on", { count: people.count, ago: kstAgo(people.syncedAt) });
}

/**
 * 스위치 "슬랙 사람 목록·호출 횟수"(리드 결정 2026-11-28): 팀원 글 가져오기와 따로, 기본 꺼짐.
 * 끄면 받은 목록·횟수를 지우므로(다시 켜면 다음 수집에 다시 받음) 확인을 받는다.
 */
function PeopleRow({ people }: { people: SlackStatus["people"] }) {
  const queryClient = useQueryClient();
  const confirm = useConfirm();
  const t = useT();
  const save = useMutation({
    mutationFn: putSlackPeopleSettings,
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["slack"] }); },
  });
  const on = people?.enabled ?? false;
  async function toggle(next: boolean) {
    if (!next && !(await confirm({ title: t("settings.slack.people_off_title"), description: t("settings.slack.people_off_desc"), confirmLabel: t("settings.turn_off"), tone: "danger" }))) { return; }
    save.mutate(next);
  }
  return (
    <ListRow title={t("settings.slack.people_row")} meta={<>{peopleText(people, t)}{save.error ? <span className="block text-danger">{t("settings.save_failed")}</span> : null}</>} metaLines="all"
      trailing={<Switch checked={on} disabled={save.isPending} onCheckedChange={(v) => void toggle(v)} inputProps={{ "aria-label": t("settings.slack.people_row") }} />} />
  );
}

function CollectorSection({ collector, demo }: { collector: CollectorToken | null; demo: boolean }) {
  const queryClient = useQueryClient();
  const [shown, setShown] = useState<string | null>(null);
  const confirm = useConfirm();
  const [copied, setCopied] = useState(false);
  const [guideOpen, setGuideOpen] = useState(false);
  const t = useT();
  const refresh = () => queryClient.invalidateQueries({ queryKey: slackKeys.status });
  const create = useMutation({
    mutationFn: createCollectorToken,
    onSuccess: async (r) => { setShown(r.token); setCopied(false); await refresh(); },
  });
  const revoke = useMutation({ mutationFn: revokeCollectorToken, onSuccess: async () => { setShown(null); await refresh(); } });
  const appStatus = useQuery({ queryKey: ["status"], queryFn: getStatus, staleTime: 60_000, enabled: !isWitems() });
  const target = collectorTarget(isWitems(), appStatus.data?.localUrl);
  const copy = async () => {
    if (!shown) { return; }
    try { await navigator.clipboard.writeText(shown); setCopied(true); } catch { setCopied(false); }
  };
  async function askCreate() {
    if (!(await confirm({ title: t("settings.slack.new_token_title"), description: t("settings.slack.new_token_desc"), confirmLabel: t("settings.slack.new_token_confirm"), tone: "neutral" }))) { return; }
    create.mutate();
  }
  async function askRevoke() {
    if (!(await confirm({ title: t("settings.slack.revoke_title"), description: t("settings.slack.revoke_desc"), confirmLabel: t("settings.slack.revoke_confirm"), tone: "danger" }))) { return; }
    revoke.mutate();
  }
  return (
    <Section title={t("settings.slack.collector")}>
      <div className="flex flex-col gap-3 text-sm">
        <List>
          {demo ? (
            // 예시 팀: 토큰을 만들 수도 끊을 수도 없다(DemoGuard) — 버튼 대신 '꺼짐' 배지와 그 까닭.
            <ListRow title={t("settings.slack.token_row")} meta={t("settings.slack.collector_example")} metaLines="all"
              badge={{ label: t("settings.conn.off"), tone: "neutral" }} />
          ) : <ListRow title={t("settings.slack.token_row")} meta={collectorText(collector, t)} metaLines="all"
            trailing={collector ? (
              <Menu label={t("settings.slack.token_more")} items={[
                { key: "create", label: t("settings.slack.new_token_title"), onSelect: () => void askCreate() },
                { key: "revoke", label: t("settings.slack.revoke_title"), danger: true, onSelect: () => void askRevoke() },
              ]} />
            ) : (
              <Button variant="secondary" size="sm" loading={create.isPending} onClick={() => create.mutate()}>{t("settings.slack.create_token")}</Button>
            )} />}
        </List>
        {shown ? (
          <div role="status" className="flex flex-col gap-2 border border-line p-3">
            <span className="text-fg">{t("settings.slack.token_shown")}</span>
            <div className="flex gap-2">
              <TextField label={<span className="sr-only">{t("settings.slack.token_label")}</span>} readOnly className="flex-1" value={shown}
                inputProps={{ className: "font-mono text-xs md:text-xs", onFocus: (e) => e.currentTarget.select() }} />
              <Button variant="secondary" onClick={() => void copy()}>{copied ? t("settings.slack.copied") : t("settings.slack.copy")}</Button>
            </div>
          </div>
        ) : null}
        <SaveError error={create.error} />
        <SaveError error={revoke.error} />
        <Button variant="ghost" size="sm" className="self-start" onClick={() => setGuideOpen(true)}>{t("settings.slack.guide")}</Button>
        <Sheet open={guideOpen} onOpenChange={setGuideOpen} title={t("settings.slack.guide")} desktop="dialog">
          <div className="text-sm text-fg-secondary">
            <ol className="mt-1 flex list-decimal flex-col gap-1 pl-4">
              <li>
                {t("settings.slack.guide0")}
                <ol className="mt-1 flex list-[lower-alpha] flex-col gap-1 pl-4">
                  <li>{rich(t("settings.slack.guide0_app"), { link: <a href="https://api.slack.com/apps" target="_blank" rel="noopener noreferrer" className="text-accent-text hover:underline">api.slack.com/apps</a> })}</li>
                  <li>{rich(t("settings.slack.guide0_scope"), { search: <code>search:read</code>, users: <code>users:read</code>, email: <code>users:read.email</code> })}</li>
                  <li>{t("settings.slack.guide0_install")}</li>
                  <li>{rich(t("settings.slack.guide0_copy"), { token: <code>xoxp-</code> })}</li>
                </ol>
              </li>
              <li>
                {t("settings.slack.guide1")}
                <ul className="mt-1 flex list-disc flex-col gap-1 pl-4">
                  <li>{rich(t("settings.slack.guide1_file"), { chmod: <code>chmod 600</code>, flag: <code>{t("settings.slack.flag_token_file")}</code> })}</li>
                  <li>{rich(t("settings.slack.guide1_env"), { env: <code>CHIRON_SLACK_TOKEN</code> })}</li>
                </ul>
              </li>
              <li>{rich(t("settings.slack.guide2"), { cmd: <code>chiron collect slack --setup</code>, target: <code>{target}</code> })}</li>
              <li>{rich(t("settings.slack.guide3"), { cmd: <code>chiron collect slack --install-agent</code>, flag: <code>{t("settings.slack.flag_token_file")}</code>, once: <code>chiron collect slack</code> })}</li>
              <li>{rich(t("settings.slack.guide4"), { cmd: <code>chiron collect slack --uninstall-agent</code> })}</li>
            </ol>
            <p className="mt-2 text-xs text-fg-muted">{t("settings.slack.guide_note")}</p>
          </div>
        </Sheet>
      </div>
    </Section>
  );
}

const TRIGGER_LABEL: Record<string, MessageKey> = { collector: "settings.slack.trigger.collector", manual: "settings.slack.trigger.manual", schedule: "settings.slack.trigger.schedule", week: "settings.slack.trigger.week" };

/**
 * 가져온 결과: 팀원 행 → 근거 후보 화면(후보가 있을 때). 슬랙 ID 가 없는 팀원은 "정보 고치기".
 * 후보를 뽑지 못한 행(보류·실패)은 여기서 다시 뽑는다(전송 보류 안내 포함) — 후보 확인 자체는 근거 후보 화면.
 */
function ResultSection({ status, demo }: { status: SlackStatus; demo: boolean }) {
  const queryClient = useQueryClient();
  const t = useT();
  const missing = status.targets.filter((x) => x.needsUserId);
  const ready = status.targets.filter((x) => !x.needsUserId);
  const extract = useMutation({
    mutationFn: (pullId: string) => extractSlackPull(pullId),
    onSettled: () => queryClient.invalidateQueries({ queryKey: slackKeys.status }),
  });
  const findings = findingsOf(extract.error);
  // 지난 실행의 출처는 수집 pull 로 말한다(주 pull 은 같은 실행에서 되긁은 글을 모아 뽑은 것).
  const first = status.lastRun.find((p) => p.trigger !== "week") ?? status.lastRun[0];
  const trigger = first ? TRIGGER_LABEL[first.trigger] : undefined;
  const last = first ? t("settings.slack.result_last", { time: kstDateTime(first.startedAt), trigger: trigger ? t(trigger) : first.trigger }) : undefined;
  // 예시 팀의 결과는 지어낸 것 — '마지막 수집 … · 맥 수집기' 대신 그렇다고 말하고, 행마다 '예시 데이터'.
  const description = demo && status.lastRun.length > 0 ? t("settings.slack.result_example") : last;
  let body: ReactNode;
  if (status.lastRun.length === 0 && missing.length === 0) {
    body = status.settings.enabled && ready.length === 0
      ? <EmptyState title={t("settings.slack.no_targets")} description={t("settings.slack.no_targets_desc")} />
      : <EmptyState title={t("settings.slack.never")} />;
  } else {
    body = (
      <List aria-label={t("settings.slack.results_list")}>
        {status.lastRun.map((p) => (
          <PullRow key={p.id} pull={p} example={demo} busy={extract.isPending && extract.variables === p.id} onExtract={() => extract.mutate(p.id)} />
        ))}
        {missing.map((x) => (
          <ListRow key={x.memberId} href={`/members/${encodeURIComponent(x.memberId)}`} title={x.displayName} meta={t("settings.slack.skipped_no_id")}
            trailing={<RouterLink href={`/members/${encodeURIComponent(x.memberId)}?edit=1`} className={touchLink}>{t("app.action.member_edit")}</RouterLink>} />
        ))}
      </List>
    );
  }
  return (
    <Section title={t("settings.slack.results")} description={description}>
      <div className="flex flex-col gap-3 text-sm">
        {body}
        {findings ? <HoldNotice held={extract.error instanceof ApiError && extract.error.code === "PSEUDONYM_HOLD"} findings={findings} busy={extract.isPending}
          onRetry={() => { if (extract.variables) { extract.mutate(extract.variables); } }} /> : null}
        {extract.isError && !findings ? <SaveError error={extract.error} /> : null}
      </div>
    </Section>
  );
}

function PullRow({ pull: p, busy, onExtract, example }: { pull: SlackPull; busy: boolean; onExtract: () => void; example: boolean }) {
  const t = useT();
  const error = slackErrorText(p.errorCode);
  const held = p.extractionState === "held" || p.extractionState === "failed";
  const counts = t(p.dropped ? "settings.slack.pull_counts_dropped" : "settings.slack.pull_counts", { fetched: p.fetched, skipped: p.skipped, dropped: p.dropped, candidates: p.candidates });
  const meta = (
    <>
      {counts}
      {error ? <span className="block text-danger">{error}</span> : null}
      {held ? <span className="block text-warning">{t("settings.slack.not_extracted")}</span> : null}
      {p.extractionState === "deferred" ? <span className="block">{t("settings.slack.deferred")}</span> : null}
    </>
  );
  return (
    <ListRow title={t("settings.slack.pull_title", { name: p.memberName, count: p.new })} meta={meta} metaLines={2}
      badge={example ? { label: t("settings.conn.example"), tone: "neutral" } : undefined}
      href={p.candidates > 0 ? `/review?member=${encodeURIComponent(p.memberId)}&source=slack` : undefined}
      trailing={held && !example ? <Button variant="secondary" size="sm" loading={busy} onClick={onExtract}>{t("settings.slack.suggest_again")}</Button> : undefined} />
  );
}
