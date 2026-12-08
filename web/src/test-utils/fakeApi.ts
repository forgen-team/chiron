import { vi } from "vitest";

export const READY_STATUS = { claude: { ready: true, installed: true }, appVersion: "t", dataDir: "/d" };

type Handler = (body: unknown) => unknown;

/** 상태 코드를 정해 답할 때(예: 409 전송 보류). */
export class Reply {
  constructor(readonly status: number, readonly body: unknown) {}
}

function json(status: number, body: unknown): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

/**
 * fetch 흉내: "GET /members" 처럼 메서드 + /v1 뒤 경로로 답을 고른다(단독판 /v1, Witems /apps-api/chiron/v1 모두).
 * 답이 undefined 면 204, 없는 경로는 오류 봉투 404. /status 는 기본으로 준비됨.
 */
export function stubApi(routes: Record<string, Handler> = {}) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const path = url.slice(url.indexOf("/v1") + 3);
    const key = `${init?.method ?? "GET"} ${path}`;
    const handler = routes[key] ?? (key === "GET /status" ? () => READY_STATUS : undefined);
    if (!handler) { return json(404, { error: { code: "NOT_FOUND", message: `없는 경로: ${key}`, requestId: "t" } }); }
    const body = typeof init?.body === "string" ? JSON.parse(init.body) as unknown : undefined;
    const result = handler(body);
    if (result instanceof Reply) { return json(result.status, result.body); }
    return result === undefined ? json(204, null) : json(init?.method === "POST" ? 201 : 200, result);
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}
