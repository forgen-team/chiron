import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MEMBER } from "@/src/pages/members/__tests__/fixtures";
import type { TeamPromise } from "@/src/shared/api/promises";
import { stubApi } from "@/src/test-utils/fakeApi";
import { selectListbox } from "@/src/test-utils/select";
import { renderApp } from "@/src/test-utils/renderApp";

const T0 = "2026-11-19T05:00:00.000Z";

function promise(over: Partial<TeamPromise>): TeamPromise {
  return {
    id: "p1", memberId: "01M", memberName: "지은", owner: "member", text: "", dueOn: null, link: null, status: "todo", state: "open",
    meetingId: null, candidateAt: null, carriedAt: null, doneAt: null, createdAt: T0, updatedAt: T0, ...over,
  };
}

const CAND = promise({ id: "p-cand", text: "첫 PR 머지하기", state: "candidate", status: "doing", candidateAt: T0, meetingId: "mt1",
  link: { source: "g", key: "#2238", state: "merged", prevState: "open", checkedAt: T0 } });
const LATE = promise({ id: "p-late", text: "리뷰 주기 공유", dueOn: "2020-01-01", state: "late", link: { source: "j", key: "DES-88", state: null, prevState: null, checkedAt: null } });
const MINE = promise({ id: "p-mine", owner: "lead", text: "예산 묻기", dueOn: "2099-12-04", state: "open" });
const DONE = promise({ id: "p-done", text: "런북 쓰기", state: "done", status: "done", doneAt: T0 });

describe("약속 구역 /promises", () => {
  it("groups by state (완료 후보 → 기한 지남 → 진행 중 → 끝남), names link to the member's 약속 tab, 확정 marks done in place", async () => {
    const patched: unknown[] = [];
    stubApi({
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /promises": () => ({ promises: [MINE, DONE, LATE, CAND] }),
      "PATCH /promises/p-cand": (b) => { patched.push(b); return { ...CAND, state: "done", status: "done" }; },
    });
    renderApp("/promises");
    expect(await screen.findByRole("heading", { level: 1, name: "약속" })).toBeInTheDocument();
    await screen.findByRole("region", { name: "끝남" });
    const groups = screen.getAllByRole("region");
    const names = groups.map((g) => g.getAttribute("aria-label"));
    expect(names).toEqual(expect.arrayContaining(["완료 후보 · 확인 필요", "기한 지남", "진행 중", "끝남"]));
    expect(names.indexOf("완료 후보 · 확인 필요")).toBeLessThan(names.indexOf("기한 지남"));

    const cand = screen.getByRole("region", { name: "완료 후보 · 확인 필요" });
    expect(within(cand).getByText("첫 PR 머지하기")).toBeInTheDocument();
    expect(within(cand).getByText("GitHub #2238 · 열림 → 머지됨")).toBeInTheDocument();
    expect(within(cand).getByRole("link", { name: "지은" })).toHaveAttribute("href", "/members/01M?tab=promises");
    const late = screen.getByRole("region", { name: "기한 지남" });
    expect(within(late).getByText(/일 지남$/)).toBeInTheDocument();
    expect(within(late).getByText("Jira DES-88 · 확인 전")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "진행 중" })).getByText(/내 약속/)).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "끝남" })).queryByRole("button")).toBeNull();

    fireEvent.click(within(cand).getByRole("button", { name: "확정" }));
    await waitFor(() => expect(patched).toEqual([{ status: "done" }]));
    expect(await screen.findByText("완료로 확정했어요")).toBeInTheDocument();
  });

  it("says where promises come from when there are none", async () => {
    stubApi({ "GET /members": () => ({ members: [MEMBER] }), "GET /promises": () => ({ promises: [] }) });
    renderApp("/promises");
    expect(await screen.findByText("아직 약속이 없어요")).toBeInTheDocument();
  });
});

describe("팀원 약속 탭 /members/:id?tab=promises", () => {
  it("adds a promise (내용 없으면 묻고 보내지 않음), carries one to the next 1:1, then marks it done", async () => {
    const posted: unknown[] = [];
    const patched: unknown[] = [];
    let carried = false;
    let list: TeamPromise[] = [LATE];
    stubApi({
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /members/01M": () => MEMBER,
      "GET /today": () => ({ signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] }),
      "GET /portraits": () => ({ portraits: [] }),
      "GET /members/01M/promises": () => ({ promises: list }),
      "POST /members/01M/promises": (b) => {
        posted.push(b);
        const p = promise({ id: "p-new", text: (b as { text: string }).text, dueOn: (b as { dueOn: string }).dueOn, link: { source: "j", key: "PAY-415", state: null, prevState: null, checkedAt: null } });
        list = [...list, p];
        return p;
      },
      "POST /promises/p-late/carry": () => { carried = true; return { ...LATE, carriedAt: T0 }; },
      "PATCH /promises/p-late": (b) => { patched.push(b); return { ...LATE, state: "done", status: "done" }; },
    });
    renderApp("/members/01M?tab=promises");
    const tabs = await screen.findByRole("navigation", { name: "팀원 탭" });
    expect(within(tabs).getByRole("link", { name: "약속" })).toHaveAttribute("aria-current", "page");
    expect(await screen.findByText("리뷰 주기 공유")).toBeInTheDocument();

    const form = screen.getByRole("form", { name: "새 약속" });
    fireEvent.click(within(form).getByRole("button", { name: "추가" }));
    expect(await within(form).findByText("약속 내용을 먼저 적어 주세요")).toBeInTheDocument();
    expect(posted).toEqual([]);

    fireEvent.change(within(form).getByRole("textbox", { name: "약속" }), { target: { value: "타임아웃 런북 쓰기" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "이슈·PR" }), { target: { value: "PAY-415" } });
    fireEvent.click(within(form).getByRole("button", { name: "추가" }));
    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]).toMatchObject({ owner: "member", text: "타임아웃 런북 쓰기", linkKey: "PAY-415" });
    expect((posted[0] as { dueOn: string }).dueOn).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    expect(await screen.findByText("타임아웃 런북 쓰기")).toBeInTheDocument();
    expect(within(form).getByRole("textbox", { name: "약속" })).toHaveValue("");

    const late = screen.getByRole("group", { name: "“리뷰 주기 공유” 동작" });
    fireEvent.click(within(late).getByRole("button", { name: "다음 1:1 로" }));
    await waitFor(() => expect(carried).toBe(true));
    expect(await screen.findByText("다음 1:1 로 넘겼어요")).toBeInTheDocument();

    // '완료'(사람이 닫음)는 후보 '확정'과 다른 말로 알린다.
    fireEvent.click(within(late).getByRole("button", { name: "완료" }));
    await waitFor(() => expect(patched).toEqual([{ status: "done" }]));
    expect(await screen.findByText("끝남으로 옮겼어요")).toBeInTheDocument();
    expect(screen.queryByText("완료로 확정했어요")).toBeNull();
  });

  it("PR 번호만 적고 저장소가 여럿이면 저장소를 고르게 하고 'owner/repo#N' 으로 보낸다; 목록은 'repo#N', title 에 전체", async () => {
    const posted: unknown[] = [];
    const REPO = promise({ id: "p-repo", text: "결제 재시도 PR", link: { source: "g", key: "acme/api#12", state: "open", prevState: null, checkedAt: T0 } });
    stubApi({
      "GET /members": () => ({ members: [MEMBER] }),
      "GET /members/01M": () => MEMBER,
      "GET /today": () => ({ signals: [], more: [], quiet: [], archived: [], planned: [], coverage: [], candidates: [], waiting: [] }),
      "GET /portraits": () => ({ portraits: [] }),
      "GET /members/01M/promises": () => ({ promises: [REPO] }),
      "GET /members/01M/promise-repos": () => ({ repos: ["acme/api", "acme/web"] }),
      "POST /members/01M/promises": (b) => { posted.push(b); return promise({ id: "p-new", text: "x" }); },
    });
    renderApp("/members/01M?tab=promises");
    const shown = await screen.findByText("GitHub api#12 · 열림");
    expect(shown).toHaveAttribute("title", "GitHub acme/api#12 · 열림");

    const form = screen.getByRole("form", { name: "새 약속" });
    // 누구 몫 칸은 좁으면 이름이 잘린다 — 마우스를 올리면 전체 이름.
    expect(within(form).getByRole("combobox", { name: "누구 몫" }).closest("[title]")).toHaveAttribute("title", MEMBER.displayName);
    expect(within(form).queryByRole("combobox", { name: "저장소" })).toBeNull();
    fireEvent.change(within(form).getByRole("textbox", { name: "약속" }), { target: { value: "웹 PR 머지" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "이슈·PR" }), { target: { value: "#12" } });
    const repo = await within(form).findByRole("combobox", { name: "저장소" });
    fireEvent.click(within(form).getByRole("button", { name: "추가" }));
    expect(await within(form).findByText("이 PR 의 저장소를 골라 주세요")).toBeInTheDocument();
    expect(posted).toEqual([]);

    fireEvent.click(repo);
    fireEvent.click(within(selectListbox(repo)).getByRole("option", { name: "acme/web" }));
    fireEvent.click(within(form).getByRole("button", { name: "추가" }));
    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]).toMatchObject({ text: "웹 PR 머지", linkKey: "acme/web#12" });

    // 저장소까지 적으면(또는 Jira 키면) 저장소 칸은 없다.
    fireEvent.change(within(form).getByRole("textbox", { name: "이슈·PR" }), { target: { value: "acme/api#3" } });
    expect(within(form).queryByRole("combobox", { name: "저장소" })).toBeNull();
  });
});
