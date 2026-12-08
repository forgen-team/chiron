import { useEffect } from "react";
import { useLocation } from "react-router-dom";
import { t, type MessageKey } from "@/src/shared/i18n";

/**
 * 들어온 구역 기억(v5 이동 구조: 구역 → 팀원 페이지 2단).
 * 팀원 페이지(/members/:id…)는 구역이 아니므로, 마지막으로 머문 구역 화면의 주소를 기억해 두었다가
 * 페이지 위 '← 구역'·경로의 첫 칸과 메뉴의 현재 표시에 쓴다. 새로 연 팀원 페이지(기억 없음)는 첫 화면(/)으로 본다.
 *
 * 기억은 이 페이지(문서)가 살아 있는 동안만 둔다 — 앱 안에서 눌러 옮긴 것만 '들어온 구역'이다.
 * 주소를 직접 치거나·새로 고치거나·바깥 링크로 열면 문서가 새로 떠서 기억이 비고, 팀원 페이지는 첫 화면(이번 주)에서 온 것으로 본다(감사 r6 Y4).
 * (예전에는 sessionStorage 에 두어, 같은 탭에서 연결을 본 뒤 팀원 주소를 직접 열면 '← 연결'·메뉴 '연결'이 켜졌다.)
 */

/** 구역 화면의 뿌리 경로와 이름(사전 키). 뿌리 아래 하위 화면(/settings/slack 등)도 같은 구역이다. */
const SECTION_ROOTS: ReadonlyArray<{ root: string; label: MessageKey; exact?: boolean }> = [
  { root: "/", label: "app.nav.today", exact: true },
  { root: "/oos", label: "app.nav.oos" },
  { root: "/promises", label: "app.nav.promises" },
  { root: "/settings", label: "app.nav.settings" },
  { root: "/members", label: "app.nav.members", exact: true },
  { root: "/work", label: "app.nav.work" },
  { root: "/review", label: "app.review", exact: true },
  { root: "/reflect", label: "app.title.reflect", exact: true },
  { root: "/accuracy", label: "app.title.accuracy", exact: true },
];

/** 이 문서에서 마지막으로 머문 구역 주소(경로+검색어). 새 문서는 null. */
let remembered: string | null = null;
/** 돌아갈 때 다시 열면 안 되는 한때의 주소 값(추가 패널·기록 시트). */
const TRANSIENT_PARAMS = ["new", "record"];
const FALLBACK = "/";

/** 이 경로가 구역 화면이면 그 구역의 뿌리, 아니면(팀원 페이지 등) null. */
export function sectionRootOf(pathname: string): string | null {
  for (const s of SECTION_ROOTS) {
    if (s.exact ? pathname === s.root : pathname === s.root || pathname.startsWith(`${s.root}/`)) { return s.root; }
  }
  return null;
}

/** 구역 이름(지금 언어). 모르는 뿌리는 첫 화면 이름. */
export function sectionLabel(root: string): string {
  return t((SECTION_ROOTS.find((s) => s.root === root) ?? SECTION_ROOTS[0]).label);
}

/** 구역 화면에 들어올 때마다 그 주소(경로+검색어, 한때의 값은 뺀다)를 기억한다. 구역이 아니면 아무것도 하지 않는다. */
export function rememberSection(pathname: string, search: string): void {
  if (sectionRootOf(pathname) === null) { return; }
  const params = new URLSearchParams(search);
  TRANSIENT_PARAMS.forEach((p) => params.delete(p));
  const rest = params.toString();
  remembered = rest ? `${pathname}?${rest}` : pathname;
}

/** 기억을 비운다 — 새 문서로 연 것과 같다(테스트가 화면마다 부른다). */
export function forgetSection(): void {
  remembered = null;
}

export interface EnteredFrom {
  /** 돌아갈 주소(경로+검색어) */
  href: string;
  /** 구역 뿌리(메뉴 현재 표시) */
  root: string;
  /** 구역 이름 */
  label: string;
}

/** 팀원 페이지가 들어온 구역. 기억이 없거나 깨졌으면 첫 화면. */
export function enteredFrom(): EnteredFrom {
  const saved = remembered ?? FALLBACK;
  const path = saved.split("?")[0] ?? FALLBACK;
  const root = sectionRootOf(path);
  if (root === null) { return { href: FALLBACK, root: FALLBACK, label: sectionLabel(FALLBACK) }; }
  return { href: saved, root, label: sectionLabel(root) };
}

/** 구역 화면에 들어올 때마다 주소를 기억한다(팀원 페이지의 '← 구역'·경로 첫 칸). 단독판·Witems 두 틀이 함께 쓴다. */
export function useRememberSection(): void {
  const { pathname, search } = useLocation();
  useEffect(() => { rememberSection(pathname, search); }, [pathname, search]);
}
