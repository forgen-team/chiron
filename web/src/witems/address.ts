/**
 * chiron 의 Witems 주소: 화면은 셸 주소의 경로에 있다(`/apps/chiron/members/3?x=1`).
 * 앱 안 주소는 basePath 기준 경로 그대로다(ctx.path·ctx.navigate 와 같은 값). 이 파일은 그 변환만 하는 순수 함수다.
 */

/**
 * D8 이전 해시 주소 "#/members/3?x=1" → "/members/3?x=1" (옛 북마크 보호, 한 릴리스).
 * 옛 오늘 주소 "/today" 는 WitemsShell 이 첫 화면 "/" 로 옮긴다. 해시가 "#/" 로 시작하지 않으면 null.
 */
export function legacyHashPath(hash: string): string | null {
  return hash.startsWith("#/") ? hash.slice(1) : null;
}

/** mount 때 열 화면: 옛 해시 주소가 있으면 그것을 경로로, 없으면 셸 경로(ctx.path + ctx.search). */
export function initialAppPath(hash: string, path: string, search: string): string {
  return legacyHashPath(hash) ?? `${path || "/"}${search}`;
}
