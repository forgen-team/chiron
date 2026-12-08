import { slashDay, kstSlashDay } from "@/src/pages/today/todayFormat";
import type { Candidate } from "@/src/shared/api/meetings";
import type { ReviewCandidate, ReviewList, ReviewStateCandidate } from "@/src/shared/api/review";
import type { CandidateSource } from "@/src/shared/api/signals";
import { t } from "@/src/shared/i18n";

/** 근거 후보 화면의 한 장: 근거 후보 또는 상태 후보. */
export type ReviewItem =
  | { kind: "evidence"; id: string; c: ReviewCandidate }
  | { kind: "state"; id: string; c: ReviewStateCandidate };

/** 출처 이름 — 읽을 때 지금 언어로(그리는 컴포넌트가 useT 를 쓴다). */
export const SOURCE_TEXT: Record<CandidateSource, string> = {
  get meeting() { return t("review.source.meeting"); },
  get slack() { return t("review.source.slack"); },
  get rehearsal() { return t("review.source.practice"); },
  get check() { return t("review.source.check"); },
};

/** 서버 목록 → 한 목록(팀원 이름 → 만든 순). 상태 후보는 면담에서 나온다. */
export function itemsOf(list: ReviewList | undefined): ReviewItem[] {
  if (!list) { return []; }
  const items: ReviewItem[] = [
    ...list.candidates.map((c) => ({ kind: "evidence" as const, id: c.id, c })),
    ...list.stateCandidates.map((c) => ({ kind: "state" as const, id: c.id, c })),
  ];
  return items.sort((a, b) => a.c.memberName.localeCompare(b.c.memberName, "ko") || a.c.createdAt.localeCompare(b.c.createdAt));
}

export function isPending(item: ReviewItem): boolean {
  return item.c.state === "pending";
}

/** 출처 날짜: 면담은 하루 단위 저장값, 슬랙·연습은 시각. */
export function sourceDay(item: ReviewItem): string {
  const at = item.c.sourceAt;
  if (!at) { return ""; }
  const fromMeeting = item.kind === "state" || item.c.sourceKind === "meeting";
  return fromMeeting ? slashDay(at) : kstSlashDay(at);
}

/** "면담 11/20" / "판단 점검 11/24". */
export function sourceText(item: ReviewItem): string {
  const label = item.kind === "state" ? SOURCE_TEXT.meeting : SOURCE_TEXT[item.c.source];
  return [label, sourceDay(item)].filter(Boolean).join(" ");
}

/** 그 팀원 화면 주소. */
export function memberHref(item: ReviewItem): string {
  return `/members/${encodeURIComponent(item.c.memberId)}`;
}

/** 출처 화면 주소 — 면담·연습만 화면이 있다(슬랙 글·판단 점검은 원문 패널로 본다). */
export function sourceHref(item: ReviewItem): string | null {
  const member = memberHref(item);
  if (item.kind === "state") { return `${member}/meetings/${encodeURIComponent(item.c.meetingId)}`; }
  if (item.c.sourceKind === "meeting") { return `${member}/meetings/${encodeURIComponent(item.c.sourceId)}`; }
  if (item.c.sourceKind === "rehearsal") { return `${member}/practice/${encodeURIComponent(item.c.sourceId)}`; }
  return null;
}

/** 판단 결과를 목록 캐시에 반영(출처 종류·팀원 같은 화면 필드는 그대로 — 서버 응답의 sourceKind 는 rehearsal_outcome 일 수 있다). */
export function patchEvidence(list: ReviewList | undefined, id: string, updated: Candidate): ReviewList | undefined {
  if (!list) { return list; }
  return {
    ...list,
    candidates: list.candidates.map((c) => (c.id === id
      ? { ...c, state: updated.state, decidedAt: updated.decidedAt, payload: updated.payload ?? c.payload }
      : c)),
  };
}

export function patchState(list: ReviewList | undefined, id: string, state: ReviewStateCandidate["state"]): ReviewList | undefined {
  if (!list) { return list; }
  return { ...list, stateCandidates: list.stateCandidates.map((c) => (c.id === id ? { ...c, state } : c)) };
}

/** 원문에서 인용 자리: 저장된 위치가 맞으면 그대로, 아니면 처음 나오는 곳. 못 찾으면 null. */
export function quoteRange(text: string, quote: string, start?: number, end?: number): [number, number] | null {
  if (start !== undefined && end !== undefined && end > start && text.slice(start, end) === quote) { return [start, end]; }
  const at = quote ? text.indexOf(quote) : -1;
  return at < 0 ? null : [at, at + quote.length];
}
