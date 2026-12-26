import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { splitList, type CodeHostKind } from "@/src/shared/api/activity";
import {
  CODE_HOST_CLOUD, CODE_HOST_NAME, catalogErrorKind, catalogState, codeHostKeys, findCatalog, refreshCatalog, upsertCatalog,
  type CatalogHost,
} from "@/src/shared/api/codeHosts";
import { Button, Checkbox, TextField } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { cn } from "@/src/shared/lib/cn";
import { SaveError } from "@/src/shared/ui/SaveError";
import { touchLink } from "@/src/shared/ui/links";
import { lateText, useCollectorStatus, useLateTick } from "./CollectorAgent";
import { coveredBy, filterGroups, knownPaths, scopeGroups, type ScopeGroup, type ScopeNode } from "./scopeTree";

/** 한 호스트의 고치는 중인 값: 목록에서 체크한 것 + 손으로 적은 것(한 줄에 하나) + 셀프호스트 주소. 저장 값 = 둘의 합. */
export interface HostDraft {
  host: string;
  checked: string[];
  manual: string;
}

/**
 * 연결 화면 위 출처 줄을 눌러 내려온 칸의 위 여백: 앱 상단 바(--app-header-offset, 셸이 정함) + 한 칸.
 * 고정 머리줄 높이를 따라가므로 칸 제목이 머리줄에 가리지 않는다(r7 M7).
 */
export const SCOPE_SCROLL_MARGIN = "scroll-mt-[calc(var(--app-header-offset,0px)+1rem)]";

/** 이보다 항목(묶음 + 그 아래)이 많으면 거르기 칸을 보인다. */
const FILTER_FROM = 12;

const FIELD: Record<CodeHostKind, { label: MessageKey; hint: MessageKey; placeholder: string }> = {
  github: { label: "settings.conn.github_field", hint: "settings.conn.github_field_hint", placeholder: "org · owner/repo" },
  gitlab: { label: "settings.conn.gitlab_field", hint: "settings.conn.gitlab_field_hint", placeholder: "group · group/project" },
  bitbucket: { label: "settings.conn.bitbucket_field", hint: "settings.conn.bitbucket_field_hint", placeholder: "workspace · workspace/repo" },
};

const REASON: Record<ReturnType<typeof catalogErrorKind>, MessageKey> = {
  auth: "settings.conn.cat_reason_auth",
  rate: "settings.conn.cat_reason_rate",
  other: "settings.conn.cat_reason_other",
};

/** 저장할 때 합칠 값(소문자): 체크한 것 ∪ 손으로 적은 것. */
export function draftEntries(d: HostDraft): string[] {
  return [...d.checked, ...splitList(d.manual).map((s) => s.toLowerCase())];
}

/** 저장된 범위 → 목록에 있는 것은 체크로, 없는 것은 손으로 적기로. */
export function initialDraft(scope: readonly string[], host: string, catalog: CatalogHost | undefined): HostDraft {
  const known = knownPaths(scopeGroups(catalog));
  return {
    host,
    checked: scope.filter((s) => known.has(s)),
    manual: scope.filter((s) => !known.has(s)).join("\n"),
  };
}

/**
 * 읽는 범위의 호스트 한 칸(GitHub·GitLab·Bitbucket): [목록 읽기]/[다시 읽기]와 진행 줄, owner 체크(그 owner 전체) + 펼쳐서 저장소 체크,
 * 접힌 '손으로 적기'(목록에 없는 저장 값이 있으면 펼침)와 '셀프호스트 주소'(비우면 클라우드, 주소마다 목록이 따로).
 */
export function CodeHostScope({ kind, draft, catalog, onChange }: {
  kind: CodeHostKind;
  draft: HostDraft;
  catalog: readonly CatalogHost[] | undefined;
  onChange: (next: HostDraft) => void;
}) {
  const t = useT();
  const name = CODE_HOST_NAME[kind];
  const entry = findCatalog(catalog, kind, draft.host);
  const groups = useMemo(() => scopeGroups(entry), [entry]);
  const selected = useMemo(() => new Set(draftEntries(draft)), [draft]);
  const [manualOpen, setManualOpen] = useState(() => splitList(draft.manual).length > 0);
  const [hostOpen, setHostOpen] = useState(() => draft.host !== "");
  const [q, setQ] = useState("");

  const toggle = (path: string, on: boolean) => {
    if (on) {
      onChange({ ...draft, checked: [...draft.checked.filter((c) => !c.startsWith(`${path}/`) && c !== path), path] });
      return;
    }
    const manual = splitList(draft.manual);
    const inManual = manual.some((m) => m.toLowerCase() === path);
    onChange({
      ...draft,
      checked: draft.checked.filter((c) => c !== path),
      manual: inManual ? manual.filter((m) => m.toLowerCase() !== path).join("\n") : draft.manual,
    });
  };
  const setHost = (host: string) => {
    // 다른 주소의 목록으로 바뀌므로, 체크한 것은 손으로 적기로 옮긴다(사라지지 않게).
    if (draft.checked.length === 0) { onChange({ ...draft, host }); return; }
    onChange({ host, checked: [], manual: [...new Set(draftEntries(draft))].join("\n") });
    setManualOpen(true);
  };

  const shown = filterGroups(groups, q);
  const total = groups.reduce((n, g) => n + 1 + g.children.length, 0);
  const field = FIELD[kind];
  return (
    <fieldset id={`scope-${kind}`} className={cn("flex flex-col gap-3", SCOPE_SCROLL_MARGIN)}>
      <legend className="mb-2 text-sm font-medium text-fg">{name}</legend>
      <CatalogStatus kind={kind} host={draft.host} entry={entry} groups={groups.length} />
      {total > FILTER_FROM ? (
        <TextField label={t("settings.conn.cat_filter")} value={q} onValueChange={({ value }) => setQ(value)}
          inputProps={{ type: "search", maxLength: 100, autoCapitalize: "none", spellCheck: false, onKeyDown: (e) => { if (e.key === "Enter") { e.preventDefault(); } } }} />
      ) : null}
      {shown.length > 0 ? (
        <ul aria-label={t("settings.conn.cat_list", { host: name })} className="flex max-h-96 flex-col overflow-y-auto">
          {shown.map((g) => <GroupRow key={g.path} group={g} selected={selected} forceOpen={q.trim() !== "" && g.children.length > 0} onToggle={toggle} />)}
        </ul>
      ) : null}
      {q.trim() && shown.length === 0 ? <p className="text-sm text-fg-muted">{t("settings.conn.cat_no_match")}</p> : null}
      <button type="button" className={cn(touchLink, "w-fit")} aria-expanded={manualOpen} onClick={() => setManualOpen(!manualOpen)}>
        {t("settings.conn.manual")}
      </button>
      {manualOpen ? (
        <TextField multiline label={t(field.label)} description={t(field.hint)} value={draft.manual}
          onValueChange={({ value }) => onChange({ ...draft, manual: value })} placeholder={field.placeholder}
          textareaProps={{ rows: 3, autoCapitalize: "none", spellCheck: false }} />
      ) : null}
      <button type="button" className={cn(touchLink, "w-fit")} aria-expanded={hostOpen} onClick={() => setHostOpen(!hostOpen)}>
        {draft.host.trim() ? t("settings.conn.host_set", { host: draft.host.trim() }) : t("settings.conn.host_open")}
      </button>
      {hostOpen ? (
        <TextField label={t("settings.conn.host_field", { host: name })} description={t("settings.conn.host_hint", { cloud: CODE_HOST_CLOUD[kind] })}
          value={draft.host} onValueChange={({ value }) => setHost(value)} placeholder="git.example.com"
          inputProps={{ maxLength: 253, autoCapitalize: "none", spellCheck: false }} />
      ) : null}
    </fieldset>
  );
}

/** [목록 읽기]/[다시 읽기] + 한 줄 상태(읽는 중 · 응답 없음 · 못 읽음(이유) · 읽음(일부만)). */
function CatalogStatus({ kind, host, entry, groups }: { kind: CodeHostKind; host: string; entry: CatalogHost | undefined; groups: number }) {
  const t = useT();
  const queryClient = useQueryClient();
  const refresh = useMutation({
    mutationFn: () => refreshCatalog(kind, host),
    onSuccess: (row) => { queryClient.setQueryData<CatalogHost[]>(codeHostKeys.catalog, (old) => upsertCatalog(old, row)); },
  });
  const collector = useCollectorStatus();
  const waiting = entry !== undefined && (entry.syncedAt === null || !(Date.parse(entry.syncedAt) > Date.parse(entry.requestedAt)));
  useLateTick(entry?.requestedAt, waiting);
  const state = catalogState(entry);
  const reading = state === "reading";
  let text: string | null = null;
  if (reading) { text = t("settings.conn.cat_reading"); }
  else if (state === "silent") { text = lateText(collector); }
  else if (state === "failed") { text = t("settings.conn.cat_failed", { reason: t(REASON[catalogErrorKind(entry?.error ?? null)]) }); }
  else if (state === "done" && entry) {
    const read = groups === 0 ? t("settings.conn.cat_empty") : `✓ ${t("settings.conn.cat_done", { owners: groups, repos: entry.repos.length })}`;
    const noAccounts = groups > 0 && entry.accounts.length === 0 ? ` · ${t("settings.conn.cat_no_accounts")}` : "";
    text = `${read}${entry.truncated ? ` · ${t("settings.conn.cat_truncated")}` : ""}${noAccounts}`;
  }
  const bad = state === "failed" || state === "silent";
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" variant="secondary" size="sm" loading={refresh.isPending || reading} onClick={() => refresh.mutate()}>
          {t(state === "none" ? "settings.conn.cat_read" : "settings.conn.cat_reread")}
        </Button>
        {text ? <span role="status" className={cn("text-sm", bad ? "text-danger" : "text-fg-secondary")}>{text}</span> : null}
      </div>
      <SaveError error={refresh.error} />
    </div>
  );
}

function ownerLabel(n: ScopeNode): string {
  return n.name && n.name.toLowerCase() !== n.path ? `${n.name} (${n.path})` : n.path;
}

/** owner 한 줄: 체크(그 owner 전체) + 안의 n개 펼치기. owner 를 체크하면 아래 체크는 포함된 것으로(눌러 바꿀 수 없음). */
function GroupRow({ group, selected, forceOpen, onToggle }: {
  group: ScopeGroup;
  selected: ReadonlySet<string>;
  forceOpen: boolean;
  onToggle: (path: string, on: boolean) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(() => group.children.some((c) => selected.has(c.path)));
  const checked = selected.has(group.path);
  const some = !checked && group.children.some((c) => selected.has(c.path));
  const expanded = forceOpen || open;
  return (
    <li className="flex flex-col">
      <div className="flex flex-wrap items-center gap-3">
        <Checkbox label={ownerLabel(group)} checked={checked} indeterminate={some} onCheckedChange={(v) => onToggle(group.path, v === true)} />
        {group.children.length > 0 ? (
          <button type="button" className={touchLink} aria-expanded={expanded} disabled={forceOpen}
            aria-label={t("settings.conn.cat_inside_of", { path: group.path, count: group.children.length })} onClick={() => setOpen(!open)}>
            {t("settings.conn.cat_inside", { count: group.children.length })}
          </button>
        ) : null}
      </div>
      {expanded && group.children.length > 0 ? (
        <ul aria-label={group.path} className="flex flex-col pl-6">
          {group.children.map((c) => {
            const covered = coveredBy(c.path, selected) !== null;
            return (
              <li key={c.path}>
                <Checkbox label={c.name ? ownerLabel(c) : c.path} checked={covered || selected.has(c.path)} disabled={covered}
                  onCheckedChange={(v) => onToggle(c.path, v === true)} />
              </li>
            );
          })}
        </ul>
      ) : null}
    </li>
  );
}
