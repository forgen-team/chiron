import { t, type MessageKey } from "@/src/shared/i18n";
import { apiDelete, apiGet, apiPost, apiPut } from "./client";
import type { Candidate, Decision, ExtractionNotes } from "./meetings";
import type { Member } from "./team";

/** 연결 › 슬랙 가져오기(서버 store.SlackSettings). 기본 꺼짐. */
export interface SlackSettings {
  enabled: boolean;
  intervalHours: number;
  days: number;
  dailyCap: number;
  /** 처음 켤 때 안내를 확인한 시각(null = 아직) */
  ackAt: string | null;
}

/** 한 팀원의 한 번 가져오기(서버 store.SlackPull). */
export interface SlackPull {
  id: string;
  runId: string;
  memberId: string;
  memberName: string;
  /** collector = 맥 수집기가 올린 것(012). manual·schedule 은 예전(AI 도구 방식) 기록 */
  trigger: "collector" | "manual" | "schedule" | "week";
  days: number;
  called: boolean;
  fetched: number;
  new: number;
  skipped: number;
  dropped: number;
  errorCode: string | null;
  extractionState: "none" | "done" | "failed" | "held" | "deferred" | null;
  candidates: number;
  pendingCandidates: number;
  startedAt: string;
  finishedAt: string | null;
}

/** 수집기 연결 토큰의 상태(토큰 자체는 만들 때 한 번만 받는다). */
export interface CollectorToken {
  id: string;
  createdAt: string;
  lastUsedAt: string | null;
}

export interface SlackStatus {
  settings: SlackSettings;
  /** 쓰고 있는 수집기 연결 토큰(null = 없음) */
  collector: CollectorToken | null;
  todayCalls: number;
  /** needsUserId: 슬랙 칸이 사용자 ID(U…)가 아니라 예전 이름 — 고칠 때까지 가져오지 않음 */
  targets: { memberId: string; displayName: string; slackName: string; needsUserId?: boolean }[];
  lastRun: SlackPull[];
  /** 팀원 추가용 슬랙 사용자 목록: 스위치 "슬랙 사람 목록·호출 횟수"(기본 꺼짐)·마지막으로 받은 때(null = 아직)·사람 수 */
  people?: { enabled: boolean; syncedAt: string | null; count: number };
  /** '지금 가져오기' 상태 */
  fetch?: SlackFetchView;
}

/** '지금 가져오기'(서버 slackpull.FetchView): 요청함(수집기 대기) / 가져오는 중 / 끝남 / 실패. */
export interface SlackFetchView {
  state: "idle" | "requested" | "running" | "done" | "failed";
  requestedAt: string | null;
  startedAt: string | null;
  finishedAt: string | null;
  /** 끝났을 때 올린 메시지 수·받은 슬랙 사람 수 */
  messages: number;
  people: number;
  /** 실패 이유 코드(slackErrorText) */
  error?: string;
  /** 수집기 연결 토큰이 있음(없으면 아무도 요청을 맡지 않음) */
  collector: boolean;
  /** 요청이 15분 넘게 기다림 — 맥 수집기가 응답하지 않음 */
  collectorSilent: boolean;
}

/** 슬랙 사용자 목록의 한 사람(수집기가 users.list 로 올림 — 봇·삭제·게스트·나 제외). */
export interface SlackPerson {
  /** 슬랙 사용자 ID(U…) */
  id: string;
  name: string;
  displayName?: string;
  /** 직함 — 고르면 역할 기본값 */
  title?: string;
  email?: string;
  imageUrl?: string;
}

/** 검색 결과: 이미 그 슬랙 ID 를 가진 팀원이 있으면 memberId. */
export interface SlackPersonView extends SlackPerson {
  memberId: string | null;
}

/** 기본 추천(최근 90일 서로 부른 횟수 순, 이미 팀원 제외). 횟수는 추천 화면에서만 쓴다. */
export interface SlackSuggestion extends SlackPerson {
  /** 내가 부름: <@그 사람> 이 든 내 메시지 수 */
  mentionedByMe: number;
  /** 나를 부름: <@나> 가 든 그 사람 메시지 수 */
  mentionedMe: number;
}

export interface SlackPeople<T> {
  people: T[];
  /** 스위치 "슬랙 사람 목록·호출 횟수"(기본 꺼짐 — 꺼져 있으면 팀원 추가에서 한 번 켜자고 안내) */
  enabled: boolean;
  /** 수집기가 목록을 마지막으로 올린 때(null = 아직 없음 → 직접 입력만) */
  syncedAt: string | null;
}

/** 후보가 나온 메시지: '슬랙 #채널 · 날짜 · 원문 링크'. 인용이 여러 메시지에 걸치면 null. */
export interface SlackOrigin {
  channel: string;
  postedAt: string;
  permalink: string;
}

export interface SlackCandidate extends Candidate {
  origin: SlackOrigin | null;
}

export interface SlackPullView {
  pull: SlackPull;
  notes: ExtractionNotes;
  candidates: SlackCandidate[];
}

export interface SlackMemberView {
  member: Member;
  pulls: SlackPullView[];
}

export interface SlackSettingsInput extends Omit<SlackSettings, "ackAt"> {
  /** 처음 켤 때: 안내를 확인함 */
  ack?: boolean;
}

/** 슬랙 사용자 ID(U…·W…) 모양인지 — 서버 store.validSlackUserID 와 같은 규칙. 아니면(빈 값·예전 이름) 가져오지 않는다. */
export function isSlackUserId(id: string | null | undefined): boolean {
  return /^[UW][A-Z0-9]{6,20}$/.test((id ?? "").trim());
}

export const slackKeys = {
  status: ["slack"] as const,
  member: (id: string) => ["slack", "member", id] as const,
  people: (q: string) => ["slack", "people", q] as const,
  suggested: ["slack", "people", "suggested"] as const,
  fetch: ["slack", "fetch"] as const,
};

const enc = encodeURIComponent;

export function getSlackStatus(): Promise<SlackStatus> {
  return apiGet<SlackStatus>("/slack");
}

export function putSlackSettings(input: SlackSettingsInput): Promise<SlackSettings> {
  return apiPut<SlackSettings>("/slack/settings", input);
}

/** 새 수집기 연결 토큰(이 응답에서 한 번만 보임). 이전 토큰은 더 이상 안 통한다. */
export function createCollectorToken(): Promise<{ token: string; collector: CollectorToken }> {
  return apiPost<{ token: string; collector: CollectorToken }>("/slack/collector-token", {});
}

export function revokeCollectorToken(): Promise<void> {
  return apiDelete("/slack/collector-token");
}

/** 슬랙 사용자 검색(이름·표시명·이메일, 이름순). 빈 검색어는 빈 목록. */
export function searchSlackPeople(q: string): Promise<SlackPeople<SlackPersonView>> {
  return apiGet<SlackPeople<SlackPersonView>>(`/slack/people?q=${enc(q)}`);
}

export function getSuggestedSlackPeople(): Promise<SlackPeople<SlackSuggestion>> {
  return apiGet<SlackPeople<SlackSuggestion>>("/slack/people/suggested");
}

/** 스위치 "슬랙 사람 목록·호출 횟수". 끄면 받은 목록·횟수를 서버가 지운다. */
export function putSlackPeopleSettings(enabled: boolean): Promise<{ enabled: boolean; syncedAt: string | null }> {
  return apiPut<{ enabled: boolean; syncedAt: string | null }>("/slack/people/settings", { enabled });
}

/** 스위치를 켜기 전에 보이는 두 줄(무엇을 읽고 무엇을 저장하는지) — 지금 언어. */
export function slackPeopleReads(): string {
  return t("common.slack.people_reads");
}

export function slackPeopleStores(): string {
  return t("common.slack.people_stores");
}

export function getSlackFetch(): Promise<SlackFetchView> {
  return apiGet<SlackFetchView>("/slack/fetch");
}

/** 지금 가져오기: 켜진 것 전부(팀원 글·슬랙 사람 목록). 둘 다 꺼져 있으면 409. */
export function requestSlackFetch(): Promise<SlackFetchView> {
  return apiPost<SlackFetchView>("/slack/fetch", {});
}

export function getSlackMember(id: string): Promise<SlackMemberView> {
  return apiGet<SlackMemberView>(`/slack/members/${enc(id)}`);
}

export function extractSlackPull(pullId: string): Promise<{ ok: boolean }> {
  return apiPost<{ ok: boolean }>(`/slack/pulls/${enc(pullId)}/extract`, {});
}

export function confirmSlackJoins(pullId: string): Promise<{ ok: boolean }> {
  return apiPost<{ ok: boolean }>(`/slack/pulls/${enc(pullId)}/joins/confirm`, {});
}

export function decideSlackCandidate(pullId: string, candidateId: string, d: Decision): Promise<Candidate> {
  return apiPost<Candidate>(`/slack/pulls/${enc(pullId)}/candidates/${enc(candidateId)}`, d);
}

/** 가져오기 오류 코드(화면 문구가 있는 것). 슬랙 오류는 맥 수집기가 보고한 것. 문구는 common.slack.error.<코드>. */
const SLACK_ERROR_CODES = new Set([
  "daily_cap", "slack_auth", "slack_rate_limited", "slack_user_not_found", "slack_error", "collector_error", "collector_timeout", "collector_no_pickup",
  "unusable_reply", "claude_not_logged_in", "claude_unavailable", "claude_timeout", "claude_rate_limited", "pseudonym_hold", "pseudonym_blocked",
]);

export function slackErrorText(code: string | null): string | null {
  if (!code) { return null; }
  return SLACK_ERROR_CODES.has(code) ? t(`common.slack.error.${code}` as MessageKey) : t("common.slack.error.other", { code });
}
