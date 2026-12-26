import { useState, type FormEvent } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getStatus } from "@/src/shared/api/client";
import {
  activityKeys, getActivityReads, getActivitySettings, putActivitySettings, splitList, type ActivitySettings, type CodeHostKind, type SourceRead,
} from "@/src/shared/api/activity";
import {
  CATALOG_LATE_POLL_MS, CATALOG_POLL_MS, CODE_HOST_KINDS, CODE_HOST_NAME, catalogState, codeHostKeys, findCatalog, getCatalog, normalizeHost, type CatalogHost,
} from "@/src/shared/api/codeHosts";
import { calendarKeys, getCalendarStatus } from "@/src/shared/api/calendar";
import { useConnection } from "@/src/shared/api/connection";
import { getSlackStatus, slackKeys } from "@/src/shared/api/slack";
import { Button, List, ListRow, ListSkeleton, Section, TextField, useConfirm } from "@forgen-team/ui";
import { useT, type MessageKey, type Params } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { kstDateTime } from "@/src/shared/lib/format";
import { LoadError } from "@/src/shared/ui/LoadState";
import { SaveError } from "@/src/shared/ui/SaveError";
import { CODE_HOST_LETTERS, SourceMark } from "@/src/shared/ui/SourceMark";
import { CodeHostScope, SCOPE_SCROLL_MARGIN, draftEntries, initialDraft, type HostDraft } from "./CodeHostScope";
import { CollectorAgentNotice } from "./CollectorAgent";
import { DailyNotify } from "./DailyNotify";
import { scopeEntries } from "./scopeTree";

/** 호스트별 설정 칸 이름 */
const SCOPE_KEY = { github: "githubScope", gitlab: "gitlabScope", bitbucket: "bitbucketScope" } as const satisfies Record<CodeHostKind, keyof ActivitySettings>;
const HOST_KEY = { github: "githubHost", gitlab: "gitlabHost", bitbucket: "bitbucketHost" } as const satisfies Record<CodeHostKind, keyof ActivitySettings>;
const DESC_KEY: Record<CodeHostKind, MessageKey> = {
  github: "settings.conn.github_desc", gitlab: "settings.conn.gitlab_desc", bitbucket: "settings.conn.bitbucket_desc",
};

/** 누르면 하위 화면으로 가는 줄의 열기 표시(연결 화면의 모든 이동 줄이 같은 모양). 뜻은 줄 링크가 말하므로 읽기 프로그램에는 숨긴다. */
export const OPEN_MARK = <ChevronRight aria-hidden="true" data-open-mark="" className="size-4 text-fg-muted" />;
/** 이동하지 않는 출처 줄의 같은 폭 빈 자리 — 배지가 열기 표시 있는 줄과 같은 세로 줄에 서게 한다. */
const NO_OPEN_MARK = <span aria-hidden="true" className="block size-4" />;
/** 같은 화면 아래 '읽는 범위'의 그 출처 칸으로 내려가는 줄의 표시(r7 M7) — 하위 화면으로 가는 OPEN_MARK 와 구별. */
const DOWN_MARK = <ChevronDown aria-hidden="true" data-down-mark="" className="size-4 text-fg-muted" />;

/** 읽는 범위 폼의 출처 칸 id — 위 출처 줄이 눌리면 여기로 내려간다. */
export const scopeAnchor = (source: CodeHostKind | "jira") => `scope-${source}`;
const SCOPE_SECTION_ID = "scope-section";

/** 출처 줄이 내려갈 때 초점을 둘 곳: 첫 입력칸(체크·거르기·적기 칸). 입력칸이 하나도 없을 때만 첫 버튼([목록 읽기]). */
const FIRST_INPUT = "input:not([disabled]):not([type=hidden]), textarea:not([disabled])";
const FIRST_BUTTON = "button:not([disabled])";

/** 출처 줄 → 아래 읽는 범위의 그 칸(없으면 읽는 범위 구역)으로 스크롤하고 첫 입력칸에 초점을 둔다. */
export function jumpToScope(source: CodeHostKind | "jira"): void {
  const el = document.getElementById(scopeAnchor(source)) ?? document.getElementById(SCOPE_SECTION_ID);
  if (!el) { return; }
  el.scrollIntoView?.({ block: "start", behavior: window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
  const target = el.querySelector<HTMLElement>(FIRST_INPUT) ?? el.querySelector<HTMLElement>(FIRST_BUTTON);
  target?.focus({ preventScroll: true });
}

type ReadSource = CodeHostKind | "jira";
/** 수집기 토큰 파일(맥의 데이터 폴더, settings.conn.token_hint 와 같은 이름). */
const TOKEN_FILE: Record<ReadSource, string> = { github: "github-token", gitlab: "gitlab-token", bitbucket: "bitbucket-token", jira: "jira-token" };
const SOURCE_NAME: Record<ReadSource, string> = { ...CODE_HOST_NAME, jira: "Jira" };

/**
 * 못 읽은 이유 코드(GET /v1/activity/reads 의 error: github_auth · gitlab_rate_limited · jira_not_found · collector_error …)
 * → 이유와 다음에 할 일 한 줄. 모르는 코드(다른 출처의 코드 포함)는 일반 문구.
 */
export function readErrorText(t: (key: MessageKey, params?: Params) => string, source: ReadSource, code: string | null): string {
  if (code === "collector_error") { return t("settings.conn.read_err_collector"); }
  const reason = code?.startsWith(`${source}_`) ? code.slice(source.length + 1) : "";
  const name = SOURCE_NAME[source];
  switch (reason) {
    case "auth": return t("settings.conn.read_err_auth", { file: TOKEN_FILE[source] });
    case "rate_limited": return t("settings.conn.read_err_rate", { source: name });
    case "not_found": return t(source === "jira" ? "settings.conn.read_err_not_found_jira" : "settings.conn.read_err_not_found");
    case "error": return t("settings.conn.read_err_error", { source: name });
    default: return t("settings.conn.read_err_other");
  }
}

/** 범위만 정한 출처의 읽기 상태를 다시 묻는 간격 */
const READS_POLL_MS = 60_000;

type Badge = { label: string; tone: "neutral" | "success" | "warning" | "danger" };

/**
 * 연결 화면의 출처 줄(시안 v5 conn()): Slack(→ 슬랙 가져오기) · GitHub · GitLab · Bitbucket · Jira(읽는 범위 + 안 읽음) · Google Calendar(→ 캘린더 연결) · Figma·Notion 지원 안 함.
 * 출처 줄은 모두 상태 배지(연결됨·꺼짐)를 달고, 하위 화면으로 가는 줄(Slack·Calendar)은 열기 표시(OPEN_MARK)를 단다.
 * 읽는 범위 아래에 하루 요약(맥 알림 스위치, DailyNotify).
 * 코드 호스트·Jira 읽는 범위는 아래 '읽는 범위' 폼에서 한 번에 저장한다(PUT /v1/activity/settings, 빈 목록 = 끔 → 읽은 것 지움).
 * 코드 호스트 목록(체크로 고르기)은 수집기가 읽어 온 것(GET /v1/activity/code-hosts/catalog) — 읽는 중이면 짧게 다시 묻는다.
 */
export function ConnectionSources() {
  const t = useT();
  const settings = useQuery({ queryKey: activityKeys.settings, queryFn: getActivitySettings });
  const catalog = useQuery({
    queryKey: codeHostKeys.catalog, queryFn: getCatalog, retry: false,
    refetchInterval: (q) => {
      const states = q.state.data?.map((h) => catalogState(h)) ?? [];
      if (states.includes("reading")) { return CATALOG_POLL_MS; }
      return states.includes("silent") ? CATALOG_LATE_POLL_MS : false;
    },
  });
  const slack = useQuery({ queryKey: slackKeys.status, queryFn: getSlackStatus, retry: false });
  const calendar = useQuery({ queryKey: calendarKeys.status, queryFn: getCalendarStatus, retry: false });
  const s = settings.data;
  const jiraOn = Boolean(s?.jiraSite && s.jiraProjects.length);
  // 범위를 못 읽었으면(서버 꺼짐) '범위가 없어요'라고 하지 않는다 — 모르는 것은 배지 '알 수 없음'만.
  const scopeUnknown = !s && settings.isError;
  const jira = s && jiraOn ? t("settings.conn.jira_desc", { projects: [s.jiraSite, ...s.jiraProjects].join(" · ") }) : scopeUnknown ? "" : t("settings.conn.none");
  // 예시 팀은 아무것도 읽지 않는다 — 켜 둔 출처의 줄은 '예시 데이터'(Y6 ⑤).
  const demo = useQuery({ queryKey: ["status"], queryFn: getStatus, staleTime: 60_000 }).data?.demo === true;
  const example = { label: t("settings.conn.example"), tone: "neutral" as const };
  const onOff = (on: boolean) => {
    if (on && demo) { return example; }
    return { label: t(on ? "settings.conn.connected" : "settings.conn.off"), tone: on ? "success" as const : "neutral" as const };
  };
  // 상태를 모를 때(서버 꺼짐 등으로 못 읽음)도 배지 자리를 비우지 않는다(r7 M4). 처음 불러오는 동안만 비운다.
  // 마지막으로 묻다 실패했거나 서버에 못 닿는 동안(앱은 받아 둔 값을 오류 없이 남긴다, App.tsx keepDataWhenUnreachable)은
  // 전에 받아 둔 값이 있어도 보이지 않는다 — 캐시가 있던 줄(예: Slack)만 옛 상태로 남지 않게, 모든 출처 줄이 함께 '알 수 없음'.
  const offline = useConnection().offline;
  const unknown: Badge = { label: t("settings.conn.unknown"), tone: "neutral" };
  const orUnknown = (failed: boolean, b: Badge | undefined) => (failed || offline ? unknown : b);
  // 범위만 저장한 것은 연결됨이 아니다 — 수집기가 그 범위로 읽어 온 뒤에만(GET /v1/activity/reads, r7 N2).
  const reads = useQuery({ queryKey: activityKeys.reads, queryFn: getActivityReads, enabled: Boolean(s) && !demo, retry: false,
    // 범위만 정한 출처가 있으면 가끔 다시 묻는다 — 수집기가 읽으면 화면을 다시 열지 않아도 연결됨으로.
    refetchInterval: (q) => (Object.values(q.state.data ?? {}).some((r) => r.state === "waiting") ? READS_POLL_MS : false),
  });
  const readsData = reads.isError || offline ? undefined : reads.data;
  const readBadge = (on: boolean, read: SourceRead | undefined): Badge | undefined => {
    if (!s || settings.isError || offline) { return orUnknown(settings.isError, undefined); }
    if (!on || demo) { return onOff(on); }
    if (!read) { return reads.isError ? unknown : undefined; }
    if (read.state === "read") { return { label: t("settings.conn.connected"), tone: "success" }; }
    if (read.state === "failed") { return { label: t("settings.conn.read_failed"), tone: "danger" }; }
    return { label: t("settings.conn.scope_set"), tone: "warning" };
  };
  /** 켠 출처 설명 아래 줄: 아직 안 읽음 · 못 읽은 이유와 할 일 · 마지막으로 읽은 때(못 읽었어도 전에 읽었으면 함께). */
  const readLine = (source: ReadSource, on: boolean, read: SourceRead | undefined) => {
    if (!on || demo || !read || settings.isError || offline) { return ""; }
    if (read.state === "waiting") { return `\n${t("settings.conn.not_read_yet")}`; }
    const lines = read.state === "failed" ? [readErrorText(t, source, read.error)] : [];
    if (read.readAt) { lines.push(t("settings.conn.last_read", { time: kstDateTime(read.readAt) })); }
    return lines.map((l) => `\n${l}`).join("");
  };
  const slackOn = slack.isError ? undefined : slack.data?.settings.enabled;
  const slackDays = slack.data?.settings.days ?? 7;
  const slackBadge = demo ? example : orUnknown(slack.isError, slackOn === undefined ? undefined : onOff(slackOn));
  const codeRow = (kind: CodeHostKind) => {
    const scope = s?.[SCOPE_KEY[kind]] ?? [];
    const host = s?.[HOST_KEY[kind]] ?? "";
    const on = scope.length > 0;
    const read = readsData?.[kind];
    const desc = on ? t(DESC_KEY[kind], { scope: [host, scope.join(", ")].filter(Boolean).join(" · ") }) : scopeUnknown ? "" : t("settings.conn.none");
    return (
      <ListRow key={kind} leading={<SourceMark kind="g" size="lg" letters={CODE_HOST_LETTERS[kind]} />} title={CODE_HOST_NAME[kind]} metaLines="all" badge={readBadge(on, read)}
        trailing={DOWN_MARK} onClick={() => jumpToScope(kind)}
        meta={[desc + readLine(kind, on, read), t("settings.conn.github_scope")].filter(Boolean).join("\n")} />
    );
  };
  // 목록을 못 읽어도(옛 서버 404 등) 폼은 손으로 적기로 쓴다.
  const ready = s && !catalog.isPending;
  return (
    <>
      <p className="text-sm text-fg-secondary">{t("settings.conn.sub")}</p>
      <CollectorAgentNotice />
      <Section variant="card" aria-label={t("settings.conn.sources")}>
        <List aria-label={t("settings.conn.sources")}>
          <ListRow href="/settings/slack" leading={<SourceMark kind="s" size="lg" />} title="Slack" metaLines="all"
            badge={slackBadge} trailing={OPEN_MARK}
            meta={`${t("settings.conn.slack_desc", { count: slackDays })}\n${t("settings.conn.slack_scope")}`} />
          {CODE_HOST_KINDS.map((kind) => codeRow(kind))}
          <ListRow leading={<SourceMark kind="j" size="lg" />} title="Jira" metaLines="all" badge={readBadge(jiraOn, readsData?.jira)}
            trailing={DOWN_MARK} onClick={() => jumpToScope("jira")}
            meta={[jira + readLine("jira", jiraOn, readsData?.jira), t("settings.conn.jira_scope")].filter(Boolean).join("\n")} />
          <ListRow href="/settings/calendar" leading={<SourceMark kind="c" size="lg" />} title="Google Calendar" metaLines="all"
            badge={orUnknown(calendar.isError, calendar.data ? onOff(calendar.data.enabled) : undefined)} trailing={OPEN_MARK}
            meta={`${t("settings.conn.calendar_desc")}\n${t("settings.conn.calendar_scope")}`} />
          <ListRow leading={<SourceMark kind="n" size="lg" />} title={t("settings.conn.others")} meta={t("settings.conn.others_desc")}
            badge={{ label: t("settings.conn.unsupported"), tone: "neutral" }} trailing={NO_OPEN_MARK} />
        </List>
      </Section>
      <div id={SCOPE_SECTION_ID} className={SCOPE_SCROLL_MARGIN}><Section variant="card" title={t("settings.conn.scope_title")}>
        {settings.isPending || (s && catalog.isPending) ? <div aria-busy="true" aria-label={t("settings.conn.scope_title")}><ListSkeleton rows={2} /></div> : null}
        {settings.isError ? <LoadError compact what={t("settings.conn.scope_title")} error={settings.error} onRetry={() => void settings.refetch()} retrying={settings.isFetching} /> : null}
        {ready ? <ScopeForm saved={s} catalog={catalog.data} /> : null}
      </Section></div>
      <DailyNotify />
    </>
  );
}

type Drafts = Record<CodeHostKind, HostDraft>;

function initialDrafts(saved: ActivitySettings, catalog: readonly CatalogHost[] | undefined): Drafts {
  const one = (kind: CodeHostKind) => initialDraft(saved[SCOPE_KEY[kind]], saved[HOST_KEY[kind]], findCatalog(catalog, kind, saved[HOST_KEY[kind]]));
  return { github: one("github"), gitlab: one("gitlab"), bitbucket: one("bitbucket") };
}

/**
 * 읽는 범위 폼: 코드 호스트마다 목록 체크 + 손으로 적기 + 셀프호스트 주소(CodeHostScope) · Jira 사이트 · Jira 프로젝트 키 → [저장] 한 번(PUT 전체).
 * 켜져 있던 출처를 비우면 지운다고 먼저 묻는다(꺼지는 호스트를 모두 적어서).
 */
function ScopeForm({ saved, catalog }: { saved: ActivitySettings; catalog: readonly CatalogHost[] | undefined }) {
  const t = useT();
  const queryClient = useQueryClient();
  const confirm = useConfirm();
  const [drafts, setDrafts] = useState<Drafts>(() => initialDrafts(saved, catalog));
  const [site, setSite] = useState(saved.jiraSite);
  const [projects, setProjects] = useState(saved.jiraProjects.join(", "));
  const [done, setDone] = useState(false);
  const save = useMutation({
    mutationFn: putActivitySettings,
    onSuccess: async (next) => {
      queryClient.setQueryData(activityKeys.settings, next);
      setDone(true);
      void queryClient.invalidateQueries({ queryKey: activityKeys.reads });
      // 범위가 바뀌면 팀원 활동(볼 수 없는 곳 포함)도 달라진다.
      await queryClient.invalidateQueries({ queryKey: ["activity", "timeline"] });
    },
  });
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const scope = (kind: CodeHostKind) => scopeEntries(draftEntries(drafts[kind]));
    const host = (kind: CodeHostKind) => normalizeHost(kind, drafts[kind].host);
    const next: ActivitySettings = {
      githubScope: scope("github"), githubHost: host("github"),
      gitlabScope: scope("gitlab"), gitlabHost: host("gitlab"),
      bitbucketScope: scope("bitbucket"), bitbucketHost: host("bitbucket"),
      jiraSite: site.trim(), jiraProjects: splitList(projects),
    };
    const turnedOff = [
      ...CODE_HOST_KINDS.filter((k) => saved[SCOPE_KEY[k]].length > 0 && next[SCOPE_KEY[k]].length === 0).map((k) => CODE_HOST_NAME[k]),
      saved.jiraSite && saved.jiraProjects.length > 0 && (!next.jiraSite || next.jiraProjects.length === 0) ? "Jira" : null,
    ].filter((x): x is string => x !== null);
    if (turnedOff.length > 0) {
      const source = turnedOff.join(" · ");
      const ok = await confirm({
        title: t("settings.conn.off_title", { source }), description: t("settings.conn.off_desc", { source }),
        confirmLabel: t("settings.conn.off_confirm"), tone: "danger",
      });
      if (!ok) { return; }
    }
    setDone(false);
    save.mutate(next);
  };
  const edit = (setter: (v: string) => void) => ({ value }: { value: string }) => { setter(value); setDone(false); };
  const editHost = (kind: CodeHostKind) => (next: HostDraft) => { setDrafts((d) => ({ ...d, [kind]: next })); setDone(false); };
  return (
    <form aria-label={t("settings.conn.scope_title")} onSubmit={(e) => void submit(e)} className="flex flex-col gap-6">
      {CODE_HOST_KINDS.map((kind) => <CodeHostScope key={kind} kind={kind} draft={drafts[kind]} catalog={catalog} onChange={editHost(kind)} />)}
      <fieldset id={scopeAnchor("jira")} className={cn("flex flex-col gap-4", SCOPE_SCROLL_MARGIN)}>
        <legend className="mb-2 text-sm font-medium text-fg">Jira</legend>
        <TextField label={t("settings.conn.jira_site")} description={t("settings.conn.jira_site_hint")} value={site}
          onValueChange={edit(setSite)} inputProps={{ maxLength: 120, autoCapitalize: "none", spellCheck: false }} />
        <TextField label={t("settings.conn.jira_projects")} description={t("settings.conn.jira_projects_hint")} value={projects}
          onValueChange={edit(setProjects)} inputProps={{ maxLength: 400, autoCapitalize: "characters", spellCheck: false }} />
      </fieldset>
      <p className="text-sm text-fg-muted">{t("settings.conn.token_hint")}</p>
      <div className="flex items-center gap-3">
        <Button type="submit" variant="primary" loading={save.isPending}>{t("settings.save")}</Button>
        {done && !save.isPending ? <span role="status" className="text-sm text-fg-secondary">✓ {t("settings.conn.saved")}</span> : null}
      </div>
      <SaveError error={save.error} />
    </form>
  );
}
