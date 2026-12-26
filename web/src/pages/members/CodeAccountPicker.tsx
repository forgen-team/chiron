import { useQuery } from "@tanstack/react-query";
import { activityKeys, getActivitySettings, type CodeHostKind } from "@/src/shared/api/activity";
import {
  CODE_HOST_NAME, catalogErrorKind, catalogState, codeHostKeys, findCatalog, getCatalog, type CatalogAccount, type CatalogHost,
} from "@/src/shared/api/codeHosts";
import { List, ListRow, TextField } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";

/** 후보 줄 수 */
const SHOW = 6;

const norm = (s: string) => s.trim().toLowerCase();

const SETTINGS = {
  github: ["githubScope", "githubHost"], gitlab: ["gitlabScope", "gitlabHost"], bitbucket: ["bitbucketScope", "bitbucketHost"],
} as const;

/** 이름이 얼마나 닮았나: 2 = 같음, 1 = 한쪽이 다른 쪽을 포함, 0 = 그 밖. 팀원 쪽(이름·별칭·이메일 앞부분…)과 계정의 name·login·id 를 견준다. */
export function accountScore(a: CatalogAccount, hints: readonly string[]): number {
  const fields = [a.name, a.login, a.id].map((f) => norm(f)).filter(Boolean);
  const needles = hints.map((h) => norm(h)).filter((h) => h.length >= 2);
  let best = 0;
  for (const n of needles) {
    for (const f of fields) {
      if (f === n || f.replace(/\s+/g, "") === n.replace(/\s+/g, "")) { return 2; }
      if (f.length >= 2 && (f.includes(n) || n.includes(f))) { best = 1; }
    }
  }
  return best;
}

export function accountTitle(a: CatalogAccount): string {
  return a.name || a.login || a.id;
}

/** 후보 순서: 같음 > 포함 > 나머지, 같은 점수끼리는 가나다순. query 가 있으면 name·login·id 에 그 글자가 든 것만. */
export function rankAccounts(accounts: readonly CatalogAccount[], hints: readonly string[], query = ""): CatalogAccount[] {
  const q = norm(query);
  const found = q ? accounts.filter((a) => [a.name, a.login, a.id].some((f) => norm(f).includes(q))) : [...accounts];
  return found
    .map((a) => ({ a, score: accountScore(a, hints) }))
    .sort((x, y) => y.score - x.score || accountTitle(x.a).localeCompare(accountTitle(y.a), "ko"))
    .map((x) => x.a);
}

function accountMeta(a: CatalogAccount): string {
  const title = accountTitle(a);
  const parts = [a.login ? `@${a.login}` : "", a.id !== a.login ? a.id : ""].filter((p) => p && p !== title);
  return parts.join(" · ");
}

const LABEL: Record<CodeHostKind, MessageKey> = {
  github: "members.form.github",
  gitlab: "members.form.gitlab",
  bitbucket: "members.form.bitbucket",
};

/**
 * 칸 아래 안내: 권한 오류 > 고를 계정 있음 > 아직 목록 없음 > 읽었는데 조직·저장소 없음 > 계정만 없음.
 * 어느 경우든 직접 적을 수 있다.
 */
export function accountHint(entry: CatalogHost | undefined): MessageKey {
  const state = catalogState(entry);
  if (state === "failed" && catalogErrorKind(entry?.error ?? null) === "auth") { return "members.form.code_auth"; }
  if (entry && entry.accounts.length > 0) { return "members.form.code_hint"; }
  if (!entry || !entry.syncedAt) { return "members.form.code_no_list"; }
  if (state === "done" && entry.owners.length === 0 && entry.repos.length === 0) { return "members.form.code_empty"; }
  if (state === "done") { return "members.form.code_no_accounts"; }
  return "members.form.code_no_list";
}

/**
 * 팀원의 GitHub·GitLab·Bitbucket 계정 칸: GitLab·Bitbucket 은 그 호스트가 켜져 있을 때만 보인다(연결 화면의 읽는 범위).
 * GitHub 은 '만든 기능의 피드백'에도 쓰여 늘 보이고, 목록을 읽기 전에는 원래 안내(members.form.github_hint)를 보인다.
 * 수집기가 읽어 온 계정 목록에서 고르거나(이름이 비슷한 후보 먼저, 적으면 거르기) 직접 적는다. 목록이 없으면 직접 입력만.
 * 비슷한 후보는 위에 올려 보이기만 한다 — 자동으로 고르거나 채우지 않는다(팀장이 줄을 눌러야 연결). 칸의 처음 값은 저장 값 또는 빈 값.
 */
export function CodeAccountPicker({ kind, value, onChange, hints }: {
  kind: CodeHostKind;
  value: string;
  onChange: (value: string) => void;
  /** 팀원 이름·별칭·이메일 앞부분 등 — 비슷한 계정을 위로 */
  hints: readonly string[];
}) {
  const t = useT();
  const settings = useQuery({ queryKey: activityKeys.settings, queryFn: getActivitySettings, retry: false });
  const catalog = useQuery({ queryKey: codeHostKeys.catalog, queryFn: getCatalog, retry: false });
  const [scopeKey, hostKey] = SETTINGS[kind];
  const on = Boolean(settings.data && settings.data[scopeKey].length > 0);
  if (kind !== "github" && !on) { return null; }
  const host = CODE_HOST_NAME[kind];
  const entry = findCatalog(catalog.data, kind, settings.data?.[hostKey] ?? "");
  const accounts = entry?.accounts ?? [];
  const v = value.trim();
  const picked = accounts.find((a) => a.id === v || (kind === "gitlab" && a.id === v.toLowerCase()));
  const list = picked ? [picked] : rankAccounts(accounts, hints, v).slice(0, SHOW);
  return (
    <div className="flex flex-col gap-2">
      <TextField label={t(LABEL[kind])} description={t(kind === "github" && !entry?.syncedAt ? "members.form.github_hint" : accountHint(entry))}
        value={value} onValueChange={({ value: next }) => onChange(next)}
        inputProps={{ maxLength: kind === "github" ? 40 : 128, autoCapitalize: "none", spellCheck: false }} />
      {accounts.length > 0 && list.length > 0 ? (
        <List aria-label={t("members.form.code_candidates", { host })}>
          {list.map((a) => (
            <ListRow key={a.id} title={accountTitle(a)} meta={accountMeta(a)} selected={a === picked}
              onClick={() => onChange(a.id)} />
          ))}
        </List>
      ) : null}
      {accounts.length > 0 && list.length === 0 ? <p className="text-sm text-fg-muted">{t("members.form.code_no_match")}</p> : null}
    </div>
  );
}
