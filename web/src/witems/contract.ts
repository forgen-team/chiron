/** Witems app contract 1 — the shell's AppContext (witems docs/APP-CONTRACT.md). */
export type Unmount = () => void;
export type AppTheme = "light" | "dark";

/**
 * Page action the app hands to the shell (contract 1, optional — witems docs/UI-PAGE-LAYOUT.md).
 * kind "settings" is the app's settings entry. href is a basePath-relative path ("/settings").
 */
export interface AppAction {
  id: string;
  label: string;
  /** lucide icon name (kebab-case) */
  icon?: string;
  href?: string;
  onSelect?: () => void;
  /** more: 늘 ⋯ 안(모르는 셸은 default 로 읽음) */
  kind?: "default" | "settings" | "more";
  danger?: boolean;
}

/** ⌘K command for the shell's unified search (contract 1, optional — "명령"). At most 50. */
export interface AppCommand {
  id: string;
  /** up to 60 characters */
  label: string;
  group?: string;
  /** up to 10 words */
  keywords?: string[];
  href?: string;
  onSelect?: () => void;
  shortcut?: string;
}

/** Screen body width name ("화면 폭", 2026-11-30) — same names as the ui Page `width`. */
export type AppPageWidth = "narrow" | "default" | "wide" | "split" | "reading" | "today" | "full";

export interface AppContext {
  contract: 1;
  app: string;
  basePath: string;
  apiBase: string;
  /** basePath-relative path, e.g. "/members/3" */
  readonly path: string;
  readonly search: string;
  /** every path/search change: navigate results, back/forward, section menu (nav.items) and the shell ← */
  onRouteChange(callback: (path: string, search: string) => void): () => void;
  navigate(to: string, options?: { replace?: boolean }): void;
  user: { id: string; email: string; name: string | null; role: string };
  readonly theme: AppTheme;
  onThemeChange(callback: (theme: AppTheme) => void): () => void;
  setTitle(title: string | null): void;
  /**
   * Optional (2026-11-30): the screen's body width so the shell's header row (title · page actions) ends at the same edge.
   * Called whenever the screen changes; null = no cap (as before). Older shells don't have it.
   */
  setPageWidth?(width: AppPageWidth | null): void;
  /** section menu (nav.items) counts keyed by the item's href ("/", "/practice") */
  setBadges?(badges: Record<string, number>): void;
  /** phone: hide the shell bars (rehearsal speaking practice) */
  setImmersive?(on: boolean): void;
  /** Optional: older shells don't have it — the app then keeps its own settings link. */
  setActions?(actions: AppAction[] | null): void;
  /** Optional: when present the shell owns ⌘K and the app registers commands instead of binding its own. */
  setCommands?(commands: AppCommand[] | null): void;
  /**
   * Optional: leave confirmation. Before a shell-side move (shell links, browser back/forward)
   * the shell calls guard(); false (or a Promise resolving false) keeps the screen. null clears; the shell clears on unmount.
   */
  setLeaveGuard?(guard: (() => boolean | Promise<boolean>) | null): void;
  portal: HTMLElement;
}
