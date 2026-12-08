/**
 * 구역 4개(v5 이동 구조) — Witems manifest(nav.items)와 같은 순서·이름(Go 는 screen.nav.*, 웹은 app.nav.*).
 * 팀원은 구역이 아니라 구역 안에서 여는 2단 페이지다(왼쪽 팀 목록 TeamRail 에서 바로 간다).
 * label 은 사전 키 — 그릴 때 t(label).
 */
export const NAV_ITEMS = [
  { label: "app.nav.today", to: "/", end: true },
  { label: "app.nav.oos", to: "/oos", end: false },
  { label: "app.nav.promises", to: "/promises", end: false },
  { label: "app.nav.settings", to: "/settings", end: false },
] as const;
