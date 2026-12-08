import { describe, expect, it } from "vitest";
import { memberIdFrom, memberIdIn, pageActionsFor, rehearsalIdFrom } from "../pageActions";
import { resolveActions } from "../pageActionsContext";
import { titleFor } from "../titles";

const ids = (path: string, search = "") => pageActionsFor(path, search).map((a) => a.id);

describe("page actions", () => {
  it("today and a member put 기록 first with an icon (phone first icon), keeping the open tab", () => {
    expect(pageActionsFor("/", "?x=1").map((a) => [a.id, a.icon, a.to])).toEqual([["record", "pencil", "/?x=1&record=1"]]);
    const member = pageActionsFor("/members/01ABC", "?tab=state&axis=intake");
    expect(member.map((a) => [a.id, a.to ?? null, Boolean(a.danger)])).toEqual([
      ["record", "/members/01ABC?tab=state&record=1", false],
      ["meeting", "/members/01ABC/meetings/next", false],
      ["member-edit", "/members/01ABC?tab=state&edit=1", false],
      ["member-export", "/settings/data?member=01ABC", false],
      ["member-archive", null, false],
      ["member-delete", null, true],
    ]);
    expect(member[0].icon).toBe("pencil");
    expect(member.filter((a) => a.more).map((a) => a.id)).toEqual(["member-edit", "member-export", "member-archive"]);
  });

  it("every page action carries an icon (the shell ⋯ shows them side by side)", () => {
    const paths = ["/", "/members", "/members/1", "/members/1/meetings/9", "/members/1/practice/r1", "/members/1/actions/a1",
      "/members/1/summary", "/work", "/work/feedback", "/settings/questions", "/settings/data"];
    for (const path of paths) {
      for (const a of pageActionsFor(path)) { expect([path, a.id, a.icon]).toEqual([path, a.id, expect.any(String)]); }
    }
    expect(pageActionsFor("/members/1").find((a) => a.id === "member-archive")?.icon).toBe("user-minus");
  });

  it("every screen keeps at most 7 actions with the settings entry (shell limit 8)", () => {
    const resolved = resolveActions(pageActionsFor("/members/1"), { path: "/members/1", state: { "member-archive": true, "member-delete": true }, run: () => {} }, false, () => {});
    expect(resolved.map((a) => a.id)).toEqual(["record", "meeting", "member-edit", "member-export", "member-archive", "settings", "member-delete"]);
    expect(resolved).toHaveLength(7);
    expect(resolved.filter((a) => a.kind === "more").map((a) => a.id)).toEqual(["member-edit", "member-export", "member-archive"]);
  });

  it("run-only actions show only once the screen registers a handler; null hides an action", () => {
    expect(resolveActions(pageActionsFor("/members/1"), null, false, () => {}).map((a) => a.id)).toEqual(["record", "meeting", "member-edit", "member-export", "settings"]);
    const archived = resolveActions(pageActionsFor("/members/1"), { path: "/members/1", state: { record: false, meeting: false, "member-delete": true }, run: () => {} }, false, () => {});
    expect(archived.map((a) => a.id)).toEqual(["member-edit", "member-export", "settings", "member-delete"]);
  });

  it("settings screens get no settings entry; data keeps 전체 삭제 as danger", () => {
    expect(resolveActions(pageActionsFor("/settings/data"), { path: "/settings/data", state: { "data-reset": true }, run: () => {} }, true, () => {}).map((a) => [a.id, Boolean(a.danger)])).toEqual([["data-reset", true]]);
    expect(pageActionsFor("/settings/questions").map((a) => [a.id, a.to])).toEqual([["question-add", "/settings/questions?new=1"]]);
  });

  it.each([
    ["/members/1/meetings/9", ["meeting-print", "meeting-delete"]],
    ["/members/1/practice/r1", ["practice-delete"]],
    ["/members/1/actions/a1", ["action-end", "action-delete"]],
    ["/members/1/summary", ["summary-print"]],
    ["/work", ["work-new", "cx-board"]],
    ["/work/feedback", ["cx-suggest"]],
    ["/members", ["member-add"]],
    ["/review", []],
    ["/accuracy", []],
    ["/settings/criteria", []],
  ])("%s actions", (path, want) => {
    expect(ids(path)).toEqual(want);
  });

  it("the work sheet keeps the open tab", () => {
    expect(pageActionsFor("/work", "?tab=items")[0].to).toBe("/work?tab=items&new=1");
  });

  it.each([
    ["/members", {}, "팀원"],
    ["/members/1", { memberName: "지은" }, "지은"],
    ["/members/1", {}, "팀원"],
    ["/members/1/meetings/9", { memberName: "지은", meetingDay: "12/3(수)" }, "지은 면담 12/3(수)"],
    ["/members/1/practice/r1", { situation: "리뷰에서 설계를 크게 바꾸자고 말해야 함. 마감 3일 전" }, "연습: 리뷰에서 설계를 크게 바꾸자고 말해야 함.…"],
    ["/members/1/summary", { memberName: "지은" }, "지은 요약"],
    ["/review", {}, "근거 후보"],
    ["/accuracy", {}, "연습 적중률"],
    ["/settings", {}, "연결"],
    ["/settings/criteria", {}, "판단 기준"],
    ["/work", {}, "배분"],
    ["/work/feedback", {}, "기능 피드백"],
    ["/settings/cx", {}, "CX 피드백"],
    ["/settings/calendar", {}, "캘린더 연결"],
    ["/", {}, null],
  ])("title of %s", (path, parts, want) => {
    expect(titleFor(path, parts)).toBe(want);
  });

  it("reads ids from the path", () => {
    expect(memberIdFrom("/members/01%20A")).toBe("01 A");
    expect(memberIdFrom("/members")).toBeNull();
    expect(memberIdIn("/members/7/practice/r1")).toBe("7");
    expect(rehearsalIdFrom("/members/7/practice/r1")).toBe("r1");
    expect(rehearsalIdFrom("/practice/r1")).toBeNull();
  });
});
