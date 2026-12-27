import { describe, expect, it } from "vitest";
import { MEMBER } from "@/src/pages/members/__tests__/fixtures";
import type { Member } from "@/src/shared/api/team";
import { filterCommands } from "@forgen-team/ui";
import { buildCommands, commandMembers, toCommandItems } from "../commands";

const member = (id: string, extra: Partial<Member> = {}): Member => ({ ...MEMBER, id, displayName: `이름${id}`, ...extra });

describe("⌘K commands", () => {
  it("lists the nine fixed commands, then three per member", () => {
    const specs = buildCommands([MEMBER], [], "/members");
    expect(specs.map((s) => s.id)).toEqual([
      "today", "oos", "promises", "members", "work", "review", "record", "work-new", "settings", "member:01M", "meeting:01M", "record:01M",
    ]);
    expect(specs.find((s) => s.id === "record")).toMatchObject({ label: "기록", to: "/members?record=1", link: false });
    expect(specs.find((s) => s.id === "meeting:01M")).toMatchObject({ label: "지은 면담", to: "/members/01M/meetings/next", link: true });
    expect(specs.find((s) => s.id === "record:01M")).toMatchObject({ label: "지은 기록", to: "/members/01M?record=1", link: false });
  });

  it("keeps per-member commands to the 13 most recently opened members (then list order), within the shell's 50", () => {
    const members = Array.from({ length: 20 }, (_, i) => member(String(i)));
    members.push(member("gone", { archivedAt: "2026-11-01T00:00:00.000Z" }));
    const picked = commandMembers(members, ["9", "gone", "missing", "3"]);
    expect(picked.slice(0, 4).map((m) => m.id)).toEqual(["9", "3", "0", "1"]);
    expect(picked).toHaveLength(13);
    const specs = buildCommands(members, ["9"]);
    expect(specs).toHaveLength(48);
    expect(new Set(specs.map((s) => s.id)).size).toBe(48);
    expect(specs.every((s) => s.label.length <= 60 && s.keywords.length <= 10)).toBe(true);
  });

  it("kit palette search (shell rules) finds a member's meeting; standalone items run through the router", () => {
    const went: string[] = [];
    const items = toCommandItems(buildCommands([MEMBER], []), (to) => went.push(to));
    expect(filterCommands(items, "지은 면담").map((s) => s.id)).toContain("meeting:01M");
    expect(filterCommands(items, "")).toHaveLength(items.length);
    items.find((c) => c.id === "record:01M")?.onSelect?.();
    expect(went).toEqual(["/members/01M?record=1"]);
  });
});
