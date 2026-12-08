import { afterEach, describe, expect, it, vi } from "vitest";
import { createMemoryRouter } from "react-router-dom";
import type { AppContext } from "../contract";
import { SETTLE_MS, syncRouterWithShell } from "../routeSync";

// Witems 전용. 셸이 주소의 주인 — 앱 이동은 모았다가 한 번만 넘긴다.
function setup() {
  const router = createMemoryRouter([{ path: "*", element: null }], { initialEntries: ["/members/1"] });
  let fromShell: ((path: string, search: string) => void) | null = null;
  const navigate = vi.fn();
  const ctx = { path: "/members/1", search: "", navigate, onRouteChange: (cb: (p: string, s: string) => void) => { fromShell = cb; return () => {}; } } as unknown as AppContext;
  const off = syncRouterWithShell(router, ctx);
  return { router, navigate, off, shell: (p: string) => fromShell!(p, "") };
}

describe("routeSync — 앱 이동을 셸에 넘기기", () => {
  afterEach(() => { vi.useRealTimers(); });

  it("a push followed at once by a redirect (replace) reaches the shell as one push of the final address", async () => {
    vi.useFakeTimers();
    const { router, navigate, off } = setup();
    await router.navigate("/members/1/meetings/next");
    await router.navigate("/members/1/meetings/m1?step=prep", { replace: true });
    expect(navigate).not.toHaveBeenCalled();
    vi.advanceTimersByTime(SETTLE_MS);
    expect(navigate.mock.calls).toEqual([["/members/1/meetings/m1?step=prep", { replace: false }]]);
    off();
  });

  it("a lone replace stays a replace; a shell move drops what was being gathered", async () => {
    vi.useFakeTimers();
    const { router, navigate, off, shell } = setup();
    await router.navigate("/members/1?tab=activity", { replace: true });
    vi.advanceTimersByTime(SETTLE_MS);
    expect(navigate).toHaveBeenLastCalledWith("/members/1?tab=activity", { replace: true });
    await router.navigate("/members/1?tab=talk");
    shell("/oos");
    vi.advanceTimersByTime(SETTLE_MS);
    expect(navigate).toHaveBeenCalledTimes(1);
    expect(router.state.location.pathname).toBe("/oos");
    off();
  });
});
