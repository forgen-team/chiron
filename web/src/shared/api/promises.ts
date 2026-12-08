import { apiDelete, apiGet, apiPatch, apiPost } from "./client";

/**
 * 약속(서버 internal/store/promises.go, 마이그레이션 026) — 1:1 에서 한 약속.
 * owner: lead = 내 약속, member = 팀원 약속. status 는 저장된 값(todo·doing·done),
 * state 는 오늘 기준으로 읽은 무리: candidate(완료 후보 · 확인 필요) · late(기한 지남) · open(진행 중) · done(끝남).
 * 붙인 키(Jira PAY-412 · PR #2231)는 수집기 활동으로 따라가고, 끝난 것처럼 보이면 완료 후보가 된다 — 확정은 내가 한다.
 */

export type PromiseOwner = "lead" | "member";
export type PromiseStatus = "todo" | "doing" | "done";
export type PromiseState = "candidate" | "late" | "open" | "done";

export interface PromiseLink {
  /** j = Jira, g = GitHub */
  source: "j" | "g";
  key: string;
  /** 수집기가 마지막으로 본 상태(todo·wip·review·done · open·merged·closed). 아직 못 봤으면 null */
  state: string | null;
  prevState: string | null;
  checkedAt: string | null;
}

export interface TeamPromise {
  id: string;
  memberId: string;
  memberName: string;
  owner: PromiseOwner;
  text: string;
  /** "YYYY-MM-DD" */
  dueOn: string | null;
  link: PromiseLink | null;
  status: PromiseStatus;
  state: PromiseState;
  /** 만든 1:1 */
  meetingId: string | null;
  candidateAt: string | null;
  /** 다음 1:1 로 넘긴 때 — 1:1 준비가 안건으로 읽는다 */
  carriedAt: string | null;
  doneAt: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface NewPromise {
  owner: PromiseOwner;
  text: string;
  /** "YYYY-MM-DD" 또는 "" */
  dueOn: string;
  /** "PAY-412" · "#2231" · "owner/repo#2231" · PR 주소 · "" — '#N' 은 그 팀원의 저장소가 하나면 서버가 채운다 */
  linkKey: string;
  /** 1:1 진행 중에 적으면 그 면담 */
  meetingId?: string;
}

export interface PromisePatch {
  owner?: PromiseOwner;
  text?: string;
  dueOn?: string;
  linkKey?: string;
  status?: PromiseStatus;
}

export const promiseKeys = {
  all: ["promises"] as const,
  member: (memberId: string) => ["promises", "member", memberId] as const,
  repos: (memberId: string) => ["promises", "repos", memberId] as const,
};

/** 그 팀원의 '#N' 이 가리킬 수 있는 저장소(올린 PR 이 있는 곳 + 읽는 범위의 저장소). 여럿이면 약속을 적을 때 고른다. */
export async function listPromiseRepos(memberId: string): Promise<string[]> {
  return (await apiGet<{ repos: string[] }>(`/members/${encodeURIComponent(memberId)}/promise-repos`)).repos;
}

export async function listPromises(): Promise<TeamPromise[]> {
  return (await apiGet<{ promises: TeamPromise[] }>("/promises")).promises;
}

export async function listMemberPromises(memberId: string): Promise<TeamPromise[]> {
  return (await apiGet<{ promises: TeamPromise[] }>(`/members/${encodeURIComponent(memberId)}/promises`)).promises;
}

export function addPromise(memberId: string, input: NewPromise): Promise<TeamPromise> {
  return apiPost<TeamPromise>(`/members/${encodeURIComponent(memberId)}/promises`, input);
}

export function updatePromise(id: string, patch: PromisePatch): Promise<TeamPromise> {
  return apiPatch<TeamPromise>(`/promises/${encodeURIComponent(id)}`, patch);
}

export function carryPromise(id: string): Promise<TeamPromise> {
  return apiPost<TeamPromise>(`/promises/${encodeURIComponent(id)}/carry`, {});
}

export function deletePromise(id: string): Promise<void> {
  return apiDelete(`/promises/${encodeURIComponent(id)}`);
}
