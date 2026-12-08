import type { MeetingTalk, Topic, TopicKind } from "@/src/shared/api/meetingTalk";
import { topicCheckKey } from "@/src/shared/api/meetingTalk";
import { t, type MessageKey } from "@/src/shared/i18n";
import type { SourceMarkKind } from "@/src/shared/ui/SourceMark";
import { shortDay } from "./meetingSteps";

/** 출처 점: 내가 더한 줄(l)도 1:1 점(m)으로 — 시안의 "내가 더함" 줄과 같다. */
export function topicMark(topic: Topic): SourceMarkKind {
  return topic.source === "l" ? "m" : topic.source;
}

/** 이야기할 것의 근거 한 줄(종류마다). */
export function topicWhy(topic: Topic): string {
  const ref = topic.ref ?? "";
  switch (topic.kind) {
    case "review_waiting":
      return topic.place ? t("meetings.oo.why.review_waiting_in", { ref, place: topic.place }) : t("meetings.oo.why.review_waiting", { ref });
    case "jira_moved": return t("meetings.oo.why.jira_moved", { ref, state: topic.state ?? "—" });
    case "lately": return t("meetings.oo.why.lately");
    default: return t("meetings.oo.why.note");
  }
}

const HOW: Partial<Record<TopicKind, MessageKey>> = {
  review_waiting: "meetings.oo.how.review_waiting",
  jira_moved: "meetings.oo.how.jira_moved",
  lately: "meetings.oo.how.lately",
};

/** 꺼내는 법 한 줄(채운 줄만, 적은 줄은 없음). */
export function topicHow(topic: Topic): string | null {
  const key = HOW[topic.kind];
  return key ? t(key) : null;
}

/** 팀원 안건 줄의 출처 한 줄: 넘어온 줄은 "{날짜} 1:1 에서 넘어옴", 아니면 미리 들은 것. */
export function memberTopicFrom(topic: Topic): string {
  if (!topic.fromMeetingId) { return t("meetings.oo.told"); }
  return topic.fromDay ? t("meetings.oo.carried_from", { day: shortDay(topic.fromDay) }) : t("meetings.oo.carried");
}

/** 안건(진행의 체크 목록): 팀원 안건 → 이야기할 것, 뺀 줄은 없다. */
export function agendaTopics(topics: readonly Topic[]): Topic[] {
  const live = topics.filter((x) => !x.removed);
  return [...live.filter((x) => x.section === "member"), ...live.filter((x) => x.section === "talk")];
}

export function isChecked(talk: Pick<MeetingTalk, "checks">, topic: Topic): boolean {
  return talk.checks.includes(topicCheckKey(topic.id));
}

/** 다음 1:1 로 넘어가는 줄: 사람이 적은 줄(팀원 안건·내가 더함) 중 빼지 않고 체크 안 한 것 — 서버가 마치기 때 옮긴 것과 같다. */
export function carryTopics(talk: Pick<MeetingTalk, "topics" | "checks">): Topic[] {
  return agendaTopics(talk.topics).filter((x) => x.kind === "note" && !isChecked(talk, x));
}

/** 함께 보는 메모의 줄(빈 줄·앞의 "- "·"• " 를 뺀 것). */
export function noteLines(note: string): string[] {
  return note.split("\n").map((line) => line.replace(/^\s*[-•]\s*/, "").trim()).filter(Boolean);
}

/**
 * 팀원에게 보낼 정리: 인사 · 함께 보는 메모 줄 · 이번 1:1 의 약속 · 다음에 이어서. 함께 보는 메모(rawNote)만 쓴다 — 나만 보는 메모는 받지도 않는다.
 */
export function recapText(sharedNote: string, carry: readonly Topic[], promiseLines: readonly string[] = []): string {
  const lines = [t("meetings.oo.recap_thanks"), ...noteLines(sharedNote).map((line) => `- ${line}`), ...promiseLines];
  if (carry.length > 0) { lines.push(t("meetings.oo.recap_next", { list: carry.map((x) => x.text).join(" / ") })); }
  return lines.join("\n");
}
