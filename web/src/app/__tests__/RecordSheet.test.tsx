import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Link, MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { AppProviders } from "@/src/app/App";
import { RecordSheet } from "@/src/app/RecordSheet";
import { todayInput } from "@/src/pages/members/labels";
import { fiveValueAxes, MEMBER } from "@/src/pages/members/__tests__/fixtures";
import { Reply, stubApi } from "@/src/test-utils/fakeApi";
import type { Member } from "@/src/shared/api/team";

function Where() {
  const { pathname, search } = useLocation();
  return <output data-testid="where">{pathname + search}</output>;
}

/** 셸이 하는 일만 흉내: 어느 화면이든 RecordSheet 를 붙이고, 시트를 push 로 여는 링크를 둔다. */
function renderAt(path: string | string[]) {
  return render(
    <AppProviders>
      <MemoryRouter initialEntries={Array.isArray(path) ? path : [path]} initialIndex={Array.isArray(path) ? path.length - 1 : 0}>
        <Routes>
          <Route path="*" element={(
            <>
              <Where />
              <Link to="/?tab=x&record=1">기록 열기</Link>
              <RecordSheet />
            </>
          )} />
        </Routes>
      </MemoryRouter>
    </AppProviders>,
  );
}

const where = () => screen.getByTestId("where").textContent ?? "";
const sheet = () => screen.findByRole("dialog");
const HANEUL: Member = { ...MEMBER, id: "01H", displayName: "하늘", role: "디자인" };
const ARCHIVED: Member = { ...MEMBER, id: "01Z", displayName: "떠난사람", archivedAt: "2026-11-01T00:00:00.000Z" };

function routes(extra: Record<string, (body: unknown) => unknown> = {}) {
  return {
    "GET /members": () => ({ members: [MEMBER, HANEUL, ARCHIVED] }),
    "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
    ...extra,
  };
}

describe("기록 시트 — 팀원 · 종류 고르기", () => {
  it("asks who first when no member is known, listing active members with their role", async () => {
    stubApi(routes());
    renderAt("/?record=1");
    const dlg = await sheet();
    expect(await within(dlg).findByText("기록 · 누구에 대해")).toBeInTheDocument();
    expect(await within(dlg).findByText("지은")).toBeInTheDocument();
    expect(within(dlg).getByText("백엔드")).toBeInTheDocument();
    expect(within(dlg).queryByText("떠난사람")).not.toBeInTheDocument();
    fireEvent.click(within(dlg).getByText("하늘"));
    expect(where()).toBe("/?record=1&member=01H");
    expect(await within(await sheet()).findByText("기록 · 하늘")).toBeInTheDocument();
  });

  it("offers adding a member when there are none", async () => {
    stubApi({ "GET /members": () => ({ members: [] }) });
    renderAt("/?record=1");
    const dlg = await sheet();
    expect(await within(dlg).findByText("아직 팀원이 없어요")).toBeInTheDocument();
    expect(within(dlg).getByRole("link", { name: "팀원 추가" })).toHaveAttribute("href", "/members?new=1");
  });

  it("goes straight to the kind list on a member screen and lists the five kinds in order", async () => {
    stubApi(routes({ "GET /members/01M": () => MEMBER }));
    renderAt("/members/01M?record=1");
    const dlg = await sheet();
    expect(await within(dlg).findByText("기록 · 지은")).toBeInTheDocument();
    const list = within(dlg).getByRole("list", { name: "기록 종류" });
    expect(within(list).getAllByRole("listitem").map((li) => li.textContent)).toEqual(["면담 기록", "근거", "내 판단", "상태 체크", "조치"]);
    fireEvent.click(within(list).getByText("내 판단"));
    expect(where()).toBe("/members/01M?record=judgment");
    expect(await within(await sheet()).findByText("지은 · 내 판단")).toBeInTheDocument();
  });

  it("keeps the picked kind when the member is picked afterwards (?record=state without a member)", async () => {
    stubApi(routes());
    renderAt("/?record=state");
    fireEvent.click(await within(await sheet()).findByText("지은"));
    expect(where()).toBe("/?record=state&member=01M");
    expect(await within(await sheet()).findByText("지은 · 상태 체크")).toBeInTheDocument();
  });

  it("the other-kind button goes back to the kind list", async () => {
    stubApi(routes());
    renderAt("/?record=evidence&member=01M");
    fireEvent.click(await within(await sheet()).findByRole("button", { name: "다른 종류" }));
    expect(where()).toBe("/?record=1&member=01M");
  });
});

describe("기록 시트 — 저장", () => {
  it("evidence: preselects the ?axis= 성향, saves, toasts and closes", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/evidence": (b) => { sent = b; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?tab=x&record=evidence&member=01M&axis=blocked");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "근거 기록" });
    expect(within(form).getByRole("combobox", { name: "성향" })).toHaveTextContent("막혔을 때 행동");
    fireEvent.click(within(form).getByLabelText("본인이 말함"));
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "막히면 한참 혼자 본다고 했어요" } });
    fireEvent.change(within(form).getByLabelText(/^상황/), { target: { value: "리뷰어가 선배일 때" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "근거 기록" }));
    await waitFor(() => expect(sent).toMatchObject({
      axisKey: "blocked", sourceKind: "observation", grade: "G2", quote: "막히면 한참 혼자 본다고 했어요", situation: "리뷰어가 선배일 때", observedAt: todayInput(),
    }));
    expect(await screen.findByText("근거를 기록했어요")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog", { name: /근거/ })).not.toBeInTheDocument());
    expect(where()).toBe("/?tab=x");
  });

  it("evidence defaults to 내가 봄(행동) = G1 without a mode", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/evidence": (b) => { sent = b; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?record=evidence&member=01M");
    const form = await within(await sheet()).findByRole("form", { name: "근거 기록" });
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "질문 목록을 먼저 만들었다" } });
    fireEvent.click(within(await sheet()).getByRole("button", { name: "근거 기록" }));
    await waitFor(() => expect(sent).toMatchObject({ axisKey: "intake", grade: "G1", quote: "질문 목록을 먼저 만들었다", polarity: "strength" }));
    expect((sent as { mode?: string }).mode).toBeUndefined();
  });

  // 주의할 점(약점·위험)도 본 행동 그대로 적고 구분을 고른다. 새 가설은 서버에서 이 구분을 따른다.
  it("evidence: records a 주의할 점 with the observed behaviour", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/evidence": (b) => { sent = b; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?record=evidence&member=01M&axis=blocked");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "근거 기록" });
    const group = within(form).getByRole("radiogroup", { name: "강점·주의할 점" });
    expect(within(group).getByLabelText("강점")).toBeChecked();
    fireEvent.click(within(group).getByLabelText("주의할 점"));
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "마감 이틀 전까지 진행 상황을 공유하지 않음 2회" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "근거 기록" }));
    await waitFor(() => expect(sent).toMatchObject({ axisKey: "blocked", grade: "G1", polarity: "caution", quote: "마감 이틀 전까지 진행 상황을 공유하지 않음 2회" }));
  });

  it("evidence: the extra fields are folded under 더 적기 and the default stays short", async () => {
    stubApi(routes());
    renderAt("/?record=evidence&member=01M");
    const form = await within(await sheet()).findByRole("form", { name: "근거 기록" });
    expect(within(form).queryByRole("combobox", { name: /근거 종류/ })).not.toBeInTheDocument();
    expect(within(form).queryByLabelText(/^한 행동/)).not.toBeInTheDocument();
    expect(within(form).getByText("건강·가족·종교·정치 같은 민감한 내용은 적지 않는 게 좋아요.")).toBeInTheDocument();
    fireEvent.click(within(form).getByRole("button", { name: "더 적기" }));
    expect(within(form).getByRole("combobox", { name: /근거 종류/ })).toHaveTextContent("G1 행동 관찰");
    expect(within(form).getByLabelText(/^한 행동/)).toBeInTheDocument();
    expect(within(form).getByRole("button", { name: "접기" })).toBeInTheDocument();
  });

  // 날짜 팝오버와 가설 연결을 한 테스트에 몰지 않는다 — 부하 높은 맥에서 한 테스트가 5초를 넘겼다.
  it("evidence: sends the 일어난 날 picked from the date popover", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/evidence": (b) => { sent = b; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?record=evidence&member=01M&axis=blocked");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "근거 기록" });
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "막히면 먼저 검색한다고 했어요" } });
    fireEvent.click(within(form).getByRole("button", { name: "더 적기" }));
    fireEvent.click(within(form).getByRole("button", { name: /일어난 날/ }));
    const pop = await screen.findByRole("dialog", { name: "날짜 고르기" });
    const first = `${todayInput().slice(0, 8)}01`;
    fireEvent.click(pop.querySelector(`[data-date-picker-date="${first}"]`)!);
    fireEvent.click(within(dlg).getByRole("button", { name: "근거 기록" }));
    await waitFor(() => expect(sent).toMatchObject({ axisKey: "blocked", observedAt: first, quote: "막히면 먼저 검색한다고 했어요" }));
  });

  it("evidence: links to an existing 가설 (반대) with G3 and the 행동 한 줄", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/evidence": (b) => { sent = b; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?record=evidence&member=01M&axis=blocked");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "근거 기록" });
    fireEvent.click(within(form).getByLabelText("본인이 말함"));
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "막히면 먼저 검색한다고 했어요" } });
    fireEvent.click(within(form).getByRole("button", { name: "더 적기" }));
    fireEvent.click(within(form).getByRole("combobox", { name: /근거 종류/ }));
    fireEvent.click(await screen.findByRole("option", { name: "G3 가상 상황 선택(말)" }));
    fireEvent.change(within(form).getByLabelText(/^한 행동/), { target: { value: "먼저 검색한다" } });
    fireEvent.click(within(form).getByLabelText("있는 가설"));
    fireEvent.click(within(form).getByRole("combobox", { name: /연결할 가설/ }));
    fireEvent.click(await screen.findByRole("option", { name: "막혔을 때 행동 가설" }));
    fireEvent.click(within(form).getByLabelText("반대"));
    fireEvent.click(within(dlg).getByRole("button", { name: "근거 기록" }));
    await waitFor(() => expect(sent).toEqual({
      axisKey: "blocked", sourceKind: "observation", observedAt: todayInput(), grade: "G3", quote: "막히면 먼저 검색한다고 했어요",
      behavior: "먼저 검색한다", polarity: "strength", links: [{ hypothesisId: "h-blocked", stance: "contradict" }],
    }));
  });

  it("evidence: a new 가설 with 지지, and G5 sends the 전해 들은 것 mode", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/evidence": (b) => { sent = b; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?record=evidence&member=01M&axis=blocked");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "근거 기록" });
    fireEvent.click(within(form).getByLabelText("전해 들음"));
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "동료가 혼자 오래 붙잡는다고 했어요" } });
    fireEvent.change(within(form).getByLabelText(/^상황/), { target: { value: "리뷰어가 선배일 때" } });
    fireEvent.click(within(form).getByRole("button", { name: "더 적기" }));
    expect(within(form).getByRole("combobox", { name: /근거 종류/ })).toHaveTextContent("G5 전언");
    fireEvent.click(within(form).getByLabelText("그 사람의 행동"));
    fireEvent.click(within(form).getByLabelText("새 가설"));
    fireEvent.change(within(form).getByLabelText(/^가설 문장/), { target: { value: "선배 리뷰어 앞에서는 묻기를 미룬다" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "근거 기록" }));
    await waitFor(() => expect(sent).toMatchObject({
      axisKey: "blocked", grade: "G5", mode: "did", observedAt: todayInput(), situation: "리뷰어가 선배일 때",
      newHypothesis: { statement: "선배 리뷰어 앞에서는 묻기를 미룬다", situation: "리뷰어가 선배일 때", stance: "support" },
    }));
    expect((sent as { links?: unknown }).links).toBeUndefined();
  });

  it("evidence: 연결 안 함 sends no 가설 (G4 선호) and the 무엇 chip keeps 근거 종류 in step", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/evidence": (b) => { sent = b; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?record=evidence&member=01M&axis=feedback");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "근거 기록" });
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "피드백은 글로 받는 게 좋다고 했어요" } });
    fireEvent.click(within(form).getByRole("button", { name: "더 적기" }));
    fireEvent.click(within(form).getByRole("combobox", { name: /근거 종류/ }));
    fireEvent.click(await screen.findByRole("option", { name: "G4 선호(말)" }));
    fireEvent.click(within(form).getByLabelText("내가 봄(행동)"));
    expect(within(form).getByRole("combobox", { name: /근거 종류/ })).toHaveTextContent("G1 행동 관찰");
    fireEvent.click(within(form).getByLabelText("본인이 말함"));
    expect(within(form).getByRole("combobox", { name: /근거 종류/ })).toHaveTextContent("G2 과거 사례(말)");
    fireEvent.click(within(form).getByRole("combobox", { name: /근거 종류/ }));
    fireEvent.click(await screen.findByRole("option", { name: "G4 선호(말)" }));
    fireEvent.click(within(dlg).getByRole("button", { name: "근거 기록" }));
    await waitFor(() => expect(sent).toMatchObject({ axisKey: "feedback", grade: "G4" }));
    const body = sent as { links?: unknown; newHypothesis?: unknown; mode?: unknown };
    expect(body.links).toBeUndefined();
    expect(body.newHypothesis).toBeUndefined();
    expect(body.mode).toBeUndefined();
  });

  it("evidence: asks for the 가설 before saving when 있는 가설 is chosen without one", async () => {
    let called = false;
    stubApi(routes({ "POST /members/01M/evidence": () => { called = true; return fiveValueAxes()[0].evidence[0]; } }));
    renderAt("/?record=evidence&member=01M&axis=blocked");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "근거 기록" });
    fireEvent.change(within(form).getByLabelText(/^본 것·들은 것/), { target: { value: "내용" } });
    fireEvent.click(within(form).getByRole("button", { name: "더 적기" }));
    fireEvent.click(within(form).getByLabelText("있는 가설"));
    fireEvent.click(within(dlg).getByRole("button", { name: "근거 기록" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent("연결할 가설");
    expect(called).toBe(false);
  });

  it("judgment: saves the 판단 for the preselected 성향 and toasts", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/judgments": (b) => { sent = b; return fiveValueAxes()[0].hypotheses[0]; } }));
    renderAt("/?record=judgment&member=01M&axis=feedback");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "내 판단 기록" });
    expect(within(form).getByRole("combobox", { name: "성향" })).toHaveTextContent("피드백 수용");
    expect(within(form).getByText("근거로 세지 않고, 확인할 질문을 앞에 둬요")).toBeInTheDocument();
    fireEvent.change(within(form).getByLabelText(/^내 판단/), { target: { value: "압박이 있으면 말이 줄어드는 것 같다" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "판단 기록" }));
    await waitFor(() => expect(sent).toEqual({ axisKey: "feedback", statement: "압박이 있으면 말이 줄어드는 것 같다", polarity: "strength" }));
    expect(await screen.findByText("내 판단을 기록했어요")).toBeInTheDocument();
    await waitFor(() => expect(where()).toBe("/"));
  });

  it("state check: picks values, saves with 근거 한 줄 and the 구분, toasts and closes", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/state/checks": (b) => { sent = b; return { checks: [] }; } }));
    renderAt("/?record=state&member=01M");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "상태 체크" });
    fireEvent.click(within(form).getByLabelText("스트레스 4"));
    fireEvent.click(within(form).getByLabelText("에너지 모름"));
    fireEvent.change(within(form).getByLabelText("근거 한 줄"), { target: { value: "장애 당번이 겹쳤다고 함" } });
    fireEvent.click(within(form).getByLabelText("내가 봄"));
    fireEvent.click(within(dlg).getByRole("button", { name: "상태 체크 저장" }));
    await waitFor(() => expect(sent).toMatchObject({
      sourceKind: "observation", observedAt: todayInput(),
      checks: [
        { axisKey: "st_stress", level: 4, basisNote: "장애 당번이 겹쳤다고 함", basisMode: "did" },
        { axisKey: "st_energy", level: null, basisNote: "장애 당번이 겹쳤다고 함", basisMode: "did" },
      ],
    }));
    expect(await screen.findByText("상태 체크를 저장했어요")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("state check: asks for a value before saving", async () => {
    let called = false;
    stubApi(routes({ "POST /members/01M/state/checks": () => { called = true; return { checks: [] }; } }));
    renderAt("/?record=state&member=01M");
    const dlg = await sheet();
    fireEvent.click(await within(dlg).findByRole("button", { name: "상태 체크 저장" }));
    expect(await within(dlg).findByRole("alert")).toHaveTextContent("값을 하나 이상");
    expect(called).toBe(false);
  });

  it("action: saves kind · 무엇을 · 이유 and toasts", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/interventions": (b) => { sent = b; return { id: "I1" }; } }));
    renderAt("/?record=action&member=01M");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "조치 기록" });
    fireEvent.change(within(form).getByLabelText(/^무엇을/), { target: { value: "리뷰 당번 빼기" } });
    fireEvent.change(within(form).getByLabelText(/^이유/), { target: { value: "장애 대응이 이어져서" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "조치 기록" }));
    await waitFor(() => expect(sent).toMatchObject({ kind: "reduce_load", summary: "리뷰 당번 빼기", reason: "장애 대응이 이어져서", startedOn: todayInput() }));
    expect(await screen.findByText("조치를 기록했어요")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("keeps the sheet open and shows the error inside the form when saving fails", async () => {
    stubApi(routes({ "POST /members/01M/judgments": () => new Reply(500, { error: { code: "INTERNAL", message: "저장하지 못했어요", requestId: "t" } }) }));
    renderAt("/?record=judgment&member=01M&axis=feedback");
    const dlg = await sheet();
    const form = await within(dlg).findByRole("form", { name: "내 판단 기록" });
    fireEvent.change(within(form).getByLabelText(/^내 판단/), { target: { value: "판단" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "판단 기록" }));
    expect(await within(form).findByRole("alert")).toBeInTheDocument();
    expect(where()).toBe("/?record=judgment&member=01M&axis=feedback");
  });

  it("meeting: creates an empty-note meeting held today, then replaces to the meeting's 기록 step", async () => {
    let sent: unknown;
    stubApi(routes({ "POST /members/01M/meetings": (b) => { sent = b; return { id: "MT9", memberId: "01M", status: "held", heldAt: todayInput() }; } }));
    renderAt(["/", "/?record=meeting&member=01M"]);
    const dlg = await sheet();
    expect(await within(dlg).findByText("지은 · 면담 기록")).toBeInTheDocument();
    fireEvent.click(within(dlg).getByRole("button", { name: "기록 시작" }));
    await waitFor(() => expect(where()).toBe("/members/01M/meetings/MT9?step=run"));
    expect(sent).toEqual({ heldAt: todayInput(), rawNote: "" });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});

describe("기록 시트 — 닫기", () => {
  it("cancel after opening with a push goes back one step", async () => {
    stubApi(routes());
    renderAt("/?tab=x");
    fireEvent.click(screen.getByRole("link", { name: "기록 열기" }));
    expect(where()).toBe("/?tab=x&record=1");
    fireEvent.click(await within(await sheet()).findByText("지은"));
    fireEvent.click(await within(await sheet()).findByText("근거"));
    expect(where()).toBe("/?tab=x&record=evidence&member=01M");
    fireEvent.click(await within(await sheet()).findByRole("button", { name: "취소" }));
    await waitFor(() => expect(where()).toBe("/?tab=x"));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("when opened by a link or reload (no previous entry of its own) only the keys are removed, other keys stay", async () => {
    stubApi(routes());
    renderAt("/?tab=x&record=state&member=01M&axis=blocked");
    fireEvent.click(await within(await sheet()).findByRole("button", { name: "취소" }));
    await waitFor(() => expect(where()).toBe("/?tab=x"));
  });

  it("Esc closes the same way", async () => {
    stubApi(routes());
    renderAt("/?record=1");
    await sheet();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(where()).toBe("/"));
  });

  it("opened with a push, Esc (even repeated) goes back only one step — not past the screen", async () => {
    stubApi(routes());
    renderAt(["/members", "/?tab=x"]);
    fireEvent.click(screen.getByRole("link", { name: "기록 열기" }));
    const dialog = await sheet();
    fireEvent.keyDown(dialog, { key: "Escape" });
    fireEvent.keyDown(dialog, { key: "Escape" });
    await waitFor(() => expect(where()).toBe("/?tab=x"));
    await new Promise((r) => setTimeout(r, 50));
    expect(where()).toBe("/?tab=x");
  });

  it("stays closed without ?record=", () => {
    stubApi(routes());
    renderAt("/?member=01M");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});
