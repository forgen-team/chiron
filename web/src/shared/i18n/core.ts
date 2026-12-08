import { dictionaries, type MessageKey } from "./dict";
import type { Entry } from "./define";

/**
 * 화면 언어와 사전 찾기(외부 라이브러리 없음). 언어는 서버가 정한다(/v1/status 의 lang = CHIRON_LANG·로캘).
 * 첫 그림은 단독판이면 서버가 index.html 에 심은 <html data-server-lang> 를 쓴다(새 출처의 첫 방문도 서버 언어, oss-r7 M3).
 * 그 표시가 없을 때(Witems 셸·vite 개발 서버)만 지난번 값(localStorage) 또는 브라우저 언어로 추정한다(LangProvider 가 맞춘다).
 * React 컴포넌트는 useT() 를 쓰고(언어가 바뀌면 다시 그린다), 컴포넌트 밖 도우미만 t() 를 쓴다.
 */
export type Lang = "en" | "ko";

export type Params = Record<string, string | number>;

const STORE_KEY = "chiron.lang";

export function toLang(value: string | null | undefined): Lang | null {
  if (!value) { return null; }
  return value.trim().toLowerCase().startsWith("ko") ? "ko" : "en";
}

function stored(): Lang | null {
  try {
    const v = window.localStorage.getItem(STORE_KEY);
    return v === "en" || v === "ko" ? v : null;
  } catch {
    return null; // 저장소를 못 쓰는 창 — 추정만 한다
  }
}

/** 서버가 페이지에 심은 언어(webui.withLang: <html data-server-lang="ko">). 없으면 null. */
function served(): Lang | null {
  if (typeof document === "undefined") { return null; }
  const v = document.documentElement.getAttribute("data-server-lang");
  return v === "en" || v === "ko" ? v : null;
}

/** 첫 그림의 언어: 서버가 심은 언어 → 지난번 서버 언어 → fallback → 브라우저 언어. */
export function guessLang(fallback?: Lang): Lang {
  return served() ?? stored() ?? fallback ?? toLang(typeof navigator === "undefined" ? null : navigator.language) ?? "en";
}

let current: Lang = guessLang();
const listeners = new Set<() => void>();

export function getLang(): Lang {
  return current;
}

/** 언어를 바꾼다(같으면 아무 일 없음). 다음 첫 그림을 위해 기억해 둔다. */
export function setLang(lang: Lang): void {
  try {
    window.localStorage.setItem(STORE_KEY, lang);
  } catch {
    // 기억 못 하면 다음에도 추정부터 한다
  }
  if (lang === current) { return; }
  current = lang;
  for (const fn of listeners) { fn(); }
}

export function subscribeLang(fn: () => void): () => void {
  listeners.add(fn);
  return () => { listeners.delete(fn); };
}

function pick(entry: Entry, params?: Params): string {
  if (typeof entry === "string") { return entry; }
  return Number(params?.count) === 1 ? entry.one : entry.other;
}

/** {name} 를 params 값으로 채운다. 값이 없는 자리는 그대로 둔다. */
export function fill(text: string, params?: Params): string {
  if (!params) { return text; }
  return text.replace(/\{(\w+)\}/g, (whole, name: string) => (params[name] === undefined ? whole : String(params[name])));
}

/** 사전에 있는 키인가(서버가 준 키처럼 타입으로 모르는 키를 볼 때). */
export function hasKey(key: string): key is MessageKey {
  return Object.prototype.hasOwnProperty.call(dictionaries.en, key);
}

/** lang 의 문구. ko 에 없으면 en, 둘 다 없으면 키 그대로. */
export function tIn(lang: Lang, key: MessageKey, params?: Params): string {
  const entry = (dictionaries[lang] as Record<string, Entry>)[key] ?? (dictionaries.en as Record<string, Entry>)[key];
  return entry === undefined ? key : fill(pick(entry, params), params);
}

/** 지금 언어의 문구. */
export function t(key: MessageKey, params?: Params): string {
  return tIn(current, key, params);
}
