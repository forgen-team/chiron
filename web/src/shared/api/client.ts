import { apiBase } from "@/src/shared/config/runtime";
import { t } from "@/src/shared/i18n/core";
import { serverText } from "@/src/shared/i18n/serverText";
import { markReachable, markUnreachable } from "./connection";

/**
 * /v1 API 호출. 단독판은 같은 출처의 /v1, Witems 앱 모드는 셸이 정한 api 접두사
 * 아래(/apps-api/chiron/v1) — shared/config/runtime 이 고른다. path 는 /v1 뒤 경로("/status").
 */

export class ApiError extends Error {
  /**
   * details: 오류 봉투 옆의 나머지 본문(예: 전송 보류의 findings).
   * key·params: 서버의 안정된 문구 키와 그 값(docs/API-ERRORS.md). 화면은 이것으로 웹 사전(errors.*·label.*)에서
   * 지금 언어의 문구를 만들고(errorMessage), 사전에 없는 키일 때만 서버 message 를 쓴다.
   */
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details?: Record<string, unknown>,
    readonly key?: string,
    readonly params?: Record<string, string>,
  ) {
    super(message);
  }
}

/**
 * 서버에 닿지 못했다(서버 꺼짐·재시작·네트워크). 서버가 오류로 답한 ApiError(500 등)와 다르다 —
 * 화면은 "서버에 연결할 수 없어요"를 보이고, 전역 배너(ConnectionBanner)가 함께 뜬다.
 */
export class ServerUnreachableError extends Error {
  constructor(options?: { cause?: unknown }) {
    super("chiron server unreachable", options);
    this.name = "ServerUnreachableError";
  }
}

/** 게이트웨이(Witems 셸·개발 프록시)가 chiron 대신 답한 "뒤 서버에 못 닿음" — chiron 오류 봉투가 없는 502·504. */
function isGatewayMiss(error: ApiError): boolean {
  return (error.status === 502 || error.status === 504) && error.code === "HTTP_" + error.status && error.key === undefined;
}

interface ErrorEnvelope {
  error?: { code?: string; key?: string; message?: string; params?: Record<string, string> };
}

async function toApiError(res: Response): Promise<ApiError> {
  let code = "HTTP_" + res.status;
  let message = res.statusText;
  let details: Record<string, unknown> | undefined;
  let key: string | undefined;
  let params: Record<string, string> | undefined;
  try {
    const { error, ...rest } = (await res.json()) as ErrorEnvelope & Record<string, unknown>;
    code = error?.code ?? code;
    message = error?.message ?? message;
    key = error?.key;
    params = error?.params;
    details = rest;
  } catch {
    // 본문이 JSON 이 아니면(예: 403 forbidden host) 상태 코드만으로 알린다.
  }
  return new ApiError(res.status, code, message, details, key, params);
}

async function request<T>(method: string, path: string, body?: unknown, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (body !== undefined) { headers["Content-Type"] = "application/json"; }
  let res: Response;
  try {
    res = await fetch(`${apiBase()}${path}`, {
      credentials: "same-origin",
      ...init,
      method,
      headers: { ...headers, ...init?.headers },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch (error) {
    // 호출한 쪽이 끊은 요청(화면 이동 등)은 연결 문제가 아니다.
    if (init?.signal?.aborted || (error instanceof DOMException && error.name === "AbortError")) { throw error; }
    markUnreachable();
    throw new ServerUnreachableError({ cause: error });
  }
  if (!res.ok) {
    const error = await toApiError(res);
    if (isGatewayMiss(error)) {
      markUnreachable();
      throw new ServerUnreachableError({ cause: error });
    }
    markReachable();
    throw error;
  }
  markReachable();
  if (res.status === 204) { return undefined as T; }
  return (await res.json()) as T;
}

export function apiGet<T>(path: string, init?: RequestInit): Promise<T> {
  return request<T>("GET", path, undefined, init);
}

export function apiPost<T>(path: string, body: unknown): Promise<T> {
  return request<T>("POST", path, body);
}

export function apiPatch<T>(path: string, body: unknown): Promise<T> {
  return request<T>("PATCH", path, body);
}

export function apiPut<T>(path: string, body: unknown): Promise<T> {
  return request<T>("PUT", path, body);
}

export function apiDelete<T = void>(path: string, init?: RequestInit): Promise<T> {
  return request<T>("DELETE", path, undefined, init);
}

/** 화면에 보일 오류 문구: 서버에 못 닿음 → 원인 문구, 서버 키(key·params)의 웹 사전 문구 → 서버 message → 일반 문구. */
export function errorMessage(error: unknown): string {
  if (error instanceof ServerUnreachableError) { return t("common.server_unreachable"); }
  if (error instanceof ApiError) {
    const text = serverText(error.key, error.params);
    if (text) { return text; }
    if (error.message) { return error.message; }
  }
  return t("common.request_failed");
}

export interface AIStatus {
  claude: { ready: boolean; installed: boolean; version?: string; code?: string };
  message?: string;
  /** message·steps 의 서버 문구 키 — 화면은 statusMessage·statusSteps 로 웹 사전 문구를 보인다. */
  messageKey?: string;
  steps?: string[];
  stepKeys?: string[];
  /** 서버 언어(CHIRON_LANG·로캘) — 화면이 따른다(LangProvider). 옛 서버에는 없다. */
  lang?: string;
  appVersion: string;
  dataDir: string;
  /** chiron --demo 로 뜬 예시 팀(없으면 실제 데이터). */
  demo?: boolean;
  /** 이 서버가 받은 이 컴퓨터 주소(http://127.0.0.1:<포트>) — 수집기 설치 안내가 쓴다. 옛 서버·Witems 에는 없다. */
  localUrl?: string;
}

export function getStatus(): Promise<AIStatus> {
  return apiGet<AIStatus>("/status");
}

/** 지금 다시 확인한 상태(서버가 Claude 로그인·버전의 30초 기억을 버리고 다시 묻는다) — 배너의 [연결 확인](r7 N7). */
export function recheckStatus(): Promise<AIStatus> {
  return apiGet<AIStatus>("/status?recheck=1");
}

/** Claude 상태 한 줄: messageKey 의 사전 문구, 없으면 서버 message. */
export function statusMessage(status: AIStatus): string | undefined {
  return serverText(status.messageKey) ?? status.message;
}

/** 연결 조치 목록: stepKeys 의 사전 문구(모르는 키는 같은 자리의 서버 문구), 키가 없으면 서버 steps. */
export function statusSteps(status: AIStatus): string[] {
  if (!status.stepKeys?.length) { return status.steps ?? []; }
  return status.stepKeys.map((key, i) => serverText(key) ?? status.steps?.[i] ?? key);
}
