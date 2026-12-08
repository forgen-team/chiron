import { withoutPending } from "@/src/shared/lib/pendingDeletes";
import { apiGet, apiPut } from "./client";
import type { PlannedMeetingView } from "./signals";

/**
 * 내 관리 돌아보기(GET /v1/reflect, 서버 store.ReflectView): 팀장 자신을 위한 목록. 줄마다 한 사람의 사실만 —
 * 순위·점수·팀원 비교 없음. 순서는 서버가 정한 사실 순서(오래된 순 또는 이름순) 그대로 쓴다.
 */
export interface ReflectMeeting {
  memberId: string;
  memberName: string;
  /** 마지막 면담 날. null 이면 아직 면담이 없고 since 는 함께 일하기 시작한 날 */
  lastMeetingAt: string | null;
  since: string;
  days: number;
  cadenceDays: number;
  factor: number;
}

export interface ReflectPolarity {
  memberId: string;
  memberName: string;
  axisKey: string;
  axisLabel: string;
  strength: number;
  caution: number;
}

export interface ReflectHypothesis {
  hypothesisId: string;
  memberId: string;
  memberName: string;
  axisKey: string;
  axisLabel: string;
  statement: string;
  /** null 이면 뒷받침 근거가 없고 days 는 만든 날부터 */
  lastSupportAt: string | null;
  days: number;
}

export interface ReflectView {
  meetings: ReflectMeeting[];
  polarity: ReflectPolarity[];
  polarityHeld: ReflectPolarity[];
  hypotheses: ReflectHypothesis[];
  /** 기록 안 한 면담 — 오늘 ③ 과 같은 계산(splitPlanned) */
  unrecorded: PlannedMeetingView[];
  criteria: { polarityMinEvidence: number; hypothesisDays: number };
}

export interface ReflectSettings { hypothesisDays: number }

export const reflectKeys = {
  view: ["reflect"] as const,
  settings: ["settings", "reflect"] as const,
};

/** 되돌리기를 기다리는 삭제의 팀원 줄은 뺀다(오늘과 같게). */
export async function getReflect(): Promise<ReflectView> {
  const v = await apiGet<ReflectView>("/reflect");
  return {
    ...v,
    meetings: withoutPending(v.meetings), polarity: withoutPending(v.polarity), polarityHeld: withoutPending(v.polarityHeld),
    hypotheses: withoutPending(v.hypotheses), unrecorded: withoutPending(v.unrecorded),
  };
}

/** "n가지" — 돌아볼 줄 수(판단 보류는 세지 않는다). */
export function reflectCount(v: ReflectView): number {
  return v.meetings.length + v.polarity.length + v.hypotheses.length + v.unrecorded.length;
}

export function getReflectSettings(): Promise<ReflectSettings> {
  return apiGet<ReflectSettings>("/settings/reflect");
}

export function setReflectHypothesisDays(hypothesisDays: number, reason: string): Promise<ReflectSettings> {
  return apiPut<ReflectSettings>("/settings/reflect", { hypothesisDays, reason });
}
