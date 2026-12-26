import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { listMembers, teamKeys, type Member } from "@/src/shared/api/team";
import type { CommandItem } from "@forgen-team/ui";
import { getLang, tIn, useLang, type Lang, type MessageKey } from "@/src/shared/i18n";
import { memberIdIn } from "./pageActions";

/**
 * ⌘K 명령. Witems 는 셸 통합 검색에 넘기고(ctx.setCommands), 단독판은 키트 AppFrame ⌘K(CommandPalette)가 같은 목록을 쓴다.
 * 모두 앱 안 주소로의 이동이다 — `link` 면 진짜 링크(새 탭 가능)도 주고, 아니면 실행만(시트·폼을 여는 것).
 */
export interface CommandSpec {
  id: string;
  label: string;
  group: string;
  keywords: string[];
  /** 앱 안 주소(단독판 기준 — 오늘은 "/") */
  to: string;
  link: boolean;
}

/** 고정 9개 + 팀원별 3개 × 13명 = 48 — 셸 상한 50 안. */
export const RECENT_MEMBER_LIMIT = 13;

/** 검색 낱말: 사전의 쉼표 목록 + 더할 것. */
function words(lang: Lang, key: MessageKey, ...extra: string[]): string[] {
  return [...tIn(lang, key).split(",").map((w) => w.trim()).filter(Boolean), ...extra];
}

function memberCommands(m: Member, lang: Lang): CommandSpec[] {
  const t = (key: MessageKey, params?: Record<string, string>) => tIn(lang, key, params);
  const base = `/members/${encodeURIComponent(m.id)}`;
  const name = m.displayName;
  const group = t("app.cmd.group_members");
  return [
    { id: `member:${m.id}`, label: name, group, keywords: ["member", name], to: base, link: true },
    { id: `meeting:${m.id}`, label: t("app.cmd.member_meeting", { name }), group, keywords: words(lang, "app.cmd.kw_member_meeting", name), to: `${base}/meetings/next`, link: true },
    { id: `record:${m.id}`, label: t("app.cmd.member_record", { name }), group, keywords: words(lang, "app.cmd.kw_member_record", name), to: `${base}?record=1`, link: false },
  ];
}

/**
 * 명령을 넣을 팀원: 최근 연 순서 → 모자라면 나머지 팀원(목록 순서)으로 13명까지 채운다.
 * [추정] 채우기는 설계에 없지만, 처음 켰을 때 팀원 명령이 하나도 없으면 ⌘K 로 팀원을 못 찾으므로 둔다.
 */
export function commandMembers(members: Member[], recentIds: string[]): Member[] {
  const active = members.filter((m) => !m.archivedAt);
  const byId = new Map(active.map((m) => [m.id, m]));
  const picked = recentIds.flatMap((id) => byId.get(id) ?? []);
  const rest = active.filter((m) => !picked.includes(m));
  return [...picked, ...rest].slice(0, RECENT_MEMBER_LIMIT);
}

/** 고정 9(이번 주 · 1:1 · 약속 · 팀원 · 배분 · 근거 후보 · 기록 · 일 기록 · 연결) + 팀원별 3. "기록"은 지금 화면 위에 기록 시트를 연다. 문구는 지금 언어. */
export function buildCommands(members: Member[], recentIds: string[], pathname = "/", lang: Lang = getLang()): CommandSpec[] {
  const here = pathname || "/";
  const t = (key: MessageKey) => tIn(lang, key);
  return [
    { id: "today", label: t("app.nav.today"), group: "chiron", keywords: words(lang, "app.cmd.kw_today"), to: "/", link: true },
    { id: "oos", label: t("app.nav.oos"), group: "chiron", keywords: words(lang, "app.cmd.kw_oos"), to: "/oos", link: true },
    { id: "promises", label: t("app.nav.promises"), group: "chiron", keywords: words(lang, "app.cmd.kw_promises"), to: "/promises", link: true },
    { id: "members", label: t("app.nav.members"), group: "chiron", keywords: words(lang, "app.cmd.kw_members"), to: "/members", link: true },
    { id: "work", label: t("app.nav.work"), group: "chiron", keywords: words(lang, "app.cmd.kw_work"), to: "/work", link: true },
    { id: "review", label: t("app.review"), group: "chiron", keywords: words(lang, "app.cmd.kw_review"), to: "/review", link: true },
    { id: "record", label: t("app.cmd.record"), group: "chiron", keywords: words(lang, "app.cmd.kw_record"), to: `${here}?record=1`, link: false },
    { id: "work-new", label: t("app.cmd.work_new"), group: "chiron", keywords: words(lang, "app.cmd.kw_work_new"), to: "/work?new=1", link: false },
    { id: "settings", label: t("app.nav.settings"), group: "chiron", keywords: words(lang, "app.cmd.kw_settings"), to: "/settings", link: true },
    ...commandMembers(members, recentIds).flatMap((m) => memberCommands(m, lang)),
  ];
}

const RECENT_KEY = "chiron.recentMembers";

function readRecent(): string[] {
  try {
    const raw = JSON.parse(window.localStorage.getItem(RECENT_KEY) ?? "[]") as unknown;
    return Array.isArray(raw) ? raw.filter((v): v is string => typeof v === "string").slice(0, RECENT_MEMBER_LIMIT) : [];
  } catch (error) {
    // 저장소가 막혔거나(사생활 보호 창) 값이 깨졌으면 최근 목록 없이 간다 — 명령은 팀원 목록 순서로 채운다.
    console.warn("chiron: could not read the recent members", error);
    return [];
  }
}

function writeRecent(ids: string[]): void {
  try {
    window.localStorage.setItem(RECENT_KEY, JSON.stringify(ids));
  } catch (error) {
    console.warn("chiron: could not save the recent members", error);
  }
}

/** 지금 화면이 팀원 아래(/members/:id…)면 그 팀원을 최근 목록 맨 앞으로. 최근 id 목록을 돌려준다. */
export function useRecentMembers(pathname: string): string[] {
  const [recent, setRecent] = useState(readRecent);
  const current = memberIdIn(pathname);
  useEffect(() => {
    if (!current) { return; }
    setRecent((prev) => {
      if (prev[0] === current) { return prev; }
      const next = [current, ...prev.filter((id) => id !== current)].slice(0, RECENT_MEMBER_LIMIT);
      writeRecent(next);
      return next;
    });
  }, [current]);
  return recent;
}

/** 지금 쓸 명령 목록(팀원 목록 query 캐시를 함께 쓴다). 언어가 바뀌면 다시 만든다. */
export function useCommandSpecs(pathname: string): CommandSpec[] {
  const recent = useRecentMembers(pathname);
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const lang = useLang();
  return useMemo(() => buildCommands(members.data ?? [], recent, pathname, lang), [members.data, recent, pathname, lang]);
}

/** 명령 → 키트 CommandItem(단독판 AppFrame·구버전 셸 팔레트). 일반 선택은 앱 라우터로, 링크인 것만 href(새 탭). */
export function toCommandItems(specs: CommandSpec[], go: (to: string) => void): CommandItem[] {
  return specs.map((s) => ({ id: s.id, label: s.label, group: s.group, keywords: s.keywords, ...(s.link ? { href: s.to } : {}), onSelect: () => go(s.to) }));
}
