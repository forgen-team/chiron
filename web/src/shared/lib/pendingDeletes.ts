/**
 * 되돌리기를 기다리는 팀원 삭제(useDeleteMember). 서버에서 지우기 전 10초 동안 이 목록의 팀원은 앱 어디에도 보이지 않는다 —
 * 팀원 목록·오늘·근거 후보·⌘K·섹션 배지가 이 목록을 빼고 그린다(listMembers·getToday·listReviewCandidates 가 거른다).
 * localStorage 에 둬서 같은 앱의 다른 탭과도 공유하고(storage 이벤트), 다시 열었을 때 지우기를 끝냈는지 확인한다(recover).
 * 서버에는 아무것도 남기지 않는다(삭제는 흔적 없이 — internal/principles). 저장되는 것은 팀원 id·이름·시각뿐, 이 브라우저 안.
 */
export interface PendingDelete {
  id: string;
  name: string;
  /** 확인한 시각(ms) */
  at: number;
}

const KEY = "chiron.pendingDeletes";
const listeners = new Set<() => void>();
let memory: PendingDelete[] = [];

function read(): PendingDelete[] {
  try {
    const raw = JSON.parse(window.localStorage.getItem(KEY) ?? "[]") as unknown;
    if (!Array.isArray(raw)) { return []; }
    return raw.filter((e): e is PendingDelete => typeof e?.id === "string" && typeof e?.name === "string" && typeof e?.at === "number");
  } catch (error) {
    // 저장소가 막혔으면(사생활 보호 창) 이 탭 안에서만 기억한다
    console.warn("chiron: could not read the pending deletes", error);
    return memory;
  }
}

function write(list: PendingDelete[]) {
  memory = list;
  try {
    if (list.length) { window.localStorage.setItem(KEY, JSON.stringify(list)); } else { window.localStorage.removeItem(KEY); }
  } catch (error) {
    console.warn("chiron: could not save the pending deletes", error);
  }
  for (const l of [...listeners]) { l(); }
}

export function pendingDeletes(): PendingDelete[] {
  return read();
}

export function isPendingDelete(id: string): boolean {
  return read().some((e) => e.id === id);
}

export function addPendingDelete(entry: PendingDelete) {
  write([...read().filter((e) => e.id !== entry.id), entry]);
}

export function removePendingDelete(id: string) {
  write(read().filter((e) => e.id !== id));
}

/** 바뀔 때(이 탭, 다른 탭) 알림. 해제 함수를 돌려준다. */
export function onPendingDeletesChange(listener: () => void): () => void {
  listeners.add(listener);
  const onStorage = (e: StorageEvent) => { if (e.key === KEY || e.key === null) { listener(); } };
  window.addEventListener("storage", onStorage);
  return () => { listeners.delete(listener); window.removeEventListener("storage", onStorage); };
}

/** 대기 중인 팀원을 뺀 목록(memberId 를 가진 행). */
export function withoutPending<T extends { memberId: string }>(rows: T[] | null | undefined): T[] {
  const ids = new Set(read().map((e) => e.id));
  return (rows ?? []).filter((r) => !ids.has(r.memberId));
}

/**
 * 되돌리기 토스트를 띄운 탭이 "아직 기다리는 중"이라고 남기는 신호(팀원 id → 마지막 시각 ms).
 * 토스트는 마우스·포커스 동안 멈추므로 대기가 20초(RECOVER_AFTER_MS)를 넘을 수 있다 — 다른 탭의 PendingDeleteWatcher 가
 * 이 신호가 살아 있는 동안에는 "지우지 못했어요"로 판정해 숨김을 풀지 않게 한다. 숨김 목록(KEY)과 다른 키라
 * 신호를 남겨도 다른 탭이 목록을 다시 읽지 않는다.
 */
const ALIVE_KEY = "chiron.pendingDeletes.alive";

function readAlive(): Record<string, number> {
  try {
    const raw = JSON.parse(window.localStorage.getItem(ALIVE_KEY) ?? "{}") as unknown;
    return raw && typeof raw === "object" && !Array.isArray(raw) ? (raw as Record<string, number>) : {};
  } catch (error) {
    console.warn("chiron: could not read the pending delete heartbeats", error);
    return {};
  }
}

function writeAlive(map: Record<string, number>) {
  try {
    if (Object.keys(map).length) { window.localStorage.setItem(ALIVE_KEY, JSON.stringify(map)); } else { window.localStorage.removeItem(ALIVE_KEY); }
  } catch (error) {
    console.warn("chiron: could not save the pending delete heartbeats", error);
  }
}

export function markPendingAlive(id: string, now = Date.now()) {
  writeAlive({ ...readAlive(), [id]: now });
}

export function clearPendingAlive(id: string) {
  const { [id]: _gone, ...rest } = readAlive();
  writeAlive(rest);
}

/** 어느 탭이 within ms 안에 "아직 기다리는 중"이라고 남겼나 */
export function isPendingAlive(id: string, within: number, now = Date.now()): boolean {
  const at = readAlive()[id];
  return typeof at === "number" && now - at < within;
}
