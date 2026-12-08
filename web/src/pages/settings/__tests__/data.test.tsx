import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { pageActionsFor } from "@/src/app/pageActions";
import { titleFor } from "@/src/app/titles";
import { stubApi } from "@/src/test-utils/fakeApi";
import { MEMBER } from "../../members/__tests__/fixtures";

function Where() {
  const { pathname, search } = useLocation();
  return <span data-testid="where">{pathname + search}</span>;
}

function renderAt(path: string) {
  return renderApp(path, { extra: <Where /> });
}

const RETENTION = { rawNote: "keep", rawNotePurgeDays: 90, scheduledPurges: 0, aiCallDays: 90 };

const MEMBERS = [MEMBER, { ...MEMBER, id: "02M", displayName: "민수" }];

describe("settings › data", () => {
  it("opens with the four principles, then exports and 면담 원문 보관", async () => {
    stubApi({ "GET /data/retention": () => RETENTION, "GET /members": () => ({ members: MEMBERS }) });
    renderAt("/settings/data");
    expect(screen.getByRole("heading", { level: 1, name: "데이터" })).toBeInTheDocument();
    const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(headings).toEqual(["원칙", "내보내기", "면담 원문 보관"]);
    const principles = within(screen.getByRole("list", { name: "원칙" })).getAllByRole("listitem").map((li) => li.textContent);
    expect(principles).toEqual(["순위·점수를 만들지 않아요", "슬랙 근거는 바로 반영되고, 틀리면 뺄 수 있어요", "이름을 가린 뒤에만 AI 로 보내요", "팀원에게 아무것도 보내지 않아요"]);
    expect(screen.getAllByRole("link", { name: "연결" }).map((a) => a.getAttribute("href"))).toContain("/settings"); // 뒤로(연결 허브)
  });

  it("offers whole and per-member exports as same-origin download links with the O3 warning", async () => {
    stubApi({ "GET /data/retention": () => RETENTION, "GET /members": () => ({ members: [MEMBER] }) });
    renderAt("/settings/data");
    expect(screen.getByRole("note")).toHaveTextContent("평문");
    expect(screen.getByRole("link", { name: "전체 JSON" })).toHaveAttribute("href", "/v1/export?format=json");
    expect(screen.getByRole("link", { name: "전체 Markdown" })).toHaveAttribute("download");
    fireEvent.click(screen.getByRole("combobox", { name: "팀원별" }));
    fireEvent.click(await screen.findByRole("option", { name: MEMBER.displayName }));
    expect(screen.getByRole("link", { name: "Markdown" })).toHaveAttribute("href", `/v1/export?format=md&member=${MEMBER.id}`);
  });

  it("keeps the member picked from the member screen (?member=)", async () => {
    stubApi({ "GET /data/retention": () => RETENTION, "GET /members": () => ({ members: [MEMBER] }) });
    renderAt(`/settings/data?member=${MEMBER.id}`);
    expect(screen.getByRole("link", { name: "JSON" })).toHaveAttribute("href", `/v1/export?format=json&member=${MEMBER.id}`);
  });

  it("changes the raw-note policy", async () => {
    const sent: unknown[] = [];
    stubApi({
      "GET /data/retention": () => RETENTION,
      "GET /members": () => ({ members: [] }),
      "PATCH /data/retention": (body) => { sent.push(body); return { ...RETENTION, rawNote: "purge_90d", scheduledPurges: 2 }; },
    });
    renderAt("/settings/data");
    fireEvent.click(await screen.findByLabelText("근거 승인 후 90일 뒤 원문 삭제"));
    expect(await screen.findByText(/원문 삭제 예정 2건/)).toBeInTheDocument();
    expect(sent).toEqual([{ rawNote: "purge_90d" }]);
  });

  it("전체 삭제 asks in an in-app confirm (type the phrase), deletes, goes home and toasts — no ?reset=1", async () => {
    let reset: unknown = null;
    stubApi({
      "GET /data/retention": () => RETENTION,
      "GET /members": () => ({ members: MEMBERS }),
      "POST /data/reset": (body) => { reset = body; return undefined; },
    });
    renderAt("/settings/data");
    fireEvent.click(screen.getByRole("button", { name: "더 보기" }));
    const action = screen.getByRole("menuitem", { name: "전체 삭제" });
    expect(action).not.toHaveAttribute("href");
    fireEvent.click(action);
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("모든 데이터 삭제");
    expect(dialog).toHaveTextContent("팀원 2명과 면담·근거·상태 체크·일 기록이 모두 지워져요. 되돌릴 수 없어요.");
    expect(screen.getByTestId("where").textContent).toBe("/settings/data");
    const confirmButton = within(dialog).getByRole("button", { name: "전체 삭제" });
    expect(confirmButton).toBeDisabled();
    fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "전체 삭제" } });
    fireEvent.click(confirmButton);
    await waitFor(() => expect(reset).toEqual({ confirm: "RESET_ALL" }));
    await waitFor(() => expect(screen.getByTestId("where").textContent).toBe("/"));
    expect(await screen.findByText("모든 데이터를 삭제했어요")).toBeInTheDocument();
  });

  it("has its title, a danger-only page action, and the hub lists six rows", () => {
    expect(titleFor("/settings/data")).toBe("데이터");
    expect(pageActionsFor("/settings/data").map((a) => [a.id, Boolean(a.danger)])).toEqual([["data-reset", true]]);
    stubApi({});
    renderAt("/settings");
    expect(screen.getByRole("heading", { level: 1, name: "연결" })).toBeInTheDocument();
    const rows = within(screen.getByRole("region", { name: "설정 항목" })).getAllByRole("listitem");
    expect(rows.map((r) => r.querySelector(".fg-row__title")?.textContent)).toEqual(["질문 은행", "판단 기준", "가명 처리", "슬랙 가져오기", "CX 피드백", "캘린더 연결", "데이터"]);
    expect(screen.getByRole("link", { name: /^데이터/ })).toHaveAttribute("href", "/settings/data");
    expect(screen.getByRole("link", { name: /^판단 기준/ })).toHaveAttribute("href", "/settings/criteria");
    expect(screen.queryByText(/팀장 설정|축 가중치|공휴일/)).toBeNull();
    // 구역 메뉴에서 빠진 화면은 '더 보기'에서 — 주소는 그대로
    const more = screen.getByRole("region", { name: "더 보기" });
    expect(within(more).getAllByRole("link").map((a) => a.getAttribute("href"))).toEqual(["/members", "/work", "/review", "/reflect", "/accuracy"]);
  });
});
