import { describe, expect, it } from "vitest";
import { setLang } from "@/src/shared/i18n/core";
import {
  activityLine, backfillStepMark, backfillStepResult, gapsText, parseActivity, parseActivitySettings, parseBackfill, sourceName, splitList, type ActivityItem,
} from "../activity";

const item = (over: Partial<ActivityItem>): ActivityItem => ({
  source: "s", kind: "post", key: null, title: null, state: null, place: null, at: "2026-11-30T01:00:00.000Z", url: null, ...over,
});

describe("parseBackfill", () => {
  it("keeps the fixed step order, drops unknown steps and reads unknown states as pending", () => {
    const b = parseBackfill({
      state: "running", days: 30, requestedAt: "2026-12-01T00:00:00.000Z",
      steps: [
        { key: "drafts", state: "pending", count: 0 },
        { key: "jira", state: "off", count: 0 },
        { key: "figma", state: "done", count: 3 },
        { key: "github", state: "done", count: 9, reviews: 14 },
        { key: "slack", state: "weird", count: 41 },
      ],
    });
    expect(b.state).toBe("running");
    expect(b.steps.map((s) => [s.key, s.state])).toEqual([["slack", "pending"], ["github", "done"], ["jira", "off"], ["drafts", "pending"]]);
    expect(b.steps[1]).toEqual({ key: "github", state: "done", count: 9, reviews: 14 });
  });

  it("treats a missing or odd answer as none with no steps", () => {
    expect(parseBackfill(null)).toEqual({ state: "none", days: 30, requestedAt: null, steps: [] });
    expect(parseBackfill({ state: "done", steps: "x" }).steps).toEqual([]);
  });
});

describe("parseActivity", () => {
  it("drops items of unknown sources or without a time, sorts newest first and reads the gaps", () => {
    const a = parseActivity({
      days: 30, from: "2026-11-01T00:00:00.000Z",
      items: [
        { source: "g", kind: "pr_merged", key: "#2207", title: "환불 재시도 수정", state: null, place: "team/pay", at: "2026-11-26T01:00:00.000Z", url: "https://example.test/pr/2207", host: "gitlab" },
        { source: "x", kind: "post", at: "2026-11-29T01:00:00.000Z" },
        { source: "s", kind: "post", title: null, at: "" },
        { source: "j", kind: "assigned", key: "PAY-412", title: "결제 타임아웃 조사", at: "2026-11-28T01:00:00.000Z" },
      ],
      sources: { slack: true, github: true },
      gaps: ["dm", "", 3, "others"],
    });
    expect(a.items.map((i) => i.key)).toEqual(["PAY-412", "#2207"]);
    expect(a.items[1].url).toBe("https://example.test/pr/2207");
    expect(a.items[1].host).toBe("gitlab");
    expect(a.items[0].host).toBeUndefined();
    expect(a.sources).toEqual({ slack: true, github: true, gitlab: false, bitbucket: false, jira: false });
    expect(a.gaps).toEqual(["dm", "others"]);
  });

  it("reads the reading scope with empty lists when missing", () => {
    // 옛 서버 답(호스트 칸 없음) → 빈 값
    expect(parseActivitySettings({ githubScope: ["org", "owner/repo"] })).toEqual({
      githubScope: ["org", "owner/repo"], githubHost: "", gitlabScope: [], gitlabHost: "", bitbucketScope: [], bitbucketHost: "", jiraSite: "", jiraProjects: [],
    });
    expect(parseActivitySettings({ gitlabScope: ["acme/platform", 3, ""], gitlabHost: "git.acme.test", bitbucketScope: ["ws"], bitbucketHost: null })).toMatchObject({
      gitlabScope: ["acme/platform"], gitlabHost: "git.acme.test", bitbucketScope: ["ws"], bitbucketHost: "",
    });
  });
});

describe("activityLine — one sentence per kind", () => {
  it("writes GitHub, Jira, Slack and 1:1 lines from the dictionary", () => {
    expect(activityLine(item({ source: "g", kind: "pr_merged", key: "#2231", title: "멱등 키로 재시도" }))).toBe("#2231 머지 · 멱등 키로 재시도");
    expect(activityLine(item({ source: "g", kind: "pr_opened", key: "#2231" }))).toBe("#2231 열림");
    expect(activityLine(item({ source: "g", kind: "review", key: "#2240", title: "큐 이전" }))).toBe("#2240 리뷰 · 큐 이전");
    expect(activityLine(item({ source: "g", kind: "review_requested", key: null }))).toBe("PR 리뷰 요청 받음");
    expect(activityLine(item({ source: "j", kind: "assigned", key: "PAY-412", title: "결제 타임아웃 조사" }))).toBe("PAY-412 맡음 · 결제 타임아웃 조사");
    expect(activityLine(item({ source: "j", kind: "status", key: "PAY-412", state: "진행 중", title: "결제 타임아웃 조사" }))).toBe("PAY-412 상태: 진행 중 · 결제 타임아웃 조사");
    expect(activityLine(item({ source: "s", kind: "post", place: "#dev-backend", title: "PG 타임아웃 설정\n질문" }))).toBe("#dev-backend 에 글 · PG 타임아웃 설정 질문");
    expect(activityLine(item({ source: "s", kind: "reply", title: "확인했어요" }))).toBe("스레드 답 · 확인했어요");
    expect(activityLine(item({ source: "m", kind: "meeting" }))).toBe("1:1");
  });

  it("names the code host of a g line and shows GitLab MRs as !N", () => {
    expect(activityLine(item({ source: "g", kind: "pr_merged", key: "#5", title: "결제 재시도", host: "gitlab" }))).toBe("!5 머지 · 결제 재시도");
    expect(activityLine(item({ source: "g", kind: "pr_opened", key: "#9", host: "bitbucket" }))).toBe("#9 열림");
    expect([sourceName("g", "gitlab"), sourceName("g", "bitbucket"), sourceName("g", "github"), sourceName("g")]).toEqual(["GitLab", "Bitbucket", "GitHub", "코드 호스트"]);
  });

  it("says 원문 지움 for a Slack post whose text was removed, and cuts long text", () => {
    expect(activityLine(item({ source: "s", kind: "post", place: "#proj", title: null }))).toBe("#proj 에 글 · 원문 지움");
    const line = activityLine(item({ source: "s", kind: "post", title: "가".repeat(80) }));
    expect(line).toBe(`글 · ${"가".repeat(60)}…`);
  });
});

describe("backfill results and gaps", () => {
  it("writes each step's result, off and a short reason when it failed", () => {
    expect(backfillStepResult({ key: "slack", state: "done", count: 41 })).toBe("글 41개");
    expect(backfillStepResult({ key: "github", state: "done", count: 9, reviews: 14 })).toBe("PR 9 · 리뷰 14");
    expect(backfillStepResult({ key: "jira", state: "done", count: 7 })).toBe("이슈 7개");
    expect(backfillStepResult({ key: "drafts", state: "done", count: 5 })).toBe("초안 5개");
    expect(backfillStepResult({ key: "jira", state: "off", count: 0 })).toBe("연결 안 됨");
    expect(backfillStepResult({ key: "jira", state: "off", count: 0, error: "no_account" })).toBe("팀원 계정 없음");
    expect(backfillStepResult({ key: "github", state: "failed", count: 0, error: "github_auth" })).toBe("못 읽었어요(GitHub 토큰)");
    expect(backfillStepResult({ key: "slack", state: "failed", count: 0, error: "something_new" })).toBe("못 읽었어요");
    expect(backfillStepResult({ key: "slack", state: "running", count: 3 })).toBe("");
    expect(["done", "running", "pending", "off", "failed"].map((s) => backfillStepMark(s as never))).toEqual(["✓", "…", "·", "·", "!"]);
  });

  it("joins known gaps into one 볼 수 없는 곳 line", () => {
    expect(gapsText(["dm", "github_account", "others", "dm", "unknown"])).toBe("볼 수 없는 곳: DM(읽지 않음), GitHub(이 팀원 계정 없음), Figma·Notion 등(연결 안 됨)");
    expect(gapsText(["gitlab_account", "bitbucket_account"])).toBe("볼 수 없는 곳: GitLab(이 팀원 계정 없음), Bitbucket(이 팀원 계정 없음)");
    expect(gapsText([])).toBeNull();
  });

  it("gaps are what chiron can't see for this member, not a failed or pending read — 'Can't see', not 'Not read'", () => {
    setLang("en");
    try {
      expect(gapsText(["dm", "jira_off"])).toBe("Can't see: DMs (never read), Jira (not connected)");
    } finally {
      setLang("ko");
    }
  });

  it("splits a typed list on commas, spaces and new lines, once each", () => {
    expect(splitList(" PAY, WEB\nPAY  QA ,")).toEqual(["PAY", "WEB", "QA"]);
  });
});
