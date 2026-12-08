import { t } from "@/src/shared/i18n";
import { apiGet, apiPut } from "./client";

/** 캘린더 연결(서버 /v1/calendar, 019). 맥 수집기가 1:1 일정의 id·시작·끝·상대 팀원만 올린다. 기본 꺼짐. */

/** 사람이 정한 면담 날짜가 캘린더 1:1 날짜와 달라 사람 것을 지키는 면담 */
export interface CalendarConflict {
  memberId: string;
  memberName: string;
  meetingId: string;
  scheduledAt: string;
  calendarStart: string;
}

export interface CalendarStatus {
  enabled: boolean;
  /** 마지막 동기화(서버 시각), 아직 없으면 null */
  syncedAt: string | null;
  /** 마지막 동기화에서 1:1 모양인데 팀원과 맞지 않은 일정 수 */
  unmatched: number;
  /** 수집기가 알린 오류 코드(google_auth·google_rate_limited·google_error) */
  error: string | null;
  errorAt: string | null;
  /** 받아 둔 1:1 일정 수 */
  events: number;
  /** 캘린더 이메일도 슬랙 프로필 이메일도 없는 팀원 수 */
  membersWithoutEmail: number;
  conflicts: CalendarConflict[];
}

export const calendarKeys = { status: ["calendar", "status"] as const };

export const getCalendarStatus = () => apiGet<CalendarStatus>("/calendar");
export const putCalendarSettings = (enabled: boolean) => apiPut<CalendarStatus>("/calendar/settings", { enabled });

export function calendarErrorText(code: string | null): string | null {
  if (!code) { return null; }
  if (code === "google_auth") { return t("common.calendar.error.google_auth"); }
  if (code === "google_rate_limited") { return t("common.calendar.error.google_rate_limited"); }
  return t("common.calendar.error.google_error");
}
