import { useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import type { InterruptionKind, WorkStatus } from "@/src/shared/api/work";
import { ListSkeleton } from "@forgen-team/ui";
import { t, useT } from "@/src/shared/i18n";

/** 상태 이름(지금 언어 — 읽을 때마다 t(). 그리는 컴포넌트가 useT/useLang 으로 다시 그린다). 모양은 예전 그대로(팀원 화면도 쓴다). */
export const STATUS_LABELS: Record<WorkStatus, string> = {
  get planned() { return t("work.status.planned"); },
  get in_progress() { return t("work.status.in_progress"); },
  get done() { return t("work.status.done"); },
  get dropped() { return t("work.status.dropped"); },
};

export const KIND_LABELS: Record<InterruptionKind, string> = {
  get incident() { return t("work.kind.incident"); },
  get review_wait() { return t("work.kind.review_wait"); },
  get leave() { return t("work.kind.leave"); },
  get oncall() { return t("work.kind.oncall"); },
  get other() { return t("work.kind.other"); },
};

/** 이 컴퓨터 기준 오늘 "2026-11-25". */
export function todayISO(now = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

/** 7.5 → "7.5", 18 → "18". */
export function hours(h: number): string {
  return String(Math.round(h * 10) / 10);
}

export function percent(rate: number): string {
  return `${Math.round(rate * 100)}%`;
}

/** 하루 단위 값 "2026-12-04" → "12/4"(시간대를 바꾸지 않는다). */
export function shortDay(day: string): string {
  const [, m, d] = day.slice(0, 10).split("-").map(Number);
  return `${m}/${d}`;
}

/** 불러오는 동안 — 목록 모양 자리표시. */
export function Loading() {
  const tr = useT();
  return <div aria-busy="true" aria-label={tr("common.loading")}><ListSkeleton rows={3} /></div>;
}

/** 배분 쪽 캐시(일·가용 시간·점검·계획)를 통째로 비운다 — 공휴일·방해 요인·일 기록은 모두 서로의 결과를 바꾼다. */
export function useInvalidateWork() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: ["work"] });
}

/** 주소 검색값 도우미: 탭·시트·패널은 주소로 열고 닫는다. 탭·필터 전환은 replace, 시트·패널 열기는 push. */
export function useScreenParams() {
  const [params] = useSearchParams();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const href = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null) { next.delete(k); } else { next.set(k, v); }
    }
    const query = next.toString();
    return query ? `${pathname}?${query}` : pathname;
  };
  const go = (changes: Record<string, string | null>, replace = false) => navigate(href(changes), { replace });
  return { params, go, href };
}

/** 일 하나의 상세(일 탭의 `?item=` 시트). 일이 보이는 다른 행(팀원 일 탭·점검·계획 결과)도 이 주소로 연다 — 물건은 제목으로 연다(policy/24). */
export const workItemHref = (id: string) => `/work?tab=items&item=${encodeURIComponent(id)}`;
