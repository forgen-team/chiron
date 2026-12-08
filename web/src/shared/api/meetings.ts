import { ApiError, apiDelete, apiGet, apiPatch, apiPost } from "./client";
import type { Grade, Mode, Polarity } from "./team";

/** 서버 store.Meeting 과 같은 모양(meetings). */
export interface Meeting {
  id: string;
  memberId: string;
  scheduledAt: string | null;
  heldAt: string | null;
  status: "planned" | "held" | "recorded" | "skipped";
  rawNote: string | null;
  extractionState: "none" | "pending" | "done" | "failed" | null;
  createdAt: string;
  updatedAt: string;
}

export type Outcome = "asked" | "not_asked" | "declined" | "observed" | "not_observed";

export interface MeetingItem {
  scenarioId: string;
  position: number;
  kind: string;
  axisKey: string;
  text: string;
  reason: string;
  pickedBy: string;
  outcome: Outcome | null;
  /** 질문별 한 줄 답 요지 — 추출 때 가명 처리를 거쳐 함께 보낸다. */
  answerNote: string | null;
}

/** 후보 payload(서버 meetings.Payload): 가명을 되돌리고 원문과 다시 맞춘 것. */
export interface CandidatePayload {
  axisKey: string;
  mode: Mode;
  grade: Grade;
  quote: string;
  quoteVerified: boolean;
  quoteStart: number;
  quoteEnd: number;
  situation?: string;
  situationNew?: boolean;
  behavior?: string;
  relation: "support" | "contradict" | "new";
  /** 강점 | 주의할 점. 015 이전 후보는 없음(= 강점). */
  polarity?: Polarity;
  hypothesisId?: string;
  hypothesisStatement?: string;
  proposedStatement?: string;
  userInterpretation: boolean;
  /** 기록에 본인 해명이 함께 적힌 주의할 점 — 승인하면 '사정 있음 — 확인 필요'로 들어간다. */
  explained?: boolean;
  sensitiveFlags: string[];
  sensitiveAxis: boolean;
  defaultDiscard: boolean;
  scenarioId?: string;
  adjusted: { field: string; reason: string }[];
  needsCheck: string[];
  /** 판단 점검에서 '근거 후보로 넣기'로 만든 슬랙 후보면 그 인용 id(010) */
  fromCheck?: string;
}

export type CandidateState = "pending" | "approved" | "edited" | "discarded";

export interface Candidate {
  id: string;
  state: CandidateState;
  decidedAt: string | null;
  payload: CandidatePayload;
  sensitiveFlags: string[];
}

export interface StateCandidate {
  id: string;
  axisKey: string;
  quote: string;
  quoteKind: "self_report" | "user_assessment";
  statedLevel: number | null;
  state: "pending" | "confirmed" | "discarded";
}

export interface ExtractionNotes {
  callId?: string;
  joined: { text: string; token: string; display: string }[];
  joinedAck: boolean;
  rejected: Record<string, number> | null;
  unansweredAxes: string[] | null;
  errorCode?: string;
  /** 마지막 뽑기가 보내기 전에 멈춘 이유(보류·중단, 실명 포함 — 이 화면에만). 뽑기에 성공하거나 다른 이유로 실패하면 사라진다. */
  hold?: { code: "pseudonym_hold" | "pseudonym_blocked"; findings: Finding[] | null };
}

export interface MeetingView {
  meeting: Meeting;
  items: MeetingItem[];
  candidates: Candidate[];
  stateCandidates: StateCandidate[];
  notes: ExtractionNotes;
  lastCall: { id: string; status: string; sentText: string; errorCode: string | null; createdAt: string } | null;
}

/** 전송 보류·중단 응답의 발견 사항(실명 포함 — 이 화면에만 보인다). */
export interface Finding {
  kind: "dict_leak" | "pattern" | "name_candidate" | "glued_surface" | "surname_joined";
  text: string;
  token?: string;
}

export interface Decision {
  action: "approve" | "edit" | "discard" | "undo";
  quote?: string;
  grade?: Grade;
  mode?: Mode;
  situation?: string;
  behavior?: string;
  polarity?: Polarity;
  /** 성향을 고쳐서 승인(새 가설 후보만) */
  axisKey?: string;
  hypothesis?: { statement: string; situation?: string };
}

export const meetingKeys = {
  list: (memberId: string) => ["meetings", memberId] as const,
  one: (id: string) => ["meeting", id] as const,
};

const enc = encodeURIComponent;

export async function listMeetings(memberId: string): Promise<Meeting[]> {
  return (await apiGet<{ meetings: Meeting[] }>(`/members/${enc(memberId)}/meetings`)).meetings;
}

export function createMeeting(memberId: string, input: { heldAt: string; rawNote: string }): Promise<Meeting> {
  return apiPost<Meeting>(`/members/${enc(memberId)}/meetings`, input);
}

export function getMeeting(id: string): Promise<MeetingView> {
  return apiGet<MeetingView>(`/meetings/${enc(id)}`);
}

export function updateMeeting(id: string, input: { heldAt?: string; rawNote?: string; status?: "held" | "recorded" }): Promise<MeetingView> {
  return apiPatch<MeetingView>(`/meetings/${enc(id)}`, input);
}

export function deleteMeeting(id: string): Promise<void> {
  return apiDelete(`/meetings/${enc(id)}`);
}

export function updateItem(id: string, scenarioId: string, patch: { outcome?: Outcome | ""; answerNote?: string }): Promise<void> {
  return apiPatch<void>(`/meetings/${enc(id)}/items/${enc(scenarioId)}`, patch);
}

/** 후보 뽑기. 보류(409 PSEUDONYM_HOLD)·중단(422 PSEUDONYM_BLOCKED)이면 ApiError — findingsOf 로 발견 사항을 읽는다. */
export function extractCandidates(id: string): Promise<MeetingView> {
  return apiPost<MeetingView>(`/meetings/${enc(id)}/extract`, {});
}

/** 전송 보류·중단 오류의 발견 사항(없으면 null). */
export function findingsOf(error: unknown): Finding[] | null {
  if (!(error instanceof ApiError) || (error.code !== "PSEUDONYM_HOLD" && error.code !== "PSEUDONYM_BLOCKED")) { return null; }
  const findings = error.details?.findings;
  return Array.isArray(findings) ? (findings as Finding[]) : [];
}

/** 화면에 보일 전송 보류·중단: held = 사전에 없는 이름(보류), 아니면 식별자가 남음(중단). */
export interface SendHold {
  held: boolean;
  findings: Finding[];
}

/**
 * 지금 보일 보류·중단 — 방금 뽑기의 오류가 먼저, 없으면 저장된 것(새로 고친 뒤에도 남게).
 * 방금 뽑기가 다른 이유로 실패했으면 저장된 보류는 지난 것이라 보이지 않는다.
 */
export function holdOf(error: unknown, notes: Pick<ExtractionNotes, "hold"> | undefined): SendHold | null {
  const findings = findingsOf(error);
  if (findings) { return { held: error instanceof ApiError && error.code === "PSEUDONYM_HOLD", findings }; }
  if (error || !notes?.hold) { return null; }
  return { held: notes.hold.code === "pseudonym_hold", findings: notes.hold.findings ?? [] };
}

export function confirmJoins(id: string): Promise<MeetingView> {
  return apiPost<MeetingView>(`/meetings/${enc(id)}/joins/confirm`, {});
}

export function decideCandidate(meetingId: string, candidateId: string, d: Decision): Promise<Candidate> {
  return apiPost<Candidate>(`/meetings/${enc(meetingId)}/candidates/${enc(candidateId)}`, d);
}
