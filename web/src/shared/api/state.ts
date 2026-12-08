import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "./client";

/** 서버 store.StateCheck 와 같은 모양(state_checks). level null = '모름'. */
export type BasisMode = "said" | "did";
export type StateSource = "meeting" | "observation" | "manual" | "candidate";

export interface StateCheck {
  id: string;
  memberId: string;
  axisKey: string;
  observedAt: string;
  level: number | null;
  basisNote: string;
  basisMode: BasisMode;
  sourceKind: StateSource;
  sourceId: string | null;
  candidateId: string | null;
  supersedesId: string | null;
  overrideReason: string | null;
  excludedAt: string | null;
  excludeReason: string | null;
  createdAt: string;
}

export interface CurrentState {
  checkId: string;
  level: number | null;
  observedAt: string;
  basisNote: string;
  basisMode: BasisMode;
  ageDays: number;
  stale: boolean;
}

export interface StateAxis {
  key: string;
  label: string;
  description: string;
  scaleLow: string | null;
  scaleHigh: string | null;
  badDirection: "high" | "low" | null;
  current: CurrentState | null;
}

export interface StateCandidate {
  id: string;
  memberId: string;
  axisKey: string;
  sourceKind: string;
  sourceId: string;
  quote: string;
  quoteKind: "self_report" | "user_assessment";
  statedLevel: number | null;
  state: "pending" | "confirmed" | "discarded";
}

export interface MemberState {
  axes: StateAxis[];
  checks: StateCheck[];
  candidates: StateCandidate[];
  recencyDays: number;
}

export interface CheckValue { axisKey: string; level: number | null; basisNote: string; basisMode: BasisMode }

export interface ChecksInput {
  observedAt: string;
  sourceKind: Exclude<StateSource, "candidate">;
  sourceId?: string;
  checks: CheckValue[];
}

export interface TimelinePoint { checkId: string; at: string; level: number }
export interface TimelineSegment { points: TimelinePoint[]; ewma: { at: string; value: number }[] }
export interface TimelineSeries { axis: string; label: string; segments: TimelineSegment[]; unknown: TimelinePoint[]; trendLine: boolean }
export interface TimelineEvent { kind: "evidence" | "interruption" | "work_over_p90" | "intervention" | "meeting"; id: string; from: string; to: string; text: string; axisKey?: string }
export interface TimelineTurn { axis: string; at: string; kind: "step" | "ewma"; text: string; linked: TimelineEvent[] }
export interface Timeline { from: string; to: string; series: TimelineSeries[]; turns: TimelineTurn[]; events: TimelineEvent[]; notice: string }

export type InterventionKind = "reduce_load" | "role_change" | "praise_public" | "praise_private" | "meeting" | "rest" | "support" | "other";

export interface Intervention {
  id: string;
  memberId: string;
  kind: InterventionKind;
  summary: string;
  reason: string | null;
  startedOn: string;
  endedOn: string | null;
  reflection: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface InterventionInput {
  kind?: InterventionKind;
  summary?: string;
  reason?: string;
  startedOn?: string;
  endedOn?: string;
  reflection?: string;
}

export interface Windows { before: number; after: number; later: number }
export interface ComparisonCell { values: number[]; unknown: number; count: number }
export interface Comparison {
  windows: Windows;
  periods: { label: string; from: string; to: string }[];
  rows: { axis: string; label: string; cells: ComparisonCell[] }[];
  shortAxes: string[];
  shortText: string;
  otherEvents: TimelineEvent[];
  notice: string;
}

export const stateKeys = {
  member: (id: string) => ["state", id] as const,
  timeline: (id: string, weeks: number) => ["state", id, "timeline", weeks] as const,
  interventions: (id: string) => ["state", id, "interventions"] as const,
  intervention: (aid: string, w: Windows) => ["intervention", aid, w] as const,
};

const enc = encodeURIComponent;

export function getMemberState(memberId: string): Promise<MemberState> {
  return apiGet<MemberState>(`/members/${enc(memberId)}/state`);
}

export async function createChecks(memberId: string, input: ChecksInput): Promise<StateCheck[]> {
  return (await apiPost<{ checks: StateCheck[] }>(`/members/${enc(memberId)}/state/checks`, input)).checks;
}

export function overrideCheck(id: string, input: { level: number | null; basisNote: string; basisMode: BasisMode; reason: string }): Promise<StateCheck> {
  return apiPost<StateCheck>(`/state-checks/${enc(id)}/override`, input);
}

export function setCheckExcluded(id: string, excluded: boolean, reason?: string): Promise<StateCheck> {
  return apiPatch<StateCheck>(`/state-checks/${enc(id)}`, { excluded, reason });
}

/** level null = 모름(상태 체크 수동 입력의 '모름'과 같다). */
export function confirmCandidate(id: string, input: { level: number | null; basisNote: string; basisMode: BasisMode }): Promise<StateCheck> {
  return apiPost<StateCheck>(`/state-candidates/${enc(id)}/confirm`, input);
}

export function discardCandidate(id: string): Promise<StateCandidate> {
  return apiPost<StateCandidate>(`/state-candidates/${enc(id)}/discard`, {});
}

/** 확정·버림을 대기로 되돌린다. 확정이었으면 서버가 그 후보로 만든 체크를 지운다(이미 고친 체크는 400). */
export function undoStateCandidate(id: string): Promise<StateCandidate> {
  return apiPost<StateCandidate>(`/state-candidates/${enc(id)}/undo`, {});
}

export function getTimeline(memberId: string, weeks: number): Promise<Timeline> {
  return apiGet<Timeline>(`/members/${enc(memberId)}/state/timeline?weeks=${weeks}`);
}

export async function listInterventions(memberId: string): Promise<Intervention[]> {
  return (await apiGet<{ interventions: Intervention[] }>(`/members/${enc(memberId)}/interventions`)).interventions;
}

export function createIntervention(memberId: string, input: InterventionInput): Promise<Intervention> {
  return apiPost<Intervention>(`/members/${enc(memberId)}/interventions`, input);
}

export function getIntervention(aid: string, w: Windows): Promise<{ intervention: Intervention; comparison: Comparison }> {
  return apiGet(`/interventions/${enc(aid)}?before=${w.before}&after=${w.after}&later=${w.later}`);
}

export function updateIntervention(aid: string, input: InterventionInput): Promise<Intervention> {
  return apiPatch<Intervention>(`/interventions/${enc(aid)}`, input);
}

export function deleteIntervention(aid: string): Promise<void> {
  return apiDelete(`/interventions/${enc(aid)}`);
}

/* 설정 › 신호 민감도·축 가중치 (S6.5-3, S6.5-4) */

export type Preset = "sensitive" | "normal" | "insensitive";

/** percent: 평소보다 몇 % 줄면/짧아지면(정수, tone_shorter·tone_plainer·posts_drop). late_night·weekend 는 문턱 없음(고정 기준). */
export interface RuleParams { count?: number; window?: number; factor?: number; step?: number; max_gap_days?: number; n?: number; days?: number; percent?: number }

export interface RuleRow {
  ruleKey: string;
  memberId: string | null;
  memberName: string | null;
  enabled: boolean;
  params: RuleParams;
  reason: string | null;
  updatedAt: string | null;
}

export interface SignalSettings {
  preset: Preset | "custom";
  base: RuleRow[];
  overrides: RuleRow[];
  stateLink: { enabled: boolean; sigmaFactor: number };
}

export interface SignalPreview { Rule: string; MemberID: string; Title: string; Basis: string[]; NextStep: string }

export type GradeKey = "G1" | "G2" | "G3" | "G4" | "G5";

export interface WeightRow {
  axisKey: string;
  memberId: string | null;
  memberName: string | null;
  importance: number | null;
  gradeWeights: Partial<Record<GradeKey, number>> | null;
  updatedAt: string;
}

export interface WeightSettings { defaultGradeWeights: Record<GradeKey, number>; rows: WeightRow[]; stateRecencyDays: number }

export const tuningKeys = {
  signals: ["settings", "signals"] as const,
  preview: (memberId: string) => ["settings", "signals", "preview", memberId] as const,
  weights: ["settings", "weights"] as const,
};

export function getSignalSettings(): Promise<SignalSettings> {
  return apiGet<SignalSettings>("/settings/signals");
}

export function applyPreset(preset: Preset, reason: string): Promise<SignalSettings> {
  return apiPost<SignalSettings>("/settings/signals/preset", { preset, reason });
}

export function setRule(ruleKey: string, input: { memberId?: string; enabled: boolean; params: RuleParams; reason: string }): Promise<SignalSettings> {
  return apiPut<SignalSettings>(`/settings/signals/rules/${enc(ruleKey)}`, input);
}

export function deleteOverride(ruleKey: string, memberId: string): Promise<void> {
  return apiDelete(`/settings/signals/rules/${enc(ruleKey)}?member=${enc(memberId)}`);
}

export function setStateLink(input: { enabled: boolean; sigmaFactor: number; reason: string }): Promise<unknown> {
  return apiPut("/settings/signals/state-link", input);
}

export async function previewSignals(memberId: string): Promise<SignalPreview[]> {
  return (await apiGet<{ signals: SignalPreview[] }>(`/settings/signals/preview?member=${enc(memberId)}`)).signals;
}

export function getWeights(): Promise<WeightSettings> {
  return apiGet<WeightSettings>("/settings/weights");
}

export function setWeight(axisKey: string, input: { memberId?: string; importance?: number; gradeWeights?: Partial<Record<GradeKey, number>>; reason: string }): Promise<WeightSettings> {
  return apiPut<WeightSettings>(`/settings/weights/${enc(axisKey)}`, input);
}

export function deleteWeight(axisKey: string, memberId: string | null): Promise<void> {
  return apiDelete(`/settings/weights/${enc(axisKey)}${memberId ? `?member=${enc(memberId)}` : ""}`);
}

export function resetWeights(): Promise<WeightSettings> {
  return apiPost<WeightSettings>("/settings/weights/reset", {});
}

export function setStateRecency(days: number, reason: string): Promise<WeightSettings> {
  return apiPut<WeightSettings>("/settings/weights/state-recency", { days, reason });
}
