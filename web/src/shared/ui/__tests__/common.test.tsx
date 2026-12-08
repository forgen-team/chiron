import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "@/src/shared/api/client";
import { LoadError, objectParticle } from "../LoadState";
import { Radio } from "../Radio";
import { RowItem } from "../RowItem";
import { SaveError } from "../SaveError";
import { SwitchRow } from "../SwitchRow";

describe("LoadError", () => {
  it("names what failed with the right particle and offers a retry", () => {
    const retry = vi.fn();
    render(<LoadError what="팀원 목록" error={new ApiError(500, "X", "서버 오류")} onRetry={retry} />);
    expect(screen.getByRole("alert")).toHaveTextContent("팀원 목록을 불러오지 못했어요.");
    expect(screen.getByRole("alert")).toHaveTextContent("서버 오류");
    fireEvent.click(screen.getByRole("button", { name: /다시 시도/ }));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("404 with notFound: the message only, no retry", () => {
    render(<LoadError error={new ApiError(404, "NOT_FOUND", "없음")} notFound="팀원을 찾을 수 없어요." onRetry={vi.fn()} />);
    expect(screen.getByRole("alert")).toHaveTextContent("팀원을 찾을 수 없어요.");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("objectParticle follows the last syllable", () => {
    expect(objectParticle("준비")).toBe("를");
    expect(objectParticle("일 종류")).toBe("를");
    expect(objectParticle("가용 시간")).toBe("을");
    expect(objectParticle("PR")).toBe("을(를)");
  });
});

describe("SaveError", () => {
  it("draws nothing without an error, the message first, otherwise errorMessage", () => {
    const { container, rerender } = render(<SaveError error={null} />);
    expect(container).toBeEmptyDOMElement();
    rerender(<SaveError message="이름을 적어 주세요" error={new ApiError(400, "X", "다른 말")} />);
    expect(screen.getByRole("alert")).toHaveTextContent("이름을 적어 주세요");
    rerender(<SaveError error={new ApiError(400, "X", "저장 못 함")} className="mt-2" />);
    expect(screen.getByRole("alert")).toHaveTextContent("저장 못 함");
    expect(screen.getByRole("alert").className).toBe("text-sm text-danger mt-2");
  });
});

describe("Radio · RowItem · SwitchRow", () => {
  it("Radio keeps the 44px row and merges overrides", () => {
    const pick = vi.fn();
    render(<Radio name="r" label="지지" checked={false} onChange={pick} className="gap-2" inputClassName="h-4 w-4" />);
    const radio = screen.getByRole("radio", { name: "지지" });
    fireEvent.click(radio);
    expect(pick).toHaveBeenCalledTimes(1);
    expect(radio.className).toBe("h-4 w-4");
    expect(radio.closest("label")?.className).toBe("flex min-h-touch items-center text-fg gap-2");
  });

  it("RowItem renders li by default, article on request", () => {
    render(<><ul><RowItem className="gap-1">가</RowItem></ul><RowItem as="article" aria-label="결과">나</RowItem></>);
    expect(screen.getByRole("listitem").className).toBe("flex flex-col border-b border-line py-3 last:border-b-0 gap-1");
    expect(screen.getByRole("article", { name: "결과" })).toHaveTextContent("나");
  });

  it("SwitchRow ties the label to the switch", () => {
    const change = vi.fn();
    render(<SwitchRow label="켜기" checked={false} onChange={change} />);
    fireEvent.click(screen.getByRole("switch", { name: "켜기" }));
    expect(change).toHaveBeenCalledWith(true);
  });
});
