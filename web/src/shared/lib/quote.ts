/**
 * 화면 문장 안의 인용·덧붙임 괄호 — 언어마다 관례가 다르다(oss-r6 Y3).
 * - 인용: 영어 “…”(곧은 따옴표 아닌 굽은 따옴표), 한국어 「…」(이 앱 한국어 화면·서버 문구가 쓰는 인용 표시).
 * - 앞 말에 붙는 괄호: 영어는 한 칸 띄워 " (…)", 한국어는 붙여 "(…)".
 * 근거 한 줄("10/30 1:1 (Observed behavior · Caution) “…”")처럼 코드가 직접 이어 붙이는 문장은 이 둘로 만든다.
 */
import { getLang, type Lang } from "@/src/shared/i18n";

/** 이미 인용 표시가 든 문장(곧은·굽은 큰따옴표, 「」『』). 아포스트로피(')·’ 는 인용으로 보지 않는다. */
const QUOTE_MARK = /["“”「」『』]/;

/**
 * "“text”" / "「text」". 문장 안에 이미 인용 표시가 있으면 바깥 인용을 겹치지 않고 그대로 둔다
 * (예: `Answered "This month I have some room"` 에 “…” 를 또 씌우지 않음, oss-r7 M6).
 */
export function quoted(text: string, lang: Lang = getLang()): string {
  if (QUOTE_MARK.test(text)) { return text; }
  return lang === "en" ? `“${text}”` : `「${text}」`;
}

/** 앞 말 뒤에 붙일 괄호: " (inner)" / "(inner)". */
export function paren(inner: string, lang: Lang = getLang()): string {
  return lang === "en" ? ` (${inner})` : `(${inner})`;
}
