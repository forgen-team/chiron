import { t, type MessageKey } from "@/src/shared/i18n";
import { apiGet, apiPut } from "./client";

/**
 * ④ 활동: 팀원 추가 때의 8주(56일) 되긁기 진행 · 팀원 30일 활동(슬랙·GitHub·Jira·1:1) · 연결 화면의 코드 호스트·Jira 읽는 범위.
 * 화면 문구(한 줄 문장·진행 결과·볼 수 없는 곳)도 여기서 만든다 — 사전은 common.activity.*.
 */

/** 출처: s = 슬랙, g = GitHub, j = Jira, m = 1:1 */
export type ActivitySource = "s" | "g" | "j" | "m";
export const ACTIVITY_SOURCES: readonly ActivitySource[] = ["s", "g", "j", "m"];

export type BackfillStepKey = "slack" | "github" | "jira" | "drafts";
export const BACKFILL_STEPS: readonly BackfillStepKey[] = ["slack", "github", "jira", "drafts"];
export type BackfillStepState = "pending" | "running" | "done" | "failed" | "off";

export interface BackfillStep {
  key: BackfillStepKey;
  state: BackfillStepState;
  /** slack = 글 수, github = PR 수, jira = 이슈 수, drafts = 확인할 초안 수 */
  count: number;
  /** github 만: 리뷰 수 */
  reviews?: number;
  /** failed 의 이유 코드(collector_no_pickup·slack_auth·github_auth·jira_auth·account_not_found·daily_cap·held·failed …) */
  error?: string;
}

export interface Backfill {
  state: "none" | "running" | "done";
  days: number;
  requestedAt: string | null;
  /** 순서 고정: slack, github, jira, drafts. none 이면 빈 배열 */
  steps: BackfillStep[];
}

export interface ActivityItem {
  source: ActivitySource;
  /** s: post|reply · g: pr_opened|pr_merged|pr_closed|review|review_requested · j: assigned|status · m: meeting */
  kind: string;
  /** PAY-412 · #2231 */
  key: string | null;
  /** null 인 슬랙 글 = 원문을 지운 것 */
  title: string | null;
  state: string | null;
  /** 채널(#dev-backend)·저장소 */
  place: string | null;
  /** UTC ISO */
  at: string;
  url: string | null;
  /** g 만: github · gitlab · bitbucket(옛 서버 = 없음 → github) */
  host?: CodeHostKind;
}

export type CodeHostKind = "github" | "gitlab" | "bitbucket";

export interface Activity {
  days: number;
  from: string;
  /** 최신순 */
  items: ActivityItem[];
  sources: { slack: boolean; github: boolean; gitlab: boolean; bitbucket: boolean; jira: boolean };
  /** dm · slack_off · github_off(코드 호스트 없음) · github_account · gitlab_account · bitbucket_account · jira_off · jira_account · others */
  gaps: string[];
}

/**
 * 연결 화면의 읽는 범위. 빈 목록·빈 사이트 = 그 출처 끔(끄면 서버가 읽은 것을 지운다).
 * 코드 호스트 주소: "" = 클라우드(github.com·gitlab.com·bitbucket.org), 아니면 셀프호스트 호스트 이름. 옛 서버 답에 칸이 없으면 빈 값.
 */
export interface ActivitySettings {
  /** 조직 이름 또는 owner/repo */
  githubScope: string[];
  githubHost: string;
  /** 그룹, 그룹/하위, 그룹/…/프로젝트 */
  gitlabScope: string[];
  gitlabHost: string;
  /** 워크스페이스 또는 워크스페이스/저장소(Data Center: 프로젝트 키 소문자) */
  bitbucketScope: string[];
  bitbucketHost: string;
  /** 이름.atlassian.net */
  jiraSite: string;
  jiraProjects: string[];
}

export const activityKeys = {
  all: ["activity"] as const,
  backfill: (memberId: string) => ["activity", "backfill", memberId] as const,
  timeline: (memberId: string) => ["activity", "timeline", memberId] as const,
  settings: ["activity", "settings"] as const,
  reads: ["activity", "reads"] as const,
};

const enc = encodeURIComponent;

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;
const str = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const num = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) ? v : 0);
const strList = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string" && x !== "") : []);

const STEP_STATES = new Set<BackfillStepState>(["pending", "running", "done", "failed", "off"]);

/** 서버 답을 화면이 믿고 쓸 모양으로: 모르는 단계·상태는 빼거나 pending 으로, 단계 순서는 slack·github·jira·drafts. */
export function parseBackfill(raw: unknown): Backfill {
  const r = isObj(raw) ? raw : {};
  const state = r.state === "running" || r.state === "done" ? r.state : "none";
  const byKey = new Map<BackfillStepKey, BackfillStep>();
  for (const s of Array.isArray(r.steps) ? r.steps : []) {
    if (!isObj(s) || !BACKFILL_STEPS.includes(s.key as BackfillStepKey)) { continue; }
    const key = s.key as BackfillStepKey;
    const step: BackfillStep = {
      key,
      state: STEP_STATES.has(s.state as BackfillStepState) ? s.state as BackfillStepState : "pending",
      count: num(s.count),
    };
    if (key === "github") { step.reviews = num(s.reviews); }
    const error = str(s.error);
    if (error) { step.error = error; }
    byKey.set(key, step);
  }
  return {
    state,
    days: num(r.days) || 30,
    requestedAt: str(r.requestedAt),
    steps: BACKFILL_STEPS.flatMap((k) => byKey.get(k) ?? []),
  };
}

/** 모르는 출처의 줄은 버리고, 최신순으로 맞춘다(서버도 최신순으로 준다). */
export function parseActivity(raw: unknown): Activity {
  const r = isObj(raw) ? raw : {};
  const items: ActivityItem[] = [];
  for (const it of Array.isArray(r.items) ? r.items : []) {
    if (!isObj(it) || !ACTIVITY_SOURCES.includes(it.source as ActivitySource)) { continue; }
    const at = str(it.at);
    if (!at) { continue; }
    items.push({
      source: it.source as ActivitySource,
      kind: str(it.kind) ?? "",
      key: str(it.key),
      title: str(it.title),
      state: str(it.state),
      place: str(it.place),
      at,
      url: str(it.url),
      ...(it.host === "gitlab" || it.host === "bitbucket" || it.host === "github" ? { host: it.host } : {}),
    });
  }
  items.sort((a, b) => b.at.localeCompare(a.at));
  const sources = isObj(r.sources) ? r.sources : {};
  return {
    days: num(r.days) || 30,
    from: str(r.from) ?? "",
    items,
    sources: {
      slack: sources.slack === true, github: sources.github === true, gitlab: sources.gitlab === true,
      bitbucket: sources.bitbucket === true, jira: sources.jira === true,
    },
    gaps: strList(r.gaps),
  };
}

export function parseActivitySettings(raw: unknown): ActivitySettings {
  const r = isObj(raw) ? raw : {};
  return {
    githubScope: strList(r.githubScope), githubHost: str(r.githubHost) ?? "",
    gitlabScope: strList(r.gitlabScope), gitlabHost: str(r.gitlabHost) ?? "",
    bitbucketScope: strList(r.bitbucketScope), bitbucketHost: str(r.bitbucketHost) ?? "",
    jiraSite: str(r.jiraSite) ?? "", jiraProjects: strList(r.jiraProjects),
  };
}

export async function getBackfill(memberId: string): Promise<Backfill> {
  return parseBackfill(await apiGet<unknown>(`/members/${enc(memberId)}/backfill`));
}

export async function getActivity(memberId: string): Promise<Activity> {
  return parseActivity(await apiGet<unknown>(`/members/${enc(memberId)}/activity`));
}

export async function getActivitySettings(): Promise<ActivitySettings> {
  return parseActivitySettings(await apiGet<unknown>("/activity/settings"));
}

/** 여덟 칸을 모두 보낸다(빠진 칸은 서버가 끔으로 본다). */
export async function putActivitySettings(input: ActivitySettings): Promise<ActivitySettings> {
  const body: ActivitySettings = {
    githubScope: input.githubScope, githubHost: input.githubHost,
    gitlabScope: input.gitlabScope, gitlabHost: input.gitlabHost,
    bitbucketScope: input.bitbucketScope, bitbucketHost: input.bitbucketHost,
    jiraSite: input.jiraSite, jiraProjects: input.jiraProjects,
  };
  return parseActivitySettings(await apiPut<unknown>("/activity/settings", body));
}

/**
 * 연결 화면 배지(r7 N2): 읽는 범위가 있는 출처를 수집기가 읽어 왔는지(GET /v1/activity/reads).
 * off = 범위 없음 · waiting = 범위만 정함(아직 한 번도 안 읽음) · read = 범위를 정한 뒤 읽어 옴 · failed = 읽으려다 실패만 함.
 */
export type SourceReadState = "off" | "waiting" | "read" | "failed";
export interface SourceRead { state: SourceReadState; readAt: string | null; error: string | null }
export type ActivityReads = Record<CodeHostKind | "jira", SourceRead>;

const READ_STATES = new Set<SourceReadState>(["off", "waiting", "read", "failed"]);

export function parseActivityReads(raw: unknown): ActivityReads {
  const r = isObj(raw) ? raw : {};
  const one = (v: unknown): SourceRead => {
    const o = isObj(v) ? v : {};
    // 모르는 값은 '아직 안 읽음' — 확인 없이 연결됨이라고 하지 않는다.
    const state = READ_STATES.has(o.state as SourceReadState) ? o.state as SourceReadState : "waiting";
    return { state, readAt: str(o.readAt), error: str(o.error) };
  };
  return { github: one(r.github), gitlab: one(r.gitlab), bitbucket: one(r.bitbucket), jira: one(r.jira) };
}

export async function getActivityReads(): Promise<ActivityReads> {
  return parseActivityReads(await apiGet<unknown>("/activity/reads"));
}

/** 쉼표·빈칸·줄바꿈으로 나눈 목록(같은 값은 한 번). 입력칸 → 저장값. */
export function splitList(text: string): string[] {
  return [...new Set(text.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean))];
}

// ---- 화면 문구 ----

/** 슬랙 글 앞부분: 이만큼 넘으면 자르고 … */
const PREVIEW_CHARS = 60;

function preview(text: string): string {
  const one = text.replace(/\s+/g, " ").trim();
  return one.length > PREVIEW_CHARS ? `${one.slice(0, PREVIEW_CHARS).trimEnd()}…` : one;
}

const LINE_HEAD: Record<string, MessageKey> = {
  "s:post": "common.activity.post",
  "s:reply": "common.activity.reply",
  "g:pr_opened": "common.activity.pr_opened",
  "g:pr_merged": "common.activity.pr_merged",
  "g:pr_closed": "common.activity.pr_closed",
  "g:review": "common.activity.review",
  "g:review_requested": "common.activity.review_requested",
  "j:assigned": "common.activity.assigned",
  "j:status": "common.activity.status",
};

const SOURCE_NAME: Record<ActivitySource, MessageKey> = {
  s: "common.activity.source.s",
  g: "common.activity.source.g",
  j: "common.activity.source.j",
  m: "common.activity.source.m",
};

const HOST_NAME: Record<CodeHostKind, string> = { github: "GitHub", gitlab: "GitLab", bitbucket: "Bitbucket" };

/** 출처 이름. 코드 호스트 줄은 호스트 이름(GitHub·GitLab·Bitbucket), 거르기 목록처럼 호스트가 없으면 '코드 호스트' 묶음 이름. */
export function sourceName(source: ActivitySource, host?: CodeHostKind): string {
  return source === "g" && host ? HOST_NAME[host] : t(SOURCE_NAME[source]);
}

/**
 * 활동 한 줄: "#2231 머지 · 제목", "PAY-412 맡음 · 제목", "PAY-412 상태: 진행 중 · 제목", "#dev-backend 에 글 · 앞부분", "스레드 답 · …", "1:1".
 * 제목이 없는 슬랙 글은 원문을 지운 것이라 "원문 지움".
 */
export function activityLine(item: ActivityItem): string {
  if (item.source === "m") { return item.title ? `${t("common.activity.meeting")} · ${preview(item.title)}` : t("common.activity.meeting"); }
  const key = item.key && item.host === "gitlab" ? item.key.replace(/^#/, "!") : item.key ?? t(item.source === "g" ? "common.activity.pr" : "common.activity.issue");
  const headKey = LINE_HEAD[`${item.source}:${item.kind}`];
  let head: string;
  if (item.source === "s") {
    if (item.kind === "reply") { head = item.place ? t("common.activity.reply_in", { place: item.place }) : t("common.activity.reply"); }
    else { head = item.place ? t("common.activity.post_in", { place: item.place }) : t("common.activity.post"); }
    return `${head} · ${item.title ? preview(item.title) : t("common.activity.removed")}`;
  }
  if (!headKey) { head = item.key ?? sourceName(item.source); }
  else if (item.kind === "status") { head = t(headKey, { key, state: item.state ?? "—" }); }
  else { head = t(headKey, { key }); }
  return item.title ? `${head} · ${preview(item.title)}` : head;
}

const GAP_KEYS: Record<string, MessageKey> = {
  dm: "common.activity.gap.dm",
  slack_off: "common.activity.gap.slack_off",
  github_off: "common.activity.gap.github_off",
  github_account: "common.activity.gap.github_account",
  gitlab_account: "common.activity.gap.gitlab_account",
  bitbucket_account: "common.activity.gap.bitbucket_account",
  jira_off: "common.activity.gap.jira_off",
  jira_account: "common.activity.gap.jira_account",
  others: "common.activity.gap.others",
};

/** "볼 수 없는 곳: DM(읽지 않음), Figma·Notion 등(연결 안 됨)". 모르는 코드는 뺀다. 없으면 null. */
export function gapsText(gaps: readonly string[]): string | null {
  const parts = [...new Set(gaps)].flatMap((g) => (GAP_KEYS[g] ? [t(GAP_KEYS[g])] : []));
  return parts.length ? t("common.activity.gaps", { list: parts.join(", ") }) : null;
}

const STEP_LABEL: Record<BackfillStepKey, MessageKey> = {
  slack: "common.backfill.step.slack",
  github: "common.backfill.step.github",
  jira: "common.backfill.step.jira",
  drafts: "common.backfill.step.drafts",
};

export function backfillStepLabel(key: BackfillStepKey): string {
  return t(STEP_LABEL[key]);
}

const BACKFILL_ERRORS = new Set(["collector_no_pickup", "slack_auth", "github_auth", "jira_auth", "account_not_found", "daily_cap", "held"]);

/** 오른쪽 결과: 글 41개 / PR 9 · 리뷰 14 / 이슈 7개 / 초안 5개 · 연결 안 됨 · 못 읽었어요(이유). 진행 전·중은 빈 문자열. */
export function backfillStepResult(step: BackfillStep): string {
  if (step.state === "off") { return t(step.error === "no_account" ? "common.backfill.no_account" : "common.backfill.off"); }
  if (step.state === "failed") {
    const reason = step.error && BACKFILL_ERRORS.has(step.error) ? t(`common.backfill.error.${step.error}` as MessageKey) : null;
    return reason ? t("common.backfill.failed_because", { reason }) : t("common.backfill.failed");
  }
  if (step.state !== "done") { return ""; }
  switch (step.key) {
    case "slack": return t("common.backfill.result.slack", { count: step.count });
    case "github": return t("common.backfill.result.github", { prs: t("common.backfill.result.prs", { count: step.count }), reviews: t("common.backfill.result.reviews", { count: step.reviews ?? 0 }) });
    case "jira": return t("common.backfill.result.jira", { count: step.count });
    case "drafts": return t("common.backfill.result.drafts", { count: step.count });
  }
}

/** 줄 앞 표시: 끝남 ✓ · 읽는 중 … · 기다림·연결 안 됨 · · 실패 ! */
export function backfillStepMark(state: BackfillStepState): string {
  switch (state) {
    case "done": return "✓";
    case "running": return "…";
    case "failed": return "!";
    default: return "·";
  }
}
