import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "./client";
import { parseActivity, type ActivityItem } from "./activity";
import type { Meeting } from "./meetings";

// ⑤ 1:1 준비 → 진행 → 후속(025): 이야깃거리(팀원 안건·이야기할 것) · 안건 체크 · 나만 보는 메모 · 그 사이 활동 · 마치기.
// 함께 보는 메모는 면담 기록(rawNote, PATCH /meetings/{mid})이고 여기에 없다. 나만 보는 메모는 이 화면 밖으로 나가지 않는다.

/** member = 팀원 안건, talk = 이야기할 것 */
export type TopicSection = "member" | "talk";
/** s 슬랙 · g GitHub · j Jira · m 팀원(1:1) · l 리드(내가 더함) */
export type TopicSource = "s" | "g" | "j" | "m" | "l";
/** note = 사람이 적은 줄, 그 밖은 활동·요즘 변화에서 채운 줄 */
export type TopicKind = "note" | "review_waiting" | "jira_moved" | "lately";

export interface Topic {
  id: string;
  section: TopicSection;
  source: TopicSource;
  kind: TopicKind;
  text: string;
  /** PAY-412 · #2231 */
  ref: string | null;
  /** 저장소·Jira 프로젝트 */
  place: string | null;
  state: string | null;
  url: string | null;
  /** 넘어온 줄이면 처음 적은 1:1 */
  fromMeetingId: string | null;
  /** 넘어온 1:1 의 날짜 */
  fromDay: string | null;
  removed: boolean;
}

export interface MeetingTalk {
  meetingId: string;
  status: Meeting["status"];
  /** 지난 1:1 날짜(없으면 null — 지난 30일) */
  since: string | null;
  filled: { slack: number; github: number; jira: number };
  sources: { slack: boolean; github: boolean; jira: boolean };
  gaps: string[];
  sinceItems: ActivityItem[];
  topics: Topic[];
  /** topic:<id> | q:<scenarioId> */
  checks: string[];
  privateNote: string | null;
}

export interface MeetingFinish {
  meeting: Meeting;
  nextMeetingId: string;
  /** 다음 1:1 로 옮긴 줄 수 */
  carried: number;
}

export const talkKeys = {
  one: (meetingId: string) => ["meeting", meetingId, "talk"] as const,
};

/** 안건 체크 키(이야깃거리 한 줄). */
export const topicCheckKey = (topicId: string) => `topic:${topicId}`;
export const promiseCheckKey = (promiseId: string) => `promise:${promiseId}`;

const enc = encodeURIComponent;

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;
const str = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const num = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) ? v : 0);
const SOURCES = new Set<TopicSource>(["s", "g", "j", "m", "l"]);
const KINDS = new Set<TopicKind>(["note", "review_waiting", "jira_moved", "lately"]);

/** 한 줄: 모르는 출처·종류·칸이면 버린다(그릴 문구가 없다). */
export function parseTopic(raw: unknown): Topic | null {
  if (!isObj(raw)) { return null; }
  const id = str(raw.id);
  const text = str(raw.text);
  if (!id || !text || (raw.section !== "member" && raw.section !== "talk")) { return null; }
  if (!SOURCES.has(raw.source as TopicSource) || !KINDS.has(raw.kind as TopicKind)) { return null; }
  return {
    id, section: raw.section, source: raw.source as TopicSource, kind: raw.kind as TopicKind, text,
    ref: str(raw.ref), place: str(raw.place), state: str(raw.state), url: str(raw.url),
    fromMeetingId: str(raw.fromMeetingId), fromDay: str(raw.fromDay), removed: raw.removed === true,
  };
}

export function parseTalk(raw: unknown): MeetingTalk {
  const r = isObj(raw) ? raw : {};
  const filled = isObj(r.filled) ? r.filled : {};
  // 그 사이 활동은 ④ 의 활동 줄과 같은 모양 — 같은 검사를 쓴다.
  const activity = parseActivity({ items: r.sinceItems, sources: r.sources, gaps: r.gaps });
  return {
    meetingId: str(r.meetingId) ?? "",
    status: (str(r.status) ?? "planned") as Meeting["status"],
    since: str(r.since),
    filled: { slack: num(filled.slack), github: num(filled.github), jira: num(filled.jira) },
    sources: activity.sources,
    gaps: activity.gaps,
    sinceItems: activity.items,
    topics: (Array.isArray(r.topics) ? r.topics : []).flatMap((t) => parseTopic(t) ?? []),
    checks: Array.isArray(r.checks) ? r.checks.filter((c): c is string => typeof c === "string") : [],
    privateNote: str(r.privateNote),
  };
}

export async function getTalk(meetingId: string): Promise<MeetingTalk> {
  return parseTalk(await apiGet<unknown>(`/meetings/${enc(meetingId)}/talk`));
}

/** 팀원 안건(member) 또는 이야기할 것(talk) 한 줄 더하기. */
export async function addTopic(meetingId: string, section: TopicSection, text: string): Promise<Topic> {
  const topic = parseTopic(await apiPost<unknown>(`/meetings/${enc(meetingId)}/talk/items`, { section, text }));
  if (!topic) { throw new Error("bad topic"); }
  return topic;
}

/** 빼기(removed=true)·되돌리기(false). 적은 줄은 빼면 서버가 지운다. */
export function setTopicRemoved(meetingId: string, topicId: string, removed: boolean): Promise<void> {
  return apiPatch<void>(`/meetings/${enc(meetingId)}/talk/items/${enc(topicId)}`, { removed });
}

export function setAgendaCheck(meetingId: string, key: string, checked: boolean): Promise<void> {
  // ":" 는 그대로 둔다 — 서버(chi)는 %3A 를 풀지 않고 키로 읽는다(topic%3A… 은 잘못된 키).
  const path = `/meetings/${enc(meetingId)}/talk/checks/${key.split(":").map((part) => enc(part)).join(":")}`;
  return checked ? apiPut<void>(path, {}) : apiDelete(path);
}

/** 나만 보는 메모(빈 글 = 없음). AI·정리·근거 어디에도 쓰이지 않는다. */
export function setPrivateNote(meetingId: string, note: string): Promise<void> {
  return apiPut<void>(`/meetings/${enc(meetingId)}/private-note`, { note });
}

/** 1:1 마치기: planned → held, 체크 안 한 적은 줄은 다음 1:1 로. */
export function finishMeeting(meetingId: string, input: { heldAt?: string; nextDay?: string }): Promise<MeetingFinish> {
  return apiPost<MeetingFinish>(`/meetings/${enc(meetingId)}/finish`, input);
}
