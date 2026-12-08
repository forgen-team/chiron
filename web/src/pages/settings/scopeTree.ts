import type { CatalogHost } from "@/src/shared/api/codeHosts";

/**
 * '읽는 범위' 체크 목록의 모양: 최상위 owner(조직·최상위 그룹·워크스페이스)마다 한 묶음, 그 아래에 하위 그룹·저장소.
 * 범위 항목 하나는 자기와 그 아래 경로 전체를 덮는다(owner = 그 owner 전체, GitLab 그룹 = 하위 그룹·프로젝트 전체).
 */

export interface ScopeNode {
  path: string;
  /** 표시 이름(owner 만, 없으면 "") */
  name: string;
}

export interface ScopeGroup extends ScopeNode {
  /** 하위 그룹·저장소, 경로순 */
  children: ScopeNode[];
}

const top = (path: string) => path.split("/")[0];

/** 목록 → 최상위 owner 묶음(경로순). owner 목록에 없는 저장소도 그 첫 마디로 묶는다. */
export function scopeGroups(catalog: CatalogHost | undefined): ScopeGroup[] {
  if (!catalog) { return []; }
  const groups = new Map<string, ScopeGroup>();
  const group = (path: string) => {
    let g = groups.get(path);
    if (!g) { g = { path, name: "", children: [] }; groups.set(path, g); }
    return g;
  };
  const seen = new Set<string>();
  for (const o of catalog.owners) {
    if (seen.has(o.path)) { continue; }
    seen.add(o.path);
    if (o.path === top(o.path)) { group(o.path).name = o.name; }
    else { group(top(o.path)).children.push({ path: o.path, name: o.name }); }
  }
  for (const r of catalog.repos) {
    if (seen.has(r)) { continue; }
    seen.add(r);
    group(top(r)).children.push({ path: r, name: "" });
  }
  const list = [...groups.values()].sort((a, b) => a.path.localeCompare(b.path));
  for (const g of list) { g.children.sort((a, b) => a.path.localeCompare(b.path)); }
  return list;
}

/** 목록에 있는 경로 전부(묶음 + 그 아래). */
export function knownPaths(groups: readonly ScopeGroup[]): Set<string> {
  return new Set(groups.flatMap((g) => [g.path, ...g.children.map((c) => c.path)]));
}

/** path 가 다른 항목(자기 위 경로) 아래에 들어가 있나. */
export function coveredBy(path: string, entries: Iterable<string>): string | null {
  for (const e of entries) {
    if (path !== e && path.startsWith(`${e}/`)) { return e; }
  }
  return null;
}

/** 저장할 목록: 같은 값은 한 번, 위 경로에 덮인 항목은 뺀다(owner 를 고르면 그 아래는 따로 저장하지 않음). */
export function scopeEntries(entries: readonly string[]): string[] {
  const unique = [...new Set(entries.map((e) => e.trim().toLowerCase()).filter(Boolean))];
  return unique.filter((e) => coveredBy(e, unique) === null);
}

/** 거르기: 묶음 경로·이름이나 그 아래 경로·이름에 q 가 든 묶음. 걸린 하위만 남긴다(묶음만 걸리면 하위 전부). */
export function filterGroups(groups: readonly ScopeGroup[], q: string): ScopeGroup[] {
  const query = q.trim().toLowerCase();
  if (!query) { return [...groups]; }
  const hit = (n: ScopeNode) => n.path.includes(query) || n.name.toLowerCase().includes(query);
  return groups.flatMap((g) => {
    const children = g.children.filter((c) => hit(c));
    if (children.length > 0) { return [{ ...g, children }]; }
    return hit(g) ? [g] : [];
  });
}
