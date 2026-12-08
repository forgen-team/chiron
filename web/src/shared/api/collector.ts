import { apiGet } from "./client";

/**
 * 맥 수집기 작업 상태(GET /v1/slack/collector): 수집기는 부를 때마다 어느 작업인지(1시간 수집 · 5분 확인)를,
 * 1시간 수집은 5분 확인 작업(launchd)이 설치돼 올라가 있는지(ok | missing)를 머리글로 알린다.
 * 연결 화면·[지금 가져오기]·[목록 읽기]가 '다시 설치해야 해요' 안내와 '아직 받지 않았어요'에 쓴다.
 */
export interface CollectorStatus {
  /** 수집기 연결 토큰이 있음 */
  collector: boolean;
  /** 수집기가 마지막으로 부른 때(어떤 작업이든) */
  lastSeenAt: string | null;
  /** 5분 확인 작업이 마지막으로 부른 때 */
  lastCheckAt: string | null;
  lastHourlyAt: string | null;
  /** 1시간 수집이 본 5분 확인 작업. null = 아직 모름(예전 수집기·맥이 아님) */
  checkAgent: "ok" | "missing" | null;
}

export const collectorKeys = {
  status: ["slack", "collector"] as const,
};

/** 5분 확인 작업 주기(5분) + 여유. 요청이 이보다 오래 받아지지 않으면 '5분 안'이라고 하지 않는다. */
export const CHECK_LATE_MS = 6 * 60_000;

/** 요청 시각(ISO)이 CHECK_LATE_MS 보다 오래됐는지. 시각을 모르면 false. */
export function requestLate(requestedAt: string | null | undefined, now: number = Date.now()): boolean {
  const at = requestedAt ? Date.parse(requestedAt) : Number.NaN;
  return Number.isFinite(at) && now - at > CHECK_LATE_MS;
}

/** 요청이 늦어지기까지 남은 ms(이미 늦었거나 시각을 모르면 null). 화면이 그때 다시 그리게. */
export function msUntilLate(requestedAt: string | null | undefined, now: number = Date.now()): number | null {
  const at = requestedAt ? Date.parse(requestedAt) : Number.NaN;
  if (!Number.isFinite(at)) { return null; }
  const left = at + CHECK_LATE_MS - now;
  return left >= 0 ? left + 50 : null;
}

/** 수집기가 마지막으로 확인한 때: 5분 확인이 있으면 그것, 없으면 아무 호출이나. */
export function lastCheck(s: CollectorStatus | undefined): string | null {
  return s?.lastCheckAt ?? s?.lastSeenAt ?? null;
}

const str = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);

export function parseCollectorStatus(raw: unknown): CollectorStatus {
  const o = typeof raw === "object" && raw !== null ? (raw as Record<string, unknown>) : {};
  return {
    collector: o.collector === true,
    lastSeenAt: str(o.lastSeenAt),
    lastCheckAt: str(o.lastCheckAt),
    lastHourlyAt: str(o.lastHourlyAt),
    checkAgent: o.checkAgent === "ok" || o.checkAgent === "missing" ? o.checkAgent : null,
  };
}

export async function getCollectorStatus(): Promise<CollectorStatus> {
  return parseCollectorStatus(await apiGet<unknown>("/slack/collector"));
}
