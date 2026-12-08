import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import css from "@/src/styles/globals.css?inline";
import { AppProviders, appRoutes } from "@/src/app/App";
import { setWitemsRuntime, witemsRuntime, type WitemsRuntime } from "@/src/shared/config/runtime";
import { guessLang, setLang } from "@/src/shared/i18n";
import type { AppContext, Unmount } from "./contract";
import { initialAppPath } from "./address";
import { syncRouterWithShell } from "./routeSync";
import { ROOT_SELECTOR } from "./scope";
import { WitemsShell } from "./WitemsShell";

const ROOT_CLASS = ROOT_SELECTOR.slice(1);

/**
 * Witems contract: mount(el, ctx) → unmount. Styles go into the Shadow DOM
 * as one inline sheet; el and the portal carry the root class and
 * data-theme so the design tokens and dark mode apply to both. Screens live in
 * the shell URL's path (src/witems/address.ts); syncRouterWithShell ties the memory
 * data router (useBlocker 가 돌게) to ctx.path / ctx.onRouteChange / ctx.navigate.
 */
export function mount(el: HTMLElement, ctx: AppContext): Unmount {
  const runtime: WitemsRuntime = {
    apiBase: ctx.apiBase,
    portal: ctx.portal,
    setTitle: (title) => ctx.setTitle(title),
    // 구버전 셸에는 setActions 가 없다 — 그때는 undefined 로 두어 앱이 본문 위 설정 링크로 폴백한다.
    setActions: typeof ctx.setActions === "function" ? (actions) => ctx.setActions?.(actions) : undefined,
    setImmersive: typeof ctx.setImmersive === "function" ? (on) => ctx.setImmersive?.(on) : undefined,
    setCommands: typeof ctx.setCommands === "function" ? (commands) => ctx.setCommands?.(commands) : undefined,
    setPageWidth: typeof ctx.setPageWidth === "function" ? (width) => ctx.setPageWidth?.(width) : undefined,
    setBadges: typeof ctx.setBadges === "function" ? (badges) => ctx.setBadges?.(badges) : undefined,
    setLeaveGuard: typeof ctx.setLeaveGuard === "function" ? (guard) => ctx.setLeaveGuard?.(guard) : undefined,
  };
  setWitemsRuntime(runtime);
  // 셸은 한국어이고 이미지는 CHIRON_LANG=ko — 첫 그림은 지난번 서버 언어, 없으면 ko(브라우저 언어가 아니라). 그 뒤는 /v1/status 의 lang.
  setLang(guessLang("ko"));

  const style = document.createElement("style");
  style.textContent = css;
  const shadow = el.getRootNode();
  if (shadow instanceof ShadowRoot) {
    shadow.prepend(style);
  } else {
    el.prepend(style);
  }

  const surfaces = [el, ctx.portal];
  const applyTheme = (theme: string) => {
    for (const node of surfaces) {
      node.classList.add(ROOT_CLASS);
      node.setAttribute("data-theme", theme);
    }
  };
  applyTheme(ctx.theme);
  const offTheme = ctx.onThemeChange(applyTheme);

  const router = createMemoryRouter(appRoutes(<WitemsShell />), {
    initialEntries: [initialAppPath(window.location.hash, ctx.path, ctx.search)],
  });
  const offSync = syncRouterWithShell(router, ctx);

  const root = createRoot(el);
  root.render(
    <StrictMode>
      <AppProviders inShell portalRoot={ctx.portal}>
        <RouterProvider router={router} />
      </AppProviders>
    </StrictMode>,
  );

  return () => {
    runtime.setActions?.(null);
    runtime.setCommands?.(null);
    runtime.setPageWidth?.(null);
    runtime.setImmersive?.(false);
    runtime.setLeaveGuard?.(null);
    offTheme();
    offSync();
    root.unmount();
    router.dispose();
    style.remove();
    for (const node of surfaces) {
      node.classList.remove(ROOT_CLASS);
      node.removeAttribute("data-theme");
    }
    // 다시 시도 등으로 새 mount 가 먼저 runtime 을 바꿨으면 그대로 둔다
    if (witemsRuntime() === runtime) { setWitemsRuntime(null); }
  };
}
