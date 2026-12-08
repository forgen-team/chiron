import { hasKey, t, type Params } from "./core";
import type { MessageKey } from "./dict";

/**
 * 서버 문구 키(docs/API-ERRORS.md, Go internal/i18n) → 웹 사전 키.
 * 필드 이름(label.*)과 /v1/status 문구(status.*)는 같은 키, 나머지 API 오류 키는 앞에 "errors." 를 붙인다.
 * 세 사전(dict/errors.ts·label.ts·status.ts)은 Go 카탈로그에서 만든다(go test ./internal/i18n 이 어긋남을 막는다).
 */
export function webKeyOf(serverKey: string): string {
  return serverKey.startsWith("label.") || serverKey.startsWith("status.") ? serverKey : `errors.${serverKey}`;
}

/** 이 이름의 param 은 값이 또 하나의 서버 키다: field = 필드 이름(label.*), rule = 다른 문구 키. */
const KEY_PARAMS = new Set(["field", "rule"]);

/**
 * 서버 키와 params 로 지금 언어의 문구를 만든다. 사전에 없는 키(새 서버·옛 화면)면 null — 부른 쪽이 서버 message 를 쓴다.
 * 필드 이름의 params(예: label.task_n_title 의 n)는 같은 params 에 함께 온다.
 */
export function serverText(serverKey: string | undefined, params?: Record<string, string>): string | null {
  if (!serverKey) { return null; }
  const key = webKeyOf(serverKey);
  if (!hasKey(key)) { return null; }
  const plain: Record<string, string> = Object.fromEntries(Object.entries(params ?? {}).filter(([name]) => !KEY_PARAMS.has(name)));
  const filled: Params = { ...params };
  for (const name of KEY_PARAMS) {
    const value = params?.[name];
    if (value) { filled[name] = serverText(value, plain) ?? value; }
  }
  return t(key as MessageKey, filled);
}
