import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import { renderApp } from "@/src/test-utils/renderApp";
import { kstDateTime } from "@/src/shared/lib/format";

const EMPTY = { githubScope: [], githubHost: "", gitlabScope: [], gitlabHost: "", bitbucketScope: [], bitbucketHost: "", jiraSite: "", jiraProjects: [] };
const SAVED = {
  ...EMPTY,
  githubScope: ["team-pay", "team/web"], gitlabScope: ["acme/platform"], gitlabHost: "git.acme.test",
  jiraSite: "example.atlassian.net", jiraProjects: ["PAY", "WEB"],
};

const SLACK_OFF = { enabled: false, intervalHours: 24, days: 7, dailyCap: 20, ackAt: null };
const CALENDAR_OFF = { enabled: false, syncedAt: null, unmatched: 0, error: null, errorAt: null, events: 0, membersWithoutEmail: 0, conflicts: [] };
const sourceRows = () => within(screen.getByRole("list", { name: "연결한 곳" })).getAllByRole("listitem");
const rowTexts = () => within(screen.getByRole("list", { name: "연결한 곳" })).getAllByRole("listitem").map((li) => li.textContent);
const hostGroup = (name: string) => screen.getByRole("group", { name });
const iso = (offsetMs: number) => new Date(Date.now() + offsetMs).toISOString();
const READ_AT = "2026-12-01T01:00:00.000Z";
const OFF = { state: "off", readAt: null };
const READ = { state: "read", readAt: READ_AT };
/** GET /activity/reads: 수집기가 읽은 출처(기본 모두 꺼짐) */
const reads = (over: Record<string, unknown> = {}) => ({ github: OFF, gitlab: OFF, bitbucket: OFF, jira: OFF, ...over });

/** 수집기가 읽어 온 한 호스트 줄(기본: 방금 요청해서 방금 읽음, 구성원 계정 하나) */
function catalogHost(over: Record<string, unknown>) {
  return {
    kind: "github", host: "", requestedAt: iso(-60_000), syncedAt: iso(-30_000), error: null, truncated: false,
    owners: [], repos: [], accounts: [{ id: "someone", login: "", name: "" }], ...over,
  };
}

describe("연결 화면 — 출처 줄과 코드 호스트·Jira 읽는 범위", () => {
  it("lists Slack · GitHub · GitLab · Bitbucket · Jira · Google Calendar · Figma/Notion with what is not read, and keeps the old rows", async () => {
    stubApi({
      "GET /activity/settings": () => SAVED,
      "GET /activity/reads": () => reads({ github: READ, gitlab: READ, jira: READ }),
      "GET /slack": () => ({ settings: { ...SLACK_OFF, enabled: true, days: 5 }, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => CALENDAR_OFF,
    });
    renderApp("/settings");
    expect(screen.getByRole("heading", { level: 1, name: "연결" })).toBeInTheDocument();
    expect(screen.getByText("내 맥에서 내 토큰으로 읽어요. 토큰은 맥 밖으로 나가지 않아요.")).toBeInTheDocument();
    await waitFor(() => expect(rowTexts()[1]).toContain("연결됨"));
    await waitFor(() => expect(rowTexts()[5]).toContain("꺼짐"));
    const last = `마지막으로 읽음 ${kstDateTime(READ_AT)}`;
    expect(rowTexts()).toEqual([
      "SSlack내가 들어가 있는 공개·비공개 채널 · 팀원을 추가할 때 최근 8주, 그다음부터 주기마다 최근 5일\n함께 봐요: 평소보다 답이 짧아지거나 글 투가 바뀌는 것 · 읽지 않는 것: DM, 그룹 DM, 봇연결됨",
      `GHGitHubteam-pay, team/web · PR, 리뷰, 리뷰 요청\n${last}\n읽지 않는 것: 코드, diff, 댓글 본문연결됨`,
      `GLGitLabgit.acme.test · acme/platform · MR, 리뷰, 리뷰 요청\n${last}\n읽지 않는 것: 코드, diff, 댓글 본문연결됨`,
      "BBBitbucket읽는 범위가 없어요 — 아래에서 정해요\n읽지 않는 것: 코드, diff, 댓글 본문꺼짐",
      `JJiraexample.atlassian.net · PAY · WEB · 맡은 이슈와 상태 변화\n${last}\n읽지 않는 것: 댓글, 첨부연결됨`,
      "CGoogle Calendar내 1:1 일정: 시간과 상대만\n읽지 않는 것: 제목, 설명, 장소꺼짐",
      "–Figma · Notionchiron 이 읽지 않는 곳이라 거기서 한 일은 안 보여요지원 안 함",
    ]);
    expect(screen.getByRole("link", { name: /^Slack/ })).toHaveAttribute("href", "/settings/slack");
    expect(screen.getByRole("link", { name: /^Google Calendar/ })).toHaveAttribute("href", "/settings/calendar");
    // 기존 설정 항목·더 보기는 그대로
    expect(screen.getByRole("region", { name: "설정 항목" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "더 보기" })).toBeInTheDocument();
  });

  it("X6·Y9: every source row has a status, every row that opens a screen has the same open mark, Figma·Notion says it isn't supported", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /slack": () => ({ settings: SLACK_OFF, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => ({ ...CALENDAR_OFF, enabled: true }),
    });
    renderApp("/settings");
    await waitFor(() => expect(rowTexts()[0]).toMatch(/꺼짐$/));
    await waitFor(() => expect(rowTexts()[5]).toMatch(/연결됨$/));
    const rows = sourceRows();
    // 상태 배지: 출처 줄 7개 모두(마지막 줄은 '지원 안 함')
    expect(rows.map((li) => li.textContent?.match(/(연결됨|꺼짐|지원 안 함)$/)?.[1])).toEqual(["꺼짐", "꺼짐", "꺼짐", "꺼짐", "꺼짐", "연결됨", "지원 안 함"]);
    // 열기 표시: 링크가 있는 줄(Slack·Calendar)에만, 같은 모양으로
    const opens = rows.map((li) => Boolean(li.querySelector("a")) === Boolean(li.querySelector("[data-open-mark]")));
    expect(opens.every(Boolean)).toBe(true);
    expect(rows.filter((li) => li.querySelector("[data-open-mark]")).length).toBe(2);
    // 설정 항목·더 보기의 이동 줄도 같은 열기 표시
    for (const name of ["설정 항목", "더 보기"]) {
      const items = within(screen.getByRole("region", { name })).getAllByRole("listitem");
      expect(items.every((li) => li.querySelector("a") && li.querySelector("[data-open-mark]"))).toBe(true);
    }
    // 물음표가 아니라 지원 안 함
    expect(rows[6].textContent).not.toContain("?");
    expect(rows[6].querySelector("a, button")).toBeNull();
  });

  it("r7 N2: 토큰·수집기 없이 범위만 저장한 출처는 '연결됨'이 아니라 '범위만 정함'(아직 안 읽음), 읽다 실패하면 '못 읽음'", async () => {
    let github: Record<string, unknown> = { state: "waiting", readAt: null };
    stubApi({
      "GET /activity/settings": () => ({ ...EMPTY, githubScope: ["example-team"] }),
      "GET /activity/reads": () => reads({ github }),
      "GET /slack": () => ({ settings: SLACK_OFF, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => CALENDAR_OFF,
    });
    const view = renderApp("/settings");
    await waitFor(() => expect(rowTexts()[1]).toMatch(/범위만 정함$/));
    expect(rowTexts()[1]).toContain("아직 안 읽었어요 — 맥 수집기가 다음 차례에 내 토큰으로 읽어요");
    expect(rowTexts().join("\n")).not.toContain("연결됨");
    view.unmount();

    github = { state: "failed", readAt: null, error: "github_auth" };
    renderApp("/settings");
    await waitFor(() => expect(rowTexts()[1]).toMatch(/못 읽음$/));
    expect(rowTexts()[1]).toContain("토큰이 거부됐어요 — 맥의 github-token 파일 토큰을 확인해요");
    expect(rowTexts()[1]).not.toContain("마지막으로 읽음");
  });

  it("033: 못 읽음에는 이유와 할 일, 그 전에 읽었으면 '마지막으로 읽음'도 함께 — 범위 제외 줄은 '읽지 않는 것'", async () => {
    stubApi({
      "GET /activity/settings": () => ({ ...SAVED, bitbucketScope: ["example-ws"] }),
      "GET /activity/reads": () => reads({
        github: { state: "failed", readAt: READ_AT, error: "github_auth" },
        gitlab: { state: "failed", readAt: READ_AT, error: "gitlab_rate_limited" },
        bitbucket: { state: "failed", readAt: null, error: "made_up_code" },
        jira: { state: "failed", readAt: READ_AT, error: "jira_not_found" },
      }),
      "GET /slack": () => ({ settings: SLACK_OFF, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => CALENDAR_OFF,
    });
    renderApp("/settings");
    await waitFor(() => expect(rowTexts()[1]).toMatch(/못 읽음$/));
    const last = `마지막으로 읽음 ${kstDateTime(READ_AT)}`;
    expect(rowTexts()[1]).toContain(`토큰이 거부됐어요 — 맥의 github-token 파일 토큰을 확인해요\n${last}\n읽지 않는 것:`);
    expect(rowTexts()[2]).toContain(`GitLab 요청 한도에 걸렸어요 — 다음 수집 때 다시 읽어요\n${last}`);
    // 모르는 코드는 일반 문구, 읽은 적 없으면 마지막으로 읽음 줄은 없다
    expect(rowTexts()[3]).toContain("이유를 알 수 없어요 — 다음 수집 때 다시 읽어요\n읽지 않는 것:");
    expect(rowTexts()[3]).not.toContain("마지막으로 읽음");
    expect(rowTexts()[4]).toContain(`사이트나 프로젝트가 보이지 않아요 — 아래 Jira 사이트·프로젝트 키를 확인해요\n${last}`);
    // '아직 안 읽었어요'(상태)와 범위 제외 줄이 같은 말로 시작하지 않는다
    expect(rowTexts().join("\n")).not.toMatch(/안 읽음:/);
  });

  it("033 en: the reason and next step, the last read, and 'Never read:' for what is out of scope", async () => {
    stubApi({
      "GET /activity/settings": () => ({ ...EMPTY, gitlabScope: ["example-group"], jiraSite: "example.atlassian.net", jiraProjects: ["EX"] }),
      "GET /activity/reads": () => reads({
        gitlab: { state: "failed", readAt: READ_AT, error: "gitlab_auth" },
        jira: { state: "failed", readAt: null, error: "collector_error" },
      }),
      "GET /slack": () => ({ settings: SLACK_OFF, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => CALENDAR_OFF,
    });
    renderApp("/settings", { lang: "en" });
    const rows = () => within(screen.getByRole("list", { name: "Sources" })).getAllByRole("listitem").map((li) => li.textContent);
    await waitFor(() => expect(rows()[2]).toMatch(/Couldn't read$/));
    expect(rows()[2]).toContain(`The token was refused — check the token in the gitlab-token file on your Mac\nLast read ${kstDateTime(READ_AT)}\nNever read: code, diffs, comment bodies`);
    expect(rows()[4]).toContain("The Mac collector hit an error — check the collector's log on your Mac\nNever read: comments, attachments");
    expect(rows().join("\n")).not.toMatch(/Not read:/);
  });

  it("GitHub·GitLab·Bitbucket 줄의 표시는 서로 다른 글자(GH·GL·BB)", async () => {
    stubApi({ "GET /activity/settings": () => EMPTY });
    renderApp("/settings");
    await waitFor(() => expect(rowTexts()[1]).toMatch(/꺼짐$/));
    const marks = sourceRows().slice(1, 4).map((li) => li.querySelector(".src-mark")?.textContent);
    expect(marks).toEqual(["GH", "GL", "BB"]);
  });

  it("r7 M4: 서버가 답하지 않아 상태를 모르면 출처 줄 배지는 비우지 않고 '알 수 없음'", async () => {
    const down = () => new Reply(503, { error: { code: "UNAVAILABLE", message: "x", requestId: "t" } });
    stubApi({ "GET /activity/settings": down, "GET /slack": down, "GET /calendar": down });
    renderApp("/settings");
    await waitFor(() => expect(rowTexts().slice(0, 6).every((r) => r?.endsWith("알 수 없음"))).toBe(true), { timeout: 5000 });
    expect(rowTexts()[6]).toMatch(/지원 안 함$/);
    // 범위를 모르는데 '읽는 범위가 없어요'라고 하지 않는다
    expect(rowTexts().join("\n")).not.toContain("읽는 범위가 없어요");
  });

  it("서버가 꺼지면 Slack·Calendar 줄도 전에 받아 둔 '꺼짐' 대신 다른 줄과 같이 '알 수 없음'", async () => {
    stubApi({
      "GET /activity/settings": () => ({ ...EMPTY, githubScope: ["example-team"] }),
      "GET /activity/reads": () => reads({ github: { state: "failed", readAt: READ_AT, error: "github_auth" } }),
      "GET /slack": () => ({ settings: SLACK_OFF, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => CALENDAR_OFF,
    });
    const { router } = renderApp("/settings");
    await waitFor(() => expect(rowTexts()[0]).toMatch(/꺼짐$/));
    await waitFor(() => expect(rowTexts()[5]).toMatch(/꺼짐$/));
    await waitFor(() => expect(rowTexts()[1]).toMatch(/못 읽음$/));
    // 서버가 꺼짐 = 모든 요청이 서버에 닿지 못함. 앱은 받아 둔 값을 오류 없이 남기므로(isError 아님) 그것만으로는 모른다.
    vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("Failed to fetch"); }));
    // 시간이 지나(캐시가 오래됨) 다른 화면에 갔다가 돌아오면 다시 묻고, 못 닿는다.
    const realNow = Date.now.bind(Date);
    vi.spyOn(Date, "now").mockImplementation(() => realNow() + 60_000);
    await router.navigate("/settings/criteria");
    await waitFor(() => expect(screen.queryByRole("list", { name: "연결한 곳" })).toBeNull());
    await router.navigate("/settings");
    const badges = () => rowTexts().slice(0, 6).map((r) => r?.match(/(알 수 없음|꺼짐|연결됨|못 읽음)$/)?.[1] ?? r);
    await waitFor(() => expect(badges()).toEqual(Array(6).fill("알 수 없음")), { timeout: 8000 });
    // 모르는 동안은 옛 못 읽은 이유·읽은 때도 보이지 않는다
    expect(rowTexts()[1]).not.toContain("토큰이 거부됐어요");
    expect(rowTexts()[1]).not.toContain("마지막으로 읽음");
  }, 12_000);

  it("r7 M7: GitHub·GitLab·Bitbucket·Jira 줄을 누르면 아래 읽는 범위의 그 칸으로 내려가 첫 입력에 초점", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts: [] }),
      "GET /slack": () => ({ settings: SLACK_OFF, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => CALENDAR_OFF,
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    const rows = sourceRows();
    expect(rows.slice(1, 5).every((li) => li.querySelector("button") && li.querySelector("[data-down-mark]"))).toBe(true);
    fireEvent.click(within(rows[2]).getByRole("button"));
    expect(hostGroup("GitLab")).toContainElement(document.activeElement as HTMLElement);
    fireEvent.click(within(rows[4]).getByRole("button"));
    expect(document.activeElement).toBe(screen.getByRole("textbox", { name: /Jira 사이트/ }));
  });

  it("r7 M7: 내려간 칸의 첫 초점은 [목록 읽기]·[다시 읽기] 버튼이 아니라 첫 입력칸, 칸 위 여백은 상단 바 높이를 따른다", async () => {
    stubApi({
      "GET /activity/settings": () => ({ ...EMPTY, gitlabScope: ["example-group"] }),
      "GET /activity/code-hosts/catalog": () => ({ hosts: [catalogHost({ owners: [{ path: "example-org", name: "" }], repos: ["example-org/api"] })] }),
      "GET /slack": () => ({ settings: SLACK_OFF, collector: null, todayCalls: 0, targets: [], lastRun: [] }),
      "GET /calendar": () => CALENDAR_OFF,
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    const rows = sourceRows();
    // GitHub: 목록이 있으면 첫 체크칸
    fireEvent.click(within(rows[1]).getByRole("button"));
    expect(document.activeElement).toBe(within(hostGroup("GitHub")).getByRole("checkbox", { name: "example-org" }));
    // GitLab: 목록 없이 저장 값이 있으면 펼쳐진 손으로 적기 칸
    fireEvent.click(within(rows[2]).getByRole("button"));
    expect(document.activeElement).toBe(within(hostGroup("GitLab")).getByLabelText("GitLab 그룹·프로젝트"));
    for (const name of ["GitHub", "GitLab", "Bitbucket", "Jira"]) {
      expect(hostGroup(name).className).toContain("scroll-mt-[calc(var(--app-header-offset,0px)+1rem)]");
    }
  });

  it("예시 팀(demo)은 아무것도 읽지 않으니 켜 둔 출처와 Slack 을 '연결됨' 대신 '예시 데이터'로 (Y6 ⑤)", async () => {
    stubApi({
      "GET /activity/settings": () => SAVED,
      "GET /status": () => ({ claude: { ready: false, installed: false, code: "demo_mode" }, message: "예시 팀에서는 AI 를 쓰지 않아요.", demo: true, appVersion: "t", dataDir: "/d" }),
    });
    renderApp("/settings");
    await waitFor(() => expect(rowTexts()[0]).toContain("예시 데이터"));
    const rows = rowTexts();
    expect(rows.join("\n")).not.toContain("연결됨");
    expect(rows[1]).toContain("예시 데이터");
    expect(rows[4]).toContain("예시 데이터");
    expect(rows[3]).toContain("꺼짐");
  });

  it("saves every host and Jira with one PUT (typed in by hand), then shows 저장했어요", async () => {
    let put: unknown;
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "PUT /activity/settings": (body) => { put = body; return body; },
    });
    renderApp("/settings");
    const form = await screen.findByRole("form", { name: "읽는 범위" });
    expect(within(form).getByText(/github-token·gitlab-token·bitbucket-token 파일\(또는 이미 로그인한 gh·glab\), Jira 는 jira-token 파일/)).toBeInTheDocument();
    // 손으로 적기·셀프호스트 주소는 기본 접힘
    const github = hostGroup("GitHub");
    expect(within(github).queryByLabelText("GitHub 조직·저장소")).toBeNull();
    fireEvent.click(within(github).getByRole("button", { name: "손으로 적기" }));
    fireEvent.change(within(github).getByLabelText("GitHub 조직·저장소"), { target: { value: "team-pay\nteam/web, team-pay" } });
    const gitlab = hostGroup("GitLab");
    fireEvent.click(within(gitlab).getByRole("button", { name: "손으로 적기" }));
    fireEvent.change(within(gitlab).getByLabelText("GitLab 그룹·프로젝트"), { target: { value: "acme/platform" } });
    fireEvent.click(within(gitlab).getByRole("button", { name: "셀프호스트 주소" }));
    fireEvent.change(within(gitlab).getByLabelText("GitLab 셀프호스트 주소"), { target: { value: "https://Git.Acme.test/" } });
    fireEvent.change(within(form).getByLabelText("Jira 사이트"), { target: { value: " example.atlassian.net " } });
    fireEvent.change(within(form).getByLabelText("Jira 프로젝트 키"), { target: { value: "PAY, WEB" } });
    fireEvent.click(within(form).getByRole("button", { name: "저장" }));
    await waitFor(() => expect(put).toEqual(SAVED));
    expect(await within(form).findByRole("status")).toHaveTextContent("저장했어요");
    await waitFor(() => expect(rowTexts()[1]).toContain("team-pay, team/web · PR, 리뷰, 리뷰 요청"));
  });

  it("shows the server's error and saves nothing new when the scope is wrong", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "PUT /activity/settings": () => new Reply(400, { error: { code: "BAD_REQUEST", message: "Jira 사이트는 이름.atlassian.net 으로 적어 주세요", requestId: "t" } }),
    });
    renderApp("/settings");
    const form = await screen.findByRole("form", { name: "읽는 범위" });
    fireEvent.change(within(form).getByLabelText("Jira 사이트"), { target: { value: "jira" } });
    fireEvent.change(within(form).getByLabelText("Jira 프로젝트 키"), { target: { value: "PAY" } });
    fireEvent.click(within(form).getByRole("button", { name: "저장" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent("Jira 사이트는 이름.atlassian.net 으로 적어 주세요");
    expect(within(form).queryByRole("status")).toBeNull();
  });

  it("asks before turning a host off (emptying it deletes what was read)", async () => {
    let put: unknown;
    stubApi({ "GET /activity/settings": () => SAVED, "PUT /activity/settings": (body) => { put = body; return body; } });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    // 목록이 없으니 저장 값은 손으로 적기에 — 펼쳐져 있다. 셀프호스트 주소도 값이 있어 펼침.
    const github = hostGroup("GitHub");
    expect(within(github).getByLabelText("GitHub 조직·저장소")).toHaveValue("team-pay\nteam/web");
    expect(within(hostGroup("GitLab")).getByLabelText("GitLab 셀프호스트 주소")).toHaveValue("git.acme.test");
    fireEvent.change(within(github).getByLabelText("GitHub 조직·저장소"), { target: { value: "" } });
    fireEvent.change(within(hostGroup("GitLab")).getByLabelText("GitLab 그룹·프로젝트"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "저장" }));
    const ask = await screen.findByRole("alertdialog");
    expect(ask).toHaveTextContent("GitHub · GitLab 읽기를 끌까요?");
    expect(ask).toHaveTextContent("끄면 지금까지 읽은 GitHub · GitLab 활동을 지워요.");
    fireEvent.click(within(ask).getByRole("button", { name: "끄고 저장" }));
    await waitFor(() => expect(put).toEqual({ ...SAVED, githubScope: [], gitlabScope: [] }));
  });
});

describe("연결 화면 — 코드 호스트 목록에서 체크로 고르기", () => {
  const github = catalogHost({
    owners: [{ path: "acme", name: "Acme Inc" }, { path: "beta", name: "" }],
    repos: ["acme/api", "acme/web", "beta/tool"],
  });

  it("checks what is saved, keeps the rest in 손으로 적기, and saves checked ∪ typed without what an owner already covers", async () => {
    let put: { githubScope?: string[] } | undefined;
    stubApi({
      "GET /activity/settings": () => ({ ...EMPTY, githubScope: ["acme/api", "other/x"] }),
      "GET /activity/code-hosts/catalog": () => ({ hosts: [github] }),
      "PUT /activity/settings": (body) => { put = body as typeof put; return body; },
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    const box = hostGroup("GitHub");
    expect(within(box).getByText("✓ 목록을 읽었어요 · 2곳 · 저장소 3개")).toBeInTheDocument();
    expect(within(box).getByRole("button", { name: "다시 읽기" })).toBeInTheDocument();
    // 목록에 없는 저장 값이 있어 손으로 적기가 펼쳐져 있고, 그 값만 들어 있다
    expect(within(box).getByRole("button", { name: "손으로 적기" })).toHaveAttribute("aria-expanded", "true");
    expect(within(box).getByLabelText("GitHub 조직·저장소")).toHaveValue("other/x");
    // 저장소가 체크된 owner 는 펼쳐져 있다
    expect(within(box).getByRole("checkbox", { name: "acme/api" })).toBeChecked();
    expect(within(box).getByRole("checkbox", { name: "Acme Inc (acme)" })).not.toBeChecked();
    // owner 를 체크하면 그 아래 저장소는 포함된 것으로(바꿀 수 없음)
    fireEvent.click(within(box).getByRole("button", { name: "beta 안의 1개" }));
    fireEvent.click(within(box).getByRole("checkbox", { name: "beta" }));
    expect(within(box).getByRole("checkbox", { name: "beta/tool" })).toBeChecked();
    expect(within(box).getByRole("checkbox", { name: "beta/tool" })).toBeDisabled();
    fireEvent.click(within(box).getByRole("checkbox", { name: "Acme Inc (acme)" }));
    expect(within(box).getByRole("checkbox", { name: "acme/web" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(put?.githubScope).toEqual(["beta", "acme", "other/x"]));
  });

  it("shows a typed entry as checked, and unchecking it takes it out of 손으로 적기", async () => {
    let put: { githubScope?: string[] } | undefined;
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts: [github] }),
      "PUT /activity/settings": (body) => { put = body as typeof put; return body; },
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    const box = hostGroup("GitHub");
    expect(within(box).getByRole("button", { name: "손으로 적기" })).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(within(box).getByRole("button", { name: "손으로 적기" }));
    fireEvent.change(within(box).getByLabelText("GitHub 조직·저장소"), { target: { value: "Beta/Tool\nzeta" } });
    fireEvent.click(within(box).getByRole("button", { name: "beta 안의 1개" }));
    expect(within(box).getByRole("checkbox", { name: "beta/tool" })).toBeChecked();
    fireEvent.click(within(box).getByRole("checkbox", { name: "beta/tool" }));
    expect(within(box).getByLabelText("GitHub 조직·저장소")).toHaveValue("zeta");
    fireEvent.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(put?.githubScope).toEqual(["zeta"]));
  });

  it("groups GitLab subgroups and projects under the top group, and reads the self-hosted address's own list", async () => {
    let put: { gitlabScope?: string[]; gitlabHost?: string } | undefined;
    stubApi({
      "GET /activity/settings": () => ({ ...EMPTY, gitlabHost: "git.acme.test" }),
      "GET /activity/code-hosts/catalog": () => ({ hosts: [
        catalogHost({ kind: "gitlab", host: "", owners: [{ path: "cloudonly", name: "" }] }),
        catalogHost({
          kind: "gitlab", host: "git.acme.test",
          owners: [{ path: "acme", name: "ACME" }, { path: "acme/platform", name: "Platform" }],
          repos: ["acme/platform/api", "acme/web", "zeta/x"],
        }),
        { kind: "svn", host: "", owners: [{ path: "nope" }] },
      ] }),
      "PUT /activity/settings": (body) => { put = body as typeof put; return body; },
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    const box = hostGroup("GitLab");
    const list = within(box).getByRole("list", { name: "GitLab 목록" });
    expect(within(list).queryByRole("checkbox", { name: "cloudonly" })).toBeNull();
    expect(within(list).getByRole("checkbox", { name: "zeta" })).toBeInTheDocument();
    fireEvent.click(within(box).getByRole("button", { name: "acme 안의 3개" }));
    const inside = within(box).getByRole("list", { name: "acme" });
    expect(within(inside).getAllByRole("checkbox").map((c) => c.getAttribute("aria-label") ?? c.closest("label")?.textContent))
      .toEqual(["Platform (acme/platform)", "acme/platform/api", "acme/web"]);
    fireEvent.click(within(inside).getByRole("checkbox", { name: "Platform (acme/platform)" }));
    expect(within(inside).getByRole("checkbox", { name: "acme/platform/api" })).toBeDisabled();
    expect(within(inside).getByRole("checkbox", { name: "acme/web" })).not.toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(put).toMatchObject({ gitlabScope: ["acme/platform"], gitlabHost: "git.acme.test" }));
  });

  it("filters a long list", async () => {
    const owners = Array.from({ length: 14 }, (_, i) => ({ path: `org${String(i).padStart(2, "0")}`, name: "" }));
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts: [catalogHost({ owners: [...owners, { path: "payments", name: "Pay Team" }], repos: ["payments/api"] })] }),
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    const box = hostGroup("GitHub");
    fireEvent.change(within(box).getByLabelText("목록 거르기"), { target: { value: "api" } });
    const list = within(box).getByRole("list", { name: "GitHub 목록" });
    expect(within(list).getAllByRole("checkbox").map((c) => c.closest("label")?.textContent)).toEqual(["Pay Team (payments)", "payments/api"]);
    fireEvent.change(within(box).getByLabelText("목록 거르기"), { target: { value: "없는것" } });
    expect(within(box).getByText("맞는 항목이 없어요")).toBeInTheDocument();
  });

  it("says when the token sees no organization or repository, and when no member account was read", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts: [
        catalogHost({ accounts: [] }),
        catalogHost({ kind: "gitlab", owners: [{ path: "acme", name: "" }], accounts: [] }),
      ] }),
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    expect(within(hostGroup("GitHub")).getByText("이 토큰으로 볼 수 있는 조직·저장소가 없어요")).toBeInTheDocument();
    expect(within(hostGroup("GitHub")).queryByRole("list", { name: "GitHub 목록" })).toBeNull();
    expect(within(hostGroup("GitLab")).getByText("✓ 목록을 읽었어요 · 1곳 · 저장소 0개 · 읽은 구성원 계정이 없어요 — 팀원 계정은 직접 적어요")).toBeInTheDocument();
  });

  it("says why the list could not be read, and when only part was read", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts: [
        catalogHost({ error: "github_auth", owners: [{ path: "acme", name: "" }] }),
        catalogHost({ kind: "bitbucket", truncated: true, owners: [{ path: "ws", name: "" }], repos: ["ws/a"] }),
      ] }),
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    expect(within(hostGroup("GitHub")).getByText("목록을 못 읽었어요 — 토큰이나 권한을 확인해 주세요")).toBeInTheDocument();
    // 오류여도 이전 목록은 남아 있다
    expect(within(hostGroup("GitHub")).getByRole("checkbox", { name: "acme" })).toBeInTheDocument();
    expect(within(hostGroup("Bitbucket")).getByText("✓ 목록을 읽었어요 · 1곳 · 저장소 1개 · 너무 많아 일부만 읽었어요")).toBeInTheDocument();
  });

  it("[목록 읽기] asks the collector, shows 읽는 중 while it reads, then the list", async () => {
    let refreshed: unknown;
    let hosts: unknown[] = [];
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts }),
      "POST /activity/code-hosts/catalog/refresh": (body) => {
        refreshed = body;
        const asked = catalogHost({ kind: "bitbucket", host: "", requestedAt: iso(0), syncedAt: null });
        hosts = [asked];
        return asked;
      },
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    const box = hostGroup("Bitbucket");
    expect(within(box).queryByRole("status")).toBeNull();
    fireEvent.click(within(box).getByRole("button", { name: "목록 읽기" }));
    await waitFor(() => expect(refreshed).toEqual({ kind: "bitbucket", host: "" }));
    expect(await within(box).findByText("수집기가 읽는 중이에요(5분 안)")).toBeInTheDocument();
    // 수집기가 올렸다 → 다음 확인에서 목록과 끝남 표시
    hosts = [catalogHost({ kind: "bitbucket", requestedAt: iso(-1000), syncedAt: iso(0), owners: [{ path: "ws", name: "Workspace" }], repos: ["ws/a", "ws/b"] })];
    expect(await within(box).findByText("✓ 목록을 읽었어요 · 1곳 · 저장소 2개", undefined, { timeout: 5000 })).toBeInTheDocument();
    expect(within(box).getByRole("checkbox", { name: "Workspace (ws)" })).toBeInTheDocument();
    expect(within(box).getByRole("button", { name: "다시 읽기" })).toBeInTheDocument();
  });
});

describe("연결 화면 — 맥 수집기 작업", () => {
  it("asks to reinstall the Mac collector jobs when the hourly job saw no 5-minute check job", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /slack/collector": () => ({ collector: true, lastSeenAt: iso(-60_000), lastCheckAt: null, lastHourlyAt: iso(-60_000), checkAgent: "missing" }),
    });
    renderApp("/settings");
    // 이 화면의 다른 칸(하루 요약 등)의 읽기 오류도 alert 라, 수집기 안내 하나를 골라 본다.
    const alerts = await screen.findAllByRole("alert");
    expect(alerts.find((a) => a.textContent?.includes("맥 수집기 작업"))).toHaveTextContent("맥 수집기 작업을 다시 설치해야 해요 — chiron collect slack --install-agent");
  });

  it("says nothing when the check job is there (or the server does not say)", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /slack/collector": () => ({ collector: true, lastSeenAt: iso(-60_000), lastCheckAt: iso(-60_000), lastHourlyAt: null, checkAgent: "ok" }),
    });
    renderApp("/settings");
    await screen.findByRole("form", { name: "읽는 범위" });
    expect(screen.queryByText(/다시 설치해야 해요/)).toBeNull();
  });

  it("[목록 읽기] not picked up past the 5-minute check: says so with the collector's last check, not '5분 안'", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts: [catalogHost({ requestedAt: iso(-7 * 60_000), syncedAt: null })] }),
      "GET /slack/collector": () => ({ collector: true, lastSeenAt: iso(-50 * 60_000), lastCheckAt: "2026-12-04T00:10:00.000Z", lastHourlyAt: null, checkAgent: "missing" }),
    });
    renderApp("/settings");
    const box = await waitFor(() => hostGroup("GitHub"));
    expect(await within(box).findByText(/^수집기가 아직 받지 않았어요 — 맥 수집기 작업 확인 · 마지막 확인 .*09:10$/)).toBeInTheDocument();
    expect(within(box).queryByText("수집기가 읽는 중이에요(5분 안)")).toBeNull();
  });

  it("[목록 읽기] still within the check period keeps '5분 안'", async () => {
    stubApi({
      "GET /activity/settings": () => EMPTY,
      "GET /activity/code-hosts/catalog": () => ({ hosts: [catalogHost({ requestedAt: iso(-2 * 60_000), syncedAt: null })] }),
    });
    renderApp("/settings");
    const box = await waitFor(() => hostGroup("GitHub"));
    expect(await within(box).findByText("수집기가 읽는 중이에요(5분 안)")).toBeInTheDocument();
  });

  it("the old address /connections opens the connections screen", async () => {
    stubApi({ "GET /activity/settings": () => EMPTY });
    renderApp("/connections");
    expect(await screen.findByRole("heading", { level: 1, name: "연결" })).toBeInTheDocument();
  });
});
