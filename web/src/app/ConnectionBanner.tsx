import { useCallback, useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { getStatus } from "@/src/shared/api/client";
import { useConnection } from "@/src/shared/api/connection";
import { useT } from "@/src/shared/i18n";
import { kstDate, kstDateTime, kstTime } from "@/src/shared/lib/format";
import { Button, InlineMessage, useToastAvoid } from "@forgen-team/ui";

/** 끊긴 동안 서버가 돌아왔는지 다시 보는 간격. */
export const RECONNECT_POLL_MS = 5_000;
/** 연결된 동안 화면이 보이면 서버가 아직 있는지 보는 간격 — 캐시만 보는 화면도 끊김을 알 수 있게. */
export const HEARTBEAT_MS = 30_000;
/**
 * 복구 때 모두 다시 읽은 뒤 이만큼은 다시 모두 읽지 않는다(쿼리 staleTime 과 같은 30초).
 * 일부 경로만 못 닿는 부분 장애(프록시만 살아 있음)에서는 다시 읽기의 502 가 끊김을, 다른 경로의 200 이 복구를 다시 불러
 * "복구 → 모두 다시 읽기 → 끊김 → 복구"가 끝없이 되풀이됐다.
 */
export const RECOVERY_REFETCH_COOLDOWN_MS = 30_000;

/** "14:32"(오늘) 또는 "12월 3일 14:32"(다른 날) — 한국 시간. */
function lastOkLabel(at: number, now: Date = new Date()): string {
  const date = new Date(at);
  return kstDate(date, now) === kstDate(now, now) ? kstTime(date) : kstDateTime(date, now);
}

/**
 * chiron 서버에 닿지 못할 때만 보이는 전역 한 줄 — 원인(서버 꺼짐·재시작) + 보이는 내용이 언제 것인지 + 다시 시도.
 * 화면 아래에 떠 있어(fixed) 들어오고 나갈 때 본문을 밀지 않는다. 대신 맨 아래 내용이 가려지지 않게 같은 높이의 빈 자리를 본문 끝에 둔다.
 * 캐시만 보는 화면은 요청을 보내지 않아 끊김을 모르므로, 연결된 동안에도 화면이 보이면 HEARTBEAT_MS 마다·탭으로 돌아올 때 서버를 본다.
 * 끊긴 동안 RECONNECT_POLL_MS 마다 서버를 다시 보고, 닿으면 사라지면서 화면의 데이터를 모두 다시 읽는다(RECOVERY_REFETCH_COOLDOWN_MS 에 한 번까지).
 * 서버가 오류로 답한 경우(500 등)는 닿은 것이라 뜨지 않는다 — 그건 그 화면의 오류 문구가 말한다.
 */
export function ConnectionBanner() {
  const { offline, lastOkAt } = useConnection();
  const queryClient = useQueryClient();
  const t = useT();
  const [checking, setChecking] = useState(false);
  const [bar, setBar] = useState<HTMLDivElement | null>(null);
  const wasOffline = useRef(false);
  const lastRecoveryRefetchAt = useRef<number | null>(null);
  useToastAvoid(offline ? bar : null, "bottom");

  const check = useCallback(async () => {
    setChecking(true);
    try {
      await getStatus(); // 닿으면 client 가 연결 상태를 되돌린다.
    } catch {
      // 아직 끊김 — 배너가 그대로 알린다.
    } finally {
      setChecking(false);
    }
  }, []);

  useEffect(() => {
    if (!offline) { return; }
    const timer = window.setInterval(() => { void check(); }, RECONNECT_POLL_MS);
    return () => { window.clearInterval(timer); };
  }, [offline, check]);

  useEffect(() => {
    if (offline) { return; }
    const ping = () => { if (document.visibilityState === "visible") { void getStatus().catch(() => undefined); } };
    const timer = window.setInterval(ping, HEARTBEAT_MS);
    document.addEventListener("visibilitychange", ping);
    return () => { window.clearInterval(timer); document.removeEventListener("visibilitychange", ping); };
  }, [offline]);

  useEffect(() => {
    if (offline) { wasOffline.current = true; return; }
    if (wasOffline.current) {
      wasOffline.current = false;
      const now = Date.now();
      if (lastRecoveryRefetchAt.current !== null && now - lastRecoveryRefetchAt.current < RECOVERY_REFETCH_COOLDOWN_MS) { return; }
      lastRecoveryRefetchAt.current = now;
      void queryClient.invalidateQueries();
    }
  }, [offline, queryClient]);

  if (!offline) { return null; }
  const stale = lastOkAt === null ? t("app.offline.stale_none") : t("app.offline.stale", { time: lastOkLabel(lastOkAt) });
  return (
    <>
      <div aria-hidden="true" className="h-16" data-connection-spacer="" />
      <div ref={setBar} role="region" aria-label={t("app.offline.label")}
        className="pointer-events-none fixed inset-x-0 bottom-4 flex justify-center px-4" style={{ zIndex: "var(--z-nav)" }}>
        <div className="pointer-events-auto flex max-w-3xl flex-wrap items-center gap-x-3 gap-y-1 border border-line bg-canvas-elevated px-4 py-2">
          <InlineMessage tone="warning">
            <span>{t("common.server_unreachable")}</span>{" "}
            <span className="text-fg-secondary">{stale}</span>
          </InlineMessage>
          <Button variant="ghost" size="sm" onClick={() => { void check(); }} disabled={checking}>
            {checking ? t("app.offline.checking") : t("app.offline.retry")}
          </Button>
        </div>
      </div>
    </>
  );
}
