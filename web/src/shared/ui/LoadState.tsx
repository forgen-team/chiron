import { ApiError, errorMessage } from "@/src/shared/api/client";
import { ErrorState, Skeleton } from "@forgen-team/ui";
import { getLang, tIn, useLang, useT, type Lang } from "@/src/shared/i18n";

/** 화면 전체를 불러오는 동안 — 제목·본문·목록 모양 자리표시(aria-busy). */
export function PageSkeleton({ label }: { label?: string }) {
  const t = useT();
  label ??= t("common.loading");
  return (
    <div aria-busy="true" aria-label={label} className="flex flex-col gap-6"><Skeleton lines={2} /><Skeleton lines={4} /><Skeleton lines={3} /></div>
  );
}

/** 한국어 목적격 조사: 받침이 있으면 "을", 없으면 "를"(한글이 아니면 "을(를)"). */
export function objectParticle(word: string): string {
  const code = word.charCodeAt(word.length - 1) - 0xac00;
  if (code < 0 || code > 11171) { return "을(를)"; }
  return code % 28 === 0 ? "를" : "을";
}

interface LoadErrorProps {
  error: unknown;
  /** 무엇을 못 불렀는지 — 지금 언어로("팀원 목록" → "팀원 목록을 불러오지 못했어요.", "member list" → "Couldn't load member list."). */
  what?: string;
  /** 404 일 때 보일 문구. 주면 404 는 다시 시도 없이 이 문구만(지워진 대상은 다시 불러도 없다). */
  notFound?: string;
  onRetry?: () => void;
  /** @forgen-team/ui ErrorState 에는 진행 표시·좁은 모양이 없어 쓰지 않는다(호출부 호환용). */
  retrying?: boolean;
  compact?: boolean;
}

/** 불러오기 실패(빈 상태와 구분). 저장 실패는 SaveError. */
export function LoadError({ error, what, notFound, onRetry }: LoadErrorProps) {
  const lang = useLang();
  if (notFound && error instanceof ApiError && error.status === 404) {
    return <ErrorState title={notFound} description="" />;
  }
  return <ErrorState title={loadFailedText(what, lang)} description={errorMessage(error)} onRetry={onRetry} />;
}

/** "{what}을 불러오지 못했어요." / "Couldn't load {what}." — 한국어만 조사를 붙인다. */
export function loadFailedText(what?: string, lang: Lang = getLang()): string {
  if (!what) { return tIn(lang, "common.load_failed"); }
  return tIn(lang, "common.load_failed_what", { what: lang === "ko" ? `${what}${objectParticle(what)}` : what });
}
