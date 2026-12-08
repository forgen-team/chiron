import { useSyncExternalStore } from "react";

/**
 * chiron 서버에 닿는지(연결 상태). client.ts 의 요청마다 기록한다:
 * - 응답이 왔으면(200 이든 500 이든) 닿은 것 — 서버 오류는 끊김이 아니다.
 * - fetch 자체가 실패했거나(서버 꺼짐·재시작) 중간 게이트웨이가 chiron 대신 502·504 로 답하면 끊긴 것.
 * 전역 배너(ConnectionBanner)가 이것을 읽어 "서버에 연결할 수 없음 + 마지막으로 받은 시각"을 보인다.
 */
export interface ConnectionState {
  /** 마지막 요청이 서버에 닿지 못했다. */
  offline: boolean;
  /** 마지막으로 서버에서 응답을 받은 시각(ms). 이 페이지에서 아직 한 번도 못 받았으면 null. */
  lastOkAt: number | null;
}

let lastOkAt: number | null = null;
let snapshot: ConnectionState = { offline: false, lastOkAt: null };
const listeners = new Set<() => void>();

function publish(next: ConnectionState): void {
  snapshot = next;
  listeners.forEach((listener) => listener());
}

/** 서버가 응답했다(상태 코드와 무관). 끊겨 있었으면 복구를 알린다. */
export function markReachable(now: number = Date.now()): void {
  lastOkAt = now;
  if (snapshot.offline || snapshot.lastOkAt === null) { publish({ offline: false, lastOkAt }); }
}

/** 서버에 닿지 못했다. 마지막으로 받은 시각은 끊기기 전 값으로 고정된다. */
export function markUnreachable(): void {
  if (!snapshot.offline) { publish({ offline: true, lastOkAt }); }
}

export function connectionState(): ConnectionState {
  return snapshot;
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

export function useConnection(): ConnectionState {
  return useSyncExternalStore(subscribe, connectionState, connectionState);
}

/** 테스트 사이 초기화. */
export function resetConnection(): void {
  lastOkAt = null;
  publish({ offline: false, lastOkAt: null });
}
