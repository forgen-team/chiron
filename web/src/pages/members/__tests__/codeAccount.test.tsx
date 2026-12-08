import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { rankAccounts } from "../CodeAccountPicker";
import { MEMBER, portraitRoutes } from "./fixtures";

const OFF = { githubScope: [], githubHost: "", gitlabScope: [], gitlabHost: "", bitbucketScope: [], bitbucketHost: "", jiraSite: "", jiraProjects: [] };
const acc = (id: string, name = "", login = "") => ({ id, name, login });
/** 읽어 온 목록 한 줄(요청 뒤 읽음, 기본은 빈 목록) */
const catalog = (kind: string, over: Record<string, unknown> = {}) => ({
  kind, host: "", requestedAt: "2026-12-01T00:00:00.000Z", syncedAt: "2026-12-01T00:01:00.000Z", error: null, truncated: false,
  owners: [], repos: [], accounts: [], ...over,
});

describe("계정 후보 순서", () => {
  it("puts the same name first, then names that contain it, then the rest in 가나다 order", () => {
    const accounts = [acc("zoe", "Zoe"), acc("amy", "Amy"), acc("jieun-park", "Park"), acc("jkim", "Kim"), acc("x1", "Jieun")];
    expect(rankAccounts(accounts, ["Jieun", "jkim"]).map((a) => a.id)).toEqual(["x1", "jkim", "jieun-park", "amy", "zoe"]);
    expect(rankAccounts([acc("c", "하늘"), acc("a", "가람"), acc("b", "나래")], ["지은"]).map((a) => a.name)).toEqual(["가람", "나래", "하늘"]);
  });

  it("keeps only accounts whose name, login or id has what was typed", () => {
    const accounts = [acc("u1", "Kim Jieun", "jkim"), acc("u2", "Amy"), acc("u3", "", "kimchi")];
    expect(rankAccounts(accounts, [], "KIM").map((a) => a.id)).toEqual(["u1", "u3"]);
    expect(rankAccounts(accounts, ["kimchi"], "kim").map((a) => a.id)).toEqual(["u3", "u1"]);
  });
});

describe("정보 고치기 — GitLab·Bitbucket 계정 고르기", () => {
  const routes = (over: Record<string, (body: unknown) => unknown>) => ({
    ...portraitRoutes(),
    "GET /members/01M": () => ({ ...MEMBER, calendarEmail: "jieun.kim@example.com" }),
    "GET /members/01M/axes": () => ({ axes: [] }),
    "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
    "GET /members": () => ({ members: [MEMBER] }),
    ...over,
  });

  it("shows only the hosts that are on, lists similar names first, filters as you type, and saves the picked account", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /activity/settings": () => ({ ...OFF, gitlabScope: ["acme"] }),
      "GET /activity/code-hosts/catalog": () => ({ hosts: [{
        kind: "gitlab", host: "", requestedAt: "2026-12-01T00:00:00.000Z", syncedAt: "2026-12-01T00:01:00.000Z", error: null, truncated: false,
        owners: [], repos: [], accounts: [acc("alice", "Alice"), acc("zed", "Zed"), acc("jieun.kim", "Kim Jieun", "jieun.kim")],
      }] }),
      "PATCH /members/01M": (b) => { sent = b; return MEMBER; },
    }));
    renderApp("/members/01M?edit=1");
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    const list = await within(panel).findByRole("list", { name: "GitLab 계정 후보" });
    // 비슷한 후보는 위에 보이기만 — 칸은 저장 값(없음) 그대로, 고른 줄도 없다
    expect(within(panel).getByLabelText("GitLab 계정 (선택)")).toHaveValue("");
    expect(within(list).getAllByRole("listitem").filter((li) => li.getAttribute("aria-current"))).toEqual([]);
    expect(within(list).getAllByRole("button").map((b) => b.textContent)).toEqual(["Kim Jieun@jieun.kim", "Alicealice", "Zedzed"]);
    expect(within(panel).queryByLabelText("Bitbucket 계정 (선택)")).toBeNull();
    expect(within(panel).getByLabelText("GitHub 로그인 (선택)")).toBeInTheDocument();
    fireEvent.change(within(panel).getByLabelText("GitLab 계정 (선택)"), { target: { value: "ze" } });
    expect(within(list).getAllByRole("button").map((b) => b.textContent)).toEqual(["Zedzed"]);
    fireEvent.click(within(list).getByRole("button", { name: /^Zed/ }));
    expect(within(panel).getByLabelText("GitLab 계정 (선택)")).toHaveValue("zed");
    expect(within(list).getByRole("listitem")).toHaveAttribute("aria-current", "true");
    fireEvent.click(within(panel).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent).toMatchObject({ gitlabAccount: "zed", githubLogin: "" }));
  });

  it("does not pick a similar account by itself: saving without a click keeps the saved account", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /members/01M": () => ({ ...MEMBER, gitlabAccount: "old-id" }),
      "GET /activity/settings": () => ({ ...OFF, gitlabScope: ["acme"] }),
      "GET /activity/code-hosts/catalog": () => ({ hosts: [catalog("gitlab", { accounts: [acc("jieun", "지은")] })] }),
      "PATCH /members/01M": (b) => { sent = b; return MEMBER; },
    }));
    renderApp("/members/01M?edit=1");
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    expect(await within(panel).findByLabelText("GitLab 계정 (선택)")).toHaveValue("old-id");
    fireEvent.click(within(panel).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent).toMatchObject({ gitlabAccount: "old-id" }));
  });

  it.each([
    ["the token cannot read (auth)", { error: "bitbucket_auth" }, "목록을 못 읽었어요 — 연결 화면에서 토큰이나 권한을 확인하거나 직접 적어요"],
    ["nothing is visible with the token", {}, "이 토큰으로 볼 수 있는 조직·저장소가 없어요 — 직접 적어요"],
    ["no member account was read", { owners: [{ path: "ws", name: "" }] }, "읽은 계정이 없어요 — 직접 적어요"],
  ])("says so when %s, and still takes a typed account", async (_case, over, text) => {
    stubApi(routes({
      "GET /activity/settings": () => ({ ...OFF, bitbucketScope: ["ws"] }),
      "GET /activity/code-hosts/catalog": () => ({ hosts: [catalog("bitbucket", over)] }),
    }));
    renderApp("/members/01M?edit=1");
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    expect(await within(panel).findByText(text)).toBeInTheDocument();
    expect(within(panel).queryByRole("list", { name: "Bitbucket 계정 후보" })).toBeNull();
    expect(within(panel).getByLabelText("Bitbucket 계정 (선택)")).toBeEnabled();
  });

  it("without a list, says to read it on Connections and takes a typed account", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /activity/settings": () => ({ ...OFF, bitbucketScope: ["ws"] }),
      "PATCH /members/01M": (b) => { sent = b; return MEMBER; },
    }));
    renderApp("/members/01M?edit=1");
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    const field = await within(panel).findByLabelText("Bitbucket 계정 (선택)");
    expect(within(panel).getByText("목록이 없어요 — 연결 화면에서 [목록 읽기]를 하거나 직접 적어요")).toBeInTheDocument();
    expect(within(panel).queryByLabelText("GitLab 계정 (선택)")).toBeNull();
    fireEvent.change(field, { target: { value: "557058:abc" } });
    fireEvent.click(within(panel).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent).toMatchObject({ bitbucketAccount: "557058:abc", gitlabAccount: "" }));
  });

  it("GitHub login is picked from the list too, and each empty or failed list says so", async () => {
    let sent: unknown;
    stubApi(routes({
      "GET /activity/settings": () => ({ ...OFF, githubScope: ["acme"], gitlabScope: ["grp"], bitbucketScope: ["ws"] }),
      "GET /activity/code-hosts/catalog": () => ({ hosts: [
        catalog("github", { owners: [{ path: "acme", name: "" }], accounts: [acc("zed", "Zed"), acc("jieunk", "김지은")] }),
        catalog("gitlab", { error: "gitlab_auth" }),
        catalog("bitbucket"),
      ] }),
      "PATCH /members/01M": (b) => { sent = b; return MEMBER; },
    }));
    renderApp("/members/01M?edit=1");
    const panel = await screen.findByRole("dialog", { name: "정보 고치기" });
    const gh = await within(panel).findByRole("list", { name: /GitHub/ });
    expect(within(gh).getAllByRole("listitem").map((li) => li.textContent)).toEqual(["김지은jieunk", "Zedzed"]);
    expect(within(panel).getByText("목록을 못 읽었어요 — 연결 화면에서 토큰이나 권한을 확인하거나 직접 적어요")).toBeInTheDocument();
    expect(within(panel).getByText("이 토큰으로 볼 수 있는 조직·저장소가 없어요 — 직접 적어요")).toBeInTheDocument();
    fireEvent.click(within(gh).getByText("김지은"));
    fireEvent.click(within(panel).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(sent).toMatchObject({ githubLogin: "jieunk" }));
  });
});
