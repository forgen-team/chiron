/**
 * 경로별 화면 제목. 오늘(/)은 null — Witems 에서는 manifest 제목("chiron")을 그대로 쓴다.
 * 셸 데스크톱은 섹션 아래 화면이면 "섹션 › 제목"으로 그린다 — 제목에 섹션 이름을 넣지 않는다.
 * 대상 이름을 아직 모르면 섹션 이름.
 */
import { getLang, tIn, type Lang, type MessageKey, type Params } from "@/src/shared/i18n";

export interface TitleParts {
  memberName?: string | null;
  /** 연습 상황(연습 화면) */
  situation?: string | null;
  /** 면담 날짜 글자 "12/3(수)"(면담 화면) */
  meetingDay?: string | null;
  /** 조치 요약(조치 화면) */
  actionSummary?: string | null;
}

/** lang(기본 지금 언어)의 제목. 컴포넌트는 useScreenTitle 을 쓴다(언어가 바뀌면 다시 그린다). */
export function titleFor(pathname: string, parts: TitleParts = {}, lang: Lang = getLang()): string | null {
  const t = (key: MessageKey, params?: Params) => tIn(lang, key, params);
  const name = parts.memberName || null;
  if (/^\/members\/[^/]+\/practice\/[^/]+$/.test(pathname)) {
    return parts.situation ? t("app.title.practice_of", { situation: situationSummary(parts.situation) }) : t("app.title.practice");
  }
  if (/^\/members\/[^/]+\/meetings\/[^/]+$/.test(pathname)) {
    return [name ? t("app.title.meeting_of", { name }) : t("app.title.meeting"), parts.meetingDay].filter(Boolean).join(" ");
  }
  if (/^\/members\/[^/]+\/actions\/[^/]+$/.test(pathname)) {
    return parts.actionSummary ? t("app.title.action_of", { summary: situationSummary(parts.actionSummary) }) : t("app.title.action");
  }
  if (/^\/members\/[^/]+\/summary$/.test(pathname)) { return name ? t("app.title.summary_of", { name }) : t("app.title.summary"); }
  if (/^\/members\/[^/]+$/.test(pathname)) { return name || t("app.nav.members"); }
  if (pathname.startsWith("/members")) { return t("app.nav.members"); }
  if (pathname === "/review") { return t("app.review"); }
  if (pathname === "/accuracy") { return t("app.title.accuracy"); }
  if (pathname === "/reflect") { return t("app.title.reflect"); }
  if (pathname === "/oos") { return t("app.nav.oos"); }
  if (pathname === "/promises") { return t("app.nav.promises"); }
  if (pathname === "/work/feedback") { return t("app.title.feedback"); }
  if (pathname.startsWith("/work")) { return t("app.nav.work"); }
  if (pathname === "/settings/questions") { return t("app.title.questions"); }
  if (pathname === "/settings/criteria") { return t("app.title.criteria"); }
  if (pathname === "/settings/pseudonyms") { return t("app.title.pseudonyms"); }
  if (pathname === "/settings/slack") { return t("app.title.slack"); }
  if (pathname === "/settings/cx") { return t("app.title.cx"); }
  if (pathname === "/settings/calendar") { return t("app.title.calendar"); }
  if (pathname === "/settings/data") { return t("app.title.data"); }
  if (pathname.startsWith("/settings")) { return t("app.nav.settings"); }
  return null;
}

/** 제목에 넣을 상황 요약: 앞 24자 [제안값 — 셸 제목 한 줄]. */
export function situationSummary(situation: string): string {
  const s = situation.trim();
  return s.length > 24 ? `${s.slice(0, 24).trimEnd()}…` : s;
}
