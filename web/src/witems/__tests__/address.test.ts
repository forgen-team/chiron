import { describe, expect, it } from "vitest";
import { initialAppPath, legacyHashPath } from "../address";

describe("chiron Witems addresses", () => {
  it("reads a pre-D8 hash bookmark as a path", () => {
    expect(legacyHashPath("#/members/3?x=1")).toBe("/members/3?x=1");
    expect(legacyHashPath("#/today")).toBe("/today");
    expect(legacyHashPath("")).toBeNull();
    expect(legacyHashPath("#section")).toBeNull();
  });

  it("starts from an old hash, else the shell path", () => {
    expect(initialAppPath("#/work", "/", "")).toBe("/work");
    expect(initialAppPath("", "/members", "?new=1")).toBe("/members?new=1");
    expect(initialAppPath("", "/", "")).toBe("/");
    expect(initialAppPath("", "", "")).toBe("/");
  });
});
