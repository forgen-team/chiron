import { apiDelete, apiGet, apiPatch, apiPost } from "./client";

/** 서버 store·work 패키지와 같은 모양. 시간은 집중 시간(O4). */
export interface WorkType { key: string; label: string; archived: boolean }

export type WorkStatus = "planned" | "in_progress" | "done" | "dropped";

export interface WorkItem {
  id: string;
  memberId: string;
  typeKey: string;
  title: string;
  estimateHours: number;
  estimateBy: "me" | "member";
  startedAt: string | null;
  finishedAt: string | null;
  actualHours: number | null;
  status: WorkStatus;
  createdAt: string;
  updatedAt: string;
  /** PR·이슈 링크(https 만) — 화면에 링크로만 보인다. 연동으로 읽지 않는다. */
  externalRef: string | null;
  /** 끝난 지 180일 지나 계산(배분·추정 점검·신호)에서 빠짐. 기록은 남아 있다. */
  calcExcluded: boolean;
}

export interface WorkItemInput {
  memberId?: string;
  typeKey?: string;
  title?: string;
  estimateHours?: number;
  estimateBy?: "me" | "member";
  status?: WorkStatus;
  startedAt?: string;
  finishedAt?: string;
  actualHours?: number;
  /** "" 이면 지움 */
  externalRef?: string;
}

export type InterruptionKind = "incident" | "review_wait" | "leave" | "oncall" | "other";

export interface Interruption {
  id: string;
  memberId: string;
  workItemId: string | null;
  kind: InterruptionKind;
  startsOn: string;
  endsOn: string | null;
  hours: number | null;
  planned: boolean;
  note: string | null;
  createdAt: string;
}

export interface InterruptionInput {
  memberId: string;
  kind: InterruptionKind;
  startsOn: string;
  endsOn?: string;
  hours?: number;
  planned?: boolean;
  note?: string;
}

export interface RecentLoss {
  reviewWaitHours: number;
  incidentHours: number;
  otherHours: number;
  availableHours: number;
  share: number;
  heavy: boolean;
}

export interface MemberAvailability {
  memberId: string;
  name: string;
  focusHoursPerDay: number;
  /** holiday: 공휴일 이름(설정 › 공휴일, 이름 없으면 ""), 아니면 null. */
  days: { date: string; hours: number; workday: boolean; holiday: string | null }[];
  interruptions: Interruption[];
  recent: RecentLoss;
}

export interface SimulateInput {
  workItemId?: string;
  title?: string;
  typeKey?: string;
  estimateHours?: number;
  /** 계산 시작일(달력의 첫날) — 이미 맡은 일은 여기서부터 이어서 한다. */
  start?: string;
  /** 이 일이 시작할 수 있는 첫날. 없거나 start 보다 이르면 start. */
  startOn?: string;
  candidates: string[];
  seed?: number;
  /** '이번엔 끄기' 한 팀원(상태 연결) — 고정하면 forecasts.model_detail 에 disabled 로 남는다. */
  stateOff?: string[];
}

export interface PlanRow {
  memberId: string;
  name: string;
  p50Date: string;
  p90Date: string;
  reasons: string[];
  history: { basis: string; count: number; lowHistory: boolean; teamAverage: boolean; text: string };
  memberView: { text: string; correctedRatio: number | null; reviewedAt: string } | null;
  stateLink: string;
  /** 상태 줄(S6.5-4): bad = 최근 나쁨(범위만 넓힘), stale = 상태 기록 오래됨. */
  state: { kind: "bad" | "stale"; text: string; canTurnOff: boolean; off: boolean } | null;
}

export interface Plan {
  seed: number;
  runs: number;
  start: string;
  task: { workItemId: string | null; title: string; typeKey: string; typeLabel: string; estimateHours: number };
  flowWarnings: { memberId: string; name: string; text: string }[];
  rows: PlanRow[];
  needsCheck: { workItemId: string; title: string; reason: string }[];
  notice: string;
}

export interface Forecast {
  id: string;
  workItemId: string | null;
  memberId: string;
  madeAt: string;
  p50Date: string;
  p90Date: string;
}

export interface Fixed { plan: Plan; workItem: WorkItem; forecast: Forecast }

/** 여러 일을 묶은 배분안. options[o][i] = 안 o 에서 일 i 를 맡을 팀원 id. */
export interface BundleTask { workItemId?: string; title: string; typeKey: string; estimateHours: number; startOn?: string }

/** 새 일은 제목·종류·추정, 기록된 시작 전 일은 id 만(서버가 기록값을 읽는다). startOn = 이 일이 시작할 수 있는 첫날(없으면 묶음의 start). */
export type BundleTaskInput = BundleTask | { workItemId: string; startOn?: string };

export interface BundleInput {
  tasks: BundleTaskInput[];
  options: string[][];
  start?: string;
  seed?: number;
  stateOff?: string[];
}

export interface BundleRow {
  memberId: string;
  name: string;
  p50Date: string;
  p90Date: string;
  tasks: { index: number; title: string; p50Date: string; p90Date: string; history: PlanRow["history"] }[];
  reasons: string[];
  stateLink: string;
  state: PlanRow["state"];
}

/** 배분안 하나: 팀 완료일(회차마다 가장 늦은 사람) + 맡은 사람 이름순. 순위·점수·추천 없음. */
export interface BundleOption { label: string; teamP50Date: string; teamP90Date: string; rows: BundleRow[] }

export interface BundlePlan {
  seed: number;
  runs: number;
  start: string;
  tasks: (BundleTask & { index: number; typeLabel: string })[];
  options: BundleOption[];
  flowWarnings: Plan["flowWarnings"];
  needsCheck: Plan["needsCheck"];
  notice: string;
}

export interface FixedBundle { plan: BundlePlan; option: string; workItems: WorkItem[]; forecasts: Forecast[] }

/** 공휴일(설정): 모든 팀원의 비근무일. */
export interface Holiday { date: string; name: string }

export interface CoverageGroup { typeKey?: string; label: string; n: number; in90: number; in50: number; rate90: number; rate50: number }

export interface Coverage {
  overall: CoverageGroup;
  byType: CoverageGroup[];
  items: { workItemId: string; title: string; typeLabel: string; p05Hours: number; p25Hours: number; p75Hours: number; p95Hours: number; actualHours: number; madeAt: string }[];
  minSample: number;
  smallSample: boolean;
  target90: [number, number];
  target50: [number, number];
  /** 끝난 지 retiredDays 지나 계산에서 뺀 일 수 */
  retired: number;
  retiredDays: number;
}

export interface EstimateReview {
  id: string;
  memberId: string;
  typeKey: string;
  shownRatio: number;
  memberView: string;
  correctedRatio: number | null;
  reviewedAt: string;
}

export interface TypeRatio {
  typeKey: string;
  label: string;
  ratio: number;
  count: number;
  lowHistory: boolean;
  teamAverage: boolean;
  reviews: EstimateReview[];
}

export const workKeys = {
  types: ["work", "types"] as const,
  items: ["work", "items"] as const,
  availability: (from: string) => ["work", "availability", from] as const,
  check: ["work", "check"] as const,
  ratios: (memberId: string) => ["work", "ratios", memberId] as const,
  plan: (input: SimulateInput) => ["work", "plan", input] as const,
  bundle: (input: BundleInput) => ["work", "bundle", input] as const,
  holidays: ["work", "holidays"] as const,
};

const enc = encodeURIComponent;

export async function listWorkTypes(): Promise<WorkType[]> {
  return (await apiGet<{ types: WorkType[] }>("/work/types?archived=1")).types;
}

export function createWorkType(label: string): Promise<WorkType> {
  return apiPost<WorkType>("/work/types", { label });
}

export function updateWorkType(key: string, input: { label?: string; archived?: boolean }): Promise<WorkType> {
  return apiPatch<WorkType>(`/work/types/${enc(key)}`, input);
}

export async function listWorkItems(): Promise<WorkItem[]> {
  return (await apiGet<{ items: WorkItem[] }>("/work/items")).items;
}

export function createWorkItem(input: WorkItemInput): Promise<WorkItem> {
  return apiPost<WorkItem>("/work/items", input);
}

export function updateWorkItem(id: string, input: WorkItemInput): Promise<WorkItem> {
  return apiPatch<WorkItem>(`/work/items/${enc(id)}`, input);
}

/**
 * 지운 일 기록을 되살리는 데 필요한 묶음(일 + 고정한 예측 + 딸린 방해 요인·조치 연결).
 * 서버는 지운 기록을 남기지 않는다 — 되돌리기 토스트가 떠 있는 동안 화면이 들고 있다가 그대로 돌려준다.
 */
export interface WorkItemRestore {
  item: WorkItem;
  forecasts: unknown[];
  interruptionIds: string[];
  interventionIds: string[];
}

export async function deleteWorkItem(id: string): Promise<WorkItemRestore> {
  return (await apiDelete<{ restore: WorkItemRestore }>(`/work/items/${enc(id)}`)).restore;
}

export function restoreWorkItem(restore: WorkItemRestore): Promise<WorkItem> {
  return apiPost<WorkItem>("/work/items/restore", restore);
}

export function createInterruption(input: InterruptionInput): Promise<Interruption> {
  return apiPost<Interruption>("/work/interruptions", input);
}

export function deleteInterruption(id: string): Promise<void> {
  return apiDelete(`/work/interruptions/${enc(id)}`);
}

export async function getAvailability(from: string, days = 14): Promise<MemberAvailability[]> {
  return (await apiGet<{ members: MemberAvailability[] }>(`/work/availability?from=${enc(from)}&days=${days}`)).members;
}

export function simulate(input: SimulateInput): Promise<Plan> {
  return apiPost<Plan>("/work/simulate", input);
}

export function fixPlan(input: SimulateInput, assigneeId: string): Promise<Fixed> {
  return apiPost<Fixed>("/work/fix", { ...input, assigneeId });
}

export function simulateBundle(input: BundleInput): Promise<BundlePlan> {
  return apiPost<BundlePlan>("/work/bundle/simulate", input);
}

export function fixBundle(input: BundleInput, option: string): Promise<FixedBundle> {
  return apiPost<FixedBundle>("/work/bundle/fix", { ...input, option });
}

export async function listHolidays(): Promise<Holiday[]> {
  return (await apiGet<{ holidays: Holiday[] }>("/work/holidays")).holidays;
}

export async function addHoliday(input: Holiday): Promise<Holiday[]> {
  return (await apiPost<{ holidays: Holiday[] }>("/work/holidays", input)).holidays;
}

export function deleteHoliday(date: string): Promise<void> {
  return apiDelete(`/work/holidays/${enc(date)}`);
}

export function getCoverage(): Promise<Coverage> {
  return apiGet<Coverage>("/work/check");
}

export async function getRatios(memberId: string): Promise<TypeRatio[]> {
  return (await apiGet<{ ratios: TypeRatio[] }>(`/work/members/${enc(memberId)}/ratios`)).ratios;
}

export function createEstimateReview(memberId: string, input: { typeKey: string; shownRatio: number; memberView: string; correctedRatio?: number }): Promise<EstimateReview> {
  return apiPost<EstimateReview>(`/work/members/${enc(memberId)}/reviews`, input);
}

/** 가용 시간 탭의 '하루 집중 시간'(members.focus_hours_per_day) 고치기. */
export function updateFocusHours(memberId: string, focusHoursPerDay: number): Promise<unknown> {
  return apiPatch<unknown>(`/members/${enc(memberId)}`, { focusHoursPerDay });
}
