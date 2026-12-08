import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderApp } from "@/src/test-utils/renderApp";
import { stubApi } from "@/src/test-utils/fakeApi";
import { fiveValueAxes, MEMBER } from "./fixtures";

const api = {
  "GET /members/01M": () => MEMBER,
  "GET /members": () => ({ members: [MEMBER] }),
  "GET /members/01M/axes": () => ({ axes: fiveValueAxes() }),
  "GET /members/01M/judgment-checks": () => ({ latest: null, checks: [] }),
  "GET /today": () => ({ candidatesPending: 0, signalsOpen: 0 }),
};

/** 근거 기록 대화상자를 열고 "더 적기"까지 펼친다. 그동안 찍힌 console.error 첫머리를 돌려준다. */
async function openEvidenceDialog(axis: string) {
  const errors = vi.spyOn(console, "error");
  stubApi(api);
  renderApp(`/members/01M?axis=${axis}&record=evidence`);
  const form = await screen.findByRole("form", { name: "근거 기록" });
  fireEvent.click(screen.getByRole("button", { name: "더 적기" }));
  await waitFor(() => expect(form.querySelectorAll("select").length).toBe(3));
  return { form, errors: () => errors.mock.calls.map((c) => String(c[0]).slice(0, 80)) };
}

afterEach(() => { vi.restoreAllMocks(); });

describe("evidence record dialog", () => {
  it("renders the trait, kind and source selects with no console errors", async () => {
    const { errors } = await openEvidenceDialog("blocked");
    expect(errors()).toEqual([]);
  });

  // 값 "" 로 시작하는 Select(가설 고르기): 키트 beta.28 까지는 seed 숨은 <select> 에 key "" 가 두 번 생겨 경고가 났다(beta.29 에서 고침).
  it("picking 'existing hypothesis' (select starts empty) logs no console errors", async () => {
    const { errors } = await openEvidenceDialog("blocked");
    fireEvent.click(screen.getByRole("radio", { name: "있는 가설" }));
    await waitFor(() => expect(document.querySelectorAll("form select").length).toBe(4));
    expect(errors()).toEqual([]);
  });
});
