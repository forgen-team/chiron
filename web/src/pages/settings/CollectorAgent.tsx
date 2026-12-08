import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { collectorKeys, getCollectorStatus, lastCheck, msUntilLate, type CollectorStatus } from "@/src/shared/api/collector";
import { t, useT } from "@/src/shared/i18n";
import { kstDateTime } from "@/src/shared/lib/format";

/** 설치 명령(README 와 같은 것) */
export const INSTALL_AGENT_COMMAND = "chiron collect slack --install-agent";

/** 맥 수집기 작업 상태. 못 읽으면(옛 서버·슬랙 흐름 없음) undefined — 안내를 띄우지 않는다. */
export function useCollectorStatus(): CollectorStatus | undefined {
  return useQuery({ queryKey: collectorKeys.status, queryFn: getCollectorStatus, retry: false, staleTime: 30_000 }).data;
}

/** 요청이 늦어지는 순간(요청 + 6분) 한 번 다시 그린다 — 받은 데이터가 그대로여도 '5분 안'을 바꾸게. */
export function useLateTick(requestedAt: string | null | undefined, waiting: boolean): void {
  const [, setTick] = useState(0);
  useEffect(() => {
    if (!waiting) { return; }
    const left = msUntilLate(requestedAt);
    if (left === null) { return; }
    const id = setTimeout(() => setTick((n) => n + 1), left);
    return () => clearTimeout(id);
  }, [requestedAt, waiting]);
}

/** '수집기가 아직 받지 않았어요 — 맥 수집기 작업 확인' + 마지막 확인 시각(있으면). 지금 언어. */
export function lateText(s: CollectorStatus | undefined): string {
  const at = lastCheck(s);
  const late = t("settings.collector.late");
  return at ? `${late} · ${t("settings.collector.last_check", { time: kstDateTime(at) })}` : late;
}

/** 1시간 수집이 5분 확인 작업이 없다고 알렸으면: '맥 수집기 작업을 다시 설치해야 해요 — chiron collect slack --install-agent'. */
export function CollectorAgentNotice() {
  const tr = useT();
  const s = useCollectorStatus();
  if (s?.checkAgent !== "missing") { return null; }
  return (
    <p role="alert" className="text-sm text-danger">
      {tr("settings.collector.reinstall")} — <code className="select-all font-mono">{INSTALL_AGENT_COMMAND}</code>
    </p>
  );
}
