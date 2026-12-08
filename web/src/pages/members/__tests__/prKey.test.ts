import { describe, expect, it } from "vitest";
import { prKeyParts, repoLabel, shortLinkKey } from "@/src/pages/members/Promises";

describe("PR/MR 키 표시(코드 호스트 027)", () => {
  it("나누고 줄인다: GitHub 은 접두어 없음, GitLab 은 !N, Bitbucket 은 bb:", () => {
    expect(prKeyParts("acme/api#12")).toEqual({ host: "GitHub", repo: "acme/api", number: "#12" });
    expect(prKeyParts("gl:grp/sub/api#5")).toEqual({ host: "GitLab", repo: "grp/sub/api", number: "!5" });
    expect(prKeyParts("bb:ws/web#2")).toEqual({ host: "Bitbucket", repo: "ws/web", number: "#2" });
    expect(prKeyParts("#7")).toEqual({ host: "GitHub", repo: "", number: "#7" });
    expect(shortLinkKey("acme/api#12")).toBe("api#12");
    expect(shortLinkKey("gl:grp/sub/api#5")).toBe("api!5");
    expect(shortLinkKey("bb:ws/web#2")).toBe("web#2");
    expect(shortLinkKey("#7")).toBe("#7");
    expect(shortLinkKey("PAY-412")).toBe("PAY-412");
    expect(repoLabel("gl:grp/api")).toBe("GitLab · grp/api");
    expect(repoLabel("acme/api")).toBe("acme/api");
  });
});
