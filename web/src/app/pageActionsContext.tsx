import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { getLang, useLang, type Lang } from "@/src/shared/i18n";
import { onSettingsScreen, pageActionsFor, settingsLabel, type PageAction } from "./pageActions";
import type { TitleParts } from "./titles";

/**
 * 화면이 넘기는 페이지 동작 핸들러. 목록·순서·이름은 pageActionsFor 가 정하고, 화면은 실행만 넘긴다.
 * - 함수: 그 동작을 실행한다(`to` 가 있는 동작이면 이동 대신 실행).
 * - null: 그 동작을 숨긴다(예: 함께 일하지 않게 된 팀원의 기록·면담, 끝난 조치의 "끝남 표시").
 * - 넘기지 않음: `to` 가 있으면 이동, 없으면 숨김(아직 불러오는 중).
 */
export type PageActionHandlers = Record<string, (() => void) | null>;

interface Registration {
  path: string;
  /** id → 실행 가능(true)·숨김(false) */
  state: Record<string, boolean>;
  run: (id: string) => void;
  /** 이 화면에서는 "chiron 설정" 동작도 붙이지 않는다(404 같은 상태 화면 — 다음 행동은 1개) */
  hideSettings?: boolean;
}

interface Registry {
  current: Registration | null;
  set: (r: Registration | null) => void;
}

const RegistryContext = createContext<Registry | null>(null);

interface TitleRegistry {
  current: { path: string; parts: TitleParts } | null;
  set: (r: { path: string; parts: TitleParts } | null) => void;
}

const TitleContext = createContext<TitleRegistry | null>(null);

/** 페이지 동작 핸들러·제목 조각을 화면 → 셸(머리줄)로 올리는 자리. 단독판·Witems 둘 다 AppProviders 가 둔다. */
export function PageActionsProvider({ children }: { children: ReactNode }) {
  const [current, set] = useState<Registration | null>(null);
  const [title, setTitle] = useState<TitleRegistry["current"]>(null);
  const value = useMemo(() => ({ current, set }), [current]);
  const titleValue = useMemo(() => ({ current: title, set: setTitle }), [title]);
  return (
    <RegistryContext.Provider value={value}>
      <TitleContext.Provider value={titleValue}>{children}</TitleContext.Provider>
    </RegistryContext.Provider>
  );
}

/**
 * 화면이 아는 제목 조각(면담 날짜·조치 요약 등)을 셸 제목에 넘긴다. 팀원 이름·연습 상황은 셸이 직접 읽으므로 넘기지 않아도 된다.
 */
export function usePageTitleParts(parts: TitleParts): void {
  const registry = useContext(TitleContext);
  const { pathname } = useLocation();
  const set = registry?.set;
  const key = JSON.stringify(parts);
  useEffect(() => {
    if (!set) { return; }
    set({ path: pathname, parts: JSON.parse(key) as TitleParts });
    return () => set(null);
  }, [set, pathname, key]);
}

/** 지금 화면이 넘긴 제목 조각(다른 화면 것이면 빈 값). */
export function useRegisteredTitleParts(): TitleParts {
  const registry = useContext(TitleContext);
  const { pathname } = useLocation();
  return registry?.current && registry.current.path === pathname ? registry.current.parts : {};
}

/** 화면이 페이지 동작 핸들러를 등록한다(화면을 떠나면 지운다). 핸들러는 매번 새로 만들어도 된다 — 보이는 동작이 바뀔 때만 다시 알린다. */
export function usePageActionHandlers(handlers: PageActionHandlers): void {
  const registry = useContext(RegistryContext);
  const { pathname } = useLocation();
  const ref = useRef(handlers);
  ref.current = handlers;
  const signature = Object.entries(handlers).map(([k, v]) => `${k}:${v ? 1 : 0}`).sort().join(",");
  const set = registry?.set;
  useEffect(() => {
    if (!set) { return; }
    const state: Record<string, boolean> = {};
    for (const entry of signature ? signature.split(",") : []) {
      const [k, v] = entry.split(":");
      state[k] = v === "1";
    }
    set({ path: pathname, state, run: (id) => ref.current[id]?.() });
    return () => set(null);
  }, [set, pathname, signature]);
}

/** 상태 화면(404)이 페이지 동작을 하나도 붙이지 않게 한다 — "chiron 설정"까지. 화면을 떠나면 푼다. */
export function useNoPageActions(): void {
  const set = useContext(RegistryContext)?.set;
  const { pathname } = useLocation();
  useEffect(() => {
    if (!set) { return; }
    set({ path: pathname, state: {}, run: () => undefined, hideSettings: true });
    return () => set(null);
  }, [set, pathname]);
}

/** 셸·머리줄이 그릴 동작 하나(계약 AppAction 과 같은 모양). */
export interface ResolvedAction {
  id: string;
  label: string;
  icon?: string;
  /** 이동 동작의 앱 안 주소(새 탭용 진짜 링크) */
  href?: string;
  onSelect: () => void;
  kind?: "default" | "settings" | "more";
  danger?: boolean;
}

/** 지금 화면의 페이지 동작: 화면 동작 → "chiron 설정"(설정 화면 밖에서만) → 위험 동작. */
export function useResolvedPageActions(): ResolvedAction[] {
  const registry = useContext(RegistryContext);
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const navigateRef = useRef(navigate);
  navigateRef.current = navigate;
  const reg = registry?.current && registry.current.path === pathname ? registry.current : null;
  const lang = useLang();
  return useMemo(() => resolveActions(pageActionsFor(pathname, search, lang), reg, onSettingsScreen(pathname) || reg?.hideSettings === true,
    (to) => navigateRef.current(to), lang), [pathname, search, reg, lang]);
}

export function resolveActions(list: PageAction[], reg: Registration | null, onSettings: boolean, go: (to: string) => void, lang: Lang = getLang()): ResolvedAction[] {
  const page = list.flatMap((a): ResolvedAction[] => {
    const state = reg?.state[a.id];
    if (state === false) { return []; }
    const base = { id: a.id, label: a.label, icon: a.icon, danger: a.danger, ...(a.more ? { kind: "more" as const } : {}) };
    if (state === true && reg) { return [{ ...base, href: a.to, onSelect: () => reg.run(a.id) }]; }
    const to = a.to;
    return to ? [{ ...base, href: to, onSelect: () => go(to) }] : [];
  });
  const settings: ResolvedAction[] = onSettings ? [] : [{ id: "settings", label: settingsLabel(lang), icon: "settings", href: "/settings", kind: "settings", onSelect: () => go("/settings") }];
  return [...page.filter((a) => !a.danger), ...settings, ...page.filter((a) => a.danger)];
}
