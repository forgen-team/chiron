import { apiBase } from "@/src/shared/config/runtime";
import { apiGet, apiPatch, apiPost } from "./client";

export type RawNotePolicy = "keep" | "purge_90d";

/** 서버 store.Retention(설정 › 데이터,·O5). */
export interface Retention {
  rawNote: RawNotePolicy;
  rawNotePurgeDays: number;
  scheduledPurges: number;
  aiCallDays: number;
}

export const dataKeys = { retention: ["retention"] as const };

export function getRetention(): Promise<Retention> {
  return apiGet<Retention>("/data/retention");
}

export function setRetention(rawNote: RawNotePolicy): Promise<Retention> {
  return apiPatch<Retention>("/data/retention", { rawNote });
}

/**
 * 전체 삭제 확인 토큰 — 언어와 무관한 고정값. 사람이 입력하는 확인 낱말(common.reset_word: "delete everything"·"전체 삭제")은
 * 화면이 확인 창에서 따로 받고, 서버에는 이 토큰만 보낸다(handlers.ResetConfirm).
 */
export const RESET_CONFIRM_TOKEN = "RESET_ALL";

/** 전체 삭제 — 서버는 확인 토큰이 맞을 때만 지운다. */
export function resetAll(): Promise<void> {
  return apiPost<void>("/data/reset", { confirm: RESET_CONFIRM_TOKEN });
}

/**
 * 내보내기 파일 주소. 같은 출처의 API(단독판 /v1, Witems /apps-api/chiron/v1)를 그대로 내려받는다 —
 * 서버가 Content-Disposition: attachment 로 답하므로 화면 이동 없이 파일로 받는다.
 */
export function exportHref(format: "json" | "md", memberId?: string): string {
  const params = new URLSearchParams({ format });
  if (memberId) { params.set("member", memberId); }
  return `${apiBase()}/export?${params.toString()}`;
}
