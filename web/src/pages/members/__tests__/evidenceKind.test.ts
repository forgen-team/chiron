import { afterEach, describe, expect, it } from "vitest";
import { setLang } from "@/src/shared/i18n";
import { evidenceKind } from "../labels";

/** 근거 구분·등급 한 덩이(3라운드 M3): "Did(Observed behavior)"·"행동(행동 관찰)" 처럼 붙거나 겹치지 않는다. */
describe("evidenceKind", () => {
  afterEach(() => setLang("ko"));

  it("shows only the grade when the grade already says the mode", () => {
    setLang("en");
    expect(evidenceKind("did", "G1")).toBe("Observed behavior");
    expect(evidenceKind("said", "G2")).toBe("Past example (said)");
    setLang("ko");
    expect(evidenceKind("did", "G1")).toBe("행동 관찰");
  });

  it("keeps both, with a separator, when they differ or the grade has no mode", () => {
    setLang("en");
    expect(evidenceKind("said", "G5")).toBe("Said · Secondhand");
    expect(evidenceKind("said", "G1")).toBe("Said · Observed behavior");
    setLang("ko");
    expect(evidenceKind("did", "G5")).toBe("행동 · 전언");
  });
});
