import { useEffect, useLayoutEffect, useRef } from "react";
import { useLocation, useNavigationType } from "react-router-dom";

/**
 * 주소마다 마지막 스크롤 위치를 기억하고, 돌아올 때 되살린다(v5: 뒤로가기는 단계 → 탭 → 구역, 구역은 보던 자리 그대로).
 * - 앱 안에서 새로 간 곳(PUSH)은 맨 위.
 * - 브라우저 뒤로·앞으로(POP), 셸이 넘긴 이동(Witems — 셸이 기록의 주인이라 앱에는 replace 로 들어온다, state.fromShell),
 *   '← 구역' 링크(state.restoreScroll)는 그 주소의 마지막 위치.
 * - 그 밖의 replace(필터·패널 닫기)는 그대로 둔다.
 * 위치는 sessionStorage 에 두어 새로 고침 뒤에도 남는다. 내용이 늦게 그려지면(불러오는 중) 닿을 때까지 몇 프레임 다시 맞춘다.
 */

const STORE_KEY = "chiron.scroll";
const RESTORE_FRAMES = 90;

export interface ScrollState {
  fromShell?: boolean;
  restoreScroll?: boolean;
}

type Positions = Record<string, number>;

function load(): Positions {
  try { return JSON.parse(window.sessionStorage.getItem(STORE_KEY) ?? "{}") as Positions; } catch { return {}; }
}

function save(positions: Positions): void {
  try { window.sessionStorage.setItem(STORE_KEY, JSON.stringify(positions)); } catch { /* 저장 못 하면 이번 탭 동안만 기억한다 */ }
}

/** 스크롤 상자: 단독판은 창(null), Witems 는 셸 본문의 스크롤 상자. */
export interface Scroller {
  top(): number;
  to(y: number): void;
  max(): number;
  target: EventTarget;
}

export function windowScroller(): Scroller {
  return {
    top: () => window.scrollY,
    to: (y) => window.scrollTo(0, y),
    max: () => document.documentElement.scrollHeight - window.innerHeight,
    target: window,
  };
}

/** el 에서 위로 올라가며 처음 만나는 세로 스크롤 상자. 없으면 창. */
export function scrollerOf(el: Element | null): Scroller {
  for (let node = el?.parentElement ?? null; node; node = node.parentElement) {
    const overflowY = getComputedStyle(node).overflowY;
    if ((overflowY === "auto" || overflowY === "scroll") && node.scrollHeight > node.clientHeight) {
      const box = node;
      return { top: () => box.scrollTop, to: (y) => { box.scrollTop = y; }, max: () => box.scrollHeight - box.clientHeight, target: box };
    }
  }
  return windowScroller();
}

/** 이 이동에서 할 일: 되살리기 · 맨 위 · 그대로. */
export function scrollAction(type: "POP" | "PUSH" | "REPLACE", state: unknown): "restore" | "top" | "keep" {
  const s = (state ?? {}) as ScrollState;
  if (type === "POP" || s.fromShell || s.restoreScroll) { return "restore"; }
  return type === "PUSH" ? "top" : "keep";
}

/** manageHistory: 단독판이면 true — 브라우저의 자동 스크롤 복원을 끈다(Witems 는 셸의 기록이라 건드리지 않는다). */
export function useScrollMemory(getScroller: () => Scroller, manageHistory = false): void {
  const location = useLocation();
  const type = useNavigationType();
  const key = `${location.pathname}${location.search}`;
  const keyRef = useRef(key);
  const positions = useRef<Positions | null>(null);
  const getRef = useRef(getScroller);
  getRef.current = getScroller;

  const memory = () => (positions.current ??= load());

  useEffect(() => {
    if (!manageHistory || !("scrollRestoration" in window.history)) { return; }
    const before = window.history.scrollRestoration;
    window.history.scrollRestoration = "manual";
    return () => { window.history.scrollRestoration = before; };
  }, [manageHistory]);

  // 스크롤할 때마다 지금 주소의 위치를 적는다(어느 주소인지는 keyRef — 이동 직후 맞춘다).
  useEffect(() => {
    let target: EventTarget | null = null;
    let timer = 0;
    const onScroll = () => {
      memory()[keyRef.current] = Math.round(getRef.current().top());
      window.clearTimeout(timer);
      timer = window.setTimeout(() => save(memory()), 150);
    };
    const attach = () => {
      const next = getRef.current().target;
      if (next === target) { return; }
      target?.removeEventListener("scroll", onScroll);
      target = next;
      target.addEventListener("scroll", onScroll, { passive: true });
    };
    attach();
    const recheck = window.setInterval(attach, 1000); // Witems 셸 본문이 늦게 스크롤 상자가 되는 경우
    return () => { window.clearInterval(recheck); window.clearTimeout(timer); target?.removeEventListener("scroll", onScroll); save(memory()); };
  }, []);

  useLayoutEffect(() => {
    if (keyRef.current === key) { return; }
    keyRef.current = key;
    const scroller = getRef.current();
    const action = scrollAction(type, location.state);
    if (action === "top") { scroller.to(0); return; }
    if (action === "keep") { return; }
    const want = memory()[key] ?? 0;
    scroller.to(want);
    if (scroller.max() >= want) { return; }
    // 내용이 아직 짧다(불러오는 중) — 닿을 때까지 몇 프레임 다시 맞추고, 사람이 먼저 움직이면 그만둔다.
    let frame = 0;
    let raf = 0;
    const events = ["wheel", "touchstart", "keydown"] as const;
    const stop = () => { window.cancelAnimationFrame(raf); events.forEach((e) => window.removeEventListener(e, stop)); };
    const tick = () => {
      scroller.to(want);
      if (scroller.max() >= want || ++frame >= RESTORE_FRAMES) { stop(); return; }
      raf = window.requestAnimationFrame(tick);
    };
    events.forEach((e) => window.addEventListener(e, stop, { passive: true }));
    raf = window.requestAnimationFrame(tick);
    return stop;
  }, [key, type, location.state]);
}
