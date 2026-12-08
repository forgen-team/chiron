/**
 * Where this UI runs: the standalone app (same origin as the Go server, /v1) or
 * inside the Witems shell as a Module Federation app (src/witems/mount.tsx sets it).
 * In Witems the API is /apps-api/chiron/v1, overlays render in the shell's
 * Shadow DOM portal, and the screen title goes to the shell's top bar.
 */
export interface WitemsRuntime {
  /** ctx.apiBase, e.g. "/apps-api/chiron/" */
  apiBase: string;
  /** element inside the app's Shadow DOM for popovers, sheets and toasts */
  portal: HTMLElement;
  /** shell top-bar title (null = the manifest title) */
  setTitle(title: string | null): void;
  /** shell page actions (ctx.setActions) — undefined when the shell predates it */
  setActions?: (actions: ShellAction[] | null) => void;
  /** phone: hide the shell bars (ctx.setImmersive) — only for rehearsal speaking practice */
  setImmersive?: (on: boolean) => void;
  /** shell ⌘K commands (ctx.setCommands) — undefined when the shell predates it; the app then keeps its own ⌘K */
  setCommands?: (commands: ShellCommand[] | null) => void;
  /** shell leave confirmation (ctx.setLeaveGuard) — undefined on older shells; the app then reverts the shell address itself */
  setLeaveGuard?: (guard: (() => boolean | Promise<boolean>) | null) => void;
  /** screen body width for the shell header row (ctx.setPageWidth, 2026-11-30) — undefined on older shells */
  setPageWidth?: (width: ShellPageWidth | null) => void;
  /** section menu counts keyed by the nav.items href, e.g. "/" (ctx.setBadges) */
  setBadges?: (badges: Record<string, number>) => void;
}

/** Same names as the contract's AppPageWidth (witems/contract.ts) and the app Page `width`. */
export type ShellPageWidth = "narrow" | "default" | "wide" | "split" | "reading" | "today" | "full";

/** Same shape as the contract's AppAction (witems/contract.ts) — kept here so shared code doesn't import the mount. */
export interface ShellAction {
  id: string;
  label: string;
  icon?: string;
  href?: string;
  onSelect?: () => void;
  kind?: "default" | "settings" | "more";
  danger?: boolean;
}

/** Same shape as the contract's AppCommand (witems/contract.ts). */
export interface ShellCommand {
  id: string;
  label: string;
  group?: string;
  keywords?: string[];
  href?: string;
  onSelect?: () => void;
}

let runtime: WitemsRuntime | null = null;

export function setWitemsRuntime(next: WitemsRuntime | null): void {
  runtime = next;
}

export function isWitems(): boolean {
  return runtime !== null;
}

export function witemsRuntime(): WitemsRuntime | null {
  return runtime;
}

/** Does the shell draw page actions (ctx.setActions)? Standalone and older shells: false. */
export function shellHasActions(): boolean {
  return typeof runtime?.setActions === "function";
}

/** Does the shell take the screen width (ctx.setPageWidth)? Standalone and older shells: false. */
export function shellHasPageWidth(): boolean {
  return typeof runtime?.setPageWidth === "function";
}

/** Does the shell take ⌘K commands (ctx.setCommands)? If not (standalone, older shells) the app binds its own ⌘K. */
export function shellHasCommands(): boolean {
  return typeof runtime?.setCommands === "function";
}

/** API base without a trailing slash: "/v1" standalone, "/apps-api/chiron/v1" in Witems. */
export function apiBase(): string {
  return runtime ? `${runtime.apiBase.replace(/\/+$/, "")}/v1` : "/v1";
}

/** Target for createPortal: document.body standalone, the Shadow DOM portal in Witems. */
export function portalRoot(): HTMLElement {
  return runtime?.portal ?? document.body;
}

/** Shell immersive mode (phone). No-op standalone and on shells without it. */
export function setImmersive(on: boolean): void {
  runtime?.setImmersive?.(on);
}
