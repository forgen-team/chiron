import { useEffect, useRef } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { requestLate, type CollectorStatus } from "@/src/shared/api/collector";
import { getSlackFetch, requestSlackFetch, slackErrorText, slackKeys, type SlackFetchView } from "@/src/shared/api/slack";
import { t, useT } from "@/src/shared/i18n";
import { kstDateTime } from "@/src/shared/lib/format";
import { Button } from "@forgen-team/ui";
import { SaveError } from "@/src/shared/ui/SaveError";
import { CollectorAgentNotice, lateText, useCollectorStatus, useLateTick } from "./CollectorAgent";

/** 진행 중이면 이 간격으로 상태를 다시 묻는다(서버만 — 슬랙은 수집기만 읽음). */
export const FETCH_POLL_MS = 3000;

const ACTIVE = new Set<SlackFetchView["state"]>(["requested", "running"]);

/** 요청이 5분 확인 주기 + 여유(6분)를 넘도록 받아지지 않았는지. */
export function fetchLate(v: SlackFetchView, now: number = Date.now()): boolean {
  return v.state === "requested" && v.collector && (v.collectorSilent || requestLate(v.requestedAt, now));
}

/**
 * 상태 한 줄(상태마다 문장 하나). idle 은 null. 지금 언어 — 그리는 SlackFetchNow 가 useT 로 다시 그린다.
 * 요청이 6분 넘게 받아지지 않으면 '기다려요' 대신 '아직 받지 않았어요 — 맥 수집기 작업 확인'(+ 마지막 확인 시각).
 */
export function fetchStatusText(v: SlackFetchView, collector?: CollectorStatus, now: number = Date.now()): string | null {
  switch (v.state) {
    case "requested":
      if (!v.collector) { return t("settings.fetch.no_collector"); }
      if (!fetchLate(v, now)) { return t("settings.fetch.requested"); }
      return v.collectorSilent ? `${t("settings.fetch.silent")} · ${lateText(collector)}` : lateText(collector);
    case "running":
      return t("settings.fetch.running");
    case "done":
      return t("settings.fetch.done", { time: v.finishedAt ? kstDateTime(v.finishedAt) : "", messages: v.messages, people: v.people });
    case "failed":
      return t("settings.fetch.failed", { reason: slackErrorText(v.error ?? null) ?? "" });
    default:
      return null;
  }
}

/**
 * '지금 가져오기': 버튼 + 진행 상태(요청함 / 가져오는 중 / 끝남 / 실패).
 * 진행 중이면 상태를 짧게 다시 묻고, 끝나면 슬랙 화면 데이터(사람 목록·결과)를 새로 읽는다.
 * button=false 면 상태 줄만(스위치를 막 켠 직후처럼 요청이 이미 들어간 때).
 */
export function SlackFetchNow({ button = true }: { button?: boolean }) {
  const queryClient = useQueryClient();
  const tr = useT();
  const status = useQuery({
    queryKey: slackKeys.fetch, queryFn: getSlackFetch, retry: false,
    refetchInterval: (q) => (q.state.data && ACTIVE.has(q.state.data.state) ? FETCH_POLL_MS : false),
  });
  const request = useMutation({
    mutationFn: requestSlackFetch,
    onSuccess: (v) => { queryClient.setQueryData(slackKeys.fetch, v); },
  });
  const state = status.data?.state;
  const previous = useRef(state);
  useEffect(() => {
    if (previous.current && ACTIVE.has(previous.current) && state && !ACTIVE.has(state)) {
      // 끝났으면 사람 목록·추천·가져온 결과를 다시 읽는다.
      void queryClient.invalidateQueries({ queryKey: ["slack"], predicate: (q) => q.queryKey[1] !== "fetch" });
    }
    previous.current = state;
  }, [state, queryClient]);
  const collector = useCollectorStatus();
  useLateTick(status.data?.requestedAt, state === "requested");
  if (status.isError) { return null; }
  const text = status.data ? fetchStatusText(status.data, collector) : null;
  const active = state !== undefined && ACTIVE.has(state);
  const late = status.data ? fetchLate(status.data) : false;
  return (
    <div className="flex flex-col gap-2 text-sm">
      {button ? <CollectorAgentNotice /> : null}
      {button ? (
        <Button variant="secondary" size="sm" className="self-start" loading={request.isPending} disabled={active}
          onClick={() => request.mutate()}>{tr("settings.fetch.now")}</Button>
      ) : null}
      {text ? (
        <p role="status" className={state === "failed" || late ? "text-danger" : "text-fg-secondary"}>{text}</p>
      ) : null}
      <SaveError error={request.error} />
    </div>
  );
}
