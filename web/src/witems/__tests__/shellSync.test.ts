import { describe, expect, it } from "vitest";
import { buildCommands } from "@/src/app/commands";
import { MEMBER } from "@/src/pages/members/__tests__/fixtures";
import { toShellCommands } from "../shellSync";

// Witems 전용(공개판에서는 src/witems 째로 빠짐 — build/witems-files.txt). 단독판 ⌘K 는 src/app/__tests__/commands.test.ts.
describe("⌘K commands in the Witems shell", () => {
  it('Witems: every command runs through the app router; only links carry a basePath path href, today is "/"', () => {
    const went: string[] = [];
    const shell = toShellCommands(buildCommands([MEMBER], []), (to) => went.push(to));
    expect(shell.find((c) => c.id === "today")).toMatchObject({ href: "/" });
    expect(shell.find((c) => c.id === "record:01M")?.href).toBeUndefined();
    expect(shell.find((c) => c.id === "member:01M")?.href).toBe("/members/01M");
    for (const c of shell) { c.onSelect?.(); }
    expect(went[0]).toBe("/");
    expect(went).toHaveLength(shell.length);
  });
});
