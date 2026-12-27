import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getStatus, recheckStatus, statusMessage, statusSteps, type AIStatus } from "@/src/shared/api/client";
import { useT } from "@/src/shared/i18n";
import { Badge, Button, InlineMessage } from "@forgen-team/ui";
import { inlineLink } from "@/src/shared/ui/links";
import { RouterLink } from "@/src/shared/ui/RouterLink";

/** Claude 연결 상세(운영 조치 목록)가 있는 설정 화면. 배너에는 조치를 쓰지 않고 여기로 이어 준다. */
export const CLAUDE_DETAIL_PATH = "/settings/pseudonyms";

/** 닫은 상태를 이 브라우저에 기억하는 자리. 값은 닫을 때의 상태 코드 — 상태가 바뀌면 다시 보인다. */
export const CLAUDE_BANNER_DISMISSED_KEY = "chiron.claude-banner.dismissed";

export function useClaudeStatus() {
  return useQuery({ queryKey: ["status"], queryFn: getStatus, staleTime: 60_000 });
}

function readDismissed(): string | null {
  try {
    return window.localStorage.getItem(CLAUDE_BANNER_DISMISSED_KEY);
  } catch {
    return null; // 저장소를 못 쓰는 환경(사생활 보호 모드 등) — 닫음을 기억하지 못할 뿐 배너는 그대로 쓴다.
  }
}

function writeDismissed(code: string): void {
  try {
    window.localStorage.setItem(CLAUDE_BANNER_DISMISSED_KEY, code);
  } catch {
    // 못 적으면 이 화면에서만 닫힌다(state).
  }
}

/**
 * Claude 를 못 쓸 때만 보이는 한 줄 안내 — AI 를 쓰는 화면(Page ai)에서만 그린다.
 * 무엇을 못 쓰는지(서버 message, 운영 이름 없음) + 할 수 있는 것 1개: 연결 상세 보기(조치가 있을 때) 또는 문구 안의 "잠시 뒤 다시".
 * 닫을 수 있다 — 이 브라우저에 기억하고, 상태 코드가 바뀌면 다시 보인다.
 */
/** 예시 모드(chiron --demo, 단독판만)일 때 단독판 틀 본문 맨 위에 한 줄. 실제 데이터가 아니라는 표시와 끝내는 길만 알린다. */
export function DemoBadge() {
  const { data } = useClaudeStatus();
  const t = useT();
  if (!data?.demo) { return null; }
  return (
    // 태그는 문장 앞 인라인 — 좁은 폭(1024)에서도 태그만 위 줄에 남지 않고 문장과 같이 흐른다(oss-r7 M2).
    <p role="note" aria-label={t("app.demo.label")} className="text-sm text-fg-secondary" data-demo-note="">
      <span className="mr-2 inline-flex align-middle"><Badge tone="neutral">{t("app.demo.badge")}</Badge></span>
      {t("app.demo.text")}
    </p>
  );
}

/** [연결 확인]의 '확인 중…'을 보이는 최소 시간 */
const CHECK_MIN_MS = 600;

/** 다시 확인한 결과 한 줄(아직 못 쓰면). 쓸 수 있게 됐으면 배너가 사라지므로 문구가 없다. */
function recheckText(t: ReturnType<typeof useT>, next: AIStatus | undefined, failed: boolean): string | null {
  if (failed) { return t("app.claude.check_failed"); }
  if (!next || next.claude.ready) { return null; }
  return t(next.claude.code === "claude_not_logged_in" ? "app.claude.still_not_signed_in" : "app.claude.still_off");
}

export function ClaudeStatusBanner() {
  const { data } = useClaudeStatus();
  const [dismissed, setDismissed] = useState(readDismissed);
  const t = useT();
  const queryClient = useQueryClient();
  // [연결 확인]: 누르면 비활성 '확인 중…' → 다시 물은 결과로 상태를 바꾼다(되면 배너가 사라지고, 아니면 '아직 … · 방금 확인').
  const check = useMutation({
    // 답이 빨라도 '확인 중…'이 눈에 보이게 최소 CHECK_MIN_MS 는 둔다(확인했다는 것을 알 수 있게).
    mutationFn: async () => (await Promise.all([recheckStatus(), new Promise((r) => setTimeout(r, CHECK_MIN_MS))]))[0],
    onSuccess: (next) => { queryClient.setQueryData(["status"], next); },
  });
  const message = data ? statusMessage(data) : undefined;
  // 예시 모드는 DemoBadge 가 대신 알린다.
  if (!data || data.demo || data.claude.ready || !message) { return null; }
  const code = data.claude.code ?? "unavailable";
  if (dismissed === code) { return null; }
  const close = () => { writeDismissed(code); setDismissed(code); };
  const result = check.isPending ? null : recheckText(t, check.data, check.isError);
  return (
    <InlineMessage tone="warning">
      <span className="flex flex-wrap items-center gap-x-3">
        <span>{message}</span>
        <Button variant="secondary" size="sm" disabled={check.isPending} onClick={() => check.mutate()}>
          {t(check.isPending ? "app.claude.checking" : "app.claude.check")}
        </Button>
        {result ? <span data-recheck="" className="text-fg-secondary">{result}</span> : null}
        {statusSteps(data).length > 0 ? <RouterLink href={CLAUDE_DETAIL_PATH} className={inlineLink}>{t("app.claude.fix")}</RouterLink> : null}
        <Button variant="ghost" size="sm" onClick={close}>{t("common.close")}</Button>
      </span>
    </InlineMessage>
  );
}
