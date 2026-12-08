import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "./client";

/** 질문 종류(scenarios.kind). D 는 질문이 아니라 면담 전까지 볼 관찰 과제. */
export type ScenarioKind = "A_pref" | "B_past" | "C_situation" | "D_observe";

/** 서버 store.Scenario 와 같은 모양. memberId 가 null 이면 질문 은행 항목. */
export interface Scenario {
  id: string;
  kind: ScenarioKind;
  axisKey: string;
  axisLabel: string;
  text: string;
  targetsSituation: string | null;
  source: string;
  memberId: string | null;
  enabled: boolean;
  createdAt: string;
}

export interface PrepItem {
  scenarioId: string;
  kind: ScenarioKind;
  axisKey: string;
  axisLabel: string;
  sensitive: boolean;
  text: string;
  source: string;
  position: number;
  /** "왜 이 질문인지"(선택 당시 계산한 문장, 숫자 점수 없음) */
  reason: string;
  pickedBy: "engine" | "user";
}

export interface Prep {
  meetingId: string;
  scheduledAt: string | null;
  createdAt: string;
  questions: PrepItem[];
  observations: PrepItem[];
  /** 붙어 있는 캘린더 1:1(캘린더 연결). conflict = 사람이 정한 면담 날짜가 일정 날짜와 달라 사람 것을 지키는 중 */
  calendar?: PrepCalendar | null;
}

export interface PrepCalendar { start: string; end: string; conflict: boolean }

export interface PrepContext {
  lastMeetingAt: string | null;
  /** 마지막 확정 상태 체크(AI 후보 아님, 제외·덮어쓰인 값 빼고) */
  lastStateCheckAt: string | null;
  /** 설정 › 축 가중치의 '상태 최근성'(기본 21일) */
  stateRecencyDays: number;
  /** 확정 체크가 없거나 stateRecencyDays 를 넘음 → "이번 면담 뒤 상태 체크하기" */
  stateCheckDue: boolean;
  openIntervention: { summary: string; startedOn: string; checksAfter: number } | null;
  /** 모든 축이 중간 이상·충돌 없음 → 확인할 것 1개 + 자유 주제(중단 조건) */
  settled: boolean;
}

export interface PrepResult {
  prep: Prep | null;
  context: PrepContext;
}

export interface NewScenario {
  axisKey: string;
  kind: ScenarioKind;
  text: string;
}

export const scenarioKeys = {
  bank: ["scenarios"] as const,
  prep: (memberId: string) => ["prep", memberId] as const,
};

const prepPath = (memberId: string) => `/members/${encodeURIComponent(memberId)}/prep`;

export async function listBank(axisKey?: string): Promise<Scenario[]> {
  const query = axisKey ? `?axis=${encodeURIComponent(axisKey)}` : "";
  return (await apiGet<{ scenarios: Scenario[] }>(`/scenarios${query}`)).scenarios;
}

export function addBankScenario(input: NewScenario): Promise<Scenario> {
  return apiPost<Scenario>("/scenarios", input);
}

export function setScenarioEnabled(id: string, enabled: boolean): Promise<Scenario> {
  return apiPatch<Scenario>(`/scenarios/${encodeURIComponent(id)}`, { enabled });
}

export function getPrep(memberId: string): Promise<PrepResult> {
  return apiGet<PrepResult>(prepPath(memberId));
}

/** 처음 고르기·다시 고르기. signal 은 신호에서 왔을 때의 목적. */
export function reselectPrep(memberId: string, signal?: string): Promise<PrepResult> {
  return apiPost<PrepResult>(prepPath(memberId), { signal: signal ?? "" });
}

/** 빼기를 되돌릴 때 원래 자리·이유·결과를 그대로 돌려주는 값(서버 PrepItemState). */
export interface PrepItemRestore {
  position: number;
  reason: string;
  pickedBy: "engine" | "user";
  outcome: string;
  answerNote: string;
}

export function addPrepItem(memberId: string, input: { scenarioId: string; restore?: PrepItemRestore } | { new: NewScenario }): Promise<PrepResult> {
  return apiPost<PrepResult>(`${prepPath(memberId)}/items`, input);
}

/** 빼기. 도우미 apiDelete 는 본문을 쓰지 않으므로 지운 뒤 준비를 다시 읽는다. */
export async function removePrepItem(memberId: string, scenarioId: string): Promise<PrepResult> {
  await apiDelete(`${prepPath(memberId)}/items/${encodeURIComponent(scenarioId)}`);
  return getPrep(memberId);
}

export function replacePrepItem(memberId: string, scenarioId: string, exclude: string[], signal?: string): Promise<PrepResult> {
  return apiPost<PrepResult>(`${prepPath(memberId)}/items/${encodeURIComponent(scenarioId)}/replace`, { exclude, signal: signal ?? "" });
}

/** 면담 예정일 넣기·바꾸기(day "YYYY-MM-DD")·지우기(null). 준비가 없으면 서버가 예정 면담을 만든다. */
export function setPrepSchedule(memberId: string, day: string | null): Promise<PrepResult> {
  return apiPut<PrepResult>(`${prepPath(memberId)}/schedule`, { scheduledAt: day });
}
