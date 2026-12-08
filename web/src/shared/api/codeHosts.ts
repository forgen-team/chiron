import type { CodeHostKind } from "./activity";
import { apiGet, apiPost } from "./client";
import { CHECK_LATE_MS } from "./collector";

/**
 * 코드 호스트 목록(031): 수집기가 그 호스트의 토큰으로 볼 수 있는 owner(조직·그룹·워크스페이스)·저장소·구성원 계정.
 * 연결 화면 '읽는 범위' 체크 목록과 팀원 계정 고르기가 쓴다. 호스트 하나 = kind + host("" = 클라우드).
 * [목록 읽기] → refreshCatalog(요청을 남기고 수집기를 깨움) → 수집기가 올리면 syncedAt 이 requestedAt 뒤가 된다.
 */

export const CODE_HOST_KINDS: readonly CodeHostKind[] = ["github", "gitlab", "bitbucket"];

export const CODE_HOST_NAME: Record<CodeHostKind, string> = { github: "GitHub", gitlab: "GitLab", bitbucket: "Bitbucket" };

/** 비운 주소가 가리키는 클라우드 */
export const CODE_HOST_CLOUD: Record<CodeHostKind, string> = { github: "github.com", gitlab: "gitlab.com", bitbucket: "bitbucket.org" };

export interface CatalogOwner {
  /** 소문자 경로(GitLab 은 하위 그룹까지 전체 경로) */
  path: string;
  name: string;
}

export interface CatalogAccount {
  /** 팀원 계정 칸에 저장하는 값: GitHub login · GitLab username · Bitbucket Cloud account_id · Data Center user slug */
  id: string;
  /** 화면용 핸들(Bitbucket Cloud nickname), 없으면 "" */
  login: string;
  /** 표시 이름, 없으면 "" */
  name: string;
}

export interface CatalogHost {
  kind: CodeHostKind;
  /** "" = 클라우드 */
  host: string;
  requestedAt: string;
  /** null = 아직 한 번도 안 올라옴 */
  syncedAt: string | null;
  /** <kind>_auth · <kind>_rate_limited · <kind>_error · collector_error. 있으면 목록은 이전 것 */
  error: string | null;
  /** 한도(owner 500 · 저장소 3000 · 계정 3000)에서 잘림 */
  truncated: boolean;
  owners: CatalogOwner[];
  repos: string[];
  accounts: CatalogAccount[];
}

export const codeHostKeys = {
  catalog: ["codeHosts", "catalog"] as const,
};

/** 읽는 중이면 이 간격으로 목록을 다시 묻는다. */
export const CATALOG_POLL_MS = 2000;
/** 받지 않은 요청을 다시 묻는 간격(5분 확인 작업이 늦게라도 받으면 보이게). */
export const CATALOG_LATE_POLL_MS = 15_000;

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;
const str = (v: unknown): string => (typeof v === "string" ? v : "");
const isKind = (v: unknown): v is CodeHostKind => v === "github" || v === "gitlab" || v === "bitbucket";

/** 서버의 host 정규화와 같게: 소문자, 앞 https://·뒤 / 를 떼고, 클라우드 이름은 "". */
export function normalizeHost(kind: CodeHostKind, raw: string): string {
  const cloud = CODE_HOST_CLOUD[kind];
  const s = raw.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/+$/, "");
  return s === cloud || s === `www.${cloud}` || s === `api.${cloud}` ? "" : s;
}

/** 한 호스트 줄. 모르는 kind·경로 없는 항목은 버린다. */
export function parseCatalogHost(raw: unknown): CatalogHost | null {
  if (!isObj(raw) || !isKind(raw.kind)) { return null; }
  const owners: CatalogOwner[] = [];
  for (const o of Array.isArray(raw.owners) ? raw.owners : []) {
    if (isObj(o) && str(o.path)) { owners.push({ path: str(o.path), name: str(o.name) }); }
  }
  const repos = (Array.isArray(raw.repos) ? raw.repos : []).filter((r): r is string => typeof r === "string" && r !== "");
  const accounts: CatalogAccount[] = [];
  for (const a of Array.isArray(raw.accounts) ? raw.accounts : []) {
    if (isObj(a) && str(a.id)) { accounts.push({ id: str(a.id), login: str(a.login), name: str(a.name) }); }
  }
  return {
    kind: raw.kind,
    host: str(raw.host),
    requestedAt: str(raw.requestedAt),
    syncedAt: str(raw.syncedAt) || null,
    error: str(raw.error) || null,
    truncated: raw.truncated === true,
    owners, repos, accounts,
  };
}

export function parseCatalog(raw: unknown): CatalogHost[] {
  const hosts = isObj(raw) && Array.isArray(raw.hosts) ? raw.hosts : [];
  return hosts.flatMap((h) => parseCatalogHost(h) ?? []);
}

export async function getCatalog(): Promise<CatalogHost[]> {
  return parseCatalog(await apiGet<unknown>("/activity/code-hosts/catalog"));
}

/** [목록 읽기]: 요청을 남기고 수집기를 깨운다 → 그 호스트 한 줄. */
export async function refreshCatalog(kind: CodeHostKind, host: string): Promise<CatalogHost> {
  const row = parseCatalogHost(await apiPost<unknown>("/activity/code-hosts/catalog/refresh", { kind, host: normalizeHost(kind, host) }));
  if (!row) { throw new Error("catalog refresh: unexpected reply"); }
  return row;
}

/** 목록들 가운데 그 호스트(kind + 정규화한 주소)의 것. */
export function findCatalog(hosts: readonly CatalogHost[] | undefined, kind: CodeHostKind, host: string): CatalogHost | undefined {
  const h = normalizeHost(kind, host);
  return hosts?.find((c) => c.kind === kind && c.host === h);
}

/** 한 줄을 넣거나 바꾼다(refresh 답을 캐시에 반영). */
export function upsertCatalog(hosts: readonly CatalogHost[] | undefined, row: CatalogHost): CatalogHost[] {
  const rest = (hosts ?? []).filter((c) => !(c.kind === row.kind && c.host === row.host));
  return [...rest, row];
}

export type CatalogState = "none" | "reading" | "silent" | "failed" | "done";

/** 없음 · 읽는 중(syncedAt 이 requestedAt 뒤가 아님) · 아직 안 받음(5분 확인 주기 + 여유를 넘게 읽는 중) · 실패 · 읽음. */
export function catalogState(c: CatalogHost | undefined, now: number = Date.now()): CatalogState {
  if (!c) { return "none"; }
  const requested = Date.parse(c.requestedAt);
  const synced = c.syncedAt ? Date.parse(c.syncedAt) : Number.NaN;
  if (!c.syncedAt || !(synced > requested)) {
    return Number.isFinite(requested) && now - requested > CHECK_LATE_MS ? "silent" : "reading";
  }
  return c.error ? "failed" : "done";
}

/** 오류 코드 → 짧은 이유 종류. */
export function catalogErrorKind(error: string | null): "auth" | "rate" | "other" {
  if (error?.endsWith("_auth")) { return "auth"; }
  if (error?.endsWith("_rate_limited")) { return "rate"; }
  return "other";
}
