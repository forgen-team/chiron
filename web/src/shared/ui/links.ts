/**
 * 이동 링크 글자 클래스. 링크 부품(RouterLink·Link·a)은 그대로 두고 className 에만 쓴다.
 * - inlineLink: 문장 안 링크("…은 공휴일 설정에서 바꿔요").
 * - touchLink: 한 줄을 차지하는 링크·행 끝 링크 — 44px 터치. 세로 묶음(flex-col) 안에서 폭을 글자만큼 두려면 cn(touchLink, "w-fit").
 */
export const inlineLink = "text-accent-text hover:underline";
export const touchLink = "inline-flex min-h-touch items-center text-sm text-accent-text hover:underline";
