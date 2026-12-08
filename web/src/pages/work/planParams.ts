import type { BundleInput, BundleTaskInput, SimulateInput } from "@/src/shared/api/work";

/**
 * 계획 탭 입력은 주소(`/work?tab=plan&…`)에 남긴다: 같은 주소 = 같은 시드 = 같은 결과.
 * - 일 i: w{i}(기록된 시작 전 일 id — 제목·종류·추정은 기록값) 또는 t{i}(제목)·k{i}(종류)·e{i}(추정)
 * - 일 i 의 시작일: s{i}(없으면 start). start 는 계산의 첫날(= 일마다 시작일 중 가장 이른 날) — 옛 주소(start 만)도 그대로 열린다
 * - c: 맡을 수 있는 사람 id(쉼표) · seed · off: 이번엔 상태 연결을 끈 팀원(쉼표)
 * - 일이 2개 이상이면 안 pa·pb·pc: 일 순서대로 맡을 팀원 id(쉼표) — 안 비교
 * - fixed: 고정을 마친 대상(일 하나면 팀원 id, 2개 이상이면 안 이름)
 */
export interface JobDraft {
  /** 기록된 시작 전 일 id("" = 새 일). */
  item: string;
  title: string;
  type: string;
  est: string;
  /** 이 일이 시작할 수 있는 첫날 "2026-12-01"("" = 아직 안 고름). */
  start: string;
}

export interface PlanDraft {
  jobs: JobDraft[];
  /** options[o][i] = 안 o 에서 일 i 를 맡을 팀원 id("" = 아직 안 고름). 일이 하나면 쓰지 않는다. */
  options: string[][];
  candidates: string[];
  /** 주소의 start(계산의 첫날). 일마다 시작일이 없는 옛 주소의 기본값. */
  start: string;
}

/** [제안값] 서버 work.MaxBundleTasks·MaxBundleOptions 와 같은 값. */
export const MAX_JOBS = 10;
export const OPTION_LABELS = ["A", "B", "C"] as const;
const OPTION_KEYS = ["pa", "pb", "pc"] as const;

/** 주소의 시드는 서버 상한(2^53 − 1) 안의 정수만. */
export const MAX_SEED = Number.MAX_SAFE_INTEGER;

export function newSeed(): number {
  return Math.floor(Math.random() * MAX_SEED);
}

export const blankJob = (type = "", start = ""): JobDraft => ({ item: "", title: "", type, est: "", start });

export function draftFrom(params: URLSearchParams): PlanDraft {
  const jobs: JobDraft[] = [];
  const start = params.get("start") ?? "";
  for (let i = 0; i < MAX_JOBS && (params.has(`t${i}`) || params.has(`w${i}`)); i++) {
    jobs.push({ item: params.get(`w${i}`) ?? "", title: params.get(`t${i}`) ?? "", type: params.get(`k${i}`) ?? "", est: params.get(`e${i}`) ?? "",
      start: params.get(`s${i}`) ?? start });
  }
  const options: string[][] = [];
  for (const key of OPTION_KEYS) {
    const raw = params.get(key);
    if (raw === null) { break; }
    const ids = raw.split(",");
    options.push(jobs.map((_, i) => ids[i] ?? ""));
  }
  const c = params.get("c");
  return { jobs, options, candidates: c ? c.split(",").filter(Boolean) : [], start };
}

/** 계산의 첫날: 주소의 start, 없으면 일마다 시작일 중 가장 이른 날("" = 없음). */
function calendarStart(d: PlanDraft): string {
  return d.start || d.jobs.map((j) => j.start).filter(Boolean).sort()[0] || "";
}

/** 이 일의 시작일이 계산의 첫날보다 늦을 때만 보낸다(같거나 이르면 서버 결과가 같다 — 옛 요청과 같은 본문). */
function startOnOf(job: JobDraft, start: string): { startOn: string } | Record<string, never> {
  return job.start && start && job.start > start ? { startOn: job.start } : {};
}

/** 돌릴 입력: 일마다 사람별 범위(singles) + 일이 2개 이상이면 안 비교(bundle). */
export interface PlanRun {
  singles: SimulateInput[];
  bundle: BundleInput | null;
  seed: number;
}

/** 시뮬레이션을 돌릴 만큼 주소가 찼으면 입력, 아니면 null. */
export function runFrom(params: URLSearchParams): PlanRun | null {
  const d = draftFrom(params);
  const seed = Number(params.get("seed"));
  if (!params.get("seed") || !Number.isSafeInteger(seed) || seed < 0) { return null; }
  if (d.jobs.length === 0 || d.candidates.length === 0) { return null; }
  const fresh = d.jobs.filter((j) => !j.item);
  if (fresh.some((j) => !j.title.trim() || !j.type || !(Number(j.est) > 0))) { return null; }
  const off = (params.get("off") ?? "").split(",").filter(Boolean);
  const start = calendarStart(d);
  const common = { candidates: d.candidates, seed, start: start || undefined, stateOff: off.length ? off : undefined };
  const singles: SimulateInput[] = d.jobs.map((j) => (j.item
    ? { ...common, workItemId: j.item, ...startOnOf(j, start) }
    : { ...common, title: j.title.trim(), typeKey: j.type, estimateHours: Number(j.est), ...startOnOf(j, start) }));
  if (d.jobs.length === 1) { return { singles, bundle: null, seed }; }
  if (d.options.length < 2 || d.options.some((o) => o.some((id) => !id))) { return null; }
  const tasks: BundleTaskInput[] = d.jobs.map((j) => (j.item
    ? { workItemId: j.item, ...startOnOf(j, start) }
    : { title: j.title.trim(), typeKey: j.type, estimateHours: Number(j.est), ...startOnOf(j, start) }));
  return { singles, bundle: { tasks, options: d.options, seed, start: start || undefined, stateOff: off.length ? off : undefined }, seed };
}

/** 입력 → 주소 검색값(새 시드 포함). 지운 일·안의 키는 비우고, 이전 고정·끄기 표시도 비운다. start = 일마다 시작일 중 가장 이른 날, s{i} 는 그보다 늦은 일만. */
export function paramsFor(d: PlanDraft, seed: number): Record<string, string | null> {
  const first = d.jobs.map((j) => j.start).filter(Boolean).sort()[0] ?? d.start;
  const out: Record<string, string | null> = { start: first || null, c: d.candidates.join(",") || null, seed: String(seed), fixed: null, off: null };
  for (let i = 0; i < MAX_JOBS; i++) {
    const j = d.jobs[i];
    const fresh = j && !j.item;
    out[`w${i}`] = j?.item ? j.item : null;
    out[`t${i}`] = fresh ? j.title : null;
    out[`k${i}`] = fresh ? j.type : null;
    out[`e${i}`] = fresh ? j.est : null;
    out[`s${i}`] = j?.start && j.start !== first ? j.start : null;
  }
  const many = d.jobs.length > 1;
  OPTION_KEYS.forEach((key, o) => { out[key] = many && d.options[o] ? d.options[o].slice(0, d.jobs.length).join(",") : null; });
  return out;
}
