/**
 * Class mount() puts on the app root and the portal (Shadow DOM has no :root/html/body to match).
 * vite.witems.config.ts 가 @forgen-team/postcss-shadow-scope 의 root 로 넘긴다.
 */
export const ROOT_SELECTOR = ".chiron-root";
