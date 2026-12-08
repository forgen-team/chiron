import { afterEach, describe, expect, it, vi } from "vitest";
import { stubApi } from "@/src/test-utils/fakeApi";
import {
  addTopic, finishMeeting, getTalk, parseTalk, setAgendaCheck, setPrivateNote, setTopicRemoved, topicCheckKey,
} from "../meetingTalk";

afterEach(() => { vi.unstubAllGlobals(); });

const TOPIC = {
  id: "t1", section: "talk", source: "g", kind: "review_waiting", text: "멱등 키로 재시도", ref: "#2231", place: "team/pay", state: "open",
  url: "https://example.test/pr/2231", fromMeetingId: null, fromDay: null, removed: false,
};

describe("parseTalk", () => {
  it("keeps known topics, reads since items like activity lines and fills missing parts", () => {
    const talk = parseTalk({
      meetingId: "mt1", status: "planned", since: "2026-11-20", filled: { slack: 12, github: 3 },
      sources: { slack: true, github: true, jira: false }, gaps: ["dm", 7],
      sinceItems: [{ source: "g", kind: "pr_merged", key: "#2207", title: "환불 재시도", at: "2026-11-26T01:00:00.000Z" }, { source: "x", at: "2026-11-27T00:00:00Z" }],
      topics: [TOPIC, { ...TOPIC, id: "t2", source: "q" }, { ...TOPIC, id: "t3", section: "other" }, { id: "t4", section: "member", source: "m", kind: "note", text: "휴가 계획", fromMeetingId: "mt0", fromDay: "2026-11-20" }],
      checks: ["topic:t1", 3],
      privateNote: "",
    });
    expect(talk.filled).toEqual({ slack: 12, github: 3, jira: 0 });
    expect(talk.gaps).toEqual(["dm"]);
    expect(talk.sinceItems.map((i) => i.key)).toEqual(["#2207"]);
    expect(talk.topics.map((x) => x.id)).toEqual(["t1", "t4"]);
    expect(talk.topics[1]).toMatchObject({ section: "member", fromMeetingId: "mt0", fromDay: "2026-11-20", ref: null, removed: false });
    expect(talk.checks).toEqual(["topic:t1"]);
    expect(talk.privateNote).toBeNull();
  });

  it("an odd answer is an empty talk", () => {
    expect(parseTalk(null)).toMatchObject({ topics: [], checks: [], sinceItems: [], gaps: [], since: null, privateNote: null });
  });
});

describe("talk requests", () => {
  it("calls the talk endpoints with the right methods and bodies", async () => {
    const calls: [string, unknown][] = [];
    const log = (key: string) => (b: unknown) => { calls.push([key, b]); return undefined; };
    stubApi({
      "GET /meetings/mt1/talk": () => ({ meetingId: "mt1", topics: [TOPIC] }),
      "POST /meetings/mt1/talk/items": (b) => { calls.push(["add", b]); return { ...TOPIC, id: "t9", section: "member", source: "m", kind: "note", text: "휴가" }; },
      "PATCH /meetings/mt1/talk/items/t1": log("patch"),
      "PUT /meetings/mt1/talk/checks/topic:t1": log("check"),
      "DELETE /meetings/mt1/talk/checks/topic:t1": log("uncheck"),
      "PUT /meetings/mt1/private-note": log("private"),
      "POST /meetings/mt1/finish": (b) => { calls.push(["finish", b]); return { meeting: { id: "mt1", status: "held" }, nextMeetingId: "mt2", carried: 1 }; },
    });
    expect((await getTalk("mt1")).topics).toHaveLength(1);
    expect((await addTopic("mt1", "member", "휴가")).id).toBe("t9");
    await setTopicRemoved("mt1", "t1", true);
    await setAgendaCheck("mt1", topicCheckKey("t1"), true);
    await setAgendaCheck("mt1", topicCheckKey("t1"), false);
    await setPrivateNote("mt1", "나만");
    expect(await finishMeeting("mt1", { heldAt: "2026-12-03" })).toMatchObject({ nextMeetingId: "mt2", carried: 1 });
    expect(calls).toEqual([
      ["add", { section: "member", text: "휴가" }],
      ["patch", { removed: true }],
      ["check", {}],
      ["uncheck", undefined],
      ["private", { note: "나만" }],
      ["finish", { heldAt: "2026-12-03" }],
    ]);
  });
});
