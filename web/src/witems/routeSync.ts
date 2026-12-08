import type { createMemoryRouter } from "react-router-dom";
import type { AppContext } from "./contract";

type AppRouter = ReturnType<typeof createMemoryRouter>;

/**
 * 앱의 메모리 데이터 라우터와 셸 주소의 경로를 같게 둔다(셸이 주소의 주인 —).
 * - 앱 안 이동(router.subscribe) → ctx.navigate(경로, PUSH 만 push — 첫 화면 바로잡기·Navigate replace·뒤로(POP)는 replace).
 * - 셸 섹션 메뉴(nav.items)·뒤로/앞으로·셸 ← → ctx.onRouteChange → router.navigate(replace — 기록은 셸 몫, state.fromShell 로
 *   스크롤 기억이 그 주소의 마지막 위치를 되살린다 — app/scrollMemory).
 * - (setLeaveGuard 가 없는 옛 셸) 셸에서 온 이동을 앱이 막았고(useBlocker, 면담 이탈 가드) "머무르기"를 고르면: 셸은 이미 주소를 옮겼으므로
 *   셸 주소를 지금 화면 주소로 되돌린다(ctx.navigate(지금, replace)). 새 셸은 ctx.setLeaveGuard로 옮기기 전에 묻는다.
 * shellAt 은 셸 주소의 마지막 값(앱 기준 경로)이다. 같은 주소는 양쪽 모두 건너뛰어 서로 되울리지 않는다.
 * 앱 안 이동은 SETTLE_MS 동안 모아 한 번만 넘긴다(그 안에 push 가 하나라도 있으면 push): 1:1 탭(/meetings/next)처럼
 * push 바로 뒤에 리디렉트(replace)가 오면, 셸 라우터가 push 를 기록에 남기기 전에 replace 가 앞 항목(사람 탭)을 덮어쓴다 —
 * 그러면 뒤로가 단계 → 탭 → 구역 순서를 건너뛴다(v5 Witems 셸 실측).
 * mount 가 옛 해시 주소(`#/members/3`)로 연 경우 shellAt 은 "/" 라서 처음에 경로로 바꿔 적는다(replace).
 */
/** 앱 이동을 모으는 시간(ms) — push 뒤 바로 오는 리디렉트(replace)를 한 번의 셸 이동으로 합친다. */
export const SETTLE_MS = 120;

export function syncRouterWithShell(router: AppRouter, ctx: AppContext): () => void {
  const pathOf = ({ pathname, search }: { pathname: string; search: string }) => `${pathname}${search}`;
  let shellAt = `${ctx.path || "/"}${ctx.search}`;
  let seenKey = router.state.location.key;
  let held = false; // 막힌 이동(확인 창)이 있었다
  let pendingReplace: boolean | null = null; // 모으는 중인 앱 이동(null = 없음)
  let timer: ReturnType<typeof setTimeout> | undefined;

  const tellShell = (replace: boolean) => {
    const target = pathOf(router.state.location);
    if (target === shellAt) { return; }
    shellAt = target;
    ctx.navigate(target, { replace });
  };

  const flush = () => {
    timer = undefined;
    const replace = pendingReplace;
    pendingReplace = null;
    if (replace !== null) { tellShell(replace); }
  };
  const queue = (replace: boolean) => {
    pendingReplace = (pendingReplace ?? true) && replace;
    if (timer !== undefined) { clearTimeout(timer); }
    timer = setTimeout(flush, SETTLE_MS);
  };
  const cancel = () => {
    if (timer !== undefined) { clearTimeout(timer); }
    timer = undefined;
    pendingReplace = null;
  };

  const offShell = ctx.onRouteChange((path, search) => {
    cancel(); // 셸이 옮겼다 — 모으던 앱 이동은 버린다(셸이 주소의 주인)
    const target = `${path || "/"}${search}`;
    shellAt = target;
    if (target !== pathOf(router.state.location)) { void router.navigate(target, { replace: true, state: { fromShell: true } }); }
  });

  const offRouter = router.subscribe((state) => {
    if ([...state.blockers.values()].some((b) => b.state !== "unblocked")) { held = true; return; }
    if (state.navigation.state !== "idle") { return; }
    if (state.location.key !== seenKey) {
      seenKey = state.location.key;
      held = false;
      queue(state.historyAction !== "PUSH");
      return;
    }
    // 막혔던 이동을 머무르기로 되돌렸다 — 셸이 먼저 옮긴 주소면 지금 화면 주소로 되돌린다
    if (held) { held = false; cancel(); tellShell(true); }
  });

  tellShell(true);
  return () => { cancel(); offRouter(); offShell(); };
}
