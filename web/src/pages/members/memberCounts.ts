import type { TodayView } from "@/src/shared/api/signals";
import type { Member } from "@/src/shared/api/team";
import { t } from "@/src/shared/i18n";
import { meetingDay } from "./labels";

/** 이 팀원의 확인 안 한 근거 후보·상태 후보 수(오늘 캐시 ①). */
export function candidateCount(today: TodayView | undefined, memberId: string): number {
  return today?.candidates.find((c) => c.memberId === memberId)?.total ?? 0;
}

/** 이 팀원의 열린 신호 수(보이는 것 + 접힌 것). */
export function signalCount(today: TodayView | undefined, memberId: string): number {
  if (!today) { return 0; }
  return today.signals.filter((s) => s.memberId === memberId).length + (today.more.find((m) => m.memberId === memberId)?.hidden ?? 0);
}

/** "다음 면담 12/3(수)" / "다음 면담 없음" (영어 "Next 1:1 Wed, Dec 3"). */
export function nextMeetingLabel(member: Pick<Member, "nextMeetingAt">): string {
  return member.nextMeetingAt ? t("common.next_meeting", { day: meetingDay(member.nextMeetingAt) }) : t("members.next_meeting_none");
}
