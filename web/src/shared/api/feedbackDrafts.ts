import { t } from "@/src/shared/i18n";
import { apiPost } from "./client";
import { getMeeting, listMeetings, updateMeeting, type Meeting, type MeetingView } from "./meetings";
import { reselectPrep } from "./scenarios";
import type { Grade, Mode } from "./team";

/**
 * 피드백 초안(서버 internal/feedbackdraft) — 승인한 근거로 SBI(상황·행동·영향) 초안. 저장하지 않는다.
 * 강점 = 강점 근거, 개선 = 주의할 점 근거. 항목마다 근거(evidence)가 하나 이상 붙는다.
 */

export type FeedbackKind = "strength" | "improve";

export interface DraftRequest {
  kind: FeedbackKind;
  /** "" = 모든 성향 */
  axisKey: string;
  /** 0 = 전체 */
  days: number;
  ai: boolean;
}

export interface DraftCite {
  evidenceId: string;
  axisKey: string;
  axisLabel: string;
  observedAt: string;
  mode: Mode;
  grade: Grade;
  quote: string;
}

export interface DraftItem {
  situation: string;
  behavior: string;
  /** "" = 팀장이 채움 */
  impact: string;
  evidence: DraftCite[];
}

export type DraftFallback = "" | "ai_unavailable" | "ai_failed" | "held" | "blocked" | "unusable_reply" | "no_valid_items";

export interface FeedbackDraft {
  kind: FeedbackKind;
  source: "ai" | "rules";
  fallback: DraftFallback;
  evidenceCount: number;
  dropped: number;
  items: DraftItem[];
}

export function makeFeedbackDraft(memberId: string, req: DraftRequest): Promise<FeedbackDraft> {
  return apiPost<FeedbackDraft>(`/members/${encodeURIComponent(memberId)}/feedback-drafts`, req);
}

/** 넣을 면담: 진행 중(기록함·후보 확인 전, 가장 최근) → 준비 중. 없으면 null — 자동으로 만들지 않는다(리드 결정). */
export function targetMeeting(list: Meeting[]): string | null {
  const held = list.filter((m) => m.status === "held").sort((a, b) => (b.heldAt ?? "").localeCompare(a.heldAt ?? ""))[0];
  return (held ?? list.find((m) => m.status === "planned"))?.id ?? null;
}

/** 그 면담의 자유 기록 끝에 덧붙인다. 되돌리기용으로 덧붙이기 전 기록을 함께 돌려준다. */
export async function insertIntoMeeting(meetingId: string, text: string): Promise<{ meetingId: string; before: string; view: MeetingView }> {
  const before = (await getMeeting(meetingId)).meeting.rawNote ?? "";
  const view = await updateMeeting(meetingId, { rawNote: appendNote(before, text) });
  return { meetingId, before, view };
}

/**
 * 넣을 면담(진행 중·준비 중)의 자유 기록 끝에 덧붙인다. create 면(사용자가 [면담 준비 만들어 넣기]를 눌렀을 때만)
 * 넣을 면담이 없을 때 다음 면담 준비를 만들고 거기에 넣는다. create 가 아닌데 없으면 오류.
 */
export async function insertIntoNextMeeting(memberId: string, text: string, create = false): Promise<{ meetingId: string; before: string; view: MeetingView }> {
  let meetingId = targetMeeting(await listMeetings(memberId));
  if (!meetingId && create) {
    meetingId = (await reselectPrep(memberId)).prep?.meetingId ?? null;
    if (!meetingId) { throw new Error(t("common.feedback.prep_failed")); }
  }
  if (!meetingId) { throw new Error(t("common.feedback.no_meeting")); }
  return insertIntoMeeting(meetingId, text);
}

/** 자유 기록 끝에 빈 줄 하나를 띄우고 덧붙인다. */
export function appendNote(before: string, text: string): string {
  const head = before.replace(/\s+$/, "");
  return head ? `${head}\n\n${text}` : text;
}
