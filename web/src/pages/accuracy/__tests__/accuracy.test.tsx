import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation, useNavigate } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import type { Accuracy, RehearsalSummary } from "@/src/shared/api/rehearsals";
import { stubApi } from "@/src/test-utils/fakeApi";

function Where() {
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  return (
    <>
      <span data-testid="where">{pathname + search}</span>
      <button type="button" onClick={() => navigate(-1)}>테스트 뒤로</button>
    </>
  );
}

const where = () => screen.getByTestId("where").textContent;

function renderAt(entries: string[]) {
  return renderApp(entries, { extra: <Where /> });
}

const ACCURACY: Accuracy = {
  overall: { n: 12, early: false, myHit: 0.58, agentTop: 0.5, coverage: 0.83, chance: 0.27, trend: { first: 0.5, last: 0.65 } },
  members: [{ memberId: "01B", memberName: "윤서", rates: { n: 3, early: true, myHit: 1 / 3, agentTop: 0, coverage: 1, chance: 0.33, trend: null }, topMissStreak: true }],
  minSample: 10,
};

function rehearsal(id: string, over: Partial<RehearsalSummary>): RehearsalSummary {
  return {
    id, memberId: "01B", memberName: "윤서", situation: "리뷰 방식 바꾸기", myPrediction: "", myPredictionAt: null, actualReaction: null,
    actualBranchId: null, myPredictionHit: null, outcomeAt: null, extractionState: null, createdAt: "2026-11-25T03:00:00.000Z", branchCount: 3, ...over,
  };
}

const LIST = {
  rehearsals: [
    rehearsal("R1", { outcomeAt: "2026-11-12T03:00:00.000Z", myPredictionHit: 1 }),
    rehearsal("R2", { memberId: "01C", memberName: "태오", situation: "온콜 순서 조정" }),
  ],
  waiting: 1,
};

describe("연습 적중률", () => {
  it("네 값과 전체 연습 목록을 보이고, 행은 그 연습으로 간다", async () => {
    stubApi({ "GET /rehearsals/accuracy": () => ACCURACY, "GET /rehearsals": () => LIST });
    renderAt(["/accuracy"]);
    const rates = await screen.findByRole("region", { name: "결과를 기록한 연습 12건" });
    expect(rates).toHaveTextContent("내 예측 적중률58%앞 10건 50% → 뒤 10건 65%");
    expect(rates).toHaveTextContent("에이전트 1순위50%");
    expect(rates).toHaveTextContent("갈래 포괄률83%");
    expect(rates).toHaveTextContent("우연 기준선27%");
    const list = await screen.findByRole("list", { name: "연습" });
    expect(within(list).getByRole("link", { name: /윤서 · 리뷰 방식 바꾸기/ })).toHaveAttribute("href", "/members/01B/practice/R1");
    expect(within(list).getByText("11/12 · 내 예측 맞음")).toBeInTheDocument();
    expect(within(list).getByText("11/25 · 결과 기다림")).toBeInTheDocument();
  });

  it("팀원 칩은 replace 로 거르고, 그 팀원의 값을 보인다", async () => {
    stubApi({ "GET /rehearsals/accuracy": () => ACCURACY, "GET /rehearsals": () => LIST });
    renderAt(["/", "/accuracy"]);
    fireEvent.click(within(await screen.findByRole("group", { name: "팀원" })).getByText("윤서"));
    await waitFor(() => expect(where()).toBe("/accuracy?member=01B"));
    expect(await screen.findByRole("region", { name: "결과를 기록한 연습 3건" })).toHaveTextContent("아직 판단하기 일러요(10건 미만)");
    expect(screen.getByText(/이 팀원 에이전트는 최근 빗나갔어요/)).toBeInTheDocument();
    expect(within(screen.getByRole("list", { name: "연습" })).getAllByRole("listitem")).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "테스트 뒤로" }));
    await waitFor(() => expect(where()).toBe("/"));
  });

  it("기록한 결과가 없으면 빈 상태", async () => {
    stubApi({
      "GET /rehearsals/accuracy": () => ({ ...ACCURACY, overall: { ...ACCURACY.overall, n: 0 }, members: [] }),
      "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }),
    });
    renderAt(["/accuracy"]);
    expect(await screen.findByText("아직 기록한 결과가 없어요")).toBeInTheDocument();
    expect(await screen.findByText("아직 연습이 없어요")).toBeInTheDocument();
    // 빈 상태에는 다음 행동이 있다.
    expect(screen.getByRole("link", { name: "팀원에서 연습 시작" })).toHaveAttribute("href", "/members");
  });
});

describe("연습 적중률 in English", () => {
  it("shows the four values, the list and the empty state in English", async () => {
    stubApi({ "GET /rehearsals/accuracy": () => ACCURACY, "GET /rehearsals": () => LIST });
    const first = renderApp("/accuracy", { lang: "en" });
    expect(await screen.findByRole("heading", { level: 1, name: "Practice accuracy" })).toBeInTheDocument();
    const rates = await screen.findByRole("region", { name: "Practice with results: 12" });
    expect(rates).toHaveTextContent("My prediction accuracy58%First 10 50% → last 10 65%");
    expect(rates).toHaveTextContent("Agent top pick50%");
    expect(rates).toHaveTextContent("Branch coverage83%");
    expect(rates).toHaveTextContent("Chance baseline27%");
    const list = await screen.findByRole("list", { name: "Practice" });
    expect(within(list).getByText("11/12 · My prediction: Hit")).toBeInTheDocument();
    expect(within(list).getByText("11/25 · Waiting for result")).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Members" })).toHaveTextContent("All members");
    first.unmount();

    stubApi({ "GET /rehearsals/accuracy": () => ({ ...ACCURACY, overall: { ...ACCURACY.overall, n: 0 } }), "GET /rehearsals": () => ({ rehearsals: [], waiting: 0 }) });
    renderApp("/accuracy", { lang: "en" });
    expect(await screen.findByText("No results recorded yet")).toBeInTheDocument();
    expect(await screen.findByText("No practice yet")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Start practice from Members" })).toHaveAttribute("href", "/members");
  });
});
